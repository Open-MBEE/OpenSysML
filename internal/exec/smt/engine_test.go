package smt

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/exec/solve"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// document is one indexed document the engine is asked about: its index and the
// building model a surface would hand the analysis.
type document struct {
	idx   *symbols.Index
	model *analysis.Model
}

// indexed indexes src over the standard library, as the surfaces do.
func indexed(t *testing.T, path, src string) *document {
	t.Helper()
	idx := libs.NewModelIndex()
	sf := source.New(path, []byte(src))
	idx.AddDocument(path, parser.New(sf).ParseFile())
	idx.ExpandWildcardImports()
	model := &analysis.Model{
		Semantics: func() (*runtime.Model, error) {
			resolver := resolve.New(idx)
			m := runtime.NewModel(passes.NewTypedModel(resolver), resolver)
			m.SetExpressionParser(lower.ExpressionReader(parser.ParseOneExpression, m.Resolver()))
			m.RegisterSource(sf)
			return m, nil
		},
		Fresh: func(w *analysis.Worker) (*runtime.Context, error) {
			return runtime.NewContext(w.Model, 10000), nil
		},
	}
	return &document{idx: idx, model: model}
}

// holds is the Holds question about the behavior fqn names and the condition
// (none for deadlock freedom alone), the schedule free.
func (d *document) holds(t *testing.T, fqn, condition string) analysis.Question {
	t.Helper()
	behavior := lookup(t, d.idx, fqn)
	ask := &analysis.HoldsAsk{
		Behavior: behavior,
		Start: func(ctx *runtime.Context) (*runtime.ActionExecutor, error) {
			return ctx.CreateActionExecutor(behavior)
		},
	}
	if condition != "" {
		ask.Conditions = []*symbols.Symbol{lookup(t, d.idx, condition)}
	}
	return analysis.Question{Kind: analysis.Holds, Subject: fqn, Free: analysis.FreeSchedule, Holds: ask}
}

// engine is the smt engine over the discovered solver, skipping without one.
func engine(t *testing.T) *Engine {
	t.Helper()
	requireSolver(t)
	return New(nil)
}

// answer asks the engine one question under the budget.
func answer(t *testing.T, e *Engine, d *document, q analysis.Question, budget analysis.Budget) analysis.Result {
	t.Helper()
	result, err := e.Run(context.Background(), d.model, q, budget)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return result
}

// expect checks the claim and strength of an answer.
func expect(t *testing.T, result analysis.Result, claim analysis.Claim, strength analysis.Strength) {
	t.Helper()
	if result.Claim != claim || result.Strength != strength {
		t.Fatalf("answer %v/%v (%s), want %v/%v", result.Claim, result.Strength, result.Reason, claim, strength)
	}
}

// bound is the named bound of a result.
func bound(t *testing.T, result analysis.Result, name string) analysis.Bound {
	t.Helper()
	for _, b := range result.Bounds {
		if b.Name == name {
			return b
		}
	}
	t.Fatalf("no bound %q in %v", name, result.Bounds)
	return analysis.Bound{}
}

// TestEngineDescribesItself: the engine is `smt`, answers Holds and Sensitive with
// the schedule free over concrete inputs, replays, and reaches proof.
func TestEngineDescribesItself(t *testing.T) {
	e := New(nil)
	if e.Name() != EngineName {
		t.Fatalf("name %q", e.Name())
	}
	d := e.Describe()
	kinds := []analysis.Kind{analysis.Holds, analysis.Sensitive}
	if !slices.Equal(d.Questions, kinds) || !d.Replays || d.Authority != analysis.Proved {
		t.Fatalf("description %+v", d)
	}
	var _ analysis.External = e
}

