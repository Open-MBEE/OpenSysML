package runtime

import (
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

// ClosedModel is every action and state machine declared under the root scopes, in
// declaration order, in closed form over shared tables, with the shape of every element
// they name. A behavior that fails to lower is in the model with its error.
func (ctx *Context) ClosedModel(roots ...*symbols.Scope) (*bir.Model, error) {
	var behaviors []lower.ModelBehavior
	seen := map[*symbols.Scope]bool{}
	var walk func(scope *symbols.Scope)
	walk = func(scope *symbols.Scope) {
		if scope == nil || seen[scope] {
			return
		}
		seen[scope] = true
		for _, sym := range scope.Declarations() {
			switch sym.Kind {
			case symbols.SymbolActionDef, symbols.SymbolActionUsage:
				graph, err := ctx.model.actionGraph(sym)
				behaviors = append(behaviors, lower.ModelBehavior{Element: sym, Action: graph, Invalid: err})
			case symbols.SymbolStateDef, symbols.SymbolStateUsage:
				graph, err := ctx.model.stateGraph(sym)
				behaviors = append(behaviors, lower.ModelBehavior{Element: sym, Machine: graph, Invalid: err, StateMachine: true})
			}
			walk(sym.Scope)
		}
	}
	for _, root := range roots {
		walk(root)
	}
	return lower.CloseModel(ctx.model.resolver, behaviors, ctx)
}
