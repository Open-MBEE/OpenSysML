package repl

import "testing"

// The typed submissions are one document: a root-level import typed on its own
// reaches the submissions after it, so a later one uses the bare name.
func TestRootImportReachesLaterSubmissions(t *testing.T) {
	s := NewSession()
	for _, src := range []string{
		"package Lib { part def Engine; }",
		"private import Lib::*;",
		"part e : Engine;",
	} {
		if r := s.Submit(src); len(r.Diagnostics) != 0 {
			t.Fatalf("%q: diagnostics %v, want none", src, r.Diagnostics)
		}
	}
	// Without the import the bare name does not resolve.
	bare := NewSession()
	bare.Submit("package Lib { part def Engine; }")
	if r := bare.Submit("part e : Engine;"); len(r.Diagnostics) == 0 {
		t.Fatal("Engine resolves with no import of Lib")
	}
}
