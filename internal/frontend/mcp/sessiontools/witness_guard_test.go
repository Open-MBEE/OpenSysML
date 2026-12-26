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

	// Writing a witness into a new subdirectory inside the workspace root succeeds.
	inSub := filepath.Join(root, "witnesses", "a.violation-1.witness")
	if err := m.WriteWitness(inSub, "witness-body\n"); err != nil {
		t.Fatalf("WriteWitness inside root: %v", err)
	}
	got, err := os.ReadFile(inSub)
	if err != nil || string(got) != "witness-body\n" {
		t.Fatalf("read written witness = %q, %v; want %q", got, err, "witness-body\n")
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
