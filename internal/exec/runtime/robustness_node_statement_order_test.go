package runtime

import (
	"strings"
	"testing"
)

// A node a calc's block holds keeps the order of its own statements: the analysis tells
// two dependent ones reorder, and a seeded run chooses between them.
func TestRuntimeRobustnessNodeStatementOrder(t *testing.T) {
	source := `package test {
		private import ScalarValues::*;
		calc def Two {
			return : Integer;
			attribute y : Integer := 1;
			if true {
				action step {
					assign y := y * 10;
					assign y := y + 2;
				}
			}
			y
		}
		calc def One {
			return : Integer;
			attribute y : Integer := 1;
			if true {
				action step {
					assign y := y * 10;
				}
			}
			y
		}
		action def Use {
			out attribute r : Integer := 0;
			assign r := Two();
		}
	}`
	m := parseLibraryModel(t, source)
	ctx, err := m.fresh()
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"Two": true, "One": false} {
		matches := m.idx.LookupQualified("test::" + name)
		if len(matches) != 1 {
			t.Fatalf("%s: %d symbols, want 1", name, len(matches))
		}
		if got := ctx.analyzeBodyOrder(matches[0]).reorders; got != want {
			t.Errorf("%s: reorders = %t, want %t", name, got, want)
		}
	}
	mustSchedule(t, ctx, mustPolicy(t, "seed:1"))
	outputs, err := ctx.ExecuteAction(m.action(t, "Use"))
	if err != nil {
		t.Fatal(err)
	}
	if got := outcomeValue(t, ctx.ActionOutcome(outputs), "r"); got != "30" {
		t.Errorf("r = %s, want 30 from the second statement running first", got)
	}
	choices := 0
	for _, choice := range ctx.Choices() {
		if choice.Kind == choiceStatementOrder && strings.Contains(choice.Where, "action node step") {
			choices++
		}
	}
	if choices != 1 {
		t.Errorf("%d statement-order choices in node step, want 1: %v", choices, ctx.Choices())
	}
}
