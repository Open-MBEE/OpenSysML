package semantics

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// positionalChainLinks is, by requiring constraint, the features each chain a succession of owner's body
// or a part of a transition there subsets for where it stands chains.
func positionalChainLinks(m *Model, owner *symbols.Symbol) map[string][][]string {
	out := map[string][][]string{}
	visit := func(sym *symbols.Symbol) {
		for _, positional := range m.impliedPositionalChains(sym) {
			if !slices.Contains(m.ImpliedSpecializations(sym), positional.chain) {
				continue
			}
			var links []string
			for _, link := range m.impliedChainingFeatures(positional.chain) {
				links = append(links, m.resolver.Index().GetFQN(link))
			}
			out[positional.constraint] = append(out[positional.constraint], links)
		}
	}
	members := append(owner.Scope.Members(), owner.Scope.AnonymousMembers()...)
	for _, member := range append(members, m.statementNodes(owner)...) {
		visit(member)
		if parts := m.transitionPartsOf(member); parts != nil {
			visit(parts.succession)
			for _, parameter := range parts.linkParameters {
				visit(parameter)
			}
		}
	}
	return out
}

func TestControlNodeSuccessionsSubsetTheNodeLinkChain(t *testing.T) {
	m, root := buildModelWithLibraryNamedKind(t, "c.sysml", source.KindSysML, `package P {
	private import ScalarValues::*;
	attribute v : Integer := 0;
	action ctl {
		action a; action b; action c;
		first start; then decide d;
		if v > 1 then a; else b;
		first a then m; first b then m;
		merge m; then c;
	}
}`)
	m.IncludeImpliedRelationships()
	got := positionalChainLinks(m, nestedSym(t, root, "P::ctl"))
	decision := []string{"P::ctl::d", outgoingHBLinkFQN}
	if chains := got["checkDecisionNodeOutgoingSuccessionSpecialization"]; len(chains) != 2 || !slices.Equal(chains[0], decision) || !slices.Equal(chains[1], decision) {
		t.Errorf("successions leaving the decision node subset %v, want two chains of %v", chains, decision)
	}
	merge := []string{"P::ctl::m", incomingHBLinkFQN}
	if chains := got["checkMergeNodeIncomingSuccessionSpecialization"]; len(chains) != 2 || !slices.Equal(chains[0], merge) || !slices.Equal(chains[1], merge) {
		t.Errorf("successions entering the merge node subset %v, want two chains of %v", chains, merge)
	}
	if len(got) != 2 {
		t.Errorf("chains for %v, want the decision and merge constraints only", got)
	}
}

func TestWrittenNodeLinkChainIsNotImpliedAgain(t *testing.T) {
	m, root := buildModelWithLibraryNamedKind(t, "c.sysml", source.KindSysML, `package P {
	action ctl {
		action a; action b;
		decide d;
		succession s :> d.outgoingHBLink first d then a;
		succession r first d then b;
	}
}`)
	m.IncludeImpliedRelationships()
	if chains := m.impliedPositionalChains(nestedSym(t, root, "P::ctl::s")); len(chains) != 0 {
		t.Errorf("a succession that writes the chain d.outgoingHBLink is implied %d more", len(chains))
	}
	if chains := m.impliedPositionalChains(nestedSym(t, root, "P::ctl::r")); len(chains) != 1 {
		t.Errorf("a succession that writes no chain is implied %d, want 1", len(chains))
	}
}

func TestTransitionPayloadSubsetsTheTriggerPayloadChain(t *testing.T) {
	m, root := buildModelWithLibraryNamedKind(t, "c.sysml", source.KindSysML, `package P {
	attribute def Sig;
	state def SD {
		state a; state b;
		transition t first a accept s : Sig then b;
		transition u first b then a;
	}
}`)
	m.IncludeImpliedRelationships()
	got := positionalChainLinks(m, nestedSym(t, root, "P::SD"))
	chains := got["checkTransitionUsagePayloadSpecialization"]
	if len(got) != 1 || len(chains) != 1 || len(chains[0]) != 2 {
		t.Fatalf("chains %v, want one of the trigger action and its payload parameter, for the triggered transition only", got)
	}
	parts := m.transitionPartsOf(nestedSym(t, root, "P::SD::t"))
	if links := m.impliedChainingFeatures(m.impliedPositionalChains(parts.linkParameters[1])[0].chain); !slices.Equal(links, []*symbols.Symbol{parts.accepter, parts.payload}) {
		t.Errorf("the payload parameter's chain does not chain the trigger action and its payload parameter")
	}
}

