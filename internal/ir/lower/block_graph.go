package lower

import (
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A block — a loop body or a branch of a conditional — whose members include an
// action node is lowered to a token flow of its own.

// Steps returns the statements the block runs, wherever they live: its statement
// list, or the bodies of the nodes of its own token flow, in declaration order.
func (block Block) Steps() []Statement {
	if block.Graph == nil {
		return block.Statements
	}
	steps := make([]Statement, 0, len(block.Graph.decls()))
	for _, node := range block.Graph.decls() {
		steps = append(steps, block.Graph.bodyAt(node)...)
	}
	return steps
}

// StatementList returns a graph's sequential statement nodes as one list.
func (graph *ActionGraph) StatementList() ([]Statement, bool) {
	if graph == nil || len(graph.decls()) == 0 {
		return nil, false
	}
	var steps []Statement
	for _, node := range graph.decls() {
		switch node.(type) {
		case *ast.AssignmentActionNode, *ast.IfActionNode, *ast.SendStatement,
			*ast.TerminateStatement, *ast.WhileLoopActionNode:
		default:
			return nil, false
		}
		if len(graph.edgesAt(node)) > 1 || len(graph.bodyAt(node)) != 1 {
			return nil, false
		}
		steps = append(steps, graph.bodyAt(node)[0])
	}
	return steps, true
}

// blockNeedsFlow reports whether a block's members make it a declaration-order
// token flow of its own.
func blockNeedsFlow(members []ast.Node) bool {
	flow := false
	for _, member := range members {
		actual := unwrapMembership(member)
		if outsideBlockFlow(actual) {
			return false
		}
		if isFlowNode(actual) {
			flow = true
		}
	}
	return flow
}

// isFlowNode reports whether a block member is a node of the block's flow rather
// than a statement in it: a `perform`, or a nested action declaration. The
// block's own body parameter and an accept parameter are neither.
func isFlowNode(member ast.Node) bool {
	switch m := member.(type) {
	case *ast.PerformActionNode:
		return true
	case *ast.Usage:
		return (isActionUsageNode(m) && !m.IsBodyParameter && !m.IsAccept) || IsCaseNode(m)
	default:
		return false
	}
}

// IsCaseNode reports whether a usage is a case nested in a body as a step of it:
// an analysis usage (SysML v2 §7.22) or a verification usage (§7.23), performed as
// the calculation it is. Its own body is the case's, run by the case, so the flow it
// is a node of lowers none of it. A directed one is a parameter, referential and so
// no subperformance (Kernel Semantic Library `composite step subperformances`).
func IsCaseNode(u *ast.Usage) bool {
	return (u.Kind == ast.UsageAnalysisCase || u.Kind == ast.UsageVerificationCase) &&
		!u.IsBodyParameter && u.Direction == ast.DirNone
}

// isActionUsageNode reports whether a usage is an action step of the body it is in: an
// action usage, or an undirected use case usage; a directed one is a parameter, as a case's.
func isActionUsageNode(u *ast.Usage) bool {
	return u.Kind.IsAction() && (u.Kind != ast.UsageUseCase || u.Direction == ast.DirNone)
}

// recordNodeScope records a node's own namespace, which its members resolve in.
func recordNodeScope(graph *flowDraft, node ast.Node, scope *symbols.Scope) {
	if graph.Scopes == nil {
		graph.Scopes = make(map[ast.Node]*symbols.Scope)
	}
	graph.Scopes[node] = scope
}

// outsideBlockFlow reports whether a member states an action or block flow edge.
func outsideBlockFlow(member ast.Node) bool {
	switch m := member.(type) {
	case *ast.InitialNode, *ast.FinalNode, *ast.SuccessionEdge, *ast.ControlFlowEdge,
		*ast.ObjectFlowEdge, *ast.TransitionMember, *ast.ForkNode, *ast.JoinNode, *ast.MergeNode,
		*ast.DecisionNode, *ast.ActionExecutionNode:
		return true
	case *ast.Usage:
		return m.Kind == ast.UsageSuccession
	default:
		return false
	}
}

// lowerBlockFlow lowers a block to the flow its members state: a node per action
// node, a node per run of plain statements, a succession in declaration order.
// nodeBody says the members are a nested action's own, so a parameter is its own.
func lowerBlockFlow(members []ast.Node, scope *symbols.Scope, nodeBody bool, resolver *resolve.Resolver, exprs *ExprTable, ancestors []ast.Node) *ActionGraph {
	return lowerBlockFlowWith(members, scope, resolver, exprs, ancestors, func(graph *flowDraft, nodes []ast.Node, member ast.Node) (Statement, bool) {
		return blockStep(graph, nodes, member, scope, nodeBody)
	})
}

// ToActionNodeFlow lowers one action node as the sole node of a block flow.
func ToActionNodeFlow(node ast.Node, scope *symbols.Scope, resolver *resolve.Resolver) *ActionGraph {
	graph := lowerBlockFlow([]ast.Node{node}, scope, false, resolver, nil, nil)
	StartFlow(graph)
	return graph
}

// flowStated reports a block flow that must run as a token flow of its own rather
// than one statement at a time: it holds an accept, whose token parks, or a step
// declaring a count, whose performances are sibling tokens of one repetition group.
func flowStated(flow *ActionGraph) bool {
	if flow.Waits() {
		return true
	}
	var model *semantics.Model
	for _, node := range flow.decls() {
		if _, ok := node.(*ast.Usage); !ok {
			continue
		}
		if model == nil {
			model = semantics.NewModel(flow.resolver)
		}
		if flow.HasStepMultiplicity(node, model) {
			return true
		}
	}
	return false
}

// lowerStatedBlock lowers a loop or branch body stating a flow of its own.
func lowerStatedBlock(owner ast.Node, members []ast.Node, scope *symbols.Scope, resolver *resolve.Resolver, exprs *ExprTable, ancestors []ast.Node) Block {
	graph, err := lowerActionFlowWithTypingAndAncestors(members, scope, resolver, exprs, false, ancestors)
	if err != nil {
		if graph == nil {
			empty := newFlowDraft(scope)
			empty.Exprs = exprs
			graph = empty.seal()
		}
		graph.Invalid = err
		StartFlow(graph)
		return Block{Node: owner, Scope: scope, Graph: graph, Stated: true}
	}
	StartFlow(graph)
	return Block{Node: owner, Scope: scope, Graph: graph, Stated: true}
}

// blockStepLowering lowers a member of a block's flow that is not a node of it,
// given the graph and its action nodes, reporting whether it states a step.
type blockStepLowering func(graph *flowDraft, nodes []ast.Node, member ast.Node) (Statement, bool)

// lowerBlockFlowWith lowers a block to its declaration-order flow, lowering the
// members between action nodes with step.
func lowerBlockFlowWith(members []ast.Node, scope *symbols.Scope, resolver *resolve.Resolver, exprs *ExprTable, ancestors []ast.Node, step blockStepLowering) *ActionGraph {
	if exprs == nil {
		exprs = NewExprTable(resolver)
	}
	graph := newFlowDraft(scope)
	graph.resolver, graph.Exprs, graph.lowering = resolver, exprs, slices.Clone(ancestors)
	graph.StatementRuns = make(map[ast.Node]bool)

	// The action nodes are known up front so that a connector written before the
	// node it addresses (`bind add.a = x;` above `action add`) still finds it.
	nodes := flowNodesAmong(members)

	// run is the node the statements written between two action nodes belong to:
	// they are one step of the flow, sharing the frame the block gives it.
	var run ast.Node
	for _, member := range members {
		actual := unwrapMembership(member)
		if actual == nil || statesNoStep(actual) {
			continue
		}
		if isFlowNode(actual) {
			run = nil
			graph.Nodes = append(graph.Nodes, actual)
			recordNodeMultiplicity(graph, actual)
			lowerFlowNode(graph, actual, scope)
			continue
		}
		stmt, states := step(graph, nodes, actual)
		if !states {
			continue
		}
		if run == nil {
			run = actual
			graph.Nodes = append(graph.Nodes, actual)
			graph.StatementRuns[actual] = true
		}
		graph.Bodies[run] = append(graph.Bodies[run], stmt)
	}

	if len(graph.Nodes) > 0 {
		graph.Initial = graph.Nodes[0]
	}
	for i := 0; i+1 < len(graph.Nodes); i++ {
		graph.Edges[graph.Nodes[i]] = []ActionEdge{{source: graph.Nodes[i], target: graph.Nodes[i+1], DeclaredOrder: true}}
	}
	recordBlockNodes(graph)
	return graph.seal()
}

func recordNodeMultiplicity(graph *flowDraft, node ast.Node) {
	if usage, ok := node.(*ast.Usage); ok && usage.Multiplicity != nil {
		graph.Multiplicities[node] = usage.Multiplicity
	}
}

// recordBlockNodes fills graph.BlockNodes from the bodies of its nodes.
func recordBlockNodes(graph *flowDraft) {
	for node, body := range graph.Bodies {
		nodes := blockNodesOf(body, nil)
		if len(nodes) == 0 {
			continue
		}
		if graph.BlockNodes == nil {
			graph.BlockNodes = make(map[ast.Node][]ast.Node)
		}
		graph.BlockNodes[node] = nodes
	}
}

// encloseBlockFlows records, for each block flow a node's body states, the graph
// and node it runs under, recursively for the block flow's own nodes.
func encloseBlockFlows(graph *ActionGraph) {
	for id := 1; id < len(graph.nodes); id++ {
		for _, flow := range BlockFlows(graph.nodes[id].body) {
			flow.Enclosing, flow.enclosingNode = graph, program.NodeID(tableIndex(id))
			encloseBlockFlows(flow)
		}
	}
}

// BlockNodes returns the action nodes the blocks among stmts declare, in
// declaration order: the nodes a body's performance runs as subperformances.
func BlockNodes(stmts []Statement) []ast.Node {
	return blockNodesOf(stmts, nil)
}

// blockNodesOf appends the action nodes the blocks among stmts declare, in
// declaration order; a node's own body declares its subperformances, not these.
func blockNodesOf(stmts []Statement, into []ast.Node) []ast.Node {
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case If:
			into = blockNodesIn(s.Then, into)
			if s.Else != nil {
				into = blockNodesIn(*s.Else, into)
			}
		case Loop:
			into = blockNodesIn(s.Body, into)
		case Block:
			into = blockNodesIn(s, into)
		}
	}
	return into
}

