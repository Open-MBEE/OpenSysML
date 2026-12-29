//go:build review_repro

package workspace_repro

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/project"
)

// A symlinked model file is loaded by ModelFiles/Expand but silently omitted
// from Bundle when no .meta.json exists: the archive changes what the project
// means without an error. Bundle must either include it or refuse naming it.
func TestBundleDoesNotSilentlyDropASymlinkedModelFile(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(root, "Outside.sysml")
	if err := os.WriteFile(outside, []byte("package Outside { part def O; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(root, "proj")
	if err := os.MkdirAll(proj, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, ".project.json"), []byte(`{"name":"P","version":"1.0.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "Own.sysml"), []byte("package P { part def A; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(proj, "Linked.sysml")); err != nil {
		t.Skip(err)
	}
	files, err := project.ModelFiles(proj)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range files {
		found = found || filepath.Base(f) == "Linked.sysml"
	}
	if !found {
		t.Fatalf("ModelFiles omitted the symlinked model file: %v", files)
	}

	archive, _, err := project.Bundle(proj)
	if err != nil {
		if !strings.Contains(err.Error(), "Linked.sysml") {
			t.Fatalf("Bundle refused without naming the symlinked file: %v", err)
		}
		return
	}
	a, err := project.ParseArchive("p.kpar", archive)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range a.Names() {
		if name == "Linked.sysml" {
			return
		}
	}
	t.Fatalf("Bundle silently omitted the symlinked model file Linked.sysml: archive members are %v", a.Names())
}

// A project directory reached through a symlink loads with ModelFiles, but
// Bundle's WalkDir does not follow the root link and produces an empty archive
// that fails to parse with a misleading missing-.project.json error.
func TestBundleFollowsASymlinkedProjectDirectory(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.MkdirAll(real, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, ".project.json"), []byte(`{"name":"P","version":"1.0.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "P.sysml"), []byte("package P { part def A; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	archive, _, err := project.Bundle(link)
	if err != nil {
		t.Fatalf("Bundle of a symlinked project directory failed: %v", err)
	}
	a, err := project.ParseArchive("p.kpar", archive)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Names()) == 0 {
		t.Fatal("Bundle produced an empty archive")
	}
	found := false
	for _, name := range a.Names() {
		found = found || name == "P.sysml"
	}
	if !found {
		t.Fatalf("Bundle of a symlinked project directory omitted P.sysml: %v", a.Names())
	}
}
