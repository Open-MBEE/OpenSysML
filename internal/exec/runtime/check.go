package runtime

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/internal/progress"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// The model checker: a depth-first search over the schedules of one invocation —
// actions and state machines on one clock — one executor acting one unit per
// move, backtracking through snapshots. It finds the properties' violations, the
// deadlocks and the typed failures some schedule reaches, and the observables
// whose final value the schedule decides (docs/internals/design/bounded-model-checking.md).

// CheckBudget bounds a check: the moves one schedule may make and the distinct
// states the search may visit; 0 leaves either unbounded.
type CheckBudget struct {
	Depth  int
	States int
}

// CheckOptions selects what a check reports and how it searches.
type CheckOptions struct {
	// Diverge names the features whose divergence is reported: the action's own
	// bare, a performed node's as `node.pin`, the performing object's as `this.<name>`;
	// none names the action's own features and the object's attributes. A name
	// no feature answers to fails the check (ErrUnknownCheckFeature).
	Diverge []string
	// Reduce explores one representative of each class of equivalent schedules;
	// off, every schedule. It is off only to test that the reduction loses nothing.
	// A check with properties searches unreduced: what a property reads is not
	// in the footprints the reduction is sound for.
	Reduce bool
}

// ErrUnknownCheckFeature is the typed error a check whose Diverge names no feature wraps.
var ErrUnknownCheckFeature = errors.New("no such feature to check divergence of")

// unknownCheckFeatureError names a feature Diverge selects that nothing answers to.
type unknownCheckFeatureError struct {
	Name   string
	Reason string
}

func (e *unknownCheckFeatureError) Error() string {
	return fmt.Sprintf("%v: %s: %s", ErrUnknownCheckFeature, e.Name, e.Reason)
}

// Is makes every unknownCheckFeatureError match ErrUnknownCheckFeature.
func (e *unknownCheckFeatureError) Is(target error) bool { return target == ErrUnknownCheckFeature }

// CheckProperty is a property evaluated at every stable state of a check: a
// requirement or constraint, false at a state being a violation. Holds is asked
// in the check's context of the invocation the check runs, and again of a replay
// of the witness that claims it false or failing to evaluate.
type CheckProperty struct {
	Name  string
	Holds func(*Context, *Invocation) (bool, error)
}

// ViolationKind classifies what a schedule reached.
type ViolationKind int

const (
	// ViolationProperty is a property evaluating false at a reached state.
	ViolationProperty ViolationKind = iota
	// violationDeadlock is a state with no move where an action is not complete.
	violationDeadlock
	// ViolationFailure is a typed runtime error a move raised.
	ViolationFailure
)

func (k ViolationKind) String() string {
	switch k {
	case ViolationProperty:
		return "property"
	case violationDeadlock:
		return "deadlock"
	case ViolationFailure:
		return "failure"
	}
	return fmt.Sprintf("ViolationKind(%d)", int(k))
}

// Violation is one violation a schedule reached, with the schedule as its witness.
type Violation struct {
	Kind ViolationKind
	// Name is the property violated, empty for a deadlock or a failure.
	Name string
	// Err is the deadlock or the failure as the executor reported it, nil for a property.
	Err error
	// Depth is how many moves the witness makes.
	Depth   int
	Witness Witness
	// Mass is the probability of the schedules reaching this violation: the sum
	// of their path masses, each the product of its picks' shares — a weighted
	// choice's stated share, an unweighted one's uniform share. It is a lower
	// bound while the report's MassBounded holds.
	Mass float64
}

// String renders the violation for a report.
func (v Violation) String() string {
	switch v.Kind {
	case ViolationProperty:
		return fmt.Sprintf("%s is false after %d moves", v.Name, v.Depth)
	case violationDeadlock:
		return fmt.Sprintf("deadlock after %d moves: %v", v.Depth, v.Err)
	}
	return fmt.Sprintf("failure after %d moves: %v", v.Depth, v.Err)
}

// DivergentValue is one final value of a divergent feature and a schedule reaching it.
type DivergentValue struct {
	Value   string
	Witness Witness
}

// Divergence is a feature whose final value the schedule decides: every value
// some complete schedule leaves it with, in canonical order.
type Divergence struct {
	Feature string
	Values  []DivergentValue
}

// String spells the divergence as `x ends as 1 or 2`.
func (d Divergence) String() string {
	values := make([]string, len(d.Values))
	for i, v := range d.Values {
		values[i] = v.Value
	}
	return d.Feature + " ends as " + strings.Join(values, " or ")
}

// CheckFinal is one distinct outcome of the complete schedules and a schedule
// reaching it; Values spells every feature divergence is reported over, the
// performing object's as `this.<name>`, and Outcome spells the action's outputs
// with the object's values after them.
type CheckFinal struct {
	Outcome string
	Values  map[string]string
	Witness Witness
	// identity is the outcome's identity with the object's values, every name quoted.
	identity string
}

// CheckVerdict is how a check ended.
type CheckVerdict int

const (
	// CheckExhaustive found no violation and every schedule, up to equivalence, was searched.
	CheckExhaustive CheckVerdict = iota
	// CheckWithinBounds found no violation among the schedules the bounds let it search.
	CheckWithinBounds
	// CheckViolation found a violation.
	CheckViolation
	// CheckDivergent found no violation and a feature whose final value the schedule decides.
	CheckDivergent
	// CheckUnevaluated found no violation, but a satisfaction it could not evaluate at every state.
	CheckUnevaluated
)

func (v CheckVerdict) String() string {
	switch v {
	case CheckExhaustive:
		return "no violation, exhaustive"
	case CheckWithinBounds:
		return "no violation within bounds"
	case CheckViolation:
		return "violation"
	case CheckDivergent:
		return "divergent"
	case CheckUnevaluated:
		return "no violation found, not every satisfaction evaluated"
	}
	return fmt.Sprintf("CheckVerdict(%d)", int(v))
}

// CheckReport is what a check of the schedules of an action found.
type CheckReport struct {
	Verdict CheckVerdict
	// States counts the distinct states visited; Moves the moves made; MaxDepth
	// the longest schedule searched.
	States   int
	Moves    int
	MaxDepth int
	// Asserted names the constraints the invocation's actions assert of their own
	// performances, each evaluated at every state beside the properties given.
	Asserted []string
	// BoundsHit names the search and statement-order bounds it ran into, and the
	// executor's budgets by name (ExecutorBounds); none when exhaustive.
	BoundsHit []string
	// Limits are the executor's budgets the search ran under.
	Limits Budgets
	// Horizon is the instant the search stopped the clock at: no schedule was
	// followed past it, and a state there is final.
	Horizon    Horizon
	Violations []Violation
	Divergent  []Divergence
	// Finals are the distinct outcomes of the complete schedules, in canonical order.
	Finals []CheckFinal
	// Unenumerated are the constructs whose unordered alternatives the searched
	// runs took in one order without a choice point, so a clean report observed
	// rather than bounded the result.
	Unenumerated []CoverageGap
	// Unevaluated says why, for each satisfaction that could not be evaluated at a state searched.
	Unevaluated []string
	// Coverage is every state entered and transition taken over all the searched
	// schedules, not only the witness of each final, with how many schedules did so.
	Coverage Coverage
	// Scope is the distinct reasons the finals were observed short of quiescence.
	Scope []ObservationReason
	// MassBounded reports the violations' masses are lower bounds: they are when a
	// bound kept schedules out, moves left an interleaving out, a state was reached
	// again, or the reduction left a move unexplored at a state.
	MassBounded bool
}

