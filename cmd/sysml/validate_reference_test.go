package main

import (
	"strings"
	"testing"
)

// linkedReader is the model of issue 3509: reader reaches endpoint through edge, and its
// assertion compares the two with the operator OP.
const linkedReader = `package Probe {
    part def Leaf {}
    part def Link { ref part leaf : Leaf; }
    part def View { ref part link : Link; }
    part endpoint : Leaf { assert constraint Endpoint { true } }
    part edge : Link { ref part :>> leaf = endpoint; assert constraint Points { true } }
    part reader : View { ref part :>> link = edge; assert constraint Reads { link.leaf OP endpoint } }
}
`

// TestValidateTargetOrderDoesNotChangeAReference checks that a usage validated after another
// object reached it is that object, whichever order the targets are named in.
func TestValidateTargetOrderDoesNotChangeAReference(t *testing.T) {
	binary := buildCLI(t)
	for _, tc := range []struct {
		op, verdict string
		status      int
	}{
		{"==", "✓ assert constraint Reads holds", exitHolds},
		{"!=", "✗ assert constraint Reads fails", exitFailed},
	} {
		model := strings.Replace(linkedReader, "OP", tc.op, 1)
		for _, order := range []string{
			"reader",
			"edge endpoint reader", "edge reader endpoint",
			"endpoint edge reader", "endpoint reader edge",
			"reader edge endpoint", "reader endpoint edge",
		} {
			t.Run(tc.op+" "+order, func(t *testing.T) {
				var args []string
				for _, name := range strings.Fields(order) {
					args = append(args, "-validate=Probe::"+name)
				}
				wantReport(t, check(t, binary, model, args...), tc.status, tc.verdict)
			})
		}
	}
}

// TestValidateBoundTargetHasItsOwnStepBudget checks that looking up the object a binding gives
// a target spends none of the steps an earlier target left.
func TestValidateBoundTargetHasItsOwnStepBudget(t *testing.T) {
	const model = `package Probe {
    part def Leaf { attribute v = 1; assert constraint L { v == 1 } }
    part def Holder { part held : Leaf; }
    part def Counter { attribute x = 1; assert constraint C { x + x + x + x + x == 5 } }
    part heavy : Counter;
    part holder : Holder;
    part one : Leaf { assert constraint One { true } }
    bind one = holder.held;
}
`
	binary := buildCLI(t)
	t.Setenv("OPENSYSML_MAX_STEPS", "11")
	for _, args := range [][]string{
		{"-validate=Probe::one"},
		{"-validate=Probe::heavy", "-validate=Probe::one"},
		{"-validate=Probe::one", "-validate=Probe::heavy"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			wantReport(t, check(t, binary, model, args...), exitHolds, "Probe::one is valid: all 2 assertions hold")
		})
	}
}

// TestValidateTargetOrderDoesNotChangeASubsettedUsage checks that validating a usage two others
// subset leaves it denoting both, so an assertion reading it answers alike in either order.
func TestValidateTargetOrderDoesNotChangeASubsettedUsage(t *testing.T) {
	const model = `package Probe {
    part def Leaf { attribute x = 1; }
    part many : Leaf { assert constraint Reads { many.x == 1 } }
    part m1 :> many;
    part m2 :> many;
}
`
	binary := buildCLI(t)
	for _, args := range [][]string{
		{"-validate=Probe::many", "-validate=Probe::m1"},
		{"-validate=Probe::m1", "-validate=Probe::many"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			wantReport(t, check(t, binary, model, args...), exitFailed,
				"✗ Probe::many is not valid", "✗ Probe::m1 is not valid")
		})
	}
}

// TestValidateStandInDoesNotReachAReference checks that a reference first read by a behavior the
// checked usage starts holds the objects the usage denotes, in either target order.
func TestValidateStandInDoesNotReachAReference(t *testing.T) {
	const model = `package Probe {
	private import SequenceFunctions::*;
	part def Leaf;
	part def Reader { assert constraint Two { size(every) == 2 } }
	part many : Leaf {
		attribute n = 0;
		assert constraint Many { true }
		perform action boot { first start; then assign n := size(every); then done; }
	}
	ref part every : Leaf [*] = many;
	part m1 :> many { perform action :>> boot { first start; then done; } }
	part m2 :> many { perform action :>> boot { first start; then done; } }
	part reader : Reader;
}
`
	binary := buildCLI(t)
	for _, args := range [][]string{
		{"-validate=Probe::many", "-validate=Probe::reader"},
		{"-validate=Probe::reader", "-validate=Probe::many"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			wantReport(t, check(t, binary, model, args...), exitHolds,
				"Probe::many is valid", "Probe::reader is valid")
		})
	}
}
