package core

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// New reads the library index the process shares, so what a listing derives over the
// library (element ids, positional names) loads no second copy of it.
func TestNewSharesTheProcessLibrary(t *testing.T) {
	built, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if built.libraryIndex != libs.SharedBase() {
		t.Error("New holds a library index of its own")
	}
}
