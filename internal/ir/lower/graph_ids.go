package lower

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// The records and tables of a lowered graph name their nodes and vertices by declaration;
// what follows names the same ones by the ids of the graph's identity tables.

// FlowNode names a node of a flow by its id there; the zero FlowNode names none.
type FlowNode struct {
	Graph *ActionGraph
	ID    program.NodeID
}

// Named reports whether the name is of a node.
func (n FlowNode) Named() bool { return n.Graph != nil }

// flowNode names node, a node of the graph, by its id there; nil is no node.
func (g *ActionGraph) flowNode(node ast.Node) FlowNode {
	if node == nil {
		return FlowNode{}
	}
	return FlowNode{Graph: g, ID: g.ids[node]}
}

// stampIDs writes, beside each node a record names, the id the graph gave it.
func (g *ActionGraph) stampIDs() {
	for id := range g.nodes {
		edges := g.nodes[id].edges
		for i := range edges {
			edges[i].SourceID, edges[i].TargetID = g.ids[edges[i].source], g.ids[edges[i].target]
		}
		flows := g.nodes[id].flows
		var index uint32
		for i := range flows {
			index++
			flows[i].SourceID, flows[i].TargetID = program.NodeID(tableIndex(id)), g.ids[flows[i].target]
			flows[i].Index = index
			for e := range edges {
				if edges[e].Carries && edges[e].decl == flows[i].decl && edges[e].Flow == 0 {
					edges[e].Flow = index
					break
				}
			}
		}
	}
	for _, bindings := range [][]PinBinding{g.Bindings, g.ValueBindings} {
		for i := range bindings {
			bindings[i] = g.withBindingIDs(bindings[i])
		}
	}
}

// withBindingIDs returns binding with the ids of the nodes its two ends name.
func (g *ActionGraph) withBindingIDs(binding PinBinding) PinBinding {
	binding.NodeID, binding.OtherNodeID = g.ids[binding.node], g.ids[binding.otherNode]
	binding.PathNodes = g.pathNodes(binding.node, binding.path)
	binding.OtherPathNodes = g.pathNodes(binding.otherNode, binding.otherPath)
	return binding
}

// pathNodes names the steps of a path under node, a node of the graph, each in the nested
// flow it is a node of; a step no nested flow holds, and those after it, name none.
func (g *ActionGraph) pathNodes(node ast.Node, path []ast.Node) []FlowNode {
	if len(path) == 0 {
		return nil
	}
	out := make([]FlowNode, len(path))
	current, in := node, g
	for i, step := range path {
		next, flow := in.nestedNode(current, func(_ *ActionGraph, candidate ast.Node) bool { return candidate == step })
		if flow == nil {
			break
		}
		out[i] = FlowNode{Graph: flow, ID: flow.ids[step]}
		current, in = next, flow
	}
	return out
}

// ends is the table of the graph's binding ends at a node's pin, nil for a graph with no table.
func (g *ActionGraph) ends() *ExprTable {
	if g.Exprs == nil {
		return nil
	}
	if g.Ends == nil {
		g.Ends = NewExprTable(g.resolver)
	}
	return g.Ends
}

// nodeIDs maps nodes of the graph to their ids, in order.
func (g *ActionGraph) nodeIDs(nodes []ast.Node) []program.NodeID {
	if len(nodes) == 0 {
		return nil
	}
	ids := make([]program.NodeID, len(nodes))
	for i, node := range nodes {
		ids[i] = g.ids[node]
	}
	return ids
}

// declsOf maps ids of the graph to the declarations behind them, in order.
func (g *ActionGraph) declsOf(ids []program.NodeID) []ast.Node {
	if len(ids) == 0 {
		return nil
	}
	decls := make([]ast.Node, len(ids))
	for i, id := range ids {
		decls[i] = g.Provenance.Node(id)
	}
	return decls
}

// NodeIDs are the ids of the graph's nodes, in graph order.
func (g *ActionGraph) NodeIDs() []program.NodeID {
	if g == nil || len(g.nodes) < 2 {
		return nil
	}
	ids := make([]program.NodeID, len(g.nodes)-1)
	for i := range ids {
		ids[i] = program.NodeID(tableIndex(i + 1))
	}
	return ids
}

// NodeCount is the number of nodes of the graph; their ids run from 1 to it.
func (g *ActionGraph) NodeCount() int {
	if g == nil || len(g.nodes) == 0 {
		return 0
	}
	return len(g.nodes) - 1
}