// TestEngineRefusesWhatItDoesNotAnswer: another kind, a fixed schedule and a Holds
// question without its ask are each refused with the typed reason, free inputs are
// covered, and a solver's absence is the typed absence, from Process and from Covers alike.
func TestEngineRefusesWhatItDoesNotAnswer(t *testing.T) {
	d := indexed(t, "refuse.sysml", conditionsSrc)
	e := New(func() (*solve.Solver, error) { return &solve.Solver{Name: "z3", Path: "/bin/z3"}, nil })
	ok := d.holds(t, "test::A", "")
	cases := []struct {
		name string
		q    analysis.Question
		want error
	}{
		{"kind", analysis.Question{Kind: analysis.Outcomes, Free: analysis.FreeSchedule}, analysis.ErrNotAsked},
		{"schedule", analysis.Question{Kind: analysis.Holds, Holds: ok.Holds}, ErrScheduleFixed},
		{"ask", analysis.Question{Kind: analysis.Holds, Free: analysis.FreeSchedule}, analysis.ErrMalformedQuestion},
		{"behavior", analysis.Question{Kind: analysis.Holds, Free: analysis.FreeSchedule, Holds: &analysis.HoldsAsk{Start: ok.Holds.Start}}, analysis.ErrMalformedQuestion},
		{"start", analysis.Question{Kind: analysis.Holds, Free: analysis.FreeSchedule, Holds: &analysis.HoldsAsk{Behavior: ok.Holds.Behavior}}, analysis.ErrMalformedQuestion},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			coverage := e.Covers(d.model, c.q)
			if coverage.Covered || !errors.Is(coverage.Refusal, c.want) {
				t.Fatalf("coverage %+v, want %v", coverage, c.want)
			}
			if _, err := e.Run(context.Background(), d.model, c.q, analysis.Budget{}); !errors.Is(err, c.want) {
				t.Fatalf("run: %v, want %v", err, c.want)
			}
		})
	}
	if coverage := e.Covers(d.model, ok); !coverage.Covered {
		t.Fatalf("a Holds question with the schedule free is refused: %v", coverage.Refusal)
	}
	free := ok
	free.Free = analysis.FreeSchedule | analysis.FreeInputs
	if coverage := e.Covers(d.model, free); !coverage.Covered {
		t.Fatalf("a Holds question with the inputs free is refused: %v", coverage.Refusal)
	}
	if name, err := e.Process(); err != nil || name != "z3 at /bin/z3" {
		t.Fatalf("process %q, %v", name, err)
	}
	absent := New(func() (*solve.Solver, error) { return nil, solve.ErrNoSolver })
	var missing *analysis.ProcessAbsentError
	if _, err := absent.Process(); !errors.As(err, &missing) || missing.Engine != EngineName {
		t.Fatalf("process without a solver: %v", err)
	}
	if coverage := absent.Covers(d.model, ok); coverage.Covered || !errors.Is(coverage.Refusal, analysis.ErrProcessAbsent) {
		t.Fatalf("coverage without a solver: %+v", coverage)
	}
}

// TestEngineDecidesConditions: a violated requirement is witnessed and its witness replays; an
// unviolated constraint is proved within the bound and bounded when the bound cuts the run short.
func TestEngineDecidesConditions(t *testing.T) {
	e := engine(t)
	d := indexed(t, "conditions.sysml", conditionsSrc)

	violated := answer(t, e, d, d.holds(t, "test::A", "test::A::positive"), analysis.Budget{Depth: 4})
	expect(t, violated, analysis.ClaimViolated, analysis.Witnessed)
	if violated.Witness == nil {
		t.Fatal("no witness")
	}
	if _, ok := violated.Witness.Schedule.Replay(); !ok {
		t.Fatalf("witness schedule %s is not a replay", violated.Witness.Schedule)
	}
	if len(violated.Witness.Choices) != 0 {
		t.Fatalf("a straight-line run has no choice points, got %v", violated.Witness.Choices)
	}
	if len(violated.Values) != 1 || violated.Values[0].Err == nil {
		t.Fatalf("the interpreter's violation is not reported: %+v", violated.Values)
	}
	var violation *runtime.ViolationError
	if !errors.As(violated.Values[0].Err, &violation) {
		t.Fatalf("the interpreter's report %v is not a violation", violated.Values[0].Err)
	}

	proved := answer(t, e, d, d.holds(t, "test::A", "test::A::bounded"), analysis.Budget{Depth: 4})
	expect(t, proved, analysis.ClaimHolds, analysis.Proved)
	for _, b := range proved.Bounds {
		if b.Reached {
			t.Errorf("a proof reached bound %s", b.Name)
		}
	}
	if moves := bound(t, proved, "moves"); moves.Limit != 4 {
		t.Errorf("moves bound %+v, want the budget's depth", moves)
	}
	if unroll := bound(t, proved, "unroll"); unroll.Limit != DefaultUnroll {
		t.Errorf("unroll bound %+v, want %d", unroll, DefaultUnroll)
	}

	bounded := answer(t, e, d, d.holds(t, "test::A", "test::A::bounded"), analysis.Budget{Depth: 2})
	expect(t, bounded, analysis.ClaimHolds, analysis.Bounded)
	if moves := bound(t, bounded, "moves"); !moves.Reached {
		t.Errorf("moves bound %+v, want reached", moves)
	}
}

