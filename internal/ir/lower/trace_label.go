package lower

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// literalLabel prefixes the trace label of a literal expression.
const literalLabel = "literal "

// ExprLabel names an expression node for a trace: its kind plus the token that
// identifies it, which is stable across reformatting of the source.
func ExprLabel(node ast.Node) string {
	switch n := node.(type) {
	case nil:
		return "nil"
	case *ast.LiteralInteger:
		return literalLabel + n.Value
	case *ast.LiteralReal:
		return literalLabel + n.Value
	case *ast.LiteralBool:
		return literalLabel + strconv.FormatBool(n.Value)
	case *ast.LiteralString:
		return literalLabel + n.Value
	case *ast.LiteralInfinity:
		return "literal *"
	case *ast.NullExpr:
		return "null"
	case *ast.FeatureReference:
		return "feature " + NameText(n.Name)
	case *ast.QualifiedName:
		return "feature " + NameText(n)
	case *ast.FeatureChainExpr:
		return "chain " + NameText(n.Member)
	case *ast.OperatorExpr:
		return "operator " + n.Operator.String()
	case *ast.InvocationExpr:
		return "invoke " + NameText(n.Type)
	case *ast.SequenceExpr:
		return fmt.Sprintf("sequence of %d", len(n.Elements))
	case *ast.CollectExpr:
		return "collect"
	case *ast.SelectExpr:
		return "select"
	case *ast.IndexExpr:
		return "index"
	case *ast.BodyExpr:
		return "body"
	case *ast.ConstructorExpr:
		return "construct " + NameText(n.Type)
	case *ast.MetadataAccessExpr:
		return "metadata"
	case *ast.CastExpr:
		return "cast " + NameText(n.TargetType)
	default:
		return NodeLabel(node)
	}
}

// NodeLabel returns a stable identifier for an AST node.
// Prefers named nodes (Ident.Name), falls back to node type.
func NodeLabel(node ast.Node) string {
	if node == nil {
		return "nil"
	}

	switch n := node.(type) {
	case *ast.Usage:
		// A step written as a redefinition is traced under the name it
		// answers to, the one it redefines.
		if name, _ := ast.EffectiveName(n); name != "" {
			return name
		}
		return fmt.Sprintf("usage_%s", n.Kind)
	case *ast.Definition:
		if n.Ident.Name != "" {
			return n.Ident.Name
		}
		return fmt.Sprintf("def_%s", n.Kind)
	case *ast.StateNode:
		if n.Name != "" {
			return n.Name
		}
		return "state_anonymous"
	case *ast.InitialNode:
		return labelOr(n.Name(), "initial")
	case *ast.FinalNode:
		return "done"
	case *ast.ForkNode:
		return labelOr(n.Name, "fork")
	case *ast.JoinNode:
		return labelOr(n.Name, "join")
	case *ast.MergeNode:
		return labelOr(n.Name, "merge")
	case *ast.DecisionNode:
		return labelOr(n.Name, "decision")
	case *ast.ActionExecutionNode:
		return labelOr(n.Name, "action")
	case *ast.PseudostateNode:
		return labelOr(n.Name, n.Kind.String())
	case *ast.StateRegion:
		return labelOr(n.Name, "region")
	case *ast.WhileLoopActionNode:
		variable, _ := n.Variable.DeclaredName()
		return LoopLabel(n.Kind, variable, n.Condition != nil)
	case *ast.IfActionNode:
		return "if"
	case *ast.IfBranchNode:
		return n.Kind.String()
	case *ast.AssignmentActionNode:
		return "assign " + ChainText(n.Target)
	case *ast.SendStatement:
		return "send"
	case *ast.PerformActionNode:
		if inv := n.PerformedInvocation(); inv != nil {
			return "perform " + NameText(inv.Type)
		}
		return "perform " + ChainText(n.ActionRef)
	case *ast.TerminateStatement:
		if n.Target != nil {
			return "terminate " + ChainText(n.Target)
		}
		return "terminate"
	case *ast.AcceptActionUsage:
		return labelOr(n.Name, "accept")
	default:
		return fmt.Sprintf("%T", node)
	}
}

// LoopLabel names a loop by the keywords that introduce and end it and, for a
// `for` loop, the variable it binds.
func LoopLabel(kind ast.LoopKind, variable string, conditioned bool) string {
	switch kind {
	case ast.LoopFor:
		return "for " + variable
	case ast.LoopUntil:
		if !conditioned {
			return "loop"
		}
		return "loop until"
	default:
		return "while"
	}
}

// ChainText spells a feature chain as written, `holder.scale`.
func ChainText(n ast.Node) string {
	switch c := n.(type) {
	case *ast.FeatureChainExpr:
		return ChainText(c.Operand) + "." + NameText(c.Member)
	case *ast.FeatureReference:
		return NameText(c.Name)
	}
	return ExprLabel(n)
}

// NameText converts a QualifiedName AST node to "Package::Name" format.
func NameText(qn *ast.QualifiedName) string {
	if qn == nil {
		return ""
	}
	parts := make([]string, 0, len(qn.Parts))
	for _, seg := range qn.Parts {
		if seg.Text != "" {
			parts = append(parts, seg.Text)
		}
	}
	return strings.Join(parts, "::")
}
