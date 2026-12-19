package runtime

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
)

// What a debugger reads of a run by declaration, by the ids of the graph's identity tables.

// CurrentStateID is the single active state, 0 when regions are active or none is.
func (e *StateExecutor) CurrentStateID() program.StateID {
	return e.activeConfig.simpleState
}

// ActiveStateIDs is ActiveStates by id.
func (e *StateExecutor) ActiveStateIDs() []program.StateID {
	return e.stateIDs(e.activeStates())
}

// ActiveLeafIDs is ActiveLeaves by id.
func (e *StateExecutor) ActiveLeafIDs() []program.StateID {
	return e.stateIDs(e.activeLeaves())
}

// StateStackIDs is StateStack by id.
func (e *StateExecutor) StateStackIDs() []program.StateID {
	return slices.Clone(e.stateStack)
}

// EnclosingStateIDs is EnclosingStates by id.
func (e *StateExecutor) EnclosingStateIDs(id program.StateID) []program.StateID {
	return e.stateIDs(e.EnclosingStates(e.stateDecl(id)))
}

// StateName is the name the state under id was declared with, "" for none.
func (e *StateExecutor) StateName(id program.StateID) string {
	if state := e.stateDecl(id); state != nil {
		return state.Name
	}
	return ""
}

// StatePathOf is StatePath by id, "" for no state.
func (e *StateExecutor) StatePathOf(id program.StateID) string {
	if state := e.stateDecl(id); state != nil {
		return e.StatePath(state)
	}
	return ""
}

// RegionIDOf is RegionOf by id, 0 for a state outside every region.
func (e *StateExecutor) RegionIDOf(id program.StateID) program.RegionID {
	if state := e.stateDecl(id); state != nil {
		return e.regionID(e.RegionOf(state))
	}
	return 0
}

// VertexName is StateVertexName of the vertex under ref.
func (e *StateExecutor) VertexName(ref program.VertexRef) string {
	return StateVertexName(e.vertexDecl(ref))
}

// SetBreakpointOn is SetBreakpointAt by reference: other vertices are ignored.
func (e *StateExecutor) SetBreakpointOn(ref program.VertexRef) {
	e.SetBreakpointAt(e.vertexDecl(ref))
}

// PausedVertex is PausedAt by reference, the zero reference when no run paused.
func (e *StateExecutor) PausedVertex() program.VertexRef {
	return e.pausedAt
}

// FiredTransition is the lowered transition a firing took, nil for an entry transition.
func (e *StateExecutor) FiredTransition(f FiredTransition) *lower.Transition {
	if !f.Entry.IsZero() {
		return nil
	}
	return e.transDecl(f.Transition)
}

// FiredEntry is the lowered entry transition a firing took, nil for any other firing.
func (e *StateExecutor) FiredEntry(f FiredTransition) *lower.EntryTransition {
	if f.Entry.IsZero() {
		return nil
	}
	entries := e.graph.EntryTransitionsOf(f.Entry.Owner)
	if f.Entry.Region != 0 {
		entries = e.graph.RegionEntryTransitions(f.Entry.Region)
	}
	if i := f.Entry.Index - 1; i >= 0 && i < len(entries) {
		return entries[i]
	}
	return nil
}

// Name is ActionNodeName of the node the reference names.
func (r NodeRef) Name() string {
	return ActionNodeName(r.Node())
}

// FlowNode is the reference as the lowered graphs name a node.
func (r NodeRef) FlowNode() lower.FlowNode {
	return lower.FlowNode(r)
}

// FlowNodes is the references as the lowered graphs name nodes, in order.
func FlowNodes(refs []NodeRef) []lower.FlowNode {
	if refs == nil {
		return nil
	}
	nodes := make([]lower.FlowNode, len(refs))
	for i, ref := range refs {
		nodes[i] = ref.FlowNode()
	}
	return nodes
}

// At is the node the token stands at by reference: the zero NodeRef for the token of
// a state-space run, which stands at no node of the flow.
func (t Token) At() NodeRef {
	if t.Location.Node() == nil {
		return NodeRef{}
	}
	return t.Location
}

// NodeName is ActionNodeName of the declaration the token stands at.
func (t Token) NodeName() string {
	return ActionNodeName(t.Node())
}

// Form is how the node the token stands at was written, FormOther for the action a
// state-space run's token stands at; false for a token standing nowhere.
func (t Token) Form() (lower.NodeForm, bool) {
	if at := t.At(); at.Graph != nil {
		return at.Graph.FormOf(at.ID), true
	}
	return lower.FormOther, t.Node() != nil
}

// BreakpointOn is BreakpointAt by reference: within and node as the lowered graphs name them.
func (e *ActionExecutor) BreakpointOn(within []lower.FlowNode, node lower.FlowNode) (NodeBreakpoint, bool) {
	path := make([]NodeRef, len(within))
	for i, outer := range within {
		path[i] = NodeRef(outer)
	}
	return e.BreakpointAt(NodesOf(path), NodeRef(node).Node())
}