// TestEngineDecidesDeadlock: a join one branch never reaches deadlocks on every
// schedule, witnessed and replayed to the interpreter's own deadlock; a flow that
// completes is deadlock-free, proved.
func TestEngineDecidesDeadlock(t *testing.T) {
	e := engine(t)
	src := `package test {
	action def Stuck {
		first start;
		ref action stranded;
		join j;
		done;
		succession first start then j;
		succession first stranded then j;
		succession first j then done;
	}
	action def Flows {
		first start;
		fork f;
		action a;
		action b;
		join j;
		done;
		succession first start then f;
		succession first f then a;
		succession first f then b;
		succession first a then j;
		succession first b then j;
		succession first j then done;
	}
}`
	d := indexed(t, "deadlock.sysml", src)
	stuck := answer(t, e, d, d.holds(t, "test::Stuck", ""), analysis.Budget{Depth: 6})
	expect(t, stuck, analysis.ClaimViolated, analysis.Witnessed)
	if len(stuck.Values) != 1 || !errors.Is(stuck.Values[0].Err, runtime.ErrActionDeadlock) {
		t.Fatalf("the interpreter's deadlock is not reported: %+v", stuck.Values)
	}
	flows := answer(t, e, d, d.holds(t, "test::Flows", ""), analysis.Budget{Depth: 8})
	expect(t, flows, analysis.ClaimHolds, analysis.Proved)
}

// TestEngineRefusesWhatItDoesNotEncode: a body using a construct outside the
// encoding is not covered, naming the node, before any query is asked.
func TestEngineRefusesWhatItDoesNotEncode(t *testing.T) {
	src := `package test {
	action def Waits {
		first start;
		action wait accept s : Signal;
		done;
		succession first start then wait;
		succession first wait then done;
	}
	item def Signal;
}`
	d := indexed(t, "accept.sysml", src)
	// A solver that cannot run: any query asked would be the run's error.
	e := New(func() (*solve.Solver, error) { return &solve.Solver{Name: "none", Path: "/nonexistent"}, nil })
	result := answer(t, e, d, d.holds(t, "test::Waits", ""), analysis.Budget{Depth: 4})
	expect(t, result, analysis.ClaimNone, analysis.NotCovered)
	if !strings.Contains(result.Reason, ErrNotEncoded.Error()) || !strings.Contains(result.Reason, "wait") {
		t.Fatalf("reason %q does not name the construct and its node", result.Reason)
	}
}

// performerSatisfactionSrc: Counter states a satisfaction of its objects whose requirement
// reads the subject's n against %s; run leaves n at 5 and declares a limit of its own.
const performerSatisfactionSrc = `package test {
	private import ScalarValues::*;
	part def Tank { attribute level : Integer := 0; }
	requirement def Bounded {
		subject c : Counter;
		attribute limit : Integer = 7;
		require constraint { c.n <= %s }
	}
	part def Counter {
		attribute n : Integer := 0;
		attribute cap : Integer default = 3;
		part tank : Tank;
		satisfy requirement bounded : Bounded;
		action run {
			attribute limit : Integer = 100;
			first start;
			then action a { assign n := 5; }
			then done;
		}
		constraint nonNeg { n >= 0 }
		constraint high { n >= 1 }
	}
	part def Wide :> Counter { attribute :>> cap = 9; }
}`