// BlockFlows returns the flows the blocks among stmts state, those of nested blocks
// stating none of their own included.
func BlockFlows(stmts []Statement) []*ActionGraph {
	var flows []*ActionGraph
	inBlock := func(block Block) {
		if block.Graph != nil {
			flows = append(flows, block.Graph)
			return
		}
		flows = append(flows, BlockFlows(block.Statements)...)
	}
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case If:
			inBlock(s.Then)
			if s.Else != nil {
				inBlock(*s.Else)
			}
		case Loop:
			inBlock(s.Body)
		case Block:
			inBlock(s)
		}
	}
	return flows
}

// NestedFlow returns the flow next is a node of among those a performance of node,
// a node of in, holds as its own: the flow node owns, or a block flow of its body.
// nil when next is no such node.
func NestedFlow(in *ActionGraph, node, next ast.Node) *ActionGraph {
	_, flow := in.nestedNode(node, func(_ *ActionGraph, candidate ast.Node) bool { return candidate == next })
	return flow
}

// nestedNode finds the first nested action of node, a node of the flow, that matches,
// with the flow it is a node of; nil when it holds none.
func (g *ActionGraph) nestedNode(node ast.Node, matches func(*ActionGraph, ast.Node) bool) (ast.Node, *ActionGraph) {
	return nestedNodeIn(g.subflowAt(node), g.bodyAt(node), matches)
}

