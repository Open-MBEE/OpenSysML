package runtime

import (
	"errors"
	"maps"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// ErrSnapshotMidRun reports a snapshot asked for from inside a step: a snapshot is
// taken between steps, where no run, body or evaluation is on the stack.
var ErrSnapshotMidRun = errors.New("snapshot inside a step")

// ErrSnapshotPausedBody reports a body paused mid-statement — a token's step a
// breakpoint or a wait on the clock suspended, or a do behavior waiting — whose
// continuation points into its model's lowered statements: a Snapshot of the
// same context captures it, a portable image (HeldImage) does not.
var ErrSnapshotPausedBody = errors.New("snapshot of a body paused mid-statement")

// Snapshot is the run-derived state of a Context at one point between steps: a
// mark in its journal, which Restore brings the run back to as often as asked
// until Release. The Model the context runs over is not part of it, nor are the
// breakpoints set on its executors: those are the debugger's, not the run's, and
// stay as set across a restore (a HeldImage, a copy, carries them). Every object
// the run had made keeps its identity across a restore; what it made after the
// mark is abandoned, and the identities it took are handed out again.
type Snapshot struct {
	ctx     *Context
	journal journalMark
	run     runCapture
	executorCaptures
	released bool
	// scoped is a snapshot that captures a behavior as the run first reaches it (reach)
	// in place of every one at the mark, so taking it costs nothing per object held.
	scoped bool
}

// executorCaptures is a set of executors captured by value, each once: those
// asked for, and those the paused bodies of these perform, with the runs they drive.
type executorCaptures struct {
	actions   []actionCapture
	states    []stateCapture
	runStates []runStateCapture
	behaviors []behaviorCapture
	// seen is what was captured, so a population is captured in time linear in its size.
	seen map[any]bool
}

// first reports whether key (an executor, run state or behavior) is yet to be captured, noting it.
func (s *executorCaptures) first(key any) bool {
	if s.seen[key] {
		return false
	}
	if s.seen == nil {
		s.seen = map[any]bool{}
	}
	s.seen[key] = true
	return true
}

type behaviorCapture struct {
	behavior *ObjectBehavior
	symbol   *symbols.Symbol
	bindings []*symbols.Symbol
	kinds    []*symbols.Symbol
	action   *ActionExecutor
	state    *StateExecutor
	err      error
	deferred *classifierBehaviorDecl
}

// journalMark is where in the journal a change began and what the journal holds
// by value: the bus, the clock, the objects made and behaviors attached so far.
type journalMark struct {
	writes, undos     int
	created, attached int
	messages          []Message
	clockNow          float64
	clockWaiters      []clockWaiter
	trace             *TraceRecorder
	traced            traceCapture
}

// runCapture is the run bookkeeping the context keeps outside its journal.
type runCapture struct {
	ids                  *idSequence
	nextID               int64
	activations, runs    int64
	coverageGaps         mapState[CoverageGap, bool]
	coverage             mapState[coverageKey, CoverageEntry]
	run                  *runState
	trace                *TraceRecorder
	traced               traceCapture
	choices              []ChoiceTaken
	draws                []DrawTaken
	evaluations          *evaluationLog
	pendingBehaviors     []*ObjectBehavior
	heldBehaviors        mapState[*ObjectBehavior, bool]
	successionOrderNotes mapState[successionOrderNoteKey, bool]
	holdingDriven        bool
	clockRun             *runState
	stateExecutors       []*StateExecutor
	actionExecutors      []*ActionExecutor
}

// traceCapture is a recorder's state at the mark. Records are only appended to, cut
// from the front or replaced wholesale, so the slice header at the mark still reads what they were.
type traceCapture struct {
	records []TraceRecord
	printed int
	dropped int
	slack   int
	horizon float64
	enabled bool
	depth   int
}

func captureTrace(tr *TraceRecorder) traceCapture {
	if tr == nil {
		return traceCapture{}
	}
	return traceCapture{
		records: tr.records, printed: tr.printed, dropped: tr.dropped, slack: tr.slack, horizon: tr.horizon,
		enabled: tr.enabled, depth: tr.depth,
	}
}

func (c traceCapture) restore(tr *TraceRecorder) {
	if tr != nil {
		tr.records, tr.enabled, tr.depth = c.records, c.enabled, c.depth
		tr.dropped, tr.slack, tr.horizon = c.dropped, c.slack, c.horizon
		tr.printed = min(c.printed, len(c.records))
	}
}

// runStateCapture is one run's state by value: its budget spent, its notes, its
// scheduler's position and the calc usage evaluations of its open activations,
// with the outputs each had worked out.
type runStateCapture struct {
	state           *runState
	steps, elements int64
	notes           []RunNote
	marks           orderMarks
	performers      []*Instance
	scheduler       *scheduler
	restoreSchedule func()
	calcUsageRuns   map[int64]map[calcUsageKey]*calcRun
	calcOutputs     []mapState[string, Value]
}

// mapState is a map's identity and what it held at the mark, restored in place
// so every holder of the map sees the restored content.
type mapState[K comparable, V any] struct {
	live, saved map[K]V
}

func captureMap[K comparable, V any](m map[K]V) mapState[K, V] {
	return mapState[K, V]{live: m, saved: maps.Clone(m)}
}

// restore puts the saved content back into the live map and returns it, nil for
// a map that was nil at the mark.
func (s mapState[K, V]) restore() map[K]V {
	if s.live == nil {
		return nil
	}
	clear(s.live)
	maps.Copy(s.live, s.saved)
	return s.live
}

// Snapshot captures the run-derived state of the context between steps: its
// objects and their values, the bus, the clock, its run bookkeeping and the state
// of every behavior an object of it runs. An executor driven over the context is
// captured through its own Snapshot. It fails with ErrSnapshotMidRun from inside
// a step; a body paused mid-statement is captured where it paused.
func (ctx *Context) Snapshot() (*Snapshot, error) {
	return ctx.snapshotWith(nil, nil)
}

// snapshot captures the executor's state along with its context's (Context.Snapshot).
func (e *ActionExecutor) snapshot() (*Snapshot, error) {
	return e.ctx.snapshotWith([]*ActionExecutor{e}, nil)
}

// snapshot captures the executor's state along with its context's (Context.Snapshot).
func (e *StateExecutor) snapshot() (*Snapshot, error) {
	return e.ctx.snapshotWith(nil, []*StateExecutor{e})
}

// snapshotScoped is Snapshot for a change that reaches few of the behaviors held:
// each is captured as the run first reaches it, before it does anything.
func (ctx *Context) snapshotScoped() (*Snapshot, error) {
	if ctx.midStep() {
		return nil, ErrSnapshotMidRun
	}
	s := &Snapshot{ctx: ctx, journal: ctx.markJournal(), run: ctx.captureRun(), scoped: true}
	s.captureRunState(ctx.run)
	s.captureRunState(ctx.clockRun.state)
	ctx.journals++
	ctx.snapshots = append(ctx.snapshots, s)
	return s, nil
}

// reachBehavior tells the scoped snapshots that the run is about to drive, fail or end b.
func (ctx *Context) reachBehavior(b *ObjectBehavior) {
	if b == nil {
		return
	}
	for _, s := range ctx.snapshots {
		if s.scoped {
			s.reach(b)
		}
	}
}

// reachWaiter is reachBehavior for an executor on the clock, attached to an object or not.
func (ctx *Context) reachWaiter(w clockWaiter) {
	if b := ctx.behaviorOf(w); b != nil {
		ctx.reachBehavior(b)
		return
	}
	for _, s := range ctx.snapshots {
		if !s.scoped {
			continue
		}
		switch e := w.(type) {
		case *StateExecutor:
			if slices.Contains(s.run.stateExecutors, e) {
				s.captureDriven(nil, e)
			}
		case *ActionExecutor:
			if slices.Contains(s.run.actionExecutors, e) {
				s.captureDriven(e, nil)
			}
		}
	}
}

// reach captures a behavior attached before the mark, once; one attached since is abandoned by a restore.
func (s *Snapshot) reach(b *ObjectBehavior) {
	if s.seen[b] || b.Object != nil && b.Object.ID >= s.run.nextID {
		return
	}
	held := s.ctx.objectBehaviors
	if !slices.Contains(held[:min(s.journal.attached, len(held))], b) {
		return
	}
	s.captureBehavior(b)
	s.captureDriven(b.Action, b.State)
}

// captureDriven captures an executor with the runs it drives and is driven under.
func (s *Snapshot) captureDriven(action *ActionExecutor, state *StateExecutor) {
	switch {
	case action != nil:
		s.captureAction(action)
		s.captureRunState(action.driven.state)
		s.captureRunState(action.driven.under)
	case state != nil:
		s.captureState(state)
		s.captureRunState(state.driven.state)
		s.captureRunState(state.driven.under)
	}
}

// midStep reports whether a run, body or evaluation is on the stack.
func (ctx *Context) midStep() bool {
	return ctx.runDepth > 0 || ctx.actionDepth > 0 || ctx.calcDepth > 0 || ctx.body != nil || ctx.probes > 0
}

func (ctx *Context) snapshotWith(actions []*ActionExecutor, states []*StateExecutor) (*Snapshot, error) {
	if ctx.midStep() {
		return nil, ErrSnapshotMidRun
	}
	for _, behavior := range ctx.objectBehaviors {
		switch {
		case behavior.State != nil:
			states = append(states, behavior.State)
		case behavior.Action != nil:
			actions = append(actions, behavior.Action)
		}
	}
	s := &Snapshot{ctx: ctx, journal: ctx.markJournal(), run: ctx.captureRun()}
	s.captureRunState(ctx.run)
	s.captureRunState(ctx.clockRun.state)
	for _, exec := range actions {
		s.captureAction(exec)
	}
	for _, exec := range states {
		s.captureState(exec)
	}
	for _, behavior := range ctx.objectBehaviors {
		s.captureBehavior(behavior)
	}
	for _, capture := range s.actions {
		s.captureRunState(capture.driven)
		s.captureRunState(capture.under)
	}
	for _, capture := range s.states {
		s.captureRunState(capture.driven)
		s.captureRunState(capture.under)
	}
	ctx.journals++
	ctx.snapshots = append(ctx.snapshots, s)
	return s, nil
}

// Restore brings the run back to the snapshot: what was written since is undone,
// what was made since is abandoned, and every executor captured stands where it
// stood. Snapshots taken since are released. The snapshot stays live to be
// restored again. It panics on a released snapshot.
func (s *Snapshot) Restore() {
	if s.released {
		panic("runtime: Restore of a released snapshot")
	}
	ctx := s.ctx
	at := slices.Index(ctx.snapshots, s)
	for _, later := range ctx.snapshots[at+1:] {
		later.released = true
		ctx.journals--
	}
	ctx.snapshots = ctx.snapshots[:at+1]
	ctx.rollbackJournal(s.journal)
	s.run.restore(ctx)
	s.executorCaptures.restore(ctx)
}

// captureAction captures an action executor once, with the executors the work of
// its paused bodies performs.
func (s *executorCaptures) captureAction(e *ActionExecutor) {
	if !s.first(e) {
		return
	}
	at := len(s.actions)
	s.actions = append(s.actions, e.capture())
	for _, token := range e.tokens {
		if token.body != nil {
			s.actions[at].bodies = append(s.actions[at].bodies, s.captureBody(token.body))
		}
	}
}

// captureState captures a state executor once, with the do behaviors it has paused.
func (s *executorCaptures) captureState(e *StateExecutor) {
	if !s.first(e) {
		return
	}
	at := len(s.states)
	s.states = append(s.states, e.capture())
	for i, act := range e.doActions {
		if act.run != nil {
			s.states[at].doActions[i].body = s.captureBody(act.run.body)
		}
	}
}

func (s *executorCaptures) captureBehavior(behavior *ObjectBehavior) {
	if !s.first(behavior) {
		return
	}
	s.behaviors = append(s.behaviors, behaviorCapture{
		behavior: behavior,
		symbol:   behavior.Symbol,
		bindings: behavior.bindings,
		kinds:    behavior.kinds,
		action:   behavior.Action,
		state:    behavior.State,
		err:      behavior.Err,
		deferred: behavior.deferred,
	})
}

func (s *executorCaptures) restore(ctx *Context) {
	for _, capture := range s.runStates {
		capture.restore()
	}
	for _, capture := range s.actions {
		capture.restore()
	}
	for _, capture := range s.states {
		capture.restore()
	}
	for _, capture := range s.behaviors {
		capture.behavior.Symbol = capture.symbol
		capture.behavior.bindings = capture.bindings
		capture.behavior.kinds = capture.kinds
		capture.behavior.Action = capture.action
		capture.behavior.State = capture.state
		capture.behavior.Err = capture.err
		capture.behavior.deferred = capture.deferred
		if capture.deferred != nil {
			ctx.behaviorHeld()
		}
	}
}

// bodyCapture is a paused body's run by value: its work and the frames it paused
// at, cloned again at every restore so the capture stays as it was taken.
type bodyCapture struct {
	run    *bodyRun
	saved  bodyRun
	frames []bodyFrame
	cells  []bodyCellsCapture
	locals []mapState[string, Value]
}

// captureBody captures the run and, into the set, the executors its paused work
// performs: the action it holds, the flow of a case it runs, and a do behavior's own flow.
func (s *executorCaptures) captureBody(run *bodyRun) *bodyCapture {
	c := &bodyCapture{run: run, saved: *run}
	c.saved.work, c.saved.cursor, c.saved.resuming = run.work.clone(), nil, nil
	var captureFrames func([]bodyFrame)
	captureFrames = func(frames []bodyFrame) {
		for _, f := range frames {
			switch f := f.(type) {
			case *engineFrame:
				if locals := f.engine.env.locals; locals != nil {
					c.locals = append(c.locals, captureMap(locals))
				}
				if cells := f.engine.env.localCells; cells != nil && !bodyCellsCaptured(c.cells, cells) {
					c.cells = append(c.cells, captureBodyCells(cells))
				}
			case *blockFrame:
				if f.cells != nil && !bodyCellsCaptured(c.cells, f.cells) {
					c.cells = append(c.cells, captureBodyCells(f.cells))
				}
			case *loopFrame:
				if f.cells != nil && !bodyCellsCaptured(c.cells, f.cells) {
					c.cells = append(c.cells, captureBodyCells(f.cells))
				}
			case *stmtListFrame:
				for _, strand := range f.strands {
					if strand != nil {
						captureFrames(strand.cursor)
					}
				}
			case *calleeFrame:
				s.captureAction(f.exec)
			case *caseStepFrame:
				if f.run == nil {
					s.captureAction(f.start.host.flow)
				}
			}
		}
	}
	captureFrames(run.cursor)
	for _, f := range run.cursor {
		c.frames = append(c.frames, f.clone())
	}
	if held := run.paused.wait.held; held != nil {
		s.captureAction(held)
	}
	if host, ok := run.work.(*stateStmtHost); ok {
		s.captureAction(host.flow)
	}
	return c
}

func (c *bodyCapture) restore() {
	for _, locals := range c.locals {
		locals.restore()
	}
	for _, cells := range c.cells {
		cells.restore()
	}
	*c.run = c.saved
	c.run.work = c.saved.work.clone()
	c.run.cursor = make([]bodyFrame, len(c.frames))
	for i, f := range c.frames {
		c.run.cursor[i] = f.clone()
	}
}

// bodyCellsCaptured reports whether a snapshot journals the given cell store.
func bodyCellsCaptured(captures []bodyCellsCapture, cells *bodyCells) bool {
	for _, capture := range captures {
		if capture.cells == cells {
			return true
		}
	}
	return false
}

// Release ends the snapshot: it is no longer restorable, and the journal keeps
// nothing for it. Releasing twice does nothing.
func (s *Snapshot) Release() {
	if s.released {
		return
	}
	s.released = true
	ctx := s.ctx
	at := slices.Index(ctx.snapshots, s)
	ctx.snapshots = slices.Delete(ctx.snapshots, at, at+1)
	ctx.journals--
	if ctx.journals == 0 {
		// Snapshots release in any order; the last one out empties the journal.
		ctx.journalWrites, ctx.journalUndos = dropFrom(ctx.journalWrites, 0), dropFrom(ctx.journalUndos, 0)
	}
}

// dropFrom cuts a journal back to n entries and zeroes the rest, so the array kept holds no object.
func dropFrom[T any](journal []T, n int) []T {
	clear(journal[n:])
	return journal[:n]
}

// markJournal marks where a change begins in the journal, with what it keeps by value.
func (ctx *Context) markJournal() journalMark {
	return journalMark{
		writes: len(ctx.journalWrites), undos: len(ctx.journalUndos),
		created: len(ctx.created), attached: len(ctx.objectBehaviors),
		messages:     slices.Clone(ctx.messages),
		clockNow:     ctx.clock.now,
		clockWaiters: ctx.clock.waiters,
		trace:        ctx.trace,
		traced:       captureTrace(ctx.trace),
	}
}

// rollbackJournal undoes every change journaled since the mark: the feature
// values written, the other changes noted, the bus, the clock, the objects made,
// the behaviors attached and the trace recorded. The journal is cut back to the mark.
func (ctx *Context) rollbackJournal(mark journalMark) {
	for i := len(ctx.journalWrites) - 1; i >= mark.writes; i-- {
		*ctx.journalWrites[i].fv = ctx.journalWrites[i].prior
	}
	ctx.journalWrites = dropFrom(ctx.journalWrites, mark.writes)
	ctx.forgetBoundOutside()
	for i := len(ctx.journalUndos) - 1; i >= mark.undos; i-- {
		ctx.journalUndos[i]()
	}
	ctx.journalUndos = dropFrom(ctx.journalUndos, mark.undos)
	ctx.messages = slices.Clone(mark.messages)
	ctx.bus.cuts++
	ctx.writes++
	ctx.workChanged()
	ctx.abandonCreationSince(mark.created, mark.attached)
	ctx.featureSlotsBySymbol = nil
	ctx.clock.now, ctx.clock.waiters = mark.clockNow, mark.clockWaiters
	mark.traced.restore(mark.trace)
}

func (ctx *Context) captureRun() runCapture {
	c := runCapture{
		ids: ctx.ids, nextID: ctx.ids.next,
		activations: ctx.activations, runs: ctx.runs,
		run:                  ctx.run,
		trace:                ctx.trace,
		traced:               captureTrace(ctx.trace),
		choices:              ctx.choices,
		draws:                ctx.draws,
		evaluations:          ctx.evaluations,
		coverageGaps:         captureMap(ctx.coverageGaps),
		coverage:             captureMap(ctx.coverage),
		pendingBehaviors:     slices.Clone(ctx.pendingBehaviors),
		heldBehaviors:        captureMap(ctx.heldBehaviors),
		successionOrderNotes: captureMap(ctx.successionOrderNotes),
		holdingDriven:        ctx.holdingDriven,
		clockRun:             ctx.clockRun.state,
		stateExecutors:       slices.Clone(ctx.stateExecutors),
		actionExecutors:      slices.Clone(ctx.actionExecutors),
	}
	return c
}

// restore rewinds the run bookkeeping to the capture. Identities stay monotone
// across contexts: a sequence handed to another context since (AdoptIdentities)
// is kept, and one is never rewound past an identity another context took from it.
func (c runCapture) restore(ctx *Context) {
	if ctx.ids == c.ids {
		c.ids.release(ctx, c.nextID)
	}
	ctx.activations, ctx.runs = c.activations, c.runs
	ctx.run = c.run
	ctx.trace = c.trace
	c.traced.restore(c.trace)
	ctx.choices, ctx.draws = c.choices, c.draws
	ctx.evaluations = c.evaluations
	ctx.coverageGaps = c.coverageGaps.restore()
	ctx.coverage = c.coverage.restore()
	ctx.pendingBehaviors = slices.Clone(c.pendingBehaviors)
	ctx.heldBehaviors = c.heldBehaviors.restore()
	ctx.successionOrderNotes = c.successionOrderNotes.restore()
	ctx.holdingDriven = c.holdingDriven
	ctx.clockRun.state = c.clockRun
	ctx.stateExecutors = slices.Clone(c.stateExecutors)
	ctx.actionExecutors = slices.Clone(c.actionExecutors)
	ctx.workChanged()
}

// captureRunState captures a run's state once, however many executors share it.
func (s *executorCaptures) captureRunState(state *runState) {
	if state == nil || !s.first(state) {
		return
	}
	s.runStates = append(s.runStates, runStateCapture{
		state: state, steps: state.steps, elements: state.elements,
		notes:           slices.Clone(state.notes),
		marks:           state.marks.clone(),
		performers:      slices.Clone(state.performers),
		scheduler:       state.scheduler,
		restoreSchedule: state.scheduler.mark(),
		calcUsageRuns:   cloneCalcUsageRuns(state.calcUsageRuns),
		calcOutputs:     captureCalcOutputs(state.calcUsageRuns),
	})
}

func (c runStateCapture) restore() {
	c.state.steps, c.state.elements = c.steps, c.elements
	c.state.notes = slices.Clone(c.notes)
	c.state.marks = c.marks.clone()
	c.state.performers = slices.Clone(c.performers)
	c.state.scheduler = c.scheduler
	c.restoreSchedule()
	if runs := cloneCalcUsageRuns(c.calcUsageRuns); c.state.calcUsageRuns == nil {
		c.state.calcUsageRuns = runs
	} else {
		clear(c.state.calcUsageRuns)
		maps.Copy(c.state.calcUsageRuns, runs)
	}
	for _, outputs := range c.calcOutputs {
		outputs.restore()
	}
}

func cloneCalcUsageRuns(runs map[int64]map[calcUsageKey]*calcRun) map[int64]map[calcUsageKey]*calcRun {
	cloned := make(map[int64]map[calcUsageKey]*calcRun, len(runs))
	for activation, evaluations := range runs {
		cloned[activation] = maps.Clone(evaluations)
	}
	return cloned
}

// captureCalcOutputs captures, in place, the outputs every open evaluation has
// worked out: the evaluation stays its activation's, and an output read since is
// worked out again once restored.
func captureCalcOutputs(runs map[int64]map[calcUsageKey]*calcRun) []mapState[string, Value] {
	var outputs []mapState[string, Value]
	seen := make(map[*calcRun]bool)
	for _, evaluations := range runs {
		for _, run := range evaluations {
			if !seen[run] {
				seen[run] = true
				outputs = append(outputs, captureMap(run.outputs))
			}
		}
	}
	return outputs
}

// actionCapture is an action executor's state by value: its tokens, the frames
// of its performances, and its step, sweep and breakpoint bookkeeping.
type actionCapture struct {
	exec *ActionExecutor
	actionCounters
	tokens           []Token
	held             bool
	awaiting         *actionFrame
	occurrence       *Instance
	outputListeners  []outputListener
	firedBreakpoints mapState[breakpointVisit, bool]
	traversals       []Traversal
	driven, under    *runState
	dynamics         *stateSpaceRun
	frames           []frameCapture
	// bodies are the paused work of the tokens, which the tokens keep by identity.
	bodies []*bodyCapture
}

// actionCounters is the part of an action executor's state that is plain
// values: what a capture and a held image both copy out and write back as is.
type actionCounters struct {
	state             ExecutionState
	nextTokenID       int64
	nextRepetitionID  repetitionGroupID
	stepCount         int
	sweep, sweeps     uint64
	pausedAt          breakpointStop
	released          bool
	pauses            int64
	steps, stepsSpent int64
	inRun, moved      bool
	failure           error
	traversalBase     int
}

func (e *ActionExecutor) counters() actionCounters {
	return actionCounters{
		state: e.state, nextTokenID: e.nextTokenID, nextRepetitionID: e.nextRepetitionID,
		stepCount: e.stepCount, sweep: e.sweep, sweeps: e.sweeps,
		pausedAt: e.pausedAt, released: e.released, pauses: e.pauses,
		steps: e.steps, stepsSpent: e.stepsSpent, inRun: e.inRun, moved: e.moved,
		failure: e.failure, traversalBase: e.traversalBase,
	}
}

func (c actionCounters) restore(e *ActionExecutor) {
	e.state, e.nextTokenID, e.nextRepetitionID, e.stepCount, e.sweep, e.sweeps =
		c.state, c.nextTokenID, c.nextRepetitionID, c.stepCount, c.sweep, c.sweeps
	e.pausedAt, e.released, e.pauses = c.pausedAt, c.released, c.pauses
	e.steps, e.stepsSpent, e.inRun, e.moved = c.steps, c.stepsSpent, c.inRun, c.moved
	e.failure, e.traversalBase = c.failure, c.traversalBase
}

// capture is the executor's state between steps; the paused work of its tokens
// is captured beside it (Snapshot.captureAction).
func (e *ActionExecutor) capture() actionCapture {
	c := actionCapture{
		exec: e, actionCounters: e.counters(), tokens: slices.Clone(e.tokens),
		held: e.held, awaiting: e.awaiting,
		occurrence:       e.occurrence,
		outputListeners:  slices.Clone(e.outputListeners),
		firedBreakpoints: captureMap(e.firedBreakpoints),
		traversals:       cloneTraversals(e.traversals),
		driven:           e.driven.state,
		under:            e.driven.under,
		dynamics:         e.dynamics.clone(),
	}
	for _, perf := range e.reachableFrames() {
		c.frames = append(c.frames, captureFrame(perf))
	}
	return c
}

func (c actionCapture) restore() {
	e := c.exec
	e.tokens = slices.Clone(c.tokens)
	c.actionCounters.restore(e)
	e.held, e.awaiting = c.held, c.awaiting
	e.occurrence, e.performances.occurrence = c.occurrence, c.occurrence
	e.outputListeners = slices.Clone(c.outputListeners)
	e.firedBreakpoints = c.firedBreakpoints.restore()
	e.traversals = cloneTraversals(c.traversals)
	e.driven.state, e.driven.under = c.driven, c.under
	e.driven.stir(0)
	e.dynamics = c.dynamics.clone()
	for _, perf := range c.frames {
		perf.restore()
	}
	for _, body := range c.bodies {
		body.restore()
	}
}

// reachableFrames lists every performance the executor's run may still touch:
// the root's tree of latest performances, those its tokens run in and those
// their paused bodies hold.
func (e *ActionExecutor) reachableFrames() []*actionFrame {
	seen := make(map[*actionFrame]bool)
	var frames []*actionFrame
	var visit func(perf *actionFrame)
	visit = func(perf *actionFrame) {
		for ; perf != nil && !seen[perf]; perf = perf.parent {
			seen[perf] = true
			frames = append(frames, perf)
			for _, sub := range perf.subactions {
				visit(sub)
			}
			for _, state := range perf.repeats {
				for _, repeated := range state.live {
					visit(repeated)
				}
			}
			for _, perfs := range perf.repeatedPerfs {
				for _, repeated := range perfs {
					visit(repeated)
				}
			}
		}
	}
	visit(e.root)
	for _, token := range e.tokens {
		visit(token.frame)
		if token.body != nil {
			if w, ok := token.body.work.(*statementWork); ok {
				visit(w.step)
			}
		}
		for _, perf := range token.performed() {
			visit(perf)
		}
	}
	visit(e.awaiting)
	return frames
}

// frameCapture is one performance's state by value; the maps it holds are
// restored in place, so a frame reading one of them as its own sees the restored values.
type frameCapture struct {
	perf       *actionFrame
	saved      actionFrame
	locals     []mapState[string, Value]
	data       mapState[string, Value]
	cells      bodyCellsCapture
	localCells []bodyCellsCapture
}

func captureFrame(perf *actionFrame) frameCapture {
	c := frameCapture{
		perf: perf, saved: *perf, data: captureMap(perf.data),
		cells: captureBodyCells(perf.cells),
	}
	for _, local := range perf.locals {
		c.locals = append(c.locals, captureMap(local))
	}
	for _, cells := range perf.localCells {
		c.localCells = append(c.localCells, captureBodyCells(cells))
	}
	c.saved.outer = slices.Clone(perf.outer)
	c.saved.connections = slices.Clone(perf.connections)
	c.saved.features = maps.Clone(perf.features)
	c.saved.aliases = maps.Clone(perf.aliases)
	c.saved.outputs = slices.Clone(perf.outputs)
	c.saved.subactions = maps.Clone(perf.subactions)
	c.saved.repeats = cloneStepRepetitions(perf.repeats)
	c.saved.repeatedPerfs = cloneRepeatedPerfs(perf.repeatedPerfs)
	c.saved.pending = clonePending(perf.pending)
	c.saved.held = cloneHeld(perf.held)
	c.saved.staged = cloneStaged(perf.staged)
	c.saved.nested = cloneNested(perf.nested)
	c.saved.streamed = maps.Clone(perf.streamed)
	c.saved.unreceived = cloneUnreceived(perf.unreceived)
	c.saved.nodes = slices.Clone(perf.nodes)
	c.saved.assertions = perf.assertions.clone()
	return c
}

func (c frameCapture) restore() {
	perf := c.perf
	*perf = c.saved
	perf.locals = nil
	for _, local := range c.locals {
		perf.locals = append(perf.locals, local.restore())
	}
	perf.data = c.data.restore()
	c.cells.restore()
	perf.cells = c.cells.cells
	perf.localCells = make([]*bodyCells, len(c.localCells))
	for i, cells := range c.localCells {
		cells.restore()
		perf.localCells[i] = cells.cells
	}
	perf.outer = slices.Clone(c.saved.outer)
	perf.connections = slices.Clone(c.saved.connections)
	perf.features = maps.Clone(c.saved.features)
	perf.aliases = maps.Clone(c.saved.aliases)
	perf.outputs = slices.Clone(c.saved.outputs)
	perf.subactions = maps.Clone(c.saved.subactions)
	perf.repeats = cloneStepRepetitions(c.saved.repeats)
	perf.repeatedPerfs = cloneRepeatedPerfs(c.saved.repeatedPerfs)
	perf.pending = clonePending(c.saved.pending)
	perf.held = cloneHeld(c.saved.held)
	perf.staged = cloneStaged(c.saved.staged)
	perf.nested = cloneNested(c.saved.nested)
	perf.streamed = maps.Clone(c.saved.streamed)
	perf.unreceived = cloneUnreceived(c.saved.unreceived)
	perf.nodes = slices.Clone(c.saved.nodes)
	perf.assertions = c.saved.assertions.clone()
}

func cloneStepRepetitions(repeats map[repetitionGroupID]*stepRepetition) map[repetitionGroupID]*stepRepetition {
	if repeats == nil {
		return nil
	}
	cloned := make(map[repetitionGroupID]*stepRepetition, len(repeats))
	for group, state := range repeats {
		if state == nil {
			continue
		}
		cloned[group] = &stepRepetition{at: state.at, remaining: state.remaining, live: slices.Clone(state.live)}
	}
	return cloned
}

func cloneRepeatedPerfs(repeated map[NodeRef][]*actionFrame) map[NodeRef][]*actionFrame {
	if repeated == nil {
		return nil
	}
	cloned := make(map[NodeRef][]*actionFrame, len(repeated))
	for node, perfs := range repeated {
		cloned[node] = slices.Clone(perfs)
	}
	return cloned
}

func clonePending(pending map[NodeRef]map[string][]Value) map[NodeRef]map[string][]Value {
	if pending == nil {
		return nil
	}
	cloned := make(map[NodeRef]map[string][]Value, len(pending))
	for node, pins := range pending {
		clonedPins := make(map[string][]Value, len(pins))
		for pin, values := range pins {
			clonedPins[pin] = slices.Clone(values)
		}
		cloned[node] = clonedPins
	}
	return cloned
}

func cloneHeld(held map[NodeRef]map[string][]nodeObject) map[NodeRef]map[string][]nodeObject {
	if held == nil {
		return nil
	}
	cloned := make(map[NodeRef]map[string][]nodeObject, len(held))
	for node, pins := range held {
		clonedPins := make(map[string][]nodeObject, len(pins))
		for pin, objects := range pins {
			clonedPins[pin] = slices.Clone(objects)
		}
		cloned[node] = clonedPins
	}
	return cloned
}

func cloneStaged(staged map[NodeRef]map[string][]stagedStream) map[NodeRef]map[string][]stagedStream {
	if staged == nil {
		return nil
	}
	cloned := make(map[NodeRef]map[string][]stagedStream, len(staged))
	for node, pins := range staged {
		clonedPins := make(map[string][]stagedStream, len(pins))
		for pin, entries := range pins {
			clonedPins[pin] = slices.Clone(entries)
		}
		cloned[node] = clonedPins
	}
	return cloned
}

func cloneNested(nested map[NodeRef][]nestedDelivery) map[NodeRef][]nestedDelivery {
	if nested == nil {
		return nil
	}
	cloned := make(map[NodeRef][]nestedDelivery, len(nested))
	for node, deliveries := range nested {
		cloned[node] = slices.Clone(deliveries)
	}
	return cloned
}

// stateCapture is a state executor's state by value: its configuration, the
// values its states hold, its events, timers, change triggers and do actions.
type stateCapture struct {
	exec               *StateExecutor
	occurrence         *Instance
	state              ExecutionState
	activeConfig       *stateConfiguration
	nextEventID        int64
	events             eventHeap
	stateData          mapState[string, Value]
	stateAttrs         map[program.StateID]mapState[string, Value]
	stateCells         bodyCellsCapture
	stateAttrCells     map[program.StateID]bodyCellsCapture
	stateVisits        []string
	stateStack         []program.StateID
	fired              []FiredTransition
	firedBase          int
	breakpointHit      program.StateID
	pausedAt           program.VertexRef
	completionDue      bool
	history            map[program.StateID]historyRecord
	joinArrived        map[program.PseudoID][]program.TransID
	lastDispatch       *Dispatch
	lastEventAt        float64
	doActions          []doActionCapture
	machineExited      bool
	driven, under      *runState
	inRun, moved       bool
	released           bool
	timerScheduled     mapState[program.TransID, bool]
	timeTriggerVerdict mapState[program.TransID, error]
	changeFired        mapState[program.TransID, bool]
	changeObserved     mapState[program.TransID, bool]
	changePending      mapState[program.TransID, bool]
	changeReads        map[program.TransID][]*FeatureValue
	firingChange       program.TransID
	firingNotes        []RunNote
	changeRearmed      mapState[program.TransID, bool]
	changeWaits        []changeWait
	// held contains entry cascades paused at RTC boundaries.
	held []heldEntry
	// entering marks states entered during the captured entry unit.
	entering map[program.StateID]bool
	// enteringMachine reports whether the captured entry unit includes the machine.
	enteringMachine bool
	// activeAtEntry records states active before the captured entry unit.
	activeAtEntry map[program.StateID]bool
	pendingCall   *pendingCall
}

// captureJoinArrivals copies each join's ordered arrivals for a snapshot.
func captureJoinArrivals(arrived map[program.PseudoID][]program.TransID) map[program.PseudoID][]program.TransID {
	return cloneJoinArrivals(arrived)
}

// doActionCapture is one do action's progress: the behaviors it has still to run,
// the firing that entered its state, and the one paused under way, by identity,
// with its paused work by value.
type doActionCapture struct {
	act     *doAction
	pending []lower.StateBehavior
	firing  *firing
	run     *doRun
	body    *bodyCapture
	// entering and entryLeft are the do action's entry bookkeeping (doAction).
	entering  bool
	entryLeft int
}

// capture is the executor's state between steps; the paused work of its do
// behaviors is captured beside it (Snapshot.captureState).
func (e *StateExecutor) capture() stateCapture {
	c := stateCapture{
		exec: e, occurrence: e.occurrence, state: e.state, activeConfig: cloneConfiguration(e.activeConfig),
		nextEventID:        e.nextEventID,
		stateData:          captureMap(e.stateData),
		stateAttrs:         make(map[program.StateID]mapState[string, Value], len(e.stateAttrs)),
		stateCells:         captureBodyCells(e.stateCells),
		stateAttrCells:     make(map[program.StateID]bodyCellsCapture, len(e.stateAttrCells)),
		stateVisits:        slices.Clone(e.stateVisits),
		stateStack:         slices.Clone(e.stateStack),
		fired:              slices.Clone(e.fired),
		firedBase:          e.firedBase,
		breakpointHit:      e.breakpointHit,
		pausedAt:           e.pausedAt,
		completionDue:      e.completionDue,
		history:            make(map[program.StateID]historyRecord, len(e.history)),
		joinArrived:        captureJoinArrivals(e.joinArrived),
		lastDispatch:       cloneDispatch(e.lastDispatch),
		lastEventAt:        e.lastEventAt,
		machineExited:      e.machineExited,
		driven:             e.driven.state,
		under:              e.driven.under,
		inRun:              e.inRun,
		moved:              e.moved,
		released:           e.released,
		timerScheduled:     captureMap(e.timerScheduled),
		timeTriggerVerdict: captureMap(e.timeTriggerVerdict),
		changeFired:        captureMap(e.changeFired),
		changeObserved:     captureMap(e.changeObserved),
		changePending:      captureMap(e.changePending),
		changeReads:        maps.Clone(e.changeReads),
		firingChange:       e.firingChange,
		firingNotes:        slices.Clone(e.firingNotes),
		changeRearmed:      captureMap(e.changeRearmed),
		changeWaits:        slices.Clone(e.changeWaits),
		held:               cloneHeldEntries(e.held),
		entering:           maps.Clone(e.entering),
		enteringMachine:    e.enteringMachine,
		activeAtEntry:      maps.Clone(e.activeAtEntry),
		pendingCall:        e.pendingCall.clone(),
	}
	if e.eventQueue != nil {
		c.events = slices.Clone(e.eventQueue.events)
	}
	for node, attrs := range e.stateAttrs {
		c.stateAttrs[node] = captureMap(attrs)
	}
	for node, cells := range e.stateAttrCells {
		c.stateAttrCells[node] = captureBodyCells(cells)
	}
	for node, record := range e.history {
		c.history[node] = historyRecord{child: record.child, regions: maps.Clone(record.regions)}
	}
	for _, act := range e.doActions {
		c.doActions = append(c.doActions, doActionCapture{act: act, pending: slices.Clone(act.pending), firing: act.firing.snapshot(), run: act.run, entering: act.entering, entryLeft: act.entryLeft})
	}
	return c
}

func (c stateCapture) restore() {
	e := c.exec
	e.occurrence = c.occurrence
	e.state, e.activeConfig, e.nextEventID = c.state, cloneConfiguration(c.activeConfig), c.nextEventID
	if e.eventQueue != nil {
		e.eventQueue.events = slices.Clone(c.events)
	}
	e.stateData = c.stateData.restore()
	c.stateCells.restore()
	e.stateCells = c.stateCells.cells
	if e.stateAttrs != nil {
		clear(e.stateAttrs)
		for node, attrs := range c.stateAttrs {
			e.stateAttrs[node] = attrs.restore()
		}
	}
	e.stateAttrCells = make(map[program.StateID]*bodyCells, len(c.stateAttrCells))
	for node, cells := range c.stateAttrCells {
		cells.restore()
		e.stateAttrCells[node] = cells.cells
	}
	e.stateVisits, e.stateStack = slices.Clone(c.stateVisits), slices.Clone(c.stateStack)
	e.fired, e.firedBase = slices.Clone(c.fired), c.firedBase
	e.breakpointHit, e.pausedAt, e.completionDue = c.breakpointHit, c.pausedAt, c.completionDue
	e.joinArrived = cloneJoinArrivals(c.joinArrived)
	if e.history != nil {
		clear(e.history)
		for node, record := range c.history {
			e.history[node] = &historyRecord{child: record.child, regions: maps.Clone(record.regions)}
		}
	}
	e.lastDispatch, e.lastEventAt = cloneDispatch(c.lastDispatch), c.lastEventAt
	e.doActions = e.doActions[:0]
	for _, act := range c.doActions {
		act.act.pending, act.act.firing, act.act.run = slices.Clone(act.pending), act.firing.snapshot(), act.run
		act.act.entering, act.act.entryLeft = act.entering, act.entryLeft
		e.doActions = append(e.doActions, act.act)
		if act.body != nil {
			act.body.restore()
		}
	}
	e.machineExited, e.driven.state, e.driven.under, e.inRun, e.moved = c.machineExited, c.driven, c.under, c.inRun, c.moved
	e.released = c.released
	e.driven.stir(0)
	e.timerScheduled = c.timerScheduled.restore()
	e.timeTriggerVerdict = c.timeTriggerVerdict.restore()
	e.changeFired = c.changeFired.restore()
	e.changeObserved = c.changeObserved.restore()
	e.changePending = c.changePending.restore()
	e.changeReads = maps.Clone(c.changeReads)
	e.firingChange, e.firingNotes = c.firingChange, slices.Clone(c.firingNotes)
	e.changeRearmed = c.changeRearmed.restore()
	e.changeWaits = slices.Clone(c.changeWaits)
	e.held = cloneHeldEntries(c.held)
	clear(e.entering)
	for state, entering := range c.entering {
		e.entering[state] = entering
	}
	e.enteringMachine = c.enteringMachine
	e.activeAtEntry = maps.Clone(c.activeAtEntry)
	e.pendingCall = c.pendingCall.clone()
}

func cloneHeldEntries(entries []heldEntry) []heldEntry {
	if entries == nil {
		return nil
	}
	cloned := make([]heldEntry, len(entries))
	for i, entry := range entries {
		cloned[i] = heldEntry{
			owner:        entry.owner,
			regions:      slices.Clone(entry.regions),
			branches:     maps.Clone(entry.branches),
			chain:        slices.Clone(entry.chain),
			scopes:       slices.Clone(entry.scopes),
			machine:      entry.machine,
			firing:       entry.firing.snapshot(),
			routeEffects: cloneRouteEntryEffects(entry.routeEffects),
			awaits:       entry.awaits,
		}
	}
	return cloned
}

func cloneConfiguration(config *stateConfiguration) *stateConfiguration {
	if config == nil {
		return nil
	}
	return &stateConfiguration{
		simpleState:     config.simpleState,
		regionStates:    maps.Clone(config.regionStates),
		defaultComplete: maps.Clone(config.defaultComplete),
	}
}

func cloneDispatch(dispatch *Dispatch) *Dispatch {
	if dispatch == nil {
		return nil
	}
	cloned := *dispatch
	cloned.Resumed = slices.Clone(dispatch.Resumed)
	return &cloned
}

// moveMark is where a compound transition began, for a witness refused at one of its
// choices to undo the move whole; the do behaviors its exits abandon end once it is
// kept. Marks nest: a move within a move hands what it ends to the enclosing one.
type moveMark struct {
	exec             *StateExecutor
	outer            *moveMark
	commit, rollback func()
	run              *runState
	steps, elements  int64
	notes            []RunNote
	marks            orderMarks
	performers       []*Instance
	choices, draws   int
	trace            traceCapture
	ids              *idSequence
	nextID           int64
	state            executorCaptures
	ended            []*doRun
}

// markMove marks the executor and its context where a compound transition begins.
func (e *StateExecutor) markMove() *moveMark {
	ctx := e.ctx
	m := &moveMark{
		exec: e, outer: e.moving, run: ctx.run, steps: ctx.run.steps, elements: ctx.run.elements,
		notes: slices.Clone(ctx.run.notes), marks: ctx.run.marks.clone(), performers: slices.Clone(ctx.run.performers),
		choices: len(ctx.choices), draws: len(ctx.draws),
		trace: captureTrace(ctx.trace),
		ids:   ctx.ids, nextID: ctx.ids.next,
	}
	m.state.captureState(e)
	m.commit, m.rollback = ctx.beginJournal()
	e.moving = m
	return m
}

// keep lets the move stand and ends the do behaviors its exits abandoned.
func (m *moveMark) keep() {
	m.exec.moving = m.outer
	m.commit()
	if m.outer != nil {
		m.outer.ended = append(m.outer.ended, m.ended...)
		return
	}
	for _, run := range m.ended {
		run.end(m.exec.ctx)
	}
}

// undo brings the executor and its context back to the mark.
func (m *moveMark) undo() {
	e := m.exec
	e.moving = m.outer
	m.rollback()
	if e.ctx.ids == m.ids {
		m.ids.release(e.ctx, m.nextID)
	}
	m.run.steps, m.run.elements, m.run.notes = m.steps, m.elements, m.notes
	m.run.marks = m.marks.clone()
	m.run.steps, m.run.elements, m.run.notes, m.run.performers = m.steps, m.elements, m.notes, m.performers
	e.ctx.choices, e.ctx.draws = e.ctx.choices[:m.choices], e.ctx.draws[:m.draws]
	m.trace.restore(e.ctx.trace)
	m.state.restore(e.ctx)
}
