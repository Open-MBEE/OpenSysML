package runtime

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// checkModel checks the action named in the model under the options given.
func checkModel(t *testing.T, m *exploreModel, name string, budget CheckBudget, opts CheckOptions, props ...CheckProperty) *CheckReport {
	t.Helper()
	report, err := checkModelErr(t, m, name, budget, opts, props...)
	if err != nil {
		t.Fatalf("check %s: %v", name, err)
	}
	return report
}

func checkModelErr(t *testing.T, m *exploreModel, name string, budget CheckBudget, opts CheckOptions, props ...CheckProperty) (*CheckReport, error) {
	t.Helper()
	sym := m.action(t, name)
	return Check(context.Background(), m.fresh, starterOf(sym), budget, opts, props)
}

func starterOf(sym *symbols.Symbol) Starter {
	return func(ctx *Context) (*Invocation, error) {
		exec, err := ctx.CreateActionExecutor(sym)
		if err != nil {
			return nil, err
		}
		return &Invocation{Actions: []*ActionExecutor{exec}}, nil
	}
}

// checkStart checks the invocation the starter starts, under the default bounds.
func checkStart(t *testing.T, m *exploreModel, start Starter, opts CheckOptions, props ...CheckProperty) *CheckReport {
	t.Helper()
	report, err := Check(context.Background(), m.fresh, start, CheckBudget{}, opts, props)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	return report
}

// invocationOf starts the actions and the state machines, performed by no object.
func invocationOf(actions, states []*symbols.Symbol) Starter {
	return func(ctx *Context) (*Invocation, error) {
		inv := &Invocation{}
		for _, sym := range actions {
			exec, err := ctx.CreateActionExecutor(sym)
			if err != nil {
				inv.Release()
				return nil, err
			}
			inv.Actions = append(inv.Actions, exec)
		}
		for _, sym := range states {
			exec, err := ctx.CreateStateExecutor(sym)
			if err != nil {
				inv.Release()
				return nil, err
			}
			inv.States = append(inv.States, exec)
		}
		return inv, nil
	}
}

// action is the one action a single-action invocation runs.
func (inv *Invocation) action() *ActionExecutor { return inv.Actions[0] }

// An invocation that started nothing has an outcome holding nothing.
func TestEmptyInvocationHasAnEmptyOutcome(t *testing.T) {
	outcome := (&Invocation{}).Outcome()
	if outcome.FinalState != "" || len(outcome.StateVisits) != 0 || len(outcome.Outputs) != 0 {
		t.Errorf("outcome of an empty invocation = %v, want nothing held", outcome)
	}
	if got := outcome.String(); got != "no outputs" {
		t.Errorf("an empty invocation's outcome spells %q, want no outputs", got)
	}
}

// performedBy starts the action performed by a fresh instance of the part.
func performedBy(part, action *symbols.Symbol) Starter {
	return func(ctx *Context) (*Invocation, error) {
		self, err := ctx.Instantiate(part)
		if err != nil {
			return nil, err
		}
		exec, err := ctx.CreateActionExecutorFor(action, self)
		if err != nil {
			return nil, err
		}
		return &Invocation{Actions: []*ActionExecutor{exec}}, nil
	}
}

func reduced() CheckOptions   { return CheckOptions{Reduce: true} }
func unreduced() CheckOptions { return CheckOptions{} }

func conformanceModel(t *testing.T, name string) *exploreModel {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("testdata", "conformance", name+".sysml"))
	if err != nil {
		t.Fatal(err)
	}
	return parseExploreModel(t, string(text))
}

func divergentValues(report *CheckReport, feature string) []string {
	for _, d := range report.Divergent {
		if d.Feature == feature {
			values := make([]string, len(d.Values))
			for i, v := range d.Values {
				values[i] = v.Value
			}
			return values
		}
	}
	return nil
}

// The oracle: a join waits for its slowest branch, so `arrived` is 3 on every
// schedule and nothing diverges.
func TestCheckJoinWaitsForSlowestBranch(t *testing.T) {
	m := conformanceModel(t, "action_join_waits_for_slowest_branch")
	for _, opts := range []CheckOptions{reduced(), unreduced()} {
		report := checkModel(t, m, "gather", CheckBudget{}, opts)
		if report.Verdict != CheckExhaustive {
			t.Fatalf("reduce=%v: verdict %s, violations %v", opts.Reduce, report.Status(), report.Violations)
		}
		if len(report.Finals) != 1 {
			t.Fatalf("reduce=%v: %d finals, want 1: %+v", opts.Reduce, len(report.Finals), report.Finals)
		}
		if got := report.Finals[0].Values["arrived"]; got != "3" {
			t.Fatalf("reduce=%v: arrived = %s, want 3", opts.Reduce, got)
		}
		if got := report.Finals[0].Values["seen"]; got != "3" {
			t.Fatalf("reduce=%v: seen = %s, want 3", opts.Reduce, got)
		}
	}
}

