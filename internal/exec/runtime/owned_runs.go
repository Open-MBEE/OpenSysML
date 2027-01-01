package runtime

import (
	"maps"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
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

// runStoodFor is the run inst stands for in its owner's feature: the one the evaluation is within,
// else the latest under way, else the latest; false where a performance runs as inst or none ran.
func (ctx *Context) runStoodFor(inst *Instance, within []frame) (ownedRun, bool) {
	if inst.owner == nil || inst.performed || len(inst.owner.runs) == 0 {
		return ownedRun{}, false
	}
	feature := inst.owner.FeatureValues[inst.ownerFeature]
	var latest, underWay ownedRun
	for _, run := range inst.owner.runs {
		if run.feature != feature {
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

// unheldRuns are the runs self keeps under fv where fv, a feature of no required count, holds no
// object to stand for them; none where it holds one.
func (ctx *Context) unheldRuns(self *Instance, fv *FeatureValue) []ownedRun {
	if len(self.runs) == 0 || fv.Feature.Scalar() || len(heldObjects(fv.HeldValue())) != 0 {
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

// unheldRunsNamed is the feature value sym names, on the object evaluated or one holding it, and
// its unheldRuns.
func (ec *EvalContext) unheldRunsNamed(sym *symbols.Symbol) (*Instance, *FeatureValue, []ownedRun) {
	for inst := ec.self; inst != nil; inst = inst.owner {
		if len(inst.runs) == 0 {
			continue
		}
		if slot, ok := ec.ctx.featureSlot(inst, sym); ok && inst.FeatureValues[slot] != nil {
			fv := inst.FeatureValues[slot]
			return inst, fv, ec.ctx.unheldRuns(inst, fv)
		}
	}
	return nil, nil, nil
}

// adoptOwnedRunWrite has the run inst stands for hold what a write landed on fv, a feature of
// the object, where the run holds that feature.
func (ctx *Context) adoptOwnedRunWrite(inst *Instance, fv *FeatureValue) {
	run, ok := ctx.runStoodFor(inst, nil)
	if !ok {
		return
	}
	for _, name := range slices.Sorted(maps.Keys(inst.FeatureValues)) {
		if inst.FeatureValues[name] != fv {
			continue
		}
		data, key := run.dataFrame(name)
		if _, held := data.vars[key]; !held {
			continue
		}
		ctx.writeBodyValue(data.cells, data.vars, key, fv.HeldValue())
		if run.state != nil {
			ctx.noteStateDataWrite()
		}
	}
}
