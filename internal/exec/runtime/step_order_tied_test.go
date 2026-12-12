package runtime

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Two same-spelled time triggers arm one timer, whose dispatch is drawn against each
// move of a due do step by name; no dispatch order is drawn; every witness replays.
func TestStepOrderDrawsTheActingTiedEventAlone(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile(filepath.Join("testdata", "conformance", "state_do_step_or_tied_dispatch.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	m := parseLibraryModel(t, strings.Replace(string(text), "package Test", "package test", 1))
	start := stateStarterOf(m.state(t, "Machine"), HorizonAt(3))
	report, err := Check(context.Background(), m.fresh, start, CheckBudget{}, unreduced(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.Verdict != CheckDivergent || len(report.Violations) != 0 || len(report.BoundsHit) != 0 {
		t.Fatalf("check: %s, want a complete divergent search", report.Status())
	}
	want := []string{`finalState idle; visits top, idle; log = "did one "`, `finalState idle; visits top, idle; log = "did two "`, `finalState idle; visits top, idle; log = "two "`}
	if got := finalOutcomes(report); !slices.Equal(got, want) {
		t.Fatalf("finals %v, want the step first under either trigger and the unguarded trigger first", got)
	}
	for _, final := range report.Finals {
		steps := slices.DeleteFunc(slices.Clone(final.Witness.Choices), func(c ChoiceTaken) bool { return c.Kind != choiceStepOrder })
		if len(steps) == 0 {
			t.Fatalf("%s: no step order drawn, want one between the step and the group's timer", final.Outcome)
		}
		for i, step := range steps {
			if !slices.Equal(step.Among, []string{"do top", "dispatch time top 1->idle"}) {
				t.Fatalf("%s: step order %d is %v, want between the step and the group's timer", final.Outcome, i, step)
			}
			if i < len(steps)-1 && step.Took != "do top" {
				t.Fatalf("%s: step order %d took the dispatch before the last, got %s", final.Outcome, i, FormatChoices(final.Witness.Choices))
			}
		}
		dispatched := slices.ContainsFunc(final.Witness.Choices, func(c ChoiceTaken) bool { return c.Kind == choiceDispatchOrder })
		if dispatched {
			t.Fatalf("%s: one timer is one occurrence, no dispatch order drawn, got %s", final.Outcome, FormatChoices(final.Witness.Choices))
		}
		r := replayWitness(t, m, start, final.Witness, final.Outcome)
		if got := r.Ctx.Trace().String(); got != final.Witness.Trace {
			t.Errorf("replay of %s left the trace\n%s\nwant the witness's\n%s", final.Outcome, got, final.Witness.Trace)
		}
	}
}
