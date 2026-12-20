package semantics

import (
	"strconv"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// filterPackageParts are the import a filter package owns, as written, and the
// ElementFilterMembership owning each bracket's condition.
type filterPackageParts struct {
	inner       *symbols.Symbol
	memberships []*symbols.Symbol
}

// filterPackageOf is the Package a filtered import `import X::*[c]` owns (KerML 8.2.5.4; SysML.xtext
// FilterPackage): the import as written and a private ElementFilterMembership of c. Nil otherwise.
func (m *Model) filterPackageOf(imp *symbols.Symbol) *symbols.Symbol {
	if m == nil || imp == nil || imp.Implicit == nil || imp.Implicit.Form != symbols.ImplicitImport {
		return nil
	}
	decl, _ := imp.Implicit.Decl.(*ast.Import)
	namespace := imp.Implicit.Owner
	if decl == nil || decl.FilterExpr == nil || namespace == nil || IsFilterPackage(namespace) {
		return nil
	}
	if cached, ok := m.filterPackages[imp]; ok {
		return cached
	}
	pkg := &symbols.Symbol{
		Kind:       symbols.SymbolPackage,
		DocName:    imp.DocName,
		Decl:       decl,
		DeclSpan:   imp.DeclSpan,
		Visibility: ast.VisibilityPrivate,
		Expr:       &symbols.ExpressionElement{Owner: namespace, Role: symbols.ExpressionFilterPackage, Index: imp.Implicit.Ordinal},
	}
	if m.filterPackages == nil {
		m.filterPackages = make(map[*symbols.Symbol]*symbols.Symbol)
		m.filterPackageImports = make(map[*symbols.Symbol]*symbols.Symbol)
	}
	journal(m, m.filterPackages, imp, decl)
	journal(m, m.filterPackageImports, pkg, decl)
	m.filterPackages[imp] = pkg
	m.filterPackageImports[pkg] = imp
	return pkg
}

// FilterConditionSlot is the slot the condition of a filter package's bracket at index is
// minted at: `filter` for the first, numbered from the second on.
func FilterConditionSlot(index int) string {
	if index == 0 {
		return "filter"
	}
	return "filter" + strconv.Itoa(index)
}

// IsFilterPackage reports whether sym is the Package an import with a filter imports.
func IsFilterPackage(sym *symbols.Symbol) bool {
	return sym != nil && sym.Expr != nil && sym.Expr.Role == symbols.ExpressionFilterPackage
}

// FilterPackageImport is the Import that imports and owns the filter package pkg.
func (m *Model) FilterPackageImport(pkg *symbols.Symbol) *symbols.Symbol {
	if m == nil || !IsFilterPackage(pkg) {
		return nil
	}
	return m.filterPackageImports[pkg]
}

// filterPackagePartsOf synthesizes a filter package's import (the declaration's kind and recursion)
// and private filter membership once; the condition resolves its names where the import is written.
func (m *Model) filterPackagePartsOf(pkg *symbols.Symbol) filterPackageParts {
	imp := m.FilterPackageImport(pkg)
	if imp == nil {
		return filterPackageParts{}
	}
	if cached, ok := m.filterPackageMembers[pkg]; ok {
		return cached
	}
	decl := imp.Implicit.Decl.(*ast.Import)
	parts := filterPackageParts{
		inner: &symbols.Symbol{
			Kind:       symbols.SymbolRelationship,
			DocName:    pkg.DocName,
			DeclSpan:   imp.DeclSpan,
			Visibility: decl.Visibility,
			Implicit:   &symbols.ImplicitRelationship{Owner: pkg, Form: symbols.ImplicitImport, Decl: decl},
		},
	}
	for i, condition := range decl.FilterConditions() {
		membership := &symbols.Symbol{
			Kind:       symbols.SymbolRelationship,
			DocName:    pkg.DocName,
			DeclSpan:   condition.Span(),
			Visibility: ast.VisibilityPrivate,
			Implicit:   &symbols.ImplicitRelationship{Owner: pkg, Form: symbols.ImplicitMembership, Decl: decl, Ordinal: i},
		}
		membership.Implicit.Member = &symbols.Symbol{
			Kind:       symbols.SymbolExpression,
			Decl:       condition,
			DeclSpan:   condition.Span(),
			DocName:    pkg.DocName,
			Visibility: ast.VisibilityPrivate,
			OwnerScope: pkg.Expr.Owner.Scope,
			Expr:       &symbols.ExpressionElement{Owner: membership, Role: symbols.ExpressionOperand, Index: i, Slot: FilterConditionSlot(i)},
		}
		parts.memberships = append(parts.memberships, membership)
	}
	if m.filterPackageMembers == nil {
		m.filterPackageMembers = make(map[*symbols.Symbol]filterPackageParts)
	}
	journal(m, m.filterPackageMembers, pkg, decl)
	m.filterPackageMembers[pkg] = parts
	return parts
}
