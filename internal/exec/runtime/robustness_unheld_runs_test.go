package runtime

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// unheldRunsModel: each behavior runs with no object standing for the run, or gets its first value
// through that object; each requirement is false once the behavior has run.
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

	requirement def RunTwice { subject c : Again; require constraint { size(c.run) <= 1 } }
	part def Again {
		satisfy requirement sat : RunTwice;
		action run : Run [0..*];
		action twice { first start; then action one { perform run; } then action two { perform run; } then done; }
	}

	requirement def OptionalMachine { subject c : Stating; require constraint { isEmpty(c.run.x) or c.run.x <= 3 } }
	part def Stating { satisfy requirement sat : OptionalMachine; state run : Machine [0..1]; }

	requirement def MachineCounted { subject c : StatesCounted; require constraint { size(c.run) == 0 } }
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
		{"ManyRuns", "ManyRuns::run", false, CheckViolation},
		{"Emptied", "Emptied::run", false, CheckViolation},
		{"Deriving", "Deriving::run", false, CheckViolation},
		// The second run replaces the ended first, which is then not counted: one or more have run.
		{"Again", "Again::twice", false, CheckUnevaluated},
		{"Stating", "Stating::run", true, CheckViolation},
		{"StatesCounted", "StatesCounted::run", true, CheckViolation},
		{"Writing", "Writing::run", false, CheckViolation},
		{"StateWriting", "StateWriting::run", true, CheckViolation},
		{"Holder", "Holder::run", false, CheckViolation},
	} {
		t.Run(tc.object, func(t *testing.T) {
			searchUnheldRun(t, m, tc.object, tc.run, tc.state, tc.want)
		})
	}
}

// TestRuntimeRobustnessSubsettedRuns checks that a condition on what both a run and a feature
// subsetting its feature hold is not evaluated, for that reason, in whatever order it reads them.
func TestRuntimeRobustnessSubsettedRuns(t *testing.T) {
	behaviors := map[string]string{
		"action": "def Run { attribute x : Integer := 0; first start; then action raise { assign x := 5; } then done; }",
		"state":  "def Run { attribute x : Integer := 0; entry; then busy; state busy { entry action { assign x := 5; } } }",
	}
	for _, kind := range slices.Sorted(maps.Keys(behaviors)) {
		for name, condition := range map[string]string{
			"alone":                  "c.run.x <= 3",
			"before_the_subsetter":   "c.run.x <= 3 and c.s.x >= 0",
			"after_the_subsetter":    "c.s.x >= 0 and c.run.x <= 3",
			"count_then_value":       "c.s.x >= 0 and (size(c.run) >= 0 and c.run.x <= 3)",
			"count_before_subsetter": "(size(c.run) >= 0 and c.run.x <= 3) and c.s.x >= 0",
			"value_then_count":       "c.s.x >= 0 and (c.run.x <= 3 and size(c.run) >= 0)",
		} {
			t.Run(kind+"/"+name, func(t *testing.T) {
				m := parseLibraryModel(t, fmt.Sprintf(`package test {
	private import ScalarValues::*;
	private import SequenceFunctions::*;
	%[1]s %[2]s
	requirement def Limit { subject c : Subsetted; require constraint { %[3]s } }
	part def Subsetted { satisfy requirement sat : Limit; %[1]s run : Run [0..*]; %[1]s s : Run :> run; }
}`, kind, behaviors[kind], condition))
				searchUnheldRun(t, m, "Subsetted", "Subsetted::run", kind == "state", CheckUnevaluated, "operator '<=' is not defined for a sequence")
			})
		}
	}
}

