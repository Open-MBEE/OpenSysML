package runtime

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// An action node owning a flow runs it as subperformances (`subactions :> subperformances`):
// a token moves into the node's performance, and the node completes when its last token retires.

// graphOf returns the flow a performance runs.
func (e *ActionExecutor) graphOf(frame *actionFrame) *lower.ActionGraph {
	return frame.graph
}

// tokenGraph returns the flow the token at this index is running in.
func (e *ActionExecutor) tokenGraph(tokenIdx int) *lower.ActionGraph {
	return e.graphOf(e.tokens[tokenIdx].frame)
}

// subflowOf returns the flow a node owns, and whether it owns one.
func (e *performances) subflowOf(graph *lower.ActionGraph, node ast.Node) (*lower.Subflow, bool) {
	sub := graph.SubflowOf(nodeID(graph, node))
	return sub, sub != nil
}

// unfoldSubflow returns the flow a node's performance runs; a deferred typed
// body is lowered and validated here, as eager ones were at initialize().
func unfoldSubflow(sub *lower.Subflow, node ast.Node) (*lower.ActionGraph, error) {
	if sub.Deferred == nil {
		return sub.Graph, nil
	}
	graph, err := sub.Unfold()
	if err != nil {
		return nil, fmt.Errorf("%w: action node %s: %w", errInvalidActionFlow, ActionNodeName(node), err)
	}
	if err := lower.FlowStartError(graph); err != nil {
		return nil, fmt.Errorf("%w: no initial node found in action node %s: %w",
			errInvalidActionFlow, ActionNodeName(node), err)
	}
	if err := validateSubflows(graph); err != nil {
		return nil, err
	}
	if err := checkNodeResultParameters(graph); err != nil {
		return nil, err
	}
	return graph, nil
}

// enterSubflow moves a token into the flow its node owns, run by the node's performance,
// to the first node it starts at, a token of its own standing at each other; a flow
// with nothing to start completes the node at once. The flow was validated at
// initialize(), so an unbuildable one is an error here.
func (e *ActionExecutor) enterSubflow(tokenIdx int, perf *actionFrame) error {
	token := &e.tokens[tokenIdx]
	node := token.Node()
	if perf.graph != nil && perf.graph.Invalid != nil {
		return fmt.Errorf("%w: action node %s: %w",
			errInvalidActionFlow, ActionNodeName(node), perf.graph.Invalid)
	}
	if perf.graph == nil {
		return fmt.Errorf("%w: action node %s owns a flow that cannot be built",
			errInvalidActionFlow, ActionNodeName(node))
	}
	if err := lower.FlowStartError(perf.graph); err != nil {
		return fmt.Errorf("%w: no initial node found in action node %s: %w",
			errInvalidActionFlow, ActionNodeName(node), err)
	}
	starts := perf.graph.StartIDs()
	token.frame = perf
	token.Via = lower.ActionEdge{}
	token.moved = e.sweep
	perf.repetition = token.repetition
	perf.repetitionGroup = token.repetitionGroup
	token.repetition = 0
	token.repetitionGroup = 0
	if tr := e.trace(); tr != nil {
		tr.recordActionNodeEnter(ActionNodeName(node))
	}
	perf.live = len(starts)
	if len(starts) == 0 {
		return e.leaveSubflow(tokenIdx)
	}
	token.Location = NodeRef{Graph: perf.graph, ID: starts[0]}
	e.recordTokenAt(token, nil)
	e.seedTokens(perf, starts[1:], e.sweep)
	return nil
}

// seedTokens puts a token of frame's flow at each of starts, the nodes a
// performance of it starts at concurrently (lower.StartFlow).
func (e *ActionExecutor) seedTokens(frame *actionFrame, starts []program.NodeID, moved uint64) {
	for _, start := range starts {
		e.tokens = append(e.tokens, Token{ID: e.nextTokenID, Location: NodeRef{Graph: frame.graph, ID: start}, frame: frame, moved: moved})
		e.nextTokenID++
		e.recordTokenAt(&e.tokens[len(e.tokens)-1], nil)
	}
}