// Status renders how the check ended for a report.
func (r *CheckReport) Status() string {
	s := r.Verdict.String()
	if at, bounded := r.Horizon.Bound(); bounded {
		s += " up to t=" + semantics.FormatReal(at)
	}
	s += fmt.Sprintf(" (%d states, %d moves, depth %d", r.States, r.Moves, r.MaxDepth)
	if len(r.BoundsHit) > 0 {
		s += "; bounds hit: " + strings.Join(r.BoundsHit, ", ")
	}
	return s + ")"
}

// CheckStopped is a check the caller stopped before it ended, with what it had
// searched so far; it unwraps to the caller's reason.
type CheckStopped struct {
	States   int
	Moves    int
	MaxDepth int
	Cause    error
}

func (e *CheckStopped) Error() string {
	return fmt.Sprintf("check stopped after %d states and %d moves (depth %d): %v", e.States, e.Moves, e.MaxDepth, e.Cause)
}

func (e *CheckStopped) Unwrap() error { return e.Cause }

// Check searches the schedules of the invocation start begins in the context
// fresh makes. Every violation and every final value carries the witness a
// replay of the same starter follows (Replay). It stops with a CheckStopped
// when stop ends first; it fails when the run refused a move it selected.
// The start draws choice points itself (region entry order), so it is begun once per way of
// resolving them and the search runs from every state a start reaches.
func Check(stop context.Context, fresh func() (*Context, error), start Starter, budget CheckBudget, opts CheckOptions, props []CheckProperty) (*CheckReport, error) {
	return check(stop, fresh, start, budget, opts, props, nil)
}

// ProgressStatus distinguishes a clean finite search, a counterexample, lack of activation, and an incomplete search.
type ProgressStatus string

const (
	ProgressHolds        ProgressStatus = "holds"
	ProgressStalled      ProgressStatus = "stalled"
	ProgressVacuous      ProgressStatus = "vacuous"
	ProgressInconclusive ProgressStatus = "inconclusive"
)

// ErrProgressTimed means a started invocation declared a horizon or advanced its clock during search.
var ErrProgressTimed = errors.New("progress checking requires untimed execution without a clock horizon")

// ErrProgressMonitor means that no named pending-obligation predicate was provided.
var ErrProgressMonitor = errors.New("progress checking requires a named pending predicate")

// ProgressStep identifies a native explored edge by canonical stable-state digests and move identity.
type ProgressStep = progress.Step

// ProgressReport reports one request-to-response obligation. A stalled report
// has a prefix to a pending terminal (empty Cycle) or a repeatable pending walk.
type ProgressReport struct {
	Status ProgressStatus
	// Search summarizes the progress search, deduplicated without reporting-only visit history.
	Search             *CheckReport
	Activated, Cleared bool
	// Root and StartupPicks identify the starting state of a stalled witness.
	// Picks are zero-based, with unstated choices taking the first alternative.
	Root          string
	StartupPicks  []int
	Prefix, Cycle []ProgressStep
}

// CheckProgress asks whether every schedule leaves the pending region without assuming fairness.
// Pending becomes true on acceptance, false on response, and may read execution state but not visit history.
func CheckProgress(stop context.Context, fresh func() (*Context, error), start Starter, budget CheckBudget, pending CheckProperty) (*ProgressReport, error) {
	if pending.Name == "" || pending.Holds == nil {
		return nil, ErrProgressMonitor
	}
	g := &progressWalk{pending: pending, graph: progress.New()}
	search, err := check(stop, fresh, start, budget, CheckOptions{}, nil, g)
	if err != nil {
		return nil, err
	}
	result, err := g.graph.Analyze(stop)
	if err != nil {
		return nil, err
	}
	r := &ProgressReport{
		Search: search, Activated: result.Activated, Cleared: result.Cleared,
		Root: result.Root, StartupPicks: result.StartupPicks, Prefix: result.Prefix, Cycle: result.Cycle,
	}
	switch {
	case result.Root != "":
		r.Status = ProgressStalled
	case len(search.BoundsHit)+len(search.Unenumerated)+len(search.Unevaluated)+len(search.Violations) != 0:
		r.Status = ProgressInconclusive
	case !r.Activated:
		r.Status = ProgressVacuous
	default:
		r.Status = ProgressHolds
	}
	return r, nil
}

// progressWalk adapts the private checker state to a graph of pending obligations.
type progressWalk struct {
	pending      CheckProperty
	graph        *progress.Graph
	startClock   float64
	startupPicks []int
	incoming     progress.Step
}

func (g *progressWalk) observe(c *checker, key stateKey, visited bool) error {
	edge := g.incoming
	edge.To = string(key)
	pending := false
	if !visited {
		var err error
		pending, err = c.ctx.everyStatementOrder(func() (bool, error) {
			return g.pending.Holds(c.ctx, c.inv)
		})
		if err != nil {
			return fmt.Errorf("progress monitor %q: %w", g.pending.Name, err)
		}
	}
	g.graph.Observe(edge, !visited, pending, g.startupPicks)
	return nil
}

func check(stop context.Context, fresh func() (*Context, error), start Starter, budget CheckBudget, opts CheckOptions, props []CheckProperty, progress *progressWalk) (*CheckReport, error) {
	c := &checker{
		progress:         progress,
		budget:           budget,
		opts:             opts,
		props:            props,
		visited:          make(map[stateKey]*visitedState),
		onStack:          make(map[stateKey]int),
		finals:           make(map[string]int),
		futureFootprints: newFutureFootprints(nil),
	}
	starts := [][]int{nil}
	for i := 0; i < len(starts); i++ {
		if err := stop.Err(); err != nil {
			return nil, c.stopped(err)
		}
		more, err := c.searchFrom(stop, fresh, start, starts[i])
		if err != nil {
			return nil, err
		}
		starts = append(starts, more...)
	}
	if err := stop.Err(); err != nil {
		return nil, c.stopped(err)
	}
	if err := c.divergeReached(); err != nil {
		return nil, err
	}
	return c.result(), nil
}

// searchFrom begins the invocation with the start's choice points resolved by picks, searches
// from the state reached, and returns the pick sequences taking each other alternative drawn.
func (c *checker) searchFrom(stop context.Context, fresh func() (*Context, error), start Starter, picks []int) ([][]int, error) {
	ctx, err := fresh()
	if err != nil {
		return nil, err
	}
	ctx.keepCoverage()
	if err := ctx.SetSchedule(checkPolicy(&checkScript{due: -1, picks: picks})); err != nil {
		return nil, err
	}
	if ctx.Trace() == nil {
		ctx.SetTrace(NewTraceRecorder())
	}
	if c.ctx != nil {
		c.unevaluated = c.ctx.mergeUnevaluated(c.unevaluated)
	}
	c.ctx, c.budgets = ctx, ctx.Budgets()
	c.bind(ctx)
	run, err := beginInvocation(ctx, start)
	var setup *SetupError
	if errors.As(err, &setup) {
		return nil, err
	}
	check := run.checking()
	if check.refused != nil {
		return nil, check.refused
	}
	var more [][]int
	for i, choice := range check.drawn {
		for alt := 1; alt < len(choice.Alternatives); alt++ {
			more = append(more, slices.Concat(picks, make([]int, i), []int{alt}))
		}
	}
	// The start's own picks are the mass every schedule from it shares.
	mass := 1.0
	for _, choice := range check.faced {
		mass *= shareOf(choice, choice.Taken)
	}
	if err != nil {
		// Failing to start fails on every schedule from it: a violation with no move.
		c.foldCoverage()
		c.violate(Violation{Kind: ViolationFailure, Err: err, Witness: c.failing(err), Mass: mass})
		return more, nil
	}
	defer run.inv.Release()
	if err := run.inv.started(ctx); err != nil {
		return nil, err
	}
	c.inv, c.run = run.inv, run
	c.asserted = assertedProperties(run.inv)
	c.watch()
	c.watchBindings()
	if c.progress != nil {
		if run.inv.Horizon != (Horizon{}) {
			return nil, ErrProgressTimed
		}
		c.progress.startClock = ctx.clock.now
		c.progress.startupPicks = picks
	}
	if err := c.resolveDiverge(); err != nil {
		return nil, err
	}
	if err := c.search(stop, mass); err != nil {
		return nil, err
	}
	c.foldGaps()
	return more, nil
}

