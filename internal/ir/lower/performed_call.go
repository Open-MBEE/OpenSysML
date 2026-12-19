package lower

import "github.com/Open-MBEE/OpenSysML/internal/syntax/ast"

// PerformedCall is the action a node or a `perform` statement names, in the form it was written.
type PerformedCall struct {
	// Target is the action named; for a chain it is the chain's last member.
	Target *ast.QualifiedName
	// Chain is the `part.callee` form of the target, whose operand denotes the performer.
	Chain *ast.FeatureChainExpr
	// Expr is the `Callee(...)` form, whose argument list states every input passed.
	Expr *ast.InvocationExpr
	// Referrer is the usage owning the reference subsetting that names the target.
	Referrer ast.Node
}

// chainedCall reads a `part.callee` target; a chain naming no member performs nothing.
func chainedCall(chain *ast.FeatureChainExpr, referrer ast.Node) (PerformedCall, bool) {
	if chain.Member == nil || len(chain.Member.Parts) == 0 {
		return PerformedCall{}, false
	}
	return PerformedCall{Target: chain.Member, Chain: chain, Referrer: referrer}, true
}

// ReferencedCall is the action a usage names by reference subsetting, as `perform Callee;` does.
func ReferencedCall(usage *ast.Usage) (PerformedCall, bool) {
	for _, rel := range usage.Relationships {
		if !rel.Kind.ReferenceSubsets() {
			continue
		}
		switch target := rel.Target.(type) {
		case *ast.QualifiedName:
			return PerformedCall{Target: target, Referrer: usage}, true
		case *ast.FeatureChainExpr:
			return chainedCall(target, usage)
		}
	}
	return PerformedCall{}, false
}

// UsageCall is the action a nested usage performs: the call it has as its value, else the
// action it references, else the one typing it. A usage with only a body performs none.
func UsageCall(usage *ast.Usage) (PerformedCall, bool) {
	if invocation := usage.PerformedInvocation(); invocation != nil {
		return PerformedCall{Target: invocation.Type, Expr: invocation}, true
	}
	if call, ok := ReferencedCall(usage); ok {
		return call, true
	}
	for _, rel := range usage.Relationships {
		if rel.Kind != ast.RelTyping {
			continue
		}
		if target, ok := rel.Target.(*ast.QualifiedName); ok {
			return PerformedCall{Target: target}, true
		}
	}
	return PerformedCall{}, false
}

// StatementCall is the action a `perform` statement names, in any form the parser produces for one.
func StatementCall(node ast.Node) (PerformedCall, bool) {
	switch n := node.(type) {
	case *ast.PerformActionNode:
		if invocation := n.PerformedInvocation(); invocation != nil {
			return PerformedCall{Target: invocation.Type, Expr: invocation}, true
		}
		switch ref := n.ActionRef.(type) {
		case *ast.QualifiedName:
			return PerformedCall{Target: ref}, true
		case *ast.FeatureChainExpr:
			return chainedCall(ref, nil)
		}
	case *ast.Usage:
		return UsageCall(n)
	case *ast.ActionExecutionNode:
		if n.ActionRef != nil {
			return PerformedCall{Target: n.ActionRef}, true
		}
	}
	return PerformedCall{}, false
}
