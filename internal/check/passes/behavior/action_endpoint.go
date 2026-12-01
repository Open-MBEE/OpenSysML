package behavior

import (
	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

const (
	successionEndpoint = "succession endpoint "
)

// CodeEndpointNotANode marks an action endpoint naming something other than an
// action node accepted by the action lowerer.
const CodeEndpointNotANode = "endpoint-not-a-node"

// ActionEndpointPass checks endpoints written in action bodies against the
// nodes accepted by action lowering.
type ActionEndpointPass struct{}

// Level reports that this pass consumes name-resolution results.
func (ActionEndpointPass) Level() kit.PassLevel { return kit.LevelNameResolution }

// ElementScoped lets each endpoint subject gate independently on lower failures.
func (ActionEndpointPass) ElementScoped() { /* marker: per-element gating */ }

// Run checks named endpoints in every action body in the document.
func (ActionEndpointPass) Run(ctx *kit.Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	scope := ctx.Index.DocumentRoot(name)
	if scope == nil {
		return nil
	}
	c := &actionEndpointChecker{ctx: ctx}
	c.walk(scope, root.Members)
	return c.diags
}

type actionEndpointChecker struct {
	ctx   *kit.Context
	diags []diag.Diagnostic
}

// walk visits package, namespace, declaration, and behavioral body members.
func (c *actionEndpointChecker) walk(scope *symbols.Scope, members []ast.Node) {
	for _, member := range members {
		c.walkNode(scope, kit.UnwrapMembership(member))
	}
}

// walkNode checks action declarations and descends through every body shape.
func (c *actionEndpointChecker) walkNode(scope *symbols.Scope, decl ast.Node) {
	child := kit.BodyScope(scope, decl)
	switch n := decl.(type) {
	case *ast.Package:
		c.walk(child, n.Members)
	case *ast.Namespace:
		c.walk(child, n.Members)
	case *ast.Definition:
		if n.Kind == ast.DefAction {
			c.checkBody(n, child)
		}
		c.walk(child, n.Members)
	case *ast.Usage:
		if n.Kind == ast.UsageAction {
			c.checkBody(n, child)
		}
		c.walk(child, n.Members)
	case *ast.SubjectMember:
		c.walk(child, n.Body)
	case *ast.EntryMember:
		c.walk(child, n.Actions)
	case *ast.DoMember:
		c.walk(child, n.Actions)
	case *ast.ExitMember:
		c.walk(child, n.Actions)
	case *ast.InitialNode, *ast.ForkNode, *ast.JoinNode, *ast.MergeNode, *ast.DecisionNode:
		c.walk(child, ast.NodeBodyMembers(n))
	case *ast.StateNode:
		c.walk(child, n.Entry)
		c.walk(child, n.Do)
		c.walk(child, n.Exit)
		c.walk(child, n.Substates)
		for _, region := range n.Regions {
			c.walkNode(child, region)
		}
	case *ast.StateRegion:
		c.walk(child, n.States)
	case *ast.TransitionMember:
		c.walk(child, n.Members)
	case *ast.SendStatement:
		c.walk(child, n.Members)
	case *ast.AssignmentActionNode:
		c.walk(child, n.Members)
	case *ast.SuccessionEdge:
		c.walk(child, n.Members)
	case *ast.WhileLoopActionNode:
		c.walk(child, n.Body)
	case *ast.IfActionNode:
		for _, branch := range n.Branches() {
			c.walkNode(child, branch)
		}
	case *ast.IfBranchNode:
		c.walk(child, n.Body)
	}
}

// checkBody checks the endpoints of one action definition or usage.
func (c *actionEndpointChecker) checkBody(decl ast.Node, scope *symbols.Scope) {
	nodes, hasInitial, err := lower.ActionNodes(decl, scope)
	if err != nil {
		return
	}
	for _, member := range ast.DeclMembers(decl) {
		n := kit.UnwrapMembership(member)
		switch v := n.(type) {
		case *ast.InitialNode:
			if v.Successor == nil {
				continue
			}
			c.checkEndpoint(scope, nodes, hasInitial, v.First, nil, v)
			c.checkEndpoint(scope, nodes, hasInitial, v.Successor, v.First, v)
		case *ast.SuccessionEdge:
			if v.SourceMember == nil && !v.SourceImplied {
				c.checkEndpoint(scope, nodes, hasInitial, v.Source, nil, v)
			}
			if v.TargetMember == nil && !v.TargetImplied {
				c.checkTarget(scope, nodes, hasInitial, v.Target, v)
			}
		case *ast.ControlFlowEdge:
			if v.SourceMember == nil && !v.SourceImplied {
				c.checkEndpoint(scope, nodes, hasInitial, v.Source, nil, v)
			}
			if v.TargetMember == nil && !v.TargetImplied {
				c.checkTarget(scope, nodes, hasInitial, v.Target, v)
			}
		case *ast.TransitionMember:
			if v.Source != nil {
				c.checkEndpoint(scope, nodes, hasInitial, v.Source, nil, v)
			}
			c.checkEndpoint(scope, nodes, hasInitial, v.Target, v.Source, v)
		case *ast.Usage:
			if v.Kind != ast.UsageSuccession || len(v.ConnectorEnds) != 2 {
				continue
			}
			source := connectorEndReference(v.ConnectorEnds[0])
			c.checkEndpoint(scope, nodes, hasInitial, source, nil, v)
			c.checkEndpoint(scope, nodes, hasInitial, connectorEndReference(v.ConnectorEnds[1]), source, v)
		}
	}
}

// checkTarget reports a resolved target end of an edge that may lead to no flow
// and is not an action node.
func (c *actionEndpointChecker) checkTarget(scope *symbols.Scope, nodes []ast.Node, hasInitial bool, ref, subject ast.Node) {
	c.check(scope, nodes, hasInitial, ref, false, nil, subject)
}

// checkEndpoint reports a resolved endpoint that is not an action node: a source end
// when from is nil, else a target end of a succession from from, which may also
// name a succession flow leaving that node.
func (c *actionEndpointChecker) checkEndpoint(scope *symbols.Scope, nodes []ast.Node, hasInitial bool, ref, from, subject ast.Node) {
	c.check(scope, nodes, hasInitial, ref, from == nil, from, subject)
}

func (c *actionEndpointChecker) check(
	scope *symbols.Scope,
	nodes []ast.Node,
	hasInitial bool,
	ref ast.Node,
	sourceEnd bool,
	from, subject ast.Node,
) {
	if ref == nil || lower.ActionEndpointAccepted(nodes, hasInitial, ref, sourceEnd) {
		return
	}
	// A chain through an object to an occurrence is legal notation (SysML v2
	// §7.13.5, §7.17.4); one to a value is not, and one unfollowed is another pass's.
	switch kind, reached := lower.ClassifyChainEnd(nodes, scope, c.ctx.Resolver(), ref); kind {
	case lower.ChainEndAction, lower.ChainEndOccurrence:
		return
	case lower.ChainEndValue:
		if !c.ctx.DownstreamOfFailure(reached.Decl) && !c.ctx.DownstreamOfFailure(subject) {
			c.report(ref, successionEndpoint+actionEndpointText(ref)+" is not an action node")
		}
		return
	}
	if _, ok := ref.(*ast.FeatureChainExpr); ok {
		return
	}
	qn := actionEndpointName(ref)
	if qn == nil {
		return
	}
	sym, ok := c.ctx.Resolver().EndpointSymbol(scope, qn)
	_, _, _, uncertain := resolve.ActionNodeInScope(scope, qn)
	if uncertain || !ok || sym == nil || c.ctx.DownstreamOfFailure(sym.Decl) ||
		c.ctx.DownstreamOfFailure(subject) {
		return
	}
	message := successionEndpoint + actionEndpointText(ref) + " is not an action node"
	if flow, isFlow := sym.Decl.(*ast.Usage); isFlow && flow.Kind == ast.UsageFlow && from != nil {
		switch {
		case lower.GatedFlowAccepted(nodes, from, flow):
			return
		case !flow.IsSuccessionFlow():
			message = successionEndpoint + actionEndpointText(ref) + " is a flow, not a succession flow"
		default:
			message = successionEndpoint + actionEndpointText(ref) + " is a succession flow that does not leave " +
				actionEndpointText(from)
		}
	}
	c.report(ref, message)
}

func (c *actionEndpointChecker) report(ref ast.Node, message string) {
	c.diags = append(c.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     ref.Span(),
		Message:  message,
		Code:     CodeEndpointNotANode,
		Source:   "action-endpoint",
	})
}

// connectorEndReference preserves feature-chain references used by action flows.
func connectorEndReference(end *ast.ConnectorEnd) ast.Node {
	if end == nil {
		return nil
	}
	return end.AttachedTarget()
}

func actionEndpointName(ref ast.Node) *ast.QualifiedName {
	if qn := ast.AsQualifiedName(ref); qn != nil {
		return qn
	}
	chain, ok := ref.(*ast.FeatureChainExpr)
	if !ok {
		return nil
	}
	return actionEndpointName(chain.Operand)
}

func actionEndpointText(ref ast.Node) string {
	if text := lower.FeaturePath(ref); text != "" {
		return text
	}
	return ast.SimpleName(ref)
}