// subflowFrame is a flow a body statement runs (runSubflow) where the body paused:
// the tokens of the flow stay on their executor, their own paused work with them.
type subflowFrame struct {
	exec     *ActionExecutor
	perf     *actionFrame
	name     string
	progress dueProgress
}

// abandon ends the paused work of the flow's tokens; the flow itself ends with the body.
func (f *subflowFrame) abandon(ctx *Context) {
	for i := range f.exec.tokens {
		if token := &f.exec.tokens[i]; token.body != nil && token.inFlowOf(f.perf) {
			token.body.end(ctx)
			token.body = nil
		}
	}
}

func (f *subflowFrame) clone() bodyFrame {
	c := *f
	c.progress.dropped = slices.Clone(f.progress.dropped)
	c.progress.settled = maps.Clone(f.progress.settled)
	return &c
}

// runSubflow performs the flow perf owns to completion where a body statement,
// not a token of the enclosing flow, performs its node: the tokens of that flow
// alone are stepped until its last one retires, pausing where a breakpoint is
// met as RunToCompletion does. A body around the run can pause for a message,
// while an unowned run with a token parked at an accept is a deadlock;
// one parked on the clock pauses the body until the clock is advanced to its
// instant; a run with no body to pause (a case body's) advances the clock itself.
func (e *ActionExecutor) runSubflow(perf *actionFrame) error {
	f, resumed, err := popFrame[*subflowFrame](e.ctx)
	if err != nil {
		return err
	}
	if !resumed {
		if f, err = e.enterBodyFlow(perf); err != nil {
			return err
		}
	}
	err = e.driveSubflow(f)
	if err != nil && !terminates(err, perf) {
		return e.ctx.pausing(f, err)
	}
	if err != nil {
		// A terminate of the flow's own performance drops what still runs in it; the
		// unwinding goes on to the statement performing the node, which completes it.
		e.dropTokensIn(perf, 0)
		perf.live = 0
	}
	if tr := e.trace(); tr != nil {
		tr.recordActionNodeExit(f.name)
	}
	return err
}

// enterBodyFlow starts the flow perf owns for a body statement performing its
// node, with a token at each node it starts at.
func (e *ActionExecutor) enterBodyFlow(perf *actionFrame) (*subflowFrame, error) {
	node := perf.decl()
	if perf.graph != nil && perf.graph.Invalid != nil {
		return nil, fmt.Errorf("%w: %s: %w",
			errInvalidActionFlow, perf.describe(), perf.graph.Invalid)
	}
	if err := checkNodeResultParameters(perf.graph); err != nil {
		return nil, fmt.Errorf("%s: %w", perf.describe(), err)
	}
	if perf.graph == nil {
		return nil, fmt.Errorf("%w: %s owns a flow that cannot be built",
			errInvalidActionFlow, perf.describe())
	}
	if err := lower.FlowStartError(perf.graph); err != nil {
		return nil, fmt.Errorf("%w: no node starts the flow %s owns: %w",
			errInvalidActionFlow, perf.describe(), err)
	}
	starts := perf.graph.StartIDs()
	perf.inBody = true
	perf.live = len(starts)
	e.seedTokens(perf, starts, 0)
	// The root performance, a case body's own flow, has no node and is traced by name.
	name := ActionNodeName(node)
	if name == "" {
		name = perf.describe()
	}
	if tr := e.trace(); tr != nil {
		tr.recordActionNodeEnter(name)
	}
	return &subflowFrame{exec: e, perf: perf, name: name}, nil
}

