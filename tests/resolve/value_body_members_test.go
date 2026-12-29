package resolve_test

import (
	"strings"
	"testing"
)

// A feature valued by a body expression, with no specialization or direction of its own,
// specializes the value's result, which specializes the body (KerML 8.3.3.3.4
// checkFeatureValuationSpecialization, 8.3.4.8.5
// checkFeatureReferenceExpressionResultSpecialization, 8.4.4.9.3), so a chain through the
// feature reads the body's public members at any depth and through another valued feature.
func TestChainThroughBodyValuedFeatureReadsTheBodysMembers(t *testing.T) {
	got := resolvedWithModel(t, `package N {
	part def Vehicle { part mount; }
	part vehicle : Vehicle {
		mount = { part pin { attribute d = 3; } part clip; private part hidden; };
		withParam = { in k; part q; k };
		viaOther = mount;
	}
	part redefining { :>> vehicle.mount.pin; }
	part subsetting { ref r :> vehicle.mount.pin.d; }
	part second { ref r :> vehicle.mount.clip; }
	part parameterized { ref r :> vehicle.withParam.q; }
	part throughValue { ref r :> vehicle.viaOther.pin; }
	attribute read = vehicle.mount.pin.d;
	part hiddenMember { ref r :> vehicle.mount.hidden; }
	part missingMember { ref r :> vehicle.mount.missing; }
}`)
	want := []string{"unresolved member: hidden", "unresolved member: missing"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics = %q, want %q", got, want)
	}
}

// The valuation implies no specialization for a feature that declares one, is directed, or holds
// the value as a default, so none of them inherits the body's members.
func TestBodyValuedFeatureWithoutValuationSpecializationReadsNoBodyMembers(t *testing.T) {
	got := resolvedWithModel(t, `package N {
	part def Vehicle { part mount; }
	part vehicle : Vehicle {
		typed : Vehicle = { part a; };
		:>> mount = { part b; };
		defaulted default { part c; };
	}
	action act { in directed = { part d; }; }
	part viaTyped { ref r :> vehicle.typed.a; }
	part viaRedefinition { ref r :> vehicle.mount.b; }
	part viaDefault { ref r :> vehicle.defaulted.c; }
	part viaDirected { ref r :> act.directed.d; }
}`)
	want := []string{"unresolved member: a", "unresolved member: b", "unresolved member: c", "unresolved member: d"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics = %q, want %q", got, want)
	}
}