// checker is one search in progress.
type checker struct {
	ctx    *Context
	inv    *Invocation
	run    *invocationRun
	budget CheckBudget
	opts   CheckOptions
	props  []CheckProperty
	// asserted are the constraints the invocation's actions assert of themselves.
	asserted []CheckProperty
	// watched are the places those constraints read; watchable is set where the
	// reduction may order by them, nothing else of the invocation asserting.
	watched   []lower.Place
	watchable bool
	// watchedFeatures are the features a held binding had watched, each once.
	watchedFeatures map[*symbols.Symbol]bool
	// unordered is set where a flow binds features the search cannot name: no two
	// moves then commute.
	unordered bool
	progress  *progressWalk

	visited map[stateKey]*visitedState
	// onStack counts the frames on the stack at each state.
	onStack map[stateKey]int
	stack   []*checkFrame
	*futureFootprints

	// budgets are the executors' budgets, each a bound on the moves of its kind
	// along one schedule.
	budgets  Budgets
	moves    int
	maxDepth int
	bounds   []string

	violations []Violation
	// finals indexes result.Finals by outcome identity.
	finals  map[string]int
	results []CheckFinal
	// revisit is set once the search reached a state a second time, leftOut once
	// a frame ended with a move unexplored; either bounds the violation masses.
	revisit, leftOut bool
	// nested are the `node.pin` names Diverge selects; untold are those among them only
	// a performance can tell, each dropped once a state held it.
	nested, untold map[string]bool
	// gaps are the coverage gaps the searched runs left on their contexts.
	gaps []CoverageGap
	// unevaluated are the satisfactions left unevaluated in the contexts searched before ctx.
	unevaluated []string
	// coverage is what the schedules searched so far entered and took.
	coverage Coverage
	// scope is the reasons the finals so far were observed short of quiescence.
	scope []ObservationReason
}

// visitedState is what the search remembers of a state: the moves explored from
// it, the shallowest depth it was searched from, whether a bound cut below it,
// and the properties found false at it.
type visitedState struct {
	explored map[string]bool
	depth    int
	cut      bool
	violated []string
	// entry is the mass of the path first reaching the state, on which entryViolated
	// were false; below maps each violation to the mass credited under the state.
	entry         float64
	entryViolated []string
	below         map[int]float64
	// exact is set once the search under the state left nothing out, so the share
	// of a path reaching it again follows from entry and below.
	exact bool
}

// checkFrame is one state on the search stack.
type checkFrame struct {
	snap *Snapshot
	// turn is the executor holding the turn in the state, nil for none.
	turn  checkedExecutor
	key   stateKey
	depth int
	// spent counts the moves of each kind the schedule to the state made.
	spent spending
	// all lists every move enabled in the state; moves the ones the search takes,
	// in order; next indexes the one to take.
	all   []searchMove
	moves []searchMove
	next  int
	// sleep lists the moves asleep in the state: explored from an equivalent predecessor.
	sleep []searchMove
	// full is set once the state expands to every enabled move.
	full bool
	// cut is set once the depth bound cut a schedule through the state.
	cut bool
	// mass is the probability of the schedule reaching the state; units maps each
	// executor a move belongs to to the units of its own the moves span, so a
	// move's share weighs the owner pick and the unit pick as a run draws them.
	// violated names the properties false on the path to it, so each is credited
	// once per path.
	mass     float64
	units    map[checkedExecutor]int
	violated []string
	// inexact is set once a bound, a cycle or a revisit left mass out under the state.
	inexact bool
}

// spending counts the moves of one schedule by the executor budget each draws on.
type spending struct {
	actionSteps, events, doSteps int64
}

// spend counts the move against its budget and reports the bound it exceeds, if any.
func (s *spending) spend(kind moveKind, budgets Budgets) (bound string, exceeded bool) {
	switch kind {
	case moveDispatch:
		s.events++
		return BoundEvents, budgets.MaxStateEvents > 0 && s.events > budgets.MaxStateEvents
	case moveDoStep:
		s.doSteps++
		return BoundDoSteps, budgets.MaxDoSteps > 0 && s.doSteps > budgets.MaxDoSteps
	}
	s.actionSteps++
	return BoundActionSteps, budgets.MaxActionSteps > 0 && s.actionSteps > budgets.MaxActionSteps
}

// searchMove is an enabled move with what the reduction needs of it: its
// canonical name and its footprint.
type searchMove struct {
	enabledMove
	name      string
	footprint lower.Footprint
}

// same reports whether the two are one move: one unit taking one pick sequence.
func (m searchMove) same(o searchMove) bool {
	return m.enabledMove.same(o.enabledMove)
}

func containsMove(moves []searchMove, m searchMove) bool {
	return slices.ContainsFunc(moves, m.same)
}

func (c *checker) hit(bound string) {
	if !slices.Contains(c.bounds, bound) {
		c.bounds = append(c.bounds, bound)
	}
	c.inexact()
}

// inexact marks the state searched from as one whose share of mass is not exact.
func (c *checker) inexact() {
	if len(c.stack) > 0 {
		c.stack[len(c.stack)-1].inexact = true
	}
}

// spread adds mass to the violation at i and to what every state on the stack holds below it.
func (c *checker) spread(i int, mass float64) {
	c.violations[i].Mass += mass
	for _, f := range c.stack {
		if seen := c.visited[f.key]; seen != nil {
			seen.below[i] += mass
		}
	}
}

// carry credits a path reaching a searched state again its share of the masses
// below it, reporting false where that share is not exact.
func (c *checker) carry(seen *visitedState, mass float64, violated []string) bool {
	if !seen.exact || seen.entry <= 0 || !sameNames(violated, seen.entryViolated) {
		return false
	}
	for i, below := range seen.below {
		c.spread(i, mass*below/seen.entry)
	}
	return true
}

func sameNames(a, b []string) bool {
	return !slices.ContainsFunc(a, func(n string) bool { return !slices.Contains(b, n) }) &&
		!slices.ContainsFunc(b, func(n string) bool { return !slices.Contains(a, n) })
}

// violate records the violation; a property is reported once, by the shortest
// schedule found to reach a state where it is false, its mass the sum over the
// schedules reaching such a state.
func (c *checker) violate(v Violation) {
	mass := v.Mass
	if v.Kind == ViolationProperty {
		for i, seen := range c.violations {
			if seen.Kind != ViolationProperty || seen.Name != v.Name {
				continue
			}
			if v.Depth < seen.Depth {
				v.Mass = seen.Mass
				c.violations[i] = v
			}
			c.spread(i, mass)
			return
		}
	}
	v.Mass = 0
	c.violations = append(c.violations, v)
	c.spread(len(c.violations)-1, mass)
}

