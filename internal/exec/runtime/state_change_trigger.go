package runtime

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// changeWait is one change condition the active configuration is waiting on: the
// state watching it, the trigger as written, and why it did not fire.
type changeWait struct {
	state   string
	trigger string
	reason  string
}

// String renders one wait for a report of a machine that cannot progress.
func (w changeWait) String() string {
	return fmt.Sprintf("%s: %s (%s)", w.state, w.trigger, w.reason)
}

// changePoll is one poll of the change conditions the active configuration
// watches: a transition's condition and guard are evaluated once per poll,
// however many active leaves the state watching it encloses.
type changePoll struct {
	condition   map[*lower.Transition]bool
	guard       map[*lower.Transition]bool
	blocked     map[*lower.Transition]bool
	unevaluable map[*lower.Transition]UnevaluableGuard
	observed    []*lower.Transition // in the order the poll read them
	waits       []changeWait
	waited      map[*lower.Transition]bool
}

// changeMark is a transition's change-trigger bookkeeping, with each entry's presence.
type changeMark struct {
	pending, hadPending, observed, hadObserved, fired, hadFired bool
}

func (e *StateExecutor) changeMarkOf(trans *lower.Transition) changeMark {
	var m changeMark
	m.pending, m.hadPending = e.changePending[e.transID(trans)]
	m.observed, m.hadObserved = e.changeObserved[e.transID(trans)]
	m.fired, m.hadFired = e.changeFired[e.transID(trans)]
	return m
}

func (e *StateExecutor) restoreChangeMark(trans *lower.Transition, m changeMark) {
	id := e.transID(trans)
	restore := func(values map[program.TransID]bool, value, present bool) {
		if present {
			values[id] = value
		} else {
			delete(values, id)
		}
	}
	restore(e.changePending, m.pending, m.hadPending)
	restore(e.changeObserved, m.observed, m.hadObserved)
	restore(e.changeFired, m.fired, m.hadFired)
}

// pollChangeEvents re-tests the ChangeEvent conditions the active configuration
// watches and takes the transitions they enable, reporting whether the rise was
// dispatched: taken, or consumed by transitions it enabled without firing any, as
// a signal nothing takes is. It walks outward from each active leaf, and selects
// and resolves conflicts exactly as an event dispatch does.
//
// A trigger fires on the condition rising: one that stays true does not take the
// same edge again, and only a condition observed false re-arms it.
func (e *StateExecutor) pollChangeEvents() (bool, error) {
	poll := newChangePoll()
	e.changeRearmed = make(map[program.TransID]bool)
	defer func() { e.changeRearmed = nil }()

	if err := e.observeChangeConditions(poll); err != nil {
		return false, err
	}
	if len(poll.condition) == 0 {
		e.changeWaits = nil
		return false, nil
	}

	occurrence := &Event{Type: eventChange, Payload: poll}
	selected, err := e.selectCandidates(func(state program.StateID) ([]int, []RunNote, error) {
		return e.risenChangeTransitions(state, poll, occurrence)
	})
	if err != nil {
		e.changeWaits = poll.waits
		return false, err
	}

	candidates, err := e.chooseTransitions(selected, occurrence)
	if err != nil {
		e.changeWaits = poll.waits
		return false, err
	}
	e.markDispatch()
	armed := func(candidate dispatchCandidate) (bool, error) { return e.passesGuard(candidate.chosen) }
	fired, err := e.dispatchInOrder(firingWherePrefix+"change", candidates, armed, func(candidate dispatchCandidate, trans *lower.Transition, notes []RunNote) (bool, error) {
		// An earlier candidate's effect may have blocked this guard since the poll
		// read it, and the fire path re-tests it: a transition that would not move
		// the machine must stay armed rather than latch as fired.
		pass, unvalued, err := e.guardHolds(trans)
		if err != nil {
			return false, fmt.Errorf("eval change guard: %w", err)
		}
		if !pass {
			poll.blocked[trans] = true
			poll.wait(trans, e.nameOfState(candidate.source), guardWaitReason(unvalued))
			return false, nil
		}
		// The edge is latched before it is taken: an effect that leaves the
		// condition true must not enable the same edge again, and the exit this
		// firing causes must not re-arm the edge that caused it. A join an earlier
		// candidate disarmed fires nothing, which is no move.
		e.changeFired[e.transID(trans)] = true
		e.firingChange = e.transID(trans)
		fired, err := e.firingOn(occurrence, func() (bool, error) {
			return e.fireFrom(candidate.source, trans, notes, candidate.route)
		})
		e.firingChange = 0
		if err != nil {
			return true, fmt.Errorf("fire transition out of %s: %w", e.nameOfState(candidate.source), err)
		}
		return fired, nil
	})
	e.moved = e.moved || fired
	if err != nil {
		return fired, err
	}
	consumed := e.consumeRise(poll)
	// A firing that ended the machine leaves nothing waiting on a condition.
	if e.state.Ended() {
		poll.waits = nil
	}
	e.changeWaits = poll.waits
	dispatched := fired || consumed
	e.moved = e.moved || dispatched
	e.pauseAtBreakpoint()
	return dispatched, nil
}

