package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

const (
	controlsFQN         = "Actions::Action::controls"
	transitionGuardFQN  = "TransitionPerformances::TransitionPerformance::guard"
	transitionEffectFQN = "Actions::TransitionAction::effect"
	outgoingHBLinkFQN   = "ControlPerformances::DecisionPerformance::outgoingHBLink"
	incomingHBLinkFQN   = "ControlPerformances::MergePerformance::incomingHBLink"
)

// positionalChain is a feature chain an element subsets for where it stands, with the SysML
// constraint requiring the subsetting and the element that constraint is stated of.
type positionalChain struct {
	chain       *symbols.Symbol
	constraint  string
	constrained *symbols.Symbol
}

// impliedPositionalChains returns the chains sym subsets for where it stands, in the constraints' order.
func (m *Model) impliedPositionalChains(sym *symbols.Symbol) []positionalChain {
	if held := m.impliedFeaturesOf(sym); held != nil {
		return held.positional
	}
	return nil
}

// positionalLinks is a positionalChain yet to be synthesized, with the features it chains.
type positionalLinks struct {
	positionalChain
	links []*symbols.Symbol
}

// positionalChainLinks is what the chains sym subsets for where it stands chain: a succession leaving a
// decision node or entering a merge node (SysML 8.3.17.7, 8.3.17.13), a transition's payload parameter (8.3.18.9).
func (m *Model) positionalChainLinks(sym *symbols.Symbol) []positionalLinks {
	var out []positionalLinks
	add := func(constraint string, constrained, first, last *symbols.Symbol) {
		if first != nil && last != nil && !m.writesChain(sym, first, last) {
			out = append(out, positionalLinks{
				positionalChain: positionalChain{constraint: constraint, constrained: constrained},
				links:           []*symbols.Symbol{first, last},
			})
		}
	}
	if m.reflectiveMetaclassConforms(sym, "Succession") {
		if related := m.ConnectorRelatedFeaturesByEnd(sym); len(related) == 2 {
			if source := related[0]; m.reflectiveMetaclassConforms(source, "DecisionNode") {
				add("checkDecisionNodeOutgoingSuccessionSpecialization", source, source, m.libSymbol(outgoingHBLinkFQN))
			}
			if target := related[1]; m.reflectiveMetaclassConforms(target, "MergeNode") {
				add("checkMergeNodeIncomingSuccessionSpecialization", target, target, m.libSymbol(incomingHBLinkFQN))
			}
		}
	}
	if sym.Expr != nil && sym.Expr.Role == symbols.ExpressionTransitionLinkParameter && sym.Expr.Index == 1 {
		// The second input parameter subsets the trigger action's payload parameter, reached through that action.
		if parts := m.transitionPartsOf(sym.Expr.Owner); parts != nil {
			add("checkTransitionUsagePayloadSpecialization", sym.Expr.Owner, parts.accepter, parts.payload)
		}
	}
	return out
}

// writesChain reports whether sym's declaration specializes the chain of links itself: the constraint is then met as written.
func (m *Model) writesChain(sym *symbols.Symbol, links ...*symbols.Symbol) bool {
	return slices.ContainsFunc(RelationshipsOf(sym), func(rel *ast.Relationship) bool {
		return rel != nil && GeneralizationKind(rel.Kind) &&
			slices.EqualFunc(m.ChainTargetPath(sym, rel.Kind, rel.Target), links, symbols.SameElement)
	})
}
