package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
)

func TestRunCompressesAndTheResultInflates(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "asset.wasm")
	want := bytes.Repeat([]byte("sysml-lsp\x00\x01\x02"), 4096)
	if err := os.WriteFile(input, want, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-q", "11", input}, &stdout, &stderr); code != 0 {
		t.Fatalf("run = %d\n%s", code, stderr.String())
	}
	data, err := os.ReadFile(input + ".br")
	if err != nil {
		t.Fatal(err)
	}
	reader := brotli.NewReader(bytes.NewReader(data))
	got, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("inflated %d bytes, want %d", len(got), len(want))
	}
}

func TestRunWritesTheNamedOutput(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "asset.wasm")
	out := filepath.Join(dir, "asset.br")
	if err := os.WriteFile(input, []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-q", "5", "-o", out, input}, &stdout, &stderr); code != 0 {
		t.Fatalf("run = %d\n%s", code, stderr.String())
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatal(err)
	}
}

func TestRunPrintsUsageForHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-h"}, &stdout, &stderr); code != 0 {
		t.Fatalf("run -h = %d, want 0", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("help wrote to stdout: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "Usage of brotli:") {
		t.Fatalf("help did not print usage: %q", stderr.String())
	}
}

func TestRunRejectsBadInputs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code != 2 {
		t.Fatalf("no input: run = %d, want 2", code)
	}
	if code := run([]string{"-q", "12", "x"}, &stdout, &stderr); code != 2 {
		t.Fatalf("quality 12: run = %d, want 2", code)
	}
	if code := run([]string{filepath.Join(t.TempDir(), "missing")}, &stdout, &stderr); code != 1 {
		t.Fatalf("missing file: run = %d, want 1", code)
	}
}
