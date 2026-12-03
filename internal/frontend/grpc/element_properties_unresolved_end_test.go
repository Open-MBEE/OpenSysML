package grpc

import "testing"

// A succession or connection with an end that does not resolve answers none of relatedFeature,
// sourceFeature and targetFeature, rather than the ends that did resolve.
func TestElementPropertiesUnresolvedConnectorEndIsUnanswered(t *testing.T) {
	r := parseForElementPropertiesWithErrors(t, `package P {
	action def A { action b; action c; first missing; then b; first b then c; first c then gone; succession s first absent then c; }
	part def W { part a; part b; connect missing to b; connect a to b; }
	state def S { state s1; state s2; transition t1 first s1 then s2; transition t2 first s1 then nope; transition t3 first nope then s2; }
}`)
	for _, tc := range []struct {
		owner    string
		answered []bool
	}{
		{"P::A", []bool{false, true, false, false}},
		{"P::W", []bool{false, true}},
		{"P::S::t1", []bool{true}},
		{"P::S::t2", []bool{false}},
		{"P::S::t3", []bool{false}},
	} {
		var connectors []string
		for _, member := range r.property(tc.owner, "ownedMember").Values {
			if metaclass := member.GetElement().GetMetaclass(); metaclass == "SuccessionAsUsage" || metaclass == "ConnectionUsage" {
				connectors = append(connectors, member.GetElement().GetId())
			}
		}
		if len(connectors) != len(tc.answered) {
			t.Fatalf("%s owns %d connectors, want %d", tc.owner, len(connectors), len(tc.answered))
		}
		for i, connector := range connectors {
			for _, name := range []string{"relatedFeature", "sourceFeature", "targetFeature"} {
				property := r.property(connector, name)
				if answered := property.GetUnsupported() == ""; answered != tc.answered[i] {
					t.Errorf("%s connector %d %s: answered = %t (%v), want %t", tc.owner, i, name, answered, property.Values, tc.answered[i])
				}
			}
		}
	}
}
