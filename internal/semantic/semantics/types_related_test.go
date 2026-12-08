package semantics

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

const typesRelatedSource = `
attribute def I; attribute def Nat :> I; attribute def S; attribute def B; attribute def X; attribute def Y;
attribute def IS unions I, S;
attribute def SI unions S, I;
attribute def IB unions I, B;
attribute def BS unions B, S;
attribute def SB unions S, B;
attribute def XY unions X, Y;
attribute def Nested unions B, IS;
attribute def Deep unions X, Nested;
attribute def Apart unions B, XY;
attribute def Loop unions Back, X;
attribute def Back unions Loop, Y;
`

// Two types are related whichever is asked first: by specialization, by an alternative of a
// union on either side, shared first, later or through a nested union, and not otherwise.
func TestTypesRelatedInEitherOrder(t *testing.T) {
	m, root := buildModel(t, typesRelatedSource)
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"I", "I", true},
		{"I", "Nat", true},
		{"I", "S", false},
		{"IS", "I", true},
		{"IS", "S", true},
		{"IS", "Nat", true},
		{"IS", "B", false},
		{"IS", "SI", true},
		{"IS", "IB", true},
		{"IS", "BS", true},
		{"IS", "SB", true},
		{"IB", "BS", true},
		{"IB", "SB", true},
		{"BS", "SB", true},
		{"IS", "XY", false},
		{"SB", "XY", false},
		{"Nested", "I", true},
		{"Nested", "S", true},
		{"Nested", "X", false},
		{"Nested", "IS", true},
		{"Nested", "SI", true},
		{"Nested", "XY", false},
		{"Deep", "S", true},
		{"Deep", "Nat", true},
		{"Deep", "Y", false},
		{"Deep", "XY", true},
		{"Deep", "Nested", true},
		{"Deep", "SB", true},
		{"Apart", "Y", true},
		{"Apart", "IS", false},
		{"Apart", "Nested", true},
		{"Apart", "Deep", true},
		{"Loop", "X", true},
		{"Loop", "Y", true},
		{"Loop", "S", false},
		{"Loop", "Back", true},
		{"Loop", "XY", true},
		{"Back", "IS", false},
	} {
		a, b := sym(t, root, tc.a), sym(t, root, tc.b)
		if got := m.typesRelated(a, b, nil); got != tc.want {
			t.Errorf("typesRelated(%s, %s) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
		if got := m.typesRelated(b, a, nil); got != tc.want {
			t.Errorf("typesRelated(%s, %s) = %v, want %v", tc.b, tc.a, got, tc.want)
		}
	}
}

// Two disjoint unions nested to a depth are compared pair by pair, each pair once: the walk is
// bounded by the pairs there are, not by the orders they can be reached in.
func TestTypesRelatedComparesEachPairOnce(t *testing.T) {
	const depth = 24
	var src strings.Builder
	for _, side := range []string{"L", "R"} {
		for level := range depth {
			fmt.Fprintf(&src, "attribute def %[1]s%[2]d unions %[1]sLeaf%[2]d, %[1]s%[3]d;\n", side, level, level+1)
			fmt.Fprintf(&src, "attribute def %sLeaf%d;\n", side, level)
		}
		fmt.Fprintf(&src, "attribute def %s%d;\n", side, depth)
	}
	m, root := buildModel(t, src.String())
	comparing := make(map[[2]*symbols.Symbol]bool)
	if m.typesRelated(sym(t, root, "L0"), sym(t, root, "R0"), comparing) {
		t.Error("typesRelated(L0, R0) = true, want false: the unions share no alternative")
	}
	if types := 2*depth + 1; len(comparing) > types*types {
		t.Errorf("compared %d pairs, want at most %d", len(comparing), types*types)
	}
}