// nestedNodeIn finds the first nested action that matches among the nodes of the flow
// a node owns, then those the blocks of its body declare.
func nestedNodeIn(sub *Subflow, body []Statement, matches func(*ActionGraph, ast.Node) bool) (ast.Node, *ActionGraph) {
	if sub != nil && sub.Graph != nil {
		for _, candidate := range sub.Graph.decls() {
			if matches(sub.Graph, candidate) {
				return candidate, sub.Graph
			}
		}
	}
	return blockNode(body, matches)
}

// nestedFlow returns the flow next is a node of among those a performance of the node
// behind id holds as its own; nil when next is no such node.
func nestedFlow(in *ActionGraph, id program.NodeID, next ast.Node) *ActionGraph {
	rec := in.node(id)
	_, flow := nestedNodeIn(rec.subflow, rec.body, func(_ *ActionGraph, candidate ast.Node) bool { return candidate == next })
	return flow
}

// NestedNodeAt is the node declared at the place at names among those a performance of
// the node behind id holds as its own, in the flow it is a node of; false for none.
func (g *ActionGraph) NestedNodeAt(id program.NodeID, at program.Origin) (FlowNode, bool) {
	rec := g.node(id)
	node, flow := nestedNodeIn(rec.subflow, rec.body, func(in *ActionGraph, candidate ast.Node) bool {
		return in.OriginOf(candidate).SameDeclaration(at)
	})
	if flow == nil {
		return FlowNode{}, false
	}
	return FlowNode{Graph: flow, ID: flow.ids[node]}, true
}

