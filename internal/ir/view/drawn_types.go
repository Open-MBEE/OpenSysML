package view

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// drawnExposed is what view exposes less what is only implied: the elements a rendering of it draws.
func (r *Renderer) drawnExposed(view *symbols.Symbol) ([]*symbols.Symbol, error) {
	exposed, err := r.model.ExposedElements(view)
	if err != nil {
		return nil, err
	}
	return r.withoutImplied(view, exposed), nil
}

// withoutImplied is exposed less the implied elements an expose of view only reaches: a wildcard or
// recursive expose takes in the `~P` a port definition owns, which is drawn only when an expose names it.
func (r *Renderer) withoutImplied(view *symbols.Symbol, exposed []*symbols.Symbol) []*symbols.Symbol {
	if !slices.ContainsFunc(exposed, (*symbols.Symbol).Implied) {
		return exposed
	}
	named := map[symbols.ElementKey]bool{}
	reaches, _ := r.model.ExposeReaches(view)
	for _, reach := range reaches {
		if reach.Element != nil {
			named[symbols.KeyOf(reach.Element)] = true
		}
	}
	drawn := make([]*symbols.Symbol, 0, len(exposed))
	for _, sym := range exposed {
		if !sym.Implied() || named[symbols.KeyOf(sym)] {
			drawn = append(drawn, sym)
		}
	}
	return drawn
}

// drawnTypes are the types sym is declared with as a diagram draws them: a
// ConjugatedPortDefinition, implied and never drawn, stands as the port definition it conjugates.
func (r *Renderer) drawnTypes(sym *symbols.Symbol) []*symbols.Symbol {
	types := r.model.DeclaredTypes(sym)
	out := make([]*symbols.Symbol, 0, len(types))
	for _, typ := range types {
		if original := semantics.OriginalPortDefinitionOf(typ); original != nil {
			typ = original
		}
		out = append(out, typ)
	}
	return out
}
