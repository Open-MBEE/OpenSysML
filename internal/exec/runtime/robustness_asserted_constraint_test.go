package runtime

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

const assertedConstraintModel = `package test {
	private import ScalarValues::*;

	action def Overshoot {
		attribute n : Integer := 0;
		assert constraint small { n < 3 }
		first start;
		then action a { assign n := 5; }
		then action b { assign n := 0; }
		then done;
	}

	action def Nested {
		attribute n : Integer := 0;
		first start;
		then action a {
			attribute k : Integer := 0;
			assert constraint ksmall { k < 3 }
			first start;
			then action a1 { assign k := 7; }
			then action a2 { assign k := 0; }
			then done;
		}
		then done;
	}

	action def Transient {
		attribute n : Integer := 0;
		assert constraint small { n < 3 }
		first start;
		then fork f;
		then down;
		then up;
		action up { assign n := 5; }
		action down { assign n := 0; }
		first up then j;
		first down then j;
		join j;
		then done;
	}

	action def Low {
		attribute a : Integer := 0;
		assert constraint small { a < 3 }
		first start;
		then action s { assign a := 1; }
		then done;
	}

	action def High {
		attribute b : Integer := 0;
		assert constraint small { b < 3 }
		first start;
		then action s { assign b := 7; }
		then done;
	}

	state def Machine {
		attribute n : Integer := 0;
		assert constraint small { n < 3 }
		entry; then busy;
		state busy { entry action { assign n := 5; } }
	}

	state def Inner {
		entry; then busy;
		state busy {
			attribute k : Integer := 0;
			assert constraint ksmall { k < 3 }
			entry action { assign k := 5; }
		}
	}

	state def Kept {
		attribute n : Integer := 0;
		assert constraint small { n < 3 }
		entry; then busy;
		state busy { entry action { assign n := 2; } }
	}
}`

func wantAssertedViolation(t *testing.T, err error, element string) {
	t.Helper()
	var violation *ViolationError
	if !errors.As(err, &violation) || violation.Element != element {
		t.Fatalf("error = %v, want the asserted constraint %s violated", err, element)
	}
}

func TestRuntimeRobustnessAssertedConstraint(t *testing.T) {
	m := parseExploreModel(t, assertedConstraintModel)
	fresh := func(t *testing.T) *Context {
		t.Helper()
		ctx, err := m.fresh()
		if err != nil {
			t.Fatal(err)
		}
		return ctx
	}
	t.Run("single_step_agrees_with_a_run", func(t *testing.T) {
		exec, err := fresh(t).CreateActionExecutor(m.action(t, "Overshoot"))
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; err == nil && i < 10 && exec.State() == StateRunning; i++ {
			err = exec.Step()
		}
		wantAssertedViolation(t, err, "small")
	})
	t.Run("nested_action_body_assertion", func(t *testing.T) {
		_, err := fresh(t).ExecuteAction(m.action(t, "Nested"))
		wantAssertedViolation(t, err, "ksmall")
		report, err := Check(context.Background(), m.fresh, starterOf(m.action(t, "Nested")), CheckBudget{}, unreduced(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if report.Verdict != CheckViolation {
			t.Fatalf("check: %s, want the nested assertion violated", report.Status())
		}
	})
	t.Run("violation_restored_within_a_sweep", func(t *testing.T) {
		_, err := fresh(t).ExecuteAction(m.action(t, "Transient"))
		wantAssertedViolation(t, err, "small")
	})
	t.Run("same_name_asserted_by_two_actions", func(t *testing.T) {
		low, high := m.action(t, "Low"), m.action(t, "High")
		start := func(ctx *Context) (*Invocation, error) {
			inv := &Invocation{}
			for _, sym := range []*symbols.Symbol{low, high} {
				exec, err := ctx.CreateActionExecutor(sym)
				if err != nil {
					return nil, err
				}
				inv.Actions = append(inv.Actions, exec)
			}
			return inv, nil
		}
		report, err := Check(context.Background(), m.fresh, start, CheckBudget{}, unreduced(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(report.Asserted, []string{"assert constraint small of test::Low", "assert constraint small of test::High"}) {
			t.Fatalf("asserted = %q, want each named by the action asserting it", report.Asserted)
		}
		if report.Verdict != CheckViolation || len(report.Violations) != 1 || report.Violations[0].Name != "assert constraint small of test::High" {
			t.Fatalf("check: %s, want High's assertion alone violated", report.Status())
		}
		v := report.Violations[0]
		if _, err := Replay(context.Background(), m.fresh, start, v.Witness, nil); err != nil {
			t.Fatalf("replay of High's violation: %v", err)
		}
	})
	t.Run("state_definition", func(t *testing.T) {
		_, err := fresh(t).ExecuteState(m.state(t, "Machine"))
		wantAssertedViolation(t, err, "small")
		_, err = fresh(t).ExecuteState(m.state(t, "Inner"))
		wantAssertedViolation(t, err, "ksmall")
		if _, err := fresh(t).ExecuteState(m.state(t, "Kept")); err != nil {
			t.Fatalf("error = %v, want an assertion true at every state to pass", err)
		}
		report, err := Check(context.Background(), m.fresh, stateStarterOf(m.state(t, "Machine"), Horizon{}), CheckBudget{}, unreduced(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if report.Verdict != CheckViolation || len(report.Violations) != 1 || report.Violations[0].Name != "assert constraint small" {
			t.Fatalf("check: %s, want the machine's assertion violated", report.Status())
		}
	})
}
