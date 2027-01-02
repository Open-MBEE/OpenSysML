package runtime

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// The executor's own records name states, regions, pseudostates and transitions by
// the graph-local ids lowering assigns; these read what the graph states of an id.

// machineID is the id the executor gives the machine state, which lowering keeps
// out of the state table: one past the last numbered state.
func (e *StateExecutor) machineID() program.StateID {
	return e.graph.MachineID()
}

// machine is the machine state, 0 for a graph declaring none.
func (e *StateExecutor) machine() program.StateID {
	if e.graph.StateOf(e.machineID()) == nil {
		return 0
	}
	return e.machineID()
}

// stateOrigin is the origin lowering recorded for state; the zero Origin for the
// machine state, which the table leaves out.
func (e *StateExecutor) stateOrigin(state program.StateID) program.Origin {
	if int(state) < len(e.graph.Origins) {
		return e.graph.Origins[state]
	}
	return program.Origin{}
}

// transID is the graph-local id of trans, 0 for nil.
func (e *StateExecutor) transID(trans *lower.Transition) program.TransID {
	if trans == nil {
		return 0
	}
	return e.graph.TransID[trans]
}

// transDecl is the transition lowered under id, nil for 0.
func (e *StateExecutor) transDecl(id program.TransID) *lower.Transition {
	return e.graph.Provenance.Transition(id)
}

// transIDs maps transitions to their ids, in order.
func (e *StateExecutor) transIDs(transitions []*lower.Transition) []program.TransID {
	if transitions == nil {
		return nil
	}
	ids := make([]program.TransID, len(transitions))
	for i, trans := range transitions {
		ids[i] = e.transID(trans)
	}
	return ids
}

// vertexRef names a state, pseudostate or terminate action vertex by id; the zero
// reference for nil or any other node.
func (e *StateExecutor) vertexRef(node ast.Node) program.VertexRef {
	return e.graph.VertexOf(node)
}

// vertexDecl is the node declared under ref, nil for the zero reference.
func (e *StateExecutor) vertexDecl(ref program.VertexRef) ast.Node {
	return e.graph.VertexDecl(ref)
}

// guardOf is the guard behind id in the machine's table as written, nil for none.
func (e *StateExecutor) guardOf(id program.ExprID) ast.Node {
	if id == 0 {
		return nil
	}
	return written(e.graph.Exprs.Entry(id))
}

// terminateDecl is the terminate action usage under ref, nil for any other reference.
func (e *StateExecutor) terminateDecl(ref program.VertexRef) *ast.Usage {
	stop, _ := e.vertexDecl(ref).(*ast.Usage)
	return stop
}

// nameOfState is the name the state under id declares, empty for 0.
func (e *StateExecutor) nameOfState(id program.StateID) string {
	return e.graph.StateName(id)
}

// regionName is the name the region under id declares, empty for 0.
func (e *StateExecutor) regionName(id program.RegionID) string {
	return e.graph.RegionName(id)
}

// pseudoName is the name the pseudostate under id declares, empty for 0.
func (e *StateExecutor) pseudoName(id program.PseudoID) string {
	return e.graph.PseudoName(id)
}

// pseudoKind is the kind of the pseudostate under id.
func (e *StateExecutor) pseudoKind(id program.PseudoID) ast.PseudostateKind {
	return ast.PseudostateKind(e.graph.PseudoKind(id))
}

// bodyRef names the body a machine's entry transitions are written in: that of a state,
// the machine's own for the zero state, or that of a region.
type bodyRef struct {
	state  program.StateID
	region program.RegionID
}

// stateBody is the body of the state under id, the machine's own for 0.
func stateBody(id program.StateID) bodyRef { return bodyRef{state: id} }

// regionBody is the body of the region under id.
func regionBody(id program.RegionID) bodyRef { return bodyRef{region: id} }

// startOf are the transitions out of the entry action of body, in declaration order.
func (e *StateExecutor) startOf(body bodyRef) []*lower.EntryTransition {
	if body.region != 0 {
		return e.graph.RegionEntryTransitions(body.region)
	}
	return e.graph.StartOfState(body.state)
}

// nameOfVertex is the name of the state, pseudostate or terminate action under ref, empty
// for the zero reference.
func (e *StateExecutor) nameOfVertex(ref program.VertexRef) string {
	switch ref.Kind {
	case program.VertexState:
		return e.nameOfState(ref.State())
	case program.VertexPseudostate:
		return e.pseudoName(ref.Pseudo())
	}
	return StateVertexName(e.vertexDecl(ref))
}

// bodySpan is where the state or region whose body it is was written, the zero span for the machine's own.
func (e *StateExecutor) bodySpan(body bodyRef) source.Span {
	if body.region != 0 {
		site, _ := e.graph.RegionSite(body.region)
		return site.Span
	}
	return e.graph.StateSpan(body.state)
}

// vertexSpan is where the vertex under ref was written, the zero span for the zero reference.
func (e *StateExecutor) vertexSpan(ref program.VertexRef) source.Span {
	site, _ := e.graph.VertexSite(ref)
	return site.Span
}