func TestCheckConcurrentRepeatedArrivalsCompleteAsOneOutcome(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile(filepath.Join("testdata", "conformance", "action_step_multiplicity_concurrent_arrivals.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	m := parseLibraryModel(t, string(src))
	for _, opts := range []CheckOptions{reduced(), unreduced()} {
		report := checkModel(t, m, "ConcurrentArrivals", CheckBudget{}, opts)
		if report.Verdict != CheckExhaustive {
			t.Fatalf("reduce=%v: verdict %s, violations %v", opts.Reduce, report.Status(), report.Violations)
		}
		if len(report.Finals) != 1 {
			t.Fatalf("reduce=%v: %d finals, want one: %+v", opts.Reduce, len(report.Finals), report.Finals)
		}
		if got := report.Finals[0].Values["c"]; got != "4" {
			t.Fatalf("reduce=%v: c = %q, want 4", opts.Reduce, got)
		}
		if strings.HasPrefix(report.Finals[0].Outcome, "error:") {
			t.Fatalf("reduce=%v: final outcome %q is an error", opts.Reduce, report.Finals[0].Outcome)
		}
	}
}

// The oracle: two branches writing one feature leave it with either value;
// the flags each branch sets alone do not diverge.
func TestCheckForkBranchesWriteOneFeatureDiverge(t *testing.T) {
	m := conformanceModel(t, "action_fork_branches_write_one_feature")
	for _, opts := range []CheckOptions{reduced(), unreduced()} {
		report := checkModel(t, m, "clash", CheckBudget{}, opts)
		if report.Verdict != CheckDivergent {
			t.Fatalf("reduce=%v: verdict %s, violations %v", opts.Reduce, report.Status(), report.Violations)
		}
		if got := divergentValues(report, "x"); strings.Join(got, ",") != "1,2" {
			t.Fatalf("reduce=%v: x diverges over %v, want [1 2]", opts.Reduce, got)
		}
		for _, flag := range []string{"leftRan", "rightRan"} {
			if got := divergentValues(report, flag); got != nil {
				t.Fatalf("reduce=%v: %s diverges over %v, want not", opts.Reduce, flag, got)
			}
		}
		if len(report.Finals) != 2 {
			t.Fatalf("reduce=%v: %d finals, want 2", opts.Reduce, len(report.Finals))
		}
		for _, final := range report.Finals {
			if len(final.Witness.Choices) == 0 || final.Witness.Trace == "" {
				t.Fatalf("reduce=%v: final %s has no witness", opts.Reduce, final.Outcome)
			}
		}
	}
}

// A completed state is a stable state: a property false only there is a
// violation on the schedule completing, at the depth that completes it.
func TestCheckEvaluatesPropertiesAtCompletion(t *testing.T) {
	m := conformanceModel(t, "action_join_waits_for_slowest_branch")
	incomplete := CheckProperty{Name: "incomplete", Holds: func(_ *Context, inv *Invocation) (bool, error) {
		exec := inv.action()
		return exec.State() != StateCompleted, nil
	}}
	for _, opts := range []CheckOptions{reduced(), unreduced()} {
		report := checkModel(t, m, "gather", CheckBudget{}, opts, incomplete)
		if report.Verdict != CheckViolation || len(report.Violations) != 1 {
			t.Fatalf("reduce=%v: %s, violations %v; want the one at completion", opts.Reduce, report.Status(), report.Violations)
		}
		v := report.Violations[0]
		if v.Kind != ViolationProperty || v.Name != "incomplete" || v.Depth != report.MaxDepth || len(v.Witness.Choices) == 0 {
			t.Fatalf("reduce=%v: violation %+v, want incomplete false at the completing depth %d", opts.Reduce, v, report.MaxDepth)
		}
		r := replayWitness(t, m, starterOf(m.action(t, "gather")), v.Witness, "completion", incomplete)
		if r.Err != nil || r.Inv.action().State() != StateCompleted {
			t.Fatalf("reduce=%v: the replay ends %s with %v, want complete", opts.Reduce, r.Inv.action().State(), r.Err)
		}
	}
	// An action complete before any move is the same state.
	single := parseExploreModel(t, `package test {
		action lone { first start; then done; }
	}`)
	report := checkModel(t, single, "lone", CheckBudget{}, reduced(), incomplete)
	if report.Verdict != CheckViolation || len(report.Violations) != 1 || report.Violations[0].Depth != report.MaxDepth {
		t.Fatalf("%s, violations %v; want the one at completion", report.Status(), report.Violations)
	}
}

// Naming the features to report narrows divergence to them.
func TestCheckDivergenceOfNamedFeaturesOnly(t *testing.T) {
	m := conformanceModel(t, "action_fork_branches_write_one_feature")
	report := checkModel(t, m, "clash", CheckBudget{}, CheckOptions{Reduce: true, Diverge: []string{"leftRan"}})
	if report.Verdict != CheckExhaustive {
		t.Fatalf("verdict %s, want exhaustive; divergent %v", report.Status(), report.Divergent)
	}
}

// The reduction explores fewer moves than the full search and reaches the same finals.
func TestCheckReductionExploresFewerMoves(t *testing.T) {
	m := conformanceModel(t, "action_join_waits_for_slowest_branch")
	with := checkModel(t, m, "gather", CheckBudget{}, reduced())
	without := checkModel(t, m, "gather", CheckBudget{}, unreduced())
	if with.Moves >= without.Moves {
		t.Fatalf("reduced search made %d moves, unreduced %d", with.Moves, without.Moves)
	}
	if with.States > without.States {
		t.Fatalf("reduced search visited %d states, unreduced %d", with.States, without.States)
	}
}

// A search stopped by its caller reports how far it got.
func TestCheckStopsWhenCancelled(t *testing.T) {
	m := conformanceModel(t, "action_join_waits_for_slowest_branch")
	stop, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Check(stop, m.fresh, starterOf(m.action(t, "gather")), CheckBudget{}, reduced(), nil)
	var stopped *CheckStopped
	if !errors.As(err, &stopped) || !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want CheckStopped wrapping context.Canceled", err)
	}
}

// A check stopped while its start's own draws are being enumerated begins no further start
// and reports the stop: the machine here draws its entry order at the start and rests at
// once, so no search ever reads the stop.
func TestCheckStopsWhenCancelledAmongStarts(t *testing.T) {
	m := parseExploreModel(t, `package test {
		state def Region { entry; then r1; state r1; }
		state machine {
			entry; then work;
			state work parallel {
				state a : Region;
				state b : Region;
			}
		}
	}`)
	stop, cancel := context.WithCancel(context.Background())
	cancel()
	starts := 0
	fresh := func() (*Context, error) {
		starts++
		return m.fresh()
	}
	_, err := Check(stop, fresh, invocationOf(nil, []*symbols.Symbol{m.state(t, "machine")}), CheckBudget{}, reduced(), nil)
	var stopped *CheckStopped
	if !errors.As(err, &stopped) || !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want CheckStopped wrapping context.Canceled", err)
	}
	if starts != 0 {
		t.Fatalf("starts = %d, want none begun after the stop", starts)
	}
}

// A stop raised while the last start is running, past the poll that opened it, is still
// reported rather than swallowed by the report over the starts that did finish.
func TestCheckStopsWhenCancelledDuringLastStart(t *testing.T) {
	m := parseExploreModel(t, `package test {
		state def Region { entry; then r1; state r1; }
		state machine {
			entry; then work;
			state work parallel {
				state a : Region;
				state b : Region;
			}
		}
	}`)
	stop, cancel := context.WithCancel(context.Background())
	defer cancel()
	starts := 0
	fresh := func() (*Context, error) {
		if starts++; starts == 2 {
			cancel()
		}
		return m.fresh()
	}
	_, err := Check(stop, fresh, invocationOf(nil, []*symbols.Symbol{m.state(t, "machine")}), CheckBudget{}, reduced(), nil)
	var stopped *CheckStopped
	if !errors.As(err, &stopped) || !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want CheckStopped wrapping context.Canceled", err)
	}
	if starts != 2 {
		t.Fatalf("starts = %d, want the two entry orders", starts)
	}
}

// Every witness the check writes replays to the state it claims and leaves its trace.
func TestCheckWitnessesReplay(t *testing.T) {
	for _, c := range []struct{ file, action string }{
		{"action_join_waits_for_slowest_branch", "gather"},
		{"action_fork_branches_write_one_feature", "clash"},
	} {
		m := conformanceModel(t, c.file)
		report := checkModel(t, m, c.action, CheckBudget{}, reduced())
		start := starterOf(m.action(t, c.action))
		for _, final := range report.Finals {
			replayWitness(t, m, start, final.Witness, final.Outcome)
		}
		for _, d := range report.Divergent {
			for _, v := range d.Values {
				replayWitness(t, m, start, v.Witness, d.Feature+" = "+v.Value)
			}
		}
	}
}

func replayWitness(t *testing.T, m *exploreModel, start Starter, w Witness, claim string, props ...CheckProperty) *Replayed {
	t.Helper()
	parsed, err := ParseWitness(w.String())
	if err != nil {
		t.Fatalf("%s: parsing the witness: %v", claim, err)
	}
	if parsed.Trace != w.Trace || parsed.Fails != w.Fails || parsed.Property != w.Property || len(parsed.Choices) != len(w.Choices) {
		t.Fatalf("%s: the witness reads back otherwise:\n%s", claim, w)
	}
	r, err := Replay(context.Background(), m.fresh, start, parsed, props)
	if err != nil {
		t.Fatalf("%s: replay: %v", claim, err)
	}
	return r
}

// The checker's replay follows a token order drawn once the clock retried a step
// as the runtime's does: the witness explore writes for the model whose step 3 is
// retried re-runs to the trace and value it claims, the kept move taken at the retry.
func TestCheckReplayFollowsAnOrderDrawnAfterTheClockRetriesAStep(t *testing.T) {
	t.Parallel()
	m, _ := clockRetriedModel(t)
	start := starterOf(m.action(t, "wake"))
	choices, err := ParseChoices("step 3: 2@performed first of 2@performed, 3@direct\nstep 4: 2@writeOne first of 2@writeOne, 3@direct\n")
	if err != nil {
		t.Fatal(err)
	}
	ctx, _ := m.fresh()
	mustSchedule(t, ctx, ReplayPolicy(choices))
	trace := NewTraceRecorder()
	ctx.SetTrace(trace)
	inv, err := start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := inv.Actions[0].RunToCompletion(); err != nil {
		t.Fatal(err)
	}
	if err := ctx.Unfollowed(); err != nil {
		t.Fatal(err)
	}
	r := replayWitness(t, m, start, Witness{Choices: choices, Trace: trace.String()}, "x = 2")
	if got := r.outcome(); got != "x = 2" || r.Err != nil {
		t.Fatalf("the replay reached %s, %v; want x = 2", got, r.Err)
	}
}