// blockNode finds the first action node the blocks among stmts declare that matches,
// with the block flow it is a node of; a statement run's own blocks are searched too.
func blockNode(stmts []Statement, matches func(*ActionGraph, ast.Node) bool) (ast.Node, *ActionGraph) {
	for _, flow := range BlockFlows(stmts) {
		for _, node := range flow.decls() {
			if _, isUsage := node.(*ast.Usage); isUsage && !flow.statementRunAt(node) {
				if matches(flow, node) {
					return node, flow
				}
				continue
			}
			if found, in := blockNode(flow.bodyAt(node), matches); found != nil {
				return found, in
			}
		}
	}
	return nil, nil
}

// blockNodesIn appends the action nodes one block declares: the action usages
// among the nodes of its flow, and those the blocks in its statement runs declare.
func blockNodesIn(block Block, into []ast.Node) []ast.Node {
	if block.Graph == nil {
		return blockNodesOf(block.Statements, into)
	}
	for _, node := range block.Graph.decls() {
		if _, isUsage := node.(*ast.Usage); isUsage && !block.Graph.statementRunAt(node) {
			into = append(into, node)
			continue
		}
		into = blockNodesOf(block.Graph.bodyAt(node), into)
	}
	return into
}

// lowerFlowNode records what one action node of a block's flow runs: the action
// a `perform` names, or the features and body of a nested action declaration.
func lowerFlowNode(graph *flowDraft, node ast.Node, scope *symbols.Scope) {
	switch n := node.(type) {
	case *ast.PerformActionNode:
		graph.Bodies[node] = []Statement{withExprs(performEffect(n, scope), graph.Exprs)}
	case *ast.Usage:
		if acceptsMessage(n) {
			lowerActionNode(graph, n, childScope(scope, n))
			return
		}
		if IsCaseNode(n) {
			recordNodeScope(graph, n, childScope(scope, n))
			return
		}
		lowerNestedNode(graph, n, childScope(scope, n))
	default:
		graph.Bodies[node] = []Statement{lowerStatement(node, scope, graph.resolver, graph.Exprs, graph.lowering)}
	}
}

// acceptsMessage reports whether an action node declares an accept payload, so
// that reaching it waits for a message (SysML.xtext AcceptNode).
func acceptsMessage(node *ast.Usage) bool {
	for _, member := range node.Members {
		if u, ok := unwrapMembership(member).(*ast.Usage); ok && u.IsAccept {
			return true
		}
	}
	return false
}

// lowerNestedNode records a nested action declared in a block like a node of the
// action's flow: the features it declares, and the statements or flow its members
// state — a flow of its own (`first`, a succession) as the subflow the node owns.
func lowerNestedNode(graph *flowDraft, node *ast.Usage, scope *symbols.Scope) {
	typedBody, _ := mergedTypedActionBody(node, scope)
	if node.IsTerminate || statesOwnFlow(node.Members) || PerformsLeafStatements(node.Members) || typedBody {
		lowerActionNode(graph, node, scope)
		return
	}
	lowerFeatures(graph, node, scope)
	if blockNeedsFlow(node.Members) {
		flow := lowerBlockFlow(node.Members, scope, true, graph.resolver, graph.Exprs, graph.lowering)
		graph.Bodies[node] = []Statement{Block{
			Node:   node,
			Scope:  scope,
			Graph:  flow,
			Stated: flowStated(flow),
		}}
		return
	}
	for _, member := range node.Members {
		actual := unwrapMembership(member)
		if actual == nil || statesNoStep(actual) {
			continue
		}
		if stmt, states := blockMemberStatement(actual, scope, true, graph.resolver, graph.Exprs, graph.lowering); states {
			graph.Bodies[node] = append(graph.Bodies[node], stmt)
		}
	}
}