// TestEngineDecidesPerformerSatisfaction: a satisfaction the performing object's type states
// with no by is checked of that object (SysML v2 7.21.4), as is a property named beside it.
func TestEngineDecidesPerformerSatisfaction(t *testing.T) {
	e := engine(t)
	ask := func(t *testing.T, bound, performer, condition string) analysis.Result {
		t.Helper()
		d := indexed(t, "performer.sysml", strings.Replace(performerSatisfactionSrc, "%s", bound, 1))
		q := d.holds(t, "test::Counter::run", condition)
		q.Holds.Start = func(ctx *runtime.Context) (*runtime.ActionExecutor, error) {
			self, err := ctx.Instantiate(lookup(t, d.idx, performer))
			if err != nil {
				return nil, err
			}
			return ctx.CreateActionExecutorFor(q.Holds.Behavior, self)
		}
		return answer(t, e, d, q, analysis.Budget{Depth: 4})
	}
	violation := func(t *testing.T, result analysis.Result, want string) {
		t.Helper()
		expect(t, result, analysis.ClaimViolated, analysis.Witnessed)
		if len(result.Values) != 1 || result.Values[0].Err == nil || !strings.Contains(result.Values[0].Err.Error(), want) {
			t.Fatalf("violation %+v, want %q", result.Values, want)
		}
	}
	for _, c := range []struct{ name, bound, performer, violated string }{
		{"Holds", "5", "test::Counter", ""},
		{"Violated", "4", "test::Counter", "satisfy bounded"},
		{"RequirementFeatureAheadOfTheActions", "limit", "test::Counter", ""},
		{"SubjectFeatureOfTheDefinition", "c.cap", "test::Counter", "satisfy bounded"},
		{"SubjectFeatureTheObjectRedefines", "c.cap", "test::Wide", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			result := ask(t, c.bound, c.performer, "")
			if c.violated != "" {
				violation(t, result, c.violated)
				return
			}
			expect(t, result, analysis.ClaimHolds, analysis.Proved)
		})
	}
	t.Run("PropertyBesideAHeldSatisfaction", func(t *testing.T) {
		expect(t, ask(t, "5", "test::Counter", "test::Counter::nonNeg"), analysis.ClaimHolds, analysis.Proved)
		violation(t, ask(t, "5", "test::Counter", "test::Counter::high"), "high")
	})
	t.Run("PropertyBesideAViolatedSatisfaction", func(t *testing.T) {
		violation(t, ask(t, "4", "test::Counter", "test::Counter::nonNeg"), "satisfy bounded")
	})
	t.Run("FeatureOfAPartOfTheSubjectIsRefused", func(t *testing.T) {
		result := ask(t, "c.tank.level", "test::Counter", "")
		expect(t, result, analysis.ClaimNone, analysis.NotCovered)
		if !strings.Contains(result.Reason, ErrNotEncoded.Error()) || !strings.Contains(result.Reason, "tank.level") {
			t.Fatalf("reason %q does not name the feature the action does not carry", result.Reason)
		}
	})
}

// TestEngineReportsUnknownAsNotCovered: a solver that runs out of the budget's
// time on the first query leaves the question not covered, never proved, with the
// solver bound reached and the undecided query reported.
func TestEngineReportsUnknownAsNotCovered(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("no sh to stand in for a hanging solver: %v", err)
	}
	hanging := &solve.Solver{Name: "hanging", Path: "sh", Args: []string{"-c", "exec sleep 30"},
		Declared: solve.DeclaredCapabilities("hanging", solve.AllCapabilities...)}
	e := New(func() (*solve.Solver, error) { return hanging, nil })
	d := indexed(t, "hang.sysml", conditionsSrc)
	result := answer(t, e, d, d.holds(t, "test::A", "test::A::bounded"), analysis.Budget{Depth: 3, Solver: 100 * time.Millisecond})
	expect(t, result, analysis.ClaimNone, analysis.NotCovered)
	if !strings.Contains(result.Reason, "did not decide") {
		t.Errorf("reason %q", result.Reason)
	}
	if solverBound := bound(t, result, "solver"); !solverBound.Reached || solverBound.Limit != 100 {
		t.Errorf("solver bound %+v, want reached at 100ms", solverBound)
	}
	if len(result.Values) != 1 || result.Values[0].Solved == nil || !result.Values[0].Solved.TimedOut {
		t.Errorf("the undecided query is not reported: %+v", result.Values)
	}
}