// The witnesses of a check over several behaviors replay: a second action begun
// beside `clash` shifts the step at which its branches race, and each divergent
// value's witness re-runs to the value it claims.
func TestCheckWitnessesOfSeveralBehaviorsReplay(t *testing.T) {
	m := parseExploreModel(t, `package test {
		private import ScalarValues::*;
		action clash {
			attribute x : Integer = 0;
			first start;
			fork split;
			action left { assign x := 1; }
			action right { assign x := 2; }
			join sync;
			done;
			succession first start then split;
			succession first split then left;
			succession first split then right;
			succession first left then sync;
			succession first right then sync;
			succession first sync then done;
		}
		action tick {
			attribute n : Integer = 0;
			first start;
			then action one assign n := n + 1;
			then action two assign n := n + 1;
			then done;
		}
	}`)
	clash, tick := m.action(t, "clash"), m.action(t, "tick")
	start := func(ctx *Context) (*Invocation, error) {
		inv := &Invocation{}
		for _, sym := range []*symbols.Symbol{tick, clash} {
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
	var xs []string
	for _, d := range report.Divergent {
		if !strings.HasSuffix(d.Feature, "x") {
			continue
		}
		for _, v := range d.Values {
			xs = append(xs, v.Value)
			r := replayWitness(t, m, start, v.Witness, d.Feature+" = "+v.Value)
			if got, err := r.FinalValue(d.Feature); err != nil || got != v.Value {
				t.Errorf("replaying %s reached %s = %s, %v; want %s", FormatChoices(v.Witness.Choices), d.Feature, got, err, v.Value)
			}
		}
	}
	slices.Sort(xs)
	if !slices.Equal(xs, []string{"1", "2"}) {
		t.Fatalf("x ends as %v, want 1 and 2", xs)
	}
}

// A witness altered to another schedule does not replay: the disagreement is reported.
func TestCheckReplayDisagreesWithATamperedWitness(t *testing.T) {
	m := conformanceModel(t, "action_fork_branches_write_one_feature")
	report := checkModel(t, m, "clash", CheckBudget{}, reduced())
	w := report.Finals[0].Witness
	other := Witness{Choices: report.Finals[1].Witness.Choices, Trace: w.Trace}
	_, err := Replay(context.Background(), m.fresh, starterOf(m.action(t, "clash")), other, nil)
	var dis *ReplayDisagreement
	if !errors.As(err, &dis) || !errors.Is(err, ErrReplayDisagrees) {
		t.Fatalf("replay = %v, want a ReplayDisagreement", err)
	}
}

// A replay whose caller goes away mid-run stops with the caller's error, not a
// disagreement: the context is cancelled once the run is under way, and every
// step of the witness left is skipped.
func TestCheckReplayStopsWhenCancelled(t *testing.T) {
	m := conformanceModel(t, "action_fork_branches_write_one_feature")
	report := checkModel(t, m, "clash", CheckBudget{}, reduced())
	w := report.Finals[0].Witness
	stop, cancel := context.WithCancel(context.Background())
	defer cancel()
	fresh := func() (*Context, error) {
		cancel()
		return m.fresh()
	}
	r, err := Replay(stop, fresh, starterOf(m.action(t, "clash")), w, nil)
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrReplayDisagrees) {
		t.Fatalf("replay = %v, want context.Canceled", err)
	}
	if r == nil || r.Inv == nil || r.Ctx.Trace().String() == w.Trace {
		t.Fatalf("the replay ran to the claimed state after being cancelled")
	}
	if _, err := Replay(stop, m.fresh, starterOf(m.action(t, "clash")), w, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("replay under a cancelled context = %v, want context.Canceled", err)
	}
}

// A performed action's witness lists the choices of every run of the context: the
// performer's own behaviors run before the action starts, and their choice points
// come first. Each divergent value replays, so `this.<name>` is witnessed.
func TestCheckWitnessesAPerformedActionThroughItsPerformer(t *testing.T) {
	t.Parallel()
	m := parseLibraryModel(t, `package test {
		private import ScalarValues::*;
		part def Tank {
			attribute level : Integer = 0;
			perform action fill {
				first start;
				fork split;
				action a { assign this.level := 1; }
				action b { assign this.level := 2; }
				join sync;
				done;
				succession first start then split;
				succession first split then a;
				succession first split then b;
				succession first a then sync;
				succession first b then sync;
				succession first sync then done;
			}
		}
	}`)
	fill := m.idx.LookupQualified("test::Tank::fill")[0]
	tank := m.idx.LookupQualified("test::Tank")[0]
	start := performedBy(tank, fill)
	report, err := Check(context.Background(), m.fresh, start, CheckBudget{}, CheckOptions{Reduce: true, Diverge: []string{"this.level"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := divergentValues(report, "this.level"); !slices.Equal(got, []string{"1", "2"}) {
		t.Fatalf("this.level diverges over %v, want [1 2]: %s", got, report.Status())
	}
	for _, d := range report.Divergent {
		for _, v := range d.Values {
			if len(v.Witness.Choices) != 2 {
				t.Fatalf("%s = %s: witness %s, want the performer's move and the action's", d.Feature, v.Value, FormatChoices(v.Witness.Choices))
			}
			replayWitness(t, m, start, v.Witness, d.Feature+" = "+v.Value)
		}
	}
}

// A name given to Diverge selects one namespace: `level` the action's own
// attribute, `this.level` the performer's, though both are spelled level.
func TestCheckDivergeNamesTellTheActionsFeaturesFromThePerformers(t *testing.T) {
	t.Parallel()
	m := parseLibraryModel(t, `package test {
		private import ScalarValues::*;
		part def Tank {
			attribute level : Integer = 0;
			perform action fill {
				attribute level : Integer = 0;
				first start;
				fork split;
				action a { assign this.level := 1; assign level := 1; }
				action b { assign this.level := 2; assign level := 2; }
				join sync;
				done;
				succession first start then split;
				succession first split then a;
				succession first split then b;
				succession first a then sync;
				succession first b then sync;
				succession first sync then done;
			}
		}
	}`)
	fill := m.idx.LookupQualified("test::Tank::fill")[0]
	tank := m.idx.LookupQualified("test::Tank")[0]
	start := performedBy(tank, fill)
	features := func(report *CheckReport) []string {
		var names []string
		for _, d := range report.Divergent {
			names = append(names, d.Feature)
		}
		return names
	}
	for _, tc := range []struct {
		diverge []string
		want    []string
	}{
		{nil, []string{"level", "this.level"}},
		{[]string{"level"}, []string{"level"}},
		{[]string{"this.level"}, []string{"this.level"}},
		{[]string{"level", "this.level"}, []string{"level", "this.level"}},
	} {
		report, err := Check(context.Background(), m.fresh, start, CheckBudget{}, CheckOptions{Reduce: true, Diverge: tc.diverge}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := features(report); !slices.Equal(got, tc.want) {
			t.Errorf("Diverge %v reports %v divergent, want %v", tc.diverge, got, tc.want)
		}
		for _, name := range tc.want {
			if got := divergentValues(report, name); !slices.Equal(got, []string{"1", "2"}) {
				t.Errorf("Diverge %v: %s diverges over %v, want [1 2]", tc.diverge, name, got)
			}
		}
	}
}

// Diverge selects any feature the performer holds, an attribute or not: two
// schedules leaving a selected item differently are two outcomes, though the
// outcome's own rendering carries the performer's attributes only.
func TestCheckDivergeTellsOutcomesApartByANonAttributeOfThePerformer(t *testing.T) {
	t.Parallel()
	m := parseLibraryModel(t, `package test {
		private import ScalarValues::*;
		part def Tank {
			item mode : String = "idle";
			perform action fill {
				first start;
				fork split;
				action a { assign this.mode := "filling"; }
				action b { assign this.mode := "draining"; }
				join sync;
				done;
				succession first start then split;
				succession first split then a;
				succession first split then b;
				succession first a then sync;
				succession first b then sync;
				succession first sync then done;
			}
		}
	}`)
	fill := m.idx.LookupQualified("test::Tank::fill")[0]
	tank := m.idx.LookupQualified("test::Tank")[0]
	start := performedBy(tank, fill)
	report, err := Check(context.Background(), m.fresh, start, CheckBudget{}, CheckOptions{Reduce: true, Diverge: []string{"this.mode"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Finals) != 2 {
		t.Fatalf("%d finals, want the two this.mode tells apart: %s", len(report.Finals), report.Status())
	}
	if got := divergentValues(report, "this.mode"); !slices.Equal(got, []string{`"draining"`, `"filling"`}) {
		t.Fatalf("this.mode diverges over %v, want [\"draining\" \"filling\"]: %s", got, report.Status())
	}
	for _, final := range report.Finals {
		if !strings.Contains(final.Outcome, "this.mode = "+final.Values["this.mode"]) {
			t.Errorf("final %q does not spell this.mode = %s", final.Outcome, final.Values["this.mode"])
		}
	}
}

// A constraint of the performer evaluated at every state is a property: the
// schedule reaching a state where it is false is the violation, once, and its
// witness replays to that state.
func TestCheckPropertyOfThePerformerIsWitnessed(t *testing.T) {
	t.Parallel()
	m := parseLibraryModel(t, `package test {
		private import ScalarValues::*;
		part def Tank {
			attribute level : Integer = 0;
			constraint low { level < 2 }
			perform action fill {
				first start;
				fork split;
				action a { assign this.level := 1; }
				action b { assign this.level := 2; }
				join sync;
				done;
				succession first start then split;
				succession first split then a;
				succession first split then b;
				succession first a then sync;
				succession first b then sync;
				succession first sync then done;
			}
		}
	}`)
	fill := m.idx.LookupQualified("test::Tank::fill")[0]
	tank := m.idx.LookupQualified("test::Tank")[0]
	low := m.idx.LookupQualified("test::Tank::low")[0]
	start := performedBy(tank, fill)
	prop := CheckProperty{Name: "low", Holds: func(ctx *Context, inv *Invocation) (bool, error) {
		exec := inv.action()
		result, err := ctx.CheckConstraintOn(low, tank.Scope, exec.Performer())
		if err != nil && !errors.Is(err, ErrViolated) {
			return false, err
		}
		return result.Holds, nil
	}}
	for _, opts := range []CheckOptions{reduced(), unreduced()} {
		report, err := Check(context.Background(), m.fresh, start, CheckBudget{}, opts, []CheckProperty{prop})
		if err != nil {
			t.Fatal(err)
		}
		if report.Verdict != CheckViolation || len(report.Violations) != 1 {
			t.Fatalf("reduce=%v: %s, violations %v; want low false once", opts.Reduce, report.Status(), report.Violations)
		}
		v := report.Violations[0]
		if v.Kind != ViolationProperty || v.Name != "low" {
			t.Fatalf("reduce=%v: violation %+v, want the property low", opts.Reduce, v)
		}
		r := replayWitness(t, m, start, v.Witness, "low false", prop)
		holds, err := prop.Holds(r.Ctx, r.Inv)
		if err != nil || holds {
			t.Fatalf("reduce=%v: replayed to a state where low = %v, %v; want false", opts.Reduce, holds, err)
		}
	}
}

// Runtime failures after the root run starts are violations on the schedule
// that reaches them, each with its witness.
func TestCheckReportsFailuresAsViolations(t *testing.T) {
	cases := []struct {
		name, action, src string
		kind              ViolationKind
		err               error
	}{
		{"join starvation", "starve", `package test {
			action starve {
				first start;
				ref action stranded;
				join sync;
				done;
				succession first start then sync;
				succession first stranded then sync;
				succession first sync then done;
			}
		}`, violationDeadlock, ErrActionDeadlock},
		{"unbound parameter", "outer", `package test {
			private import ScalarValues::*;
			action def Adder { in a : Integer[1]; in b : Integer[1]; out sum : Integer; first step; action step { assign sum := a + b; } }
			action adder : Adder;
			action outer {
				attribute a : Integer = 1;
				first start;
				then action run {
					if a > 0 {
						perform adder;
					}
				}
				then done;
			}
		}`, ViolationFailure, errUnboundParameter},
		{"all guards false", "pick", `package test {
			private import ScalarValues::*;
			action pick {
				attribute level : Integer = 5;
				first start;
				action low;
				action high;
				done;
				succession first start then choose;
				succession first low then done;
				succession first high then done;
				decide choose;
				if level > 10 then low;
				if level > 20 then high;
			}
		}`, ViolationFailure, errNoEnabledSuccession},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := parseExploreModel(t, c.src)
			report := checkModel(t, m, c.action, CheckBudget{}, reduced())
			if report.Verdict != CheckViolation || len(report.Violations) != 1 {
				t.Fatalf("verdict %s, violations %v; want one violation", report.Status(), report.Violations)
			}
			v := report.Violations[0]
			if v.Kind != c.kind || !errors.Is(v.Err, c.err) {
				t.Fatalf("violation %s (%v), want %s wrapping %v", v.Kind, v.Err, c.kind, c.err)
			}
			if v.Witness.Fails != v.Err.Error() {
				t.Fatalf("the witness claims %q, want the violation's %v", v.Witness.Fails, v.Err)
			}
			if v.Depth > 0 {
				r := replayWitness(t, m, starterOf(m.action(t, c.action)), v.Witness, c.name)
				if !errors.Is(r.Err, c.err) {
					t.Fatalf("the replay ends with %v, want %v", r.Err, c.err)
				}
			}
			// The same schedule claiming a state the run goes on from does not replay.
			state := Witness{Choices: v.Witness.Choices, Trace: v.Witness.Trace}
			_, err := Replay(context.Background(), m.fresh, starterOf(m.action(t, c.action)), state, nil)
			if !errors.Is(err, ErrReplayDisagrees) {
				t.Fatalf("replay of the schedule without its failure = %v, want a disagreement", err)
			}
		})
	}
}

func TestCheckReturnsInvalidSubflowAsSetupFailure(t *testing.T) {
	m := parseExploreModel(t, `package test {
		action outer {
			first leg;
			action leg {
				first a;
				action a;
				succession first a then missing;
			}
		}
	}`)
	_, err := Check(context.Background(), m.fresh, starterOf(m.action(t, "outer")), CheckBudget{}, reduced(), nil)
	var setup *SetupError
	if !errors.As(err, &setup) || !errors.Is(err, errInvalidActionFlow) {
		t.Fatalf("check error = %v; want SetupError wrapping errInvalidActionFlow", err)
	}
}

// The check lets go of the executor it started once the search ends, its bodies
// paused along the way or not. The clock drives it no further and a step of it is
// the released executor's refusal.
func TestCheckReleasesItsExecutorHoweverTheSearchEnds(t *testing.T) {
	t.Parallel()
	want := map[string]bool{
		"action_explore_performed_and_accept_due_together": true,
		"action_fork_branches_write_one_feature":           true,
	}
	for _, c := range checkCorpus(t) {
		if !want[c.name] {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			var started *ActionExecutor
			start := func(ctx *Context) (*Invocation, error) {
				inv, err := c.start(ctx)
				if err != nil {
					return nil, err
				}
				started = inv.action()
				return inv, nil
			}
			if _, err := Check(context.Background(), c.model.fresh, start, CheckBudget{}, reduced(), nil); err != nil {
				t.Fatalf("check = %v", err)
			}
			if started == nil {
				t.Fatal("the check started no executor")
			}
			if err := started.Step(); !errors.Is(err, ErrExecutorReleased) {
				t.Fatalf("a step of the executor after the check = %v, want %v", err, ErrExecutorReleased)
			}
			if slices.ContainsFunc(started.ctx.clock.waiters, func(w clockWaiter) bool { return w == started }) {
				t.Fatal("the clock still drives the executor after the check")
			}
		})
	}
}

// A failing move that leaves no trace and makes no choice is still replayed: the
// witness claims the failure, so a replay makes the move and must raise it, and
// the same schedule claiming another failure disagrees.
func TestCheckReplaysAFailureLeavingNoTrace(t *testing.T) {
	m := parseExploreModel(t, `package test {
		action def Bad { action a; action b; succession first a then b; succession first b then a; }
		action outer {
			first start;
			then action run : Bad;
			then done;
		}
	}`)
	report := checkModel(t, m, "outer", CheckBudget{}, reduced())
	if report.Verdict != CheckViolation || len(report.Violations) != 1 {
		t.Fatalf("%s, violations %v; want one failure", report.Status(), report.Violations)
	}
	v := report.Violations[0]
	if v.Kind != ViolationFailure || !errors.Is(v.Err, errInvalidActionFlow) || v.Depth != 2 {
		t.Fatalf("violation %+v, want the flow without a start after two moves", v)
	}
	// The trace is the first move's alone: invoking Bad fails before it leaves any.
	if v.Witness.Trace != "step 1: token 1@run" || len(v.Witness.Choices) != 0 || v.Witness.Fails == "" {
		t.Fatalf("witness %+v, want the trace before the failing move, no choice and the failure", v.Witness)
	}
	start := starterOf(m.action(t, "outer"))
	if r := replayWitness(t, m, start, v.Witness, "no initial node"); !errors.Is(r.Err, errInvalidActionFlow) {
		t.Fatalf("the replay ends with %v, want %v", r.Err, errInvalidActionFlow)
	}
	other := Witness{Trace: v.Witness.Trace, Fails: "another failure"}
	var dis *ReplayDisagreement
	if _, err := Replay(context.Background(), m.fresh, start, other, nil); !errors.As(err, &dis) || !strings.Contains(dis.Reason, "otherwise than claimed") {
		t.Fatalf("replay claiming another failure = %v, want a disagreement naming both", err)
	}
}

// An accept whose `via` port does not resolve is the routing error on every
// schedule that brings it a message to route, never a deadlock: the checker
// reaches the accept's move both before and after the sibling branch's write.
func TestCheckReportsAnUnresolvedViaPortAsTheRoutingError(t *testing.T) {
	t.Parallel()
	m := parseLibraryModel(t, `package test {
		private import ScalarValues::*;
		port def Chan { out attribute v : Integer; }
		part def Listener {
			port out : Chan;
			port other : ~Chan;
			port in : ~Chan = 1 / 0;
			connect out to other;
			action listen {
				attribute got : Integer = 0;
				attribute fed : Boolean = false;
				first start;
				fork f;
				action feed { send 4 via out; }
				action noteFed { assign fed := true; }
				action reader accept v : Integer via in;
				action note { assign got := reader.v; }
				join j;
				done;
				succession first start then f;
				succession first f then feed;
				succession first f then reader;
				succession first feed then noteFed;
				succession first reader then note;
				succession first noteFed then j;
				succession first note then j;
				succession first j then done;
			}
		}
	}`)
	listen := m.idx.LookupQualified("test::Listener::listen")[0]
	part := m.idx.LookupQualified("test::Listener")[0]
	start := performedBy(part, listen)
	for _, opts := range []CheckOptions{reduced(), unreduced()} {
		report, err := Check(context.Background(), m.fresh, start, CheckBudget{}, opts, nil)
		if err != nil {
			t.Fatal(err)
		}
		if report.Verdict != CheckViolation || len(report.Violations) != 2 {
			t.Fatalf("reduce=%v: %s with %d violations, want the routing error on both schedules", opts.Reduce, report.Status(), len(report.Violations))
		}
		for _, v := range report.Violations {
			if v.Kind != ViolationFailure || !errors.Is(v.Err, ErrDivisionByZero) {
				t.Fatalf("reduce=%v: violation %s (%v), want the port's %v", opts.Reduce, v.Kind, v.Err, ErrDivisionByZero)
			}
			if errors.Is(v.Err, ErrAcceptDeadlock) || errors.Is(v.Err, ErrActionDeadlock) {
				t.Fatalf("reduce=%v: the routing failure is reported as a deadlock: %v", opts.Reduce, v.Err)
			}
			r := replayWitness(t, m, start, v.Witness, "accept via in")
			if !errors.Is(r.Err, ErrDivisionByZero) {
				t.Fatalf("reduce=%v: the replay ends with %v, want %v", opts.Reduce, r.Err, ErrDivisionByZero)
			}
		}
	}
}

// A loop through a merge stops at the depth bound, named, without claiming exhaustiveness.
func TestCheckMergeLoopHitsTheDepthBound(t *testing.T) {
	m := parseExploreModel(t, `package test {
		private import ScalarValues::*;
		action spin {
			attribute n : Integer = 0;
			first start;
			merge m;
			action a { assign n := n + 1; }
			succession first start then m;
			succession first m then a;
			succession first a then m;
		}
	}`)
	report := checkModel(t, m, "spin", CheckBudget{Depth: 12}, reduced())
	if report.Verdict != CheckWithinBounds {
		t.Fatalf("verdict %s, want within bounds", report.Status())
	}
	if !slices.Contains(report.BoundsHit, "depth") {
		t.Fatalf("bounds hit %v, want depth", report.BoundsHit)
	}
	if report.MaxDepth != 12 {
		t.Fatalf("max depth %d, want 12", report.MaxDepth)
	}
	bounded := checkModel(t, m, "spin", CheckBudget{States: 5}, reduced())
	if bounded.Verdict != CheckWithinBounds || !slices.Contains(bounded.BoundsHit, "states") || bounded.States != 5 {
		t.Fatalf("%s, want the states bound hit at 5 states", bounded.Status())
	}
	// The executor's own action-step budget is a bound named as that budget, its limit kept.
	limits := DefaultBudgets()
	limits.MaxActionSteps = 9
	fresh := func() (*Context, error) {
		ctx, err := m.fresh()
		if err != nil {
			return nil, err
		}
		return ctx, ctx.SetBudgets(limits)
	}
	stepped, err := Check(context.Background(), fresh, starterOf(m.action(t, "spin")), CheckBudget{}, reduced(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if stepped.Verdict != CheckWithinBounds || !slices.Equal(stepped.BoundsHit, []string{BoundActionSteps}) || stepped.MaxDepth != 9 {
		t.Fatalf("%s, bounds %v, want only %s hit at depth 9", stepped.Status(), stepped.BoundsHit, BoundActionSteps)
	}
	if got, ok := ExecutorBound(BoundActionSteps, stepped.Limits); !ok || got != 9 {
		t.Fatalf("%s limit %d, want 9", BoundActionSteps, got)
	}
}

// A state the depth bound cut under a long schedule is searched again when a
// shorter one reaches it, so what lies within the shorter one's bound is found.
func TestCheckSearchesAgainWhatTheDepthBoundCutFromAShorterWay(t *testing.T) {
	m := parseExploreModel(t, `package test {
		private import ScalarValues::*;
		action detour {
			attribute n : Integer = 0;
			first start;
			decide pick;
			merge m1;
			merge m2;
			merge m3;
			merge meet;
			action bump { assign n := n + 1; }
			done;
			succession first start then pick;
			succession first pick if n >= 0 then m1;
			succession first pick if n >= 0 then meet;
			succession first m1 then m2;
			succession first m2 then m3;
			succession first m3 then meet;
			succession first meet then bump;
			succession first bump then done;
		}
	}`)
	low := CheckProperty{Name: "low", Holds: func(_ *Context, inv *Invocation) (bool, error) {
		exec := inv.action()
		return exec.Data()["n"].Const.Int < 1, nil
	}}
	// The short way makes n = 1 after 4 moves, the long way after 7: with a bound
	// between, the long way (searched first) is cut at meet, the short way is not.
	for _, depth := range []int{4, 5, 6} {
		report := checkModel(t, m, "detour", CheckBudget{Depth: depth}, reduced(), low)
		if report.Verdict != CheckViolation || len(report.Violations) != 1 {
			t.Fatalf("depth %d: %s, want the violation the short way reaches", depth, report.Status())
		}
		if v := report.Violations[0]; v.Kind != ViolationProperty || v.Name != "low" || v.Depth != 4 {
			t.Fatalf("depth %d: violation %s at depth %d, want low at depth 4", depth, v, v.Depth)
		}
		if !slices.Contains(report.BoundsHit, "depth") {
			t.Fatalf("depth %d: bounds hit %v, want depth", depth, report.BoundsHit)
		}
	}
	// With room for both ways nothing is cut, and the search is exhaustive.
	report := checkModel(t, m, "detour", CheckBudget{Depth: 8}, reduced(), low)
	if report.Verdict != CheckViolation || len(report.BoundsHit) != 0 {
		t.Fatalf("depth 8: %s, want a violation with no bound hit", report.Status())
	}
}

// Every executor budget the search can exhaust is a bound of its own, named by
// its budget, its limit that budget's.
func TestCheckNamesEachExecutorBudget(t *testing.T) {
	limits := Budgets{MaxSteps: 1, MaxActionSteps: 2, MaxStateEvents: 3, MaxDoSteps: 4, MaxElements: 5}
	cases := []struct {
		err   error
		name  string
		limit int64
	}{
		{ErrStepLimitExceeded, BoundSteps, 1},
		{ErrActionStepLimitExceeded, BoundActionSteps, 2},
		{ErrStateEventLimitExceeded, BoundEvents, 3},
		{budgetExceeded(ErrStateEventLimitExceeded, "behaviors", errBehaviorBudget), BoundBehaviors, 3},
		{ErrDoStepLimitExceeded, BoundDoSteps, 4},
		{ErrElementLimitExceeded, BoundElements, 5},
	}
	if len(cases) != len(ExecutorBounds) {
		t.Fatalf("%d cases over %d bounds %v", len(cases), len(ExecutorBounds), ExecutorBounds)
	}
	for _, c := range cases {
		name, ok := boundOf(fmt.Errorf("wrapped: %w", c.err))
		if !ok || name != c.name || !slices.Contains(ExecutorBounds, name) {
			t.Fatalf("%v names %q, want %s among %v", c.err, name, c.name, ExecutorBounds)
		}
		if limit, ok := ExecutorBound(name, limits); !ok || limit != c.limit {
			t.Fatalf("%s limit %d, want %d", name, limit, c.limit)
		}
	}
	if _, ok := boundOf(ErrActionDeadlock); ok {
		t.Fatal("a deadlock is not a bound")
	}
	if _, ok := ExecutorBound("depth", limits); ok {
		t.Fatal("depth is the search's bound, not the executor's")
	}
}

// Parking the last token on the clock is a move like any other: the search
// settles by advancing the clock to the earliest wait, never by a failure.
func TestCheckSettlesTimedBranchesOnTheClock(t *testing.T) {
	t.Parallel()
	m := parseLibraryModel(t, `package test {
		private import SI::*;
		private import ScalarValues::*;
		action timers {
			attribute x : Integer = 0;
			first start;
			fork split;
			action slow accept after 2 [s];
			action slowWrite { assign x := 1; }
			action fast accept after 1 [s];
			action fastWrite { assign x := 2; }
			join sync;
			done;
			succession first start then split;
			succession first split then slow;
			succession first split then fast;
			succession first slow then slowWrite;
			succession first fast then fastWrite;
			succession first slowWrite then sync;
			succession first fastWrite then sync;
			succession first sync then done;
		}
	}`)
	report := checkModel(t, m, "timers", CheckBudget{}, reduced())
	if report.Verdict != CheckExhaustive {
		t.Fatalf("verdict %s, want exhaustive", report.Status())
	}
	// The slow branch always writes last: no divergence over `x`.
	if got := divergentValues(report, "x"); got != nil {
		t.Fatalf("x diverges over %v, want the slow write to stand on every schedule", got)
	}
	if len(report.Finals) != 1 || report.Finals[0].Values["x"] != "1" {
		t.Fatalf("finals %v, want one with x = 1", report.Finals)
	}
}

// A loop that reaches states already visited ends: the visited set closes it.
func TestCheckVisitedStatesCloseALoop(t *testing.T) {
	m := parseExploreModel(t, `package test {
		private import ScalarValues::*;
		action toggle {
			attribute on : Boolean = false;
			first start;
			merge m;
			action flip { assign on := not on; }
			succession first start then m;
			succession first m then flip;
			succession first flip then m;
		}
	}`)
	report := checkModel(t, m, "toggle", CheckBudget{}, reduced())
	if report.Verdict != CheckExhaustive {
		t.Fatalf("verdict %s, want exhaustive", report.Status())
	}
	// start, then m and flip with `on` each way, the first pass through flip apart.
	if report.States != 7 {
		t.Fatalf("%d states for a two-valued loop, want 7", report.States)
	}
}

// Objects a set holds are told apart in the canonical form by their place in the
// set's order: each of a decision's ways marks one of three workers and the
// states differ afterwards in nothing but which, so both are searched on and
// the first worker's status is read as 1 on one schedule and 0 on the other.
func TestCheckTellsSetMembersApartInTheVisitedSet(t *testing.T) {
	t.Parallel()
	m := parseLibraryModel(t, `package test {
		private import ScalarValues::*;
		private import Collections::*;
		part def Worker { attribute status : Integer = 0; }
		part def Team :> Set { part workers : Worker[3] :>> elements; }
		part team : Team;
		action def Mark { in w : Worker; first step; action step { assign w.status := 1; } }
		action staff {
			attribute idx : Integer = 0;
			attribute seen : Integer = 0;
			first start;
			decide pick;
			action one { assign idx := 1; }
			action two { assign idx := 2; }
			merge chosen;
			action mark : Mark { in w = team.workers#(idx); }
			action reset { assign idx := 0; }
			action read { assign seen := team.workers#(1).status; }
			done;
			succession first start then pick;
			succession first pick if idx == 0 then one;
			succession first pick if idx == 0 then two;
			succession first one then chosen;
			succession first two then chosen;
			succession first chosen then mark;
			succession first mark then reset;
			succession first reset then read;
			succession first read then done;
		}
	}`)
	report := checkModel(t, m, "staff", CheckBudget{}, CheckOptions{Reduce: true, Diverge: []string{"seen"}})
	if report.Verdict != CheckDivergent || len(report.BoundsHit) != 0 || len(report.Finals) != 2 {
		t.Fatalf("%s with %d finals, want divergent, exhaustive, with one final per worker marked", report.Status(), len(report.Finals))
	}
	if got := divergentValues(report, "seen"); !slices.Equal(got, []string{"0", "1"}) {
		t.Fatalf("seen diverges over %v, want {0, 1}", got)
	}
	ctx, err := m.fresh()
	if err != nil {
		t.Fatal(err)
	}
	exec, err := ctx.CreateActionExecutor(m.action(t, "staff"))
	if err != nil {
		t.Fatal(err)
	}
	if err := exec.RunToCompletion(); err != nil {
		t.Fatal(err)
	}
	form := (&Invocation{Actions: []*ActionExecutor{exec}}).canonicalState(nil)
	for _, path := range []string{"workers[0]", "workers[1]", "workers[2]"} {
		if !strings.Contains(form.text, "object test::team#1."+path+": ") {
			t.Errorf("canonical form names no object at %s:\n%s", path, form.text)
		}
	}
}

// A feature a final leaves unset is still reported, as UnsetText: a branch that
// may or may not set one makes it divergent over the value and `<unset>`, for
// the action's own and the performer's alike.
func TestCheckKeepsAnUnsetFeatureInADivergence(t *testing.T) {
	t.Parallel()
	m := parseLibraryModel(t, `package test {
		private import ScalarValues::*;
		part def Tank {
			attribute mark : Integer;
			action fill {
				attribute x : Integer = 0;
				attribute y : Integer;
				first start;
				fork split;
				action left { assign x := 1; }
				decide look;
				if x == 1 then note;
				else idle;
				action note { assign y := 1; assign this.mark := 1; }
				action idle;
				merge meet;
				join sync;
				done;
				succession first start then split;
				succession first split then left;
				succession first split then look;
				succession first note then meet;
				succession first idle then meet;
				succession first left then sync;
				succession first meet then sync;
				succession first sync then done;
			}
		}
	}`)
	fill := m.idx.LookupQualified("test::Tank::fill")[0]
	tank := m.idx.LookupQualified("test::Tank")[0]
	start := performedBy(tank, fill)
	for _, diverge := range [][]string{nil, {"y", "this.mark"}} {
		for _, opts := range []CheckOptions{reduced(), unreduced()} {
			opts.Diverge = diverge
			report, err := Check(context.Background(), m.fresh, start, CheckBudget{}, opts, nil)
			if err != nil {
				t.Fatal(err)
			}
			if report.Verdict != CheckDivergent {
				t.Fatalf("Diverge %v, reduce=%v: %s, violations %v", diverge, opts.Reduce, report.Status(), report.Violations)
			}
			for _, name := range []string{"y", "this.mark"} {
				if got := divergentValues(report, name); !slices.Equal(got, []string{"1", UnsetText}) {
					t.Errorf("Diverge %v, reduce=%v: %s diverges over %v, want [1 %s]: %s", diverge, opts.Reduce, name, got, UnsetText, report.Status())
				}
			}
			if diverge == nil && divergentValues(report, "x") != nil {
				t.Errorf("reduce=%v: x diverges: %s", opts.Reduce, report.Status())
			}
			for _, d := range report.Divergent {
				for _, v := range d.Values {
					replayWitness(t, m, start, v.Witness, d.Feature+" = "+v.Value)
				}
			}
		}
	}
}

// The action's own features are told from a performed node's by what the
// lowered graph declares, not by punctuation: an attribute named 'a.b' is the
// action's own, and a `node.pin` path selects the node's output.
func TestCheckDivergeTellsAQuotedNameFromANodePath(t *testing.T) {
	m := parseExploreModel(t, `package test {
		private import ScalarValues::*;
		action def Mark { out tag : Integer; first set; action set { assign tag := 1; } }
		action race {
			attribute 'a.b' : Integer = 0;
			first start;
			fork split;
			action left { assign 'a.b' := 1; }
			action right { assign 'a.b' := 2; }
			action marker : Mark;
			join sync;
			done;
			succession first start then split;
			succession first split then left;
			succession first split then right;
			succession first split then marker;
			succession first left then sync;
			succession first right then sync;
			succession first marker then sync;
			succession first sync then done;
		}
	}`)
	for _, diverge := range [][]string{nil, {"a.b"}, {"a.b", "marker.tag"}} {
		report := checkModel(t, m, "race", CheckBudget{}, CheckOptions{Reduce: true, Diverge: diverge})
		if got := divergentValues(report, "a.b"); !slices.Equal(got, []string{"1", "2"}) {
			t.Errorf("Diverge %v: 'a.b' diverges over %v, want [1 2]: %s", diverge, got, report.Status())
		}
		if len(report.Divergent) != 1 {
			t.Errorf("Diverge %v: %d features divergent, want 'a.b' alone: %s", diverge, len(report.Divergent), report.Status())
		}
		for _, final := range report.Finals {
			if _, held := final.Values["marker.tag"]; held != slices.Contains(diverge, "marker.tag") {
				t.Errorf("Diverge %v: final holds marker.tag = %v", diverge, held)
			}
		}
	}
	report := checkModel(t, m, "race", CheckBudget{}, CheckOptions{Reduce: true, Diverge: []string{"marker.tag"}})
	if len(report.Divergent) != 0 || report.Finals[0].Values["marker.tag"] != "[1]" {
		t.Fatalf("Diverge marker.tag: %s, finals %v; want marker.tag = [1] on every schedule", report.Status(), report.Finals)
	}
}

// A Diverge name nothing answers to fails the check, typed, rather than silently
// selecting nothing; a feature declared but never valued is answered to, as unset.
func TestCheckRejectsAnUnknownDivergeName(t *testing.T) {
	m := parseExploreModel(t, `package test {
		private import ScalarValues::*;
		action def Mark { out tag : Integer; first set; action set { assign tag := 1; } }
		action lone {
			attribute x : Integer = 0;
			attribute later : Integer;
			first start;
			then action marker : Mark;
			then done;
		}
	}`)
	for _, name := range []string{"y", "this.x", "marker.nope", "nobody.tag", "x.y"} {
		_, err := checkModelErr(t, m, "lone", CheckBudget{}, CheckOptions{Reduce: true, Diverge: []string{"x", name}})
		var unknown *unknownCheckFeatureError
		if !errors.As(err, &unknown) || !errors.Is(err, ErrUnknownCheckFeature) || unknown.Name != name {
			t.Errorf("Diverge %s: %v, want ErrUnknownCheckFeature naming it", name, err)
		}
	}
	report := checkModel(t, m, "lone", CheckBudget{}, CheckOptions{Reduce: true, Diverge: []string{"later", "marker.tag"}})
	if report.Verdict != CheckExhaustive || len(report.Finals) != 1 {
		t.Fatalf("%s, want one final", report.Status())
	}
	if values := report.Finals[0].Values; values["later"] != UnsetText || values["marker.tag"] != "[1]" {
		t.Fatalf("final values %v, want later unset and marker.tag = [1]", values)
	}
}

// A Diverge path under a node's own performances is told from the lowered flows,
// so a misspelt one fails the check even when no schedule completes to say so.
func TestCheckRejectsAnUnknownDeepDivergePathWhenNoScheduleCompletes(t *testing.T) {
	m := parseExploreModel(t, `package test {
		private import ScalarValues::*;
		action def Emit { out v : Integer; first set; action set { assign v := 1; } }
		action def Work { first start; then action output : Emit; then done; }
		action stuck {
			attribute x : Integer = 0;
			first start;
			action worker : Work;
			ref action stranded;
			join sync;
			done;
			succession first start then worker;
			succession first worker then sync;
			succession first stranded then sync;
			succession first sync then done;
		}
	}`)
	for _, name := range []string{"worker.output.typo", "worker.nope.v", "worker.output.v.deeper"} {
		_, err := checkModelErr(t, m, "stuck", CheckBudget{}, CheckOptions{Reduce: true, Diverge: []string{name}})
		var unknown *unknownCheckFeatureError
		if !errors.As(err, &unknown) || unknown.Name != name {
			t.Errorf("Diverge %s: %v, want ErrUnknownCheckFeature naming it", name, err)
		}
	}
	report := checkModel(t, m, "stuck", CheckBudget{}, CheckOptions{Reduce: true, Diverge: []string{"worker.output.v"}})
	if report.Verdict != CheckViolation || len(report.Violations) != 1 || report.Violations[0].Kind != violationDeadlock {
		t.Fatalf("%s, want the deadlock alone", report.Status())
	}
	if len(report.Finals) != 0 {
		t.Fatalf("%d finals, want none: no schedule completes", len(report.Finals))
	}
}

// A path under a call tied on its arguments' types is told by the performances:
// one no performance holds fails an exhaustive check, while a bounded search that
// stops short of the performance keeps its bounded report.
func TestCheckKeepsABoundedReportWhenAPathUnderATiedCallIsUnreached(t *testing.T) {
	t.Parallel()
	m := parseLibraryModel(t, `package test {
		private import ScalarValues::*;
		package Tags {
			action def tag { in x : Integer; in y : Real; out mark : Integer; first step; action step { assign mark := 1; } }
			action def tag { in x : Real; in y : Integer; out result : Integer; first step; action step { assign result := 2; } }
		}
		calc def same { in v; v }
		action outer {
			private import Tags::*;
			attribute p = same(1.5);
			attribute q = same(2);
			first start;
			then action byResult = tag(x = p, y = q);
			then action fin;
			then done;
		}
	}`)
	report := checkModel(t, m, "outer", CheckBudget{}, CheckOptions{Reduce: true, Diverge: []string{"byResult.result"}})
	if report.Verdict != CheckExhaustive || len(report.Finals) != 1 || report.Finals[0].Values["byResult.result"] != "[2]" {
		t.Fatalf("%s, finals %+v: want the one final holding byResult.result = [2]", report.Status(), report.Finals)
	}
	_, err := checkModelErr(t, m, "outer", CheckBudget{}, CheckOptions{Reduce: true, Diverge: []string{"byResult.mark"}})
	var unknown *unknownCheckFeatureError
	if !errors.As(err, &unknown) || unknown.Name != "byResult.mark" {
		t.Fatalf("exhaustive: %v, want ErrUnknownCheckFeature naming byResult.mark", err)
	}
	for _, name := range []string{"byResult.result", "byResult.mark"} {
		report, err := checkModelErr(t, m, "outer", CheckBudget{States: 1}, CheckOptions{Reduce: true, Diverge: []string{name}})
		if err != nil {
			t.Fatalf("Diverge %s under a states bound: %v, want a bounded report", name, err)
		}
		if report.Verdict != CheckWithinBounds || !slices.Contains(report.BoundsHit, "states") {
			t.Fatalf("Diverge %s under a states bound: %s, want no violation within bounds naming states", name, report.Status())
		}
	}
}

// A property may read what no footprint names, so a check with properties
// searches every interleaving: a property false only where one branch ran
// ahead of the other is found either way round, and the outcome-only search still reduces.
func TestCheckSearchesEveryOrderUnderAProperty(t *testing.T) {
	m := parseExploreModel(t, `package test {
		private import ScalarValues::*;
		action pair {
			attribute a : Integer = 0;
			attribute b : Integer = 0;
			first start;
			fork split;
			action left { assign a := 1; }
			then action leftAgain { assign a := 2; }
			action right { assign b := 1; }
			then action rightAgain { assign b := 2; }
			join sync;
			done;
			succession first start then split;
			succession first split then left;
			succession first split then right;
			succession first leftAgain then sync;
			succession first rightAgain then sync;
			succession first sync then done;
		}
	}`)
	at := func(exec *ActionExecutor, name string) int64 { return exec.Results()[name].Const.Int }
	notLeftFirst := CheckProperty{Name: "notLeftFirst", Holds: func(_ *Context, inv *Invocation) (bool, error) {
		exec := inv.action()
		return !(at(exec, "a") == 2 && at(exec, "b") == 0), nil
	}}
	notRightFirst := CheckProperty{Name: "notRightFirst", Holds: func(_ *Context, inv *Invocation) (bool, error) {
		exec := inv.action()
		return !(at(exec, "b") == 2 && at(exec, "a") == 0), nil
	}}
	outcomes := checkModel(t, m, "pair", CheckBudget{}, reduced())
	if full := checkModel(t, m, "pair", CheckBudget{}, unreduced()); outcomes.Moves >= full.Moves {
		t.Fatalf("outcome-only search made %d moves, unreduced %d; want fewer", outcomes.Moves, full.Moves)
	}
	for _, p := range []CheckProperty{notLeftFirst, notRightFirst} {
		report := checkModel(t, m, "pair", CheckBudget{}, reduced(), p)
		if report.Verdict != CheckViolation || len(report.Violations) != 1 || report.Violations[0].Name != p.Name {
			t.Fatalf("%s under the reduction: %s, violations %v; want it false once", p.Name, report.Status(), report.Violations)
		}
		replayWitness(t, m, starterOf(m.action(t, "pair")), report.Violations[0].Witness, p.Name, p)
	}
}

// A sender and its receiver can contend before the other signal is sent.
// The check and the re-run must classify that due order from the same state.
func TestCheckReplaysRacingSends(t *testing.T) {
	t.Parallel()
	m := parseLibraryModel(t, `package test {
    private import ScalarValues::*;

    attribute def Permit;
    attribute def Request;

    part def Receiver {
        attribute permitted : Boolean = false;
        attribute granted : Boolean = false;

        exhibit state Gate {
            entry; then waiting;
            state waiting;
            state ready { entry action { assign permitted := true; } }

            transition first waiting accept Request do assign granted := true then waiting;
            transition first waiting accept Permit then ready;
        }
    }

    constraint onlyWithPermit { not endpoint.granted or endpoint.permitted }

    part endpoint : Receiver;

    action sendBoth {
        first start;
        then fork race;
        action request send new Request() to endpoint;
        action grant send new Permit() to endpoint;
        join sent;
        succession race then request;
        succession race then grant;
        succession request then sent;
        succession grant then sent;
        succession sent then done;
    }
}`)
	endpoint := m.idx.LookupQualified("test::endpoint")[0]
	machine := m.idx.LookupQualified("test::Receiver::Gate")[0]
	safe := m.idx.LookupQualified("test::onlyWithPermit")[0]
	environment := m.action(t, "sendBoth")
	start := func(ctx *Context) (*Invocation, error) {
		self, err := ctx.Instantiate(endpoint)
		if err != nil {
			return nil, err
		}
		state, _, err := ctx.StartStatePerformedBy(machine, self)
		if err != nil {
			return nil, err
		}
		action, err := ctx.CreateActionExecutor(environment)
		if err != nil {
			return nil, err
		}
		return &Invocation{Actions: []*ActionExecutor{action}, States: []*StateExecutor{state}}, nil
	}
	prop := CheckProperty{Name: "onlyWithPermit", Holds: func(ctx *Context, _ *Invocation) (bool, error) {
		result, err := ctx.CheckConstraintOn(safe, safe.Scope, nil)
		if err != nil && !errors.Is(err, ErrViolated) {
			return false, err
		}
		return result.Holds, nil
	}}
	report := checkStart(t, m, start, reduced(), prop)
	if report.Verdict != CheckViolation || len(report.Violations) != 1 ||
		report.Violations[0].Kind != ViolationProperty || report.Violations[0].Name != prop.Name {
		t.Fatalf("%s, violations %v; want one onlyWithPermit violation", report.Status(), report.Violations)
	}
	replayWitness(t, m, start, report.Violations[0].Witness, "onlyWithPermit false", prop)
}

// A property failing to evaluate is a failure whose witness names the property
// and what it raised; its replay evaluates the property again and holds the
// witness to it, so a replay given another property, or none, disagrees.
func TestCheckReplaysAPropertyThatFailsToEvaluate(t *testing.T) {
	m := conformanceModel(t, "action_fork_branches_write_one_feature")
	start := starterOf(m.action(t, "clash"))
	offline := errors.New("the sensor is offline")
	sensor := CheckProperty{Name: "sensor", Holds: func(_ *Context, inv *Invocation) (bool, error) {
		exec := inv.action()
		if exec.State() == StateCompleted && exec.Results()["x"].Const.Int == 2 {
			return false, offline
		}
		return true, nil
	}}
	report := checkModel(t, m, "clash", CheckBudget{}, reduced(), sensor)
	if report.Verdict != CheckViolation || len(report.Violations) != 1 {
		t.Fatalf("%s, violations %v; want the sensor's failure once", report.Status(), report.Violations)
	}
	v := report.Violations[0]
	if v.Kind != ViolationFailure || !errors.Is(v.Err, offline) || v.Witness.Property != "sensor" || v.Witness.Fails != offline.Error() {
		t.Fatalf("violation %+v, want the sensor failing as its witness claims", v)
	}
	if !strings.HasSuffix(v.Witness.String(), "\n\nproperty: sensor\nfails: "+offline.Error()) {
		t.Fatalf("witness:\n%s", v.Witness)
	}
	r := replayWitness(t, m, start, v.Witness, "sensor failing", sensor)
	if !errors.Is(r.Err, offline) {
		t.Fatalf("replay ends with %v, want the sensor's failure", r.Err)
	}
	quiet := CheckProperty{Name: "sensor", Holds: func(*Context, *Invocation) (bool, error) { return false, nil }}
	for name, props := range map[string][]CheckProperty{"none": nil, "another": {quiet}} {
		var dis *ReplayDisagreement
		if _, err := Replay(context.Background(), m.fresh, start, v.Witness, props); !errors.As(err, &dis) {
			t.Errorf("replay given %s property: %v, want a ReplayDisagreement", name, err)
		}
	}
}

// TestCheckMassIsIndependentOfExploreScheduling: checking retains its mass
// semantics while exploration treats the same scheduler choices as nondeterministic.
func TestCheckMassIsIndependentOfExploreScheduling(t *testing.T) {
	m := parseExploreModel(t, `package test {
		private import ScalarValues::*;
		action a {
			attribute x : Integer = 0;
			first start;
			fork split;
			action div { assign x := 1 / 0; }
			action ref { assign x := 'm' + 1; }
			succession first start then split;
			succession first split then div;
			succession first split then ref;
		}
		action b {
			attribute y : Integer = 0;
			first start;
			then action w assign y := 1;
			then action third assign y := 'n' * 2;
		}
	}`)
	start := invocationOf([]*symbols.Symbol{m.action(t, "a"), m.action(t, "b")}, nil)
	leafOf := func(text string) string {
		switch {
		case strings.Contains(text, "division by zero"):
			return "div"
		case strings.Contains(text, "reference: m"):
			return "ref"
		case strings.Contains(text, "reference: n"):
			return "third"
		}
		return ""
	}

	report, err := Check(context.Background(), m.fresh, start, CheckBudget{}, unreduced(), nil)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	mass := make(map[string]float64)
	for _, v := range report.Violations {
		leaf := leafOf(v.Err.Error())
		if leaf == "" {
			t.Fatalf("violation %q names no leaf", v.Err)
		}
		mass[leaf] += v.Mass
	}

	x, err := Explore(context.Background(), mustPolicy(t, "explore"), m.fresh, func(ctx *Context) (Outcome, error) {
		run, err := beginInvocation(ctx, start)
		if err != nil {
			return Outcome{}, err
		}
		if err := run.inv.started(ctx); err != nil {
			return Outcome{}, err
		}
		for {
			if err := run.stabilize(); err != nil {
				return Outcome{}, err
			}
			if run.terminal() {
				return run.inv.Outcome(), nil
			}
			if err := run.step(owners(run.enabledMoves())); err != nil {
				return Outcome{}, err
			}
		}
	})
	if err != nil || !x.Complete() {
		t.Fatalf("explore: %v, %v", err, x)
	}
	for _, o := range x.Outcomes {
		if o.Probability != nil {
			t.Errorf("unweighted explored outcome %q has probability range %+v", o.Outcome, o.Probability)
		}
	}
	if x.weighted {
		t.Error("unweighted exploration reports Weighted() = true")
	}
	wantMass := map[string]float64{"div": 0.25, "ref": 0.25, "third": 0.5}
	for leaf, want := range wantMass {
		if math.Abs(mass[leaf]-want) > 1e-9 {
			t.Errorf("check's mass of the %s failure is %v, want %v", leaf, mass[leaf], want)
		}
	}
}