func TestTransitionFeaturesSubsetTheTransitionActionFeatures(t *testing.T) {
	m, root := buildModelWithLibraryNamedKind(t, "c.sysml", source.KindSysML, `package P {
	attribute def Sig;
	state def SD {
		attribute ok : ScalarValues::Boolean;
		state a; state b;
		transition t first a accept s : Sig if ok do action eff then b;
	}
}`)
	m.IncludeImpliedRelationships()
	transition := nestedSym(t, root, "P::SD::t")
	parts := m.transitionPartsOf(transition)
	for name, c := range map[string]struct {
		sym    *symbols.Symbol
		target string
	}{
		"guard":  {parts.guard, transitionGuardFQN},
		"effect": {m.transitionEffect(transition), transitionEffectFQN},
	} {
		found := false
		for _, rel := range m.ImpliedRelationships(c.sym) {
			if rel.Implicit.Kind != ast.RelSubsets || rel.Implicit.Member != m.libSymbol(c.target) {
				continue
			}
			found = true
			if constraint, _, ok := m.ImpliedConstraint(rel); !ok || constraint.Name != "checkTransitionUsageTransitionFeatureSpecialization" {
				t.Errorf("%s: the subsetting of %s is attributed to %q", name, c.target, constraint.Name)
			}
		}
		if !found {
			t.Errorf("%s: no implied relationship targets %s", name, c.target)
		}
	}
	// The guard's result redefines the result its library guard inherits, and so keeps that name.
	guardResult, _ := m.LookupMember(m.libSymbol(transitionGuardFQN), "result")
	if redefined := m.expressionParameterRedefinitions(m.ExpressionResult(parts.guard)); guardResult == nil ||
		!slices.Contains(redefined, guardResult) {
		t.Errorf("the guard's result redefines %v, not the result of %s", redefined, transitionGuardFQN)
	}
	// The constraint is stated of the transition, whichever of its features the relationship is owned by.
	entailed := false
	for _, rel := range m.ImpliedRelationships(parts.accepter) {
		for _, constraint := range m.EntailedConstraints(rel) {
			entailed = entailed || constraint.Name == transitionFeatureConstraint && constraint.Constrained == transition
		}
	}
	if !entailed {
		t.Error("the trigger action's subsetting of the accepter does not entail the transition feature constraint of its transition")
	}
	for _, feature := range []*symbols.Symbol{parts.guard, m.transitionEffect(transition)} {
		stated := false
		for _, rel := range m.ImpliedRelationships(feature) {
			constraint, constrained, _ := m.ImpliedConstraint(rel)
			stated = stated || constraint.Name == transitionFeatureConstraint && constrained == transition
		}
		if !stated {
			t.Errorf("%s: no implied relationship is required by the transition feature constraint of its transition", feature.Name)
		}
	}
}

func TestControlNodeSubsettingEntailsControls(t *testing.T) {
	m, root := buildModelWithLibraryNamedKind(t, "c.sysml", source.KindSysML, `package P {
	action ctl {
		action a;
		first start; then fork fk; then a;
	}
}`)
	m.IncludeImpliedRelationships()
	for path, want := range map[string]bool{"P::ctl::fk": true, "P::ctl::a": false} {
		entailed := false
		for _, rel := range m.ImpliedRelationships(nestedSym(t, root, path)) {
			entailed = entailed || len(m.EntailedConstraints(rel)) > 0
		}
		if entailed != want {
			t.Errorf("%s: entails checkControlNodeSpecialization = %v, want %v", path, entailed, want)
		}
	}
}

func TestUnnamedControlNodeSuccessionsSubsetTheNodeLinkChain(t *testing.T) {
	m, root := buildModelWithLibraryNamedKind(t, "c.sysml", source.KindSysML, `package P {
	action top {
		action x; action y; action z;
		first start;
		then merge;
		then x;
		then decide;
			if true then y;
			else z;
		then fork;
			then y;
			then z;
	}
}`)
	m.IncludeImpliedRelationships()
	got := positionalChainLinks(m, nestedSym(t, root, "P::top"))
	// An unnamed node has no qualified name: the chain is known by its library link.
	if chains := got["checkDecisionNodeOutgoingSuccessionSpecialization"]; len(chains) != 3 ||
		slices.ContainsFunc(chains, func(links []string) bool { return len(links) != 2 || links[1] != outgoingHBLinkFQN }) {
		t.Errorf("successions leaving the unnamed decision node subset %v, want three chains ending at %s", chains, outgoingHBLinkFQN)
	}
	if chains := got["checkMergeNodeIncomingSuccessionSpecialization"]; len(chains) != 1 || len(chains[0]) != 2 || chains[0][1] != incomingHBLinkFQN {
		t.Errorf("successions entering the unnamed merge node subset %v, want one chain ending at %s", chains, incomingHBLinkFQN)
	}
}
