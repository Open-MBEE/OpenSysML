package passes

import (
	"slices"
	"testing"
)

// errorLines are the lines of src's diagnostics of one code, analyzed over the standard library.
func errorLines(t *testing.T, src, code string) []int {
	t.Helper()
	return slices.Compact(w8dLines(t, src, code))
}

// A usage specializing a feature that states no type inherits the type that feature's kind
// implies, and its own kind must take it, as the pilot reports it.
func TestUsageKindAgainstAnUntypedFeaturesImpliedType(t *testing.T) {
	src := `package K {
	item sib;
	part psib;
	attribute mass;
	action act;
	port prt;
	attribute a1 :> sib;
	attribute a3 ::> psib;
	item i1 :> mass;
	part p1 :> mass;
	action x1 :> sib;
	port q1 :> mass;
	item i2 :> sib;
	item i3 :> psib;
	attribute a4 :> mass;
	action x2 :> act;
	port q2 :> prt;
	item i4 :> act;
	ref r1 :> mass;
	attribute a5 :> i2;
	part p2 :> sib;
	part def Q { item own; }
	part def P :> Q { attribute a6 :>> own; }
}`
	if got, want := errorLines(t, src, "usage-typing"), []int{7, 8, 9, 10, 11, 12, 20, 23}; !slices.Equal(got, want) {
		t.Errorf("usage-typing at lines %v, want %v", got, want)
	}
}

// An end a connector declares redefines by position the end its general declares, so the
// library's `source` and `target` are no longer members of it, as the pilot resolves them.
func TestDeclaredEndHidesTheLibraryEndItRedefinesByPosition(t *testing.T) {
	src := `package H { item def Fuel; part def W;
	abstract flow def Haul { end src; end dst; item reserve; }
	abstract flow def Carry { item cargo; }
	connection def C { end a : W; end b : W; ref z :> source; }
	connection def C3 :> C { ref y :> target; }
	interface def I { end p; end q; ref z :> source; }
	allocation def A { end p; end q; ref z :> source; }
	flow def H3 :> Haul { item z :> source; }
	part def P { part a { out o : Fuel; } part b { in i : Fuel; } part w1 : W; part w2 : W;
		flow f1 : Haul of :> source from a.o to b.i;
		flow f2 : Haul of :> reserve from a.o to b.i;
		flow f3 : Carry of :> source from a.o to b.i;
		flow f4 of :> source from a.o to b.i;
		flow f5 : Haul of :> src from a.o to b.i;
		flow f6 : Haul from a.o to b.i { item z :> source; }
		flow f9 : Haul of :> payload from a.o to b.i;
		connection c1 : C connect w1 to w2 { ref y :> source; }
		connection c2 connect w1 to w2 { ref z :> source; }
		connection c3 { end x ::> w1; end y ::> w2; ref z :> source; }
	}
}`
	if got, want := errorLines(t, src, "unresolved"), []int{4, 5, 6, 7, 8, 10, 15, 17, 19}; !slices.Equal(got, want) {
		t.Errorf("unresolved at lines %v, want %v", got, want)
	}
}
