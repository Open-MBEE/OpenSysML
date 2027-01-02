package resolve

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// A name read elsewhere than where it is written is answered for the scope its reader chose
// and leaves the written name's own answer alone, whichever is read first (KerML §8.2.3.5.4).
func TestANameReadElsewhereNeitherTakesNorLeavesTheWrittenNamesAnswer(t *testing.T) {
	for _, elsewhereFirst := range []bool{false, true} {
		idx := indexOf(t, map[string]string{
			"a.sysml": `package P { attribute x; part a { attribute x; } }`,
		})
		r := New(idx)
		declaring := scopeOf(t, idx.DocumentRoot("a.sysml"), "P")
		written := scopeOf(t, declaring, "a")
		name := qn(false, "x")
		read := func(scope *symbols.Scope, elsewhere bool) *symbols.Scope {
			t.Helper()
			var sym *symbols.Symbol
			var ok bool
			if elsewhere {
				r.Elsewhere(func() { sym, ok = r.ResolveQualified(scope, name) })
			} else {
				sym, ok = r.ResolveQualified(scope, name)
			}
			if !ok {
				t.Fatalf("elsewhere first %v: x did not resolve (elsewhere %v)", elsewhereFirst, elsewhere)
			}
			return sym.OwnerScope
		}
		for round := 0; round < 2; round++ {
			for _, elsewhere := range []bool{elsewhereFirst, !elsewhereFirst} {
				scope := written
				if elsewhere {
					scope = declaring
				}
				if got := read(scope, elsewhere); got != scope {
					t.Errorf("elsewhere first %v, round %d: x read elsewhere (%v) is %s's, want the x of the scope read in",
						elsewhereFirst, round, elsewhere, symbols.FQNOf(got.Owner()))
				}
			}
		}
		if len(r.Diagnostics) != 0 {
			t.Errorf("elsewhere first %v: %v", elsewhereFirst, r.Diagnostics)
		}
	}
}

func TestAQualifiedCallReadElsewhereKeepsItsOverloads(t *testing.T) {
	idx := indexOf(t, map[string]string{
		"a.sysml": `package P { package L { calc def f { in x : ScalarValues::Integer; } calc def f { in x : ScalarValues::String; } } }`,
	})
	r := New(idx)
	scope := scopeOf(t, idx.DocumentRoot("a.sysml"), "P")
	name := qn(false, "L", "f")
	var elsewhere []*symbols.Symbol
	r.Elsewhere(func() { elsewhere = r.InvocationCandidates(scope, name) })
	if written := r.InvocationCandidates(scope, name); len(elsewhere) != 2 || len(written) != 2 {
		t.Errorf("L::f names %d declarations read elsewhere and %d where it is written, want 2 and 2", len(elsewhere), len(written))
	}
}
