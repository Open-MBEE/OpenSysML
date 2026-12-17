package passes

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// CodeUnitPrecedence marks a unit written after the right operand of `/`, `%`
// or `**`, which measures that operand alone rather than the whole result.
const CodeUnitPrecedence = "unit-precedence"

// lintUnitPrecedence reports `1 / 15 [km]` between plain numbers: the quantity operator binds
// tightest (KerML.xtext PrimaryExpression), so the unit measures the 15 alone.
func (ec *exprChecker) lintUnitPrecedence(scope *symbols.Scope, e *ast.OperatorExpr) {
	if ec.muted || ec.model == nil || ec.lang == source.KindKerML || len(e.Operands) != 2 {
		return
	}
	switch e.Operator {
	case ast.OpDiv, ast.OpMod, ast.OpPow:
	default:
		// `*` reads the same either way; `+` and `-` are incommensurable operands.
		return
	}
	left, right := e.Operands[0], e.Operands[1]
	sign, signed := right.(*ast.OperatorExpr)
	if signed = signed && len(sign.Operands) == 1 && (sign.Operator == ast.OpNeg || sign.Operator == ast.OpPos); signed {
		right = sign.Operands[0]
	}
	quantity, ok := right.(*ast.IndexExpr)
	if !ok || !quantity.Bracket || quantity.Operand == nil || quantity.Index == nil {
		return
	}
	// A parenthesis around the quantity closes after it, inside the operator's span.
	if quantity.Span().End() != e.Span().End() {
		return
	}
	if !ec.plainNumber(scope, left) || !ec.plainNumber(scope, quantity.Operand) {
		return
	}
	if unit, known := ec.model.DimensionOfExpr(scope, quantity); !known || unit.Term.Dimensionless() {
		return
	}
	magnitude := quantity.Operand
	if signed {
		magnitude = &ast.OperatorExpr{Operator: sign.Operator, Operands: []ast.Node{quantity.Operand}}
	}
	var printer ast.ExprPrinter
	unit := printer.Text(quantity.Index)
	meant := "(" + printer.Text(&ast.OperatorExpr{Operator: e.Operator, Operands: []ast.Node{left, magnitude}}) + ") [" + unit + "]"
	ec.diags = append(ec.diags, diag.Diagnostic{
		Severity: diag.SeverityWarning,
		Span:     e.Span(),
		Message: fmt.Sprintf("the unit [%s] measures %s alone, so `%s` applies '%s' to a quantity in %s; write `%s` to measure the whole result in %s",
			unit, printer.Text(quantity.Operand), printer.Text(e), e.Operator, unit, meant, unit),
		Code:   CodeUnitPrecedence,
		Source: lintSource,
		Fixes: []diag.Fix{{
			Title: "Measure the whole result in " + unit,
			Edits: []diag.Edit{diag.Insert(e.Span().Offset, "("), diag.Insert(quantity.Operand.Span().End(), ")")},
		}},
	})
}

// plainNumber reports an operand known to be a number of no dimension.
func (ec *exprChecker) plainNumber(scope *symbols.Scope, operand ast.Node) bool {
	dim, known := ec.model.DimensionOfExpr(scope, operand)
	return known && dim.Term.Dimensionless() && dim.IsMagnitude()
}
