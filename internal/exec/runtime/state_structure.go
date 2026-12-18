package runtime

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// The executor asks the graph for a machine's structure by id; these put the question
// for a declaration it holds and hand the answer back as declarations.

// parentOf is the state's parent, 0 for a state without one.
func (e *StateExecutor) parentOf(state program.StateID) program.StateID {
	return e.graph.ParentOf(state)
}

// regionOf is the region that declares the state, 0 for a state in none.
func (e *StateExecutor) regionOf(state program.StateID) program.RegionID {
	return e.graph.StateRegion(state)
}

// regionsOf are the composite state's regions in declaration order, nil for a simple state.
func (e *StateExecutor) regionsOf(state program.StateID) []program.RegionID {
	return e.graph.RegionsOf(state)
}

// composite reports whether the state owns regions.
func (e *StateExecutor) composite(state program.StateID) bool {
	return len(e.graph.RegionsOf(state)) > 0
}

// topRegions are the machine's own orthogonal regions, in declaration order.
func (e *StateExecutor) topRegions() []program.RegionID {
	return e.graph.TopRegionIDs()
}

// regionOwner is the composite state owning the region, 0 for a region of the machine.
func (e *StateExecutor) regionOwner(region program.RegionID) program.StateID {
	return e.graph.RegionOwnerOf(region)
}

// regionState is the graph-only owner standing for a synthesized region, 0 for none.
func (e *StateExecutor) regionState(region program.RegionID) program.StateID {
	return e.graph.RegionStateOf(region)
}

// hidden reports whether the state is a graph-only owner synthesized for a parallel region.
func (e *StateExecutor) hidden(state program.StateID) bool {
	return e.graph.Hidden(state)
}

// hiddenRegion is the region a graph-only owner stands for, 0 for a visible state.
func (e *StateExecutor) hiddenRegion(state program.StateID) program.RegionID {
	return e.graph.HiddenRegion(state)
}

// transitionsFrom are the transitions leaving the vertex, in declaration order.
func (e *StateExecutor) transitionsFrom(vertex program.VertexRef) []*lower.Transition {
	return e.graph.TransitionsOf(vertex)
}

// pseudostateOwner is the composite state declaring the pseudostate, 0 for one of the machine.
func (e *StateExecutor) pseudostateOwner(ps program.PseudoID) program.StateID {
	return e.graph.PseudostateOwnerOf(ps)
}

// terminateOwner is the composite state declaring the terminate action, 0 for one of the machine.
func (e *StateExecutor) terminateOwner(stop *ast.Usage) program.StateID {
	return e.graph.TerminateOwnerOf(e.vertexRef(stop))
}
