package runtime

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
)

// unit is one queue of a unit front: the body performing its units and what
// they may touch, by which the draws among queues are classified.
type unit struct {
	run       func() error
	footprint lower.Footprint
}

// unknownFootprint stands for units whose touches are not decidable from the
// lowered graph; it conflicts with every alternative, so a draw over it is
// reported as order-dependent rather than silently taken for independent.
func unknownFootprint() lower.Footprint {
	return lower.Footprint{Dynamic: true}
}

// behaviorsFootprint is what running the behaviors touches.
func (e *StateExecutor) behaviorsFootprint(behaviors []lower.StateBehavior) lower.Footprint {
	var fp lower.Footprint
	for _, behavior := range behaviors {
		fp = unionFootprints(fp, e.graph.BehaviorFootprint(behavior))
	}
	return fp
}

// exitFootprint is what exiting the states touches: their exit behaviors.
func (e *StateExecutor) exitFootprint(states []program.StateID) lower.Footprint {
	var fp lower.Footprint
	for _, state := range states {
		if behaviors := e.graph.BehaviorsOf(state); behaviors != nil {
			fp = unionFootprints(fp, e.behaviorsFootprint(behaviors.Exit))
		}
	}
	return fp
}

// enterFootprint is what entering state and starting what it does touches.
func (e *StateExecutor) enterFootprint(state program.StateID) lower.Footprint {
	behaviors := e.graph.BehaviorsOf(state)
	if behaviors == nil {
		return lower.Footprint{}
	}
	return unionFootprints(e.behaviorsFootprint(behaviors.Entry), e.behaviorsFootprint(behaviors.Do))
}

// regionEntryFootprint is what entering the region may touch, whichever state
// it starts in: entering and starting any state under it, the effects along its
// entry transitions and those of the pseudostates it crosses, and the effects
// routed to it.
func (e *StateExecutor) regionEntryFootprint(entry *regionEntry) lower.Footprint {
	var fp lower.Footprint
	for _, eff := range entry.effects {
		fp = unionFootprints(fp, e.behaviorsFootprint([]lower.StateBehavior{eff.behavior}))
	}
	transitions := e.graph.TransitionFootprints()
	var regions []program.RegionID
	for regions = append(regions, entry.region); len(regions) > 0; {
		region := regions[len(regions)-1]
		regions = regions[:len(regions)-1]
		if owner := e.regionState(region); owner != 0 {
			fp = unionFootprints(fp, e.enterFootprint(owner))
		}
		for _, start := range e.startOf(regionBody(region)) {
			fp = unionFootprints(fp, e.behaviorsFootprint(start.Effect))
		}
		for _, ref := range e.graph.RegionVertices(region) {
			switch ref.Kind {
			case program.VertexState:
				v := ref.State()
				fp = unionFootprints(fp, e.enterFootprint(v))
				for _, start := range e.startOf(stateBody(v)) {
					fp = unionFootprints(fp, e.behaviorsFootprint(start.Effect))
				}
				regions = append(regions, e.regionsOf(v)...)
			case program.VertexPseudostate:
				v := ref.Pseudo()
				for _, trans := range e.transitionsFrom(program.PseudoVertex(v)) {
					fp = unionFootprints(fp, transitions[trans])
				}
			}
		}
	}
	return fp
}

// headFootprint is what the unit a head names may touch: entering a state and
// starting what it does, one token move of a do behavior, or, for a unit the
// graph does not name, whatever it touches.
func (e *StateExecutor) headFootprint(head unitHead) lower.Footprint {
	state := head.at
	if state == 0 {
		return unknownFootprint()
	}
	if head.doStep {
		return doStepFootprint(e, state)
	}
	return e.enterFootprint(state)
}

// heldEntryFootprint is what resuming a paused composite entry may touch:
// entering each region it still has to enter.
func (e *StateExecutor) heldEntryFootprint(item heldEntry) lower.Footprint {
	var fp lower.Footprint
	for _, region := range item.regions {
		entry := &regionEntry{region: region, container: item.owner, branches: item.branches, target: item.branches[region]}
		fp = unionFootprints(fp, e.regionEntryFootprint(entry))
	}
	return fp
}

// eventFootprint is what dispatching the occurrence may touch: firing any
// transition out of an active state its trigger reacts to. A trigger whose
// match cannot be read is taken to react.
func (e *StateExecutor) eventFootprint(event Event) lower.Footprint {
	var fp lower.Footprint
	footprints := e.graph.TransitionFootprints()
	seen := make(map[program.StateID]bool)
	for _, leaf := range e.activeStates() {
		for _, state := range e.getParentChain(leaf) {
			if seen[state] {
				continue
			}
			seen[state] = true
			for _, trans := range e.transitionsFrom(program.StateVertex(state)) {
				matches, err := e.matchesEvent(trans, &event)
				if err != nil {
					return unknownFootprint()
				}
				if !matches {
					continue
				}
				fp = unionFootprints(fp, footprints[trans])
				if channel, takes := triggerChannel(trans); takes {
					fp.Accepts = append(fp.Accepts, channel)
				}
			}
		}
	}
	return withDrop(e, fp)
}
