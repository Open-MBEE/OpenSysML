package runtime

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// The conversions a test holding a declaration makes to and from the ids the executor keeps.

func (e *StateExecutor) stateID(state *ast.StateNode) program.StateID {
	return e.graph.StateIDOf(state)
}

func (e *StateExecutor) stateDecl(id program.StateID) *ast.StateNode { return e.graph.StateOf(id) }

func (e *StateExecutor) regionID(region *ast.StateRegion) program.RegionID {
	return e.graph.RegionIDOf(region)
}

func (e *StateExecutor) regionDecl(id program.RegionID) *ast.StateRegion {
	return e.graph.Provenance.Region(id)
}

func (e *StateExecutor) pseudoID(ps *ast.PseudostateNode) program.PseudoID {
	return e.graph.PseudoIDOf(ps)
}

func (e *StateExecutor) pseudoDecl(id program.PseudoID) *ast.PseudostateNode {
	return e.graph.Provenance.Pseudostate(id)
}