func newChangePoll() *changePoll {
	return &changePoll{
		condition:   make(map[*lower.Transition]bool),
		guard:       make(map[*lower.Transition]bool),
		blocked:     make(map[*lower.Transition]bool),
		unevaluable: make(map[*lower.Transition]UnevaluableGuard),
		waited:      make(map[*lower.Transition]bool),
	}
}

// risenChanges polls the change conditions under a probe, keeping the latches,
// and reports every transition whose rise would now dispatch, or fail (nil).
func (e *StateExecutor) risenChanges() ([]*lower.Transition, bool, error) {
	defer e.ctx.beginProbe()()
	fired := maps.Clone(e.changeFired)
	defer func() { e.changeFired = fired }()
	observed, pending, reads := maps.Clone(e.changeObserved), maps.Clone(e.changePending), maps.Clone(e.changeReads)
	defer func() {
		e.changeObserved, e.changePending, e.changeReads = observed, pending, reads
	}()
	poll := newChangePoll()
	e.changeRearmed = make(map[program.TransID]bool)
	defer func() { e.changeRearmed = nil }()
	if err := e.observeChangeConditions(poll); err != nil {
		return nil, true, err
	}
	var risen []*lower.Transition
	for _, trans := range poll.observed {
		if e.riseEnables(poll, trans) {
			risen = append(risen, trans)
		}
	}
	return risen, len(risen) > 0, nil
}

// risenChange polls the change conditions under a probe, keeping the latches,
// and reports the first transition whose rise would now dispatch, or fail (nil).
func (e *StateExecutor) risenChange() (*lower.Transition, bool, error) {
	risen, ok, err := e.risenChanges()
	if err != nil {
		return nil, ok, err
	}
	if !ok {
		return nil, false, nil
	}
	if len(risen) == 0 {
		return nil, true, nil
	}
	return risen[0], true, nil
}

// riseEnables reports whether the poll's rise is an occurrence for trans, one a
// poll consumes: its condition observed risen with its guard passing and not
// blocked since, and its watch not re-armed by a state entry during the poll,
// which belongs to an activation later than the observation.
func (e *StateExecutor) riseEnables(poll *changePoll, trans *lower.Transition) bool {
	return poll.condition[trans] && poll.guard[trans] && !poll.blocked[trans] && !e.changeRearmed[e.transID(trans)]
}

// consumeRise latches every transition the rise enabled, not only the ones taken,
// reporting whether any was: one rise is one occurrence, so a transition that lost
// conflict resolution, or into a join the rise did not fire whole, waits for the
// next rise instead of firing on the next poll.
func (e *StateExecutor) consumeRise(poll *changePoll) bool {
	consumed := false
	for trans := range poll.condition {
		if e.riseEnables(poll, trans) {
			e.changeFired[e.transID(trans)] = true
			consumed = true
		}
	}
	return consumed
}

