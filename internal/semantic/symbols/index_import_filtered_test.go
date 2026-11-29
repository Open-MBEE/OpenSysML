package symbols

import "testing"

// Whether a filtered import brings a name is the semantic model's to answer, so a
// wildcard import whose target a filtered import may bring is left to name lookup:
// the index neither takes the filtered candidate as hiding another nor seeks past it.
// It registers nothing name lookup reads (LookupQualifiedFrom), and a reader of the
// index alone is answered by name lookup for each name such a namespace may hold.
func TestWildcardImportBelowAFilteredImportIsLeftToNameLookup(t *testing.T) {
	asked := answerLeftNamesWithTheirNamespace(t)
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
	left := map[string]int{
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
	}
	for fqn, candidates := range left {
		if got := len(idx.LookupQualifiedFrom(fqn, "")); got != 0 {
			t.Errorf("LookupQualifiedFrom(%s) = %d symbols, want none for name lookup to read", fqn, got)
		}
		wantNamed(t, idx, fqn, candidates)
		if candidates != 0 && !(*asked)[fqn] {
			t.Errorf("LookupQualified(%s) did not ask name lookup", fqn)
		}
	}
	// Two namespaces under one name hide each other whatever a filter says: the index
	// registers what the import brings, and name lookup is not asked.
	wantNamed(t, idx, "P::Plain::N::A", 1)
	wantNamed(t, idx, "P::Plain::N::B", 0)
	wantNamed(t, idx, "P::Plain::N::E", 0)
	for fqn := range *asked {
		if left[fqn] == 0 {
			t.Errorf("name lookup was asked for %s, which the index did not leave to it", fqn)
		}
	}
}

// answerLeftNamesWithTheirNamespace registers for the test a name lookup answering
// each name with the namespace it is asked below, and returns the names it was asked.
// It reads its index as name lookup does, which must not ask name lookup again.
func answerLeftNamesWithTheirNamespace(t *testing.T) *map[string]bool {
	t.Helper()
	asked := map[string]bool{}
	replaced := RegisterNameLookup(func(view *Index) NameLookup {
		return func(ns *Symbol, name string) []*Symbol {
			fqn := joinFQN(view.GetFQN(ns), name)
			if got := view.LookupQualified(fqn); len(got) != 0 {
				t.Errorf("name lookup reads %d symbols under %s, want the registered ones alone", len(got), fqn)
			}
			asked[fqn] = true
			return []*Symbol{ns}
		}
	})
	t.Cleanup(func() { RegisterNameLookup(replaced) })
	return &asked
}

// The names left to name lookup follow the index: a model over a library leaves the
// names its filter decides, and takes them back with the document, leaving the
// library's own index as it was.
func TestNamesLeftToLookupFollowAnOverlay(t *testing.T) {
	answerLeftNamesWithTheirNamespace(t)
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
