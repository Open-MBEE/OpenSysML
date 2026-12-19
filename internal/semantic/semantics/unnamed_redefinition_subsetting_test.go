package semantics

import "testing"

// An unnamed usage that subsets and redefines one feature specializes that feature by both: the
// name it borrows from the redefinition does not turn the subsetting on itself.
func TestUnnamedUsageSubsetsTheFeatureItRedefines(t *testing.T) {
	m, root := buildModel(t, `package U {
		item def F;
		part def P {
			item q : F;
			part x { item :> q :>> q; }
			action a { out o : F; }
			action b { in i : F; }
			flow f of :>> q :> q from a.o to b.i;
		}
	}`)
	p := nested(t, sym(t, root, "U").Scope, "P")
	q := nested(t, p.Scope, "q")
	for _, owner := range []string{"x", "f"} {
		member := nested(t, nested(t, p.Scope, owner).Scope, "q")
		if member == q {
			t.Fatalf("%s::q is P::q itself", owner)
		}
		for _, rel := range RelationshipsOf(member) {
			if target := m.GeneralizationTargetOf(member, rel); Generalizes(member, rel.Kind) && target != q {
				t.Errorf("%s::q %v targets %v, want P::q", owner, rel.Kind, target)
			}
		}
	}
}
