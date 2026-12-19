package semantics

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

const positionalClaimsSource = `
calc def G { in a; in s; }
calc def N { in p; in b; }
calc def ByPosition :> G, N { in z; }
calc def ByClause :> G, N { in z :>> s; }
calc def ClauseAndPosition :> G, N { in z :>> a; }
calc def Second :> G, N { in :>> a; in y :>> b; }
calc def Turned :> G, N { out z; }
`

// An owned parameter takes its position in each general none of whose parameters its
// clauses name, which is what the signature leaves out of the inherited ones (KerML 7.4.7.2).
func TestImplicitParameterRedefinitionsFollowTheSignature(t *testing.T) {
	m, root := buildModel(t, positionalClaimsSource)
	a, s := parameterOf(t, root, "G", "a"), parameterOf(t, root, "G", "s")
	p, b := parameterOf(t, root, "N", "p"), parameterOf(t, root, "N", "b")
	for _, tc := range []struct {
		owner, name string
		want        []*symbols.Symbol
	}{
		{"ByPosition", "z", []*symbols.Symbol{a, p}},
		{"ByClause", "z", []*symbols.Symbol{p}},
		{"ClauseAndPosition", "z", []*symbols.Symbol{p}},
		{"Second", "y", []*symbols.Symbol{s}},
		{"Turned", "z", nil},
	} {
		if got := m.ImplicitParameterRedefinitions(parameterOf(t, root, tc.owner, tc.name)); !slices.Equal(got, tc.want) {
			t.Errorf("ImplicitParameterRedefinitions(%s::%s) = %v, want %v", tc.owner, tc.name, got, tc.want)
		}
	}
	if got := m.ImplicitParameterRedefinitions(a); got != nil {
		t.Errorf("a parameter of a calc with no general claims nothing, got %v", got)
	}
	// What a parameter claims, by clause or by position, the signature does not list.
	listed := m.SignatureParametersOf(sym(t, root, "ClauseAndPosition"))
	if len(listed) != 3 || listed[1].Symbol != s || listed[2].Symbol != b {
		t.Errorf("ClauseAndPosition's signature = %v, want z, s, b", listed)
	}
}
