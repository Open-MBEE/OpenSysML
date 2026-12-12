// Package privatedir makes the temporary directories a test hands to the manifest registries.
package privatedir

import "os"

// T is what New needs of a *testing.T.
type T interface {
	Helper()
	TempDir() string
	Fatal(args ...any)
}

// New is a t.TempDir only its owner may write, whatever the process's umask:
// the registries refuse a manifest directory others may write, as under umask 002.
func New(t T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil { // #nosec G302 -- a directory needs its owner's search bit
		t.Fatal(err)
	}
	return dir
}
