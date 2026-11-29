package symbols

import "testing"

// Whether a filtered import brings a name is the semantic model's to answer, so a
// wildcard import whose target a filtered import may bring is left to name lookup:
// the index neither takes the filtered candidate as hiding another nor seeks past it.
func TestWildcardImportBelowAFilteredImportIsLeftToNameLookup(t *testing.T) {
	idx := buildIndex(t, map[string]string{"d.sysml": `
		package Meta { metadata def T; }
		package Q { package X { part def B; } }
		package R { package X { part def E; } }
		package P {
			package X { part def A; }
			package Beside { private import Q::*[@Meta::T]; private import R::X; package N { public import X::*; } }
			package Member { private import Q::*; private import R::X; filter @Meta::T; package N { public import X::*; } }
			package Named { private import R::X; filter @Meta::T; package N { public import X::*; } }
			package Plain { private import Q::*; private import R::X; package N { public import X::*; } }
		}`})
	for fqn, want := range map[string]int{
		"P::Beside::N::A": 0,
		"P::Beside::N::B": 0,
		"P::Beside::N::E": 0,
		"P::Member::N::A": 0,
		"P::Member::N::B": 0,
		"P::Member::N::E": 0,
		"P::Named::N::A":  0,
		"P::Named::N::E":  0,
		"P::Plain::N::A":  1,
	} {
		wantNamed(t, idx, fqn, want)
	}
}
