package analysis

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/solve"
)

// fakeEngine is an engine scripted for one test: what it covers, what it
// answers, and the fault it reports; run, when set, answers in place of the script.
type fakeEngine struct {
	name      string
	kinds     []Kind
	authority Strength
	refusal   error
	result    Result
	fault     error
	ran       *int
	run       func(context.Context) (Result, error)
}

func (e fakeEngine) Name() string { return e.name }

func (e fakeEngine) Describe() Description {
	return Description{Questions: e.kinds, Authority: e.authority}
}

func (e fakeEngine) Covers(*Model, Question) Coverage {
	if e.refusal != nil {
		return refused(e.refusal)
	}
	return covered
}

func (e fakeEngine) Run(ctx context.Context, _ *Model, q Question, _ Budget) (Result, error) {
	if e.ran != nil {
		*e.ran++
	}
	if e.fault != nil {
		return Result{}, e.fault
	}
	result := e.result
	if e.run != nil {
		var err error
		if result, err = e.run(ctx); err != nil {
			return Result{}, err
		}
	}
	result.Question, result.Engine = q, e.name
	return result, nil
}

// registered builds a registry of the engines, failing the test on a refusal.
func registered(t *testing.T, engines ...Engine) *Registry {
	t.Helper()
	r := NewRegistry()
	for _, e := range engines {
		if err := r.Register(e); err != nil {
			t.Fatalf("register %s: %v", e.Name(), err)
		}
	}
	return r
}

// names lists the registry's engines as Engines orders them.
func names(r *Registry) []string {
	var out []string
	for _, e := range r.Engines() {
		out = append(out, e.Name())
	}
	return out
}

func TestRegisterDuplicateIsATypedError(t *testing.T) {
	r := registered(t, fakeEngine{name: "one"})
	err := r.Register(fakeEngine{name: "one"})
	var dup *DuplicateEngineError
	if !errors.As(err, &dup) || dup.Name != "one" || !errors.Is(err, ErrDuplicateEngine) {
		t.Fatalf("second registration of one: %v, want DuplicateEngineError naming it", err)
	}
	if got := names(r); len(got) != 1 {
		t.Fatalf("engines %v, want the first registration alone", got)
	}
}

func TestEnginesAreInNameOrder(t *testing.T) {
	r := registered(t, fakeEngine{name: "solve"}, fakeEngine{name: "explore"}, fakeEngine{name: "run"}, fakeEngine{name: "check"})
	want := []string{"check", "explore", "run", "solve"}
	for i, got := range names(r) {
		if got != want[i] {
			t.Fatalf("engines %v, want %v", names(r), want)
		}
	}
	if len(names(r)) != len(want) {
		t.Fatalf("engines %v, want %v", names(r), want)
	}
}

func TestRegistriesDoNotSeeEachOther(t *testing.T) {
	first := registered(t, fakeEngine{name: "one"})
	second := registered(t, fakeEngine{name: "two"})
	if got := names(first); len(got) != 1 || got[0] != "one" {
		t.Fatalf("first registry %v, want [one]", got)
	}
	if got := names(second); len(got) != 1 || got[0] != "two" {
		t.Fatalf("second registry %v, want [two]", got)
	}
	if err := second.Register(fakeEngine{name: "one"}); err != nil {
		t.Fatalf("one in the second registry: %v, want no clash with the first", err)
	}
}

// Default holds the framework's own engines; the build's registry, with smt
// beside them, is composed in internal/exec/engines.
func TestDefaultHoldsTheFrameworksEngines(t *testing.T) {
	want := []string{CheckEngineName, ExploreEngineName, RunEngineName, SolveEngineName, SweepEngineName}
	got := names(Default())
	if len(got) != len(want) {
		t.Fatalf("default engines %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("default engines %v, want %v", got, want)
		}
	}
	if err := Default().Register(fakeEngine{name: "one"}); err != nil {
		t.Fatalf("registering into a default registry: %v", err)
	}
}

// The framework's registry puts a holds question to the engines claiming it:
// solve cannot leave the schedule free and check refuses one starting no
// action; the plan is then not covered, naming those refusals.
func TestDefaultPutsHoldsToCheckAlone(t *testing.T) {
	plan, err := Default().Answer(context.Background(), &Model{}, Question{Kind: Holds, Free: FreeSchedule, Holds: &HoldsAsk{}}, Budget{})
	if err != nil {
		t.Fatalf("holds under the default registry: %v, want a plan check refused", err)
	}
	if len(plan.Steps) != 2 || plan.Steps[0].Engine != SolveEngineName || !errors.Is(plan.Steps[0].Refusal, ErrFreedom) ||
		plan.Steps[1].Engine != CheckEngineName || !errors.Is(plan.Steps[1].Refusal, ErrMalformedQuestion) {
		t.Fatalf("steps %+v, want solve refusing the free schedule and check the missing Check", plan.Steps)
	}
	if plan.Result.Strength != NotCovered || !strings.Contains(plan.Result.Reason, "a Check starting an invocation") {
		t.Fatalf("result %s %q, want not covered for want of a Check", plan.Result.Strength, plan.Result.Reason)
	}
}

// absentSolver discovers nothing, as a machine without a solver does.
func absentSolver() (*solve.Solver, error) {
	return nil, &solve.NoSolverError{Looked: []string{"z3", "cvc5"}}
}

