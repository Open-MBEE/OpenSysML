package passes

import (
	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// KerMLValidator's validateFunctionResultExpressionMembership and
// validateExpressionResultExpressionMembership message.
const msgResultExpressionAtMostOne = "Only one (owned or inherited) result expression is allowed"

// ResultExpressionPass checks that a function or expression has at most one result expression (KerML 1.1
// §8.3.4.7.3, §8.3.4.7.4) and exactly one return parameter, inherited ones included.
type ResultExpressionPass struct{}

func (ResultExpressionPass) Level() PassLevel { return LevelConstraint }

// ElementScoped: each type gates on the head naming its supertypes.
func (ResultExpressionPass) ElementScoped() { /* marker: per-element gating */ }

func (ResultExpressionPass) Run(ctx *Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	rootScope := ctx.Index.DocumentRoot(name)
	if rootScope == nil {
		return nil
	}
	model := ctx.Model()
	var diags []diag.Diagnostic
	w := &kit.Walker{Ctx: ctx}
	w.Walk(rootScope, func(sym *symbols.Symbol) {
		if !semantics.FunctionLike(sym) {
			return
		}
		if head, typed := w8cOwnerHead(sym.Decl); typed && ctx.DownstreamSpan(head) {
			return
		}
		if d, ok := inheritedReturnConflict(model, sym); ok {
			diags = append(diags, d)
		}
		conflict := model.ResultExpressionConflict(sym)
		if conflict == nil {
			return
		}
		diags = append(diags, diag.Diagnostic{
			Severity: diag.SeverityError,
			Span:     conflict.Node.Span(),
			Message:  msgResultExpressionAtMostOne,
			Code:     "result-expression-at-most-one",
			Source:   "constraint",
		})
	})
	return diags
}
