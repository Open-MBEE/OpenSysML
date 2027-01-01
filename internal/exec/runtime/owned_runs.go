package runtime

import (
	"maps"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ownedRun is a run, by action or state, of a behavior an object's type declares without `perform`
// or `exhibit`: a value of that feature (Parts.sysml `ownedActions`, `ownedStates`).
type ownedRun struct {
	// feature is the object's; the object it holds, which no performance runs as, stands for
	// the run, so what is read or written through it is the run's own.
	feature *FeatureValue
	action  *ActionExecutor
	state   *StateExecutor
}

// ownedRunFeature is the feature value self holds its runs of behavior under: of the behavior's
// own declaration or of one redefining it; nil where self's types declare none.
func (ctx *Context) ownedRunFeature(self *Instance, behavior *symbols.Symbol) *FeatureValue {
	if self == nil || !lower.DeclaresUnstartedBehavior(behavior) {
		return nil
	}
	holds := func(fv *FeatureValue) bool {
		return fv != nil && fv.Feature != nil && fv.Feature.Symbol != nil && lower.DeclaresUnstartedBehavior(fv.Feature.Symbol) &&
			slices.ContainsFunc(self.types(), func(typ *symbols.Symbol) bool { return ctx.slotHolds(fv.Feature, behavior, typ) })
	}
	if fv := self.FeatureValues[behavior.Name]; holds(fv) {
		return fv
	}
	for _, name := range slices.Sorted(maps.Keys(self.FeatureValues)) {
		if fv := self.FeatureValues[name]; holds(fv) {
			return fv
		}
	}
	return nil
}

// noteOwnedRun has self keep run, a run of behavior about to begin, as a value of behavior's
// feature, in place of those no longer under way.
func (ctx *Context) noteOwnedRun(self *Instance, behavior *symbols.Symbol, run ownedRun) {
	run.feature = ctx.ownedRunFeature(self, behavior)
	if run.feature == nil {
		return
	}
	prior := self.runs
	runs := make([]ownedRun, 0, len(prior)+1)
	for _, other := range prior {
		if other.feature != run.feature || ctx.runUnderWay(other) {
			runs = append(runs, other)
		}
	}
	self.runs = append(runs, run)
	ctx.noteProbeUndo(func() { self.runs = prior })
	ctx.invalidateDependents(run.feature)
	// What was derived from the object standing for the run is derived from this run from now on.
	for _, id := range heldObjects(run.feature.HeldValue()) {
		if inst, ok := ctx.Instance(id); ok && !inst.performed {
			for _, name := range slices.Sorted(maps.Keys(inst.FeatureValues)) {
				ctx.invalidateDependents(inst.FeatureValues[name])
			}
		}
	}
}

// executor is the executor running run.
func (r ownedRun) executor() checkedExecutor {
	if r.state != nil {
		return r.state
	}
	return r.action
}

// runUnderWay reports whether the clock still drives run.
func (ctx *Context) runUnderWay(run ownedRun) bool {
	waiter := clockWaiter(run.executor())
	return !waiter.finished() && slices.Contains(ctx.clock.waiters, waiter)
}

// runStoodFor is the run inst stands for in its owner's feature, as runOf picks it; false where
// a performance runs as inst.
func (ctx *Context) runStoodFor(inst *Instance, within []frame) (ownedRun, bool) {
	if inst.owner == nil || inst.performed || len(inst.owner.runs) == 0 {
		return ownedRun{}, false
	}
	return ctx.runOf(inst.owner, inst.owner.FeatureValues[inst.ownerFeature], within)
}

// runOf is the run self keeps under fv that answers for one value of it: the one the evaluation
// is within, else the latest under way, else the latest; false where none ran.
func (ctx *Context) runOf(self *Instance, fv *FeatureValue, within []frame) (ownedRun, bool) {
	var latest, underWay ownedRun
	for _, run := range self.runs {
		if run.feature != fv {
			continue
		}
		if slices.ContainsFunc(within, run.answers) {
			return run, true
		}
		if latest = run; ctx.runUnderWay(run) {
			underWay = run
		}
	}
	if underWay.feature != nil {
		return underWay, true
	}
	return latest, latest.feature != nil
}

// answers reports whether f is the frame run holds its own values in.
func (r ownedRun) answers(f frame) bool {
	return r.action != nil && f.perf == r.action.root || r.state != nil && f.machine == r.state
}

// dataFrame is the frame run holds its own values in, and the key it binds name under.
func (r ownedRun) dataFrame(name string) (frame, string) {
	if r.state != nil {
		return r.state.dataFrame(), name
	}
	return performanceFrame(r.action.root), r.action.root.key(name)
}

// unheldRuns are the runs self keeps under fv, holding held, where no object in held is of fv's
// own making and so stands for them: a feature requiring no value makes none, and holds at most
// its subsetters'. A feature of at most one value holds the one run that answers for it.
func (ec *EvalContext) unheldRuns(self *Instance, fv *FeatureValue, held []Value) []ownedRun {
	if len(self.runs) == 0 || slices.ContainsFunc(held, func(val Value) bool {
		id, _ := val.Object()
		inst, ok := ec.ctx.Instance(id)
		return ok && inst.owner == self && self.FeatureValues[inst.ownerFeature] == fv
	}) {
		return nil
	}
	if fv.Feature.Scalar() {
		if run, ok := ec.ctx.runOf(self, fv, ec.frames); ok {
			return []ownedRun{run}
		}
		return nil
	}
	var runs []ownedRun
	for _, run := range self.runs {
		if run.feature == fv {
			runs = append(runs, run)
		}
	}
	return runs
}

// heldBesideRuns is what fv, read as open, holds as objects: all of it, or what is certain of it.
func heldBesideRuns(fv *FeatureValue, open *openPopulation) []Value {
	if open != nil {
		return open.Contributed
	}
	return elementsOf(fv.HeldValue())
}

// unheldRunsRead is the read of fv where self keeps unheldRuns under it: undetermined, as no
// object is the value a run is, of a count no fewer than those runs and the objects held; an
// ended run another replaced is not kept, so more may have run.
func (ec *EvalContext) unheldRunsRead(self *Instance, fv *FeatureValue, open *openPopulation, spelled string) (Value, bool) {
	if !ec.ctx.keepsRuns(self, fv) {
		return Value{}, false
	}
	held := heldBesideRuns(fv, open)
	runs := ec.unheldRuns(self, fv, held)
	if len(runs) == 0 {
		return Value{}, false
	}
	ec.ctx.noteRead(self, fv)
	count := fv.Feature.Multiplicity
	if fewest := int64(len(held) + len(runs)); fewest > fewestOf(count) {
		count.Lower = semantics.Bound{Value: fewest, Known: true}
	}
	return Value{Kind: ValUndetermined, ref: &Undetermined{
		reason: spelled + " holds a run no object stands for", count: count, known: held, feature: fv.Feature.Symbol,
	}}, true
}

// keepsRuns reports whether self keeps a run under fv.
func (ctx *Context) keepsRuns(self *Instance, fv *FeatureValue) bool {
	return slices.ContainsFunc(self.runs, func(run ownedRun) bool { return run.feature == fv })
}

// unheldRunsNamed reads the chain parts as unheldRunsMember does, through the feature sym names
// on the object evaluated or one holding it.
func (ec *EvalContext) unheldRunsNamed(sym *symbols.Symbol, parts []ast.NameSegment) (Value, bool, error) {
	for inst := ec.self; inst != nil; inst = inst.owner {
		if len(inst.runs) == 0 {
			continue
		}
		if slot, ok := ec.ctx.featureSlot(inst, sym); ok && inst.FeatureValues[slot] != nil {
			return ec.unheldRunsMember(inst, slot, parts)
		}
	}
	return Value{}, false, nil
}

// unheldRunsMember reads the chain parts from what self holds under name: its objects, then each
// of its unheldRuns in begin order; false where there are none, or none holds the first member.
func (ec *EvalContext) unheldRunsMember(self *Instance, name string, parts []ast.NameSegment) (Value, bool, error) {
	if !ec.ctx.keepsRuns(self, self.FeatureValues[name]) {
		return Value{}, false, nil
	}
	fv, open, err := ec.memberFeatureValue(self, name)
	if err != nil {
		return Value{}, true, err
	}
	held := heldBesideRuns(fv, open)
	var ran []Value
	answered := false
	for _, run := range ec.unheldRuns(self, fv, held) {
		val, ok, err := ec.runMember(run, parts[0].Text, parts)
		if err != nil {
			return Value{}, true, err
		}
		if ok {
			answered = true
			ran = append(ran, val)
		}
	}
	if !answered {
		return Value{}, false, nil
	}
	ec.ctx.noteRead(self, fv)
	if fv.Feature.Scalar() {
		return ran[0], true, nil
	}
	var collected []Value
	for _, elem := range held {
		val, err := ec.chainMemberValue(elem, parts, name)
		if err != nil {
			return Value{}, true, err
		}
		collected = append(collected, elementsOf(val)...)
	}
	for _, val := range ran {
		collected = append(collected, elementsOf(val)...)
	}
	val, _, err := ec.ctx.answerSequence(collected)
	return val, true, err
}

// holds reports whether run holds name: a feature it declares, valued or not, or a stored value.
func (r ownedRun) holds(name string) bool {
	if r.state != nil {
		return r.state.declaresAttribute(name)
	}
	return r.action.root.holds(name)
}

// adoptOwnedRunWrite has the run inst stands for hold what a write landed on fv, a feature of
// the object, where the run holds that feature.
func (ctx *Context) adoptOwnedRunWrite(inst *Instance, fv *FeatureValue) {
	run, ok := ctx.runStoodFor(inst, nil)
	if !ok {
		return
	}
	for _, name := range slices.Sorted(maps.Keys(inst.FeatureValues)) {
		if inst.FeatureValues[name] != fv || !run.holds(name) {
			continue
		}
		data, key := run.dataFrame(name)
		ctx.writeBodyValue(data.cells, data.vars, key, fv.HeldValue())
		if run.state != nil {
			ctx.noteStateDataWrite()
		}
	}
}