// TestRuntimeRobustnessCountedRuns checks what size answers as runs follow one another, on the
// object and on the one its image makes: exact until a run replaces an ended one.
func TestRuntimeRobustnessCountedRuns(t *testing.T) {
	m := parseLibraryModel(t, unheldRunsModel)
	ctx, err := m.fresh()
	if err != nil {
		t.Fatal(err)
	}
	self, err := ctx.Instantiate(lookupOne(t, m.idx, "test::ManyRuns"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"1", UndeterminedText} {
		// The requirement the run makes false is not what is judged here.
		_, _ = ctx.ExecuteActionPerformedBy(lookupOne(t, m.idx, "test::ManyRuns::run"), self, nil)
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
		const size = "SequenceFunctions::size(run)"
		if here, got := FormatValue(mustEvalOn(t, ctx, self, size)), FormatValue(mustEvalOn(t, dst, made, size)); here != want || got != want {
			t.Errorf("size(run) = %s, in the image's object %s, want %s", here, got, want)
		}
	}
}

// TestRuntimeRobustnessRunsBesideSubsetters checks that a feature counts a run and the objects its
// subsetters hold, up to its upper bound, on an object made to be read as on one made to run.
func TestRuntimeRobustnessRunsBesideSubsetters(t *testing.T) {
	m := parseLibraryModel(t, `package test {
	private import ScalarValues::*;
	action def Run { attribute x : Integer := 0; first start; then action raise { assign x := 5; } then done; }
	part def Reader;
	part def Open { action run : Run [0..*]; action s : Run :> run; }
	part def Full { action run : Run [2]; action s : Run :> run; action u : Run :> run; }
	part anOpen : Open;
	part aFull : Full;
}`)
	for _, c := range []struct{ part, def, values string }{
		{"test::anOpen", "test::Open", "[0, 5]"},
		{"test::aFull", "test::Full", ""},
	} {
		for _, read := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/read=%t", c.part, read), func(t *testing.T) {
				ctx, err := m.fresh()
				if err != nil {
					t.Fatal(err)
				}
				var self *Instance
				if read {
					reader, err := ctx.Instantiate(lookupOne(t, m.idx, "test::Reader"))
					if err != nil {
						t.Fatal(err)
					}
					id, _ := mustEvalOn(t, ctx, reader, c.part).Object()
					self, _ = ctx.Instance(id)
				} else if self, err = ctx.Instantiate(lookupOne(t, m.idx, c.part)); err != nil {
					t.Fatal(err)
				}
				if _, err := ctx.ExecuteActionPerformedBy(lookupOne(t, m.idx, c.def+"::run"), self, nil); err != nil {
					t.Fatal(err)
				}
				if got := FormatValue(mustEvalOn(t, ctx, self, "SequenceFunctions::size("+c.part+".run)")); got != "2" {
					t.Errorf("size(run) = %s, want 2", got)
				}
				if got := FormatValue(mustEvalOn(t, ctx, self, c.part+".run.x")); c.values != "" && got != c.values {
					t.Errorf("run.x = %s, want %s", got, c.values)
				}
			})
		}
	}
}

// searchUnheldRun checks that check answers want of run performed by an object of part, and
// that explore agrees; reasons are what each says where the satisfaction was not evaluated.
func searchUnheldRun(t *testing.T, m *exploreModel, object, behavior string, state bool, want CheckVerdict, reasons ...string) {
	t.Helper()
	part, run := lookupOne(t, m.idx, "test::"+object), lookupOne(t, m.idx, "test::"+behavior)
	start := performedBy(part, run)
	if state {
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
	if report.Verdict != want {
		t.Errorf("check: %s, want %s", report.Status(), want)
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
	if failed := x.FailedLinearizations() != 0; failed != (want == CheckViolation) || (!failed && x.Complete()) {
		t.Errorf("explore: failed %v, complete %v, want what check answers: %s", failed, x.Complete(), want)
	}
	for _, reason := range reasons {
		for engine, unevaluated := range map[string][]string{"check": report.Unevaluated, "explore": x.Unevaluated} {
			if !strings.Contains(strings.Join(unevaluated, "; "), reason) {
				t.Errorf("%s: not evaluated for %q, want %q", engine, unevaluated, reason)
			}
		}
	}
}
