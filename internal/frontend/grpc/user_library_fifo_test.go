//go:build linux || darwin

package grpc

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestReadUserLibraryRejectsFIFO(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe.sysml"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readUserLibrary(dir); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("expected FIFO refusal, got %v", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := readUserLibraryFile(root, "pipe.sysml", 1024); err == nil {
		t.Fatal("opened FIFO as library text")
	}
}