// shareOf is the share of one choice point's alternative: the stated weight's
// share of the total for a weighted point, the uniform share otherwise.
func shareOf(c ChoicePoint, i int) float64 {
	n := len(c.Alternatives)
	if n == 0 {
		return 1
	}
	if c.weighted() && i < len(c.Weights) {
		total := 0.0
		for _, w := range c.Weights {
			total += w
		}
		if total > 0 {
			return c.Weights[i] / total
		}
	}
	return 1 / float64(n)
}

// witness is the schedule so far: the choices the run noted and its trace.
func (c *checker) witness() Witness {
	w := Witness{DrawPolicy: c.ctx.drawPolicyTaken(), ClockStep: c.ctx.clockStepTaken(), Draws: c.ctx.DrawsTaken(), Choices: c.ctx.choicesTaken()}
	w.Objects = c.ctx.objectsNamed(w.Choices)
	if tr := c.ctx.Trace(); tr != nil {
		w.Trace = tr.String()
	}
	return w
}

// failing is the schedule so far ending in err, which a replay must raise again.
func (c *checker) failing(err error) Witness {
	w := c.witness()
	w.Fails = err.Error()
	return w
}

// search runs the depth-first search from the started invocation's state,
// stopping early once stop ends; mass is the probability of the start's picks.
func (c *checker) search(stop context.Context, mass float64) error {
	if deadlocked, err := c.run.settle(); err != nil {
		c.foldCoverage()
		return c.settleFailed(err, deadlocked, 0, mass, nil)
	}
	if c.run.terminal() {
		c.foldCoverage()
		return c.complete(0, mass, nil)
	}
	root, key, err := c.enter(0, nil, mass, nil)
	if err != nil || root == nil {
		return err
	}
	c.onStack[key]++
	c.stack = append(c.stack, root)
	for len(c.stack) > 0 {
		if err := stop.Err(); err != nil {
			c.releaseAll()
			return c.stopped(err)
		}
		f := c.stack[len(c.stack)-1]
		if f.next >= len(f.moves) {
			c.stack = c.stack[:len(c.stack)-1]
			c.onStack[f.key]--
			f.snap.Release()
			if !f.full && len(f.moves) < len(f.all) {
				c.leftOut = true
			}
			if f.inexact || f.cut || len(f.moves) < len(f.all) {
				c.inexact()
			} else if seen := c.visited[f.key]; seen.depth == f.depth {
				seen.exact = true
			}
			if f.cut && len(c.stack) > 0 {
				c.cut(c.stack[len(c.stack)-1])
			}
			continue
		}
		m := f.moves[f.next]
		f.next++
		c.visited[f.key].explored[m.name] = true
		f.snap.Restore()
		c.run.turn = f.turn
		depth := len(c.stack)
		if err := c.take(f, m); err != nil {
			c.releaseAll()
			return err
		}
		// The next move's restore rewinds the context's notes, so fold them now.
		c.foldGaps()
		if len(c.stack) == depth {
			c.foldCoverage()
		}
	}
	return nil
}

// foldGaps merges the coverage gaps the run recorded on its context into the
// checker's, since restoring the context's snapshot drops them.
func (c *checker) foldGaps() {
	c.gaps = mergeGaps(c.gaps, c.ctx.gaps())
}

// foldCoverage folds what the schedule that just ended — at a final, a
// violation, a bound or a state already visited — entered and took into the
// checker's coverage, counting the schedule for each.
func (c *checker) foldCoverage() {
	c.coverage.merge(c.ctx.runCoverage())
}

// stopped is the check ended by its caller, with what it had searched so far.
func (c *checker) stopped(cause error) error {
	return &CheckStopped{States: len(c.visited), Moves: c.moves, MaxDepth: c.maxDepth, Cause: cause}
}

// cut marks the frame's state as one the depth bound cut a schedule through.
func (c *checker) cut(f *checkFrame) {
	f.cut = true
	c.visited[f.key].cut = true
}

func (c *checker) releaseAll() {
	for _, f := range c.stack {
		f.snap.Release()
	}
	c.stack = nil
}

// take makes the move from the frame's state and enters the state it reaches.
func (c *checker) take(f *checkFrame, m searchMove) error {
	depth := f.depth + 1
	if c.budget.Depth > 0 && depth > c.budget.Depth {
		c.hit("depth")
		c.cut(f)
		return nil
	}
	spent := f.spent
	if bound, exceeded := spent.spend(m.Kind, c.budgets); exceeded {
		c.hit(bound)
		c.cut(f)
		return nil
	}
	drawn, err := c.run.makeMove(m.enabledMove)
	c.moves++
	c.maxDepth = max(c.maxDepth, depth)
	f.reveal(m, drawn)
	// The move's mass is its frame's shared among the owners a run draws between,
	// then among the units of its own, times the share of every choice point it
	// faced — scripted picks and drawn ones alike.
	mass := f.mass / float64(max(len(f.units), 1)) / float64(max(f.units[m.Owner], 1))
	if check := c.run.checking(); check != nil {
		for _, choice := range check.faced {
			mass *= shareOf(choice, choice.Taken)
		}
	}
	if err != nil {
		return c.failed(err, depth, mass)
	}
	if c.progress != nil {
		c.progress.incoming = ProgressStep{From: string(f.key), Move: m.name}
		defer func() { c.progress.incoming = ProgressStep{} }()
	}
	if deadlocked, err := c.run.settle(); err != nil {
		return c.settleFailed(err, deadlocked, depth, mass, f.violated)
	}
	if c.run.terminal() {
		return c.complete(depth, mass, f.violated)
	}
	child, key, err := c.enter(depth, c.childSleep(f, m), mass, f.violated)
	if err != nil {
		return err
	}
	if child != nil {
		child.spent = spent
	}
	if seen := c.visited[key]; seen != nil && seen.cut {
		c.cut(f)
	}
	if c.onStack[key] > 0 {
		// A move closing a cycle on the stack: the state expands fully, so no move is ignored.
		f.expand()
	}
	if child != nil {
		c.onStack[key]++
		c.stack = append(c.stack, child)
	}
	return nil
}

// settleFailed retains a settled deadlock both as a progress terminal and as a search violation.
func (c *checker) settleFailed(err error, deadlocked bool, depth int, mass float64, violated []string) error {
	if deadlocked && c.progress != nil {
		_, key, seen, _, visitErr := c.visit(depth, mass, violated)
		if visitErr != nil {
			return visitErr
		}
		if seen != nil {
			c.progress.graph.MarkTerminal(string(key))
		}
	}
	return c.failed(err, depth, mass)
}

// failed classifies the error a move raised: a budget is a bound the search
// hit, a move the run made otherwise than selected fails the check, anything
// else is a violation on the schedule that reached it.
func (c *checker) failed(err error, depth int, mass float64) error {
	if bound, isBound := boundOf(err); isBound {
		c.hit(bound)
		return nil
	}
	if errors.Is(err, ErrCheckRefused) {
		return err
	}
	kind := ViolationFailure
	if errors.Is(err, ErrActionDeadlock) || errors.Is(err, ErrAcceptDeadlock) {
		kind = violationDeadlock
	}
	c.violate(Violation{Kind: kind, Err: err, Depth: depth, Witness: c.failing(err), Mass: mass})
	return nil
}