// observeChangeConditions evaluates, once each, the change conditions of the
// transitions out of the active configuration. A false one re-arms its
// transition and is recorded as a wait.
func (e *StateExecutor) observeChangeConditions(poll *changePoll) error {
	for _, leaf := range e.activeLeaves() {
		for _, source := range e.getParentChain(leaf) {
			transitions := e.transitionsFrom(program.StateVertex(source))
			decided := false
			for i, trans := range transitions {
				changeEvent, ok := trans.Trigger.(*ast.ChangeEvent)
				if !ok {
					continue
				}
				if _, seen := poll.condition[trans]; seen {
					continue
				}
				holds, unvalued, err := e.changeConditionHolds(changeEvent, trans)
				if err != nil {
					return fmt.Errorf("state %s: %w", e.nameOfState(source), err)
				}
				pending := e.changePending[e.transID(trans)]
				delete(e.changePending, e.transID(trans))
				poll.condition[trans] = holds || pending
				poll.observed = append(poll.observed, trans)
				e.changeObserved[e.transID(trans)] = holds
				if !holds {
					delete(e.changeFired, e.transID(trans))
				}
				if !poll.condition[trans] {
					if unvalued != nil {
						poll.wait(trans, e.nameOfState(source), "condition has no result yet: "+unvalued.Error())
					} else {
						poll.wait(trans, e.nameOfState(source), "condition is false")
					}
					continue
				}
				if e.changeFired[e.transID(trans)] {
					poll.wait(trans, e.nameOfState(source), "condition has not changed since it fired")
					continue
				}
				// The guard is read once per poll, alongside the condition, so which
				// transitions this rise enables does not depend on selection order.
				var guardUnvalued error
				if decided {
					var unevaluable *UnevaluableGuard
					var err error
					if poll.guard[trans], unevaluable, err = e.probeChangeGuard(poll, source, transitions, i); err != nil {
						return err
					}
					if unevaluable != nil {
						poll.unevaluable[trans] = *unevaluable
					}
				} else if poll.guard[trans], guardUnvalued, err = e.guardHolds(trans); err != nil {
					return fmt.Errorf("state %s: eval change guard: %w", e.nameOfState(source), err)
				}
				if poll.guard[trans] {
					decided = true
				} else if _, unevaluable := poll.unevaluable[trans]; !unevaluable {
					poll.blocked[trans] = true
					poll.wait(trans, e.nameOfState(source), guardWaitReason(guardUnvalued))
				}
			}
		}
	}
	return nil
}

// probeChangeGuard reads the guard of the transition at position i out of state
// once an earlier one is enabled, as a probe the context undoes whole. One that
// cannot be evaluated is not enabled, consumes nothing and is noted on the poll.
func (e *StateExecutor) probeChangeGuard(poll *changePoll, state program.StateID, transitions []*lower.Transition, i int) (bool, *UnevaluableGuard, error) {
	var pass bool
	var err error
	transition := transitions[i]
	e.preview(func() { pass, err = e.passesGuard(transition) })
	if err != nil {
		if errors.Is(err, errOrderDependentPreview) || errors.Is(err, errOrderDependentGuardEffect) {
			return false, nil, err
		}
		note := e.unevaluableTransition(state, transitions, i, fmt.Errorf("eval change guard: %w", err))
		poll.wait(transitions[i], e.nameOfState(state), "guard is not evaluable")
		return false, &note, nil
	}
	return pass, nil, nil
}

