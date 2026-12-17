package lower

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/bir"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ModelBehavior is one behavior a closed model states: the element declaring it and the
// graph it lowered to, or the error it failed to lower with. Exactly one of the three is set.
type ModelBehavior struct {
	Element *symbols.Symbol
	Action  *ActionGraph
	Machine *StateGraph
	Invalid error
	// StateMachine says an Invalid behavior is a state machine rather than an action.
	StateMachine bool
}

// ShapeFeature is one effective feature of an element, as the closed model states it.
type ShapeFeature struct {
	Name string
	// Symbol is the feature, Owner the type declaring it and Type its resolved type; each may be nil.
	Symbol, Owner, Type   *symbols.Symbol
	Multiplicity          semantics.Range
	MultiplicityDefaulted bool
	// Value is the value the feature states or inherits, ValueDecl the feature it was
	// written on and ValueScope the scope its names resolve in; nil for a feature stating none.
	Value           ast.Node
	ValueDecl       *symbols.Symbol
	ValueScope      *symbols.Scope
	HoldsSet        bool
	Unique          bool
	YieldsToBinding bool
}

// Shapes answers the effective features of an element: own and inherited less the
// redefined, in the order an object of it lays them out; nil for an element holding none.
type Shapes interface {
	ShapeOf(element *symbols.Symbol) []ShapeFeature
}

// CloseModel is the behaviors in closed form over tables they share, with the shape of
// every element those tables name and of every element a shape names in turn.
func CloseModel(resolver *resolve.Resolver, behaviors []ModelBehavior, shapes Shapes) (*bir.Model, error) {
	c := newCloser("", resolver)
	model := &bir.Model{Version: bir.Version}
	for _, b := range behaviors {
		unit := bir.Unit{Element: c.element(b.Element), Kind: bir.KindAction}
		switch {
		case b.Element == nil:
			return nil, &UnclosedError{What: "a behavior of no element"}
		case b.Invalid != nil:
			if b.StateMachine {
				unit.Kind = bir.KindStateMachine
			}
			unit.Invalid = b.Invalid.Error()
		case b.Action != nil && b.Machine == nil:
			if b.Action.draft != nil {
				return nil, &UnclosedError{What: "an action graph still being lowered"}
			}
			unit.Root = c.flowRef(b.Action)
		case b.Machine != nil && b.Action == nil:
			if b.Machine.draft != nil {
				return nil, &UnclosedError{What: "a state graph still being lowered"}
			}
			unit.Kind = bir.KindStateMachine
			unit.Machine = c.machine(b.Machine)
		default:
			return nil, &UnclosedError{What: "a behavior that is not one graph"}
		}
		model.Units = append(model.Units, unit)
	}
	model.Shapes = c.shapes(shapes)
	art, err := c.finish()
	if err != nil {
		return nil, err
	}
	model.Elements, model.Scopes, model.Expressions, model.Flows = art.Elements, art.Scopes, art.Expressions, art.Flows
	return model, nil
}

// shapes writes the shape of each element in the order the element table gained it. A
// shape names elements of its own and states values, and a flow or an expression written
// for one names more, so it writes flows, expressions and shapes until none is left.
func (c *closer) shapes(source Shapes) []bir.Shape {
	var out []bir.Shape
	for shaped := 0; ; {
		c.drain()
		c.closeExprs()
		if source == nil || shaped == len(c.symbols) {
			if len(c.pending) == 0 && c.exprsClosed() {
				return out
			}
			continue
		}
		for ; shaped < len(c.symbols); shaped++ {
			features := source.ShapeOf(c.symbols[shaped])
			if len(features) == 0 {
				continue
			}
			shape := bir.Shape{Element: bir.ElementRef(tableIndex(shaped + 1)), Features: make([]bir.ShapeFeature, 0, len(features))}
			for _, f := range features {
				shape.Features = append(shape.Features, c.shapeFeature(f))
			}
			out = append(out, shape)
		}
	}
}

func (c *closer) shapeFeature(f ShapeFeature) bir.ShapeFeature {
	rec := bir.ShapeFeature{
		Name:                  f.Name,
		Element:               c.element(f.Symbol),
		Owner:                 c.element(f.Owner),
		Type:                  c.element(f.Type),
		Multiplicity:          bir.Range{Lower: closedBound(f.Multiplicity.Lower), Upper: closedBound(f.Multiplicity.Upper)},
		MultiplicityDefaulted: f.MultiplicityDefaulted,
		HoldsSet:              f.HoldsSet,
		Unique:                f.Unique,
		YieldsToBinding:       f.YieldsToBinding,
	}
	if f.Value == nil {
		return rec
	}
	rec.Value = c.tree(f.Value, f.ValueScope)
	if rec.Value == nil {
		return rec
	}
	rec.ValueElement = c.element(f.ValueDecl)
	rec.ValueScope = c.scope(f.ValueScope)
	if f.ValueDecl != nil {
		_, rec.ValueIsDefault, rec.ValueIsInitial, _ = ast.ValuePartOf(f.ValueDecl.Decl)
	}
	return rec
}

func closedBound(b semantics.Bound) bir.Bound {
	return bir.Bound{Value: b.Value, Infinite: b.Infinite, Known: b.Known}
}
