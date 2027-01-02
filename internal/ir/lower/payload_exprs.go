package lower

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// internExprs interns what the draft's features, attributes, successions and accept
// triggers state in its table, each in the scope it is evaluated in.
func (d *flowDraft) internExprs() {
	if d.Exprs == nil {
		return
	}
	d.internAttributes(d.Attributes)
	d.internFeatures(d.Parameters)
	for _, node := range d.Nodes {
		d.internFeatures(d.Features[node])
		if accept, ok := d.Accepts[node]; ok {
			accept.TriggerExprID = d.Exprs.Intern(triggerExpr(accept.trigger), d.Scope)
			accept.SubsetsID = d.Exprs.Intern(accept.subsets, scopeOr(accept.Scope, d.Scope))
			d.Accepts[node] = accept
		}
		edges := d.Edges[node]
		for i := range edges {
			scope := d.DeclScope(edges[i].decl)
			edges[i].GuardID = d.Exprs.Intern(edges[i].guard, scope)
			edges[i].Probability.intern(d.Exprs, scope)
		}
	}
	// The holders are interned after everything else the flow states, so no other id moves.
	for _, node := range d.Nodes {
		if accept, ok := d.Accepts[node]; ok {
			accept.SubsetsHolderID = d.Exprs.Intern(subsetsHolder(accept.subsets), scopeOr(accept.Scope, d.Scope))
			d.Accepts[node] = accept
		}
	}
}

// subsetsHolder is what holds the event a payload subsets by a chain (`a.b` of
// `accept :> a.b.done`), nil for an event named any other way.
func subsetsHolder(subsets ast.Node) ast.Node {
	if chain, ok := subsets.(*ast.FeatureChainExpr); ok {
		return chain.Operand
	}
	return nil
}

func (g *ActionGraph) internAttributes(attrs []Attribute) {
	for i := range attrs {
		attrs[i].ValueID = g.Exprs.Intern(attrs[i].value, scopeOr(attrs[i].Scope, g.Scope))
	}
}

func (g *ActionGraph) internFeatures(features []Feature) {
	for i := range features {
		features[i].ValueID = g.Exprs.Intern(features[i].value, scopeOr(features[i].Scope, g.Scope))
	}
}

// internExprs interns the expressions the machine states in its table, each in the scope
// it is evaluated in. It walks ordered tables only, so every lowering assigns the same ExprIDs.
func (g *StateGraph) internExprs() {
	if g.Exprs == nil {
		return
	}
	attributes := func(attrs []Attribute) {
		for i := range attrs {
			attrs[i].ValueID = g.Exprs.Intern(attrs[i].value, scopeOr(attrs[i].Scope, g.Scope))
		}
	}
	completion := func(state *ast.StateNode) {
		if config, ok := g.draft.RunToCompletion[state]; ok {
			config.ValueID = g.Exprs.Intern(config.value, config.ValueScope)
			g.draft.RunToCompletion[state] = config
		}
	}
	entries := func(owner ast.Node) {
		for _, entry := range g.entriesIn(owner) {
			entry.GuardID = g.Exprs.Intern(entry.guard, entry.Scope)
		}
	}
	attributes(g.Attributes)
	// The owners are every body that states them: the machine (the nil key) and
	// the owners of regions among them, which are not among the states.
	states := g.statesInOrder()
	for _, state := range states {
		attributes(g.attributesAt(state))
	}
	completion(nil)
	for _, state := range states {
		completion(state)
	}
	for _, owner := range g.draft.featureOwners {
		features := g.featuresOf(owner)
		for i := range features {
			features[i].ValueID = g.Exprs.Intern(features[i].value, scopeOr(features[i].Scope, g.Scope))
		}
	}
	for _, trans := range g.transitionsInOrder() {
		trans.GuardID = g.Exprs.Intern(trans.guard, trans.BodyScope)
		trans.Probability.intern(g.Exprs, trans.BodyScope)
		trans.TriggerExprID = g.Exprs.Intern(triggerExpr(trans.trigger), trans.Scope)
		trans.SubsetsID = g.Exprs.Intern(trans.subsets, trans.Scope)
	}
	entries(nil)
	for _, state := range states {
		entries(state)
	}
	for _, region := range g.regionsInOrder() {
		entries(region)
	}
	// The holders are interned after everything else the machine states, so no other id moves.
	for _, trans := range g.transitionsInOrder() {
		trans.SubsetsHolderID = g.Exprs.Intern(subsetsHolder(trans.subsets), trans.Scope)
	}
}

// triggerExpr is the expression a trigger states: the condition of a change, the
// time of a timer; nil for a trigger stating none.
func triggerExpr(trigger ast.Node) ast.Node {
	switch event := trigger.(type) {
	case *ast.ChangeEvent:
		return event.Condition
	case *ast.TimeEvent:
		return event.Duration
	}
	return nil
}

// intern interns the weight in exprs, in the scope its succession or transition
// is evaluated in.
func (p *Probability) intern(exprs *ExprTable, scope *symbols.Scope) {
	if p != nil {
		p.ExprID = exprs.Intern(p.expr, scope)
	}
}

func scopeOr(scope, otherwise *symbols.Scope) *symbols.Scope {
	if scope != nil {
		return scope
	}
	return otherwise
}
