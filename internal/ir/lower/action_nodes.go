package lower

import (
	"errors"
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ActionNodes returns the nodes accepted by action lowering and whether the
// action has an initial node after interpreting `first <node>`.
func ActionNodes(actionDecl ast.Node, scope *symbols.Scope) (nodes []ast.Node, hasInitial bool, err error) {
	members, err := actionMembers(actionDecl)
	if err != nil {
		return nil, false, err
	}
	graph, err := collectActionNodes(members, scope, nil)
	if err != nil {
		return nil, false, err
	}
	return graph.Nodes, graph.Initial != nil, nil
}

// ActionEndpointAccepted reports whether an action endpoint names a lowered
// node or one of the implicit start/done markers.
func ActionEndpointAccepted(nodes []ast.Node, hasInitial bool, ref ast.Node, source bool) bool {
	if findNodeByReference(nodes, ref) != nil {
		return true
	}
	return !isChainEnd(ref) && impliedMarker(ast.SimpleName(ref), source, !hasInitial)
}

// GatedFlowAccepted reports whether a succession from sourceRef may lead to flow: a
// succession flow leaving the node sourceRef names, whose delivery the succession gates.
func GatedFlowAccepted(nodes []ast.Node, sourceRef ast.Node, flow *ast.Usage) bool {
	if flow == nil || !flow.IsSuccessionFlow() || flow.FlowEnds == nil {
		return false
	}
	source := findNodeByReference(nodes, sourceRef)
	segments := endSegments(flow.FlowEnds.From)
	return source != nil && len(segments) > 0 && nodeAnswering(nodes, segments[0]) == source
}

func impliedMarker(name string, source, noInitial bool) bool {
	return (source && noInitial && name == "start") || (!source && name == "done")
}

// ToActionInterface lowers only the attributes an action declares, for a performance that
// runs no body of it: an external tool's. Its flow is empty whatever the body states.
func ToActionInterface(actionDecl ast.Node, scope *symbols.Scope) (*ActionGraph, error) {
	members, err := actionMembers(actionDecl)
	if err != nil {
		return nil, err
	}
	graph := newFlowDraft(scope)
	graph.Exprs = NewExprTable(nil)
	graph.Attributes = lowerAttributes(members, scope)
	graph.Parameters = lowerParameters(members, scope)
	return graph.seal(), nil
}

// actionMembers is the body an action's declaration states.
func actionMembers(actionDecl ast.Node) ([]ast.Node, error) {
	switch n := actionDecl.(type) {
	case *ast.Usage:
		return n.Members, nil
	case *ast.Definition:
		return n.Members, nil
	}
	return nil, errPartOfOwner(actionDecl)
}

// ErrPartOfOwner is the error of lowering a declaration that has no graph but its owner's.
var ErrPartOfOwner = errors.New("part of its owner's graph")

// partOfOwnerError says in words which part of its owner's graph a declaration is.
type partOfOwnerError struct{ what string }

func (e *partOfOwnerError) Error() string { return e.what }

func (e *partOfOwnerError) Is(target error) bool { return target == ErrPartOfOwner }

// errPartOfOwner says in words that decl, no usage or definition, has no graph but its owner's.
func errPartOfOwner(decl ast.Node) error {
	switch decl.(type) {
	case *ast.TransitionMember:
		return &partOfOwnerError{"a transition is an edge of its owner's graph"}
	case *ast.SubstateMember:
		return &partOfOwnerError{"a state declared without a body is a vertex of its owner's graph"}
	case *ast.ForkNode, *ast.JoinNode, *ast.MergeNode, *ast.DecisionNode:
		return &partOfOwnerError{"a control node is a node of its owner's graph"}
	}
	return &partOfOwnerError{"it is lowered as part of its owner's graph"}
}

func collectActionNodes(members []ast.Node, scope *symbols.Scope, resolver *resolve.Resolver) (*flowDraft, error) {
	return collectActionNodesWithAncestors(members, scope, resolver, nil, nil)
}

func collectActionNodesWithAncestors(
	members []ast.Node, scope *symbols.Scope, resolver *resolve.Resolver, exprs *ExprTable, ancestors []ast.Node,
) (*flowDraft, error) {
	if exprs == nil {
		exprs = NewExprTable(resolver)
	}
	graph := newFlowDraft(scope)
	graph.resolver, graph.Exprs = resolver, exprs
	graph.lowering = actionLoweringAncestors(scope, ancestors)
	asserted := orderedAssertions(members)

	// First pass: collect nodes.
	for _, member := range members {
		actualMember := unwrapMembership(member)

		switch n := actualMember.(type) {
		case *ast.InitialNode:
			// `first a then b;` states the succession a -> b and declares no node.
			if n.Successor != nil {
				continue
			}
			if graph.Initial != nil {
				return graph, fmt.Errorf("action has multiple initial nodes")
			}
			graph.Initial = n
			graph.Nodes = append(graph.Nodes, n)
			lowerNodeBody(graph, n, n.Members, scope)
		case *ast.FinalNode:
			graph.Finals = append(graph.Finals, n)
			graph.Nodes = append(graph.Nodes, n)
		case *ast.ForkNode, *ast.JoinNode, *ast.MergeNode, *ast.DecisionNode, *ast.ActionExecutionNode:
			graph.Nodes = append(graph.Nodes, n)
			lowerNodeBody(graph, n, ast.NodeBodyMembers(n), scope)
			lowerControlFeatures(graph, n, scope)
		case *ast.Usage:
			switch {
			case isActionUsageNode(n):
				graph.Nodes = append(graph.Nodes, n)
				recordNodeMultiplicity(graph, n)
				lowerActionNode(graph, n, childScope(scope, n))
			case IsCaseNode(n):
				graph.Nodes = append(graph.Nodes, n)
				recordNodeMultiplicity(graph, n)
				recordNodeScope(graph, n, childScope(scope, n))
			case asserted[n]:
				graph.Nodes = append(graph.Nodes, n)
				graph.Bodies[n] = []Statement{Assert{Node: n, Sym: scope.MemberDeclaring(n), Scope: scope}}
			case n.IsMessage():
				// An occurrence a `then` sequences from (SysML v2 7.17.4): a step doing nothing.
				graph.Nodes = append(graph.Nodes, n)
			}
		case *ast.PerformActionNode:
			graph.Nodes = append(graph.Nodes, n)
			graph.Bodies[n] = []Statement{withExprs(performEffect(n, scope), graph.Exprs)}
		case *ast.WhileLoopActionNode, *ast.IfActionNode, *ast.AssignmentActionNode,
			*ast.SendStatement, *ast.TerminateStatement:
			// A statement written among the action's own members is a subaction of
			// it, ordered by the successions that bind it and started with the
			// owner where none does (StartFlow).
			graph.Nodes = append(graph.Nodes, n)
			graph.Bodies[n] = []Statement{lowerStatement(n, scope, graph.resolver, graph.Exprs, graph.lowering)}
		}
	}

	collectInheritedActionNodes(graph, members)
	graph.Connections = lowerConnections(members, OwnerBehavior, scope)
	graph.Attributes = lowerAttributes(members, scope)
	graph.Parameters = lowerParameters(members, scope)
	// `first a;` names the node the flow starts at rather than declaring one.
	if err := resolveFirstNode(graph); err != nil {
		return nil, err
	}
	return graph, nil
}

func collectInheritedActionNodes(graph *flowDraft, members []ast.Node) {
	for _, member := range members {
		switch n := unwrapMembership(member).(type) {
		case *ast.InitialNode:
			if n.Successor != nil {
				ensureInheritedActionNode(graph, n.First)
				ensureInheritedActionNode(graph, n.Successor)
			}
		case *ast.SuccessionEdge:
			if n.SourceMember == nil && !n.SourceImplied {
				ensureInheritedActionNode(graph, n.Source)
			}
			if n.TargetMember == nil && !n.TargetImplied {
				ensureInheritedActionNode(graph, n.Target)
			}
		case *ast.ControlFlowEdge:
			if n.SourceMember == nil && !n.SourceImplied {
				ensureInheritedActionNode(graph, n.Source)
			}
			if n.TargetMember == nil && !n.TargetImplied {
				ensureInheritedActionNode(graph, n.Target)
			}
		case *ast.TransitionMember:
			if n.Source != nil {
				ensureInheritedActionNode(graph, n.Source)
			}
			ensureInheritedActionNode(graph, n.Target)
		case *ast.Usage:
			collectInheritedUsageEndNodes(graph, n)
		}
	}
}

// collectInheritedUsageEndNodes ensures the inherited nodes a flow's or a
// succession's ends name.
func collectInheritedUsageEndNodes(graph *flowDraft, n *ast.Usage) {
	switch {
	case n.Kind == ast.UsageFlow && n.FlowEnds != nil:
		for _, end := range []ast.Node{n.FlowEnds.From, n.FlowEnds.To} {
			segments := endSegments(end)
			if len(segments) == 0 {
				continue
			}
			nodeName := &ast.QualifiedName{}
			nodeName.NodeSpan = end.Span()
			nodeName.SetSingleton(ast.NameSegment{Text: segments[0], Span: end.Span()})
			ensureInheritedActionNode(graph, nodeName)
		}
	case n.Kind == ast.UsageSuccession && len(n.ConnectorEnds) == 2:
		ensureInheritedActionNode(graph, connectorEndReference(n.ConnectorEnds[0]))
		ensureInheritedActionNode(graph, connectorEndReference(n.ConnectorEnds[1]))
	}
}

func ensureInheritedActionNode(graph *flowDraft, ref ast.Node) ast.Node {
	qn := actionEndpointQualifiedName(ref)
	if qn == nil || len(qn.Parts) == 0 {
		return nil
	}
	name := qn.Parts[len(qn.Parts)-1].Text
	if name == "start" || name == "done" {
		return nil
	}
	decl, declaringScope, found, _ := resolve.ActionNodeInScope(graph.Scope, qn)
	if !found || decl == nil {
		return nil
	}
	return ensureDeclaredActionNode(graph, decl, declaringScope)
}

func ensureDeclaredActionNode(graph *flowDraft, decl ast.Node, declaringScope *symbols.Scope) ast.Node {
	if decl == nil {
		return nil
	}
	for _, node := range graph.Nodes {
		if node == decl {
			return node
		}
	}
	graph.Nodes = append(graph.Nodes, decl)
	graph.recordDeclaredIn(decl, declaringScope)
	switch n := decl.(type) {
	case *ast.Usage:
		if resolve.IsAssertion(n) {
			graph.Bodies[n] = []Statement{Assert{Node: n, Sym: declaringScope.MemberDeclaring(n), Scope: declaringScope}}
			break
		}
		recordNodeMultiplicity(graph, n)
		if IsCaseNode(n) {
			recordNodeScope(graph, n, childScope(declaringScope, n))
			break
		}
		lowerActionNode(graph, n, childScope(declaringScope, n))
	case *ast.ForkNode, *ast.JoinNode, *ast.MergeNode, *ast.DecisionNode, *ast.ActionExecutionNode:
		lowerNodeBody(graph, n, ast.NodeBodyMembers(n), declaringScope)
		lowerControlFeatures(graph, n, declaringScope)
	case *ast.PerformActionNode:
		graph.Bodies[n] = []Statement{withExprs(performEffect(n, declaringScope), graph.Exprs)}
	case *ast.WhileLoopActionNode, *ast.IfActionNode, *ast.AssignmentActionNode,
		*ast.SendStatement, *ast.TerminateStatement:
		graph.Bodies[n] = []Statement{lowerStatement(n, declaringScope, graph.resolver, graph.Exprs, graph.lowering)}
	}
	return decl
}

func actionEndpointQualifiedName(ref ast.Node) *ast.QualifiedName {
	if qn := ast.AsQualifiedName(ref); qn != nil {
		return chainRoot(qn)
	}
	chain, ok := ref.(*ast.FeatureChainExpr)
	if !ok {
		return nil
	}
	return actionEndpointQualifiedName(chain.Operand)
}
