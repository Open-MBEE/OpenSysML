package runtime

import (
	"fmt"
	"slices"
	"sort"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// The choice points an action run makes; recording one never alters what the
// executor does (the policy's token order and guard, later write stands).

// writeDest identifies a feature a write reaches: one a performance holds under
// its canonical name, or one an object holds under any of its names (FeatureValue).
type writeDest struct {
	holder  *actionFrame
	object  *Instance
	feature *FeatureValue
	name    string
}

// stepWrite is one write a step made: by which token, and what it wrote.
type stepWrite struct {
	token int64
	value Value
}

// destWrites is what one step wrote to one destination: each token's last write,
// in the order the tokens first wrote, and the write that stands.
type destWrites struct {
	label   string          // the destination as a trace names it: `x`, or `x of object #3`
	feature string          // the feature written, as the write spelled it
	sym     *symbols.Symbol // the feature's declaration, nil when none resolves
	via     *symbols.Symbol // the part or item the written object is held as, nil for none
	file    string
	span    source.Span
	last    []stepWrite
	stood   stepWrite
}

// stepWriteLedger is what the action step under way wrote so far, by destination.
type stepWriteLedger struct {
	step   int
	writer int64 // the token whose step is running, 0 between tokens
	writes map[writeDest]*destWrites
	order  []writeDest // destinations in the order first written
}

// beginStepWrites opens the ledger of the writes one step makes, numbered step;
// the closer returned records its choices and restores the ledger it shadowed.
func (e *performances) beginStepWrites(step int) func() {
	saved := e.ctx.stepWrites
	ledger := &stepWriteLedger{step: step, writes: make(map[writeDest]*destWrites)}
	e.ctx.stepWrites = ledger
	return func() {
		ledger.noteChoices(e)
		e.ctx.stepWrites = saved
	}
}

// noteChoice keeps a choice point these performances drew, as made by their
// object and behavior.
func (e *performances) noteChoice(c ChoicePoint) {
	e.ctx.noteFrom(c, e.self, e.behavior)
}

// noteGuard keeps a guard these performances could not evaluate, as noteChoice does.
func (e *performances) noteGuard(g UnevaluableGuard) {
	e.ctx.noteFrom(g, e.self, e.behavior)
}

// beginTokenStep marks the token whose step, the step-th of the executor, is
// running, returning what to restore once its step is over.
func (e *performances) beginTokenStep(id int64, step int) func() {
	savedToken, savedStep := e.stepping, e.step
	e.stepping, e.step = id, step
	ledger := e.ctx.stepWrites
	if ledger == nil {
		return func() { e.stepping, e.step = savedToken, savedStep }
	}
	saved := ledger.writer
	ledger.writer = id
	return func() {
		e.stepping, e.step = savedToken, savedStep
		ledger.writer = saved
	}
}

// recordAssign records the token whose step is running writing value to feature
// from the body of node.
func (e *performances) recordAssign(node, feature string, value Value) {
	if tr := e.ctx.trace; tr != nil {
		tr.recordAssign(TraceOrigin{At: e.ctx.clock.now, Object: e.self, Behavior: e.behavior},
			e.stepping, e.step, node, feature, value)
	}
}

// noteFrameWrite records a write the running token made to a feature f holds.
func (e *performances) noteFrameWrite(f *actionFrame, name string, value Value) {
	sym := e.ctx.featureDeclared(f.scope, name)
	key := f.key(name)
	e.ctx.noteWrite(writeDest{holder: f, name: key}, key, name, sym, nil, value)
}

// noteObjectWrite records a write the running token made to a feature obj holds,
// under whichever of its names the write spelled.
func (ctx *Context) noteObjectWrite(obj *Instance, name string, value Value) {
	dest := writeDest{object: obj, name: name}
	var sym *symbols.Symbol
	if fv := obj.FeatureValues[name]; fv != nil {
		dest = writeDest{object: obj, feature: fv}
		if fv.Feature != nil {
			sym = fv.Feature.Symbol
		}
	}
	ctx.noteWrite(dest, fmt.Sprintf("%s of object #%d", name, obj.ID), name, sym, obj.heldBy(), value)
}

// noteWrite records a write the running token made to dest, labelled as a trace
// names it and under the feature's name and declaration; destinations several
// tokens wrote are reported once the step ends.
func (ctx *Context) noteWrite(dest writeDest, label, feature string, sym, via *symbols.Symbol, value Value) {
	ledger := ctx.stepWrites
	if ledger == nil || ledger.writer == 0 {
		return
	}
	w := stepWrite{token: ledger.writer, value: value}
	d := ledger.writes[dest]
	if d == nil {
		d = &destWrites{label: label, feature: feature, sym: sym, via: via}
		if sym != nil {
			d.file, d.span = sym.DocName, sym.DeclSpan
		}
		ledger.writes[dest] = d
		ledger.order = append(ledger.order, dest)
	}
	d.stood = w
	if i := slices.IndexFunc(d.last, func(prev stepWrite) bool { return prev.token == w.token }); i >= 0 {
		d.last[i] = w
		return
	}
	d.last = append(d.last, w)
}

// noteChoices records each destination two or more tokens wrote within the step
// as a choice point, whatever they wrote: another order lets another write stand.
func (l *stepWriteLedger) noteChoices(e *performances) {
	for _, dest := range l.order {
		d := l.writes[dest]
		if len(d.last) < 2 {
			continue
		}
		writes := slices.Clone(d.last)
		sort.Slice(writes, func(i, j int) bool { return writes[i].token < writes[j].token })
		alts := make([]string, len(writes))
		taken := 0
		for i, w := range writes {
			alts[i] = fmt.Sprintf("%s := %s by token %d", d.label, FormatTraceValue(w.value), w.token)
			if w.token == d.stood.token {
				taken = i
			}
		}
		e.noteChoice(ChoicePoint{
			Kind:         choiceWriteOrder,
			Step:         l.step,
			Alternatives: alts,
			Taken:        taken,
			File:         d.file,
			Span:         d.span,
			Touches:      []string{d.feature},
			touched:      []lower.Place{{Sym: d.sym, Name: d.feature, Via: d.via}},
		})
	}
}

// featureDeclared is the declaration of the feature name resolves to in scope;
// nil when none resolves.
func (ctx *Context) featureDeclared(scope *symbols.Scope, name string) *symbols.Symbol {
	if ctx.model.resolver == nil || scope == nil {
		return nil
	}
	sym, ok := ctx.lookupName(scope, name)
	if !ok {
		return nil
	}
	return sym
}

// stepOrder collects the tokens of one step that could have gone first, in the
// order the step reached them: the ones it advanced, and an accept a message in
// flight would have answered had another not taken it first.
type stepOrder struct {
	firstNew int64          // tokens from this ID on were created by the step itself
	unready  map[int64]bool // held at a join whose branches had not all arrived
	offered  map[int64]bool // at an accept a message in flight answers
	// yielding marks a token at an accept keeping a deferred signal while another
	// token of the run takes the message: it stays parked, the other goes on.
	yielding map[int64]bool
	acted    []Token
	// able are the tokens the step handed its policy, as they stood before it.
	able []Token
	// taken is how many choices the context had taken when the step began.
	taken int
}

// beginStepOrder opens the order of a step about to run.
func (e *ActionExecutor) beginStepOrder() stepOrder {
	order := stepOrder{firstNew: e.nextTokenID, unready: make(map[int64]bool), offered: make(map[int64]bool), taken: len(e.ctx.choices)}
	for _, t := range e.tokens {
		if consumed, held := e.arrivals(t); held && consumed == nil {
			order.unready[t.ID] = true
		}
	}
	if pending := e.ctx.acceptable(); len(pending) > 0 {
		// Matching may materialize a port; as a probe, the scan leaves the run as it was.
		defer e.ctx.beginProbe()()
		for _, t := range e.tokens {
			if e.offeredMessage(t, pending) {
				order.offered[t.ID] = true
			}
		}
		for _, t := range e.tokens {
			if order.offered[t.ID] && e.keeps(t) && e.yieldsKeeping(t, pending, order.unready) {
				if order.yielding == nil {
					order.yielding = make(map[int64]bool)
				}
				order.yielding[t.ID] = true
			}
		}
	}
	return order
}

// keeps reports whether the token sits at the accept keeping a deferred signal
// for the state whose do behavior this flow runs: the accept loop of the
// standard deferral encoding, which its DeferredKeeper annotation names
// (`#MigrationMetadata::DeferredKeeper action receive accept kept : Sig;`) and
// lowering records as Accept.Keeper; an accept of the same signal without the
// annotation is an ordinary consumer, wherever it stands.
func (e *ActionExecutor) keeps(t Token) bool {
	accept, ok := e.messageAccept(t)
	return ok && accept.Keeper
}

// yieldsKeeping reports whether a message the keeping accept at k would take is
// one another accept of the run — a token of the flow at an accept of its own,
// or the action a token performs, parked at one — takes: the state's own
// behavior consumes the occurrence, so it is not deferred (UML 2.5.1
// §14.2.3.9.1: an occurrence is deferred only when nothing consumes it). An
// accept held for arrivals it still awaits (unready) cannot take the message
// this step, so the keeping accept does not yield to it.
func (e *ActionExecutor) yieldsKeeping(k Token, pending []Message, unready map[int64]bool) bool {
	accept, _ := e.messageAccept(k)
	keeps, _ := e.acceptMatch(k.frame, accept, k.Location)
	for _, m := range pending {
		if !keeps(m) {
			continue
		}
		for _, t := range e.tokens {
			if t.ID == k.ID || e.keeps(t) || unready[t.ID] {
				continue
			}
			if other, ok := e.messageAccept(t); ok {
				matches, _ := e.acceptMatch(t.frame, other, t.Location)
				if matches(m) {
					return true
				}
				continue
			}
			if held, ok := t.pausedWaiter(e).(messageAcceptor); ok {
				if taking, err := held.acceptTaking(m); err == nil && len(taking) > 0 {
					return true
				}
			}
		}
	}
	return false
}

// offeredMessage reports whether one of the messages in flight answers the accept
// the token sits at, so that stepping it first would have taken the message.
func (e *ActionExecutor) offeredMessage(t Token, pending []Message) bool {
	accept, ok := e.messageAccept(t)
	if !ok {
		return false
	}
	matches, _ := e.acceptMatch(t.frame, accept, t.Location)
	return slices.ContainsFunc(pending, matches)
}

// messageAccept returns the accept the token sits at when it is one a message,
// not a trigger, answers.
func (e *ActionExecutor) messageAccept(t Token) (lower.Accept, bool) {
	if t.form() != lower.FormUsage || t.body != nil {
		return lower.Accept{}, false
	}
	accept, isAccept := e.graphOf(t.frame).AcceptOf(t.Location.ID)
	return accept, isAccept && accept.Awaits.Kind == lower.TriggerNone
}

// stepTokenNoting steps the token at index i and notes the order taken when it
// could have acted first; a failed step was still its turn.
func (e *ActionExecutor) stepTokenNoting(i int, order *stepOrder) (acted bool, err error) {
	before := e.tokens[i]
	count := len(e.tokens)
	// A synchronization consuming a sibling mints the token that moves: the
	// count is unchanged and the tried token stays, yet its step acted.
	ids := e.nextTokenID
	err = e.stepToken(i)
	acted = err != nil || e.tokenActed(before, count) || e.nextTokenID != ids
	if order.eligible(before) && (acted || order.offered[before.ID]) {
		order.acted = append(order.acted, before)
	}
	return acted, err
}

// eligible reports whether the token could have gone first in the step and is
// not yet noted.
func (o *stepOrder) eligible(t Token) bool {
	if t.ID >= o.firstNew || o.unready[t.ID] {
		return false
	}
	for _, a := range o.acted {
		if a.ID == t.ID {
			return false
		}
	}
	return true
}

// tokenActed reports whether the step of the token snapshotted as before moved,
// consumed, retired, resumed, forked or joined it, took its awaited message, began
// work of its own that paused after one move, or paused its work for a message.
func (e *ActionExecutor) tokenActed(before Token, count int) bool {
	if before.body != nil || len(e.tokens) != count {
		return true
	}
	i := e.tokenIndex(before.ID)
	if i < 0 {
		return true
	}
	after := e.tokens[i]
	return after.moved != before.moved || (before.Wait != nil && after.Wait == nil) ||
		(after.body != nil && (after.body.paused.tokenStep ||
			(after.body.paused.onWait && after.body.paused.wait.waitsForMessage(make(map[waitTarget]bool)))))
}

// noteTokenOrder records the tokens a step advanced as a choice point when there are
// at least two, or the one an exploring step picked among those able to act.
func (e *ActionExecutor) noteTokenOrder(step int, order stepOrder, schedule *tokenSchedule) {
	alts, taken, chosen := schedule.Choice()
	var fps []lower.Footprint
	if chosen {
		fps = e.labeledFootprints(alts, order.able)
	}
	if !chosen {
		if len(order.acted) < 2 {
			return
		}
		first := order.acted[0].ID
		tokens := make([]Token, len(order.acted))
		copy(tokens, order.acted)
		sort.Slice(tokens, func(i, j int) bool { return tokens[i].ID < tokens[j].ID })
		alts = make([]string, len(tokens))
		fps = make([]lower.Footprint, len(tokens))
		for i, t := range tokens {
			alts[i] = tokenLabel(t.ID, t.label())
			fps[i] = standing(e, t)
			if t.ID == first {
				taken = i
			}
		}
	}
	choice := ChoicePoint{
		Kind:         ChoiceTokenOrder,
		Step:         step,
		Alternatives: alts,
		Taken:        taken,
		File:         e.action.DocName,
		Span:         e.action.DeclSpan,
	}
	choice.alike = e.ctx.heldAlike
	classifyChoice(e.ctx.choiceSerials, &choice, fps, nil)
	before := len(e.ctx.choices)
	e.noteChoice(choice)
	if len(e.ctx.choices) == before+1 {
		e.ctx.leadChoice(order.taken)
	}
}

// labeledFootprints is what each token a step picked among, by its label, may
// touch standing where it stood before the step; a label naming none of the
// tokens handed to the policy is taken to touch anything.
func (e *ActionExecutor) labeledFootprints(labels []string, able []Token) []lower.Footprint {
	fps := make([]lower.Footprint, len(labels))
	for i, label := range labels {
		fps[i] = unknownFootprint()
		for _, t := range able {
			if tokenLabel(t.ID, t.label()) == label {
				fps[i] = standing(e, t)
				break
			}
		}
	}
	return fps
}

// chooseBranch resolves which of the holding guarded successions of a decision
// node, at their declared positions, the token takes: the position in holding, and
// the choice point to note when there are at least two. weighted successions are
// drawn by their weights, read in ec where their guards are; a sole holding
// succession is taken without a draw, its weight still read and checked.
func (e *ActionExecutor) chooseBranch(ec *EvalContext, frame *actionFrame, node program.NodeID, successors []lower.ActionEdge, holding []int) (*ChoicePoint, int, error) {
	declared, err := e.branchWeights(ec.reading(e.graphOf(frame).Exprs), e.graphOf(frame), node, successors)
	if err != nil {
		return nil, 0, err
	}
	var weights []float64
	if declared != nil {
		weights, err = checkDistribution(DecisionPlaceOf(e.graphOf(frame), node), declared, holding)
		if err != nil {
			return nil, 0, err
		}
	}
	if len(holding) < 2 {
		return nil, 0, nil
	}
	alts := make([]string, len(holding))
	for i, pos := range holding {
		alts[i] = branchName(e.graphOf(frame), successors, pos)
	}
	choice := ChoicePoint{
		Kind:         ChoiceDecisionBranch,
		Step:         e.stepCount + 1,
		Where:        DecisionPlaceOf(e.graphOf(frame), node),
		Alternatives: alts,
		File:         e.decisionFile(frame),
		Span:         NodeRef{Graph: e.graphOf(frame), ID: node}.Origin().Span,
		Weights:      weights,
	}
	classifyExclusive(e.ctx.choiceSerials, &choice, e.branchFutures(frame, successors, holding))
	if err := e.ctx.scheduling().chooseWeighted(&choice, nil); err != nil {
		return nil, 0, err
	}
	return &choice, choice.Taken, nil
}

// branchWeights evaluates the weights of every succession out of a decision, nil
// when the model weights none of them; lowering refuses a decision weighting only some.
func (e *ActionExecutor) branchWeights(ec *EvalContext, graph *lower.ActionGraph, node program.NodeID, successors []lower.ActionEdge) ([]float64, error) {
	if len(successors) == 0 || successors[0].Probability == nil {
		return nil, nil
	}
	weights := make([]float64, len(successors))
	for pos, edge := range successors {
		p := edge.Probability
		val, err := ec.evalPayload(p.ExprID)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: weight of %s: %v", errBranchWeights, DecisionPlaceOf(graph, node), branchName(graph, successors, pos), err)
		}
		val = soleElement(val)
		if val.Kind != ValConst || !val.Const.IsNumeric() {
			return nil, fmt.Errorf("%w: %s: weight of %s is %s, not a number",
				errBranchWeights, DecisionPlaceOf(graph, node), branchName(graph, successors, pos), DescribeValue(val))
		}
		weights[pos] = asReal(val.Const)
	}
	return weights, nil
}

