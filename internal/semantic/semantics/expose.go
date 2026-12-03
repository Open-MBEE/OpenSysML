package semantics

import (
	"errors"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A view's exposed elements (SysML v2 8.3.26 Expose, 7.26 Views and Viewpoints) are what its
// Expose relationships import, by the admission name resolution makes, element filters included.

// ErrNotAView is returned when the exposed set is asked of an element that is no
// view. A view definition owns no expose, so its own set is empty.
var ErrNotAView = errors.New("not a view")

// ExposedElements returns what view exposes, in declaration order and once each:
// its own `expose` relationships followed by those of the views it specializes,
// since an Expose is protected; an inherited expose is admitted against this
// view's own conditions too. An empty set is no error, a non-view is
// ErrNotAView, and a nested view's own set is asked of it directly.
func (m *Model) ExposedElements(view *symbols.Symbol) ([]*symbols.Symbol, error) {
	if view == nil || !IsView(view) {
		return nil, ErrNotAView
	}
	out := &exposedSet{seen: map[symbols.ElementKey]bool{}}
	m.addExposed(view, view, out)
	for _, super := range m.AllSupertypes(view) {
		if IsView(super) {
			m.addExposed(view, super, out)
		}
	}
	return out.elems, nil
}

// ExposedMembers returns ExposedElements plus the unnamed members its exposes
// reach, admitting each member through the same view filters.
func (m *Model) ExposedMembers(view *symbols.Symbol) ([]*symbols.Symbol, error) {
	if view == nil || !IsView(view) {
		return nil, ErrNotAView
	}
	out := &exposedSet{seen: map[symbols.ElementKey]bool{}}
	m.addExposedMembers(view, view, out)
	for _, super := range m.AllSupertypes(view) {
		if IsView(super) {
			m.addExposedMembers(view, super, out)
		}
	}
	return out.elems, nil
}

// NestedViews returns the views declared in view's body, in declaration order,
// so a caller can walk a view tree.
func (m *Model) NestedViews(view *symbols.Symbol) ([]*symbols.Symbol, error) {
	if view == nil || !IsView(view) {
		return nil, ErrNotAView
	}
	if view.Scope == nil {
		return nil, nil
	}
	var out []*symbols.Symbol
	for _, member := range view.Scope.Members() {
		if member != view && IsView(member) {
			out = append(out, member)
		}
	}
	return out, nil
}

// addExposed adds what the `expose` relationships declared by one view import
// into the view asked about.
func (m *Model) addExposed(into, view *symbols.Symbol, out *exposedSet) {
	for _, imp := range exposesIn(view.Decl) {
		for _, elem := range m.resolver.ImportedElementsInto(into.Scope, view.Scope, imp) {
			out.add(elem)
		}
	}
}

func (m *Model) addExposedMembers(into, view *symbols.Symbol, out *exposedSet) {
	for _, imp := range exposesIn(view.Decl) {
		for _, elem := range m.resolver.ImportedMembersInto(into.Scope, view.Scope, imp) {
			out.add(elem)
		}
	}
}

// ViewExposureConditions returns every own or inherited element filter that
// governs the elements a view exposes.
func (m *Model) ViewExposureConditions(view *symbols.Symbol) []symbols.ElementFilter {
	if view == nil || !IsView(view) || m.resolver == nil {
		return nil
	}
	return m.resolver.ViewExposureConditions(view)
}

// ViewExposureFilters returns the conditions of ViewExposureConditions apart:
// the filters of the view bodies, and the filter clause of each expose.
func (m *Model) ViewExposureFilters(view *symbols.Symbol) (conditions, exposes []symbols.ElementFilter) {
	if view == nil || !IsView(view) || m.resolver == nil {
		return nil, nil
	}
	return m.resolver.ViewExposureFilters(view)
}

// ExposeClause is one filtered expose of a view: its filter clause and the
// members that expose brings in.
type ExposeClause struct {
	Filter  symbols.ElementFilter
	Members []*symbols.Symbol
}

// FilteredExposes returns each expose of view and its view supertypes that
// states a filter clause, with the members it brings into view.
func (m *Model) FilteredExposes(view *symbols.Symbol) []ExposeClause {
	if view == nil || !IsView(view) || m.resolver == nil {
		return nil
	}
	var out []ExposeClause
	add := func(of *symbols.Symbol) {
		for _, imp := range exposesIn(of.Decl) {
			if imp.FilterExpr == nil {
				continue
			}
			out = append(out, ExposeClause{
				Filter:  symbols.ElementFilter{Expr: imp.FilterExpr, Scope: of.Scope, Span: imp.FilterExpr.Span()},
				Members: m.resolver.ImportedMembersInto(view.Scope, of.Scope, imp),
			})
		}
	}
	add(view)
	for _, super := range m.AllSupertypes(view) {
		if IsView(super) {
			add(super)
		}
	}
	return out
}

// IsView reports whether sym is a view usage or a view definition. Only the
// usage owns Expose relationships; the definition states filters its usages inherit.
func IsView(sym *symbols.Symbol) bool {
	switch sym.Kind {
	case symbols.SymbolViewUsage, symbols.SymbolViewDef:
		return true
	}
	switch decl := sym.Decl.(type) {
	case *ast.Definition:
		return decl.Kind == ast.DefView
	case *ast.Usage:
		return decl.Kind == ast.UsageView
	}
	return false
}

// exposesIn returns the `expose` relationships a view usage owns, the one body
// that admits them (SysML v2 8.3.26.2); a plain `import` there exposes nothing.
func exposesIn(decl ast.Node) []*ast.Import {
	usage, ok := decl.(*ast.Usage)
	if !ok {
		return nil
	}
	var out []*ast.Import
	for _, member := range usage.Members {
		if imp, ok := member.(*ast.Import); ok && imp.IsExpose {
			out = append(out, imp)
		}
	}
	return out
}

// exposedSet collects exposed elements in the order they were reached, once each
// by declaration: two exposes, or two routes to one member, name one element
// however many symbols were built for it.
type exposedSet struct {
	elems []*symbols.Symbol
	seen  map[symbols.ElementKey]bool
}

func (s *exposedSet) add(sym *symbols.Symbol) {
	if sym == nil {
		return
	}
	key := symbols.KeyOf(sym)
	if s.seen[key] {
		return
	}
	s.seen[key] = true
	s.elems = append(s.elems, sym)
}
