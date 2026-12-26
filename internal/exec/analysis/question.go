package analysis

import (
	"context"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/exec/solve"
	"github.com/Open-MBEE/OpenSysML/internal/exec/sweep"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// Kind is what a question asks of its subject.
type Kind int

const (
	// Evaluate asks for one execution under stated bindings and a stated
	// scheduling policy: a calc, a case, a behavior, or a condition on a subject.
	Evaluate Kind = iota
	// Outcomes asks what a behavior can do over every schedule.
	Outcomes
	// Holds asks whether a condition holds over a behavior or a case, with the
	// schedule and/or the unbound inputs free within stated bounds.
	Holds
	// Sensitive asks whether a behavior's result depends on its schedule.
	Sensitive
	// Satisfiable asks whether some assignment to the unbound features meets a
	// set of conditions.
	Satisfiable
	// Sweep asks a calc or case once per row of a domain the rows enumerate or sample.
	Sweep
	// Compute asks an external tool once, as an action annotated ToolExecution names it.
	Compute
)

// String names the kind as a plan spells it.
func (k Kind) String() string {
	switch k {
	case Evaluate:
		return "evaluate"
	case Outcomes:
		return "outcomes"
	case Holds:
		return "holds"
	case Sensitive:
		return "sensitive"
	case Satisfiable:
		return "satisfiable"
	case Sweep:
		return "sweep"
	case Compute:
		return "compute"
	}
	return "unknown"
}

// Freedom is what a question leaves free; a set of the flags below.
type Freedom int

const (
	// FreeNothing fixes every choice: one execution, or one per row.
	FreeNothing Freedom = 0
	// FreeSchedule leaves the scheduling of concurrent behavior open.
	FreeSchedule Freedom = 1 << iota
	// FreeInputs leaves unbound inputs open.
	FreeInputs
)

// Has reports whether the freedom includes f.
func (f Freedom) Has(flag Freedom) bool { return f&flag != 0 }

// String names what is free: `nothing`, `the schedule`, `the inputs`, or both.
func (f Freedom) String() string {
	var parts []string
	if f.Has(FreeSchedule) {
		parts = append(parts, "the schedule")
	}
	if f.Has(FreeInputs) {
		parts = append(parts, "the inputs")
	}
	if len(parts) == 0 {
		return "nothing"
	}
	return strings.Join(parts, " and ")
}

// Question is what is asked, independently of who answers it: a subject, what is asked of
// it, what is fixed and what is free, and the ask for its kind saying how one unit is made.
type Question struct {
	Kind Kind
	// Subject names the element asked about, as the surface spelled it.
	Subject string
	// Schedule is the scheduling policy the question states: the one an
	// evaluation runs under, or the exploring one whose budget bounds outcomes.
	Schedule runtime.SchedulePolicy
	// ModelSeed is the seed the runs' modeled draws come from when one is set
	// apart from the schedule (runtime.Context.SetModelSeed).
	ModelSeed ModelSeed
	// Draws is how the runs resolve their RandomFunctions draws: at random from
	// the seeded stream, or at each call's min, max or average (runtime.Context.SetDrawPolicy).
	Draws runtime.DrawPolicy
	// ClockStep is the step the runs' clock ticks by, in seconds, on which their
	// waits come due; 0 is a continuous clock (runtime.Context.SetClockStep).
	ClockStep float64
	// Free is what the question leaves open.
	Free Freedom
	// Perform makes the one execution an Evaluate question asks for.
	Perform Performance
	// Linearize makes one run of the behavior an Outcomes question asks about,
	// in a context of the run's own.
	Linearize Linearization
	// Sweep is the domain and the row of a Sweep question.
	Sweep *SweepAsk
	// Solve is the queries of a Satisfiable question and how each is asked.
	Solve *SolveAsk
	// Holds is the behavior, the condition and the start of one run of a Holds question.
	Holds *HoldsAsk
	// Compute is the tool invocation a Compute question asks for.
	Compute *ComputeAsk
	// Check is the action an Outcomes or Holds question asks the check engine to
	// search the schedules of, with what must hold and what may not diverge.
	Check *CheckAsk
}

// ModelSeed is a seed for the modeled draws of a question's runs, and whether one is set.
type ModelSeed struct {
	Seed uint64
	Set  bool
}

// apply gives ctx the seed where one is set; otherwise ctx keeps leaving its draws to the schedule.
func (s ModelSeed) apply(ctx *runtime.Context) {
	if s.Set {
		ctx.SetModelSeed(s.Seed)
	}
}

// fresh is a context of a run's own on the plan's worker for job, under the budget as
// Model.NewContextOn takes it, drawing from the question's model seed where one is set,
// under its draw policy and on a clock stepping as it states.
func (q Question) fresh(model *Model, job int, budget Budget) (*runtime.Context, error) {
	ctx, err := model.NewContextOn(job, budget)
	if err != nil {
		return nil, err
	}
	q.ModelSeed.apply(ctx)
	ctx.SetDrawPolicy(q.Draws)
	if err := ctx.SetClockStep(q.ClockStep); err != nil {
		return nil, err
	}
	return ctx, nil
}

// ModelSeedOf is the model seed set on ctx, none when ctx is nil or has none.
func ModelSeedOf(ctx *runtime.Context) ModelSeed {
	if ctx == nil {
		return ModelSeed{}
	}
	seed, set := ctx.ModelSeed()
	return ModelSeed{Seed: seed, Set: set}
}

// DrawsOf is the draw policy set on ctx, random when ctx is nil.
func DrawsOf(ctx *runtime.Context) runtime.DrawPolicy {
	if ctx == nil {
		return runtime.DrawRandom
	}
	return ctx.DrawPolicy()
}

// ClockStepOf is the clock step set on ctx, 0 (a continuous clock) when ctx is nil.
func ClockStepOf(ctx *runtime.Context) float64 {
	if ctx == nil {
		return 0
	}
	return ctx.ClockStep()
}

// Performance makes one execution in the given context and reports what it established.
// An error is a fault, not a failed execution, which is an Answer claiming nothing.
type Performance func(*runtime.Context) (Answer, error)

// Linearization runs the behavior once in a fresh context under the context's
// schedule, in the shape runtime.Explore drives.
type Linearization func(*runtime.Context) (runtime.Outcome, error)

// Answer is what one performance established: the claim it supports, the
// values it produced, and why when it claims nothing.
type Answer struct {
	Claim Claim
	// Reason says why nothing is claimed when no error does.
	Reason string
	// Err is the failure that ended the execution: a typed runtime error, whose
	// budget the engine reports as a bound reached.
	Err    error
	Values []Evaluation
}

// SweepAsk is the plan of a sweep and the run of one row of it.
type SweepAsk struct {
	Plan sweep.SweepPlan
	Row  sweep.SweepRun
}

// SolveAsk is the queries a satisfiability question puts to a solver, one per
// condition set, and how each is asked.
type SolveAsk struct {
	Queries []*solve.Query
	Ask     Asking
}

// HoldsAsk is the behavior a Holds or Sensitive question is about, the conditions
// asked to hold over its schedules, the features whose final values a Sensitive
// question compares across them, and how one run of it begins in a fresh context.
type HoldsAsk struct {
	// Behavior is the action definition or usage whose schedules are asked about.
	Behavior *symbols.Symbol
	// Scope is the scope Behavior's body resolves in; Behavior's own when nil.
	Scope *symbols.Scope
	// Conditions are the requirements and constraints asked to hold at every
	// move, each as `-check-property` names it; none asks only that no schedule deadlocks.
	Conditions []*symbols.Symbol
	// Start begins one run of Behavior in a fresh context, as an explored run is
	// begun: the executor made, on the object performing it when there is one.
	Start Start
	// Inputs names features of Behavior or its performer to leave free although
	// the model binds them, as `-check-input` spells them.
	Inputs []string
	// Assume are the constraints or requirements assumed over the initial state.
	Assume []*symbols.Symbol
	// Diverge names the features whose final values a Sensitive question compares
	// across the complete schedules, as `-check-diverge` spells them; none compares
	// the action's own attributes, and the performing object's when one performs it.
	Diverge []string
	// Performer names the object performing Behavior, "" when the action runs on
	// its own; a witness file is named after the subject and it.
	Performer string
	// WitnessDir is where a violation's or a sensitivity's witnesses are written, "" for nowhere.
	WitnessDir string
	// WitnessWriter, when set, writes each witness file instead of WriteWitness
	// so a host can confine writes to its workspace root.
	WitnessWriter func(path, text string) error
}

// Start begins one run of a behavior in the given context and returns the executor
// about to run it. An error is a fault of the start, not an outcome of the run.
type Start func(*runtime.Context) (*runtime.ActionExecutor, error)

// Asking puts one query to the solver in a method expression's shape. An error is that
// query's failure, not the question's; nil for both is a query withheld, which stays uncovered.
type Asking func(*solve.Solver, context.Context, *solve.Query) (*solve.Result, error)
