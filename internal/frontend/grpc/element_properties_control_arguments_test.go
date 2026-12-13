package grpc

import (
	"slices"
	"testing"
)

// Control actions answer the arguments and bodies their input parameters state, and nothing
// where the notation states none (SysML v2 8.3.17.5, 8.3.17.9, 8.3.17.10, 8.3.17.12, 8.3.17.16, 8.3.17.19).
func TestElementPropertiesReadControlActionArgumentsAndBodies(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package P {
    private import ScalarValues::*;
    action def A {
        attribute v : Integer := 0;
        action both if v < 2 { assign v := 2; } else { assign v := 3; }
        action only if v < 2 { assign v := 2; }
        action during while v < 3 { assign v := v + 1; } until v > 5;
        action plain while v < 3 { assign v := v + 1; }
        action repeat loop { assign v := v + 1; } until v > 5;
        action each for i : Integer in (1, 2, 3) { assign v := i; }
        action set assign v := 7;
        part holder { attribute w : Integer; }
        action chained assign holder.w := 4;
        action sub;
        action stop terminate sub;
        action halt terminate;
    }
}`)
	one := func(element, property string) string {
		t.Helper()
		got := propertyElementIDs(r.property(element, property).Values)
		if len(got) != 1 {
			t.Fatalf("%s: %s = %v, want one element", element, property, got)
		}
		return got[0]
	}
	none := func(element, property string) {
		t.Helper()
		if got := propertyElementIDs(r.property(element, property).Values); len(got) != 0 {
			t.Errorf("%s: %s = %v, want none", element, property, got)
		}
	}
	owned := func(element, value string) {
		t.Helper()
		if got := propertyElementIDs(r.property(element, "ownedFeature").Values); !slices.Contains(got, value) {
			t.Errorf("%s: ownedFeature = %v, want %s among them", element, got, value)
		}
	}
	// inOrder holds the values to the input parameters of the action, in the order it declares them.
	inOrder := func(element string, values ...string) {
		t.Helper()
		if got := propertyElementIDs(r.property(element, "parameter").Values); !slices.Equal(got, values) {
			t.Errorf("%s: parameter = %v, want %v", element, got, values)
		}
	}
	// valued holds an argument to the value of the i-th input parameter of the action.
	valued := func(element, property string, parameter int) {
		t.Helper()
		parameters := propertyElementIDs(r.property(element, "parameter").Values)
		if parameter >= len(parameters) {
			t.Fatalf("%s: parameter = %v, want at least %d", element, parameters, parameter+1)
		}
		if got, want := one(element, property), propertyElementIDs(r.property(parameters[parameter], "ownedElement").Values); !slices.Contains(want, got) {
			t.Errorf("%s: %s = %s, want the value among %v that parameter %s owns", element, property, got, want, parameters[parameter])
		}
	}

	both := "P__A__both"
	condition, then, otherwise := one(both, "ifArgument"), one(both, "thenAction"), one(both, "elseAction")
	if condition == then || then == otherwise || condition == otherwise {
		t.Errorf("%s: ifArgument, thenAction and elseAction = %s, %s, %s, want three elements", both, condition, then, otherwise)
	}
	for _, value := range []string{condition, then, otherwise} {
		owned(both, value)
	}
	inOrder(both, condition, then, otherwise)
	one("P__A__only", "ifArgument")
	one("P__A__only", "thenAction")
	none("P__A__only", "elseAction")

	during := "P__A__during"
	while, body, until := one(during, "whileArgument"), one(during, "bodyAction"), one(during, "untilArgument")
	if while == body || body == until || while == until {
		t.Errorf("%s: whileArgument, bodyAction and untilArgument = %s, %s, %s, want three elements", during, while, body, until)
	}
	for _, value := range []string{while, body, until} {
		owned(during, value)
	}
	inOrder(during, while, body, until)
	one("P__A__plain", "whileArgument")
	one("P__A__plain", "bodyAction")
	none("P__A__plain", "untilArgument")
	// `loop` tests nothing before its body: its first parameter is no Expression.
	none("P__A__repeat", "whileArgument")
	one("P__A__repeat", "bodyAction")
	one("P__A__repeat", "untilArgument")

	each := "P__A__each"
	owned(each, one(each, "bodyAction"))
	if variable, body := one(each, "loopVariable"), one(each, "bodyAction"); variable == body {
		t.Errorf("%s: bodyAction = %s, the loop variable", each, body)
	}
	valued(each, "seqArgument", 0)
	valued("P__A__set", "valueExpression", 1)
	// An assignment through a chain states its target; one naming a feature of its own action
	// states none.
	one("P__A__chained", "targetArgument")
	none("P__A__set", "targetArgument")
	// A terminate action owns the occurrence it names; one naming none terminates its own.
	stop := "P__A__stop"
	if got, want := one(stop, "terminatedOccurrenceArgument"), propertyElementIDs(r.property(stop, "ownedElement").Values); !slices.Contains(want, got) {
		t.Errorf("%s: terminatedOccurrenceArgument = %s, want an element among %v it owns", stop, got, want)
	}
	none("P__A__halt", "terminatedOccurrenceArgument")
}