// TestEngineReportsUndecidedUncertaintyAsNotCovered: a solver that refutes every
// violation but runs out of time on whether the bounds were reached leaves the
// question not covered — not a bounded holds — with the undecided query reported.
func TestEngineReportsUndecidedUncertaintyAsNotCovered(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("no sh to stand in for a solver: %v", err)
	}
	// Each query is a fresh process; the count file has the fourth one hang. The budget
	// bounds each process from launch to exit, so it is generous for a shell under load.
	count := filepath.Join(t.TempDir(), "asked")
	script := `n=0; read -r n 2>/dev/null < "$1"; echo $((n+1)) > "$1"
if [ "$n" -ge 3 ]; then exec sleep 30; fi
while IFS= read -r line; do case "$line" in *"(check-sat)"*) echo unsat;; esac; done`
	unsure := &solve.Solver{Name: "unsure", Path: "sh", Args: []string{"-c", script, "unsure", count},
		Declared: solve.DeclaredCapabilities("unsure", solve.AllCapabilities...)}
	e := New(func() (*solve.Solver, error) { return unsure, nil })
	d := indexed(t, "unsure.sysml", conditionsSrc)
	const budget = 2 * time.Second
	result := answer(t, e, d, d.holds(t, "test::A", "test::A::bounded"), analysis.Budget{Depth: 3, Solver: budget})
	expect(t, result, analysis.ClaimNone, analysis.NotCovered)
	if !strings.Contains(result.Reason, "did not decide whether every schedule ends within the bounds") {
		t.Errorf("reason %q", result.Reason)
	}
	if solverBound := bound(t, result, "solver"); !solverBound.Reached || solverBound.Limit != budget.Milliseconds() {
		t.Errorf("solver bound %+v, want reached at %s", solverBound, budget)
	}
	if len(result.Values) != 1 || result.Values[0].Solved == nil || !result.Values[0].Solved.TimedOut {
		t.Errorf("the undecided query is not reported: %+v", result.Values)
	}
	if asked, err := os.ReadFile(count); err != nil || strings.TrimSpace(string(asked)) != "4" {
		t.Errorf("queries asked %q, %v; want the three property queries and the uncertainty query", asked, err)
	}
}

// TestEngineStartsFromTheValuesHeld: the run begins from the values the
// performance holds when started, ahead of the defaults the action declares —
// an input the start supplies decides the answer, and the witness replays with it.
func TestEngineStartsFromTheValuesHeld(t *testing.T) {
	e := engine(t)
	d := indexed(t, "held.sysml", `package test {
	private import ScalarValues::*;
	action def A {
		in x : Integer = 1;
		constraint small { x < 10 }
		first start;
		action raise { assign x := x + 5; }
		done;
		succession first start then raise;
		succession first raise then done;
	}
}`)
	byDefault := answer(t, e, d, d.holds(t, "test::A", "test::A::small"), analysis.Budget{Depth: 4})
	expect(t, byDefault, analysis.ClaimHolds, analysis.Proved)

	behavior := lookup(t, d.idx, "test::A")
	twenty := runtime.Value{Kind: runtime.ValConst, Const: semantics.Value{Kind: semantics.ValInt, Int: 20}}
	supplied := analysis.Question{Kind: analysis.Holds, Subject: "test::A", Free: analysis.FreeSchedule, Holds: &analysis.HoldsAsk{
		Behavior:   behavior,
		Conditions: []*symbols.Symbol{lookup(t, d.idx, "test::A::small")},
		Start: func(ctx *runtime.Context) (*runtime.ActionExecutor, error) {
			return ctx.CreateActionExecutorWithInputs(behavior, nil, map[string]runtime.Value{"x": twenty})
		},
	}}
	violated := answer(t, e, d, supplied, analysis.Budget{Depth: 4})
	expect(t, violated, analysis.ClaimViolated, analysis.Witnessed)
	if violated.Witness == nil {
		t.Fatal("no witness")
	}
	var violation *runtime.ViolationError
	if len(violated.Values) != 1 || !errors.As(violated.Values[0].Err, &violation) {
		t.Fatalf("the interpreter's violation is not reported: %+v", violated.Values)
	}
}