// changeConditionHolds evaluates one change condition in the scope the transition was
// written in; a read of an unvalued feature gives it no result, so it has not become true.
func (e *StateExecutor) changeConditionHolds(changeEvent *ast.ChangeEvent, trans *lower.Transition) (holds bool, unvalued, err error) {
	if e.changeEvaluating {
		return false, nil, fmt.Errorf("change condition evaluation is reentrant")
	}
	e.changeEvaluating = true
	defer func() { e.changeEvaluating = false }()
	endRead := e.ctx.beginChangeRead()
	holds, err = e.ctx.guardUnderStatementOrders(changeEvent.Condition, e.ctx.enclosingExecutorStep(), trans.Scope, func() (bool, error) {
		condVal, err := e.evalStepOf(trans.SourceRef.State(), trans.TriggerExprID, trans.Scope)
		if err != nil {
			return false, fmt.Errorf("eval change condition: %w", err)
		}
		if condVal.Kind != ValConst || condVal.Const.Kind != semantics.ValBool {
			return false, fmt.Errorf("change condition must be boolean, got %v", condVal.Kind)
		}
		return condVal.Const.Bool, nil
	})
	reads := endRead()
	if readsNoValue(err) {
		holds, unvalued, err = false, err, nil
	}
	if err != nil {
		return false, nil, err
	}
	// The reads are kept for a condition with no result too: the write that
	// gives the feature its value is the one that must re-poll it.
	e.changeReads[e.transID(trans)] = reads
	return holds, unvalued, nil
}

// guardWaitReason is why a change transition whose guard did not hold waits:
// the guard is false, or has no result yet for the unvalued read it made.
func guardWaitReason(unvalued error) string {
	if unvalued != nil {
		return "guard has no result yet: " + unvalued.Error()
	}
	return "guard is false"
}

// readsNoValue reports whether err is a read of a feature that carries no value,
// whichever way the read found it empty.
func readsNoValue(err error) bool {
	var noValue *NoValueError
	return errors.As(err, &noValue) || IsUninitializedFeatureValue(err)
}

func (e *StateExecutor) observeFeatureWrite(fv *FeatureValue) {
	if fv == nil || e.ctx.probes > 0 {
		return
	}
	if e.mirrorOccurrenceWrite(fv) {
		e.observeStateDataWrite()
		return
	}
	if !e.hasChangeTriggers || e.changeEvaluating {
		return
	}
	e.observeChangedValue(func(reads []*FeatureValue) bool {
		return reads == nil || slices.Contains(reads, fv)
	})
}

func (e *StateExecutor) observeStateDataWrite() {
	if !e.hasChangeTriggers || e.ctx.probes > 0 || e.changeEvaluating {
		return
	}
	e.observeChangedValue(func([]*FeatureValue) bool { return true })
}

func (e *StateExecutor) observeChangedValue(relevant func([]*FeatureValue) bool) {
	seen := make(map[*lower.Transition]bool)
	observe := func(source program.StateID, previouslyWatched bool) {
		for _, trans := range e.transitionsFrom(program.StateVertex(source)) {
			changeEvent, ok := trans.Trigger.(*ast.ChangeEvent)
			if !ok || seen[trans] {
				continue
			}
			seen[trans] = true
			if previouslyWatched {
				if _, watched := e.changeObserved[e.transID(trans)]; !watched {
					continue
				}
			}
			if !relevant(e.changeReads[e.transID(trans)]) {
				continue
			}
			var holds bool
			var err error
			e.preview(func() { holds, _, err = e.changeConditionHolds(changeEvent, trans) })
			if err != nil {
				continue
			}
			prior := e.changeMarkOf(trans)
			observed := e.changeObserved[e.transID(trans)]
			if !holds {
				e.changeObserved[e.transID(trans)] = false
				delete(e.changeFired, e.transID(trans))
			} else {
				if !observed && !e.changeFired[e.transID(trans)] {
					e.changePending[e.transID(trans)] = true
				}
				e.changeObserved[e.transID(trans)] = true
			}
			if e.changeMarkOf(trans) != prior {
				e.ctx.noteProbeUndo(func() { e.restoreChangeMark(trans, prior) })
			}
		}
	}
	for _, leaf := range e.activeLeaves() {
		for _, source := range e.getParentChain(leaf) {
			observe(source, false)
		}
	}
	// A transition effect runs after the source exits but before the target
	// enters. Enclosing states remain active throughout that interval.
	observe(e.machine(), true)
	for _, source := range e.graph.StateIDs() {
		observe(source, true)
	}
}

