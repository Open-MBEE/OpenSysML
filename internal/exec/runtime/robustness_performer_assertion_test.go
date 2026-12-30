package runtime

import (
	"context"
	"slices"
	"testing"
)

const performerAssertionModel = `package test {
	private import ScalarValues::*;

	requirement def Bounded {
		subject c : Counter;
		require constraint { c.n <= c.cap }
	}

	requirement def Limited {
		subject c : Counter;
		attribute limit : Integer = 2;
		require constraint { c.n <= limit }
	}

	part def Counter {
		attribute n : Integer := 0;
		attribute cap : Integer default = 2;
		action run {
			attribute limit : Integer = 100;
			first start;
			then action a { assign n := 1; }
			then action b { assign n := 5; }
			then action c { assign n := 0; }
			then done;
		}
		state machine {
			attribute limit : Integer = 100;
			entry; then busy;
			state busy { entry action { assign n := 7; } }
		}
	}

	part def Satisfying :> Counter {
		satisfy requirement sat : Bounded;
	}
	part def Roomy :> Satisfying {
		attribute :>> cap = 9;
	}
	part def Shadowed :> Counter {
		satisfy requirement lim : Limited;
	}
	part def Denying :> Counter {
		assert not satisfy requirement unsat : Bounded;
	}
	part def Asserting :> Counter {
		assert constraint low { n < 3 }
	}
	part def Carrying :> Counter {
		requirement carried : Bounded { subject = this; }
		satisfy requirement elsewhere : Bounded by other;
		ref part other : Counter;
	}
}`

func TestRuntimeRobustnessPerformerAssertion(t *testing.T) {
	m := parseExploreModel(t, performerAssertionModel)
	run := lookupOne(t, m.idx, "test::Counter::run")
	machine := lookupOne(t, m.idx, "test::Counter::machine")
	perform := func(t *testing.T, part string) error {
		t.Helper()
		ctx, err := m.fresh()
		if err != nil {
			t.Fatal(err)
		}
		self, err := ctx.Instantiate(lookupOne(t, m.idx, "test::"+part))
		if err != nil {
			t.Fatal(err)
		}
		_, err = ctx.ExecuteActionPerformedBy(run, self, nil)
		return err
	}
	check := func(t *testing.T, part string) *CheckReport {
		t.Helper()
		starter := performedBy(lookupOne(t, m.idx, "test::"+part), run)
		report, err := Check(context.Background(), m.fresh, starter, CheckBudget{}, unreduced(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	t.Run("satisfaction_false_mid_run", func(t *testing.T) {
		wantAssertedViolation(t, perform(t, "Satisfying"), "satisfy sat")
		report := check(t, "Satisfying")
		if !slices.Equal(report.Asserted, []string{"satisfy sat"}) {
			t.Fatalf("asserted = %q, want the performer's satisfaction", report.Asserted)
		}
		if report.Verdict != CheckViolation || len(report.Violations) != 1 || report.Violations[0].Name != "satisfy sat" {
			t.Fatalf("check: %s, want the satisfaction violated", report.Status())
		}
		if _, err := Replay(context.Background(), m.fresh, performedBy(lookupOne(t, m.idx, "test::Satisfying"), run), report.Violations[0].Witness, nil); err != nil {
			t.Fatalf("replay of the violation: %v", err)
		}
	})
	t.Run("satisfaction_true_at_every_state", func(t *testing.T) {
		if err := perform(t, "Roomy"); err != nil {
			t.Fatalf("error = %v, want the inherited satisfaction to hold of the redefined bound", err)
		}
		if report := check(t, "Roomy"); report.Verdict != CheckExhaustive {
			t.Fatalf("check: %s, want the satisfaction to hold", report.Status())
		}
	})
	t.Run("requirement_feature_is_not_the_action_feature_of_its_name", func(t *testing.T) {
		wantAssertedViolation(t, perform(t, "Shadowed"), "satisfy lim")
		report := check(t, "Shadowed")
		if report.Verdict != CheckViolation || len(report.Violations) != 1 || report.Violations[0].Name != "satisfy lim" {
			t.Fatalf("check: %s, want the satisfaction violated", report.Status())
		}
	})
	t.Run("negated_satisfaction", func(t *testing.T) {
		wantAssertedViolation(t, perform(t, "Denying"), "not satisfy unsat")
	})
	t.Run("performer_asserted_constraint_is_left_to_validation", func(t *testing.T) {
		if err := perform(t, "Asserting"); err != nil {
			t.Fatalf("error = %v, want the run to complete: the constraint is a verdict about the object", err)
		}
		if report := check(t, "Asserting"); len(report.Asserted) != 0 {
			t.Fatalf("asserted = %q, want none", report.Asserted)
		}
	})
	t.Run("carried_requirement_and_satisfaction_by_another_assert_nothing_of_the_performer", func(t *testing.T) {
		if err := perform(t, "Carrying"); err != nil {
			t.Fatalf("error = %v, want a run nothing is asserted of", err)
		}
		if report := check(t, "Carrying"); len(report.Asserted) != 0 {
			t.Fatalf("asserted = %q, want none", report.Asserted)
		}
	})
	t.Run("state_machine", func(t *testing.T) {
		exhibit := func(part string) error {
			ctx, err := m.fresh()
			if err != nil {
				t.Fatal(err)
			}
			self, err := ctx.Instantiate(lookupOne(t, m.idx, "test::"+part))
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = ctx.ExecuteStatePerformedBy(machine, self, nil)
			return err
		}
		wantAssertedViolation(t, exhibit("Satisfying"), "satisfy sat")
		wantAssertedViolation(t, exhibit("Shadowed"), "satisfy lim")
		if err := exhibit("Asserting"); err != nil {
			t.Fatalf("error = %v, want the machine to run: the constraint is a verdict about the object", err)
		}
		if err := exhibit("Roomy"); err != nil {
			t.Fatalf("error = %v, want the satisfaction to hold of the machine's write", err)
		}
	})
}
