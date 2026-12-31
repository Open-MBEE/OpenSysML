package runtime

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// An invocation under check or replay moves one executor one unit at a time. The
// due order is drawn before every move among the executors with one, so the moves
// of executors due at one instant interleave as the library leaves them free to.
// Between moves the run settles: actions park their tokens, and the clock moves
// to the earliest wait within the horizon once nothing is left at the instant.

// invocationRun is an invocation driven move by move. Its executors share one
// run: one scheduler draws every choice, and one executor completing ends nothing.
type invocationRun struct {
	ctx   *Context
	inv   *Invocation
	state *runState
	// turn is the executor holding the turn: its last move left it a next one no
	// other executor's move at the instant may depend on, so its moves alone are enabled.
	turn checkedExecutor
}

// beginInvocation starts all executors in one shared run, keeping its startup
// draws even if the starter fails without returning an invocation.
func beginInvocation(ctx *Context, start Starter) (*invocationRun, error) {
	r := &invocationRun{ctx: ctx}
	defer r.enter()()
	inv, err := start(ctx)
	if err != nil {
		return r, err
	}
	// A behavior the object's creation already ran to its failure is attached
	// ended: the failure is the start's, not a state to search.
	if err := inv.startFailure(ctx); err != nil {
		inv.Release()
		return r, err
	}
	r.inv = inv
	return r, nil
}

// enter brackets one call into the invocation's run, begun at the first.
func (r *invocationRun) enter() func() {
	if r.state == nil {
		r.state = r.ctx.newRunState()
	}
	return r.ctx.enterRun(r.state)
}

// checking is the run's resolution under the `check` policy, nil under another.
func (r *invocationRun) checking() *checkRun {
	defer r.enter()()
	return r.ctx.scheduling().check
}

// enabledMoves lists the moves of the state: the turn holder's while it has one
// and another executor has one too, else every executor's in executor order, the
// turn given up.
func (r *invocationRun) enabledMoves() []enabledMove {
	defer r.enter()()
	var all, held []enabledMove
	for _, exec := range r.inv.executors() {
		moves := r.withinHorizon(exec, exec.enabledMoves())
		if exec == r.turn {
			held = moves
		}
		all = append(all, moves...)
	}
	if len(held) == 0 || len(held) == len(all) {
		r.turn = nil
		return all
	}
	return held
}

// withinHorizon keeps of a started machine's moves those of its initial
// transition, when the horizon stops it there.
func (r *invocationRun) withinHorizon(exec checkedExecutor, moves []enabledMove) []enabledMove {
	state, ok := exec.(*StateExecutor)
	if !r.inv.Horizon.initial || !ok || !slices.Contains(r.inv.States, state) {
		return moves
	}
	return slices.DeleteFunc(moves, func(m enabledMove) bool { return m.Kind != moveEntry })
}

// owners lists the executors with a move among moves, in executor order.
func owners(moves []enabledMove) []checkedExecutor {
	var execs []checkedExecutor
	for _, m := range moves {
		if !slices.Contains(execs, m.Owner) {
			execs = append(execs, m.Owner)
		}
	}
	return execs
}

// drawOwner resolves which of the executors with a move makes the next one: the
// only one where there is one, else the policy's pick, noted as a due-order choice.
func (r *invocationRun) drawOwner(execs []checkedExecutor) (int, error) {
	if len(execs) < 2 {
		return 0, nil
	}
	choice := ChoicePoint{
		Kind:         ChoiceDueOrder,
		Where:        "t=" + semantics.FormatReal(r.ctx.clock.now),
		Alternatives: executorLabels(execs),
	}
	futures := r.ctx.futureFootprints()
	// Classify this choice from its current state, not the senders left by
	// a previous contention probe or a restored search branch.
	futures.gate()
	fps := make([]lower.Footprint, len(execs))
	for i, exec := range execs {
		fps[i] = futures.executorFuture(exec)
	}
	choice.alike = r.ctx.heldAlike
	holder := r.ctx.slotHolders()
	classifyChoice(r.ctx.choiceSerials, &choice, fps, func(i, j int) lower.Relation { return r.ctx.relationBy(execs[i], execs[j], holder) })
	scheduling := r.ctx.scheduling()
	pick := scheduling.choose(choice, nil)
	if err := scheduling.refusal(); err != nil {
		return 0, err
	}
	choice.Taken = pick
	r.ctx.noteChoice(choice)
	return pick, nil
}

