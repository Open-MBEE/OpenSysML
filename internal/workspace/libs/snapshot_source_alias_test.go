package libs_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// Source.Read returns bytes a caller may own, and SharedLibrary's source keeps
// the bytes it built the index from, so it answers with a copy of them.
func TestSharedLibrarySourceReadOwnsItsBytes(t *testing.T) {
	dir := t.TempDir()
	orig := []byte("package Lib { part def A; }\n")
	if err := os.WriteFile(filepath.Join(dir, "Lib.sysml"), orig, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(libs.LibraryPathEnvVar, dir)

	_, src := libs.SharedLibrary()
	name := src.List()[0]
	data, err := src.Read(name)
	if err != nil {
		t.Fatal(err)
	}
	data[0] = 'X'
	again, err := src.Read(name)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, orig) {
		t.Fatalf("SharedLibrary source.Read returned an internal slice: after mutating the first result, re-read is %q, want %q", again, orig)
	}
}
