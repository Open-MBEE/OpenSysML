package runtime

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
)

// regionContains reports whether state is declared in region or nested below a
// state that is.
func (e *StateExecutor) regionContains(region program.RegionID, state program.StateID) bool {
	if region == 0 || state == 0 {
		return false
	}
	for _, ancestor := range e.getParentChain(state) {
		if e.regionOf(ancestor) == region {
			return true
		}
	}
	return false
}

// declaringRegion returns the region a state belongs to, which for a graph-only
// region owner is the region it stands for.
func (e *StateExecutor) declaringRegion(state program.StateID) program.RegionID {
	if region := e.regionOf(state); region != 0 {
		return region
	}
	return e.hiddenRegion(state)
}

// branchesTo names, for every orthogonal region on the path from `from` down to
// target, the deepest state of that path inside it. Entering `from` with those
// branches therefore ends at target instead of at the regions' initial states.
func (e *StateExecutor) branchesTo(from, target program.StateID) map[program.RegionID]program.StateID {
	branches := make(map[program.RegionID]program.StateID)
	var region program.RegionID
	for _, state := range e.descendantChain(from, target) {
		if declaring := e.declaringRegion(state); declaring != 0 {
			region = declaring
		}
		if region != 0 {
			branches[region] = state
		}
	}
	return branches
}

// entryPlan returns the state to enter below lca in order to reach target,
// together with the region branches that get there. Entering stops at the
// outermost state on the path whose own orthogonal regions the path descends
// into, because entering that state enters the rest of the path through them.
func (e *StateExecutor) entryPlan(lca, target program.StateID) (program.StateID, map[program.RegionID]program.StateID) {
	chain := e.descendantChain(lca, target)
	for i := 0; i+1 < len(chain); i++ {
		region := e.declaringRegion(chain[i+1])
		if region != 0 && e.regionOwner(region) == chain[i] {
			return chain[i], e.branchesTo(chain[i], target)
		}
	}
	return target, nil
}

// enterToward enters the states below lca down to target and target's start; a
// region below target starts where branches says. Returns the entered and deepest states.
func (e *StateExecutor) enterToward(lca, target program.StateID, branches map[program.RegionID]program.StateID) (entered, deepest program.StateID, err error) {
	enter, plan := e.entryPlan(lca, target)
	if plan == nil {
		plan = branches
	} else {
		for region, state := range branches {
			plan[region] = state
		}
	}
	for _, state := range e.descendantChain(lca, enter) {
		if err := e.enterStateInto(state, plan, state == enter); err != nil {
			return 0, 0, fmt.Errorf("enter state: %w", err)
		}
		if e.state == StateTerminated {
			return 0, 0, nil
		}
	}
	if enter != target {
		if e.heldOwner(enter) != nil {
			return enter, enter, nil
		}
		// Entering enter's regions entered target and its start; record the deepest.
		return enter, e.regionActiveState(e.enclosingRegion(target)), nil
	}
	deepest, err = e.enterStartOf(target)
	return deepest, deepest, err
}

// activeLeavesBelow returns the deepest active states inside state — one per
// active orthogonal region, recursively — which are the states whose outgoing
// transitions have to be scheduled after entering it.
func (e *StateExecutor) activeLeavesBelow(state program.StateID) []program.StateID {
	regions := e.regionsOf(state)
	if len(regions) == 0 {
		return []program.StateID{state}
	}
	leaves := make([]program.StateID, 0, len(regions))
	waiting := false
	for _, region := range regions {
		if !e.regionIsActive(region) && e.regionWaitingAtJoin(region) {
			waiting = true
			break
		}
	}
	for _, region := range regions {
		active, ok := e.regionActive(region)
		if !ok {
			if waiting {
				continue
			}
			return []program.StateID{state}
		}
		if active == state {
			continue
		}
		leaves = append(leaves, e.activeLeavesBelow(active)...)
	}
	if len(leaves) == 0 && waiting {
		return nil
	}
	if len(leaves) == 0 {
		return []program.StateID{state}
	}
	return leaves
}

