package lower

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// StateName is the name the state under id declares, empty for an id of no state.
func (g *StateGraph) StateName(id program.StateID) string {
	if state := g.StateOf(id); state != nil {
		return state.Name
	}
	return ""
}

// RegionName is the name the region under id declares, empty for an id of no region.
func (g *StateGraph) RegionName(id program.RegionID) string {
	if region := g.Provenance.Region(id); region != nil {
		return region.Name
	}
	return ""
}

// PseudoName is the name the pseudostate under id declares, empty for an id of none.
func (g *StateGraph) PseudoName(id program.PseudoID) string {
	if ps := g.Provenance.Pseudostate(id); ps != nil {
		return ps.Name
	}
	return ""
}

// PseudoKind is the kind of the pseudostate under id.
func (g *StateGraph) PseudoKind(id program.PseudoID) program.PseudostateKind {
	if ps := g.Provenance.Pseudostate(id); ps != nil {
		return PseudostateKindOf(ps.Kind)
	}
	return 0
}

// ForkOwner is the parallel state whose regions the fork's branches enter.
func (g *StateGraph) ForkOwner(plan *ForkPlan) program.StateID {
	return g.StateIDOf(plan.owner)
}

// ForkBranch is the branch of the fork that enters region, nil for a region it leaves to its default.
func (g *StateGraph) ForkBranch(plan *ForkPlan, region program.RegionID) *Transition {
	return plan.branches[g.Provenance.Region(region)]
}

// ForkTargets is the state each region a branch of the fork enters starts in.
func (g *StateGraph) ForkTargets(plan *ForkPlan) map[program.RegionID]program.StateID {
	targets := make(map[program.RegionID]program.StateID, len(plan.branches))
	for region, branch := range plan.branches {
		targets[g.RegionIDOf(region)] = branch.TargetRef.State()
	}
	return targets
}

// JoinOwner is the parallel state whose regions the join's segments leave.
func (g *StateGraph) JoinOwner(plan *JoinPlan) program.StateID {
	return g.StateIDOf(plan.owner)
}

// JoinRegion is the region the segment of the join leaves, 0 for a transition that is none of its segments.
func (g *StateGraph) JoinRegion(plan *JoinPlan, segment *Transition) program.RegionID {
	return g.RegionIDOf(plan.Regions[segment])
}

// RunToCompletionAt is the effective run-to-completion configuration of the state, the machine's for 0.
func (g *StateGraph) RunToCompletionAt(id program.StateID) RunToCompletion {
	return g.RunToCompletionOf(g.StateOf(id))
}

// RunToCompletionScope is the state the configuration of the state under id names as its
// scope, 0 for the machine and for a configuration naming none.
func (g *StateGraph) RunToCompletionScope(id program.StateID) program.StateID {
	return g.StateIDOf(g.RunToCompletionAt(id).scope)
}

// RunToCompletionOwner is the state owning the data the configuration's value reads, 0 for the machine.
func (g *StateGraph) RunToCompletionOwner(id program.StateID) program.StateID {
	return g.StateIDOf(g.RunToCompletionAt(id).valueOwner)
}

// BranchFootprintsOut is BranchFootprintsFrom for the origin under id, 0 for none.
func (g *StateGraph) BranchFootprintsOut(origin program.StateID, segs []*Transition) []Footprint {
	return g.BranchFootprintsFrom(g.StateOf(origin), segs)
}

// JoinFootprints is JoinSegmentFootprints for the join under id.
func (g *StateGraph) JoinFootprints(join program.PseudoID, segs []*Transition) []Footprint {
	return g.JoinSegmentFootprints(g.Provenance.Pseudostate(join), segs)
}

// RegionVertices are the states and pseudostates the region under id declares, in declaration order.
func (g *StateGraph) RegionVertices(id program.RegionID) []program.VertexRef {
	region := g.Provenance.Region(id)
	if region == nil {
		return nil
	}
	var vertices []program.VertexRef
	for _, node := range region.States {
		if ref := g.VertexOf(node); !ref.IsZero() {
			vertices = append(vertices, ref)
		}
	}
	return vertices
}

// StateSpan is where the state under id was written, the zero span for an id of no state.
func (g *StateGraph) StateSpan(id program.StateID) source.Span {
	if state := g.StateOf(id); state != nil {
		return state.Span()
	}
	return source.Span{}
}

// TransitionGroupsOf is TransitionGroups for the transitions out of the vertex under ref.
func (g *StateGraph) TransitionGroupsOf(ref program.VertexRef, transitions []*Transition) [][]int {
	return TransitionGroups(g.VertexDecl(ref), transitions)
}

// StateIDNamed is StateNamed by id: the state a name or feature chain written in scope names.
func (g *StateGraph) StateIDNamed(scope *symbols.Scope, target ast.Node) (program.StateID, bool) {
	state, ok := g.StateNamed(scope, target)
	if !ok {
		return 0, false
	}
	return g.StateIDOf(state), true
}

// DeclaredStateIDs is DeclaredStates by id.
func (g *StateGraph) DeclaredStateIDs() []program.StateID {
	states := g.DeclaredStates()
	ids := make([]program.StateID, len(states))
	for i, state := range states {
		ids[i] = g.StateIDOf(state)
	}
	return ids
}

// StateSymbolAt is the symbol declaring the state under id, the machine state included;
// nil for a state synthesized without one.
func (g *StateGraph) StateSymbolAt(id program.StateID) *symbols.Symbol {
	return g.StateSymbol(g.StateOf(id))
}

// StepEnters are the states the step enters, in order.
func (g *StateGraph) StepEnters(step TransitionStep) []program.StateID {
	ids := make([]program.StateID, len(step.Enters))
	for i, state := range step.Enters {
		ids[i] = g.StateIDOf(state)
	}
	return ids
}