// risenChangeTransitions returns the positions of the state's change-triggered
// transitions whose condition has risen, whose guard holds and whose route has a
// static way through, several enabled at once being a choice point.
func (e *StateExecutor) risenChangeTransitions(state program.StateID, poll *changePoll, occurrence *Event) ([]int, []RunNote, error) {
	var enabled []int
	var notes []RunNote
	transitions := e.transitionsFrom(program.StateVertex(state))
	for i, trans := range transitions {
		if _, ok := trans.Trigger.(*ast.ChangeEvent); !ok {
			continue
		}
		if poll.condition[trans] && !e.changeFired[e.transID(trans)] && poll.guard[trans] {
			available, err := e.routeAvailable(trans, occurrence)
			if err != nil {
				return nil, nil, err
			}
			if available {
				enabled = append(enabled, i)
			}
		}
		if unevaluable, ok := poll.unevaluable[trans]; ok {
			notes = append(notes, unevaluable)
		}
	}
	if len(enabled) == 0 {
		return nil, nil, nil
	}
	return enabled, notes, nil
}

// wait records, once per transition, a change condition the configuration is
// waiting on.
func (p *changePoll) wait(trans *lower.Transition, state, reason string) {
	if p.waited[trans] {
		return
	}
	p.waited[trans] = true
	p.waits = append(p.waits, changeWait{state: state, trigger: triggerDescription(trans.Trigger), reason: reason})
}

// PollChangeEvents re-tests the change conditions the active configuration
// watches and takes the transitions they enable, reporting whether a rise was
// dispatched: the step RunToCompletion takes, for a driver that steps the machine.
func (e *StateExecutor) PollChangeEvents() (dispatched bool, err error) {
	defer e.ctx.beginExecutorRun(&e.driven)()
	defer e.completedWhole(&err)

	if e.heldReady() {
		return false, nil
	}
	return e.pollChangeEvents()
}

// describeChangeWaits describes the change conditions the active configuration was
// waiting on as of the last poll, and nothing when it watches none.
func (e *StateExecutor) describeChangeWaits() []string {
	waits := make([]string, 0, len(e.changeWaits))
	for _, wait := range e.changeWaits {
		waits = append(waits, wait.String())
	}
	return waits
}

// WatchesChangeCondition reports whether the active configuration watches a
// change condition, which data written outside the machine can make true.
func (e *StateExecutor) WatchesChangeCondition() bool {
	for _, leaf := range e.activeLeaves() {
		for _, source := range e.getParentChain(leaf) {
			for _, trans := range e.transitionsFrom(program.StateVertex(source)) {
				if _, ok := trans.Trigger.(*ast.ChangeEvent); ok {
					return true
				}
			}
		}
	}
	return false
}

// canStillProgress reports whether a step is left to take. A suspended machine's
// do activities are registered but exhausted, so what is left there is a queued
// event, a signal in flight or a do action still to run.
func (e *StateExecutor) canStillProgress() bool {
	if e.state != StateSuspended {
		return e.HasPendingWork()
	}
	return e.completionDue || e.eventQueue.Len() > 0 || e.hasPendingSignal() || e.HasPendingDoWork()
}

// SuspendReason says why a machine that cannot progress cannot: the change
// conditions it waits on, or that nothing is left that could fire.
func (e *StateExecutor) SuspendReason() string {
	if e.state.Ended() || e.canStillProgress() {
		return ""
	}
	reason := "quiesced: nothing left can fire (no queued event, signal in flight, running do behavior or watched change condition)"
	if waits := e.describeChangeWaits(); len(waits) > 0 {
		reason = "waiting on change condition: " + strings.Join(waits, "; ")
	}
	if due, waiting := e.NextWait(); waiting {
		reason = fmt.Sprintf("waiting on the clock: the next timer is due at t=%s (advance the clock to reach it)", semantics.FormatReal(due))
	}
	return reason
}