// InitialID is the node the flow's ordered part starts at, 0 for none.
func (g *ActionGraph) InitialID() program.NodeID { return g.initial }

// ConcurrentIDs are the composite subactions no succession leads to, in declaration
// order; shared, not to be modified.
func (g *ActionGraph) ConcurrentIDs() []program.NodeID { return g.concurrent }

// StartIDs are the nodes a performance of the flow starts at: Starts by id.
func (g *ActionGraph) StartIDs() []program.NodeID { return g.nodeIDs(g.Starts()) }

// FinalIDs are the flow's final nodes; shared, not to be modified.
func (g *ActionGraph) FinalIDs() []program.NodeID { return g.finals }

// EnclosingNodeID is the node of Enclosing the flow runs under, 0 for the outermost flow.
func (g *ActionGraph) EnclosingNodeID() program.NodeID {
	if g.Enclosing == nil {
		return 0
	}
	return g.enclosingNode
}

// EdgesOf are the successions out of the node, in declaration order; shared, not to be modified.
func (g *ActionGraph) EdgesOf(id program.NodeID) []ActionEdge { return g.node(id).edges }

// IncomingOf are the successions into the node, in the declaration order of the
// nodes they leave; shared, not to be modified.
func (g *ActionGraph) IncomingOf(id program.NodeID) []ActionEdge {
	g.incomingOnce.Do(func() {
		g.incoming = make([][]ActionEdge, len(g.nodes))
		for source := range g.nodes {
			for _, edge := range g.nodes[source].edges {
				if edge.TargetID != 0 {
					g.incoming[edge.TargetID] = append(g.incoming[edge.TargetID], edge)
				}
			}
		}
	})
	if id == 0 || int(id) >= len(g.incoming) {
		return nil
	}
	return g.incoming[id]
}

// FlowsOf are the object flows out of the node; shared, not to be modified.
func (g *ActionGraph) FlowsOf(id program.NodeID) []ObjectFlow { return g.node(id).flows }

// BodyOf are the statements the node executes, in declaration order.
func (g *ActionGraph) BodyOf(id program.NodeID) []Statement { return g.node(id).body }

// FeaturesOf are the parameters and attributes the node declares itself, in declaration order.
func (g *ActionGraph) FeaturesOf(id program.NodeID) []Feature { return g.node(id).features }

// AcceptOf is the message the node waits for, false for a node that accepts none.
func (g *ActionGraph) AcceptOf(id program.NodeID) (Accept, bool) {
	if accept := g.node(id).accept; accept != nil {
		return *accept, true
	}
	return Accept{}, false
}

// SubflowOf is the flow the node's own members state, nil for a node stating none.
func (g *ActionGraph) SubflowOf(id program.NodeID) *Subflow { return g.node(id).subflow }

// StatementRun reports whether the node stands for a run of statements of a block's own flow.
func (g *ActionGraph) StatementRun(id program.NodeID) bool { return g.node(id).statementRun }

// NodeIDOf is the id the graph gives the declaration node, false for one that is no node of it.
func (g *ActionGraph) NodeIDOf(node ast.Node) (program.NodeID, bool) {
	if g == nil {
		return 0, false
	}
	id, ok := g.ids[node]
	return id, ok
}

// DeclOf is the declaration behind id, nil for none: what a record of the node names it by.
func (g *ActionGraph) DeclOf(id program.NodeID) ast.Node {
	if g == nil {
		return nil
	}
	return g.Provenance.Node(id)
}

// StatementOrderOf is the order metadata of the node's body in a calculation or constraint flow, nil for none.
func (g *ActionGraph) StatementOrderOf(id program.NodeID) *StatementOrder { return g.node(id).order }

// PerformedOf is the inherited action a redefining node performs, false for a node with an invocation of its own.
func (g *ActionGraph) PerformedOf(id program.NodeID) (PerformedType, bool) {
	if performs := g.node(id).performs; performs != nil {
		return *performs, true
	}
	return PerformedType{}, false
}

// MergedTypeOf is the typing whose body was merged into the node's subflow, false for a node with none.
func (g *ActionGraph) MergedTypeOf(id program.NodeID) (PerformedType, bool) {
	if merged := g.node(id).mergedType; merged != nil {
		return *merged, true
	}
	return PerformedType{}, false
}

