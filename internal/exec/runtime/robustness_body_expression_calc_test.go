package runtime

import (
	"errors"
	"testing"
)

// A calc declared inside a body expression reads that expression's members: one with no value, or
// failing on the expression's own parameter, is a typed error, not a number from the calc's own.
const bodyExpressionCalcModel = `package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;
	action def Unvalued {
		attribute k : Integer;
		first start;
		then assign k := (2..2)->collect { in n; attribute d : Integer; calc g { in n : Integer; return : Integer = d + n; } g(5) };
	}
	action def Cyclic {
		attribute k : Integer;
		first start;
		then assign k := (2..2)->collect { in n; attribute d : Integer = d + n; calc g { in n : Integer; return : Integer = d + n; } g(5) };
	}
	action def ReadsItsOwnParameter {
		attribute k : Integer;
		first start;
		then assign k := (2..2)->collect { in n; attribute d : Integer = 10 / (n - 2); calc g { in n : Integer; return : Integer = d + n; } g(5) };
	}
}`

func TestRuntimeRobustnessBodyExpressionCalc(t *testing.T) {
	for _, tt := range []struct {
		name, action string
		want         error
	}{
		{"a_member_the_body_never_values_has_no_value", "test::Unvalued", ErrNoValue},
		{"a_member_reading_itself_is_cyclic", "test::Cyclic", ErrCyclicFeatureValue},
		{"a_member_fails_on_the_body_parameter_not_the_calc_parameter", "test::ReadsItsOwnParameter", ErrDivisionByZero},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, idx := libraryModelContext(t, bodyExpressionCalcModel)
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
