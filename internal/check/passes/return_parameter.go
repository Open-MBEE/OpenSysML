package passes

import (
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// msgReturnParameterOwner reports a `return` parameter owned by a type that is
// no function or expression (KerML validateReturnParameterMembershipOwningType).
const msgReturnParameterOwner = "Return parameter membership not allowed: only a function or expression (calculation, constraint) declares a result; write `out` for an output"

// checkReturnParameterOwner reports a result parameter whose owning type is no
// function or expression.
func (cc *constraintChecker) checkReturnParameterOwner(sym *symbols.Symbol) {
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || !usage.IsResult || semantics.ResultParameterOwnerValid(sym) {
		return
	}
	cc.diags = append(cc.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     usage.Span(),
		Message:  msgReturnParameterOwner,
		Code:     "return-parameter-owner",
		Source:   "constraint",
	})
}

// checkReturnParameterDirection reports a result parameter written with a direction other than
// `out`, the one its membership requires (KerML 1.1 §8.3.4.7.8 parameterDirection, §8.3.4.6.4
// validateParameterMembershipParameterDirection).
func (cc *constraintChecker) checkReturnParameterDirection(sym *symbols.Symbol) {
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || !usage.IsResult || usage.ReturnDirection == ast.DirNone || usage.ReturnDirection == ast.DirOut {
		return
	}
	cc.diags = append(cc.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     usage.Span(),
		Message: "A return parameter has direction `out`, not `" + usage.ReturnDirection.String() +
			"`: drop the direction, or declare a parameter without `return`",
		Code:   "return-parameter-direction",
		Source: "constraint",
	})
}

// inheritedReturnConflict reports a function or expression whose return parameters, inherited ones
// included, are not exactly one (KerML 1.1 §8.3.4.7.3 validateExpressionResultParameterMembership,
// §8.3.4.7.4 validateFunctionResultParameterMembership). Several owned ones are W10BStructuralPass's.
func inheritedReturnConflict(model *semantics.Model, sym *symbols.Symbol) (diag.Diagnostic, bool) {
	if !semantics.DeclaresFunction(sym.Decl) || ownedReturns(sym.Decl) > 1 {
		return diag.Diagnostic{}, false
	}
	d := diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     sym.Decl.Span(),
		Code:     "inherited-return-parameter",
		Source:   "constraint",
	}
	returns := model.ReturnParametersOf(sym)
	switch {
	case len(returns.Members) > 1:
		names := make([]string, len(returns.Members))
		for i, r := range returns.Members {
			names[i] = returnName(r)
		}
		d.Message = "Only one (owned or inherited) return parameter is allowed, found " + strings.Join(names, " and ") +
			": declare one `return` that redefines them"
	case len(returns.Members) == 0 && len(returns.Redefined) > 0:
		d.Message = "The return parameter " + returnName(returns.Redefined[0]) +
			" is redefined by a feature that is no return parameter, which leaves none: write `return` on the redefining feature"
	default:
		return diag.Diagnostic{}, false
	}
	return d, true
}

func ownedReturns(decl ast.Node) int {
	count := 0
	for _, m := range ast.DeclMembers(decl) {
		if u, ok := unwrapUsageMember(m); ok && u.IsResult {
			count++
		}
	}
	return count
}

// returnName names a return parameter through its owner, by its role where it declares no name.
func returnName(sym *symbols.Symbol) string {
	name := sym.Name
	if name == "" {
		name = "result"
	}
	if owner := sym.Owner(); owner != nil && owner.Name != "" {
		return owner.Name + "::" + name
	}
	return name
}
