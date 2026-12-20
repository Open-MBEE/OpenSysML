package symbols

import "testing"

// A named import binds its element's short name too, and a recursive import the names of
// every namespace below its target: both hide, and are hidden, as name lookup reads them.
func TestWildcardImportBelowAnImportOfAShortNameOrARecursiveOne(t *testing.T) {
	idx := buildIndex(t, map[string]string{"d.sysml": `
		package Q { package <X> Long { part def B; } package Deep { package X { part def C; } } }
		package R { package X { part def E; } }
		package P {
			package X { part def A; }
			package Short { private import Q::Long; package N { public import X::*; } }
			package Apart { private import Q::Long; private import R::X; package N { public import X::*; } }
			package Below { private import Q::Deep::**; private import R::X; package N { public import X::*; } }
			package All { private import Q::**; private import R::X; package N { public import X::*; } }
		}`})
	for fqn, want := range map[string]int{
		"P::Short::N::B": 1,
		"P::Short::N::A": 0,
		"P::Apart::N::A": 1,
		"P::Apart::N::B": 0,
		"P::Apart::N::E": 0,
		"P::Below::N::A": 1,
		"P::Below::N::E": 0,
		"P::Below::N::C": 0,
		"P::All::N::A":   1,
		"P::All::N::E":   0,
	} {
		wantNamed(t, idx, fqn, want)
	}
}
