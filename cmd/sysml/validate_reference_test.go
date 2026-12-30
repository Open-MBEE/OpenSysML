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