// driveSubflow steps the flow's tokens until its last one retires, pausing the
// body where a breakpoint is met or the flow waits; a body run one statement at
// a time yields once a node is performed, before the next node to perform.
func (e *ActionExecutor) driveSubflow(f *subflowFrame) error {
	perf := f.perf
	for perf.live > 0 {
		if stop, hit := e.breakpointHit(); hit {
			if err := e.ctx.pauseBody(bodyPause{breakpoint: stop}); err != nil {
				return err
			}
		}
		if err := e.chargeActionStep(); err != nil {
			return err
		}
		moved, performed, err := e.stepSubflow(perf)
		if err != nil {
			return err
		}
		// A flow a body drives outside any step of the executor's own counts its sweeps itself.
		if moved && e.sweep == 0 && !e.ctx.stepsTokens() {
			e.stepCount++
		}
		// A step of a token's own work stopped at a breakpoint stops the body too.
		if e.state == StateSuspended {
			e.state = StateRunning
			if err := e.ctx.pauseBody(bodyPause{breakpoint: e.pausedAt}); err != nil {
				return err
			}
		}
		if performed {
			e.ctx.bodyPerformed()
		}
		if moved {
			if err := e.ctx.switchStrand(); err != nil {
				return err
			}
			switch {
			case e.ctx.stepsTokens():
				// A run one move at a time pauses before its next, its machine going on meanwhile.
				if e.canAct(perf) {
					if err := e.ctx.tokenStepBody(perf.graph); err != nil {
						return err
					}
				}
			case e.nextStepPerforms(perf):
				if err := e.ctx.yieldBody(); err != nil {
					return err
				}
			}
			continue
		}
		if e.waitsOnClock(perf) && !e.hasDueTimeWait(perf) && !e.hasDuePausedWork(perf) {
			if err := e.ctx.pauseForClock(bodyWait{exec: e, perf: perf}); err != nil {
				return err
			}
			if err := e.ctx.driveClock(e.describeWaits(perf)); err != nil {
				return err
			}
			moved, err := e.awaitClock(perf, &f.progress)
			if err != nil {
				return err
			}
			if moved {
				continue
			}
		} else if len(e.waitingTokens(perf)) > 0 && !e.canProceed(perf) {
			if err := e.ctx.pauseForMessage(bodyWait{exec: e, perf: perf}); err != nil {
				return err
			}
		}
		if len(e.waitingTokens(perf)) > 0 {
			return e.deadlockError(perf)
		}
		return fmt.Errorf("%w: %d token(s) stuck in %s, no progress made",
			ErrActionDeadlock, len(e.tokensIn(perf)), perf.describe())
	}
	return nil
}

// stepSubflow steps every token of perf's flow once — one token, drawn among those
// able to act, where a step is one move — and reports whether any moved, which a
// retired, forked or relocated token did, and whether one performed its node.
func (e *ActionExecutor) stepSubflow(perf *actionFrame) (moved, performed bool, err error) {
	before := e.subflowLocations(perf)
	performing := e.performingTokens(perf)
	if !e.ctx.stepsTokens() {
		pauses := e.pauses
		if err := e.stepSubflowSweep(perf); err != nil {
			return false, false, err
		}
		moved, performed, err := e.subflowMoved(perf, before, performing)
		if e.yieldedIn(perf, pauses) {
			moved, performed = true, true
		}
		return moved, performed, err
	}
	// A token moving on a loop may stand where it stood, so the move itself counts.
	acted, performed, err := e.stepSubflowMove(perf)
	if err != nil {
		return false, false, err
	}
	moved, performedNode, err := e.subflowMoved(perf, before, performing)
	return moved || acted, performed || performedNode, err
}

