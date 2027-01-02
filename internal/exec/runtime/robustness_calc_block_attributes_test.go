package runtime

import (
	"errors"
	"testing"
)

// TestRuntimeRobustnessCalcBlockAttributes covers the attributes of a calculation's block ordering
// its statements with `then`: one holding no value and one its type refuses are typed errors.
func TestRuntimeRobustnessCalcBlockAttributes(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		want       error
	}{
		{"read_before_any_step_writes_it", "attribute v : Integer; assign n := n + 1; then assign k := v;", ErrNoValue},
		{"written_by_an_earlier_iteration_alone", "attribute v : Integer; if n == 1 { assign v := 7; } then assign n := n - 1; then assign k := v;", ErrNoValue},
		{"initial_value_its_type_refuses", "attribute v : Natural := n - 5; assign n := n - 1; then assign k := v;", ErrTypeMismatch},
		{"derived_value_its_type_refuses", "attribute v : Natural = n - 5; assign n := n - 1; then assign k := v;", ErrTypeMismatch},
	} {
		for form, head := range map[string]string{"loop": "loop", "while": "while n > 0", "if": "if n > 0"} {
			t.Run(tt.name+"_in_"+form, func(t *testing.T) {
				ctx, idx := libraryModelContext(t, `package test {
					private import ScalarValues::*;
					calc def Host {
						attribute n : Integer := 2;
						attribute v : Integer := 50;
						attribute k : Integer := 0;
						`+head+` { `+tt.body+` }
						return : Integer = k;
					}
					action def Use { attribute s : Integer; first start; then assign s := Host(); }
				}`)
				exec, err := ctx.CreateActionExecutor(lookupOne(t, idx, "test::Use"))
				if err != nil {
					t.Fatalf("create action executor: %v", err)
				}
				err = exec.RunToCompletion()
				if !errors.Is(err, tt.want) {
					t.Fatalf("error = %v, want %v", err, tt.want)
				}
			})
		}
	}
}

// An attribute stated without a value holds what a step writes it, apart from an outer one of its name.
func TestCalcBlockWritesTheAttributeItDeclares(t *testing.T) {
	ctx, idx := libraryModelContext(t, `package test {
		private import ScalarValues::*;
		calc def Host {
			attribute n : Integer := 0;
			attribute v : Integer := 50;
			attribute k : Integer := 0;
			while n < 3 {
				attribute v : Integer;
				assign v := n;
				then assign n := n + 1;
				then assign k := k * 10 + v;
			}
			return : Integer = k * 100 + v;
		}
		action def Use { attribute s : Integer; first start; then assign s := Host(); }
	}`)
	exec, err := ctx.CreateActionExecutor(lookupOne(t, idx, "test::Use"))
	if err != nil {
		t.Fatalf("create action executor: %v", err)
	}
	if err := exec.RunToCompletion(); err != nil {
		t.Fatal(err)
	}
	if got := exec.Data()["s"]; got.Kind != ValConst || got.Const.Int != 1250 {
		t.Fatalf("s = %+v, want 1250", got)
	}
}
