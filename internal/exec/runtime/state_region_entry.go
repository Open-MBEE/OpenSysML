package runtime

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
)

// regionEntry is one orthogonal region's share of entering its container.
type regionEntry struct {
	region    program.RegionID
	container program.StateID
	branches  map[program.RegionID]program.StateID
	target    program.StateID // where the region starts instead of its own start, if anywhere
	effects   []routeEffect
}

// lazyEntry is the chain of states a fork's branches still have to enter down to
// owner, the composite whose regions they enter.
type lazyEntry struct {
	chain    []program.StateID
	next     int
	owner    program.StateID
	branches map[program.RegionID]program.StateID // region the chain passes through → the state it passes into
}

// forkEntry describes the way from boundary, which stays active, down to the
// composite whose regions a fork's branches enter.
func (e *StateExecutor) forkEntry(boundary, owner program.StateID) *lazyEntry {
	return &lazyEntry{
		chain:    e.descendantChain(boundary, owner),
		owner:    owner,
		branches: maps.Clone(e.branchesTo(boundary, owner)),
	}
}

// enterRegionsInto activates one state per orthogonal region of container: the
// state branches names for that region, or the region's own start. container is
// 0 for the machine's own regions.
func (e *StateExecutor) enterRegionsInto(container program.StateID, regions []program.RegionID, branches map[program.RegionID]program.StateID) error {
	entries := make([]*regionEntry, 0, len(regions))
	for _, region := range regions {
		entry := &regionEntry{region: region, container: container, branches: maps.Clone(branches), target: branches[region]}
		if effects := e.pendingRouteEntryEffects[region]; len(effects) > 0 {
			entry.effects = slices.Clone(effects)
			delete(e.pendingRouteEntryEffects, region)
		}
		entries = append(entries, entry)
	}
	return e.enterRegions(container, entries, true)
}

// enterRegions enters the regions as queues of an entry front (the one under way, waited
// for when wait says, or a front of their own), one unit drawn at a time.
func (e *StateExecutor) enterRegions(container program.StateID, entries []*regionEntry, wait bool) error {
	units := make([]unit, len(entries))
	for i, entry := range entries {
		units[i] = unit{
			run: func() error {
				if e.state == StateTerminated {
					return nil
				}
				return e.enterRegion(entry)
			},
			footprint: e.regionEntryFootprint(entry),
		}
	}
	where := enteringWherePrefix + e.stateMachine.Name
	if container != 0 {
		where = enteringWherePrefix + e.nameOfState(container)
	}
	return e.performUnits(choiceEntryOrder, where, units, wait)
}

// enterForkBranches enters the owner's regions as one queue per region: the branch's effect,
// the way down (entered once, by the first drawn), then its target; unentered regions start as usual.
func (e *StateExecutor) enterForkBranches(fork program.PseudoID, plan *lower.ForkPlan, above *lazyEntry) error {
	targets := e.graph.ForkTargets(plan)
	owner := e.graph.ForkOwner(plan)
	regions := e.regionsOf(owner)
	units := make([]unit, 0, len(regions))
	shared := lower.Footprint{}
	for _, state := range above.chain[above.next:] {
		shared = unionFootprints(shared, e.enterFootprint(state))
	}
	for _, region := range regions {
		entry := &regionEntry{region: region, container: owner, branches: maps.Clone(targets)}
		branch := e.graph.ForkBranch(plan, region)
		footprint := unionFootprints(shared, e.regionEntryFootprint(entry))
		if branch != nil {
			entry.target = branch.TargetRef.State()
			footprint = unionFootprints(footprint, e.behaviorsFootprint(branch.Effect))
		}
		units = append(units, unit{
			run: func() error {
				if branch == nil {
					if err := e.await(choiceEntryOrder, func() bool { return above.next >= len(above.chain) }); err != nil {
						return err
					}
				} else {
					if err := e.runBranchEffect(branch); err != nil {
						return err
					}
					e.ctx.noteTransitionTaken(e.self, e.stateMachine, e.vertexPathNames(program.PseudoVertex(fork)), e.statePathNames(entry.target), branch)
				}
				if err := e.enterShared(above); err != nil {
					return err
				}
				return e.enterRegion(entry)
			},
			footprint: footprint,
		})
	}
	return e.drawUnits(choiceEntryOrder, forkWherePrefix+e.pseudoName(fork), units)
}

// enterShared enters the rest of the way down the fork's branches share, each
// state a unit every branch heads until one of them enters it.
func (e *StateExecutor) enterShared(l *lazyEntry) error {
	for i := l.next; i < len(l.chain); i++ {
		state := l.chain[i]
		perform := true
		if e.entryIsUnit(state) {
			head := e.entryHead(state, false)
			head.shared, head.dropped = state, func() bool { return l.next > i }
			var err error
			if perform, err = e.unit(choiceEntryOrder, head); err != nil {
				return err
			}
		}
		if perform && l.next <= i {
			if err := e.enterLazily(l, i+1); err != nil {
				return err
			}
		}
	}
	return nil
}