// TestEngineDoesNotProveOverRoundedArithmetic: a condition over real arithmetic
// the interpreter rounds in float64 is not proved by an exact-real unsat; the
// answer is not covered, naming the rounding. A violation the same arithmetic
// reaches is still witnessed, once the replay confirms it in float64.
func TestEngineDoesNotProveOverRoundedArithmetic(t *testing.T) {
	e := engine(t)
	d := indexed(t, "rounded.sysml", `package test {
	private import ScalarValues::*;
	action def R {
		attribute x : Real = 0.5;
		constraint small { x < 10.0 }
		constraint tiny { x < 0.75 }
		first start;
		action raise { assign x := x + 0.25; }
		done;
		succession first start then raise;
		succession first raise then done;
	}
}`)
	result := answer(t, e, d, d.holds(t, "test::R", "test::R::small"), analysis.Budget{Depth: 4})
	expect(t, result, analysis.ClaimNone, analysis.NotCovered)
	if !strings.Contains(result.Reason, "rounds in floating point") {
		t.Errorf("reason %q", result.Reason)
	}
	if len(result.Values) != 1 || result.Values[0].Solved == nil || result.Values[0].Solved.Status != solve.StatusUnsat {
		t.Errorf("the undeciding unsat is not reported: %+v", result.Values)
	}

	violated := answer(t, e, d, d.holds(t, "test::R", "test::R::tiny"), analysis.Budget{Depth: 4})
	expect(t, violated, analysis.ClaimViolated, analysis.Witnessed)
	var violation *runtime.ViolationError
	if len(violated.Values) != 1 || !errors.As(violated.Values[0].Err, &violation) {
		t.Fatalf("the interpreter's violation is not reported: %+v", violated.Values)
	}
}

// TestEngineFilesNoWitnessTheInterpreterRefutes: a witness the replay does not
// reproduce leaves the question not covered, reported but written to no file.
func TestEngineFilesNoWitnessTheInterpreterRefutes(t *testing.T) {
	e := engine(t)
	d := indexed(t, "refuted.sysml", freeSrc)
	q := d.holds(t, "test::A", "test::A::positive")
	q.Holds.WitnessDir = t.TempDir()
	solver, err := e.discover()
	if err != nil {
		t.Fatal(err)
	}
	r := &run{engine: e, model: d.model, q: q, budget: analysis.Budget{Depth: 3}, solver: solver,
		timeout: solve.DefaultTimeout, moves: 3, unroll: DefaultUnroll, started: time.Now()}
	if refusal, err := r.encode(); err != nil || refusal != nil {
		t.Fatalf("encode: %v %v", refusal, err)
	}
	result, err := solver.Solve(context.Background(), r.encoding.Violation(r.property))
	if err != nil || result.Status != solve.StatusSat {
		t.Fatalf("the violation query answered %v, %v", result.Status, err)
	}
	// The solver's n violates x + n > 0; a witness claiming so at n = 5 is refuted.
	var moved bool
	for _, in := range r.encoding.Inputs {
		if in.Name != "n" {
			continue
		}
		at := r.encoding.States[0].value(in.Var).Name
		for i := range result.Model {
			if result.Model[i].Var.Name == at {
				result.Model[i].Value, result.Model[i].Raw, moved = "5", "5", true
			}
		}
	}
	if !moved {
		t.Fatal("the model assigns the input n no value")
	}
	out, err := r.witnessed(result, outcomeViolation)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, out, analysis.ClaimNone, analysis.NotCovered)
	if !strings.Contains(out.Reason, "the solver claims a violation") || !strings.Contains(out.Reason, "the interpreter") {
		t.Errorf("reason %q does not report the disagreement", out.Reason)
	}
	if out.Witness == nil || out.Witness.Written != "" {
		t.Errorf("witness %+v, want the refuted witness reported with no file", out.Witness)
	}
	files, err := os.ReadDir(q.Holds.WitnessDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Errorf("%d file(s) written for a witness the interpreter refutes", len(files))
	}
}

