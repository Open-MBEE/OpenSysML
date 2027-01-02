package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// ownedPerformanceModel: Counter declares its behaviors without `perform` or `exhibit`, and
// its subtypes satisfy a requirement on what one holds while it runs on the object.
const ownedPerformanceModel = `package test {
	private import ScalarValues::*;

	requirement def RunBounded { subject c : Counter; require constraint { c.run.x <= 3 } }
	requirement def BlipBounded { subject c : Counter; require constraint { c.blip.x <= 3 } }
	requirement def MachineBounded { subject c : Counter; require constraint { c.machine.y <= 3 } }
	requirement def StepBounded { subject c : Counter; require constraint { c.steps.grow.v <= 3 } }
	requirement def TwiceBounded { subject c : Counter; require constraint { c.twice <= 6 } }

	requirement def ManyBounded { subject c : Counter; require constraint { c.many.x <= 3 } }
	requirement def ArmedBounded { subject c : Counter; require constraint { not c.armed or c.copies.x <= 3 } }

	part def Counter {
		attribute n : Integer := 0;
		attribute armed : Boolean := false;
		attribute twice : Integer = run.x * 2;
		action steps {
			first start;
			then action grow { attribute v : Integer := 0; first start; then action raise { assign v := 5; } then done; }
			then done;
		}
		action run { attribute x : Integer := 0; first start; then action raise { assign x := x + 5; } then done; }
		action blip {
			attribute x : Integer := 0;
			first start;
			then action raise { assign x := 5; }
			then action lower { assign x := 0; }
			then done;
		}
		action many [0..*] { attribute x : Integer := 0; first start; then action raise { assign x := 5; } then done; }
		action copies { attribute x : Integer := 0; first start; then action copy { assign x := n; } then done; }
		action highOrLow {
			action a { assign n := 5; perform copies; assign n := 0; }
			action b { assign n := 1; perform copies; assign n := 0; }
			action arm { assign armed := true; }
			fork f; join j;
			first start then f; first f then a; first f then b; first a then j; first b then j; first j then arm; first arm then done;
		}
		action lowOrHigh {
			action a { assign n := 1; perform copies; assign n := 0; }
			action b { assign n := 5; perform copies; assign n := 0; }
			action arm { assign armed := true; }
			fork f; join j;
			first start then f; first f then a; first f then b; first a then j; first b then j; first j then arm; first arm then done;
		}
		action performs { first start; then perform run; then done; }
		action sideBySide {
			fork f; join j;
			perform action a ::> run; perform action b ::> blip;
			first start then f; first f then a; first f then b; first a then j; first b then j; first j then done;
		}
		state machine { attribute y : Integer := 0; entry; then busy; state busy { entry action { assign y := 7; } } }
		state entering { entry; then busy; state busy { entry run; } }
	}
	part def Running :> Counter { satisfy requirement sat : RunBounded; }
	part def Blipping :> Counter { satisfy requirement sat : BlipBounded; }
	part def Stepping :> Counter { satisfy requirement sat : StepBounded; }
	part def Deriving :> Counter { satisfy requirement sat : TwiceBounded; }
	part def Listing :> Counter { satisfy requirement sat : ManyBounded; }
	part def Arming :> Counter { satisfy requirement sat : ArmedBounded; }
	part def Stating :> Counter { satisfy requirement sat : MachineBounded; }
	part def Denying :> Counter { not satisfy requirement sat : RunBounded; }
	part def Renaming :> Running {
		action go :>> run { attribute :>> x; first start; then action jump { assign x := 9; } then done; }
	}
	part def Holder {
		part held : Running;
		action outer { first start; then perform held.run; then done; }
	}
}`

