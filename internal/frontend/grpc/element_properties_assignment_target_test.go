package grpc

import (
	"slices"
	"testing"
)

// TestElementPropertiesReadChainedAssignmentTarget pins that the target parameter of
// `assign p.q := v;` owns the chain's base through a FeatureValue, and that the
// assignment's written target names what follows the base without owning it again.
func TestElementPropertiesReadChainedAssignmentTarget(t *testing.T) {
	r := parseForElementProperties(t, `package R {
    part def PQ { attribute q; part r { attribute s; } }
    action def A {
        part p : PQ;
        in v;
        action two assign p.q := v;
        action three assign p.r.s := v;
        action one assign v := 1;
    }
}`)
	described := func(id, property string) []string {
		out := []string{}
		for _, value := range r.property(id, property).GetValues() {
			out = append(out, value.GetElement().GetId()+" "+value.GetElement().GetMetaclass())
		}
		return out
	}
	expect := func(id, property string, want ...string) {
		t.Helper()
		if want == nil {
			want = []string{}
		}
		if got := described(id, property); !slices.Equal(got, want) {
			t.Errorf("%s: %s =\n  %v\nwant\n  %v", id, property, got, want)
		}
	}
	const (
		two   = "R__A__two"
		three = "R__A__three"
		one   = "R__A__one"
	)
	for _, node := range []string{two, three} {
		target := node + "_ptargetParameter"
		base := target + "_pvalue"
		expect(target, "ownedRelationship",
			base+"_om FeatureValue",
			target+"_ptargetFeature_om FeatureMembership")
		expect(target, "ownedElement",
			base+" FeatureReferenceExpression",
			target+"_ptargetFeature ReferenceUsage")
		expect(base, "referent", "R__A__p PartUsage")
		expect(base, "owner", target+" ReferenceUsage")
		expect(base, "owningMembership", base+"_om FeatureValue")
		expect(base+"_om", "value", base+" FeatureReferenceExpression")
		expect(base+"_om", "featureWithValue", target+" ReferenceUsage")
	}
	// One feature after the base is a Membership the assignment owns, as the pilot exports it
	// (SysML.xtext FeatureChainMember).
	expect(two, "ownedRelationship",
		two+"_ptargetParameter_om ParameterMembership",
		two+"_ptarget Membership",
		two+"_pvalueParameter_om ParameterMembership")
	expect(two+"_ptarget", "memberElement", "R__PQ__q AttributeUsage")
	expect(two+"_ptarget", "membershipOwningNamespace", two+" AssignmentActionUsage")
	// Two features after the base are a chain Feature the assignment owns.
	expect(three, "ownedRelationship",
		three+"_ptargetParameter_om ParameterMembership",
		three+"_ptarget_om OwningMembership",
		three+"_pvalueParameter_om ParameterMembership")
	expect(three+"_ptarget_om", "ownedMemberElement", three+"_ptarget Feature")
	expect(three+"_ptarget", "ownedRelationship",
		three+"_ptarget_pfc0 FeatureChaining",
		three+"_ptarget_pfc1 FeatureChaining")
	expect(three+"_ptarget", "chainingFeature", "R__PQ__r PartUsage", "R__PQ__r__s AttributeUsage")
	// An unchained target has no base: its parameter owns only the feature it nests.
	expect(one+"_ptargetParameter", "ownedRelationship", one+"_ptargetParameter_ptargetFeature_om FeatureMembership")
	expect(one+"_ptarget", "memberElement", "R__A__v ReferenceUsage")
}
