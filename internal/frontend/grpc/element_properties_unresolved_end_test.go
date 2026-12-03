package grpc

import "testing"

// A succession or connection with an end that does not resolve answers none of relatedFeature,
// sourceFeature and targetFeature, rather than the ends that did resolve. Its Relationship::source stays
// the first end where that one resolves and the second does not.
func TestElementPropertiesUnresolvedConnectorEndIsUnanswered(t *testing.T) {
	r := parseForElementPropertiesWithErrors(t, `package P {
	action def A { action b; action c; first missing; then b; first b then c; first c then gone; succession s first absent then c; }
	action def B { action b; then gone; }
	part def W { part a; part b; connect missing to b; connect a to b; connect a to nope; }
	state def S { state s1; state s2; transition t1 first s1 then s2; transition t2 first s1 then nope; transition t3 first nope then s2; }
}`)
	const none, first, both = 0, 1, 2
	for _, tc := range []struct {
		owner    string
		resolved []int
	}{
		{"P::A", []int{none, both, first, none}},
		{"P::B", []int{first}},
		{"P::W", []int{none, both, first}},
		{"P::S::t1", []int{both}},
		{"P::S::t2", []int{first}},
		{"P::S::t3", []int{none}},
	} {
		var connectors []string
		for _, member := range r.property(tc.owner, "ownedMember").Values {
			if metaclass := member.GetElement().GetMetaclass(); metaclass == "SuccessionAsUsage" || metaclass == "ConnectionUsage" {
				connectors = append(connectors, member.GetElement().GetId())
			}
		}
		if len(connectors) != len(tc.resolved) {
			t.Fatalf("%s owns %d connectors, want %d", tc.owner, len(connectors), len(tc.resolved))
		}
		for i, connector := range connectors {
			for _, name := range []string{"relatedFeature", "sourceFeature", "targetFeature"} {
				property := r.property(connector, name)
				if answered := property.GetUnsupported() == ""; answered != (tc.resolved[i] == both) {
					t.Errorf("%s connector %d %s: answered = %t (%v), want %t", tc.owner, i, name, answered, property.Values, tc.resolved[i] == both)
				}
			}
			source := r.property(connector, "source")
			if answered := source.GetUnsupported() == "" && len(source.Values) == 1; answered != (tc.resolved[i] != none) {
				t.Errorf("%s connector %d source: answered = %t (%v), want %t", tc.owner, i, answered, source.Values, tc.resolved[i] != none)
			}
		}
	}
}