func TestRuntimeRobustnessOwnedPerformance(t *testing.T) {
	m := parseExploreModel(t, ownedPerformanceModel)
	symbol := func(t *testing.T, name string) *symbols.Symbol {
		t.Helper()
		return lookupOne(t, m.idx, "test::"+name)
	}
	object := func(t *testing.T, part string) (*Context, *Instance) {
		t.Helper()
		ctx, err := m.fresh()
		if err != nil {
			t.Fatal(err)
		}
		self, err := ctx.Instantiate(symbol(t, part))
		if err != nil {
			t.Fatal(err)
		}
		return ctx, self
	}
	wantX := func(t *testing.T, ctx *Context, self *Instance, when, want string) {
		t.Helper()
		if got := FormatValue(mustEvalOn(t, ctx, self, "run.x")); got != want {
			t.Errorf("%s: run.x = %s, want %s", when, got, want)
		}
	}

	for _, tc := range []struct{ name, part, action, violated string }{
		{"the_action_named", "Running", "Counter::run", "satisfy sat"},
		{"false_at_one_state_alone", "Blipping", "Counter::blip", "satisfy sat"},
		{"a_step_of_the_action", "Stepping", "Counter::steps", "satisfy sat"},
		{"through_an_attribute_derived_from_the_action", "Deriving", "Counter::run", "satisfy sat"},
		{"performed_by_another_action_of_the_object", "Running", "Counter::performs", "satisfy sat"},
		{"redefined_under_another_name", "Renaming", "Renaming::go", "satisfy sat"},
		{"named_as_the_action_redefined", "Renaming", "Counter::run", "satisfy sat"},
		{"performed_on_a_part_of_the_object", "Holder", "Holder::outer", "satisfy sat"},
		{"negated_false_before_the_first_step", "Denying", "Counter::run", "not satisfy sat"},
		{"of_a_feature_holding_no_object_to_stand_for_it", "Listing", "Counter::many", "satisfy sat"},
		{"another_action_of_the_object", "Blipping", "Counter::run", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, self := object(t, tc.part)
			_, err := ctx.ExecuteActionPerformedBy(symbol(t, tc.action), self, nil)
			report, checkErr := Check(context.Background(), m.fresh, performedBy(symbol(t, tc.part), symbol(t, tc.action)), CheckBudget{}, unreduced(), nil)
			if checkErr != nil {
				t.Fatal(checkErr)
			}
			if tc.violated == "" {
				if err != nil || report.Verdict != CheckExhaustive {
					t.Fatalf("run: %v, check: %s, want the satisfaction to hold", err, report.Status())
				}
				return
			}
			wantAssertedViolation(t, err, tc.violated)
			if report.Verdict != CheckViolation {
				t.Fatalf("check: %s, want the satisfaction violated", report.Status())
			}
		})
	}

	// Every schedule ends alike but for what the last of two ended runs left.
	for _, action := range []string{"highOrLow", "lowOrHigh"} {
		t.Run("states_apart_by_an_ended_run_alone_"+action, func(t *testing.T) {
			report, err := Check(context.Background(), m.fresh, performedBy(symbol(t, "Arming"), symbol(t, "Counter::"+action)), CheckBudget{}, unreduced(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if report.Verdict != CheckViolation {
				t.Fatalf("check: %s, want the schedule running the high one last violated", report.Status())
			}
		})
	}

	t.Run("runs_of_two_features_in_either_order_are_one_state", func(t *testing.T) {
		report, err := Check(context.Background(), m.fresh, performedBy(symbol(t, "Counter"), symbol(t, "Counter::sideBySide")), CheckBudget{}, unreduced(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if report.Verdict != CheckExhaustive || report.States != 8 {
			t.Fatalf("check: %s, want the two orders to meet, in 8 states", report.Status())
		}
	})

	for name, machine := range map[string]struct{ part, state string }{
		"performed_by_a_state_of_the_object":        {"Running", "Counter::entering"},
		"state_machine_the_object_does_not_exhibit": {"Stating", "Counter::machine"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, self := object(t, machine.part)
			_, _, err := ctx.ExecuteStatePerformedBy(symbol(t, machine.state), self, nil)
			wantAssertedViolation(t, err, "satisfy sat")
		})
	}

	t.Run("a_later_run_begins_as_declared_in_place_of_one_ended", func(t *testing.T) {
		ctx, self := object(t, "Counter")
		run := symbol(t, "Counter::run")
		wantX(t, ctx, self, "before any run", "0")
		for range 2 {
			exec, _, err := ctx.StartActionPerformedBy(run, self, nil)
			if err != nil {
				t.Fatal(err)
			}
			wantX(t, ctx, self, "as a run begins", "0")
			if err := exec.RunToCompletion(); err != nil {
				t.Fatal(err)
			}
			wantX(t, ctx, self, "after a run", "5")
			exec.Release()
		}
		if err := ctx.startBehaviorOn(self, run); err != nil {
			t.Fatal(err)
		}
		wantX(t, ctx, self, "after a run the object was told to start", "5")
	})

	t.Run("each_run_under_way_is_checked_of_its_own_values", func(t *testing.T) {
		ctx, self := object(t, "Running")
		run := symbol(t, "Counter::run")
		first, _, err := ctx.StartActionPerformedBy(run, self, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := ctx.StartActionPerformedBy(run, self, nil); err != nil {
			t.Fatal(err)
		}
		wantAssertedViolation(t, first.RunToCompletion(), "satisfy sat")
	})

	t.Run("a_write_through_the_object_reaches_the_run", func(t *testing.T) {
		ctx, self := object(t, "Counter")
		exec, _, err := ctx.StartActionPerformedBy(symbol(t, "Counter::run"), self, nil)
		if err != nil {
			t.Fatal(err)
		}
		held, _ := mustEvalOn(t, ctx, self, "run").Object()
		through, _ := ctx.Instance(held)
		if err := through.SetFeatureValue(ctx, "x", integerValue(20)); err != nil {
			t.Fatal(err)
		}
		if err := exec.RunToCompletion(); err != nil {
			t.Fatal(err)
		}
		wantX(t, ctx, self, "after a run written to as it began", "25")
	})

	t.Run("a_feature_holding_no_object_reads_what_its_runs_hold", func(t *testing.T) {
		ctx, self := object(t, "Counter")
		want := func(when, want string) {
			t.Helper()
			if got := FormatValue(mustEvalOn(t, ctx, self, "many.x")); got != want {
				t.Errorf("%s: many.x = %s, want %s", when, got, want)
			}
		}
		want("before any run", "[]")
		var execs []*ActionExecutor
		for range 2 {
			exec, _, err := ctx.StartActionPerformedBy(symbol(t, "Counter::many"), self, nil)
			if err != nil {
				t.Fatal(err)
			}
			execs = append(execs, exec)
		}
		if err := execs[0].RunToCompletion(); err != nil {
			t.Fatal(err)
		}
		want("one of two run", "[5, 0]")
	})

	t.Run("an_image_of_the_object_keeps_what_its_runs_left", func(t *testing.T) {
		ctx, self := object(t, "Counter")
		for _, action := range []string{"Counter::run", "Counter::many", "Counter::steps"} {
			if _, err := ctx.ExecuteActionPerformedBy(symbol(t, action), self, nil); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := ctx.ExecuteStatePerformedBy(symbol(t, "Counter::machine"), self, nil); err != nil {
			t.Fatal(err)
		}
		if err := ctx.startBehaviorOn(self, symbol(t, "Counter::blip")); err != nil {
			t.Fatal(err)
		}
		image, err := ctx.Image(self)
		if err != nil {
			t.Fatal(err)
		}
		dst, err := m.fresh()
		if err != nil {
			t.Fatal(err)
		}
		if err := image.Materialize(dst); err != nil {
			t.Fatal(err)
		}
		made, _ := dst.Instance(self.ID)
		for expr, want := range map[string]string{"run.x": "5", "many.x": "[5]", "steps.grow.v": "5", "machine.y": "7", "blip.x": "0", "twice": "10"} {
			if here, got := FormatValue(mustEvalOn(t, ctx, self, expr)), FormatValue(mustEvalOn(t, dst, made, expr)); here != got || got != want {
				t.Errorf("%s = %s, in the image's object %s, want %s", expr, here, got, want)
			}
		}
	})

	t.Run("an_attribute_derived_from_the_run_follows_it", func(t *testing.T) {
		ctx, self := object(t, "Counter")
		run := symbol(t, "Counter::run")
		want := func(when, want string) {
			t.Helper()
			if got := FormatValue(mustEvalOn(t, ctx, self, "twice")); got != want {
				t.Errorf("%s: twice = %s, want %s", when, got, want)
			}
		}
		want("before any run", "0")
		for range 2 {
			exec, _, err := ctx.StartActionPerformedBy(run, self, nil)
			if err != nil {
				t.Fatal(err)
			}
			want("as a run begins", "0")
			if err := exec.RunToCompletion(); err != nil {
				t.Fatal(err)
			}
			want("after a run", "10")
		}
	})

	// The conformance case of the same name reads the attributes of a rig nothing ran on.
	for _, tc := range []struct{ action, attribute string }{{"bound", "fromBound"}, {"initial", "fromInitial"}} {
		t.Run("a_read_performs_nothing_and_follows_"+tc.action+"_once_run", func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join("testdata", "conformance", "action_usage_attribute_read_performs_nothing.sysml"))
			if err != nil {
				t.Fatal(err)
			}
			rigs := parseExploreModel(t, string(src))
			ctx, err := rigs.fresh()
			if err != nil {
				t.Fatal(err)
			}
			rig, err := ctx.Instantiate(lookupOne(t, rigs.idx, "test::rig"))
			if err != nil {
				t.Fatal(err)
			}
			want := func(when, want string) {
				t.Helper()
				for _, read := range []string{tc.action + ".x", tc.attribute} {
					if got := FormatValue(mustEvalOn(t, ctx, rig, read)); got != want {
						t.Errorf("%s: %s = %s, want %s", when, read, got, want)
					}
				}
			}
			want("before any run", "0")
			if len(ctx.actionExecutors) != 0 {
				t.Errorf("reading performed %d actions, want none", len(ctx.actionExecutors))
			}
			if _, err := ctx.ExecuteActionPerformedBy(lookupOne(t, rigs.idx, "test::rig::"+tc.action), rig, nil); err != nil {
				t.Fatal(err)
			}
			want("after the run", "3")
		})
	}
}
