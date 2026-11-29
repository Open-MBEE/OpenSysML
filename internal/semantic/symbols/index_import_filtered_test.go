package symbols

import "testing"

// Whether a filtered import brings a name is the semantic model's to answer, so a
// wildcard import whose target a filtered import may bring is left to name lookup:
// the index neither takes the filtered candidate as hiding another nor seeks past it.
// It registers nothing name lookup reads (LookupQualifiedFrom), and a reader of the
// index alone finds the members of every namespace the target may name.
func TestWildcardImportBelowAFilteredImportIsLeftToNameLookup(t *testing.T) {
	idx := buildIndex(t, map[string]string{"d.sysml": `
		package Meta { metadata def T; }
		package Q { package X { part def B; } }
		package R { package X { part def E; } }
		package U { part def H; }
		package P {
			package X { part def A; }
			package Beside { private import Q::*[@Meta::T]; private import R::X; package N { public import X::*; } }
			package Member { private import Q::*; private import R::X; filter @Meta::T; package N { public import X::*; } }
			package Named { private import R::X; filter @Meta::T; package N { public import X::*; public import U::*; } }
			package Plain { private import Q::*; private import R::X; package N { public import X::*; } }
			package Onward { public import Named::N::*; }
		}`})
	for fqn, candidates := range map[string]int{
		"P::Beside::N::A": 1,
		"P::Beside::N::B": 1,
		"P::Beside::N::E": 1,
		"P::Member::N::A": 1,
		"P::Member::N::B": 1,
		"P::Member::N::E": 1,
		"P::Named::N::A":  1,
		"P::Named::N::E":  1,
		// An import beside one a filter decides is left with it.
		"P::Named::N::H": 1,
		// What a resolved import takes of such a namespace is carried onward.
		"P::Onward::A":   1,
		"P::Onward::E":   1,
		"P::Onward::H":   1,
		"P::Named::N::B": 0,
	} {
		if got := len(idx.LookupQualifiedFrom(fqn, "")); got != 0 {
			t.Errorf("LookupQualifiedFrom(%s) = %d symbols, want none for name lookup to read", fqn, got)
		}
		wantNamed(t, idx, fqn, candidates)
	}
	// Two namespaces under one name hide each other whatever a filter says: no candidates.
	wantNamed(t, idx, "P::Plain::N::A", 1)
	wantNamed(t, idx, "P::Plain::N::B", 0)
	wantNamed(t, idx, "P::Plain::N::E", 0)
}

// The candidates follow the index: a model over a library gives the library's
// import candidates once its filter decides the target, and takes them back with
// the document, leaving the library's own index as it was.
func TestImportCandidatesFollowAnOverlay(t *testing.T) {
	base := frozenBase(t, map[string]string{"base.sysml": `
		package Meta { metadata def T; }
		package R { package X { part def E; } }
		package P { package X { part def A; } }`})
	over := NewOverlay(base)
	const user = "user.sysml"
	for range 2 {
		addDoc(t, over, user, "package P2 { private import P::*; package K { private import R::X; filter @Meta::T; package N { public import X::*; } } }")
		over.ExpandWildcardImports()
		wantNamed(t, over, "P2::K::N::A", 1)
		wantNamed(t, over, "P2::K::N::E", 1)
		over.RemoveDocument(user)
		over.ExpandWildcardImports()
		wantNamed(t, over, "P2::K::N::A", 0)
		wantNamed(t, over, "P2::K::N::E", 0)
		wantNamed(t, base, "P2::K::N::A", 0)
	}
}
