package runtime

import (
	"errors"

	"github.com/Open-MBEE/OpenSysML/internal/ir/bir"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// ShapeOf is the effective features of element as a closed model states them (lower.Shapes).
func (ctx *Context) ShapeOf(element *symbols.Symbol) []lower.ShapeFeature {
	features := ctx.FeaturesOf(element)
	if len(features) == 0 {
		return nil
	}
	out := make([]lower.ShapeFeature, len(features))
	for i := range features {
		f := &features[i]
		out[i] = lower.ShapeFeature{
			Name:                  f.Name,
			Symbol:                f.Symbol,
			Owner:                 f.OwnerType,
			Type:                  f.Type,
			Multiplicity:          f.Multiplicity,
			MultiplicityDefaulted: f.MultiplicityDefaulted,
			Value:                 f.DefaultValue,
			ValueDecl:             f.DefaultDecl,
			ValueScope:            f.DefaultScope(),
			HoldsSet:              f.HoldsSet,
			Unique:                f.Unique,
			YieldsToBinding:       f.YieldsToBinding,
		}
	}
	return out
}

// ClosedModel is every action and state machine declared under the root scopes, an
// element's members in declaration order before those a branch or a loop of it declares,
// in closed form over shared tables, with the shape of every element they name. A behavior that fails to lower is in the model with its error; a declaration
// that is a node, an edge or a vertex of its owner's graph is no behavior of its own.
func (ctx *Context) ClosedModel(roots ...*symbols.Scope) (*bir.Model, error) {
	var behaviors []lower.ModelBehavior
	seen := map[*symbols.Scope]bool{}
	// A scope registers an element once under each of its names.
	listed := map[*symbols.Symbol]bool{}
	var walk func(scope *symbols.Scope)
	walk = func(scope *symbols.Scope) {
		if scope == nil || seen[scope] {
			return
		}
		seen[scope] = true
		for _, sym := range scope.AllMembers() {
			if listed[sym] {
				continue
			}
			listed[sym] = true
			switch {
			case sym.Kind == symbols.SymbolStateDef || sym.Kind == symbols.SymbolStateUsage:
				graph, err := ctx.model.stateGraph(sym)
				if !errors.Is(err, lower.ErrPartOfOwner) {
					behaviors = append(behaviors, lower.ModelBehavior{Element: sym, Machine: graph, Invalid: err, StateMachine: true})
				}
			case sym.Kind.IsAction():
				graph, err := ctx.model.actionGraph(sym)
				if !errors.Is(err, lower.ErrPartOfOwner) {
					behaviors = append(behaviors, lower.ModelBehavior{Element: sym, Action: graph, Invalid: err})
				}
			}
			walk(sym.Scope)
		}
		// The body of a branch or a loop is a scope no element owns.
		for _, child := range scope.Children() {
			walk(child)
		}
	}
	for _, root := range roots {
		walk(root)
	}
	return lower.CloseModel(ctx.model.resolver, behaviors, ctx)
}