// stepSubflowSweep steps every token of perf's flow once, in the order the run's
// scheduling policy has it try them.
func (e *ActionExecutor) stepSubflowSweep(perf *actionFrame) (err error) {
	defer e.beginSweep()()
	order := e.beginStepOrder()
	endWrites := e.beginStepWrites(e.stepCount + 1)
	eligible := func(t Token) bool { return t.inFlowOf(perf) && !t.drivenUnder(perf) }
	if e.ctx.scheduling().oneMove() {
		// Paused work that would only pause again is no alternative to pick.
		eligible = func(t Token) bool {
			return t.inFlowOf(perf) && !t.drivenUnder(perf) && (t.body == nil || t.resumable())
		}
	}
	candidates := e.stepCandidates(&order, eligible, perf)
	schedule := e.scheduleSubflowStep(perf, candidates)
	for id, ok := schedule.Next(); ok; id, ok = schedule.Next() {
		i := e.tokenIndex(id)
		if i < 0 || e.moving(e.tokens[i]) || !e.tokens[i].inFlowOf(perf) {
			schedule.Acted(id, false)
			continue
		}
		var did bool
		did, err = e.stepTokenNoting(i, &order)
		schedule.Acted(id, did)
		if err == nil && did {
			err = e.movedViolation()
		}
		if err != nil {
			break
		}
	}
	endWrites()
	e.noteTokenOrder(e.stepCount+1, order, schedule)
	if refused := e.ctx.scheduling().refusal(); refused != nil {
		err = refused
	}
	return err
}

// An unordered case body keeps declaration order under the fixed schedules.
func (e *ActionExecutor) scheduleSubflowStep(perf *actionFrame, candidates stepTokens) *tokenSchedule {
	scheduler := e.ctx.scheduling()
	if perf.graph != nil && perf.graph.UnstatedCaseFlow && scheduler.oneMove() {
		candidates.stepped = true
	}
	if perf.graph != nil && perf.graph.UnstatedCaseFlow && scheduler.policy.kind == scheduleReverse {
		return &tokenSchedule{order: candidates.ids}
	}
	return scheduler.scheduleStep(candidates)
}

// stepSubflowMove is the step of a flow run one token move at a time: its silent
// moves settle, without a draw, around one move drawn among the tokens able to act;
// it reports whether a token acted and whether the drawn one performed its node.
func (e *ActionExecutor) stepSubflowMove(perf *actionFrame) (acted, performed bool, err error) {
	settled, err := e.settleSilentMoves(perf)
	if err != nil {
		return false, false, err
	}
	endWrites := e.beginStepWrites(e.stepCount + 1)
	drew, performed, err := e.drawOneMove(perf)
	endWrites()
	if err != nil {
		return false, false, err
	}
	// The drawn move is the step; the routing that settles it counts as steps of its own.
	if drew && e.sweep == 0 {
		e.stepCount++
	}
	settledAfter, err := e.settleSilentMoves(perf)
	return settled || drew || settledAfter, performed, err
}

// drawOneMove moves one token of perf's flow, the one drawn among those able to act,
// reporting whether one acted and whether it performed the node it stood at.
func (e *ActionExecutor) drawOneMove(perf *actionFrame) (acted, performed bool, err error) {
	defer e.beginSweep()()
	order := e.beginStepOrder()
	schedule := e.scheduleSubflowStep(perf, e.stepCandidates(&order, oneMoveEligibleIn(perf), perf))
	for id, ok := schedule.Next(); ok; id, ok = schedule.Next() {
		i := e.tokenIndex(id)
		if i < 0 || e.moving(e.tokens[i]) || !e.tokens[i].inFlowOf(perf) {
			schedule.Acted(id, false)
			continue
		}
		t := e.tokens[i]
		var did bool
		did, err = e.stepTokenNoting(i, &order)
		schedule.Acted(id, did)
		if did {
			acted, performed = true, e.tokenPerforms(t)
		}
		if err == nil && did {
			err = e.movedViolation()
		}
		if err != nil || did {
			break
		}
	}
	e.noteTokenOrder(e.stepCount+1, order, schedule)
	if refused := e.ctx.scheduling().refusal(); refused != nil {
		err = refused
	}
	return acted, performed, err
}

// oneMoveEligibleIn is the eligibility of a step moving one token of perf's flow.
func oneMoveEligibleIn(perf *actionFrame) func(Token) bool {
	return func(t Token) bool {
		return t.inFlowOf(perf) && !t.drivenUnder(perf) && (t.body == nil || t.resumable())
	}
}