// complete visits the terminal state the invocation reached: a state like any
// other, its properties evaluated when new, whose outcome is a final.
func (c *checker) complete(depth int, mass float64, violated []string) error {
	_, key, seen, visited, err := c.visit(depth, mass, violated)
	if err != nil || seen == nil {
		return err
	}
	if !visited {
		seen.exact = true
	}
	if c.progress != nil {
		c.progress.graph.MarkTerminal(string(key))
	}
	c.final()
	return nil
}

// visit records the stable state the invocation stands in, evaluating the
// properties at a new one; seen is nil when the states bound keeps the search out.
func (c *checker) visit(depth int, mass float64, violated []string) (form canonicalForm, key stateKey, seen *visitedState, visited bool, err error) {
	form = c.run.canonicalStateFor(c.progress != nil)
	key = form.key()
	if c.progress != nil && c.ctx.clock.now != c.progress.startClock {
		return form, key, nil, false, ErrProgressTimed
	}
	if seen, visited = c.visited[key]; !visited {
		if c.budget.States > 0 && len(c.visited) >= c.budget.States {
			c.hit("states")
			return form, key, nil, false, nil
		}
		seen = &visitedState{explored: make(map[string]bool), depth: depth,
			entry: mass, entryViolated: slices.Clone(violated), below: make(map[int]float64)}
		c.visited[key] = seen
		c.tellHeld()
		c.properties(depth, mass, violated, seen)
	} else {
		if !c.carry(seen, mass, violated) {
			c.revisit = true
			c.inexact()
		}
		// A path reaching a state where a property is false is credited the first
		// time it violates it, however the property was found false here before.
		for _, name := range seen.violated {
			if !slices.Contains(violated, name) {
				c.credit(name, mass)
			}
		}
		if depth < seen.depth {
			if seen.cut {
				seen.explored = make(map[string]bool)
				seen.cut = false
			}
			seen.depth = depth
		}
	}
	if c.progress != nil {
		if err := c.progress.observe(c, key, visited); err != nil {
			return form, key, seen, visited, err
		}
	}
	return form, key, seen, visited, nil
}

// credit adds the path's mass to the violation the property named stands for.
func (c *checker) credit(name string, mass float64) {
	for i, v := range c.violations {
		if v.Kind == ViolationProperty && v.Name == name {
			c.spread(i, mass)
			return
		}
	}
}

// enter visits the stable state the invocation stands in and returns the frame to
// search it from, nil when nothing remains to explore from it or a bound keeps
// the search out.
func (c *checker) enter(depth int, sleep []searchMove, mass float64, violated []string) (*checkFrame, stateKey, error) {
	form, key, seen, visited, err := c.visit(depth, mass, violated)
	if err != nil || seen == nil {
		return nil, key, err
	}
	all := c.movesOf(form)
	f := &checkFrame{turn: c.run.turn, key: key, depth: depth, all: all, sleep: sleep,
		mass:     mass,
		units:    ownerUnits(all),
		violated: slices.Concat(violated, seen.violated),
	}
	f.moves = c.persistent(all, sleep)
	if visited && !seen.wanted(f) {
		return nil, key, nil
	}
	snap, err := c.inv.snapshot()
	if err != nil {
		return nil, key, err
	}
	f.snap = snap
	seen.mark(f.moves)
	return f, key, nil
}

// wanted drops from the frame the moves already explored from its state and
// reports whether any remain.
func (s *visitedState) wanted(f *checkFrame) bool {
	kept := f.moves[:0]
	for _, m := range f.moves {
		if !s.explored[m.name] {
			kept = append(kept, m)
		}
	}
	f.moves = kept
	return len(kept) > 0
}

func (s *visitedState) mark(moves []searchMove) {
	for _, m := range moves {
		s.explored[m.name] = true
	}
}

// movesOf lists the state's enabled moves with their canonical names and
// footprints, in canonical order.
func (c *checker) movesOf(form canonicalForm) []searchMove {
	enabled := c.run.enabledMoves()
	moves := make([]searchMove, 0, len(enabled))
	for _, m := range enabled {
		moves = append(moves, c.named(form, m))
	}
	slices.SortFunc(moves, func(a, b searchMove) int { return strings.Compare(a.name, b.name) })
	return moves
}

// named gives the move its canonical name — its executor's canonical name, its
// token's where it moves one, else its label, and its picks — and its footprint.
func (c *checker) named(form canonicalForm, m enabledMove) searchMove {
	name := form.names[m.Owner] + ": "
	if m.Token != 0 {
		name += form.tokens[tokenKey{m.Owner, m.Token}]
	} else {
		name += m.Label
	}
	for _, pick := range m.Picks {
		name = fmt.Sprintf("%s pick %d", name, pick+1)
	}
	return searchMove{enabledMove: m, name: name, footprint: c.observed(c.footprintOf(m))}
}

// reveal adds, right after the move, the moves taking each other alternative of
// the choice points the move drew past its picks: one sibling per alternative,
// each taking the drawn choices before it at their first alternative.
func (f *checkFrame) reveal(m searchMove, drawn []ChoicePoint) {
	var more []searchMove
	for i, choice := range drawn {
		for alt := 1; alt < len(choice.Alternatives); alt++ {
			other := m
			other.Picks = slices.Concat(m.Picks, make([]int, i), []int{alt})
			other.name = m.name
			for _, pick := range other.Picks[len(m.Picks):] {
				other.name = fmt.Sprintf("%s pick %d", other.name, pick+1)
			}
			more = append(more, other)
		}
	}
	if len(more) == 0 {
		return
	}
	f.all = slices.Insert(f.all, slices.IndexFunc(f.all, m.same)+1, more...)
	f.moves = slices.Insert(f.moves, f.next, more...)
}

// expand makes the frame explore every enabled move, the asleep ones included.
func (f *checkFrame) expand() {
	if f.full {
		return
	}
	f.full = true
	f.sleep = nil
	for _, m := range f.all {
		if !containsMove(f.moves, m) {
			f.moves = append(f.moves, m)
		}
	}
}

// properties evaluates every property at the state; one false is a violation
// credited the path's mass unless the path already violated it, one failing to
// evaluate a failure, the witness naming the property either way. The names
// found false are remembered on the state, crediting paths reaching it again.
func (c *checker) properties(depth int, mass float64, violated []string, seen *visitedState) {
	for _, p := range slices.Concat(c.asserted, c.props) {
		holds, err := c.evaluate(p)
		switch {
		case err != nil:
			w := c.failing(err)
			w.Property = p.Name
			c.violate(Violation{Kind: ViolationFailure, Name: p.Name, Err: err, Depth: depth, Witness: w, Mass: mass})
		case !holds:
			if !slices.Contains(seen.violated, p.Name) {
				seen.violated = append(seen.violated, p.Name)
			}
			if slices.Contains(violated, p.Name) {
				continue
			}
			w := c.witness()
			w.Property = p.Name
			c.violate(Violation{Kind: ViolationProperty, Name: p.Name, Depth: depth, Witness: w, Mass: mass})
		}
	}
}

// ownerUnits maps each executor a move belongs to to the units of its own the
// moves span; a move's share of its frame's mass is one owner's times one of
// its units — the two draws a run makes where both wait.
func ownerUnits(moves []searchMove) map[checkedExecutor]int {
	tokens := make(map[checkedExecutor]map[int64]bool)
	for _, m := range moves {
		set := tokens[m.Owner]
		if set == nil {
			set = make(map[int64]bool)
			tokens[m.Owner] = set
		}
		set[m.Token] = true
	}
	counts := make(map[checkedExecutor]int, len(tokens))
	for owner, set := range tokens {
		counts[owner] = len(set)
	}
	return counts
}