// flowNodesAmong returns the members of a block that are nodes of its flow, in
// declaration order.
func flowNodesAmong(members []ast.Node) []ast.Node {
	var nodes []ast.Node
	for _, member := range members {
		if actual := unwrapMembership(member); actual != nil && isFlowNode(actual) {
			nodes = append(nodes, actual)
		}
	}
	return nodes
}

// blockStep lowers a member of a block's flow that is not a node of it, and reports
// whether it states a step: a connector at a node's pin is part of the flow, not a step.
func blockStep(graph *flowDraft, nodes []ast.Node, member ast.Node, scope *symbols.Scope, nodeBody bool) (Statement, bool) {
	if usage, ok := member.(*ast.Usage); ok {
		if stmt, connects := lowerBlockConnector(graph, nodes, usage, scope); connects {
			return stmt, stmt != nil
		}
	}
	return blockMemberStatement(member, scope, nodeBody, graph.resolver, graph.Exprs, graph.lowering)
}

// lowerBlockConnector lowers a binding or flow at a pin of one of the block's nodes into
// graph and reports whether u is one; one that cannot be lowered becomes an Unsupported step.
func lowerBlockConnector(graph *flowDraft, blockNodes []ast.Node, u *ast.Usage, scope *symbols.Scope) (Statement, bool) {
	nodes := nodesNamed(blockNodes)
	switch {
	case u.Kind == ast.UsageBinding:
		bindings, err := lowerPinBindings(graph, nodes, u, scope)
		if err != nil {
			return unsupportedConnector(u, scope, err), true
		}
		if len(bindings) == 0 {
			return nil, false
		}
		graph.Bindings = append(graph.Bindings, bindings...)
		return nil, true
	case u.Kind == ast.UsageFlow && u.FlowEnds != nil:
		from, _ := flowEnd(nodes, u.FlowEnds.From)
		to, _ := flowEnd(nodes, u.FlowEnds.To)
		if from == nil && to == nil {
			return nil, false
		}
		source, flow, err := lowerFlow(graph, scope, nodes, u)
		if err != nil {
			return unsupportedConnector(u, scope, err), true
		}
		graph.DataFlows[source] = append(graph.DataFlows[source], flow)
		return nil, true
	}
	return nil, false
}

// unsupportedConnector is the step a connector that could not be lowered becomes,
// so that reaching it reports why.
func unsupportedConnector(u *ast.Usage, scope *symbols.Scope, err error) Statement {
	return Unsupported{
		Description: fmt.Sprintf("%s (%v)", usageDescription(u), err),
		node:        u,
		Scope:       scope,
	}
}

// blockMemberStatement lowers a member of a block's flow that is a statement, and
// reports whether it states a step: a nested action's own feature is not one.
func blockMemberStatement(member ast.Node, scope *symbols.Scope, nodeBody bool, resolver *resolve.Resolver, exprs *ExprTable, ancestors []ast.Node) (Statement, bool) {
	if usage, ok := member.(*ast.Usage); ok && nodeBody && DeclaresNodeFeature(usage) {
		return nil, false
	}
	return lowerStatement(member, scope, resolver, exprs, ancestors), true
}

// statesNoStep reports whether a member declares something about the block
// rather than a step of it, so that reaching the block does not reach it.
func statesNoStep(member ast.Node) bool {
	switch member := member.(type) {
	case *ast.Documentation, *ast.Comment, *ast.Definition, *ast.Import, *ast.Alias, *ast.PrefixMetadata:
		return true
	case *ast.Usage:
		return member.Kind == ast.UsageMetadata
	default:
		return false
	}
}