// TestEngineEncodesInheritedFeatures: a specialized action's inherited features
// are encoded as the performance holds them, with the inherited default or the
// redefinition's, so a condition over one is decided as the interpreter decides it.
func TestEngineEncodesInheritedFeatures(t *testing.T) {
	e := engine(t)
	d := indexed(t, "inherited.sysml", `package test {
	private import ScalarValues::*;
	action def Base {
		attribute x : Integer = 1;
		attribute y : Integer = 1;
	}
	action def Derived :> Base {
		attribute :>> y = 20;
		constraint small { x < 10 }
		constraint bounded { y < 10 }
		first start;
		action raise { assign x := x + 1; }
		done;
		succession first start then raise;
		succession first raise then done;
	}
}`)
	inherited := answer(t, e, d, d.holds(t, "test::Derived", "test::Derived::small"), analysis.Budget{Depth: 4})
	expect(t, inherited, analysis.ClaimHolds, analysis.Proved)

	redefined := answer(t, e, d, d.holds(t, "test::Derived", "test::Derived::bounded"), analysis.Budget{Depth: 4})
	expect(t, redefined, analysis.ClaimViolated, analysis.Witnessed)
	var violation *runtime.ViolationError
	if len(redefined.Values) != 1 || !errors.As(redefined.Values[0].Err, &violation) {
		t.Fatalf("the interpreter's violation is not reported: %+v", redefined.Values)
	}
}

// TestEngineStopsConditionsAtTheFirstFailure: a required condition failing
// stops the interpreter before a later one that would divide by zero, so the
// violation is witnessed and replays to the interpreter's own; with the order
// reversed the division is the error the interpreter reports.
func TestEngineStopsConditionsAtTheFirstFailure(t *testing.T) {
	e := engine(t)
	d := indexed(t, "ordered.sysml", `package test {
	private import ScalarValues::*;
	action def Ordered {
		attribute x : Integer = 1;
		requirement guarded { require x > 0; require 10 / x > 1; }
		requirement exposed { require 10 / x > 1; require x > 0; }
		first start;
		action zero { assign x := 0; }
		done;
		succession first start then zero;
		succession first zero then done;
	}
}`)
	guarded := answer(t, e, d, d.holds(t, "test::Ordered", "test::Ordered::guarded"), analysis.Budget{Depth: 4})
	expect(t, guarded, analysis.ClaimViolated, analysis.Witnessed)
	var violation *runtime.ViolationError
	if len(guarded.Values) != 1 || !errors.As(guarded.Values[0].Err, &violation) {
		t.Fatalf("the interpreter's violation is not reported: %+v", guarded.Values)
	}
	exposed := answer(t, e, d, d.holds(t, "test::Ordered", "test::Ordered::exposed"), analysis.Budget{Depth: 4})
	expect(t, exposed, analysis.ClaimViolated, analysis.Witnessed)
	if len(exposed.Values) != 1 || exposed.Values[0].Err == nil || errors.As(exposed.Values[0].Err, &violation) ||
		!strings.Contains(exposed.Values[0].Err.Error(), "zero") {
		t.Fatalf("the interpreter's division by zero is not reported: %+v", exposed.Values)
	}
}

// TestEngineKeepsEveryTokenOfARevisitedFork: a fork two merge arrivals reach
// performs twice, and its four tokens are all in flight at once as the
// interpreter runs them; a condition only those four violate is witnessed at
// the twelfth move, the first that can reach it, and bounded one move short.
func TestEngineKeepsEveryTokenOfARevisitedFork(t *testing.T) {
	e := engine(t)
	d := indexed(t, "crowd.sysml", `package test {
	private import ScalarValues::*;
	action def Crowd {
		attribute live : Integer = 0;
		constraint few { live < 4 }
		first start;
		fork f1; action a; action b; merge m; fork f2;
		action c { assign live := live + 1; }
		action d { assign live := live + 1; }
		action e { assign live := live - 1; }
		action g { assign live := live - 1; }
		merge m2; done;
		succession first start then f1;
		succession first f1 then a;
		succession first f1 then b;
		succession first a then m;
		succession first b then m;
		succession first m then f2;
		succession first f2 then c;
		succession first f2 then d;
		succession first c then e;
		succession first d then g;
		succession first e then m2;
		succession first g then m2;
		succession first m2 then done;
	}
}`)
	short := answer(t, e, d, d.holds(t, "test::Crowd", "test::Crowd::few"), analysis.Budget{Depth: 11})
	expect(t, short, analysis.ClaimHolds, analysis.Bounded)
	if !bound(t, short, "moves").Reached {
		t.Fatalf("eleven moves leave a token live, yet the bound is not reached: %v", short.Bounds)
	}
	result := answer(t, e, d, d.holds(t, "test::Crowd", "test::Crowd::few"), analysis.Budget{Depth: 12})
	expect(t, result, analysis.ClaimViolated, analysis.Witnessed)
	var violation *runtime.ViolationError
	if len(result.Values) != 1 || !errors.As(result.Values[0].Err, &violation) {
		t.Fatalf("the interpreter's violation is not reported: %+v", result.Values)
	}
	four := false
	for _, c := range result.Witness.Choices {
		four = four || c.Kind == runtime.ChoiceTokenOrder && c.Alternatives == 4
	}
	if !four {
		t.Fatalf("no step picks among the four tokens: %v", result.Witness.Choices)
	}
}

