package runtime

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// What a caller holding the syntax tree reads of a run by declaration; the executor itself
// names every state, region and pseudostate by id (debug_ids.go).

// CurrentState returns the single active state's declaration, nil when regions are active or none is.
func (e *StateExecutor) CurrentState() ast.Node {
	if e.activeConfig.simpleState != 0 {
		return e.graph.StateOf(e.activeConfig.simpleState)
	}
	return nil
}

// ActiveStates returns the machine's active state configuration: the single
// active state, or one state per orthogonal region, in declaration order.
func (e *StateExecutor) ActiveStates() []*ast.StateNode {
	return e.stateDecls(e.activeStates())
}

// ActiveLeaves returns the innermost active states, one per active region, in
// region order; the composite states enclosing them are active too.
func (e *StateExecutor) ActiveLeaves() []*ast.StateNode {
	return e.stateDecls(e.activeLeaves())
}

// StateStack returns a copy of the state stack (active configuration).
func (e *StateExecutor) StateStack() []*ast.StateNode {
	return e.stateDecls(e.stateStack)
}

// EnclosingStates is EnclosingStateIDs of the state declared by state.
func (e *StateExecutor) EnclosingStates(state *ast.StateNode) []*ast.StateNode {
	return e.stateDecls(e.EnclosingStateIDs(e.graph.StateIDOf(state)))
}

// StatePath is StatePathOf the state declared by state.
func (e *StateExecutor) StatePath(state *ast.StateNode) string {
	return e.StatePathOf(e.graph.StateIDOf(state))
}

// RegionOf is the declaration of RegionIDOf the state declared by state, nil for none.
func (e *StateExecutor) RegionOf(state *ast.StateNode) *ast.StateRegion {
	return e.graph.Provenance.Region(e.RegionIDOf(e.graph.StateIDOf(state)))
}

// SetBreakpointAt is SetBreakpointOn the state or pseudostate vertex declares.
func (e *StateExecutor) SetBreakpointAt(vertex ast.Node) {
	e.SetBreakpointOn(e.graph.VertexOf(vertex))
}

// stateDecls maps ids to the states declared under them, in order.
func (e *StateExecutor) stateDecls(ids []program.StateID) []*ast.StateNode {
	if ids == nil {
		return nil
	}
	states := make([]*ast.StateNode, len(ids))
	for i, id := range ids {
		states[i] = e.graph.StateOf(id)
	}
	return states
}