// BindingFootprintOf is the footprint of the pin bindings the node's performance settles.
func (g *ActionGraph) BindingFootprintOf(id program.NodeID) Footprint {
	if g == nil {
		return Footprint{}
	}
	if list := g.bindingFootprintList(); id != 0 && int(id) < len(list) {
		return list[id]
	}
	return Footprint{}
}

// BlockNodesOf are the action nodes the blocks of the node's body declare, in
// declaration order, each in the block flow it is a node of.
func (g *ActionGraph) BlockNodesOf(id program.NodeID) []FlowNode {
	nodes := g.node(id).blockNodes
	if len(nodes) == 0 {
		return nil
	}
	refs := make([]FlowNode, 0, len(nodes))
	for _, node := range nodes {
		if flow := nestedFlow(g, id, node); flow != nil {
			refs = append(refs, FlowNode{Graph: flow, ID: flow.ids[node]})
		}
	}
	return refs
}

// BlockNodeOf is node among the action nodes the blocks of the body of the node behind
// id declare, in the block flow it is a node of; false when it is none of them.
func (g *ActionGraph) BlockNodeOf(id program.NodeID, node ast.Node) (FlowNode, bool) {
	if !slices.Contains(g.node(id).blockNodes, node) {
		return FlowNode{}, false
	}
	flow := nestedFlow(g, id, node)
	if flow == nil {
		return FlowNode{}, false
	}
	return FlowNode{Graph: flow, ID: flow.ids[node]}, true
}

// NodeAt is the id of the node of the graph declared at the place at names; false for none.
func (g *ActionGraph) NodeAt(at program.Origin) (program.NodeID, bool) {
	if g == nil {
		return 0, false
	}
	for i := 1; i < len(g.Origins); i++ {
		if g.Origins[i].SameDeclaration(at) {
			return program.NodeID(tableIndex(i)), true
		}
	}
	return 0, false
}

// BlockNodeAt is BlockNodeOf for the node declared at the place at names.
func (g *ActionGraph) BlockNodeAt(id program.NodeID, at program.Origin) (FlowNode, bool) {
	for _, node := range g.node(id).blockNodes {
		flow := nestedFlow(g, id, node)
		if flow != nil && flow.OriginOf(node).SameDeclaration(at) {
			return FlowNode{Graph: flow, ID: flow.ids[node]}, true
		}
	}
	return FlowNode{}, false
}

// MachineID is the id of the machine state, which the state table leaves out: one
// past the last numbered state; 0 for nil and for a graph whose states are not numbered.
func (g *StateGraph) MachineID() program.StateID {
	if g == nil {
		return 0
	}
	return g.machineID
}

// StateIDOf is the id of a state of the graph, the machine state included; 0 for nil.
func (g *StateGraph) StateIDOf(state *ast.StateNode) program.StateID {
	if state == nil {
		return 0
	}
	if state == g.machineNode() {
		return g.MachineID()
	}
	return g.idOf[state]
}

// StateOf is the state under id, the machine state included; nil for 0.
func (g *StateGraph) StateOf(id program.StateID) *ast.StateNode {
	if g.machineNode() != nil && id == g.MachineID() {
		return g.machineNode()
	}
	return g.Provenance.State(id)
}

// RegionIDOf is the id of a region of the graph; 0 for nil.
func (g *StateGraph) RegionIDOf(region *ast.StateRegion) program.RegionID {
	if region == nil {
		return 0
	}
	return g.regionIDOf[region]
}

// PseudoIDOf is the id of a pseudostate of the graph; 0 for nil.
func (g *StateGraph) PseudoIDOf(ps *ast.PseudostateNode) program.PseudoID {
	if ps == nil {
		return 0
	}
	return g.pseudoIDOf[ps]
}

// VertexOf names a state, pseudostate or terminate action of the graph by id; the
// zero reference for nil or any other node.
func (g *StateGraph) VertexOf(node ast.Node) program.VertexRef {
	switch n := node.(type) {
	case *ast.StateNode:
		return program.StateVertex(g.StateIDOf(n))
	case *ast.PseudostateNode:
		if n != nil {
			return program.PseudoVertex(g.pseudoIDOf[n])
		}
	case *ast.Usage:
		if i := g.terminateIndex(n); i >= 0 {
			return program.TerminateVertex(tableIndex(i + 1))
		}
	}
	return program.VertexRef{}
}

