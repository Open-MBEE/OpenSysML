package runtime

import (
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
)

// What a debugger reads of a run, by the ids of the graph's identity tables.

// CurrentStateID is the single active state, 0 when regions are active or none is.
func (e *StateExecutor) CurrentStateID() program.StateID {
	return e.activeConfig.simpleState
}

// ActiveStateIDs is the machine's active state configuration: the single active
// state, or one state per orthogonal region, in declaration order.
func (e *StateExecutor) ActiveStateIDs() []program.StateID {
	return e.activeStates()
}

// ActiveLeafIDs is the innermost active states, one per active region, in region
// order; the composite states enclosing them are active too.
func (e *StateExecutor) ActiveLeafIDs() []program.StateID {
	return e.activeLeaves()
}

// StateStackIDs is a copy of the state stack (active configuration).
func (e *StateExecutor) StateStackIDs() []program.StateID {
	return slices.Clone(e.stateStack)
}

// StateName is the name the state under id was declared with, "" for none.
func (e *StateExecutor) StateName(id program.StateID) string {
	return e.nameOfState(id)
}

// VertexName is the name the state, pseudostate or terminate action under ref was declared with.
func (e *StateExecutor) VertexName(ref program.VertexRef) string {
	return e.nameOfVertex(ref)
}

// PausedVertex is the breakpoint state or pseudostate the last run paused at, the
// zero reference when none did.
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

// Name is the name a message calls the node the reference names by, as its flow records it.
func (r NodeRef) Name() string {
	return r.Graph.NodeName(r.ID)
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
	if at := t.At(); at.Graph != nil {
		return at.Name()
	}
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

// form is Form for a caller that takes a token standing nowhere, or at the action of
// a state-space run, as written in no form.
func (t Token) form() lower.NodeForm {
	form, _ := t.Form()
	return form
}

// BreakpointOn is BreakpointAt by reference: within and node as the lowered graphs name them.
func (e *ActionExecutor) BreakpointOn(within []lower.FlowNode, node lower.FlowNode) (NodeBreakpoint, bool) {
	path := make([]NodeRef, len(within))
	for i, outer := range within {
		path[i] = NodeRef(outer)
	}
	return e.BreakpointAt(NodesOf(path), NodeRef(node).Node())
}

// SetBreakpointOn pauses a run once the dispatch entering the state or passing through the
// pseudostate under ref completes, what is still due waiting; other vertices are ignored.
func (e *StateExecutor) SetBreakpointOn(ref program.VertexRef) {
	if ref.State() != 0 || ref.Pseudo() != 0 {
		e.breakpointNodes[ref] = true
	}
}

// EnclosingStateIDs returns the states written around state, outermost first;
// the owners lowering synthesizes for regions are not among them.
func (e *StateExecutor) EnclosingStateIDs(state program.StateID) []program.StateID {
	chain := e.getParentChain(state)
	out := make([]program.StateID, 0, len(chain))
	for i := len(chain) - 1; i >= 1; i-- {
		if e.hidden(chain[i]) {
			continue
		}
		out = append(out, chain[i])
	}
	return out
}

// StatePathOf is state's name qualified by the states written around it (`on.run`).
func (e *StateExecutor) StatePathOf(state program.StateID) string {
	enclosing := e.EnclosingStateIDs(state)
	parts := make([]string, 0, len(enclosing)+1)
	for _, s := range enclosing {
		parts = append(parts, e.nameOfState(s))
	}
	return strings.Join(append(parts, e.nameOfState(state)), ".")
}

// RegionIDOf returns the innermost orthogonal region a state stands in, or 0
// when the state is outside every region.
func (e *StateExecutor) RegionIDOf(state program.StateID) program.RegionID {
	for current := state; current != 0; current = e.parentOf(current) {
		if region := e.regionOf(current); region != 0 {
			return region
		}
		if region := e.hiddenRegion(current); region != 0 {
			return region
		}
	}
	return 0
}
