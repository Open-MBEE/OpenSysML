package runtime

import (
	"errors"
	"testing"
)

// A loop's conditions read its named body by name; what no iteration left there is a typed error.
const loopNamedBodyModel = `package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	action def NeverEnds {
		loop action body { action step { out v : Integer = 1; } } until body.step.v >= 2;
	}
	action def Unset {
		loop action body { out v : Integer; first start; then action idle { } } until body.v >= 2;
	}
	action def TestedFirst {
		while body.v < 2 action body { attribute v : Integer := 3; }
	}
	action def StepTestedFirst {
		while body.step.v < 2 action body { action step { out v : Integer = 3; } }
	}
	action def ReadsLastIteration {
		attribute n : Integer := 0;
		attribute s : Integer := 0;
		loop action body {
			if n > 0 { assign s := s * 10 + step.v; }
			assign n := n + 1;
			action step { out v : Integer = n; }
		} until n >= 3;
	}
	calc def Sum {
		in k : Integer;
		attribute n : Integer := 0;
		attribute s : Integer := 0;
		loop action body {
			if n > 0 { assign s := s * 10 + step.v; }
			assign n := n + 1;
			action step { out v : Integer = n; }
		} until n >= k;
		return : Integer = s;
	}
	calc def Sequenced {
		in k : Integer;
		attribute n : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
			then assign n := n + 0;
		} until body.v >= k;
		return : Integer = n;
	}
	action def CalcReadsSequencedBody { attribute s : Integer; first start; then assign s := Sequenced(3); }
	action def CalcReadsLastIteration { attribute s : Integer; first start; then assign s := Sum(3); }
	action def StepInPredicate {
		attribute n : Integer := 0;
		loop action body {
			first start;
			then assign n := n + 1;
			then action step { out v : Integer = n; }
		} until (1..3)->exists { in x; x == body.step.v and x >= 2 };
	}
}`

func TestRuntimeRobustnessLoopNamedBody(t *testing.T) {
	for _, tt := range []struct {
		name, action string
		want         error
	}{
		{"a_condition_its_body_never_meets_spends_the_step_budget", "test::NeverEnds", ErrStepLimitExceeded},
		{"a_feature_the_body_never_values_has_no_value", "test::Unset", ErrNoValue},
		{"a_feature_read_before_the_first_iteration_has_no_value", "test::TestedFirst", ErrNoValue},
		{"a_node_read_before_the_first_iteration_is_not_performed", "test::StepTestedFirst", errNodeNotPerformed},
		{"a_step_only_the_last_iteration_performed_is_not_performed", "test::ReadsLastIteration", errNodeNotPerformed},
		{"a_calculation_step_only_the_last_iteration_performed_is_not_performed", "test::CalcReadsLastIteration", errNodeNotPerformed},
		{"a_feature_of_a_calculation_body_stating_successions_has_no_value", "test::CalcReadsSequencedBody", ErrNoValue},
		{"a_step_read_inside_a_predicate_has_no_value", "test::StepInPredicate", ErrNoValue},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, idx := libraryModelContext(t, loopNamedBodyModel)
			exec, err := ctx.CreateActionExecutor(lookupOne(t, idx, tt.action))
			if err != nil {
				t.Fatalf("create action executor: %v", err)
			}
			if err := exec.RunToCompletion(); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestRuntimeRobustnessLoopNamedBodyState(t *testing.T) {
	ctx, idx := libraryModelContext(t, `package test {
	private import ScalarValues::*;
	state def Machine {
		attribute n : Integer := 0;
		attribute s : Integer := 0;
		entry action {
			loop action body {
				if n > 0 { assign s := s * 10 + step.v; }
				assign n := n + 1;
				action step { out v : Integer = n; }
			} until n >= 3;
		}
	}
}`)
	_, err := ctx.CreateStateExecutor(lookupOne(t, idx, "test::Machine"))
	if !errors.Is(err, errNodeNotPerformed) {
		t.Fatalf("err = %v, want %v", err, errNodeNotPerformed)
	}
}
