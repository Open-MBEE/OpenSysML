package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Implicit redefinition of connector ends by position (SysML v2 7.13.2, 7.14.2,
// KerML 7.4.6): an end of a connector, in lexical order, redefines the end at
// the same position of each connector its owner specializes, and so takes that
// end's type.

// connectorLike reports whether sym declares a connector — the only owning
// types whose end features are matched by position, and the only general types
// whose ends are implicitly redefined. A recorded symbol answers from its kind
// facts.
func connectorLike(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if kind, ok := sym.DefinitionKind(); ok {
		switch kind {
		case ast.DefConnection, ast.DefInterface, ast.DefAllocation, ast.DefFlow,
			ast.DefAssoc, ast.DefBinding:
			return true
		}
	}
	if kind, ok := sym.UsageKind(); ok {
		switch kind {
		case ast.UsageConnection, ast.UsageInterface, ast.UsageAllocation,
			ast.UsageConnector, ast.UsageFlow, ast.UsageSuccession,
			ast.UsageAssoc, ast.UsageInteraction, ast.UsageBinding:
			return true
		}
	}
	return false
}

func (m *Model) isConnectorLike(sym *symbols.Symbol) bool {
	return connectorLike(sym) || sym != nil && sym.Decl == nil && m.IsBinaryConnector(sym)
}

// IsAssociationOrConnector reports whether sym's declaration kind makes it an Association or a
// Connector (assoc, interaction, connector, flow, SysML connection kinds); no library is needed.
func (m *Model) IsAssociationOrConnector(sym *symbols.Symbol) bool {
	return m != nil && m.isConnectorLike(sym)
}

// ownedEnds returns the end features sym owns, one entry per end in
// declaration order: first the ends of its `connect` clause, then the `end`
// features of its body. An end whose symbol is not registered still occupies
// its position, reported as a nil entry. A recorded connector reads its ends
// from its record, which carries no entry for an end with no name of its own.
func (m *Model) ownedEnds(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	if ends := m.synthesizedSuccessionEnds(sym); len(ends) > 0 {
		// A synthesized succession (`then b;`, `first a then b;`, a transition's) owns the ends synthesized for it.
		return ends
	}
	if sym.Scope == nil {
		return nil
	}
	if sym.Recorded() {
		out := make([]*symbols.Symbol, len(sym.Facts.Ends))
		for i, ref := range sym.Facts.Ends {
			if !ref.IsZero() {
				out[i] = m.recordedElement(ref)
			}
		}
		return out
	}
	if ends := m.SuccessionEndMembers(sym); ends != nil {
		return ends
	}
	if ends := m.FlowEndMembers(sym); ends != nil {
		return ends
	}
	var out []*symbols.Symbol
	if u, ok := sym.Decl.(*ast.Usage); ok {
		for _, end := range u.ConnectorEnds {
			if end == nil {
				continue
			}
			out = append(out, memberSymbol(sym.Scope, end))
		}
	}
	for _, member := range declMembers(sym) {
		usage, ok := unwrapUsage(member)
		if !ok || !usage.IsEnd {
			continue
		}
		// An end with no registered symbol still occupies its position.
		out = append(out, memberSymbol(sym.Scope, usage))
	}
	return out
}

// OwnedConnectorEnds is ownedEnds for a connector, and false for any other
// symbol: the end signature an interface record keeps of it.
func (m *Model) OwnedConnectorEnds(sym *symbols.Symbol) ([]*symbols.Symbol, bool) {
	if !connectorLike(sym) {
		return nil, false
	}
	return m.ownedEnds(sym), true
}

// connectorEnd is one effective end of a connector: the end feature, or, for
// an end with no symbol (`connect a to b`), the connector and position declaring it.
type connectorEnd struct {
	feature *symbols.Symbol
	owner   *symbols.Symbol
	index   int
}

// identity keys an end so one declaration inherited along several paths is one end.
func (e connectorEnd) identity() connectorEnd {
	if e.feature != nil {
		return connectorEnd{feature: e.feature}
	}
	return e
}

// endsOf returns the effective ends of the connector sym as features, nil for
// an end that has none, in the order of effectiveEnds.
func (m *Model) endsOf(sym *symbols.Symbol) []*symbols.Symbol {
	return endFeatures(m.effectiveEnds(sym))
}

func endFeatures(ends []connectorEnd) []*symbols.Symbol {
	if len(ends) == 0 {
		return nil
	}
	out := make([]*symbols.Symbol, len(ends))
	for i, end := range ends {
		out[i] = end.feature
	}
	return out
}

// effectiveEnds returns sym's owned ends in declaration order, then the unredefined
// ends of its generals, each once however many paths inherit it. Memoized.
func (m *Model) effectiveEnds(sym *symbols.Symbol) []connectorEnd {
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.ends[sym]; ok {
		return cached
	}
	if sym == nil {
		return nil
	}
	// Guard against re-entrancy on cyclic specialization graphs.
	journal(m, m.ends, sym, sym.Decl)
	m.ends[sym] = nil

	if sym.Decl == nil && !sym.Recorded() && m.IsBinaryConnector(sym) {
		var out []connectorEnd
		for i, name := range binaryConnectorEndNames {
			end, ok := m.LookupMember(sym, name)
			if !ok {
				m.ends[sym] = nil
				return nil
			}
			out = append(out, connectorEnd{feature: end, owner: sym, index: i})
		}
		m.ends[sym] = out
		return out
	}

	owned := m.ownedEnds(sym)
	out := make([]connectorEnd, 0, len(owned))
	for i, end := range owned {
		out = append(out, connectorEnd{feature: end, owner: sym, index: i})
	}

	redefined := m.redefinedByEnds(owned)
	var inherited []connectorEnd
	for _, sup := range m.DirectSupertypes(sym) {
		for i, end := range m.effectiveEnds(sup) {
			if !endRedefined(end.feature, i, owned, redefined) {
				inherited = append(inherited, end)
			}
		}
	}
	out = append(out, m.unmaskedEnds(inherited, !sym.IsFeature())...)

	m.ends[sym] = out
	return out
}

// unmaskedEnds drops ends already listed and ends another listed end redefines and, for a definition (merge),
// ends redefining an end one of another general listed before them redefines; one general's own ends all pass
// down (KerML 8.3.4.1.1). A usage keeps the ends of each general apart, as the pilot counts them.
func (m *Model) unmaskedEnds(ends []connectorEnd, merge bool) []connectorEnd {
	masked := make(map[*symbols.Symbol]bool)
	for _, end := range ends {
		for _, redefined := range m.AllRedefinedFeatures(end.feature) {
			masked[redefined] = true
		}
	}
	seen := make(map[connectorEnd]bool)
	covered := make(map[*symbols.Symbol]*symbols.Symbol)
	out := make([]connectorEnd, 0, len(ends))
	for _, end := range ends {
		id := end.identity()
		redefined := m.AllRedefinedFeatures(end.feature)
		coveredElsewhere := func(s *symbols.Symbol) bool {
			owner, ok := covered[s]
			return ok && owner != end.owner
		}
		if masked[end.feature] || seen[id] || merge && slices.ContainsFunc(redefined, coveredElsewhere) {
			continue
		}
		seen[id] = true
		for _, s := range redefined {
			if _, ok := covered[s]; !ok {
				covered[s] = end.owner
			}
		}
		out = append(out, end)
	}
	return out
}

// RedefinedByAnEnd reports whether an end of typ redefines feature, by clause or by position: an
// instance of typ has that end in feature's place, whatever name the type itself keeps (KerML 7.3.4.5).
func (m *Model) RedefinedByAnEnd(typ, feature *symbols.Symbol) bool {
	if m == nil || typ == nil || feature == nil {
		return false
	}
	for _, end := range m.endsOf(typ) {
		if end != nil && end != feature && slices.Contains(m.AllRedefinedFeatures(end), feature) {
			return true
		}
	}
	return false
}

// redefinedByEnds returns every feature the owned ends redefine, by clause or by position.
func (m *Model) redefinedByEnds(owned []*symbols.Symbol) map[*symbols.Symbol]bool {
	redefined := make(map[*symbols.Symbol]bool)
	for _, end := range owned {
		for _, target := range m.AllRedefinedFeatures(end) {
			redefined[target] = true
		}
	}
	return redefined
}

// endRedefined reports whether an owned end redefines the general end at position i;
// an end without a symbol on either side, or one a `connect` clause declares
// without a name, is matched by position alone (SysML v2 8.2.2.13.1).
func endRedefined(end *symbols.Symbol, i int, owned []*symbols.Symbol, redefined map[*symbols.Symbol]bool) bool {
	if end == nil {
		return i < len(owned)
	}
	if redefined[end] {
		return true
	}
	return i < len(owned) && (owned[i] == nil || !owned[i].Named())
}

// namedEnds returns the ends of general that end's `:>>` clauses name, matched
// syntactically against each candidate's owner chain (resolving would re-enter DirectSupertypes).
func namedEnds(end *symbols.Symbol, general []*symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	if end == nil {
		return nil
	}
	for _, rel := range RelationshipsOf(end) {
		if rel == nil || rel.Kind != ast.RelRedefines {
			continue
		}
		qn, ok := rel.Target.(*ast.QualifiedName)
		if !ok || len(qn.Parts) == 0 {
			continue
		}
		for _, candidate := range general {
			if candidate != nil && qualifiedNameNames(qn, candidate) {
				out = append(out, candidate)
			}
		}
	}
	return out
}

// qualifiedNameNames reports whether qn's segments, read from the last, match
// sym's name and then its owners' names; `$` pins the chain to the root.
func qualifiedNameNames(qn *ast.QualifiedName, sym *symbols.Symbol) bool {
	parts := qn.Parts
	if len(parts) == 0 || symbols.LastSegment(sym.Name) != parts[len(parts)-1].Text {
		return false
	}
	scope := sym.OwnerScope
	for i := len(parts) - 2; i >= 0; i-- {
		if parts[i].Text == "$" {
			return i == 0 && (scope == nil || scope.Owner() == nil)
		}
		if scope == nil || scope.Owner() == nil || scope.Owner().Name != parts[i].Text {
			return false
		}
		scope = scope.Owner().OwnerScope
	}
	return true
}

// ImplicitEndRedefinitions returns the ends of the types its owner specializes
// that sym redefines by occupying their position, whatever its `:>>` clauses
// name besides. The features it redefines are one feature with it, so an object
// holds one set of values under all their names.
func (m *Model) ImplicitEndRedefinitions(sym *symbols.Symbol) []*symbols.Symbol {
	return m.implicitEndRedefinitions(sym)
}

// implicitEndRedefinitions returns the end at sym's position of each general its owner states or keeps
// after the redundancy rules (KerML 1.1 §8.3.3.3.4 checkFeatureEndRedefinition; §8.4.2), or nothing.
func (m *Model) implicitEndRedefinitions(sym *symbols.Symbol) []*symbols.Symbol {
	if !declaresEnd(sym) || sym.OwnerScope == nil || sym.OwnerScope.Owner() == nil {
		return nil
	}
	owner := sym.OwnerScope.Owner()
	kept := m.ImpliedSpecializations(owner)
	generals := slices.DeleteFunc(slices.Clone(m.DirectSupertypes(owner)), func(general *symbols.Symbol) bool {
		return !slices.Contains(kept, general) && slices.Contains(m.ImplicitGenerals(owner), general)
	})
	return m.endRedefinitionsOver(sym, generals)
}

// endRedefinitionsOver returns the ends at sym's position in the given generals of its owner.
func (m *Model) endRedefinitionsOver(sym *symbols.Symbol, generals []*symbols.Symbol) []*symbols.Symbol {
	owner := sym.OwnerScope.Owner()
	position := -1
	for i, end := range m.ownedEnds(owner) {
		if end == sym {
			position = i
			break
		}
	}
	if position < 0 {
		return nil
	}

	var out []*symbols.Symbol
	for _, sup := range generals {
		supEnds := m.endsOf(sup)
		if position >= len(supEnds) {
			continue
		}
		if target := supEnds[position]; target != nil && target != sym {
			out = append(out, target)
		}
	}
	if i, ok := symbols.ImpliedSuccessionEndIndex(sym); ok && len(out) == 0 {
		// A `then` succession's minted end redefines the happensBeforeLinks end at its position.
		if end := m.impliedEnd(ast.UsageSuccession, i); end != nil {
			out = append(out, end)
		}
	}
	if i, ok := symbols.ImpliedFlowEndIndex(sym); ok && len(out) == 0 {
		// A flow's minted end redefines the Flows::flows end at its position (source, target).
		if end := m.impliedEnd(ast.UsageFlow, i); end != nil {
			out = append(out, end)
		}
	}
	return out
}

// declaredEndCount counts sym's owned ends plus the unclaimed ends of its declared
// generals; it consults no implicit base, so implicit base selection may use it.
func (m *Model) declaredEndCount(sym *symbols.Symbol) int {
	owned := m.ownedEnds(sym)
	var inherited []connectorEnd
	for _, rel := range RelationshipsOf(sym) {
		if rel == nil || !Generalizes(sym, rel.Kind) {
			continue
		}
		sup := m.relationshipTarget(sym, rel)
		if sup == nil || sup == sym {
			continue
		}
		ends := m.effectiveEnds(sup)
		features := endFeatures(ends)
		for i, end := range ends {
			if !endClaimed(end.feature, i, owned, features) {
				inherited = append(inherited, end)
			}
		}
	}
	return len(owned) + len(m.unmaskedEnds(inherited, !sym.IsFeature()))
}

// endClaimed reports whether an owned end takes over general end i: by position,
// or by the ends its redefinition clause names.
func endClaimed(end *symbols.Symbol, i int, owned, general []*symbols.Symbol) bool {
	if i < len(owned) {
		return true
	}
	if end == nil {
		return false
	}
	for _, o := range owned {
		if slices.Contains(namedEnds(o, general), end) {
			return true
		}
	}
	return false
}

// IsEndFeature reports whether sym is an end feature (KerML Feature::isEnd), as declaresEnd reads it.
func IsEndFeature(sym *symbols.Symbol) bool {
	return declaresEnd(sym)
}

// declaresEnd reports whether sym declares an end feature: an end of a
// `connect` clause, or a body feature declared with the `end` modifier.
func declaresEnd(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if sym.Recorded() {
		return sym.Facts.Modifiers.Has(symbols.ModEnd)
	}
	switch d := sym.Decl.(type) {
	case *ast.ConnectorEnd:
		return true
	case *ast.Usage:
		return d.IsEnd
	case *symbols.ImpliedDecl:
		_, ok := symbols.ImpliedConnectorEndIndex(sym)
		return ok
	}
	// A flow's `from`/`to` end, declared by the node naming what it attaches to;
	// a message's event ends are parameters, not ends (SysML.xtext MessageEventMember).
	return sym.Kind == symbols.SymbolConnectorEnd && !IsMessageEnd(sym)
}

// UnmatchedConnectorEnds returns the ends the connector sym declares that
// redefine no end of a general connector, together with the general connector
// that has too few ends. A connector with no connector-like general — an
// untyped `connect a to b` — has none: there is nothing to match against.
func (m *Model) UnmatchedConnectorEnds(sym *symbols.Symbol) (*symbols.Symbol, []*symbols.Symbol) {
	if !m.isConnectorLike(sym) {
		return nil, nil
	}
	owned := m.ownedEnds(sym)
	if len(owned) == 0 {
		return nil, nil
	}
	for _, sup := range m.DirectSupertypes(sym) {
		if !m.isConnectorLike(sup) {
			continue
		}
		supEnds := m.endsOf(sup)
		if len(supEnds) == 0 {
			// The general's own ends are not enumerable (no parsed body, or they
			// are inherited from an unparsed library), so its arity is unknown.
			continue
		}
		var unmatched []*symbols.Symbol
		for i, end := range owned {
			// An end with no name of its own matches by position alone; one
			// beyond the general's arity is an excess end, not an unmatched one.
			if end == nil || !end.Named() || i < len(supEnds) || len(namedEnds(end, supEnds)) > 0 {
				continue
			}
			unmatched = append(unmatched, end)
		}
		if len(unmatched) > 0 {
			return sup, unmatched
		}
	}
	return nil, nil
}

// ConnectorEndCount returns the number of effective ends of the connector sym.
func (m *Model) ConnectorEndCount(sym *symbols.Symbol) int {
	count := len(m.endsOf(sym))
	if count == 0 && sym != nil && sym.Decl == nil &&
		m.fqnOf(sym) == binaryConnectorBaseFQN {
		return len(binaryConnectorEndNames)
	}
	return count
}

// BinaryConnectorExcessEnds returns the ends past the second of a connector or
// association that conforms to Links::BinaryLink yet has more than two
// effective ends (KerML 1.1 validateAssociationBinarySpecialization,
// validateConnectorBinarySpecialization), with the effective end count. Each
// node is an owned end beyond position two, or the declaration itself when only
// inherited ends take the count past two.
func (m *Model) BinaryConnectorExcessEnds(sym *symbols.Symbol) ([]ast.Node, int) {
	if sym == nil || sym.Decl == nil || !connectorLike(sym) {
		return nil, 0
	}
	total := m.ConnectorEndCount(sym)
	if total <= 2 || !m.IsBinaryConnector(sym) {
		return nil, total
	}
	usage, _ := sym.Decl.(*ast.Usage)
	var excess []ast.Node
	for i, end := range m.ownedEnds(sym) {
		if i < 2 {
			continue
		}
		switch {
		case end != nil && end.Decl != nil:
			excess = append(excess, end.Decl)
		case clauseEndNode(usage, i) != nil:
			excess = append(excess, clauseEndNode(usage, i))
		}
	}
	if len(excess) == 0 {
		excess = []ast.Node{sym.Decl}
	}
	return excess, total
}

// RelatedFeatureCount returns how many features the ends of the connector sym
// reference (KerML 1.1 Connector::relatedFeature): the ends of its `connect`,
// `from`/`to` and binding clauses, its owned end features with a reference
// clause, and the inherited ends it does not redefine that reference one.
func (m *Model) RelatedFeatureCount(sym *symbols.Symbol) int {
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || !connectorLike(sym) {
		return 0
	}
	count := ownedRelatedFeatureCount(usage)
	for _, end := range m.effectiveEnds(sym) {
		if end.owner == sym {
			// Clause ends are counted above; only body ends with a reference remain.
			if end.feature == nil {
				continue
			}
			if d, ok := end.feature.Decl.(*ast.Usage); ok && referencesFeature(d.Relationships) {
				count++
			}
		} else if endReferencesFeature(end) {
			count++
		}
	}
	if len(m.ownedEnds(sym)) == 0 {
		count += m.clauseRelatedFeatureCount(sym, make(map[*symbols.Symbol]bool))
	}
	return count
}

// clauseRelatedFeatureCount counts the related features of generals whose ends occupy
// no position of their own (`flow f from a to b`), inherited whole by an endless sym.
func (m *Model) clauseRelatedFeatureCount(sym *symbols.Symbol, visited map[*symbols.Symbol]bool) int {
	visited[sym] = true
	count := 0
	for _, sup := range m.DirectSupertypes(sym) {
		usage, ok := sup.Decl.(*ast.Usage)
		if !ok || visited[sup] || !connectorLike(sup) || len(m.ownedEnds(sup)) > 0 {
			continue
		}
		count += ownedRelatedFeatureCount(usage) + m.clauseRelatedFeatureCount(sup, visited)
	}
	return count
}

// ownedRelatedFeatureCount counts the features the clauses of usage attach its
// ends to: `connect a to b`, `from a to b`, `bind a = b`.
func ownedRelatedFeatureCount(usage *ast.Usage) int {
	count := 0
	for _, end := range usage.ConnectorEnds {
		if end.AttachedTarget() != nil {
			count++
		}
	}
	// `succession then b` states only its target; its source is the member before it.
	if usage.Kind == ast.UsageSuccession && len(usage.ConnectorEnds) == 1 && count == 1 {
		count++
	}
	if usage.FlowEnds != nil {
		if usage.FlowEnds.From != nil {
			count++
		}
		if usage.FlowEnds.To != nil {
			count++
		}
	}
	return count
}

// endReferencesFeature reports whether an effective end references a feature, through
// its own reference clause or its owner's `connect`/binding clause when it has no symbol.
func endReferencesFeature(end connectorEnd) bool {
	if end.feature != nil {
		if end.feature.Recorded() {
			// A named clause end always names the feature it references.
			return end.feature.Kind == symbols.SymbolConnectorEnd ||
				len(end.feature.RecordedRelationships(ast.RelReferences)) > 0
		}
		if _, ok := symbols.ImpliedConnectorEndIndex(end.feature); ok {
			// A flow's or a `then` succession's end is minted only once its clause attaches it to a feature.
			return true
		}
		switch d := end.feature.Decl.(type) {
		case *ast.Usage:
			return referencesFeature(d.Relationships)
		case *ast.ConnectorEnd:
			return d.AttachedTarget() != nil
		default:
			// A message's end is declared by the node naming the event it relates.
			return d != nil && MessageEndReference(end.feature) != nil
		}
	}
	if end.owner.Recorded() {
		// A clause end without a symbol of its own is attached to a feature.
		return end.index < len(end.owner.Facts.Ends)
	}
	usage, ok := end.owner.Decl.(*ast.Usage)
	return ok && clauseEndTarget(usage, end.index) != nil
}

// clauseEndNode returns the connector end the clause states at position i:
// `connect a to b`, `first a then b`, `bind a = b`.
func clauseEndNode(usage *ast.Usage, i int) ast.Node {
	if usage == nil || i < 0 || i >= len(usage.ConnectorEnds) || usage.ConnectorEnds[i] == nil {
		return nil
	}
	return usage.ConnectorEnds[i]
}

// clauseEndTarget returns the feature the clause end at position i attaches to.
func clauseEndTarget(usage *ast.Usage, i int) ast.Node {
	if end, ok := clauseEndNode(usage, i).(*ast.ConnectorEnd); ok {
		return end.AttachedTarget()
	}
	return nil
}

// referencesFeature reports whether rels carry a reference-subsetting clause.
func referencesFeature(rels []*ast.Relationship) bool {
	for _, rel := range rels {
		if rel != nil && rel.Kind == ast.RelReferences && rel.Target != nil {
			return true
		}
	}
	return false
}

// IsConnectorUsage reports whether sym declares a connector usage that joins
// features it names — a `connection`/`interface`/`allocation`/`connector` usage
// with a `connect … to …` clause. Such a usage is materialized from the
// features its ends attach to, unlike a usage that only holds objects of its
// own.
func (m *Model) IsConnectorUsage(sym *symbols.Symbol) bool {
	if sym == nil || !m.isConnectorLike(sym) {
		return false
	}
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok {
		return false
	}
	switch usage.Kind {
	case ast.UsageConnection, ast.UsageInterface, ast.UsageAllocation, ast.UsageConnector:
		return len(usage.ConnectorEnds) > 0 || len(bodyEndInputs(usage)) > 0
	}
	return false
}

// clauseEndInputs are the ends a connector usage's `connect` clause writes, in order.
func clauseEndInputs(usage *ast.Usage) []connectorEndInput {
	ends := make([]connectorEndInput, 0, len(usage.ConnectorEnds))
	for _, end := range usage.ConnectorEnds {
		if end != nil {
			ends = append(ends, connectorEndInput{attachment: end.AttachedTarget(), selection: end.AttachedSelection(), end: end})
		}
	}
	return ends
}

// bodyEndInputs are the attached `end` features a connector usage's body declares (`end #cause
// :> causes ::> a;`, SysML v2 §7.13.2); nil when any end attaches to nothing: no connector object.
func bodyEndInputs(usage *ast.Usage) []connectorEndInput {
	var ends []connectorEndInput
	for _, member := range usage.Members {
		end, ok := unwrapUsage(member)
		if !ok || !end.IsEnd {
			continue
		}
		rel := end.ReferenceSubsetting()
		if rel == nil {
			return nil
		}
		feature, _ := ast.EndSelection(rel.Target)
		ends = append(ends, connectorEndInput{attachment: feature, selection: rel.Target, end: end})
	}
	return ends
}

// connectorUsageEndInputs are the ends a connector usage attaches: its `connect` clause's, else
// the attached ends of its body.
func connectorUsageEndInputs(usage *ast.Usage) []connectorEndInput {
	if len(usage.ConnectorEnds) > 0 {
		return clauseEndInputs(usage)
	}
	return bodyEndInputs(usage)
}

// IsConnectorObjectUsage reports whether sym is materialized as a connector
// object from the features its ends name.
func (m *Model) IsConnectorObjectUsage(sym *symbols.Symbol) bool {
	if m.IsConnectorUsage(sym) {
		return true
	}
	if sym == nil || !m.isConnectorLike(sym) {
		return false
	}
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok {
		return false
	}
	switch usage.Kind {
	case ast.UsageBinding:
		return len(usage.ConnectorEnds) == 2
	case ast.UsageFlow:
		return usage.Keyword != "message" && usage.FlowEnds != nil &&
			usage.FlowEnds.From != nil && usage.FlowEnds.To != nil
	}
	return m.inheritedConnectorUsage(sym) != nil
}

// ConnectorEndsOrigin is the usage declaring the ends a connector object of sym attaches: sym, or
// the connector usage it redefines when it declares no end of its own; nil for any other usage.
func (m *Model) ConnectorEndsOrigin(sym *symbols.Symbol) *symbols.Symbol {
	if origin := m.inheritedConnectorUsage(sym); origin != nil {
		return origin
	}
	if m.IsConnectorObjectUsage(sym) {
		return sym
	}
	return nil
}

// inheritedConnectorUsage is the nearest connector usage an end-less connector usage redefines,
// whose ends it inherits (KerML 1.0 §7.3.2.4, §7.4.6); nil when sym declares ends or redefines none.
func (m *Model) inheritedConnectorUsage(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil || !declaresNoConnectorEnd(sym) {
		return nil
	}
	seen := map[*symbols.Symbol]bool{sym: true}
	for queue := []*symbols.Symbol{sym}; len(queue) > 0; queue = queue[1:] {
		for _, redefined := range m.RedefinedFeatures(queue[0]) {
			if redefined == nil || seen[redefined] {
				continue
			}
			seen[redefined] = true
			if m.IsConnectorUsage(redefined) {
				return redefined
			}
			if declaresNoConnectorEnd(redefined) {
				queue = append(queue, redefined)
			}
		}
	}
	return nil
}

// declaresNoConnectorEnd reports whether sym is a connector usage with neither a `connect`
// clause nor an `end` in its body, so the ends it has are the ones it inherits.
func declaresNoConnectorEnd(sym *symbols.Symbol) bool {
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || len(usage.ConnectorEnds) > 0 {
		return false
	}
	switch usage.Kind {
	case ast.UsageConnection, ast.UsageInterface, ast.UsageAllocation, ast.UsageConnector:
	default:
		return false
	}
	for _, member := range usage.Members {
		if end, ok := unwrapUsage(member); ok && end.IsEnd {
			return false
		}
	}
	return true
}

// ConnectorEndAttachment is one end of a connector usage as an object of that
// usage carries it: the name of the end feature the position occupies, and the
// node naming the feature the end attaches to. A connector end
// reference-subsets what it attaches to (KerML 1.0 §7.4.6, SysML v2 §7.13.2),
// so an object of the connector holds that very feature at the end rather than
// an object of the end's declared type.
type ConnectorEndAttachment struct {
	// Name is the effective name of the end feature this position occupies: the
	// name the end declares for itself, else the name of the end it implicitly
	// redefines in the connector it specializes, else the name a binary
	// connector's ends have in the library. It is empty when none of those
	// answers a name — an end of an untyped connector with an arity other than
	// two, whose ends are the participants of a link and are unnamed.
	Name string
	// Named tells an end named by the empty unrestricted name from an unnamed one.
	Named bool
	// Attachment is the expression naming the connected feature (`a.p`).
	Attachment ast.Node
	// Index is the expression an indexed end selects one element of Attachment's
	// value with (`a.p#(1)`, an OpenSysML extension), nil for an end attaching the
	// whole feature; Selection is then the whole `a.p#(1)` an evaluation reads.
	Index, Selection ast.Node
	// End is the syntax of the end itself, which carries its source location: the
	// `connect` clause's end, or the body's `end` usage.
	End ast.Node
	// EndFeature is the end feature Name comes from, when a declaration in the
	// model declares it: the end's own symbol, or the end it redefines. It is nil
	// for a name taken from the library, whose declarations are indexed without
	// bodies.
	EndFeature *symbols.Symbol
	// Declared is the end's own declaration, named or not, when the model
	// registers one: what it subsets and redefines is declared there.
	Declared *symbols.Symbol
}

// binaryConnectorEndNames are the ends of every binary connector: a connector
// usage with two ends specializes `Connections::BinaryConnection` (SysML v2
// §8.3.13), whose `source` and `target` redefine those of `Links::BinaryLink`,
// and each of the usage's ends implicitly redefines the one at its position. A
// binary `interface`, `allocation` or `flow` reaches the same pair through
// `BinaryInterface`, `Allocation` and `Flow`, which redefine them again.
// An indexed base retains these two effective ends even without its body.
var binaryConnectorEndNames = [2]string{"source", "target"}

const binaryConnectorBaseFQN = "Links::BinaryLink"

// BinaryConnectorBaseFQN is the library base every binary association and
// connector conforms to.
const BinaryConnectorBaseFQN = binaryConnectorBaseFQN

// IsBinaryConnector reports whether sym conforms to the library's binary-link
// base, including through cached/index-only specialization edges.
func (m *Model) IsBinaryConnector(sym *symbols.Symbol) bool {
	return m != nil && m.conformsByName(sym, binaryConnectorBaseFQN)
}

// ConnectorEndAttachments returns the ends of the connector usage sym in declaration order: those
// of its `connect` clause, else the attached `end`s of its body; nothing for a non-connector usage.
func (m *Model) ConnectorEndAttachments(sym *symbols.Symbol) []ConnectorEndAttachment {
	if !m.IsConnectorUsage(sym) {
		return nil
	}
	return m.connectorEndAttachments(sym, connectorUsageEndInputs(sym.Decl.(*ast.Usage)))
}

// ConnectorObjectEnds returns the ends of any connector object usage in
// declaration order: a connect clause, a binding, or a flow's from/to ends.
func (m *Model) ConnectorObjectEnds(sym *symbols.Symbol) []ConnectorEndAttachment {
	sym = m.ConnectorEndsOrigin(sym)
	if sym == nil {
		return nil
	}
	usage := sym.Decl.(*ast.Usage)
	var ends []connectorEndInput
	switch {
	case m.IsConnectorUsage(sym):
		ends = connectorUsageEndInputs(usage)
	case usage.Kind == ast.UsageBinding:
		ends = clauseEndInputs(usage)
	case usage.Kind == ast.UsageFlow:
		ends = []connectorEndInput{
			{attachment: ast.EndTarget(usage.FlowEnds.From), selection: usage.FlowEnds.From},
			{attachment: ast.EndTarget(usage.FlowEnds.To), selection: usage.FlowEnds.To},
		}
	}
	return m.connectorEndAttachments(sym, ends)
}

// ConnectorEndPath is where one end of a connector usage attaches: the end's
// effective name, and the features its attachment names in order — the parts
// a chain `a.b.p` walks and the feature it ends on. Features is empty where
// the attachment resolves to nothing.
type ConnectorEndPath struct {
	Name     string
	Features []*symbols.Symbol
}

// ConnectorEndPaths resolves each end of a connector object usage (a connect,
// binding or flow) prefix by prefix, in end order.
func (m *Model) ConnectorEndPaths(sym *symbols.Symbol) []ConnectorEndPath {
	ends := m.ConnectorObjectEnds(sym)
	paths := make([]ConnectorEndPath, len(ends))
	if origin := m.ConnectorEndsOrigin(sym); origin != nil {
		sym = origin
	}
	for i, end := range ends {
		paths[i] = ConnectorEndPath{Name: end.Name, Features: m.attachmentPath(sym.OwnerScope, end.Attachment)}
	}
	return paths
}

// ConnectorEndFeaturePaths is the features each end of the connector object
// usage sym names, outermost first, in end order: resolved from its
// declaration, or read from its record. An end that resolves to nothing has
// a nil path.
func (m *Model) ConnectorEndFeaturePaths(sym *symbols.Symbol) [][]*symbols.Symbol {
	if sym == nil {
		return nil
	}
	if sym.Recorded() {
		out := make([][]*symbols.Symbol, len(sym.Facts.EndPaths))
		for i, path := range sym.Facts.EndPaths {
			if resolved := m.recordedSequence(path); len(resolved) == len(path) {
				out[i] = resolved
			}
		}
		return out
	}
	paths := m.reflectiveConnectorEndPaths(sym)
	out := make([][]*symbols.Symbol, len(paths))
	for i, path := range paths {
		out[i] = path.Features
	}
	return out
}

// attachmentPath resolves an end attachment and each of its chain prefixes,
// outermost first; nil where any prefix resolves to nothing.
func (m *Model) attachmentPath(scope *symbols.Scope, node ast.Node) []*symbols.Symbol {
	if m == nil || m.resolver == nil || node == nil {
		return nil
	}
	return chainPath(node, func(prefix ast.Node) (*symbols.Symbol, bool) {
		return m.resolver.ResolveTarget(scope, prefix)
	})
}

// chainPath resolves each prefix of a feature chain with resolve, outermost
// first; nil as soon as one resolves to nothing.
func chainPath(node ast.Node, resolve func(ast.Node) (*symbols.Symbol, bool)) []*symbols.Symbol {
	prefixes := chainPrefixes(node)
	path := chainPrefix(node, resolve)
	if len(path) != len(prefixes) {
		return nil
	}
	return path
}

// chainPrefix resolves the prefixes of a feature chain with resolve, outermost
// first, stopping at the first that resolves to nothing.
func chainPrefix(node ast.Node, resolve func(ast.Node) (*symbols.Symbol, bool)) []*symbols.Symbol {
	prefixes := chainPrefixes(node)
	path := make([]*symbols.Symbol, 0, len(prefixes))
	for i := len(prefixes) - 1; i >= 0; i-- {
		target, ok := resolve(prefixes[i])
		if !ok || target == nil {
			break
		}
		path = append(path, target)
	}
	return path
}

// chainPrefixes are the prefixes of a feature chain, innermost (the whole chain) first.
func chainPrefixes(node ast.Node) []ast.Node {
	var prefixes []ast.Node
	for n := node; n != nil; {
		prefixes = append(prefixes, n)
		chain, ok := n.(*ast.FeatureChainExpr)
		if !ok {
			break
		}
		n = chain.Operand
	}
	return prefixes
}

type connectorEndInput struct {
	attachment ast.Node
	// selection is the end's target as written, attachment with its index when
	// the end is indexed.
	selection ast.Node
	end       ast.Node
}

func (m *Model) connectorEndAttachments(sym *symbols.Symbol, ends []connectorEndInput) []ConnectorEndAttachment {
	owned := m.ownedEnds(sym)
	out := make([]ConnectorEndAttachment, 0, len(ends))
	for i, end := range ends {
		att := ConnectorEndAttachment{Attachment: end.attachment, End: end.end}
		if _, index := ast.EndSelection(end.selection); index != nil {
			att.Index, att.Selection = index, end.selection
		}
		general := m.generalEndAt(sym, i)
		if i < len(owned) {
			att.Declared = owned[i]
		}
		switch {
		// An end named by its own declaration names the attachment; one that
		// only names what it attaches to takes the name of the end it redefines.
		case i < len(owned) && owned[i] != nil && owned[i].Named():
			att.Name, att.Named, att.EndFeature = symbols.LastSegment(owned[i].Name), true, owned[i]
		case general != nil:
			att.EndFeature = general
			if name, named := m.EffectiveNamed(general); named {
				att.Name, att.Named = symbols.LastSegment(name), true
			} else if len(ends) == 2 {
				att.Name, att.Named = binaryConnectorEndNames[i], true
			}
		case len(ends) == 2:
			att.Name, att.Named = binaryConnectorEndNames[i], true
		}
		out = append(out, att)
	}
	return out
}

// FlowEndAttachment is one declared from/to target of a flow usage: the feature
// it names, and the index selecting one element of it when the end is indexed.
type FlowEndAttachment struct {
	Attachment ast.Node
	Index      ast.Node
}

// FlowEndAttachments returns the declared from/to targets of a flow usage.
func (m *Model) FlowEndAttachments(sym *symbols.Symbol) []FlowEndAttachment {
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || usage.Kind != ast.UsageFlow || usage.Keyword == "message" || usage.FlowEnds == nil {
		return nil
	}
	out := make([]FlowEndAttachment, 0, 2)
	for _, target := range []ast.Node{usage.FlowEnds.From, usage.FlowEnds.To} {
		if target == nil {
			continue
		}
		feature, index := ast.EndSelection(target)
		out = append(out, FlowEndAttachment{Attachment: feature, Index: index})
	}
	return out
}

// DeclaredSuccessionEndName names the end at i of a declared succession: the end of its
// declared connection type it redefines, else the end of Occurrences::happensBeforeLinks.
func (m *Model) DeclaredSuccessionEndName(sym *symbols.Symbol, i int) string {
	if general := m.generalEndAt(sym, i); general != nil {
		if name := m.EffectiveNameOf(general); name != "" {
			return symbols.LastSegment(name)
		}
	}
	return m.ImpliedEndName(ast.UsageSuccession, i)
}

// ImpliedEndName names the end at i of a connector the notation mints with no
// declaration of its own: the end its kind's base declares there, else the binary name.
func (m *Model) ImpliedEndName(kind ast.UsageKind, i int) string {
	if end := m.impliedEnd(kind, i); end != nil {
		return symbols.LastSegment(end.Name)
	}
	if i >= 0 && i < len(binaryConnectorEndNames) {
		return binaryConnectorEndNames[i]
	}
	return ""
}

// impliedEnd is the end at i of the base a connector of kind implicitly specializes, nil when it has none.
func (m *Model) impliedEnd(kind ast.UsageKind, i int) *symbols.Symbol {
	if fqn, ok := implicitUsageBases[kind]; ok && m.resolver != nil && m.resolver.Index() != nil {
		for _, base := range m.resolver.Index().LookupLibrary(fqn) {
			if ends := m.endsOf(base); i < len(ends) && ends[i] != nil && ends[i].Named() {
				return ends[i]
			}
		}
	}
	return nil
}

// generalEndAt returns the end at position i of the first general sym specializes that has one
// there — a connector, or a feature such as Links::selfLinks declaring ends — which sym's end redefines.
func (m *Model) generalEndAt(sym *symbols.Symbol, i int) *symbols.Symbol {
	for _, sup := range m.DirectSupertypes(sym) {
		if ends := m.endsOf(sup); i < len(ends) && ends[i] != nil {
			return ends[i]
		}
	}
	return nil
}

const linkParticipantFQN = "Links::Link::participant"

// implicitEndParticipant is Links::Link::participant for an end feature of an
// association or connector no end redefinition places (KerML 1.1 §8.4 checkFeatureEndSpecialization).
func (m *Model) implicitEndParticipant(sym *symbols.Symbol, redefinesEnd bool) *symbols.Symbol {
	if redefinesEnd || !declaresEnd(sym) || sym.OwnerScope == nil {
		return nil
	}
	owner := sym.OwnerScope.Owner()
	if owner == nil || !m.IsAssociationOrConnector(owner) && !m.isConnectorLike(owner) {
		return nil
	}
	return m.libraryElementByFQN(linkParticipantFQN)
}

func declaresRedefinition(sym *symbols.Symbol) bool {
	for _, rel := range RelationshipsOf(sym) {
		if rel != nil && rel.Kind == ast.RelRedefines {
			return true
		}
	}
	return false
}
