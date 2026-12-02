package grpc

import "testing"

// A control action's inputs are those of the library action its form subsets (SysML v2 8.3.17
// check*ActionUsageSpecialization; KerML 8.3.3.1.10 deriveTypeInput reads inherited features too): a
// while loop written without `until` still has WhileLoopAction::untilTest, which it inherits.
func TestElementPropertiesReadControlActionInputs(t *testing.T) {
	r := parseForElementProperties(t, `package P {
    private import ScalarValues::*;
    action def A {
        attribute count : Integer;
        action plainWhile while count < 3 { action step; }
        action untilWhile while count < 3 { action step; } until count > 5;
        action untilLoop loop { action step; } until count > 5;
        action forEach for i : Integer in (1, 2, 3) { action each; }
        action ifThen if count > 0 { action whenPositive; }
        action ifThenElse if count > 0 { action whenPositive; } else { action otherwise; }
        action assignment assign count := 1;
    }
}`)
	for _, c := range []struct {
		action string
		want   int
	}{
		{"P__A__plainWhile", 3},
		{"P__A__untilWhile", 3},
		{"P__A__untilLoop", 3},
		{"P__A__forEach", 2},
		{"P__A__ifThen", 2},
		{"P__A__ifThenElse", 3},
		{"P__A__assignment", 2},
	} {
		property := r.property(c.action, "input")
		if property.Unsupported != "" {
			t.Errorf("%s: input is unsupported: %s", c.action, property.Unsupported)
			continue
		}
		if got := propertyElementIDs(property.Values); len(got) != c.want {
			t.Errorf("%s: input = %v, want %d features", c.action, got, c.want)
		}
	}
	inherited := r.property("P__A__plainWhile", "inheritedFeature")
	var until bool
	for _, id := range propertyElementIDs(inherited.Values) {
		for _, name := range r.property(id, "qualifiedName").Values {
			until = until || name.GetStringValue() == "Actions::WhileLoopAction::untilTest"
		}
	}
	if !until {
		t.Error("P__A__plainWhile does not inherit Actions::WhileLoopAction::untilTest")
	}
}
