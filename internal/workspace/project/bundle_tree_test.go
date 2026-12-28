package project

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A tree reads through the handle it holds on the project directory, not by
// path: what is put at the path after it was opened is not what it reads.
func TestTreeReadsThroughItsHandle(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" || runtime.GOOS == "js" {
		t.Skip("an open directory cannot be renamed, or is tracked by name")
	}
	base := t.TempDir()
	proj := filepath.Join(base, "proj")
	write := func(dir, text string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "Own.sysml"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(proj, "package Checked {}\n")
	tr, err := openTree(proj)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tr.root.Close() }()
	if err := os.Rename(proj, filepath.Join(base, "moved")); err != nil {
		t.Fatal(err)
	}
	write(proj, "package Swapped {}\n")
	got, err := tr.readFile(filepath.Join(tr.path, "Own.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "package Checked {}\n" {
		t.Fatalf("read %q, the file put at the path after the directory was opened", got)
	}
	entries, err := tr.readDir(tr.path)
	if err != nil || len(entries) != 1 {
		t.Fatalf("readDir = %v, %v", entries, err)
	}
}
