package semantics

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A supertype query a guard cuts short memoizes neither its answer nor the implied
// generals derived with it, so no reader finds generals of a partial derivation.
func TestCutShortSupertypesLeaveNoImpliedGenerals(t *testing.T) {
	m, root, r, _ := buildUnresolvedModel(t, "t.sysml", source.KindSysML,
		"package P { part def A { part x; } part def B :> A { part y :>> x; } }")
	pkg := sym(t, root, "P")
	a, b := sym(t, pkg.Scope, "A"), sym(t, pkg.Scope, "B")
	x, y := nested(t, pkg.Scope, "A", "x"), nested(t, pkg.Scope, "B", "y")

	// An assumption about B cuts short every query that reads B's supertypes under it.
	outer := r.Enter()
	m.assumedSupers[b] = assumedSupertypes{types: []*symbols.Symbol{a}, depth: outer}
	m.DirectSupertypes(y)
	delete(m.assumedSupers, b)
	r.Leave()

	if !m.provisionalSupers[y] {
		t.Fatal("the query for y's supertypes was not cut short, so the test exercises nothing")
	}
	if implied, ok := m.impliedSupers[y]; ok {
		t.Errorf("implied generals %v outlive the cut-short query that derived them", implied)
	}
	if got := m.DirectSupertypes(y); len(got) == 0 || got[0] != x || m.provisionalSupers[y] {
		t.Errorf("DirectSupertypes(y) = %v after the cut, want x first and settled", got)
	}
}
