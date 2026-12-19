package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ImpliedEndReference is the feature a connector end attaches to without a
// `references` clause of its own saying so (`connect s.y to k.u`), which it
// reference-subsets all the same (SysML v2 8.2.2.13.1); nil when a clause does.
func ImpliedEndReference(end *ast.ConnectorEnd) ast.Node {
	target := end.AttachedTarget()
	if target == nil {
		return nil
	}
	for _, rel := range end.Relationships {
		if rel != nil && rel.Kind == ast.RelReferences && rel.Target == target {
			return nil
		}
	}
	return target
}

// connectorEndAttachment is the reference subsetting an end's attachment
// states, as the written edge the relationship object it reflects spans.
func connectorEndAttachment(target ast.Node) *ast.Relationship {
	return impliedRelationship(ast.RelReferences, target)
}

// impliedRelationship is a relationship of kind a declaration implies toward
// target without writing a clause, spanning the node that implies it.
func impliedRelationship(kind ast.RelationshipKind, target ast.Node) *ast.Relationship {
	rel := &ast.Relationship{Kind: kind, Target: target}
	rel.NodeSpan = target.Span()
	return rel
}

// impliedChainEndReference reports whether rel is the ReferenceSubsetting of a `then a.b` succession's
// target end, which owns the chain Feature its target denotes (encodeSuccessionEdge, transitionSuccession).
func impliedChainEndReference(rel *symbols.Symbol) bool {
	return rel != nil && rel.Implicit != nil && rel.Implicit.Form == symbols.ImplicitSuccessionEndReference && rel.Implicit.Node != nil
}

// chainNode is the feature chain a relationship target is written as (`a.b`),
// or nil when it is a name.
func chainNode(target ast.Node) *ast.FeatureChainExpr {
	if fr, ok := target.(*ast.FeatureReference); ok {
		target = fr.Name
	}
	// A reference a member states by a dotted name (`verify spec.sub;`) is the chain its segments nest as.
	if name, ok := target.(*ast.QualifiedName); ok {
		target = dottedTargetChain(name)
	}
	chain, _ := target.(*ast.FeatureChainExpr)
	return chain
}

// recordedRelationship is the recorded fact behind the relationship object
// rel, when its owner is a record that carries one at rel's ordinal.
func recordedRelationship(rel *symbols.Symbol) (symbols.RelationshipFacts, bool) {
	owner := rel.Implicit.Owner
	if !rel.ImplicitWrittenRelationship() || !owner.Recorded() || rel.Implicit.Ordinal >= len(owner.Facts.Relationships) {
		return symbols.RelationshipFacts{}, false
	}
	return owner.Facts.Relationships[rel.Implicit.Ordinal], true
}

// chainTargetFeature is the feature the chain target of the relationship object
// rel denotes as a whole: the implicit chaining feature of KerML 8.3.3.3.9,
// which the relationship targets and owns, and whose chainingFeature are the
// features the chain is written as. Synthesized once per relationship and
// owned by the element the relationship is written on; nil for a relationship
// targeting a name or a chain that does not resolve.
func (m *Model) chainTargetFeature(rel *symbols.Symbol) *symbols.Symbol {
	if m == nil || rel == nil ||
		!rel.ImplicitWrittenRelationship() && !rel.ImplicitShorthandChain() && !impliedChainEndReference(rel) {
		return nil
	}
	var (
		node  *ast.FeatureChainExpr
		facts symbols.RelationshipFacts
	)
	if rel.Implicit.Node != nil {
		node = chainNode(rel.Implicit.Node.Target)
	}
	if node == nil {
		var ok bool
		if facts, ok = recordedRelationship(rel); !ok || !facts.Chain {
			return nil
		}
	}
	owner := rel.Implicit.Owner
	defer m.own(owner).LeaveDoc()
	if cached, ok := m.chainTargets[rel]; ok {
		return cached
	}
	// The chain feature is written whether or not its segments resolve (KerML
	// 8.3.3.3.9); one that resolves to nothing chains no feature.
	scope := owner.Scope
	if scope == nil {
		// A leaf declares no scope of its own; its chain feature still needs
		// one to be owned through.
		scope = symbols.NewScope(owner.OwnerScope, nil)
		scope.SetOwner(owner)
	}
	feature := &symbols.Symbol{
		Kind:       symbols.SymbolReferenceUsage,
		DocName:    owner.DocName,
		DeclSpan:   rel.DeclSpan,
		Visibility: ast.VisibilityDefault,
		OwnerScope: scope,
		Chain:      &symbols.ChainingFeature{Relationship: rel, Node: node},
	}
	if node != nil {
		feature.Decl = node
		feature.DeclSpan = node.Span()
	}
	journal(m, m.chainTargets, rel, owner.Decl)
	m.chainTargets[rel] = feature
	return feature
}

