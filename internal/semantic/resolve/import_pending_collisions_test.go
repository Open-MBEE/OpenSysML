package resolve

import "testing"

// What a namespace's imports hide, read while one of them was still being resolved,
// is read again once it has resolved: the two `X` hide each other, so the wildcard
// import below names the outer one whatever was resolved first.
func TestImportBelowNamesHiddenOnceTheirImportResolved(t *testing.T) {
	r := resolveDoc(t, "d.sysml", `
		package Q { package Deep { package Mid { package X { part def QA; } } } }
		package R { package X { part def RA; } }
		package P {
			package X { part def PA; }
			package K {
				private import Q::Deep::**; private import R::X;
				package N { public import X::*; part n : X::PA; }
			}
		}
	`)
	n := scopeNamed(t, r, "d.sysml", "N")
	target, ok := r.importTargetOf(n, r.scopeImports(n)[0])
	if !ok || r.registeredFQN(target) != "P::X" {
		t.Fatalf("N's import names %v (found %v), want P::X", target, ok)
	}
}