// VertexDecl is the declaration ref names, nil for the zero reference.
func (g *StateGraph) VertexDecl(ref program.VertexRef) ast.Node {
	switch ref.Kind {
	case program.VertexState:
		if state := g.StateOf(ref.State()); state != nil {
			return state
		}
	case program.VertexPseudostate:
		if ps := g.Provenance.Pseudostate(ref.Pseudo()); ps != nil {
			return ps
		}
	case program.VertexTerminate:
		if stop := g.terminateAt(int(ref.Index) - 1); stop != nil {
			return stop
		}
	}
	return nil
}

// stampIDs writes, beside each state and vertex a record names, the id the graph gave it.
func (g *StateGraph) stampIDs() {
	behaviors := func(list []StateBehavior) {
		for i := range list {
			list[i].OwnerID = g.StateIDOf(list[i].owner)
		}
	}
	for _, own := range g.draft.Behaviors {
		behaviors(own.Entry)
		behaviors(own.Do)
		behaviors(own.Exit)
	}
	for usage, behavior := range g.draft.TerminateBehaviors {
		behavior.OwnerID = g.StateIDOf(behavior.owner)
		g.draft.TerminateBehaviors[usage] = behavior
	}
	for _, transitions := range g.draft.Transitions {
		for _, trans := range transitions {
			trans.SourceRef, trans.TargetRef = g.VertexOf(trans.source), g.VertexOf(trans.target)
			trans.OwnerID = g.StateIDOf(trans.owner)
			behaviors(trans.Effect)
		}
	}
	for _, entries := range g.draft.EntryTransitions {
		for _, entry := range entries {
			entry.TargetID = g.StateIDOf(entry.target)
			if entry.via != nil {
				entry.ViaID = g.pseudoIDOf[entry.via]
			}
			behaviors(entry.Effect)
		}
	}
}

// stateIDs maps states of the graph to their ids, in order.
func (g *StateGraph) stateIDs(states []*ast.StateNode) []program.StateID {
	if len(states) == 0 {
		return nil
	}
	ids := make([]program.StateID, len(states))
	for i, state := range states {
		ids[i] = g.StateIDOf(state)
	}
	return ids
}

// regionIDs maps regions of the graph to their ids, in order.
func (g *StateGraph) regionIDs(regions []*ast.StateRegion) []program.RegionID {
	if len(regions) == 0 {
		return nil
	}
	ids := make([]program.RegionID, len(regions))
	for i, region := range regions {
		ids[i] = g.regionIDOf[region]
	}
	return ids
}

// StateIDs are the machine's states, nested ones included, in the order of States.
func (g *StateGraph) StateIDs() []program.StateID {
	if g.draft == nil {
		return g.stateOrder
	}
	return g.stateIDs(g.stateDecls())
}

// InitialID is the state a machine without top-level regions starts in, 0 for none.
func (g *StateGraph) InitialID() program.StateID {
	if g.draft == nil {
		return g.initial
	}
	return g.StateIDOf(g.initialDecl())
}

// ParentOf is the state's parent, 0 for a state without one.
func (g *StateGraph) ParentOf(id program.StateID) program.StateID {
	if g.draft == nil {
		return g.state(id).parent
	}
	return g.StateIDOf(g.parentState(g.StateOf(id)))
}

// StateRegion is the region that declares the state, 0 for a state in none.
func (g *StateGraph) StateRegion(id program.StateID) program.RegionID {
	if g.draft == nil {
		return g.state(id).region
	}
	return g.regionIDOf[g.regionOf(g.StateOf(id))]
}

// RegionsOf are the composite state's regions, in declaration order.
func (g *StateGraph) RegionsOf(id program.StateID) []program.RegionID {
	if g.draft == nil {
		return g.state(id).regions
	}
	return g.regionIDs(g.regionsAt(g.StateOf(id)))
}

// TopRegionIDs are the machine's own orthogonal regions, in declaration order.
func (g *StateGraph) TopRegionIDs() []program.RegionID {
	if g.draft == nil {
		return g.topRegions
	}
	return g.regionIDs(g.topRegionDecls())
}

// RegionOwnerOf is the composite state owning the region, 0 for a region of the machine.
func (g *StateGraph) RegionOwnerOf(id program.RegionID) program.StateID {
	if g.draft == nil {
		return g.region(id).owner
	}
	return g.StateIDOf(g.regionOwner(g.Provenance.Region(id)))
}

// RegionInitialOf is the state the region starts in, 0 when default entry leaves it inactive.
func (g *StateGraph) RegionInitialOf(id program.RegionID) program.StateID {
	if g.draft == nil {
		return g.region(id).initial
	}
	return g.StateIDOf(g.regionInitial(g.Provenance.Region(id)))
}