// flowEndChainFeature is the chain Feature the end at position of flow references when more than one feature
// precedes its payload (`flow a.b.x to c.d.y` relates a.b and c.d): synthesized once, nil for any other end.
func (m *Model) flowEndChainFeature(flow *symbols.Symbol, position int) *symbols.Symbol {
	usage, ok := flow.Decl.(*ast.Usage)
	if !ok || flow.Scope == nil {
		return nil
	}
	node := ast.FlowEndChainPrefix(usage, position)
	if node == nil {
		return nil
	}
	defer m.own(flow).LeaveDoc()
	key := flowEndKey{flow: flow, position: position}
	if cached, ok := m.flowEndChains[key]; ok {
		return cached
	}
	// The chain Feature is written whether or not its segments resolve (KerML 8.3.3.3.9), as the
	// conversion mints it; one that resolves to nothing chains no feature (chainTargetChainings).
	feature := &symbols.Symbol{
		Kind:       symbols.SymbolReferenceUsage,
		DocName:    flow.DocName,
		Decl:       node,
		DeclSpan:   node.Span(),
		Visibility: ast.VisibilityDefault,
		OwnerScope: flow.Scope,
		Chain:      &symbols.ChainingFeature{Node: node, Flow: flow, End: position},
	}
	journal(m, m.flowEndChains, key, flow.Decl)
	m.flowEndChains[key] = feature
	return feature
}

// recordedEndChainFeature is the chain Feature the end at position of the recorded connector references, which its
// record names by the chain's features (RelatedChains): synthesized once, nil for an end that is not chained.
func (m *Model) recordedEndChainFeature(connector *symbols.Symbol, position int) *symbols.Symbol {
	if connector.Facts == nil || position >= len(connector.Facts.RelatedChains) || len(connector.Facts.RelatedChains[position]) == 0 {
		return nil
	}
	defer m.own(connector).LeaveDoc()
	key := flowEndKey{flow: connector, position: position}
	if cached, ok := m.recordedEndChains[key]; ok {
		return cached
	}
	scope := connector.Scope
	if scope == nil {
		// A leaf declares no scope of its own; its chain feature still needs one to be owned through.
		scope = symbols.NewScope(connector.OwnerScope, nil)
		scope.SetOwner(connector)
	}
	feature := &symbols.Symbol{
		Kind:       symbols.SymbolReferenceUsage,
		DocName:    connector.DocName,
		DeclSpan:   connector.DeclSpan,
		Visibility: ast.VisibilityDefault,
		OwnerScope: scope,
		Chain:      &symbols.ChainingFeature{Connector: connector, End: position},
	}
	journal(m, m.recordedEndChains, key, connector.Decl)
	m.recordedEndChains[key] = feature
	return feature
}

// flowEndKey names one end of a flow by position.
type flowEndKey struct {
	flow     *symbols.Symbol
	position int
}