// scheduleFromEntered schedules the outgoing transitions of every state the move
// just made active below and including state.
func (e *StateExecutor) scheduleFromEntered(state program.StateID) error {
	for _, leaf := range e.activeLeavesBelow(state) {
		if err := e.scheduleFromLeaf(leaf); err != nil {
			return fmt.Errorf("schedule transitions: %w", err)
		}
	}
	return nil
}

// fireTransitionInRegion fires a transition whose source is the active state of
// an orthogonal region. A target inside the same region moves only that region;
// a target outside it leaves the whole region set, which is what makes a
// transition through a choice or junction reachable from inside a region.
func (e *StateExecutor) fireTransitionInRegion(region program.RegionID, trans *lower.Transition, r route) (fired bool, err error) {
	// Fork, join and history replace the entire active configuration rather than
	// move one region, so they are fired whole.
	if e.isSynchronizationTarget(trans.TargetRef) {
		return e.fireTransition(trans, r)
	}
	defer e.unfireOnError(len(e.fired), &err)

	pass, err := e.passesGuard(trans)
	if err != nil || !pass {
		return false, err
	}
	r = e.transitionDecided(r)

	if !r.settled() {
		return false, fmt.Errorf("transition out of region %s has no target state", e.regionName(region))
	}

	source := e.regionActiveState(region)
	return true, e.travel(trans, source, r,
		func(target program.StateID) []program.StateID { return e.exitedInRegion(region, trans, target) },
		func(target program.StateID) []program.StateID { return e.enteredInRegion(region, trans, target) },
		func(effects []routeEffect, target program.StateID) error {
			return e.moveInRegion(region, source, trans, effects, target)
		})
}

// moveInRegion finishes a move out of region's active state source: within the
// region, across to a concurrent one, or out of the whole region set.
func (e *StateExecutor) moveInRegion(region program.RegionID, source program.StateID, trans *lower.Transition, effects []routeEffect, target program.StateID) error {
	sourceRegion, targetRegion := e.regionMove(region, target)
	if targetRegion == 0 {
		return e.leaveRegion(region, trans, effects, target)
	}
	return e.moveBetweenRegions(sourceRegion, targetRegion, source, trans, effects, target)
}

// regionMove is the region a transition out of region's active state leaves and
// the one it moves within to reach target: region itself for a target inside it,
// the concurrent pair otherwise, and 0 when target lies outside the region set.
func (e *StateExecutor) regionMove(region program.RegionID, target program.StateID) (program.RegionID, program.RegionID) {
	if e.regionContains(region, target) {
		return region, region
	}
	if exit, sibling := e.concurrentRegionsFor(region, target); sibling != 0 {
		return exit, e.innermostActiveRegion(sibling, target)
	}
	return 0, 0
}

// concurrentRegionsFor finds the level at which target lies in a region concurrent
// with region: it returns the region on the source side at that level — the one to
// leave, which is region itself or an enclosing one — and the region holding target.
// Both are 0 when target lies outside every enclosing region set.
func (e *StateExecutor) concurrentRegionsFor(region program.RegionID, target program.StateID) (program.RegionID, program.RegionID) {
	for current := region; current != 0; {
		if sibling := e.siblingRegionContaining(current, target); sibling != 0 {
			return current, sibling
		}
		owner := e.regionOwner(current)
		if owner == 0 {
			return 0, 0
		}
		current = e.enclosingRegion(owner)
	}
	return 0, 0
}

// enclosingRegion returns the region state is declared in, or the one declaring
// its nearest ancestor when state is a substate, and 0 when neither is in one.
func (e *StateExecutor) enclosingRegion(state program.StateID) program.RegionID {
	for current := state; current != 0; current = e.parentOf(current) {
		if region := e.regionOf(current); region != 0 {
			return region
		}
	}
	return 0
}

// isBelowOrEqual reports whether state is ancestor itself or nested below it.
func (e *StateExecutor) isBelowOrEqual(state, ancestor program.StateID) bool {
	for current := state; current != 0; current = e.parentOf(current) {
		if current == ancestor {
			return true
		}
	}
	return false
}