// RegionStateOf is the graph-only owner standing for a synthesized region, 0 for none.
func (g *StateGraph) RegionStateOf(id program.RegionID) program.StateID {
	if g.draft == nil {
		return g.region(id).state
	}
	return g.StateIDOf(g.regionState(g.Provenance.Region(id)))
}

// HiddenRegion is the region a graph-only owner stands for, 0 for a visible state.
func (g *StateGraph) HiddenRegion(id program.StateID) program.RegionID {
	if g.draft == nil {
		return g.state(id).hiddenRegion
	}
	return g.regionIDOf[g.hiddenRegionOf(g.StateOf(id))]
}

// Hidden reports whether the state is a graph-only owner synthesized for a parallel region.
func (g *StateGraph) Hidden(id program.StateID) bool {
	if g.draft == nil {
		return g.state(id).hidden
	}
	return g.hiddenState(g.StateOf(id))
}

// ParallelState reports whether the state's substates run in parallel.
func (g *StateGraph) ParallelState(id program.StateID) bool {
	if g.machineNode() != nil && id == g.MachineID() {
		return g.MachineParallel
	}
	if g.draft == nil {
		return g.state(id).parallel
	}
	return g.parallelAt(g.StateOf(id))
}

// BehaviorsOf are the state's lowered entry, do and exit behaviors, nil for a state with none.
func (g *StateGraph) BehaviorsOf(id program.StateID) *StateBehaviors {
	if g.draft == nil {
		return g.state(id).behaviors
	}
	return g.behaviorsAt(g.StateOf(id))
}

// AttributesOf are the attributes the state owns, its own and those it inherits.
func (g *StateGraph) AttributesOf(id program.StateID) []Attribute {
	if g.draft == nil {
		return g.state(id).attributes
	}
	return g.attributesAt(g.StateOf(id))
}

// BehaviorFeatures are the directed parameters an entry, do or exit action usage declares.
func (g *StateGraph) BehaviorFeatures(behavior StateBehavior) []Feature {
	return g.featuresOf(behavior.node)
}

// TransitionsOf are the transitions leaving the vertex, in declaration order.
func (g *StateGraph) TransitionsOf(ref program.VertexRef) []*Transition {
	if g.draft == nil {
		switch ref.Kind {
		case program.VertexState:
			return g.state(ref.State()).transitions
		case program.VertexPseudostate:
			return g.pseudo(ref.Pseudo()).transitions
		case program.VertexTerminate:
			return g.terminate(g.terminateAt(int(ref.Terminate()) - 1)).transitions
		}
		return nil
	}
	source := g.VertexDecl(ref)
	if source == nil {
		return nil
	}
	return g.transitionsFrom(source)
}

// TransitionList are the machine's transitions, each once, in the order of their ids.
func (g *StateGraph) TransitionList() []*Transition {
	if g == nil || len(g.Provenance.trans) == 0 {
		return nil
	}
	return g.Provenance.trans[1:]
}

// EntryTransitionsOf are the transitions out of the entry action of the state's body,
// in declaration order; 0 is the machine's own body.
func (g *StateGraph) EntryTransitionsOf(id program.StateID) []*EntryTransition {
	if id == 0 {
		return g.entriesIn(nil)
	}
	if g.draft == nil {
		return g.state(id).entries
	}
	state := g.StateOf(id)
	if state == nil {
		return nil
	}
	return g.entriesIn(state)
}

// RegionEntryTransitions are the transitions out of the entry action of the region's body.
func (g *StateGraph) RegionEntryTransitions(id program.RegionID) []*EntryTransition {
	if g.draft == nil {
		return g.region(id).entries
	}
	region := g.Provenance.Region(id)
	if region == nil {
		return nil
	}
	return g.entriesIn(region)
}

// EntryTransitionList are the machine's entry transitions: those of its own body, then of
// each state's body in id order, then of each region's.
func (g *StateGraph) EntryTransitionList() []*EntryTransition {
	if g == nil {
		return nil
	}
	entries := slices.Clone(g.EntryTransitionsOf(0))
	for _, id := range g.EveryStateID() {
		entries = append(entries, g.EntryTransitionsOf(id)...)
	}
	for i := 1; i < len(g.RegionOrigins); i++ {
		entries = append(entries, g.RegionEntryTransitions(program.RegionID(tableIndex(i)))...)
	}
	return entries
}

