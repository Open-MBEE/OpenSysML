package grpc

import (
	"slices"
	"testing"
)

// TestElementPropertiesReadEmptyTransitionEffect pins that a bare `do` owns the empty action
// it performs through a TransitionFeatureMembership (SysML.xtext EmptyActionUsage).
func TestElementPropertiesReadEmptyTransitionEffect(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package R {
    state def S {
        entry; then a;
        state a;
        state b;
        transition t first a do then b;
    }
}`)
	described := func(id, property string) []string {
		out := []string{}
		for _, value := range r.property(id, property).GetValues() {
			out = append(out, value.GetElement().GetId()+" "+value.GetElement().GetMetaclass())
		}
		return out
	}
	const transition = "R__S__t"
	effect := described(transition, "effectAction")
	if len(effect) != 1 || effect[0] != transition+"___400 ActionUsage" {
		t.Fatalf("effectAction = %v, want the one empty ActionUsage", effect)
	}
	if owned := described(transition, "ownedRelationship"); !slices.Contains(owned, transition+"___400_om TransitionFeatureMembership") {
		t.Errorf("ownedRelationship = %v, want the effect's TransitionFeatureMembership", owned)
	}
	if owner := described(transition+"___400", "owner"); !slices.Equal(owner, []string{transition + " TransitionUsage"}) {
		t.Errorf("the empty action's owner = %v", owner)
	}
}
