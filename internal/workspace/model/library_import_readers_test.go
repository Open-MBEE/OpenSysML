package model

import "testing"

// namedCounts checks how many elements each qualified name reads as over the workspace.
func namedCounts(t *testing.T, ws *Workspace, label string, want map[string]int) {
	t.Helper()
	err := ws.Read(func(r *Reading) error {
		for name, count := range want {
			if got := r.Index().LookupUniqueCandidates(name); len(got) != count {
				t.Errorf("%s: %s names %d elements, want %d", label, name, len(got), count)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A namespace that publicly imports the members of a quoted namespace spelled as its own
// qualified name brings them under that name; without the import it holds none of them.
func TestPublicImportOfANamespaceOfTheSameSpellingIsRead(t *testing.T) {
	for _, root := range []string{"ScalarValues", "Model"} {
		for imported, count := range map[string]int{"public import " + root + "::'A::B'::*;": 1, "": 0} {
			ws := NewWorkspace()
			ws.Open("file:///a.sysml", []byte("package "+root+" { package 'A::B' { part def y; } package A { package B { "+imported+" } } }"), 1)
			namedCounts(t, ws, root+" "+imported, map[string]int{root + "::A::B::y": count, root + "::'A::B'::y": 1})
		}
	}
}

// An imported short name is read under a quoted namespace whose name spells the
// importing path of the member's own name holding `::`.
func TestImportedShortNameUnderAQuotedNamespaceIsRead(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///a.sysml", []byte("package P { part def <s> 'N::x'; } package 'P::N' { public import P::*; }"), 1)
	namedCounts(t, ws, "quoted importer", map[string]int{"'P::N'::s": 1, "'P::N'::'N::x'": 1, "P::s": 1})
}