// PseudostateOwnerOf is the composite state declaring the pseudostate, 0 for one of the machine.
func (g *StateGraph) PseudostateOwnerOf(id program.PseudoID) program.StateID {
	if g.draft == nil {
		return g.pseudo(id).owner
	}
	return g.StateIDOf(g.pseudoOwner(g.Provenance.Pseudostate(id)))
}

// PseudostateRegionOf is the region the pseudostate's outgoing segments run within, 0 for none.
func (g *StateGraph) PseudostateRegionOf(id program.PseudoID) program.RegionID {
	if g.draft == nil {
		return g.pseudo(id).region
	}
	return g.regionIDOf[g.pseudoRegion(g.Provenance.Pseudostate(id))]
}

// TerminateOwnerOf is the composite state declaring the terminate action ref names,
// 0 for one of the machine or another kind of vertex.
func (g *StateGraph) TerminateOwnerOf(ref program.VertexRef) program.StateID {
	stop, _ := g.VertexDecl(ref).(*ast.Usage)
	if stop == nil {
		return 0
	}
	return g.StateIDOf(g.terminateOwner(stop))
}

// ForkPlanOf is where the fork's branches lead, nil for a pseudostate lowering planned none for.
func (g *StateGraph) ForkPlanOf(id program.PseudoID) *ForkPlan {
	if g.draft == nil {
		return g.pseudo(id).fork
	}
	return g.forkPlan(g.Provenance.Pseudostate(id))
}

// JoinPlanOf is where the join's segments come from, nil for a pseudostate lowering planned none for.
func (g *StateGraph) JoinPlanOf(id program.PseudoID) *JoinPlan {
	if g.draft == nil {
		return g.pseudo(id).join
	}
	return g.joinPlan(g.Provenance.Pseudostate(id))
}

// TerminatePerforms is the occurrence the terminate action ref names performs before its body
// completes, and the completion vertex of that body; false for a terminate that ends the machine.
func (g *StateGraph) TerminatePerforms(ref program.VertexRef) (StateBehavior, program.StateID, bool) {
	stop, _ := g.VertexDecl(ref).(*ast.Usage)
	behavior, named := g.terminateBehavior(stop)
	if stop == nil || !named {
		return StateBehavior{}, 0, false
	}
	return behavior, g.StateIDOf(g.terminateCompletion(stop)), true
}

// Terminating reports whether the machine declares a terminate action.
func (g *StateGraph) Terminating() bool {
	if g.draft == nil {
		return len(g.terminates) > 0
	}
	return len(g.draft.Terminates) > 0
}

// EveryStateID lists every state the graph numbers, graph-only owners included, then the machine.
func (g *StateGraph) EveryStateID() []program.StateID {
	if g == nil || g.machineID == 0 {
		return nil
	}
	ids := make([]program.StateID, 0, g.machineID)
	for id := program.StateID(1); id < g.machineID; id++ {
		ids = append(ids, id)
	}
	if g.machineNode() != nil {
		ids = append(ids, g.machineID)
	}
	return ids
}

// PseudoIDs are the ids of the graph's pseudostates, in declaration order.
func (g *StateGraph) PseudoIDs() []program.PseudoID {
	if g.draft == nil {
		return g.pseudoOrder
	}
	return g.pseudoIDs(g.pseudoDecls())
}

// pseudoIDs maps pseudostates of the graph to their ids, in order.
func (g *StateGraph) pseudoIDs(pseudos []*ast.PseudostateNode) []program.PseudoID {
	if len(pseudos) == 0 {
		return nil
	}
	ids := make([]program.PseudoID, len(pseudos))
	for i, ps := range pseudos {
		ids[i] = g.pseudoIDOf[ps]
	}
	return ids
}

// CompositeIDs are the ids of the states owning regions, in declaration order.
func (g *StateGraph) CompositeIDs() []program.StateID {
	if g.draft == nil {
		return g.compositeOrder
	}
	return g.stateIDs(g.compositeDecls())
}

// StateSymbolOf is the symbol declaring the state, nil for one lowering
// synthesized without a declaration.
func (g *StateGraph) StateSymbolOf(id program.StateID) *symbols.Symbol {
	state := g.Provenance.State(id)
	if state == nil {
		return nil
	}
	return g.StateSymbol(state)
}

// StateScope is the namespace the state owns, nil for none.
func (g *StateGraph) StateScope(id program.StateID) *symbols.Scope {
	if g.draft == nil {
		return g.state(id).scope
	}
	return g.stateScopeAt(g.StateOf(id))
}