// siblingRegionContaining returns the region concurrent with region — another of
// the same composite state's regions, or another of the machine's own — that
// contains state, and 0 when state lies outside that region set.
func (e *StateExecutor) siblingRegionContaining(region program.RegionID, state program.StateID) program.RegionID {
	siblings := e.topRegions()
	if owner := e.regionOwner(region); owner != 0 {
		siblings = e.regionsOf(owner)
	}
	for _, sibling := range siblings {
		if sibling != region && e.regionContains(sibling, state) {
			return sibling
		}
	}
	return 0
}

// innermostActiveRegion descends from region through the already-active states on
// the path to target, which stay active, and returns the region the move happens in.
func (e *StateExecutor) innermostActiveRegion(region program.RegionID, target program.StateID) program.RegionID {
	for {
		active, ok := e.regionActive(region)
		if !ok || active == target {
			return region
		}
		inner := e.regionUnder(active, target)
		if inner == 0 {
			return region
		}
		region = inner
	}
}

// regionUnder returns the orthogonal region of state that contains target, and
// 0 when target is not below one of state's own regions.
func (e *StateExecutor) regionUnder(state, target program.StateID) program.RegionID {
	for current := target; current != 0; current = e.parentOf(current) {
		if e.parentOf(current) == state {
			return e.declaringRegion(current)
		}
	}
	return 0
}

// moveBetweenRegions moves sourceRegion's active state — source, or a state
// nested below it — to a target in targetRegion, which is either sourceRegion
// itself or a region concurrent with it. KerML's StateTransitionPerformance orders only
// `guard then transitionLinkSource.exit`, so the state owning the regions is
// neither exited nor re-entered and the regions holding neither endpoint keep
// their active states.
func (e *StateExecutor) moveBetweenRegions(
	sourceRegion, targetRegion program.RegionID,
	source program.StateID,
	trans *lower.Transition,
	effects []routeEffect,
	target program.StateID,
) error {
	keep := e.regionKeep(targetRegion, trans, target)

	if sourceRegion == targetRegion {
		if err := e.exitRegionTo(sourceRegion, keep); err != nil {
			return err
		}
	} else {
		// The source region holds neither the target nor any state below it, so it
		// is left entirely: the transition's source performance exits.
		if err := e.exitRegionTo(sourceRegion, 0); err != nil {
			return err
		}
		if err := e.exitRegionTo(targetRegion, keep); err != nil {
			return err
		}
	}

	if err := e.runEffects(effects, e.descendantChain(keep, target)); err != nil {
		return err
	}
	if keep == target {
		return e.completeInto(trans, e.nameOfState(source), target)
	}

	// The region's active state is the deepest state on the path to target that the
	// region itself declares, which is a composite state above target when the
	// target is nested inside one.
	leaf := target
	if branch, ok := e.branchesTo(0, target)[targetRegion]; ok {
		leaf = branch
	}
	// The region's own entry is recorded before entering, so a state entered
	// inside it is not mistaken for the single active state of a simple machine.
	e.setRegionState(targetRegion, leaf)
	// The target's own entry transitions may start it in a nested state, which
	// then is the deepest state the region keeps active.
	_, deepest, err := e.enterToward(keep, target, nil)
	if err != nil {
		return err
	}
	if e.state == StateTerminated {
		return nil
	}
	if branch, ok := e.branchesTo(0, deepest)[targetRegion]; ok {
		leaf = branch
		e.setRegionState(targetRegion, leaf)
	}

	if err := e.scheduleFromEntered(leaf); err != nil {
		return err
	}
	if err := e.completeIfDone(deepest); err != nil {
		return fmt.Errorf("complete state machine: %w", err)
	}
	e.recordTransitionTrace(trans, source, target)
	return nil
}

