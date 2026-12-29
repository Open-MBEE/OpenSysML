//go:build review_repro

package workspace_repro

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/project"
)

func makeArchive(t *testing.T) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, m := range [][2]string{
		{"P.sysml", "package P { part def A; }\n"},
		{".project.json", `{"name":"P","version":"1.0.0"}`},
		{".meta.json", `{"index":{"P":"P.sysml"},"created":"2026-01-01T00:00:00Z"}`},
	} {
		w, err := zw.Create(m[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(m[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "p.kpar")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// project.ReadFile returns the bytes of an archive member from the process-wide
// archive cache; returning the cached slice lets a caller's mutation corrupt the
// archive every later load of that member reads.
func TestArchiveMemberReadOwnsItsBytes(t *testing.T) {
	archive := makeArchive(t)
	member := project.MemberPath(archive, "P.sysml")
	_, first, err := project.ReadFile(member)
	if err != nil {
		t.Fatal(err)
	}
	orig := append([]byte(nil), first...)
	first[0] = 'X'
	_, second, err := project.ReadFile(member)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(second, orig) {
		t.Fatalf("ReadFile returned the cached archive member slice: after mutating the first result, second read is %q, want %q", second, orig)
	}
}
