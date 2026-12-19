package runtime

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// The executor asks the graph for a machine's structure by id; these put the question
// for a declaration it holds and hand the answer back as declarations.

// parentOf is the state's parent, nil for a state without one.
func (e *StateExecutor) parentOf(state *ast.StateNode) *ast.StateNode {
	return e.stateDecl(e.graph.ParentOf(e.stateID(state)))
}

// regionOf is the region that declares the state, nil for a state in none.
func (e *StateExecutor) regionOf(state *ast.StateNode) *ast.StateRegion {
	return e.regionDecl(e.graph.StateRegion(e.stateID(state)))
}

// regionsOf are the composite state's regions in declaration order, nil for a simple state.
func (e *StateExecutor) regionsOf(state *ast.StateNode) []*ast.StateRegion {
	return e.regionDecls(e.graph.RegionsOf(e.stateID(state)))
}

// composite reports whether the state owns regions.
func (e *StateExecutor) composite(state *ast.StateNode) bool {
	return len(e.graph.RegionsOf(e.stateID(state))) > 0
}

// topRegions are the machine's own orthogonal regions, in declaration order.
func (e *StateExecutor) topRegions() []*ast.StateRegion {
	return e.regionDecls(e.graph.TopRegionIDs())
}

// regionOwner is the composite state owning the region, nil for a region of the machine.
func (e *StateExecutor) regionOwner(region *ast.StateRegion) *ast.StateNode {
	return e.stateDecl(e.graph.RegionOwnerOf(e.regionID(region)))
}

// regionState is the graph-only owner standing for a synthesized region, nil for none.
func (e *StateExecutor) regionState(region *ast.StateRegion) *ast.StateNode {
	return e.stateDecl(e.graph.RegionStateOf(e.regionID(region)))
}

// hidden reports whether the state is a graph-only owner synthesized for a parallel region.
func (e *StateExecutor) hidden(state *ast.StateNode) bool {
	return e.graph.Hidden(e.stateID(state))
}

// hiddenRegion is the region a graph-only owner stands for, nil for a visible state.
func (e *StateExecutor) hiddenRegion(state *ast.StateNode) *ast.StateRegion {
	return e.regionDecl(e.graph.HiddenRegion(e.stateID(state)))
}

// transitionsFrom are the transitions leaving the vertex, in declaration order.
func (e *StateExecutor) transitionsFrom(vertex ast.Node) []*lower.Transition {
	return e.graph.TransitionsOf(e.vertexRef(vertex))
}

// pseudostateOwner is the composite state declaring the pseudostate, nil for one of the machine.
func (e *StateExecutor) pseudostateOwner(ps *ast.PseudostateNode) *ast.StateNode {
	return e.stateDecl(e.graph.PseudostateOwnerOf(e.pseudoID(ps)))
}

// terminateOwner is the composite state declaring the terminate action, nil for one of the machine.
func (e *StateExecutor) terminateOwner(stop *ast.Usage) *ast.StateNode {
	return e.stateDecl(e.graph.TerminateOwnerOf(e.vertexRef(stop)))
}