// regionKeep is the deepest state targetRegion keeps active when a transition
// enters target in it: what its active state shares with the target, the parent
// of a source enclosing the target (an external transition even inside a region),
// or the region's owner when nothing inside it is shared.
func (e *StateExecutor) regionKeep(targetRegion program.RegionID, trans *lower.Transition, target program.StateID) program.StateID {
	keep := e.getLCA(e.regionActiveState(targetRegion), target)
	if declared := trans.SourceRef.State(); declared != 0 && e.encloses(declared, target) {
		keep = e.parentOf(declared)
	}
	if !e.regionKeeps(targetRegion, keep) {
		keep = e.regionOwner(targetRegion)
	}
	return keep
}

// regionKeeps reports whether state stays active when a move happens within
// region: a state inside it, or the graph-only owner standing for the region.
func (e *StateExecutor) regionKeeps(region program.RegionID, state program.StateID) bool {
	if state == 0 {
		return false
	}
	return e.regionContains(region, state) || e.regionState(region) == state
}

// regionExitPath lists the states exitRegionTo exits, innermost first: region's
// active state and its ancestors up to stop, within the region.
func (e *StateExecutor) regionExitPath(region program.RegionID, stop program.StateID) []program.StateID {
	active, ok := e.regionActive(region)
	if !ok {
		return nil
	}
	return e.exitPath(active, stop, region)
}

// exitRegionTo exits region's active state and the states between it and stop,
// which stays active; a zero stop leaves the region entirely, up to its own
// boundary. The region is left without an active state.
func (e *StateExecutor) exitRegionTo(region program.RegionID, stop program.StateID) error {
	if !e.regionIsActive(region) {
		return nil
	}
	path := e.regionExitPath(region, stop)
	e.deactivateRegion(region)
	if stop == 0 {
		// The region keeps no active state, so it has none to restore either.
		e.forgetRegionHistory(region)
	}
	for _, current := range path {
		if err := e.exitState(current); err != nil {
			return fmt.Errorf("exit state: %w", err)
		}
	}
	return nil
}

// leaveRegion takes a transition whose target lies outside the region set its
// source is active in — outside the composite state that owns the regions. The
// whole set is left: every sibling region is exited, recording its configuration
// for history, before the target is entered.
func (e *StateExecutor) leaveRegion(region program.RegionID, trans *lower.Transition, effects []routeEffect, target program.StateID) error {
	source := e.regionActiveState(region)
	owner := e.regionOwner(region)
	if owner == 0 {
		return e.leaveTopRegions(trans, effects, source, target)
	}

	// The target is outside the composite state: exit it and its ancestors up to
	// the least common ancestor, then enter down to the target. Exiting the state
	// exits its regions' active states, as exiting a KerML StatePerformance ends
	// its subperformances.
	lca := e.getLCA(owner, target)
	between := e.exitPath(owner, lca, 0)
	if lca == target {
		// The target is an active ancestor: the region is left, the states between
		// are exited, and the target's region they were in rests at the target.
		if err := e.exitRegionTo(region, 0); err != nil {
			return err
		}
		e.setRegionState(region, owner)
	}
	if err := e.exitRegionOwnerTo(owner, lca); err != nil {
		return err
	}
	if lca == target && len(between) > 0 {
		if declaring := e.declaringRegion(between[len(between)-1]); declaring != 0 {
			// The region completed: its history keeps no state to restore.
			e.forgetRegionHistory(declaring)
			e.setRegionState(declaring, target)
		}
	}
	if err := e.runEffects(effects, e.descendantChain(lca, target)); err != nil {
		return err
	}
	if lca == target {
		return e.completeInto(trans, e.nameOfState(source), target)
	}
	return e.enterOutside(trans, source, lca, target)
}

// exitRegionOwnerTo exits owner, whose regions hold the active configuration,
// and its ancestors up to lca, which stays active.
func (e *StateExecutor) exitRegionOwnerTo(owner, lca program.StateID) error {
	for _, current := range e.exitPath(owner, lca, 0) {
		// Clear the region current is active in first — a region's active state may
		// be nested below current — or an enclosing state exits current again.
		if declaring := e.enclosingRegion(current); declaring != 0 {
			if active, isActive := e.regionActive(declaring); isActive && e.isBelowOrEqual(active, current) {
				e.recordRegionHistory(declaring, active)
				e.deactivateRegion(declaring)
			}
		}
		if err := e.exitState(current); err != nil {
			return fmt.Errorf("exit state: %w", err)
		}
	}
	return nil
}