// evaluate asks the property of the state under a probe: what evaluating it
// derives is given back.
func (c *checker) evaluate(p CheckProperty) (bool, error) {
	holds, err := c.ctx.everyStatementOrder(func() (bool, error) {
		return p.Holds(c.ctx, c.inv)
	})
	if errors.Is(err, errStatementOrderSweepLimit) {
		c.hit(boundStatementOrders)
		return holds, nil
	}
	return holds, err
}

// scopeWith is scope with the reasons of more it lacks, sorted.
func scopeWith(scope, more []ObservationReason) []ObservationReason {
	for _, reason := range more {
		if !slices.Contains(scope, reason) {
			scope = append(scope, reason)
		}
	}
	slices.Sort(scope)
	return scope
}

// final records the outcome of a complete schedule, the first schedule
// reaching each distinct outcome being its witness.
func (c *checker) final() {
	finals, err := c.spellFinalVariants()
	if errors.Is(err, errStatementOrderSweepLimit) {
		c.hit(boundStatementOrders)
	}
	for _, final := range finals {
		c.scope = scopeWith(c.scope, final.scope)
		if _, seen := c.finals[final.identity]; seen {
			continue
		}
		c.finals[final.identity] = len(c.results)
		witness := c.witness()
		for _, choice := range final.choices {
			choice.Where += finalOrderChoiceSuffix
			witness.Choices = append(witness.Choices, choice)
		}
		c.results = append(c.results, CheckFinal{
			Outcome:  final.spelled,
			Values:   final.values,
			Witness:  witness,
			identity: final.identity,
		})
	}
}

// spellFinal renders the completed state's outcome and divergence values under a probe;
// a selected performer feature the outcome leaves out (an item, one unset or in error) joins both.
func (c *checker) spellFinal() (values map[string]string, spelled, identity string, scope []ObservationReason) {
	finals, _ := c.spellFinalVariants()
	if len(finals) == 0 {
		return nil, "", "", nil
	}
	return finals[0].values, finals[0].spelled, finals[0].identity, finals[0].scope
}

type spelledCheckFinal struct {
	values   map[string]string
	spelled  string
	identity string
	scope    []ObservationReason
	choices  []ChoiceTaken
}

func (c *checker) spellFinalVariants() ([]spelledCheckFinal, error) {
	var finals []spelledCheckFinal
	err := c.ctx.sweepStatementOrderVariants(func(sweep *statementOrderSweep) error {
		values, spelled, identity, scope := c.spellFinalOnce()
		finals = append(finals, spelledCheckFinal{
			values: values, spelled: spelled, identity: identity, scope: scope, choices: slices.Clone(sweep.choices),
		})
		return nil
	})
	return finals, err
}

func (c *checker) spellFinalOnce() (values map[string]string, spelled, identity string, scope []ObservationReason) {
	outcome := c.inv.Outcome()
	values = c.divergenceValues()
	spelled, identity, scope = outcome.String(), outcome.identity(), outcome.Scope
	prefixes := c.inv.performerPrefixes()
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if _, carried := outcome.Outputs[name]; carried {
			continue
		}
		if !slices.ContainsFunc(prefixes, func(p performer) bool { return strings.HasPrefix(name, p.name) }) {
			continue
		}
		spelled += "; " + name + " = " + values[name]
		identity += "; " + name + " = " + strconv.Quote(values[name])
	}
	return values, spelled, identity, scope
}

// divergenceValues spells the observables divergence is reported over as the
// schedule left them, a selected feature holding no value as UnsetText: each
// action's own features from its root performance and its performed nodes' from
// the outputs under `node.`, each state machine's `finalState` and data, under
// the behavior's name in a joint invocation, and the performing objects' under
// their prefixes: `this.<name>` for one object, `<object>.<name>` for several.
func (c *checker) divergenceValues() map[string]string {
	defer c.ctx.beginProbe()()
	values := make(map[string]string)
	prefixes := c.inv.prefixes()
	for i, exec := range c.inv.Actions {
		c.actionDivergence(exec, prefixes[i], values)
	}
	for i, exec := range c.inv.States {
		c.machineDivergence(exec, prefixes[len(c.inv.Actions)+i], values)
	}
	for _, p := range c.inv.performerPrefixes() {
		c.performerDivergence(p.self, p.name, values)
	}
	return values
}

// actionDivergence spells the action's own features and its performed nodes'
// under prefix.
func (c *checker) actionDivergence(exec *ActionExecutor, prefix string, values map[string]string) {
	root := exec.root
	own := make(map[string]Value)
	for name := range root.ownFeatures() {
		if !c.reportsDivergenceOf(root, prefix, name) {
			continue
		}
		if value, held := root.data[name]; held {
			own[name] = value
		} else {
			values[prefix+name] = UnsetText
		}
	}
	for _, out := range c.ctx.ActionOutcome(own).RenderedOutputs() {
		values[prefix+out.Name] = out.Text
	}
	if len(c.nested) == 0 {
		return
	}
	held := c.heldUnderNodes(exec, prefix)
	for name := range c.nested {
		if held[name] {
			values[name] = UnsetText
		}
	}
	for _, out := range c.ctx.ActionOutcome(exec.Results()).RenderedOutputs() {
		if _, wanted := c.nested[prefix+out.Name]; wanted {
			values[prefix+out.Name] = out.Text
		}
	}
}

// machineDivergence spells the machine's final configuration and its data under
// prefix: `finalState` bare, `<name> finalState` in a joint invocation.
func (c *checker) machineDivergence(exec *StateExecutor, prefix string, values map[string]string) {
	final := finalStateKey(prefix)
	if len(c.opts.Diverge) == 0 || slices.Contains(c.opts.Diverge, final) {
		values[final] = exec.finalStateName()
	}
	data := make(map[string]Value)
	for name, value := range exec.StateData() {
		if len(c.opts.Diverge) == 0 || slices.Contains(c.opts.Diverge, prefix+name) {
			data[name] = value
		}
	}
	for _, out := range c.ctx.ActionOutcome(data).RenderedOutputs() {
		values[prefix+out.Name] = out.Text
	}
}

// finalStateKey names a machine's final configuration among the observables.
func finalStateKey(prefix string) string {
	if prefix == "" {
		return "finalState"
	}
	return strings.TrimSuffix(prefix, ".") + " finalState"
}

// performerDivergence spells the performing object's features under prefix.
func (c *checker) performerDivergence(self *Instance, prefix string, values map[string]string) {
	selfOwn := make(map[string]Value)
	for name, held := range self.FeatureValues {
		if !c.reportsPerformerDivergenceOf(prefix, name, held.Feature) {
			continue
		}
		fv, err := self.GetFeatureValue(c.ctx, name)
		if err != nil {
			values[prefix+name] = "<error: " + err.Error() + ">"
			continue
		}
		switch {
		case !fv.Materialized:
			values[prefix+name] = UnsetText
		case fv.Feature.Scalar():
			selfOwn[name] = fv.Value
		default:
			selfOwn[name] = fv.Values
		}
	}
	for _, out := range c.ctx.ActionOutcome(selfOwn).RenderedOutputs() {
		values[prefix+out.Name] = out.Text
	}
}

