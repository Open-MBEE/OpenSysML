package view

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// declarationIDs is a table of element ids for the tests of this package, which links no
// converter: an id names the declaration it is of by qualified name and position, so two
// declarations never share one and a model loaded again answers the same.
type declarationIDs struct{}

// UseDeclarationIDs hands r the table of this package's tests.
func UseDeclarationIDs(r *Renderer) { r.SetElementIDs(declarationIDs{}) }

func (declarationIDs) ElementID(sym *symbols.Symbol) string {
	return fmt.Sprintf("%s_at%d", identity.DerivedElementID(source.QualifiedNameOf(symbols.NameChain(sym))), sym.DeclSpan.Offset)
}

func (ids declarationIDs) RelationshipID(owner *symbols.Symbol, clause *ast.Relationship) string {
	return fmt.Sprintf("%s_relationship_at%d", ids.ElementID(owner), clause.Span().Offset)
}

func (ids declarationIDs) TypingID(owner, target *symbols.Symbol) string {
	return ids.ElementID(owner) + "_typing_" + ids.ElementID(target)
}

func (ids declarationIDs) ImportID(owner *symbols.Symbol, decl *ast.Import) string {
	return fmt.Sprintf("%s_import_at%d", ids.ElementID(owner), decl.Span().Offset)
}

func (declarationIDs) DeclarationID(decl ast.Node) string {
	return fmt.Sprintf("declaration_at%d", decl.Span().Offset)
}

func (declarationIDs) ExpressionID(expr ast.Node) string {
	return fmt.Sprintf("expression_at%d", expr.Span().Offset)
}

func (declarationIDs) LoopBodyID(loop ast.Node) string {
	return fmt.Sprintf("body_at%d", loop.Span().Offset)
}