// leaveTopRegions leaves the machine's own orthogonal regions, which no state
// owns: every region is exited in declaration order and the target — outside
// all of them — is then entered as the machine's single active state.
func (e *StateExecutor) leaveTopRegions(trans *lower.Transition, effects []routeEffect, source, target program.StateID) error {
	var units []unit
	for _, region := range e.topRegions() {
		active, ok := e.regionActive(region)
		if !ok {
			continue
		}
		e.deactivateRegion(region)
		leaving := make([]program.StateID, 0)
		for current := active; current != 0; current = e.parentOf(current) {
			leaving = append(leaving, current)
		}
		units = append(units, unit{run: func() error { return e.exitStates(leaving) }, footprint: e.exitFootprint(leaving)})
	}
	if err := e.performUnits(choiceExitOrder, exitingWherePrefix+e.stateMachine.Name, units, true); err != nil {
		return err
	}
	e.activeConfig.reset()

	if err := e.runEffects(effects, e.descendantChain(0, target)); err != nil {
		return err
	}

	return e.enterOutside(trans, source, 0, target)
}

// enterOutside enters target below lca after the region set the transition left
// has been torn down, and finishes the move.
func (e *StateExecutor) enterOutside(trans *lower.Transition, source, lca, target program.StateID) error {
	entered, deepest, err := e.enterToward(lca, target, nil)
	if err != nil {
		return err
	}
	if e.state == StateTerminated {
		return nil
	}

	// Record the entered path: the deepest entered state of every orthogonal
	// region on it becomes that region's active state, and a target inside none
	// of them becomes the machine's single active state.
	onPath := e.branchesTo(0, deepest)
	for region, leaf := range onPath {
		e.setRegionState(region, leaf)
	}
	if len(onPath) == 0 && len(e.activeConfig.regionStates) == 0 {
		e.setSimpleState(deepest)
	}

	e.stateStack = e.rootToLeaf(deepest)
	if err := e.scheduleFromEntered(entered); err != nil {
		return err
	}
	if err := e.completeIfDone(deepest); err != nil {
		return fmt.Errorf("complete state machine: %w", err)
	}
	e.recordTransitionTrace(trans, source, target)
	return nil
}

// rootToLeaf returns state's ancestors and state itself, outermost first.
func (e *StateExecutor) rootToLeaf(state program.StateID) []program.StateID {
	chain := e.getParentChain(state)
	path := make([]program.StateID, len(chain))
	for i, s := range chain {
		path[len(chain)-1-i] = s
	}
	return path
}

// recordTransitionTrace notes one transition as coverage and records it in the
// trace, naming the state left and the state entered.
func (e *StateExecutor) recordTransitionTrace(trans *lower.Transition, source, target program.StateID) {
	var from string
	var fromPath []string
	if source != 0 {
		from, fromPath = e.nameOfState(source), e.statePathNames(source)
	}
	e.ctx.noteTransitionTaken(e.self, e.stateMachine, fromPath, e.statePathNames(target), trans)
	if e.trace() == nil {
		return
	}
	e.trace().RecordStateTransition(e.traceOrigin(), from, e.nameOfState(target), triggerName(trans.Trigger))
}

// orderedActiveRegions returns the active orthogonal regions in declaration
// order. The order regions react to a broadcast event in is observable, so it
// must not depend on map iteration order.
func (e *StateExecutor) orderedActiveRegions() []program.RegionID {
	regions := make([]program.RegionID, 0, len(e.activeConfig.regionStates))
	for _, region := range e.topRegions() {
		if e.regionIsActive(region) {
			regions = append(regions, region)
		}
	}
	for _, state := range e.graph.StateIDs() {
		for _, region := range e.regionsOf(state) {
			if e.regionIsActive(region) {
				regions = append(regions, region)
			}
		}
	}
	return regions
}
