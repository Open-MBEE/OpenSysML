package sessiontools

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
)

func TestWriteWitnessConfinedToWorkspaceRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()

	m, err := NewManager(root, func() (*repl.Session, error) {
		return repl.NewSession(), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.CloseAll)

	// Writing a witness into a new subdirectory inside the workspace root succeeds with 0600.
	inSub := filepath.Join(root, "witnesses", "a.violation-1.witness")
	if err := m.WriteWitness(inSub, "witness-body\n"); err != nil {
		t.Fatalf("WriteWitness inside root: %v", err)
	}
	got, err := os.ReadFile(inSub)
	if err != nil || string(got) != "witness-body\n" {
		t.Fatalf("read written witness = %q, %v; want %q", got, err, "witness-body\n")
	}
	if info, err := os.Lstat(inSub); err != nil {
		t.Fatalf("lstat written witness: %v", err)
	} else if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("witness mode = %04o, want 0600", perm)
	}

	// Writing to an existing or dangling leaf symlink replaces the link without following it.
	target := filepath.Join(root, "keep.txt")
	if err := os.WriteFile(target, []byte("original\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	leafLink := filepath.Join(root, "leaf.witness")
	if err := os.Symlink(target, leafLink); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := m.WriteWitness(leafLink, "replaced\n"); err != nil {
		t.Fatalf("WriteWitness over leaf symlink: %v", err)
	}
	if info, err := os.Lstat(leafLink); err != nil {
		t.Fatalf("lstat replaced leaf: %v", err)
	} else if info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0o600 {
		t.Fatalf("replaced leaf mode = %v, want regular 0600", info.Mode())
	}
	if gotTarget, err := os.ReadFile(target); err != nil || string(gotTarget) != "original\n" {
		t.Fatalf("symlink target was modified: %q, %v", gotTarget, err)
	}

	danglingLink := filepath.Join(root, "dangling.witness")
	danglingTarget := filepath.Join(root, "nonexistent.txt")
	if err := os.Symlink(danglingTarget, danglingLink); err != nil {
		t.Fatalf("symlink dangling: %v", err)
	}
	if err := m.WriteWitness(danglingLink, "fresh\n"); err != nil {
		t.Fatalf("WriteWitness over dangling leaf symlink: %v", err)
	}
	if info, err := os.Lstat(danglingLink); err != nil {
		t.Fatalf("lstat replaced dangling leaf: %v", err)
	} else if info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0o600 {
		t.Fatalf("replaced dangling leaf mode = %v, want regular 0600", info.Mode())
	}
	if _, err := os.Lstat(danglingTarget); !os.IsNotExist(err) {
		t.Fatalf("dangling symlink target was created: %v", err)
	}

	// Writing directly outside the workspace root is refused.
	outFile := filepath.Join(outside, "escape.witness")
	if err := m.WriteWitness(outFile, "nope\n"); err == nil {
		t.Fatal("WriteWitness outside root succeeded; want refusal")
	}
	if _, err := os.Stat(outFile); !os.IsNotExist(err) {
		t.Fatalf("outside witness file exists after refusal: %v", err)
	}

	// Retargeting an in-root witness directory to a symlink outside the root
	// (TOCTOU after %check-witness passed the guard) is refused by os.Root.
	linkDir := filepath.Join(root, "retargeted")
	if err := os.Symlink(outside, linkDir); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	escaped := filepath.Join(linkDir, "toctou.witness")
	if err := m.WriteWitness(escaped, "nope\n"); err == nil {
		t.Fatal("WriteWitness through symlinked witness dir succeeded; want refusal")
	}
	if _, err := os.Stat(filepath.Join(outside, "toctou.witness")); !os.IsNotExist(err) {
		t.Fatalf("symlink-escaped witness file exists: %v", err)
	}
}