// stabilize settles the run to a state to move from: one with a move enabled, or
// a terminal one. Actions with nothing to do park their tokens; nothing left at
// the instant moves the clock to the earliest wait within the horizon; nothing
// left at all is terminal, or a deadlock when an action stands incomplete.
func (r *invocationRun) stabilize() error {
	_, err := r.settle()
	return err
}

// settle distinguishes a deadlocked stable state from errors raised while parking work.
func (r *invocationRun) settle() (deadlocked bool, err error) {
	for {
		if len(r.enabledMoves()) > 0 {
			return false, nil
		}
		if err := r.park(); err != nil {
			return false, err
		}
		if len(r.enabledMoves()) > 0 {
			return false, nil
		}
		if !r.advanceClock() {
			err := r.deadlock()
			return err != nil, err
		}
	}
}

// park steps every running action with no move so its tokens park: at their
// accepts, or on the clock. Under check the step is scripted to select none. An
// action whose tokens all stand parked is left as it is: its step is the clock's to
// retry.
func (r *invocationRun) park() error {
	defer r.enter()()
	for _, exec := range r.inv.executors() {
		action, isAction := exec.(*ActionExecutor)
		if !isAction || (action.state != StateRunning && action.state != StateWaiting) || action.allTokensParked() {
			continue
		}
		if check := r.ctx.scheduling().check; check != nil {
			check.script.set(action, 0, -1, nil)
			check.begin()
		}
		if err := action.stepOne(); err != nil {
			return err
		}
	}
	return nil
}

// advanceClock moves the clock to the earliest wait ahead within the horizon,
// else to the horizon itself as an Advance ends there; false once at neither.
func (r *invocationRun) advanceClock() bool {
	next, ok := r.ctx.clock.NextDue()
	if !ok || !r.inv.Horizon.reaches(next) {
		next, ok = r.inv.Horizon.Bound()
	}
	if !ok || next <= r.ctx.clock.now {
		return false
	}
	r.ctx.setClock(next)
	r.turn = nil
	return true
}

// terminal reports whether the settled state is one the run ends in: no move,
// nothing due within the horizon, and every started action complete — a machine
// resting in a configuration nothing wakes it from is final, and so is an
// executor waiting on the clock past the horizon.
func (r *invocationRun) terminal() bool {
	return len(r.enabledMoves()) == 0 && r.deadlock() == nil
}

// deadlock is the error of the settled state with nothing left: nil where it is
// terminal, else the first incomplete executor's deadlock.
func (r *invocationRun) deadlock() error {
	for _, exec := range r.inv.executors() {
		if r.waitsPastHorizon(exec) {
			continue
		}
		if err := exec.incomplete(); err != nil {
			return err
		}
	}
	return nil
}

// waitsPastHorizon reports whether the executor has a wait on the clock the
// horizon keeps the run from reaching.
func (r *invocationRun) waitsPastHorizon(exec checkedExecutor) bool {
	for _, w := range exec.clockWaits() {
		if !r.inv.Horizon.reaches(w.Due) {
			return true
		}
	}
	return false
}

// makeMove makes the move under the `check` policy as one atomic unit: the owner
// drawn as the due order among the executors with a move,
// the token and picks scripted. It reports the choice points the move drew past its picks.
func (r *invocationRun) makeMove(m enabledMove) ([]ChoicePoint, error) {
	defer r.enter()()
	check := r.ctx.scheduling().check
	if check == nil {
		return nil, &checkMoveError{Move: m.String(), Faced: "the run is not under the check policy"}
	}
	execs := owners(r.enabledMoves())
	due := slices.Index(execs, m.Owner)
	if due < 0 {
		return nil, &checkMoveError{Move: m.String(), Faced: "the executor has no move"}
	}
	check.script.set(m.Owner, m.Token, due, m.Picks)
	check.begin()
	defer check.script.settle()
	err := r.step(execs)
	return check.drawn, err
}

// step moves one executor one unit, drawn by the policy among those with a move,
// and leaves it the turn where the clock would: while no rival contends its next move.
func (r *invocationRun) step(execs []checkedExecutor) error {
	defer r.enter()()
	pick, err := r.drawOwner(execs)
	if err != nil {
		return err
	}
	owner := execs[pick]
	r.turn = nil
	if err := owner.stepOne(); err != nil {
		return err
	}
	if err := r.ctx.attachedViolation(r.inv.asserting()...); err != nil {
		return err
	}
	if owner.dueWork() && !r.ctx.contended(owner) {
		r.turn = owner
	}
	return nil
}