func TestAbsentProcessListsAndRefuses(t *testing.T) {
	r := registered(t, NewRun(), NewSolve(absentSolver))
	statuses := r.Statuses()
	if len(statuses) != 2 || statuses[0].Engine != RunEngineName || statuses[1].Engine != SolveEngineName {
		t.Fatalf("statuses %v, want run then solve", statuses)
	}
	if statuses[0].Err != nil || statuses[0].Process != "" {
		t.Fatalf("run status %+v, want an in-process engine", statuses[0])
	}
	var absent *ProcessAbsentError
	if !errors.As(statuses[1].Err, &absent) || !errors.Is(statuses[1].Err, ErrProcessAbsent) || !errors.Is(statuses[1].Err, solve.ErrNoSolver) {
		t.Fatalf("solve status %v, want ProcessAbsentError wrapping the solver's absence", statuses[1].Err)
	}
	if absent.Engine != SolveEngineName || absent.Process != SolveProcess {
		t.Fatalf("absence %+v, want solve's need named", absent)
	}
	q := Question{Kind: Satisfiable, Subject: "C", Free: FreeInputs, Solve: &SolveAsk{Queries: []*solve.Query{{Element: "C"}}, Ask: (*solve.Solver).Solve}}
	coverage := r.Engines()[1].Covers(nil, q)
	if coverage.Covered || !errors.Is(coverage.Refusal, ErrProcessAbsent) {
		t.Fatalf("covers %+v, want a ProcessAbsentError refusal", coverage)
	}
	plan := answered(t, r, nil, q, Budget{})
	if err := plan.Refused(); !errors.Is(err, ErrProcessAbsent) {
		t.Fatalf("plan refused %v, want the solver's absence", err)
	}
	if plan.Result.Covered() || plan.Result.Reason == "" {
		t.Fatalf("result %+v, want not covered with the refusal as reason", plan.Result)
	}
}

func TestPresentProcessIsListed(t *testing.T) {
	present := func() (*solve.Solver, error) { return &solve.Solver{Name: "z3", Path: "/usr/bin/z3"}, nil }
	statuses := registered(t, NewSolve(present)).Statuses()
	if len(statuses) != 1 || statuses[0].Err != nil || statuses[0].Process != "z3 at /usr/bin/z3" {
		t.Fatalf("statuses %+v, want z3 at /usr/bin/z3", statuses)
	}
}

func TestEnginesForAKindFollowRegistration(t *testing.T) {
	r := registered(t, fakeEngine{name: "run", kinds: []Kind{Evaluate}, authority: Observed})
	if got := r.ranked(Evaluate); len(got) != 1 || got[0].Name() != "run" {
		t.Fatalf("ranked(Evaluate) = %d engines, want [run]", len(got))
	}
	if err := r.Register(fakeEngine{name: "solve", kinds: []Kind{Evaluate}, authority: Proved}); err != nil {
		t.Fatalf("register solve: %v", err)
	}
	ranked := r.ranked(Evaluate)
	if len(ranked) != 2 || ranked[0].Name() != "solve" || ranked[1].Name() != "run" {
		t.Fatalf("ranked(Evaluate) after registering solve = %v, want [solve run]", engineNames(ranked))
	}
	declaring := r.declaring(Evaluate)
	if len(declaring) != 2 || declaring[0].Name() != "run" || declaring[1].Name() != "solve" {
		t.Fatalf("declaring(Evaluate) = %v, want [run solve]", engineNames(declaring))
	}
}

// A registration alongside every reader of the engines is neither a race nor a fatal map
// fault, and each registered engine is there once Register returns.
func TestRegisterIsSafeBesideReaders(t *testing.T) {
	const registrations = 400
	r := registered(t, fakeEngine{name: "run", kinds: []Kind{Evaluate}, authority: Observed})
	readers := map[string]func() error{
		"Names":    func() error { r.Names(); return nil },
		"Statuses": func() error { r.Statuses(); return nil },
		"External": func() error { r.External(); return nil },
		"Select":   func() error { _, err := r.Select("run"); return err },
		"Serving":  func() error { _, err := r.Serving(nil); return err },
		"named":    func() error { _, err := r.candidates(Evaluate, Only("run")); return err },
		"auto":     func() error { _, err := r.candidates(Evaluate, Auto()); return err },
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	for name, read := range readers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				if err := read(); err != nil {
					t.Errorf("%s: %v", name, err)
					return
				}
			}
		}()
	}
	for i := range registrations {
		name := fmt.Sprintf("engine%d", i)
		if err := r.Register(fakeEngine{name: name, kinds: []Kind{Evaluate}}); err != nil {
			t.Errorf("register %s: %v", name, err)
		}
		if _, err := r.Select(name); err != nil {
			t.Errorf("select %s once registered: %v", name, err)
		}
	}
	close(done)
	wg.Wait()
	if got := len(r.ranked(Evaluate)); got != registrations+1 {
		t.Errorf("ranked(Evaluate) = %d engines, want %d", got, registrations+1)
	}
}

// Of concurrent registrations of one name exactly one is taken.
func TestConcurrentDuplicateRegistrationIsRefused(t *testing.T) {
	const rivals = 16
	r := NewRegistry()
	errs := make([]error, rivals)
	var wg sync.WaitGroup
	for i := range rivals {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = r.Register(fakeEngine{name: "run"})
		}()
	}
	wg.Wait()
	taken := 0
	for _, err := range errs {
		var dup *DuplicateEngineError
		switch {
		case err == nil:
			taken++
		case !errors.As(err, &dup):
			t.Errorf("register: %v, want a DuplicateEngineError", err)
		}
	}
	if taken != 1 {
		t.Errorf("%d registrations of one name taken, want 1", taken)
	}
}

func engineNames(engines []Engine) []string {
	var out []string
	for _, e := range engines {
		out = append(out, e.Name())
	}
	return out
}
