package runtime

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// ownedRun is a run, by action or state, of a behavior an object's type declares without `perform`
// or `exhibit`: a value of that feature (Parts.sysml `ownedActions`, `ownedStates`).
type ownedRun struct {
	// feature is the object's; the object it holds, which no performance runs as, stands for
	// the run, so what is read or written through it is the run's own.
	feature *FeatureValue
	action  *ActionExecutor
	state   *StateExecutor
	// replaced is that an ended run was let go for this one, so more have run than are kept; told
	// only under a feature of an open count, where nothing else fixes how many there are.
	replaced bool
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
		} else {
			run.replaced = !run.feature.Feature.Scalar() && fewestOf(run.feature.Feature.Multiplicity) == 0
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

// unheldRuns are the runs self keeps under fv that no object of fv's own making in held stands for;
// of a feature of at most one value, the one run that answers for it.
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
	if open != nil && open.Stopped {
		return open.Contributed
	}
	return elementsOf(fv.HeldValue())
}

// unheldRunsRead is the read of fv where self keeps unheldRuns under it: undetermined, counting those
// runs and the objects held, or no fewer where open stops short or an ended run was replaced.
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
	fewest := int64(len(held) + len(runs))
	if fillsFeature(fv, held) {
		fewest = int64(max(len(held), len(runs)))
	}
	switch {
	case (open == nil || !open.Stopped) && !slices.ContainsFunc(runs, func(run ownedRun) bool { return run.replaced }):
		count = semantics.CountRange(fewest)
	case fewest > fewestOf(count):
		count.Lower = semantics.Bound{Value: fewest, Known: true}
	}
	return Value{Kind: ValUndetermined, ref: &Undetermined{
		reason: spelled + " holds a run no object stands for", count: count, known: held, feature: fv.Feature.Symbol,
	}}, true
}

// fillsFeature reports whether held are as many values as fv declares at most: a run beside them
// is then a performance of one of them (KerML 1.0 §7.3.4.4), not a further value.
func fillsFeature(fv *FeatureValue, held []Value) bool {
	most := fv.Feature.Multiplicity.Upper
	return most.Known && !most.Infinite && int64(len(held)) >= most.Value
}

// countPerformed is how many values the objects held answer, each as many as counts says, once
// ran of them, whichever they are, answer the values of the runs they perform instead.
func countPerformed(counts []semantics.Range, ran int, answered semantics.Range) semantics.Range {
	fewest := slices.SortedFunc(slices.Values(counts), func(a, b semantics.Range) int {
		return cmp.Compare(fewestOf(a), fewestOf(b))
	})
	most := slices.SortedFunc(slices.Values(counts), func(a, b semantics.Range) int {
		return cmp.Compare(mostOf(b), mostOf(a))
	})
	for i := range max(len(counts)-ran, 0) {
		answered = answered.Plus(semantics.Range{Lower: fewest[i].Lower, Upper: most[i].Upper})
	}
	return answered
}

// mostOf is the most values count admits, the greatest int64 where it sets no bound.
func mostOf(count semantics.Range) int64 {
	if most := count.Upper; most.Known && !most.Infinite {
		return most.Value
	}
	return math.MaxInt64
}

// countOfAll is how many values elements are together, an undetermined one as many as it may hold.
func countOfAll(elements []Value) semantics.Range {
	count := semantics.CountRange(0)
	for _, elem := range elements {
		count = count.Plus(countOf(elem))
	}
	return count
}

// standsForRun reports whether the object val denotes stands for a run its owner keeps, or is one.
func (ctx *Context) standsForRun(val Value) bool {
	id, _ := val.Object()
	inst, ok := ctx.Instance(id)
	if !ok || inst.performed {
		return ok
	}
	_, ran := ctx.runStoodFor(inst, nil)
	return ran
}

// keepsRuns reports whether self keeps a run under fv.
func (ctx *Context) keepsRuns(self *Instance, fv *FeatureValue) bool {
	return slices.ContainsFunc(self.runs, func(run ownedRun) bool { return run.feature == fv })
}

// runsNamed is the object evaluated, or one holding it, that keeps runs and holds the feature
// sym names, and the name it holds it under; nil where there is none.
func (ec *EvalContext) runsNamed(sym *symbols.Symbol) (*Instance, string) {
	for inst := ec.self; inst != nil; inst = inst.owner {
		if len(inst.runs) == 0 {
			continue
		}
		if slot, ok := ec.ctx.featureSlot(inst, sym); ok && inst.FeatureValues[slot] != nil {
			return inst, slot
		}
	}
	return nil, ""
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