// TestEngineIntegerArithmeticIsUnbounded: KerML Integers are the mathematical
// integers, as SMT's Int is, so arithmetic past int64 is a value the solver
// proves about like any other; a step whose result breaks the constraint is
// witnessed with no failure.
func TestEngineIntegerArithmeticIsUnbounded(t *testing.T) {
	e := engine(t)
	d := indexed(t, "overflow.sysml", `package test {
	private import ScalarValues::*;
	action def Sum {
		attribute x : Integer = 9223372036854775807;
		constraint positive { x > 0 }
		first start;
		action step { assign x := x + 1; }
		done;
		succession first start then step;
		succession first step then done;
	}
	action def Difference {
		attribute x : Integer = -9223372036854775807;
		constraint negative { x < 0 }
		first start;
		action step { assign x := x - 2; }
		done;
		succession first start then step;
		succession first step then done;
	}
	action def Product {
		attribute x : Integer = 4294967296;
		constraint positive { x > 0 }
		first start;
		action step { assign x := x * x; }
		done;
		succession first start then step;
		succession first step then done;
	}
	action def Negation {
		attribute x : Integer = -9223372036854775807;
		constraint negative { x < 0 }
		first start;
		action step { assign x := -(x - 1); }
		done;
		succession first start then step;
		succession first step then done;
	}
	action def Within {
		attribute x : Integer = 9223372036854775806;
		constraint positive { x > 0 }
		first start;
		action step { assign x := x + 1; }
		done;
		succession first start then step;
		succession first step then done;
	}
}`)
	for _, c := range []struct{ action, condition string }{
		{"test::Sum", "test::Sum::positive"},
		{"test::Difference", "test::Difference::negative"},
		{"test::Product", "test::Product::positive"},
		{"test::Within", "test::Within::positive"},
	} {
		result := answer(t, e, d, d.holds(t, c.action, c.condition), analysis.Budget{Depth: 4})
		expect(t, result, analysis.ClaimHolds, analysis.Proved)
	}
	// -(-9223372036854775807 - 1) is 9223372036854775808, which is not negative.
	negation := answer(t, e, d, d.holds(t, "test::Negation", "test::Negation::negative"), analysis.Budget{Depth: 4})
	expect(t, negation, analysis.ClaimViolated, analysis.Witnessed)
	var violation *runtime.ViolationError
	if len(negation.Values) != 1 || !errors.As(negation.Values[0].Err, &violation) {
		t.Errorf("the negation's witness is not the interpreter's violation: %+v", negation.Values)
	}
}

// TestCoversBareHoldsRefuses: a Holds question lacking the engine's payload is
// refused as malformed, not a panic — the solve engine's Holds is the one a
// bare violation question reaches.
func TestCoversBareHoldsRefuses(t *testing.T) {
	e := New(func() (*solve.Solver, error) { return &solve.Solver{Name: "test"}, nil })
	c := e.Covers(nil, analysis.Question{Kind: analysis.Holds, Free: analysis.FreeSchedule | analysis.FreeInputs})
	if c.Covered || !errors.Is(c.Refusal, analysis.ErrMalformedQuestion) {
		t.Errorf("covered a Holds lacking its ask: %+v", c)
	}
}