// canAct reports whether a token of perf's flow would act were it stepped now.
func (e *ActionExecutor) canAct(perf *actionFrame) bool {
	eligible := oneMoveEligibleIn(perf)
	return slices.ContainsFunc(e.tokens, func(t Token) bool { return e.enabled(t.ID, eligible) })
}

// settleSilentMoves makes every silent move of perf's flow, in declared order,
// until none is left: no other move observes where between two of them it falls.
// Each pass is a step of the flow's own when the body drives it outside a sweep.
func (e *ActionExecutor) settleSilentMoves(perf *actionFrame) (settled bool, err error) {
	for {
		moved, err := e.silentPass(perf)
		if err != nil || !moved {
			return settled, err
		}
		settled = true
		if e.sweep == 0 {
			e.stepCount++
		}
		if err := e.chargeActionStep(); err != nil {
			return settled, err
		}
	}
}

// silentPass makes the silent move of every token of perf's flow standing at one.
func (e *ActionExecutor) silentPass(perf *actionFrame) (moved bool, err error) {
	defer e.beginSweep()()
	for i := 0; i < len(e.tokens); i++ {
		t := e.tokens[i]
		if e.moving(t) || !t.inFlowOf(perf) || t.drivenUnder(perf) || !e.silentMove(t) {
			continue
		}
		did, err := e.stepTokenNoting(i, &stepOrder{})
		if err != nil {
			return moved, err
		}
		if did {
			moved, i = true, -1
		}
	}
	return moved, nil
}

// silentMove reports a token whose next move only routes control — through the
// initial, a fork, join or merge without a body, over unguarded, unweighted successions.
func (e *ActionExecutor) silentMove(t Token) bool {
	if t.body != nil {
		return false
	}
	switch t.Node().(type) {
	case *ast.InitialNode, *ast.ForkNode, *ast.JoinNode, *ast.MergeNode:
	default:
		return false
	}
	graph := e.graphOf(t.frame)
	if len(graph.BodyOf(t.Location.ID)) > 0 {
		return false
	}
	for _, edge := range graph.EdgesOf(t.Location.ID) {
		if edge.Guard != nil || edge.Probability != nil {
			return false
		}
	}
	return true
}

// subflowMoved compares where perf's tokens sit with where they sat before a step,
// reporting whether any moved and whether one performed its node.
func (e *ActionExecutor) subflowMoved(perf *actionFrame, before map[int64]NodeRef, performing map[int64]bool) (moved, performed bool, err error) {
	after := e.subflowLocations(perf)
	moved = len(after) != len(before)
	for id, location := range after {
		if before[id] != location {
			moved = true
		}
	}
	for id := range performing {
		if at, ok := after[id]; !ok || at != before[id] {
			moved, performed = true, true
		}
	}
	return moved, performed, nil
}

// yieldedIn reports a token of perf's flow whose work yielded after the executor's
// pauses-th pause, a move of its node made.
func (e *ActionExecutor) yieldedIn(perf *actionFrame, pauses int64) bool {
	for _, idx := range e.tokensIn(perf) {
		if run := e.tokens[idx].body; run != nil && run.pausedAt > pauses && run.paused.yielded {
			return true
		}
	}
	return false
}

// subflowLocations returns where each token of perf's flow sits, by token ID.
func (e *ActionExecutor) subflowLocations(perf *actionFrame) map[int64]NodeRef {
	locations := make(map[int64]NodeRef)
	for _, idx := range e.tokensIn(perf) {
		locations[e.tokens[idx].ID] = e.tokens[idx].Location
	}
	return locations
}

// performingTokens returns the IDs of the tokens of perf's flow standing at a node
// their next step performs.
func (e *ActionExecutor) performingTokens(perf *actionFrame) map[int64]bool {
	performing := make(map[int64]bool)
	for _, idx := range e.tokensIn(perf) {
		if t := e.tokens[idx]; e.tokenPerforms(t) {
			performing[t.ID] = true
		}
	}
	return performing
}

