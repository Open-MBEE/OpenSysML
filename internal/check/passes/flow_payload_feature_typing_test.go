package passes

import (
	"strings"
	"testing"
)

// The payload a flow declares in its `of` clause is a KerML PayloadFeature
// (SysML.xtext PayloadFeature) and no usage, so the pilot lets any type, a
// feature among them, type it; the definition-only rule is a usage's.

const flowPayloadTypingModel = "item def Fuel; part def V { item q : Fuel; " +
	"action a { out o : Fuel; } action b { in i : Fuel; } %s }"

func TestFlowPayloadTypedByAnyType(t *testing.T) {
	for _, member := range []string{
		"flow f of p : q from a.o to b.i;",
		"flow f of p[1] : q from a.o to b.i;",
		"flow f of p : Fuel from a.o to b.i;",
		"flow f of p : V from a.o to b.i;",
		"message m of p : q from a to b;",
	} {
		src := strings.Replace(flowPayloadTypingModel, "%s", member, 1)
		if diags := typeDiags(t, src); len(diags) != 0 {
			t.Errorf("%s: expected no type diagnostics, got %v", member, diags)
		}
	}
}

func TestFlowPayloadTypedByNonTypeRejected(t *testing.T) {
	src := "package P; " + strings.Replace(flowPayloadTypingModel, "%s", "flow f of p : P from a.o to b.i;", 1)
	diags := typeDiags(t, src)
	if len(diags) != 1 {
		t.Fatalf("expected one type diagnostic, got %v", diags)
	}
	if !strings.Contains(diags[0].Message, "type must be a type") {
		t.Errorf("got %q", diags[0].Message)
	}
}

// The rule stays a usage's: a usage beside the flow, or in its body, is still
// typed by definitions.
func TestUsageBesideFlowPayloadStillTypedByDefinitions(t *testing.T) {
	for _, member := range []string{
		"item z : q;",
		"flow f of p : q from a.o to b.i { item z : q; }",
	} {
		src := strings.Replace(flowPayloadTypingModel, "%s", member, 1)
		diags := typeDiags(t, src)
		if len(diags) != 1 {
			t.Fatalf("%s: expected one type diagnostic, got %v", member, diags)
		}
		if diags[0].Message != msgOccurrenceUsageType {
			t.Errorf("%s: got %q", member, diags[0].Message)
		}
	}
}