// reportsDivergenceOf reports whether the action's own feature, under the name
// its performance holds it by, is one divergence is reported over; absent names, every one is.
func (c *checker) reportsDivergenceOf(root *actionFrame, prefix, name string) bool {
	if len(c.opts.Diverge) == 0 {
		return true
	}
	return slices.ContainsFunc(c.opts.Diverge, func(d string) bool {
		own, ofThis := strings.CutPrefix(d, prefix)
		return ofThis && root.key(own) == name
	})
}

// reportsPerformerDivergenceOf reports whether the performing object's feature,
// named under prefix, is one divergence is reported over; absent names, its attributes are.
func (c *checker) reportsPerformerDivergenceOf(prefix, name string, of *EffectiveFeature) bool {
	if len(c.opts.Diverge) == 0 {
		return of != nil && of.Symbol != nil && of.Symbol.Kind.IsAttributeLike()
	}
	return slices.Contains(c.opts.Diverge, prefix+name)
}

// heldUnderNodes names, as `node.feature` under prefix, every feature the latest
// performances of the action's nodes hold at the state the executor stands in.
func (c *checker) heldUnderNodes(exec *ActionExecutor, prefix string) map[string]bool {
	held := make(map[string]bool)
	for name, sub := range exec.root.latestSubactions() {
		sub.heldFeatures(prefix+name+".", held)
	}
	return held
}

// tellHeld drops from untold every path a performance at this state holds.
func (c *checker) tellHeld() {
	if len(c.untold) == 0 {
		return
	}
	prefixes := c.inv.prefixes()
	for i, exec := range c.inv.Actions {
		for name := range c.heldUnderNodes(exec, prefixes[i]) {
			delete(c.untold, name)
		}
	}
}

// FeatureOwner tells whose feature a name a check compares resolves to.
type FeatureOwner int

const (
	// ownedByAction: a feature the action holds itself.
	ownedByAction FeatureOwner = iota
	// OwnedByPerformer: `this.<name>`, a feature of the object performing the action.
	OwnedByPerformer
	// OwnedByNode: `node.path`, a feature a performance of one of the action's nodes holds.
	OwnedByNode
)

// ResolveCheckFeatures resolves the names a check compares as Check does over an
// invocation of the started action exec alone, telling whose feature each is; a
// name nothing answers to is an unknownCheckFeatureError.
func ResolveCheckFeatures(exec *ActionExecutor, names []string) (map[string]FeatureOwner, error) {
	inv := &Invocation{Actions: []*ActionExecutor{exec}}
	c := &checker{ctx: exec.ctx, inv: inv, opts: CheckOptions{Diverge: names}}
	if err := c.resolveDiverge(); err != nil {
		return nil, err
	}
	owners := make(map[string]FeatureOwner, len(names))
	for _, name := range names {
		switch {
		case strings.HasPrefix(name, "this."):
			owners[name] = OwnedByPerformer
		case c.nested[name]:
			owners[name] = OwnedByNode
		default:
			owners[name] = ownedByAction
		}
	}
	return owners, nil
}