// nextStepPerforms reports whether a token of perf's flow stands at a node its
// next step performs.
func (e *ActionExecutor) nextStepPerforms(perf *actionFrame) bool {
	return len(e.performingTokens(perf)) > 0
}

// tokenPerforms is performs of the node the token stands at; the token of a state-space
// run stands at the action itself, which performs when it is a usage.
func (e *ActionExecutor) tokenPerforms(t Token) bool {
	if t.Location.ID == 0 {
		_, usage := t.Node().(*ast.Usage)
		return usage
	}
	return e.performs(t.frame, t.Location.ID)
}

// performs reports a node a token's step performs — an action or a statement node
// — rather than routes through (a control node) or waits at (an accept, whose
// step is its wait's end).
func (e *ActionExecutor) performs(frame *actionFrame, node program.NodeID) bool {
	graph := e.graphOf(frame)
	switch graph.FormOf(node) {
	case lower.FormUsage:
		_, accept := graph.AcceptOf(node)
		return !accept
	case lower.FormAction, lower.FormLoop, lower.FormIf, lower.FormAssign, lower.FormSend, lower.FormTerminate:
		return true
	}
	return false
}

// tokensIn returns the indices of the tokens running in perf's flow or one nested
// in it; every token's for nil.
func (e *ActionExecutor) tokensIn(perf *actionFrame) []int {
	var indices []int
	for i := range e.tokens {
		if e.tokens[i].inFlowOf(perf) {
			indices = append(indices, i)
		}
	}
	return indices
}

// inFlowOf reports whether the token runs in perf's flow or one nested in it;
// every token does of nil.
func (t Token) inFlowOf(perf *actionFrame) bool {
	if perf == nil {
		return true
	}
	for f := t.frame; f != nil; f = f.parent {
		if f == perf {
			return true
		}
	}
	return false
}

// drivenUnder reports a token of a flow nested in perf's that another token's work drives.
func (t Token) drivenUnder(perf *actionFrame) bool {
	for f := t.frame; f != nil && f != perf; f = f.parent {
		if f.inBody {
			return true
		}
	}
	return false
}

// positionIn returns the node of perf's flow the token stands at: its location, or the node
// owning the flow nested under perf it runs in; false for a token outside perf's flow.
func (t Token) positionIn(perf *actionFrame) (ast.Node, bool) {
	if t.frame == perf {
		return t.Node(), true
	}
	for f := t.frame; f != nil; f = f.parent {
		if f.parent == perf {
			return f.decl(), true
		}
	}
	return nil, false
}

// leaveSubflow returns a token to the node whose flow has just completed, ends
// that node's performance and takes the node's own succession.
func (e *ActionExecutor) leaveSubflow(tokenIdx int) error {
	token := &e.tokens[tokenIdx]
	frame := token.frame
	token.frame = frame.parent
	token.Location = frame.ref()
	token.Via = lower.ActionEdge{}
	token.Wait = nil
	token.repetition = frame.repetition
	token.repetitionGroup = frame.repetitionGroup
	if tr := e.trace(); tr != nil {
		tr.recordActionNodeExit(ActionNodeName(frame.decl()))
	}
	if err := e.endPerformance(frame); err != nil {
		return err
	}
	return e.completeNode(tokenIdx, frame)
}