// noteUnevaluableGuard records the guard of the succession at position pos out of
// a decision node, probed once the branch was decided, as one with no result.
func (e *ActionExecutor) noteUnevaluableGuard(frame *actionFrame, node program.NodeID, successors []lower.ActionEdge, pos int, err error) {
	e.noteGuard(UnevaluableGuard{
		Step:        e.stepCount + 1,
		Where:       DecisionPlaceOf(e.graphOf(frame), node),
		Alternative: branchName(e.graphOf(frame), successors, pos),
		Reason:      err.Error(),
		File:        e.decisionFile(frame),
		Span:        successors[pos].GuardAt().Span,
	})
}

// branchName names a decision's succession by declared position and target.
func branchName(graph *lower.ActionGraph, successors []lower.ActionEdge, pos int) string {
	return BranchLabelOf(pos, graph, successors[pos].TargetID)
}

// tokenLabel names a token as a choice line does: its ID at the label of the node it sits at.
func tokenLabel(id int64, label string) string {
	return fmt.Sprintf("%d@%s", id, label)
}

// BranchLabelOf names a decision's succession as a choice line does: its declared
// position, counted from 1, and the label of the target behind target in graph.
func BranchLabelOf(pos int, graph *lower.ActionGraph, target program.NodeID) string {
	return fmt.Sprintf("%d->%s", pos+1, graph.TraceLabel(target))
}

// decisionFile is the file the flow frame performs was declared in.
func (e *ActionExecutor) decisionFile(frame *actionFrame) string {
	if scope := e.graphOf(frame).Scope; scope != nil && scope.DocName() != "" {
		return scope.DocName()
	}
	return e.action.DocName
}

// branchFutures is what each holding succession of a decision may go on to touch
// at this instant, in holding's order: the reach of its target in the flow the
// token runs.
func (e *ActionExecutor) branchFutures(frame *actionFrame, successors []lower.ActionEdge, holding []int) []lower.Footprint {
	if e.dynamics != nil {
		fps := make([]lower.Footprint, len(holding))
		for i := range fps {
			fps[i] = dynamicsFootprint()
		}
		return fps
	}
	graph := e.graph
	if frame != nil && frame.graph != nil {
		graph = frame.graph
	}
	futures := e.ctx.futureFootprints()
	futures.at()
	fps := make([]lower.Footprint, len(holding))
	for i, pos := range holding {
		fps[i] = futures.reach(graph, successors[pos].TargetID)
	}
	return fps
}