// PerformerAttributes names, in name order, the attributes of the object performing
// the action: the features a check compares for it absent names; none without one.
func (e *ActionExecutor) PerformerAttributes() []string {
	self := e.Performer()
	if self == nil {
		return nil
	}
	var names []string
	for name, held := range self.FeatureValues {
		if of := held.Feature; of != nil && of.Symbol != nil && of.Symbol.Kind.IsAttributeLike() {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// resolveDiverge checks every name Diverge selects against what the started
// behaviors hold: `this.<name>` the performing object's feature, `<object>.<name>`
// one of several performing objects'; under a behavior's name in a joint
// invocation, bare in a single one, an action's own feature, a `node.path` under
// a node it performs — told from the lowered flows where a call is settled and
// left to the performances where it is tied — or a machine's `finalState` or data.
func (c *checker) resolveDiverge() error {
	c.nested, c.untold = make(map[string]bool), make(map[string]bool)
	prefixes := c.inv.prefixes()
	for _, name := range c.opts.Diverge {
		if ofObject, err := c.resolvePerformerDiverge(name); ofObject {
			if err != nil {
				return err
			}
			continue
		}
		i, rest := c.inv.behaviorOf(prefixes, name)
		switch {
		case i < 0:
			return &unknownCheckFeatureError{Name: name, Reason: "no started behavior is named so"}
		case i >= len(c.inv.Actions):
			exec := c.inv.States[i-len(c.inv.Actions)]
			if _, held := exec.StateData()[rest]; held || name == finalStateKey(prefixes[i]) {
				continue
			}
			return &unknownCheckFeatureError{Name: name, Reason: "the state machine holds no such feature"}
		}
		if err := c.resolveActionDiverge(c.inv.Actions[i], name, rest); err != nil {
			return err
		}
	}
	return nil
}

// resolvePerformerDiverge checks a name of a performing object's feature: `this.`
// names the one object the behaviors perform on, `<object>.` one of several; the
// name is not of an object when neither prefix applies.
func (c *checker) resolvePerformerDiverge(name string) (ofObject bool, err error) {
	performers := c.inv.performers()
	if feature, ofThis := strings.CutPrefix(name, "this."); ofThis {
		switch len(performers) {
		case 0:
			return true, &unknownCheckFeatureError{Name: name, Reason: "no object performs the behaviors"}
		case 1:
			return true, c.performerHolds(performers[0], name, feature)
		}
		names := make([]string, len(performers))
		for i, p := range performers {
			names[i] = p.name
		}
		return true, &unknownCheckFeatureError{Name: name, Reason: fmt.Sprintf(
			"the behaviors perform on different objects, %s; name the object's feature, as %s.%s",
			strings.Join(names, " and "), performers[0].name, feature)}
	}
	if len(performers) < 2 {
		return false, nil
	}
	for _, p := range performers {
		if feature, ofObject := strings.CutPrefix(name, p.name+"."); ofObject {
			return true, c.performerHolds(p, name, feature)
		}
	}
	return false, nil
}

// performerHolds checks the object holds the feature, name being the feature as Diverge spells it.
func (c *checker) performerHolds(p performer, name, feature string) error {
	if p.self.FeatureValues[feature] != nil {
		return nil
	}
	object := "the performing object"
	if !strings.HasPrefix(name, "this.") {
		object = p.name
	}
	return &unknownCheckFeatureError{Name: name, Reason: object + " has no feature " + feature}
}

// resolveActionDiverge checks the action holds the feature rest names, own or
// under a node it performs; name is the feature as Diverge spells it.
func (c *checker) resolveActionDiverge(exec *ActionExecutor, name, rest string) error {
	root := exec.root
	if root.owns(rest) {
		return nil
	}
	node, path, nested := strings.Cut(rest, ".")
	named := root.nodesNamed(node)
	if !nested || len(named) == 0 {
		return &unknownCheckFeatureError{Name: name, Reason: "the action holds no such feature and performs no such node"}
	}
	held, told := c.pathUnder(exec, exec.graph, NodesOf(named), path)
	if !held {
		return &unknownCheckFeatureError{Name: name, Reason: "action node " + node + " holds no feature " + path}
	}
	c.nested[name] = true
	if !told {
		c.untold[name] = true
	}
	return nil
}

// pathUnder reports whether a performance of a node among nodes, of graph, holds the
// feature path names — a pin of the node, or a path under a node its flow performs —
// and whether that is told before it runs; a call tied on its arguments' types, or a
// node whose pins cannot be told, may hold the path, the performance telling.
func (c *checker) pathUnder(exec *ActionExecutor, graph *lower.ActionGraph, nodes []ast.Node, path string) (held, told bool) {
	told = true
	for _, node := range nodes {
		pins, err := exec.nodePins(graph, node)
		if err != nil {
			return true, false
		}
		settled, callees, tied := c.performedBy(graph, node)
		if pins.declares(path) {
			return true, !tied
		}
		name, rest, deeper := strings.Cut(path, ".")
		if !deeper {
			told = told && !tied
			continue
		}
		if under := usagesNamed(blockNodeDecls(graph, node), name); len(under) > 0 {
			if h, t := c.pathUnder(exec, graph, under, rest); h {
				return true, t
			}
		}
		if sub, owns := exec.subflowOf(graph, node); owns && sub.Graph != nil {
			if h, t := c.pathUnder(exec, sub.Graph, NodesOf(flowNodesNamed(sub.Graph, name)), rest); h {
				return true, t
			}
		}
		for _, callee := range callees {
			flow, err := c.calleeFlow(graph, node, callee)
			if err != nil {
				return true, false
			}
			if h, t := c.pathUnder(exec, flow, NodesOf(flowNodesNamed(flow, name)), rest); h {
				return true, t && callee == settled
			}
		}
	}
	return false, told
}

// performedBy is the action a node performs, settled, or the actions its call is tied
// among; a node performing none has neither.
func (c *checker) performedBy(graph *lower.ActionGraph, node ast.Node) (settled *symbols.Symbol, callees []*symbols.Symbol, tied bool) {
	usage, ok := node.(*ast.Usage)
	if !ok {
		return nil, nil, false
	}
	inv, performs := nestedInvocationInGraph(graph, usage)
	if !performs || lower.IsCaseNode(usage) {
		return nil, nil, false
	}
	inv.step, _ = stepSymbol(graph, node)
	settled, callees, err := actionCandidates(c.ctx, nodeScope(graph, node), inv)
	if err != nil {
		return nil, nil, true
	}
	if settled != nil {
		return settled, []*symbols.Symbol{settled}, false
	}
	return nil, callees, true
}

// calleeFlow lowers what node's performance of callee runs, as the executor will.
func (c *checker) calleeFlow(graph *lower.ActionGraph, node ast.Node, callee *symbols.Symbol) (*lower.ActionGraph, error) {
	usage := node.(*ast.Usage)
	inv, _ := nestedInvocationInGraph(graph, usage)
	inv.step, _ = stepSymbol(graph, node)
	_, _, flow, err := c.ctx.performanceBody(inv.performed(callee), callee)
	if err != nil {
		return nil, err
	}
	return flow, nil
}

// divergeReached fails the check when a path only a performance could tell was held
// at no state of an exhaustive search; a bounded one may have stopped short of it.
func (c *checker) divergeReached() error {
	if len(c.bounds) > 0 {
		return nil
	}
	for _, name := range c.opts.Diverge {
		if c.untold[name] {
			return &unknownCheckFeatureError{Name: name, Reason: "no performance under the action held such a feature"}
		}
	}
	return nil
}

// result assembles what the search found.
func (c *checker) result() *CheckReport {
	r := &CheckReport{
		States:       len(c.visited),
		Moves:        c.moves,
		MaxDepth:     c.maxDepth,
		BoundsHit:    c.bounds,
		Limits:       c.ctx.Budgets(),
		Horizon:      c.horizon(),
		Violations:   c.violations,
		Finals:       slices.Clone(c.results),
		Unenumerated: c.gaps,
		Unevaluated:  c.ctx.mergeUnevaluated(c.unevaluated),
		Coverage:     c.coverage,
		Scope:        c.scope,
		Asserted:     propertyNames(c.asserted),
	}
	sort.Slice(r.Finals, func(i, j int) bool { return r.Finals[i].identity < r.Finals[j].identity })
	r.Divergent = divergences(r.Finals)
	switch {
	case len(r.Violations) > 0:
		r.Verdict = CheckViolation
	case len(r.Divergent) > 0:
		r.Verdict = CheckDivergent
	case len(r.Unevaluated) > 0:
		r.Verdict = CheckUnevaluated
	case len(r.BoundsHit) > 0:
		r.Verdict = CheckWithinBounds
	default:
		r.Verdict = CheckExhaustive
	}
	// The masses are exact only when every schedule was searched through states
	// reached once — a bound, a left-out interleaving, a revisit, or a move the
	// reduction skipped makes them lower bounds.
	r.MassBounded = len(r.BoundsHit) > 0 || c.revisit || c.leftOut
	return r
}

func (c *checker) horizon() Horizon {
	if c.inv == nil {
		return Horizon{}
	}
	return c.inv.Horizon
}

// divergences finds the features the finals disagree on, each value with the
// first final reaching it as its witness, features and values in order.
func divergences(finals []CheckFinal) []Divergence {
	byFeature := make(map[string]map[string]Witness)
	for _, final := range finals {
		for name, value := range final.Values {
			if byFeature[name] == nil {
				byFeature[name] = make(map[string]Witness)
			}
			if _, seen := byFeature[name][value]; !seen {
				byFeature[name][value] = final.Witness
			}
		}
	}
	var out []Divergence
	for name, values := range byFeature {
		if len(values) < 2 {
			continue
		}
		d := Divergence{Feature: name}
		for value, witness := range values {
			d.Values = append(d.Values, DivergentValue{Value: value, Witness: witness})
		}
		sort.Slice(d.Values, func(i, j int) bool { return d.Values[i].Value < d.Values[j].Value })
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Feature < out[j].Feature })
	return out
}

// The executor budgets a search runs under, by the name a bound hit reports;
// each names one field of Budgets, so a report spells the limit that stopped it.
const (
	BoundSteps           = "steps"
	BoundActionSteps     = "actionSteps"
	BoundEvents          = "events"
	BoundDoSteps         = "doSteps"
	BoundElements        = "elements"
	BoundBehaviors       = "behaviors"
	boundStatementOrders = "statement orders"
)

// ExecutorBounds lists the executor budgets a bound hit may name, in report order.
var ExecutorBounds = []string{BoundSteps, BoundActionSteps, BoundEvents, BoundDoSteps, BoundElements, BoundBehaviors}

// ExecutorBound is the limit the named executor bound has under the budgets,
// false for a name that is no executor bound's. The object behaviors' rounds
// are counted in events, so both names spell the events limit.
func ExecutorBound(name string, b Budgets) (int64, bool) {
	switch name {
	case BoundSteps:
		return b.MaxSteps, true
	case BoundActionSteps:
		return b.MaxActionSteps, true
	case BoundEvents, BoundBehaviors:
		return b.MaxStateEvents, true
	case BoundDoSteps:
		return b.MaxDoSteps, true
	case BoundElements:
		return b.MaxElements, true
	}
	return 0, false
}

// boundOf names the executor budget an error reports exhausted, false for an
// error that is no budget's; the behaviors' budget wraps the events one, so it
// is told apart first.
func boundOf(err error) (string, bool) {
	switch {
	case errors.Is(err, errBehaviorBudget):
		return BoundBehaviors, true
	case errors.Is(err, ErrStepLimitExceeded):
		return BoundSteps, true
	case errors.Is(err, ErrActionStepLimitExceeded):
		return BoundActionSteps, true
	case errors.Is(err, ErrStateEventLimitExceeded):
		return BoundEvents, true
	case errors.Is(err, ErrDoStepLimitExceeded):
		return BoundDoSteps, true
	case errors.Is(err, ErrElementLimitExceeded):
		return BoundElements, true
	}
	return "", false
}
