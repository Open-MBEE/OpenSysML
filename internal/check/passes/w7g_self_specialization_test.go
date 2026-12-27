package passes

import "testing"

// A usage subsetting itself is a one-element specialization cycle: the graph
// drops the edge, so the check has to read the declaration. `redefines n` with
// nothing to redefine is an unresolved reference instead, at the name tier.
func TestW7GUsageSubsettingItselfIsACycle(t *testing.T) {
	for _, src := range []string{
		"package C { part p4 :> p4; }",
		"package C { part p4 subsets p4; }",
		"package C { attribute a :> a; }",
	} {
		if !hasCode(constraintDiags(t, src), "specialization-cycle") {
			t.Fatalf("expected a specialization cycle for %q", src)
		}
	}
}

// A same-named redefinition targets the *inherited* feature; a same-named
// subsetting shadowing one names itself, which the pilot accepts. Both stay silent.
func TestW7GRedefiningAnInheritedFeatureIsNotACycle(t *testing.T) {
	for _, src := range []string{
		"package I { part def A { part x; } part def B :> A { part x :> x; } }",
		"package I { part def A { part x; } part def B :> A { part x redefines x; } }",
		"package I { part def A { part x; } part def B :> A { part y :> x; } }",
	} {
		if hasCode(constraintDiags(t, src), "specialization-cycle") {
			t.Fatalf("unexpected specialization cycle for %q", src)
		}
	}
}

// A usage with no name of its own borrows the name of the feature it redefines, so a subsetting
// spelling that name targets the feature, not the usage: the pilot accepts each of these.
func TestW7GSubsettingTheFeatureAnUnnamedUsageRedefinesIsNotACycle(t *testing.T) {
	const flows = "action a { out o : F; } action b { in i : F; } "
	for _, src := range []string{
		"package U { item def F; part def P { item q : F; part x { item :>> q :> q; } } }",
		"package U { item def F; part def P { item q : F; part x { item :> q :>> q; } } }",
		"package U { item def F; part def P { item q : F; " + flows + "flow f of :> q redefines q from a.o to b.i; } }",
		"package U { item def F; part def P { item q : F; " + flows + "flow f of :>> q :> q : F from a.o to b.i; } }",
	} {
		if diags := constraintDiags(t, src); len(diags) != 0 {
			t.Errorf("unexpected diagnostics for %q: %v", src, diags)
		}
	}
}
