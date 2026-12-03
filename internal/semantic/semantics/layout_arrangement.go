package semantics

import (
	"fmt"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// Arrangement is how a view is laid out where nothing is positioned: Direction is
// the DiagramLayout::Direction literal it binds ("TB", "LR", "RL", "BT"), "" unstated.
type Arrangement struct {
	Direction string
}

// Rank is one Rank annotation: Attribute is the attribute of a metadata
// definition whose value orders the sibling elements of the view stating it.
type Rank struct {
	Attribute *symbols.Symbol
}

// readArrangement reads an Arrangement body: an optional direction literal. One
// stated anywhere but the body of the view it arranges arranges nothing.
func (m *Model) readArrangement(site *LayoutSite, sym *symbols.Symbol, bindings []MetadataBinding) {
	if !IsView(sym) || !site.StatedInBodyOf(sym) {
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node,
			Message: "Arrangement belongs in the body of the view it arranges"})
		return
	}
	arrangement := &Arrangement{}
	for _, b := range bindings {
		if b.Feature != "direction" || b.Value == nil {
			continue
		}
		v := m.annotationValue(b.Scope, b.Value)
		literal, ok := strings.CutPrefix(v.RefFQN, DirectionFQN+"::")
		if v.Kind != symbols.FilterValueRef || !ok {
			site.Problems = append(site.Problems, LayoutProblem{Node: b.Value,
				Message: "direction of Arrangement is not a literal of " + DirectionFQN})
			return
		}
		arrangement.Direction = literal
	}
	site.Arrangement = arrangement
}

// readRank reads a Rank: it is about the attribute of a metadata definition it
// ranks by, and is stated in the body of the view whose elements it orders.
func (m *Model) readRank(site *LayoutSite, sym *symbols.Symbol) {
	owner := sym.Owner()
	switch {
	case !site.About || owner == nil || owner.Kind != symbols.SymbolMetadataDef || sym.Kind != symbols.SymbolAttributeUsage:
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node,
			Message: "Rank names, with `about`, the attribute of a metadata definition to rank by"})
	case site.View == nil:
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node,
			Message: "Rank belongs in the body of the view whose elements it orders"})
	default:
		site.Rank = &Rank{Attribute: sym}
	}
}

// ArrangementOf is the Arrangement annotation stated in the body of view, the
// first one when it states several.
func (m *Model) ArrangementOf(view *symbols.Symbol) (*LayoutSite, bool) {
	if view == nil {
		return nil, false
	}
	for _, site := range m.LayoutSitesOf(view) {
		if site.TypeFQN == ArrangementFQN {
			return site, true
		}
	}
	return nil, false
}

// RanksOf lists the Rank annotations in the body of view in declaration order, a
// restated one once, each returned whether or not it reads so a Problem is reported.
func (m *Model) RanksOf(view *symbols.Symbol) []*LayoutSite {
	if m == nil || view == nil || view.Scope == nil {
		return nil
	}
	var out []*LayoutSite
	seen := map[*symbols.Symbol]bool{}
	view.Scope.WalkDeclarations(func(sym *symbols.Symbol) {
		if m.annotationTypeFQN(sym) != RankFQN {
			return
		}
		site, elem := m.LayoutSiteDeclaredBy(sym)
		if site == nil || seen[elem] {
			return
		}
		seen[elem] = true
		out = append(out, site)
	})
	return out
}

// RankValue is what an element's annotations bind to a Rank's attribute.
type RankValue struct {
	// Value is the number bound; Ranked reports that there is one.
	Value  float64
	Ranked bool
	// Problem says why a value that is bound does not rank the element, "" when
	// it does or when nothing is bound.
	Problem string
}

// RankValueOf is the value the first annotation of elem whose definition has the
// attribute rank names binds to it, the definition's own value where it binds none.
func (m *Model) RankValueOf(elem *symbols.Symbol, rank *Rank) RankValue {
	if m == nil || elem == nil || rank == nil || rank.Attribute == nil {
		return RankValue{}
	}
	attribute := rank.Attribute
	definition := attribute.Owner()
	for _, a := range m.annotationsOf(elem) {
		if a.typ == nil || !sameElement(a.typ, definition) && !m.Conforms(a.typ, definition) {
			continue
		}
		values, bound := a.bound[attribute.Name]
		if !bound {
			values = a.defaults[attribute.Name]
		}
		if len(values) == 0 {
			continue
		}
		if len(values) > 1 {
			return RankValue{Problem: fmt.Sprintf("%s binds %d values", attribute.Name, len(values))}
		}
		number, ok := FilterNumber(values[0])
		if !ok {
			return RankValue{Problem: attribute.Name + " is not a constant number"}
		}
		return RankValue{Value: number.AsReal(), Ranked: true}
	}
	return RankValue{}
}
