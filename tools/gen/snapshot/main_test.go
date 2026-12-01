package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
	"github.com/Open-MBEE/OpenSysML/tools/oracle/repo"
)

// gunzip reads a gzipped snapshot.
func gunzip(t *testing.T, data []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if err := zr.Close(); err != nil {
		t.Fatal(err)
	}
	return plain
}

// fresh is the snapshot the bundled library builds to, which every output of
// the generator must equal byte for byte.
func fresh(t *testing.T) []byte {
	t.Helper()
	data, err := libs.BuildSnapshot(libs.BundledSource())
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRunWritesTheSnapshotAndItsEmbedding(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-dir", dir}, &stdout, &stderr); code != 0 {
		t.Fatalf("run = %d, want 0\n%s", code, stderr.String())
	}
	got, err := os.ReadFile(filepath.Join(dir, snapshotName))
	if err != nil {
		t.Fatal(err)
	}
	if want := fresh(t); !bytes.Equal(got, want) {
		t.Fatalf("written snapshot (%d bytes) differs from a fresh build (%d bytes)", len(got), len(want))
	}
	compressed, err := os.ReadFile(filepath.Join(dir, snapshotGzName))
	if err != nil {
		t.Fatal(err)
	}
	if want := got; !bytes.Equal(gunzip(t, compressed), want) {
		t.Fatalf("%s (%d bytes) does not decompress to the written snapshot", snapshotGzName, len(compressed))
	}
	for _, embed := range []struct {
		name string
		want []string
	}{
		{embedNativeName, []string{"// Code generated ", "//go:build !wasm\n", "package libs\n", "//go:embed " + snapshotName + "\n", "stdlibSnapshot = embeddedSnapshot"}},
		{embedWasmName, []string{"// Code generated ", "//go:build wasm\n", "package libs\n", "//go:embed " + snapshotGzName + "\n", "stdlibSnapshot = embeddedSnapshot"}},
	} {
		data, err := os.ReadFile(filepath.Join(dir, embed.name))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range embed.want {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s lacks %q:\n%s", embed.name, want, data)
			}
		}
	}
	if !strings.HasPrefix(stdout.String(), "wrote "+filepath.Join(dir, snapshotName)+" (") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

// TestRunRemovesTheLegacyEmbed: a tree upgraded from the single-embed generator
// still holds snapshot_embedded.go, which would declare embeddedSnapshot a
// second time; a direct go generate must remove it.
func TestRunRemovesTheLegacyEmbed(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "snapshot_embedded.go")
	if err := os.WriteFile(legacy, []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-dir", dir}, &stdout, &stderr); code != 0 {
		t.Fatalf("run = %d, want 0\n%s", code, stderr.String())
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy %s remains: %v", legacy, err)
	}
}

// TestRunWritesWherePackageLibsEmbeds: `go run -C tools` starts the generator
// inside the tools module, yet without -dir it writes into package libs under
// the repository root — what every build target runs before compiling. The
// fixture checkout keeps that default path from rewriting the live snapshot
// while another gate shard is embedding it.
func TestRunWritesWherePackageLibsEmbeds(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module "+repo.Module+"\n\ngo 1.26.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, filepath.FromSlash(libsDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	var stdout, stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code != 0 {
		t.Fatalf("run = %d, want 0\n%s", code, stderr.String())
	}
	if want := filepath.Join(dir, snapshotName); !strings.HasPrefix(stdout.String(), "wrote "+want+" (") {
		t.Fatalf("stdout = %q, want the snapshot written to %s", stdout.String(), want)
	}
	got, err := os.ReadFile(filepath.Join(dir, snapshotName))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, fresh(t)) {
		t.Fatalf("%s is not a fresh snapshot after run", snapshotName)
	}
	for _, name := range []string{snapshotGzName, embedNativeName, embedWasmName} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}

// TestRunWritesAnAbsoluteOutputFromOutsideTheRepository: with -dir absolute the
// generator never looks for the repository, so it runs from any directory.
func TestRunWritesAnAbsoluteOutputFromOutsideTheRepository(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-dir", dir}, &stdout, &stderr); code != 0 {
		t.Fatalf("run -dir %s from %s = %d, want 0\n%s", dir, dir, code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(dir, snapshotName)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{snapshotGzName, embedNativeName, embedWasmName} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRunReportsAnUnwritableOutput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	dir := filepath.Join(t.TempDir(), "missing")
	if code := run([]string{"-dir", dir}, &stdout, &stderr); code != 1 {
		t.Fatalf("run = %d, want 1", code)
	}
	if !strings.HasPrefix(stderr.String(), "snapshot: ") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestRunPrintsUsageForHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-h"}, &stdout, &stderr); code != 0 {
		t.Fatalf("run -h = %d, want 0", code)
	}
	if !strings.Contains(stderr.String(), "Usage of snapshot:") || !strings.Contains(stderr.String(), "-dir") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("help should write nothing to stdout, got %q", stdout.String())
	}
}

func TestRunRejectsAnUnknownFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-bogus"}, &stdout, &stderr); code != 2 {
		t.Fatalf("run = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "flag provided but not defined: -bogus") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}
