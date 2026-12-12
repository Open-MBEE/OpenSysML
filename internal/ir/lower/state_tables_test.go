package lower

import (
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// The helpers below list a sealed machine's records by declaration, for tests that search them.

func transitionsBySource(g *StateGraph) map[ast.Node][]*Transition {
	out := make(map[ast.Node][]*Transition)
	for _, trans := range g.TransitionList() {
		out[trans.Source] = append(out[trans.Source], trans)
	}
	return out
}

func regionByState(g *StateGraph) map[*ast.StateNode]*ast.StateRegion {
	out := make(map[*ast.StateNode]*ast.StateRegion)
	for _, id := range g.EveryStateID() {
		if region := g.Provenance.Region(g.StateRegion(id)); region != nil {
			out[g.StateOf(id)] = region
		}
	}
	return out
}

func hiddenRegionByState(g *StateGraph) map[*ast.StateNode]*ast.StateRegion {
	out := make(map[*ast.StateNode]*ast.StateRegion)
	for _, id := range g.EveryStateID() {
		if region := g.Provenance.Region(g.HiddenRegion(id)); region != nil {
			out[g.StateOf(id)] = region
		}
	}
	return out
}

func attributesByState(g *StateGraph) map[*ast.StateNode][]Attribute {
	out := make(map[*ast.StateNode][]Attribute)
	for _, id := range g.EveryStateID() {
		if attrs := g.AttributesOf(id); len(attrs) > 0 {
			out[g.StateOf(id)] = attrs
		}
	}
	return out
}

func scopedStates(g *StateGraph) []*ast.StateNode {
	var out []*ast.StateNode
	for _, id := range g.EveryStateID() {
		if g.StateScope(id) != nil {
			out = append(out, g.StateOf(id))
		}
	}
	return out
}

func joinPlans(g *StateGraph) map[*ast.PseudostateNode]*JoinPlan {
	out := make(map[*ast.PseudostateNode]*JoinPlan)
	for _, id := range g.PseudoIDs() {
		if plan := g.JoinPlanOf(id); plan != nil {
			out[g.Provenance.Pseudostate(id)] = plan
		}
	}
	return out
}

func forkPlans(g *StateGraph) map[*ast.PseudostateNode]*ForkPlan {
	out := make(map[*ast.PseudostateNode]*ForkPlan)
	for _, id := range g.PseudoIDs() {
		if plan := g.ForkPlanOf(id); plan != nil {
			out[g.Provenance.Pseudostate(id)] = plan
		}
	}
	return out
}

func namedTerminates(g *StateGraph) []*ast.Usage {
	var out []*ast.Usage
	for _, usage := range g.terminateDecls() {
		if _, named := g.terminateBehavior(usage); named {
			out = append(out, usage)
		}
	}
	return out
}

func regionInitials(g *StateGraph) map[*ast.StateRegion]*ast.StateNode {
	out := make(map[*ast.StateRegion]*ast.StateNode)
	for region, id := range g.regionIDOf {
		out[region] = g.StateOf(g.RegionInitialOf(id))
	}
	return out
}
