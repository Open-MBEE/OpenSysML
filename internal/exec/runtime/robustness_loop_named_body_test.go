package runtime

import (
	"errors"
	"testing"
)

// A loop's conditions read its named body by name; what no iteration left there is a typed error.
const loopNamedBodyModel = `package test {
	private import ScalarValues::*;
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