// ChainTargetPath is the features a relationship's chain target is written as,
// outermost first, as resolved for a relationship of kind owned by sym: an end's
// attachment resolves where its connector is declared, any other target where
// sym is. Nil when target is a name or a feature of the chain resolves to nothing.
func (m *Model) ChainTargetPath(sym *symbols.Symbol, kind ast.RelationshipKind, target ast.Node) []*symbols.Symbol {
	chain := chainNode(target)
	if chain == nil || m.resolver == nil {
		return nil
	}
	return chainPath(chain, m.chainTargetResolver(sym, kind))
}

// chainTargetResolver resolves one prefix of the chain target of a relationship of
// kind owned by sym, in the scope that relationship reads its target in.
func (m *Model) chainTargetResolver(sym *symbols.Symbol, kind ast.RelationshipKind) func(ast.Node) (*symbols.Symbol, bool) {
	// A message's end is declared by the node it names, and is written where a connector's is.
	isEnd := attachesEnd(sym) || IsMessageEnd(sym)
	scope := sym.OwnerScope
	switch {
	case kind == ast.RelRedefines:
		// A redefinition's chain starts at a feature the owner inherits, not
		// at a member of its own that shadows the name (KerML 8.3.3.3.6).
		return func(prefix ast.Node) (*symbols.Symbol, bool) {
			return m.resolver.ResolveRedefinitionTarget(sym.OwnerScope, sym.Decl, prefix)
		}
	case isEnd && kind.ReferenceSubsets():
		scope = referenceScope(sym)
	}
	return func(prefix ast.Node) (*symbols.Symbol, bool) {
		return m.resolver.ResolveTarget(scope, prefix)
	}
}

// chainPath is the resolved path of a relationship's chain target, from the
// tree (node) or from the record (facts); nil unless every feature resolves.
func (m *Model) chainPath(owner *symbols.Symbol, kind ast.RelationshipKind, node *ast.FeatureChainExpr, facts symbols.RelationshipFacts) []*symbols.Symbol {
	if node != nil {
		return m.ChainTargetPath(owner, kind, node)
	}
	resolved := m.recordedSequence(facts.Path)
	if len(facts.Path) == 0 || len(resolved) != len(facts.Path) {
		return nil
	}
	return resolved
}

// declaredChain is the chain a feature's `chains a.b` clauses state (KerML 8.3.3.3.6): the number of
// features they are written as, and those features in order up to the first unresolved.
func (m *Model) declaredChain(sym *symbols.Symbol) (written int, resolved []*symbols.Symbol) {
	if sym == nil || sym.Implicit != nil || m.resolver == nil {
		return 0, nil
	}
	if sym.Recorded() {
		return m.recordedChain(sym)
	}
	for _, rel := range RelationshipsOf(sym) {
		if rel == nil || rel.Kind != ast.RelChains || rel.Target == nil {
			continue
		}
		var previous *symbols.Symbol
		if written > 0 && len(resolved) == written {
			previous = resolved[written-1]
		}
		length, links := m.chainsClause(sym, rel, written > 0, previous)
		if len(resolved) == written {
			resolved = append(resolved, links...)
		}
		written += length
	}
	return written, resolved
}

// chainsClause is one `chains` clause of sym: the number of features it is written as and those
// features up to the first unresolved. A later clause opens in previous (KerML 8.2.3.5.2).
func (m *Model) chainsClause(sym *symbols.Symbol, rel *ast.Relationship, later bool, previous *symbols.Symbol) (int, []*symbols.Symbol) {
	resolve := m.chainTargetResolver(sym, ast.RelChains)
	if later {
		resolve = func(prefix ast.Node) (*symbols.Symbol, bool) {
			return m.resolver.ResolveChainingTarget(sym.OwnerScope, previous, prefix)
		}
	}
	if node := chainNode(rel.Target); node != nil {
		return len(chainPrefixes(node)), chainPrefix(node, resolve)
	}
	if target, ok := resolve(rel.Target); ok && target != nil {
		return 1, []*symbols.Symbol{target}
	}
	return 1, nil
}