// validateSubflows reports a nested node whose own flow could not be built, in
// graph's flow or in a block flow a body of it states. It runs at initialize(),
// not at construction, per the error-timing contract.
func validateSubflows(graph *lower.ActionGraph) error {
	if graph.Invalid != nil {
		return fmt.Errorf("%w: %w", errInvalidActionFlow, graph.Invalid)
	}
	for _, id := range graph.NodeIDs() {
		node := graph.DeclOf(id)
		if sub := graph.SubflowOf(id); sub != nil && sub.Deferred == nil {
			if sub.Err != nil {
				return fmt.Errorf("%w: action node %s: %w",
					errInvalidActionFlow, ActionNodeName(node), sub.Err)
			}
			if err := lower.FlowStartError(sub.Graph); err != nil {
				return fmt.Errorf("%w: no initial node found in action node %s: %w",
					errInvalidActionFlow, ActionNodeName(node), err)
			}
			if err := validateSubflows(sub.Graph); err != nil {
				return err
			}
		}
		for _, block := range lower.BlockFlows(graph.BodyOf(id)) {
			if err := validateSubflows(block); err != nil {
				return err
			}
			if err := lower.FlowStartError(block); err != nil {
				return fmt.Errorf("%w: no node starts the flow a body of action node %s states: %w",
					errInvalidActionFlow, ActionNodeName(node), err)
			}
		}
	}
	return nil
}

// checkResultParameters refuses a `return` whose owner is no function or
// expression; an inherited function result is an output.
func (e *ActionExecutor) checkResultParameters() error {
	for _, param := range e.ctx.model.semantics.BehaviorParametersOf(e.action) {
		if param.IsResult && !semantics.ResultParameterOwnerValid(param.Symbol) {
			return fmt.Errorf("%w: action %s declares `return %s`; write `out %s`",
				errActionResultParameter, SymbolText(e.action), param.Symbol.Name, param.Symbol.Name)
		}
	}
	return checkNodeResultParameters(e.graph)
}

func checkNodeResultParameters(graph *lower.ActionGraph) error {
	if graph == nil {
		return nil
	}
	for _, id := range graph.NodeIDs() {
		node := graph.DeclOf(id)
		for _, f := range graph.FeaturesOf(id) {
			if f.IsResult && !semantics.DeclaresFunction(node) {
				return fmt.Errorf("%w: action node %s declares `return %s`; write `out %s`",
					errActionResultParameter, ActionNodeName(node), f.Name, f.Name)
			}
		}
		if sub := graph.SubflowOf(id); sub != nil && sub.Graph != nil {
			if err := checkNodeResultParameters(sub.Graph); err != nil {
				return err
			}
		}
		for _, block := range lower.BlockFlows(graph.BodyOf(id)) {
			if err := checkNodeResultParameters(block); err != nil {
				return err
			}
		}
	}
	return nil
}

// subflowNodeNames returns the names of the nodes of every flow nested under
// graph — the flows its nodes own and the block flows their bodies state — so
// a debugger can break on a step of a nested flow.
func (e *ActionExecutor) subflowNodeNames(graph *lower.ActionGraph) []string {
	var names []string
	for _, id := range graph.NodeIDs() {
		node := graph.DeclOf(id)
		if sub, owns := e.subflowOf(graph, node); owns && sub.Graph != nil {
			names = append(names, e.flowNodeNames(sub.Graph)...)
		}
		for _, block := range lower.BlockFlows(graph.BodyOf(id)) {
			names = append(names, e.flowNodeNames(block)...)
		}
	}
	return names
}

// flowNodeNames returns the names of graph's nodes, then of the flows nested under
// it; a run of statements is a step of a block's flow but no node to break on.
func (e *ActionExecutor) flowNodeNames(graph *lower.ActionGraph) []string {
	var names []string
	for _, id := range graph.NodeIDs() {
		node := graph.DeclOf(id)
		if graph.StatementRun(id) {
			continue
		}
		names = append(names, actionNodeNames(node)...)
	}
	return append(names, e.subflowNodeNames(graph)...)
}

// joinConnections appends the connectors a nested flow declares to those around it.
func joinConnections(outer, inner []lower.Connection) []lower.Connection {
	if len(inner) == 0 {
		return outer
	}
	joined := make([]lower.Connection, 0, len(outer)+len(inner))
	joined = append(joined, outer...)
	return append(joined, inner...)
}
