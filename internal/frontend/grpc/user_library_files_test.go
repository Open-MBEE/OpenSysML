package grpc

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReadUserLibrarySortsRelativeSlashPathsAndDetectsLanguages(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("z/last.kerml", "package Last;")
	write("a/first.sysml", "package First;")
	write("skip.txt", "ignored")

	got, err := readUserLibrary(dir)
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []string{"a/first.sysml", "z/last.kerml"}
	wantLanguages := []string{"sysml", "kerml"}
	if len(got) != len(wantNames) {
		t.Fatalf("loaded %d files, want %d", len(got), len(wantNames))
	}
	for i, input := range got {
		if input.name != wantNames[i] || input.language != wantLanguages[i] || input.content == "" {
			t.Errorf("input %d = {name:%q language:%q content:%q}", i, input.name, input.language, input.content)
		}
	}
}

func TestReadUserLibraryRejectsEmptyOrInvalidDirectory(t *testing.T) {
	if _, err := readUserLibrary(""); err == nil {
		t.Fatal("empty path succeeded")
	}
	if _, err := readUserLibrary(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing path succeeded")
	}
	if _, err := readUserLibrary(t.TempDir()); err == nil {
		t.Fatal("empty directory succeeded")
	}
	file := filepath.Join(t.TempDir(), "file.sysml")
	if err := os.WriteFile(file, []byte("package P;"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readUserLibrary(file); err == nil {
		t.Fatal("file path succeeded")
	}
}

func TestReadUserLibraryRejectsSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks may require elevated privileges on Windows")
	}
	root, outside := t.TempDir(), t.TempDir()
	secret := filepath.Join(outside, "outside.sysml")
	if err := os.WriteFile(secret, []byte("package Outside;"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(root, "escape.sysml")); err != nil {
		t.Fatal(err)
	}
	if _, err := readUserLibrary(root); err == nil {
		t.Fatal("symlink escaping the library root was read")
	}
}

func TestReadUserLibraryByteLimits(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.sysml", "b.kerml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("1234"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := readUserLibraryWithLimits(dir, 4, 8); err != nil || len(got) != 2 {
		t.Fatalf("at limit: %v, %v", got, err)
	}
	for _, tc := range []struct {
		file, total int64
		want        string
	}{{3, 8, "per-file"}, {4, 7, "total"}} {
		if _, err := readUserLibraryWithLimits(dir, tc.file, tc.total); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("want %s limit, got %v", tc.want, err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := readUserLibraryFile(root, "a.sysml", 3); err == nil {
		t.Fatal("read beyond remaining budget")
	}
}
