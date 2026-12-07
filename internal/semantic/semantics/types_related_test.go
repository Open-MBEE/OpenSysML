package semantics

import "testing"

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