// runBranchEffect executes a fork branch's effect, if any, as one unit.
func (e *StateExecutor) runBranchEffect(branch *lower.Transition) error {
	if branch == nil {
		return nil
	}
	if _, err := e.unit(choiceEntryOrder, unitHead{label: e.effectLabel(branch), span: branch.At().Span, silent: len(branch.Effect) == 0}); err != nil {
		return err
	}
	if err := e.executeBehaviors(branch.Effect); err != nil {
		return fmt.Errorf("fork branch effect: %w", err)
	}
	return nil
}

// enterRegion enters one region down to the state it starts in, as a transition does; a start
// its guards decide is drawn before they are read, so they read what earlier units wrote.
func (e *StateExecutor) enterRegion(w *regionEntry) error {
	if e.state == StateTerminated {
		return nil
	}
	if err := e.runEntryRouteEffects(w.effects); err != nil {
		return err
	}
	if e.state == StateTerminated {
		return nil
	}
	if w.target == 0 && e.regionState(w.region) == 0 && len(e.startOf(regionBody(w.region))) > 0 {
		if err := e.unitAhead(choiceEntryOrder, e.startHead(regionBody(w.region), w.container)); err != nil {
			return err
		}
	}
	entry, err := e.regionStart(w)
	if err != nil {
		return err
	}
	if e.state == StateTerminated {
		return nil
	}
	if entry == 0 {
		if w.target == 0 {
			e.activeConfig.defaultComplete[w.region] = true
		}
		return nil
	}
	e.setRegionState(w.region, entry)
	_, deepest, err := e.enterToward(w.container, entry, maps.Clone(w.branches))
	if err != nil {
		return fmt.Errorf("enter starting state in region %s: %w", e.regionName(w.region), err)
	}
	if e.state == StateTerminated {
		return nil
	}
	// The deepest state the region keeps active is the one on the way down that
	// its own substates declare.
	if branch, ok := e.branchesTo(0, deepest)[w.region]; ok {
		e.setRegionState(w.region, branch)
	}
	if w.target == 0 && entry == e.regionState(w.region) && deepest == entry &&
		len(e.startOf(stateBody(entry))) == 0 {
		e.activeConfig.defaultComplete[w.region] = true
	}
	return nil
}

// startHead names the unit entering where body starts: the first state below above when the
// start transition has no guard, else the start itself, its state known once guards are read.
func (e *StateExecutor) startHead(body bodyRef, above program.StateID) unitHead {
	starts := e.startOf(body)
	if len(starts) > 0 && !starts[0].Guarded() {
		if len(starts[0].Effect) > 0 {
			return e.entryTransitionEffectHead(body, starts[0])
		}
		if starts[0].ViaID != 0 {
			return unitHead{label: "start of " + e.describeBody(body), at: body.state, span: e.bodySpan(body), site: e.bodySite(body)}
		}
		target := starts[0].TargetID
		for _, state := range e.descendantChain(above, target) {
			if e.entryIsUnit(state) {
				return e.entryHead(state, state == target && e.completesAtEntry(state))
			}
		}
	}
	return unitHead{label: "start of " + e.describeBody(body), at: body.state, span: e.bodySpan(body), site: e.bodySite(body)}
}

// regionStart is the state a region starts in: the target it was given, the
// substate of a parallel state it stands for, or its own entry transitions' choice.
func (e *StateExecutor) regionStart(w *regionEntry) (program.StateID, error) {
	if w.target != 0 {
		return w.target, nil
	}
	if owner := e.regionState(w.region); owner != 0 {
		return owner, nil
	}
	active := len(e.ctx.activeTransitionChoices)
	defer e.ctx.releaseTransitionChoices(active)
	entry, err := e.startIn(regionBody(w.region))
	if err != nil {
		return 0, err
	}
	if e.state == StateTerminated {
		return 0, nil
	}
	return entry, nil
}

// enterLazily enters the way down as far as the first upto states of the chain, each do
// behavior begun at its state's entry; the regions off the chain start as usual, on a front.
func (e *StateExecutor) enterLazily(l *lazyEntry, upto int) error {
	for ; l.next < upto; l.next++ {
		state := l.chain[l.next]
		if err := e.activateState(state); err != nil {
			return fmt.Errorf("enter state %s: %w", e.nameOfState(state), err)
		}
		e.startDoAction(state)
		if state == l.owner {
			continue
		}
		var others []*regionEntry
		for _, region := range e.regionsOf(state) {
			if _, onWay := l.branches[region]; onWay {
				continue
			}
			others = append(others, &regionEntry{region: region, container: state, branches: l.branches})
		}
		if err := e.enterRegions(state, others, false); err != nil {
			return fmt.Errorf("enter state %s: %w", e.nameOfState(state), err)
		}
	}
	return nil
}