// chainsClausePositions is the features the `chains` clause rel of sym is written as, one position
// each: nil from the first that does not resolve on, in this clause or one before it.
func (m *Model) chainsClausePositions(sym *symbols.Symbol, rel *ast.Relationship) []*symbols.Symbol {
	if sym == nil || sym.Implicit != nil || sym.Recorded() || m.resolver == nil {
		return nil
	}
	var last *symbols.Symbol
	later, broken := false, false
	for _, clause := range RelationshipsOf(sym) {
		if clause == nil || clause.Kind != ast.RelChains || clause.Target == nil {
			continue
		}
		length, links := m.chainsClause(sym, clause, later, last)
		positions := make([]*symbols.Symbol, length)
		if !broken {
			copy(positions, links)
		}
		if clause == rel {
			return positions
		}
		broken = broken || len(links) != length
		if !broken {
			last = links[len(links)-1]
		}
		later = true
	}
	return nil
}

// RecordedRelationshipTarget is what a record carries for the relationship rel of sym: its target
// and, for a chain target, the features it is written as. A `chains` clause resolves by its position.
func (m *Model) RecordedRelationshipTarget(sym *symbols.Symbol, rel *ast.Relationship) (target *symbols.Symbol, path []*symbols.Symbol) {
	if rel.Kind != ast.RelChains {
		return m.RelationshipTarget(sym, rel), m.ChainTargetPath(sym, rel.Kind, rel.Target)
	}
	positions := m.chainsClausePositions(sym, rel)
	if len(positions) == 0 {
		return nil, nil
	}
	if chainNode(rel.Target) == nil {
		return positions[0], nil
	}
	// A chains path keeps a nil for each feature unresolved, so the record states the clause's length.
	return positions[len(positions)-1], positions
}

// recordedChain is declaredChain of a record, whose `chains` facts carry each clause's features.
func (m *Model) recordedChain(sym *symbols.Symbol) (written int, resolved []*symbols.Symbol) {
	for _, rel := range sym.Facts.Relationships {
		if rel.Kind != ast.RelChains {
			continue
		}
		refs := rel.Path
		if len(refs) == 0 {
			refs = []symbols.ElementRef{rel.Target}
		}
		links := m.recordedPositions(refs)
		for i := 0; i < len(links) && links[i] != nil && len(resolved) == written+i; i++ {
			resolved = append(resolved, links[i])
		}
		written += len(refs)
	}
	return written, resolved
}

// chainingFeaturesOf is Feature::chainingFeature of the feature a relationship's chain target (`s.y`)
// denotes: the chain's features in order up to the first unresolved (KerML 8.3.3.3.4); empty otherwise.
func (m *Model) chainingFeaturesOf(sym *symbols.Symbol) []*symbols.Symbol {
	if sym.Chain == nil {
		if _, declared := m.declaredChain(sym); declared != nil {
			return declared
		}
		// A chain held for an implied relationship chains what its derivation recorded.
		return m.impliedChainingFeatures(sym)
	}
	if flow := sym.Chain.Flow; flow != nil {
		// Resolved as far as it goes, as the conversion chains a flow end's prefix (recordFlowEndChains).
		return chainPrefix(sym.Chain.Node, func(prefix ast.Node) (*symbols.Symbol, bool) {
			return m.resolver.ResolveTarget(flow.OwnerScope, prefix)
		})
	}
	if connector := sym.Chain.Connector; connector != nil {
		// Resolved as far as the record names it: the first zero ends the chain.
		path := connector.Facts.RelatedChains[sym.Chain.End]
		if at := slices.IndexFunc(path, symbols.ElementRef.IsZero); at >= 0 {
			path = path[:at]
		}
		return m.recordedSequence(path)
	}
	rel := sym.Chain.Relationship
	if sym.Chain.Node != nil {
		if m.resolver == nil {
			return nil
		}
		return chainPrefix(sym.Chain.Node, m.chainTargetResolver(rel.Implicit.Owner, rel.Implicit.Kind))
	}
	facts, ok := recordedRelationship(rel)
	if !ok {
		return nil
	}
	return m.chainPath(rel.Implicit.Owner, rel.Implicit.Kind, nil, facts)
}
