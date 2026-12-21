package runtime

import (
	"errors"
	"testing"
)

// TestRuntimeRobustnessConstraintBodyNodes covers an action nested in the body of an
// assignment a constraint states: its steps run, and what reaches outside is refused.
func TestRuntimeRobustnessConstraintBodyNodes(t *testing.T) {
	cases := []struct {
		name, body string
		holds      bool
		is         error
		text       string
	}{
		{
			name:  "its statements run before the assignment's write",
			body:  `attribute x : Integer; assign x := 1 { action a { assign x := 2; } } x == 1`,
			holds: true,
		},
		{
			name: "one performing an action is refused as an effect",
			body: `attribute x : Integer; assign x := 1 { action a : Act; } x == 1`,
			is:   errConstraintEffect,
			text: "constraint c: assertion evaluation failed: effect outside the constraint performance: " +
				"constraint body: performing action a is an effect outside the constraint's own performance",
		},
		{
			name: "one stating a flow of its own is refused as not executable",
			body: `attribute x : Integer; assign x := 1 { action a { first start; then action b; } } x == 1`,
			is:   errStatementNotExecutable,
			text: "constraint c: assertion evaluation failed: statement not executable: " +
				"constraint body: the flow node a states of its own in a body is not executable",
		},
		{
			name: "a feature of it failing to evaluate names the node",
			body: `attribute x : Integer; assign x := 1 { action a { attribute k : Integer = 1 / 0; } } x == 1`,
			text: "constraint c: assertion evaluation failed: eval k of node a: division by zero",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := `package test {
				private import ScalarValues::*;
				action def Act;
				part def Rig { constraint c { ` + tc.body + ` } }
			}`
			ctx, idx := contextForSource(t, src)
			feat := featureNamed(ctx, lookupOne(t, idx, "test::Rig"), "c")
			if feat == nil || feat.Symbol == nil {
				t.Fatal("constraint c not found")
			}
			holds, err := ctx.EvaluateConstraintOn(feat.Symbol, feat.DeclScope(), nil)
			if tc.text == "" {
				if err != nil || holds != tc.holds {
					t.Fatalf("constraint = %v, %v, want %v", holds, err, tc.holds)
				}
				return
			}
			if err == nil || err.Error() != tc.text {
				t.Fatalf("err = %v, want %q", err, tc.text)
			}
			if tc.is != nil && !errors.Is(err, tc.is) {
				t.Fatalf("err = %v, want it to be %v", err, tc.is)
			}
		})
	}
}
