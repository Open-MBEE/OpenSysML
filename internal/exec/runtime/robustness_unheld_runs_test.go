package runtime

import (
	"context"
	"testing"
)

// unheldRunsModel: each object's behavior runs with no object of its feature's own making to
// stand for the run, or has its first value written through that object; each requirement is
// false once the behavior has run.
const unheldRunsModel = `package test {
	private import ScalarValues::*;
	private import SequenceFunctions::*;

	action def Run { attribute x : Integer := 0; first start; then action raise { assign x := 5; } then done; }
	state def Machine { attribute x : Integer := 0; entry; then busy; state busy { entry action { assign x := 5; } } }

	requirement def OptionalRead { subject c : Optional; require constraint { isEmpty(c.run.x) or c.run.x <= 3 } }
	part def Optional { satisfy requirement sat : OptionalRead; action run : Run [0..1]; }

	requirement def OptionalCounted { subject c : Counted; require constraint { isEmpty(c.run) } }
	part def Counted { satisfy requirement sat : OptionalCounted; action run : Run [0..1]; }

	requirement def ManyCounted { subject c : ManyRuns; require constraint { size(c.run) == 0 } }
	part def ManyRuns { satisfy requirement sat : ManyCounted; action run : Run [0..*]; }

	requirement def ManyEmpty { subject c : Emptied; require constraint { isEmpty(c.run) } }
	part def Emptied { satisfy requirement sat : ManyEmpty; action run : Run [0..*]; }

	requirement def DerivedCounted { subject c : Deriving; require constraint { c.idle } }
	part def Deriving { satisfy requirement sat : DerivedCounted; action run : Run [0..*]; attribute idle : Boolean = isEmpty(run); }

	requirement def Beside { subject c : Subsetted; require constraint { c.s.x >= 0 and (size(c.run) >= 0 and c.run.x <= 3) } }
	part def Subsetted { satisfy requirement sat : Beside; action run : Run [0..*]; action s : Run :> run; }

	requirement def OptionalMachine { subject c : Stating; require constraint { isEmpty(c.run.x) or c.run.x <= 3 } }
	part def Stating { satisfy requirement sat : OptionalMachine; state run : Machine [0..1]; }

	requirement def MachineCounted { subject c : StatesCounted; require constraint { isEmpty(c.run) } }
	part def StatesCounted { satisfy requirement sat : MachineCounted; state run : Machine [0..*]; }

	requirement def FirstWrite { subject c : Writing; require constraint { c.clear } }
	part def Writing {
		satisfy requirement sat : FirstWrite;
		attribute clear : Boolean := true;
		action run {
			attribute y : Integer [0..1];
			first start;
			then action set { assign run.y := 5; }
			then action copy { assign clear := isEmpty(y); }
			then done;
		}
	}

	requirement def FirstStateWrite { subject c : StateWriting; require constraint { c.clear } }
	part def StateWriting {
		satisfy requirement sat : FirstStateWrite;
		attribute clear : Boolean := true;
		state run {
			attribute y : Integer [0..1];
			entry;
			then busy;
			state busy { entry action { first start; then action set { assign run.y := 5; } then action copy { assign clear := isEmpty(y); } then done; } }
		}
	}

	requirement def HeldRead { subject c : Holder; require constraint { isEmpty(c.held.run.x) or c.held.run.x <= 3 } }
	part def Idle { action run : Run [0..1]; }
	part def Holder {
		satisfy requirement sat : HeldRead;
		part held : Idle;
		action run { first start; then perform held.run; then done; }
	}
}`

// TestRuntimeRobustnessUnheldRuns checks that no search reports clean a satisfied requirement
// false of what a run holds, where no object of the feature's own making stands for the run.
func TestRuntimeRobustnessUnheldRuns(t *testing.T) {
	m := parseLibraryModel(t, unheldRunsModel)
	for _, tc := range []struct {
		object, run string
		state       bool
		want        CheckVerdict
	}{
		{"Optional", "Optional::run", false, CheckViolation},
		{"Counted", "Counted::run", false, CheckViolation},
		// More runs may have ended than are kept, so an open count is only bounded below.
		{"ManyRuns", "ManyRuns::run", false, CheckUnevaluated},
		{"Emptied", "Emptied::run", false, CheckViolation},
		{"Deriving", "Deriving::run", false, CheckViolation},
		{"Subsetted", "Subsetted::run", false, CheckUnevaluated},
		{"Stating", "Stating::run", true, CheckViolation},
		{"StatesCounted", "StatesCounted::run", true, CheckViolation},
		{"Writing", "Writing::run", false, CheckViolation},
		{"StateWriting", "StateWriting::run", true, CheckViolation},
		{"Holder", "Holder::run", false, CheckViolation},
	} {
		t.Run(tc.object, func(t *testing.T) {
			part, run := lookupOne(t, m.idx, "test::"+tc.object), lookupOne(t, m.idx, "test::"+tc.run)
			start := performedBy(part, run)
			if tc.state {
				start = func(ctx *Context) (*Invocation, error) {
					self, err := ctx.Instantiate(part)
					if err != nil {
						return nil, err
					}
					exec, err := ctx.CreateStateExecutorFor(run, self)
					if err != nil {
						return nil, err
					}
					return &Invocation{States: []*StateExecutor{exec}}, nil
				}
			}
			report, err := Check(context.Background(), m.fresh, start, CheckBudget{}, unreduced(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if report.Verdict != tc.want {
				t.Errorf("check: %s, want %s", report.Status(), tc.want)
			}
			// A machine explored with no advance is only started.
			x, err := Explore(context.Background(), mustPolicy(t, "explore"), m.fresh, func(ctx *Context) (Outcome, error) {
				inv, err := start(ctx)
				if err != nil {
					return Outcome{}, err
				}
				for _, exec := range inv.Actions {
					if err := exec.RunToCompletion(); err != nil {
						return Outcome{}, err
					}
				}
				return inv.Outcome(), nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if failed := x.FailedLinearizations() != 0; failed != (tc.want == CheckViolation) || (!failed && x.Complete()) {
				t.Errorf("explore: failed %v, complete %v, want what check answers: %s", failed, x.Complete(), tc.want)
			}
		})
	}
}
