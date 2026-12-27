package view

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A GeneralView is "a graph of nodes and edges" that its element filters
// specialize (StandardViewDefinitions::GeneralView). A view specializing it
// whose every filter condition classifies by SysML or KerML metaclasses, alone
// or joined by `or`, is drawn as the graph those metaclasses select: any
// requirement metaclass selects the requirement graph, else any package
// metaclass the package graph, else any definition or usage metaclass the
// definition graph. Relationship metaclasses select nothing on their own. Any
// other filter, and no filter at all, leaves the containment tree.

// generalViewName is the standard view definition the graphs specialize.
const generalViewName = viewDefinitionsPackage + "GeneralView"

// The metaclass names each specialization is selected by, matched against a
// filter's metaclass and every metaclass it specializes.
var (
	requirementMetaclasses  = []string{"RequirementDefinition", "RequirementUsage"}
	packageMetaclasses      = []string{"Package"}
	caseMetaclasses         = []string{"CaseDefinition", "CaseUsage"}
	relationshipMetaclasses = []string{"Relationship"}
	definitionMetaclasses   = []string{"Definition", "Usage"}
)

// generalSpecialization reports the graph a GeneralView's filters select and
// the filter text that selects it; false leaves the view a tree.
func (r *Renderer) generalSpecialization(view *symbols.Symbol) (Kind, string, bool) {
	selected, text, ok := r.generalSelection(view)
	if !ok {
		return "", "", false
	}
	for _, kind := range []Kind{KindRequirement, KindPackage, KindCase, KindDefinition} {
		if selected[kind] {
			return kind, text, true
		}
	}
	return "", "", false
}

// generalSelection is every graph a GeneralView's filters select and the
// filter text selecting them; false when the filters are not such a selection.
func (r *Renderer) generalSelection(view *symbols.Symbol) (map[Kind]bool, string, bool) {
	if view == nil || !r.nearestStandardIsGeneral(view) {
		return nil, "", false
	}
	filters := r.viewFilters(view)
	if len(filters) == 0 {
		return nil, "", false
	}
	selected := map[Kind]bool{}
	texts := make([]string, 0, len(filters))
	for _, filter := range filters {
		predicate := r.model.CompileElementFilter(filter)
		text, ok := r.classifyFilter(predicate, selected)
		if !ok {
			return nil, "", false
		}
		texts = append(texts, text)
	}
	return selected, strings.Join(texts, "; "), true
}

// nearestStandardIsGeneral reports whether the standard view definition that
// decides view's kind is GeneralView itself, not a specialization of it.
func (r *Renderer) nearestStandardIsGeneral(view *symbols.Symbol) bool {
	for _, sym := range append([]*symbols.Symbol{view}, r.model.AllSupertypes(view)...) {
		fqn := r.fqn(sym)
		if _, ok := standardKind(standardViewDefinitions, viewDefinitionsPackage, fqn); ok {
			return fqn == generalViewName
		}
	}
	return false
}

// viewFilters are the conditions a view and the views it specializes state:
// each `filter` member and each filtered `expose`, in declaration order.
func (r *Renderer) viewFilters(view *symbols.Symbol) []symbols.ElementFilter {
	var out []symbols.ElementFilter
	for _, sym := range append([]*symbols.Symbol{view}, r.model.AllSupertypes(view)...) {
		if !semantics.IsView(sym) || sym.Scope == nil {
			continue
		}
		out = append(out, symbols.NamespaceFiltersIn(sym.Scope)...)
		for _, imp := range sym.Scope.Imports() {
			if imp.IsExpose && imp.FilterExpr != nil {
				out = append(out, symbols.ElementFilter{Expr: imp.FilterExpr, Scope: sym.Scope, Span: imp.FilterExpr.Span()})
			}
		}
	}
	return out
}

// classifyFilter records the graphs a compiled filter selects and spells it;
// false is a condition that is not a disjunction of metaclass classifications.
func (r *Renderer) classifyFilter(p *symbols.FilterPredicate, selected map[Kind]bool) (string, bool) {
	if p == nil {
		return "", false
	}
	switch p.Op {
	case symbols.FilterClassify, symbols.FilterMetaClassify:
		if p.Subject != nil {
			// A test of a named element says nothing about the candidates' metaclass.
			return "", false
		}
		kind, ok := r.metaclassGraph(p.TypeFQN)
		if !ok {
			return "", false
		}
		if kind != "" {
			selected[kind] = true
		}
		op := "@"
		if p.Op == symbols.FilterMetaClassify {
			op = "@@"
		}
		return op + symbols.LastSegment(p.TypeFQN), true
	case symbols.FilterOr:
		parts := make([]string, 0, len(p.Operands))
		for _, operand := range p.Operands {
			text, ok := r.classifyFilter(operand, selected)
			if !ok {
				return "", false
			}
			parts = append(parts, text)
		}
		return strings.Join(parts, " or "), true
	}
	return "", false
}

// metaclassGraph is the graph a SysML or KerML metaclass selects (a case
// metaclass the case diagram a CaseView draws), "" for a
// relationship metaclass, which selects none; false for any other type.
func (r *Renderer) metaclassGraph(fqn string) (Kind, bool) {
	if !strings.HasPrefix(fqn, "SysML::") && !strings.HasPrefix(fqn, "KerML::") {
		return "", false
	}
	idx := r.resolver.Index()
	if idx == nil {
		return "", false
	}
	metas := idx.LookupLibrary(fqn)
	if len(metas) == 0 {
		return "", false
	}
	names := map[string]bool{}
	for _, sym := range append([]*symbols.Symbol{metas[0]}, r.model.AllSupertypes(metas[0])...) {
		names[symbols.LastSegment(r.fqn(sym))] = true
	}
	has := func(set []string) bool { return slices.ContainsFunc(set, func(n string) bool { return names[n] }) }
	switch {
	case has(requirementMetaclasses):
		return KindRequirement, true
	case has(packageMetaclasses):
		return KindPackage, true
	case has(caseMetaclasses):
		return KindCase, true
	case has(relationshipMetaclasses):
		return "", true
	case has(definitionMetaclasses):
		return KindDefinition, true
	}
	return "", false
}

// generalGraph is one requirement, definition or package rendering being built.
type generalGraph struct {
	r     *Renderer
	view  *symbols.Symbol
	kind  Kind
	out   *Rendering
	ids   *nodeIDs
	nodes map[symbols.ElementKey]*Node
	order []*symbols.Symbol
	edges map[generalEdgeKey]bool
	// definitions marks a requirement graph whose filters select definitions and
	// usages too, which it then draws beside the requirements.
	definitions bool
	// exposed is what the view exposes when the graph overlays a rendering of
	// another kind, whose ends it draws only when exposed; nil for a general graph.
	exposed map[symbols.ElementKey]bool
}

type generalEdgeKey struct {
	from, to, label string
	kind            EdgeKind
	// origin tells apart the import edges distinct declarations draw.
	origin Origin
}

// renderGeneral draws the exposed elements the graph's kind admits as nodes,
// in exposure order, and the relationships between them as edges.
func (r *Renderer) renderGeneral(view *symbols.Symbol, exposed []*symbols.Symbol, out *Rendering) {
	g := &generalGraph{r: r, view: view, kind: out.Kind, out: out, ids: &nodeIDs{},
		nodes: map[symbols.ElementKey]*Node{}, edges: map[generalEdgeKey]bool{}}
	if g.kind == KindRequirement {
		selected, _, _ := r.generalSelection(view)
		g.definitions = selected[KindDefinition]
	}
	library, other := 0, 0
	viewInLibrary := view != nil && r.libraryDeclared(view)
	for _, sym := range exposed {
		switch {
		case !viewInLibrary && r.libraryDeclared(sym):
			library++
		case g.admits(sym):
			g.node(sym)
		default:
			other++
		}
	}
	exposedNodes := slices.Clone(g.order)
	var related []Edge
	if g.kind == KindRequirement {
		related = g.requirementRelationships()
		// Drawn before any edge, so an edge to a party does not depend on node order.
		for _, sym := range exposedNodes {
			g.requirementParties(sym)
		}
	}
	for _, sym := range exposedNodes {
		if g.kind == KindPackage {
			g.packageEdges(sym)
			continue
		}
		g.structuralEdges(sym)
	}
	// An element a relationship drew beside the exposed ones is owned no less.
	for _, sym := range g.order[len(exposedNodes):] {
		g.ownerEdge(sym, g.drawn(sym))
	}
	for _, edge := range related {
		g.add(edge)
	}
	for _, sym := range slices.Clone(g.order) {
		g.annotationNodes(sym)
	}
	if library > 0 {
		out.Notices = append(out.Notices, fmt.Sprintf("%d exposed standard library element(s) not drawn; a %s rendering draws the model's own elements", library, g.kind))
	}
	if other > 0 {
		out.Notices = append(out.Notices, fmt.Sprintf("%d exposed element(s) not drawn; a %s rendering draws %s", other, g.kind, generalDraws(g.kind)))
	}
	if r.verdicts != nil && g.kind != KindRequirement {
		out.Notices = append(out.Notices, fmt.Sprintf("verdicts are drawn on a requirement rendering, not on a %s rendering", g.kind))
	}
}

// generalDraws says what a graph of the kind draws as nodes.
func generalDraws(kind Kind) string {
	switch kind {
	case KindPackage:
		return "packages"
	case KindRequirement:
		return "requirements, and what relates to them"
	}
	return "definitions and usages"
}

// admits reports whether the graph draws sym as a node.
func (g *generalGraph) admits(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	switch g.kind {
	case KindPackage:
		return sym.Kind == symbols.SymbolPackage
	case KindRequirement:
		return (g.definitions || isRequirement(sym)) && generalNodeKind(g.r, sym)
	}
	return generalNodeKind(g.r, sym)
}

// generalNodeKind reports whether a requirement or definition graph draws sym
// as a node: a definition or usage that is no relationship, view or annotation.
func generalNodeKind(r *Renderer, sym *symbols.Symbol) bool {
	if !r.contentKind(sym) || semantics.IsView(sym) || generalRelationship(sym) {
		return false
	}
	switch sym.Decl.(type) {
	case *ast.Definition:
		return sym.Kind != symbols.SymbolMetadataDef
	case *ast.Usage:
		return sym.Kind != symbols.SymbolMetadataUsage
	case *ast.SubjectMember:
		return true
	case *ast.RequireMember, *ast.AssumeMember:
		// The constraint a `require constraint` or `assume constraint` member
		// declares; one naming a constraint instead is drawn as the edge to it.
		_, declares := ast.OwnedConstraintOf(sym.Decl)
		return declares && sym.Kind == symbols.SymbolConstraintUsage
	}
	return false
}

// generalRelationship reports whether sym is drawn as an edge rather than a
// node: a satisfy, a connector of any kind, a dependency.
func generalRelationship(sym *symbols.Symbol) bool {
	switch sym.Kind {
	case symbols.SymbolSatisfyRequirementUsage, symbols.SymbolConnectionUsage, symbols.SymbolBindingUsage,
		symbols.SymbolSuccessionUsage, symbols.SymbolFlowUsage, symbols.SymbolSuccessionFlowUsage, symbols.SymbolInterfaceUsage,
		symbols.SymbolAllocationUsage, symbols.SymbolDependency, symbols.SymbolConnectorEnd:
		return true
	}
	if usage, ok := sym.Decl.(*ast.Usage); ok {
		return usage.IsVerifiedRequirement()
	}
	return false
}

// node is the node drawing sym, made the first time it is asked for.
func (g *generalGraph) node(sym *symbols.Symbol) *Node {
	key := symbols.KeyOf(sym)
	if node, ok := g.nodes[key]; ok {
		return node
	}
	r := g.r
	node := &Node{ID: g.ids.take(), Kind: declKind(sym), Name: r.notationName(sym), NameSynthesized: r.model.NameSynthesized(sym),
		Type: r.headType(sym), Typings: r.headTypings(sym), Origin: symbolOrigin(sym),
		Geometry: r.geometryOf(g.view, sym, g.out), Style: r.styleOf(g.view, sym, g.out)}
	r.typeRole(node, sym)
	if g.kind == KindRequirement && isRequirement(sym) {
		node.Detail = r.requirementDetail(sym)
		g.overlayVerdicts(sym, node)
	}
	r.notesOf(g.view, sym, node.ID, g.out)
	g.nodes[key] = node
	g.order = append(g.order, sym)
	g.out.Roots = append(g.out.Roots, node)
	return node
}

// annotationNodes draws the annotation nodes of what sym declares in its body
// (§8.2.3.4) beside its node, each linked by a dashed annotation link to the
// drawn elements it annotates. A requirement node quotes the opening of its
// documentation as its detail; the documentation node carries the whole text.
func (g *generalGraph) annotationNodes(sym *symbols.Symbol) {
	owner := g.drawn(sym)
	if owner == nil {
		return
	}
	filters := g.r.walkFilters(g.view)
	for _, member := range g.r.annotatingMembers(sym) {
		if !g.r.admits(filters, member) {
			continue
		}
		node := g.r.annotationNode(g.ids, g.view, member, g.out)
		if node == nil {
			continue
		}
		g.out.Roots = append(g.out.Roots, node)
		for _, target := range g.r.annotatedElements(member) {
			to := g.drawn(target)
			if to == nil {
				continue
			}
			g.add(Edge{From: node.ID, To: to.ID, Kind: EdgeAnchor, Origin: symbolOrigin(member),
				Route: g.r.routeOf(g.view, member, g.out), Style: g.r.styleOf(g.view, member, g.out)})
		}
	}
}

// drawn is the node already drawing sym, nil when there is none.
func (g *generalGraph) drawn(sym *symbols.Symbol) *Node {
	if sym == nil {
		return nil
	}
	return g.nodes[symbols.KeyOf(sym)]
}

// add records an edge once: an import edge once per import declaration.
func (g *generalGraph) add(edge Edge) {
	g.addKeyed(edge, edge.Kind == EdgeImport || g.exposed != nil)
}

// addKeyed records an edge once, or once per declaration when distinct: what
// tells apart two edges that read the same.
func (g *generalGraph) addKeyed(edge Edge, distinct bool) {
	key := generalEdgeKey{from: edge.From, to: edge.To, label: edge.text(), kind: edge.Kind}
	// Distinct declarations draw distinct import edges, and distinct exposed
	// relationships distinct edges, each with its own route.
	if distinct {
		key.origin = edge.Origin
	}
	if g.edges[key] {
		return
	}
	g.edges[key] = true
	g.out.Edges = append(g.out.Edges, edge)
}

// isRequirement reports whether sym is a requirement definition or usage, a
// concern included.
func isRequirement(sym *symbols.Symbol) bool {
	switch sym.Kind {
	case symbols.SymbolRequirementDef, symbols.SymbolRequirementUsage, symbols.SymbolConcernDef, symbols.SymbolConcernUsage:
		return true
	}
	return false
}

// requirementExcerptRunes bounds the documentation a requirement node quotes.
const requirementExcerptRunes = 60

// requirementDetail is what a requirement node says besides its name: its id,
// the short name, and the start of its documentation.
func (r *Renderer) requirementDetail(sym *symbols.Symbol) string {
	var parts []string
	if sym.ShortName != "" {
		parts = append(parts, "id "+sym.ShortName)
	}
	if docs := r.documentation(sym); len(docs) > 0 {
		parts = append(parts, "“"+excerpt(docs[0], requirementExcerptRunes)+"”")
	}
	return strings.Join(parts, ", ")
}

// excerpt is text on one line, cut at a word to at most limit runes, with an
// ellipsis when cut.
func excerpt(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	cut := string(runes[:limit])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.") + "..."
}

// resolveEnd resolves a relationship end written in scope, through an alias.
func (r *Renderer) resolveEnd(scope *symbols.Scope, target ast.Node) (*symbols.Symbol, bool) {
	if target == nil {
		return nil, false
	}
	sym, ok := r.resolver.ResolveTarget(scope, target)
	if !ok || sym == nil {
		return nil, false
	}
	if alias, ok := r.resolver.ResolveAliasTarget(sym); ok && alias != nil {
		sym = alias
	}
	return sym, true
}

// generalizationTarget is the element a specialization, subsetting,
// redefinition or typing relationship of sym names: a redefinition is resolved
// among the inherited features, a subsetting that names a feature its owner
// inherits reaches that feature. False when the target does not resolve.
func (r *Renderer) generalizationTarget(sym *symbols.Symbol, rel *ast.Relationship) (*symbols.Symbol, bool) {
	var target *symbols.Symbol
	var resolved bool
	if rel.Kind == ast.RelRedefines {
		target, resolved = r.resolver.ResolveRedefinitionTarget(sym.OwnerScope, sym.Decl, rel.Target)
	} else {
		target, resolved = r.resolveEnd(sym.OwnerScope, rel.Target)
	}
	if !resolved || target == nil {
		return nil, false
	}
	if rel.Kind == ast.RelSubsets {
		if inherited := r.model.GeneralizationTargetOf(sym, rel); inherited != nil {
			target = inherited
		}
	}
	return target, true
}

// unresolved reports a relationship end that names nothing.
func (g *generalGraph) unresolved(relationship string, of *symbols.Symbol, target ast.Node) {
	g.out.Notices = append(g.out.Notices, fmt.Sprintf("the %s of %s names %s, which does not resolve; not drawn",
		relationship, g.r.relationshipOwnerName(of), qualifiedText(target)))
}

// relationshipOwnerName names a relationship by the element it is, or by the
// nearest named element owning an anonymous one.
func (r *Renderer) relationshipOwnerName(sym *symbols.Symbol) string {
	for s := sym; s != nil; {
		if s.Named() {
			return r.notationName(s)
		}
		if s.OwnerScope == nil {
			break
		}
		s = s.OwnerScope.Owner()
	}
	return "the model"
}

// structuralEdges draws what a definition or usage node states of itself:
// its specializations and typings, and its membership in a drawn owner, a
// composition or reference from the owner with its multiplicity at its end.
func (g *generalGraph) structuralEdges(sym *symbols.Symbol) {
	from := g.drawn(sym)
	for _, rel := range semantics.RelationshipsOf(sym) {
		if rel == nil || rel.Target == nil {
			continue
		}
		kind, label, ok := structuralEdgeKind(rel.Kind)
		if !ok {
			continue
		}
		target, resolved := g.r.generalizationTarget(sym, rel)
		if !resolved {
			g.unresolved(rel.Kind.String()+" relationship", sym, rel.Target)
			continue
		}
		if to := g.drawn(target); to != nil && to != from {
			g.add(Edge{From: from.ID, To: to.ID, Kind: kind, Label: label, Origin: symbolOrigin(sym),
				ElementID: g.r.structuralID(sym, rel, kind, target)})
		}
	}
	g.featureEdges(sym, from)
	g.statedEdges(sym, from)
	g.ownerEdge(sym, from)
}

// ownerEdge draws the membership edge from sym's drawn owner to its node.
func (g *generalGraph) ownerEdge(sym *symbols.Symbol, from *Node) {
	if from == nil || sym.OwnerScope == nil || !ownedMember(sym) {
		return
	}
	if owner := g.drawn(sym.OwnerScope.Owner()); owner != nil && owner != from {
		edge := Edge{From: owner.ID, To: from.ID, ToLabel: g.r.usageMultiplicity(sym), Origin: symbolOrigin(sym)}
		g.r.memberEdge(sym, &edge)
		if role := g.requirementRole(sym.OwnerScope.Owner(), sym); role != "" {
			edge.Label = role
		}
		g.add(edge)
	}
}

// ownedMember reports whether sym's owner draws a membership edge to it: a
// usage, a require or assume member's constraint, or a nested definition.
func ownedMember(sym *symbols.Symbol) bool {
	switch sym.Decl.(type) {
	case *ast.Usage, *ast.SubjectMember, *ast.RequireMember, *ast.AssumeMember, *ast.Definition:
		return true
	}
	return false
}

// membershipEdge is the edge a drawn owner draws to a member it owns, with its
// label: the notation's require, assume, assert, frame, event and portion
// glyphs for the memberships that have one, else the composition (filled
// diamond) or reference (hollow diamond) of a feature membership.
func memberRelationship(member *symbols.Symbol) (EdgeKind, string, bool) {
	switch decl := member.Decl.(type) {
	case *ast.RequireMember:
		return EdgeRequire, EdgeRequire.String(), true
	case *ast.AssumeMember:
		return EdgeAssume, EdgeAssume.String(), true
	case *ast.Usage:
		switch {
		case decl.PrefixKeyword == "assert":
			return EdgeAssert, EdgeAssert.String(), true
		case decl.Kind == ast.UsageFramedConcern:
			return EdgeFrame, EdgeFrame.String(), true
		case decl.IsEvent:
			return EdgeEvent, EdgeEvent.String(), true
		case decl.Portion != ast.PortionNone:
			return EdgePortion, "", true
		}
	}
	return 0, "", false
}

// statedEdges draws what a member of sym states of another drawn element by
// naming it rather than declaring it: `require r1;`, `assume c;`, `assert c;`
// and `frame concern;`, from sym to the named element.
func (g *generalGraph) statedEdges(sym *symbols.Symbol, from *Node) {
	if sym.Scope == nil {
		return
	}
	for _, member := range append(slices.Clone(sym.Scope.Members()), sym.Scope.AnonymousMembers()...) {
		kind, ref, ok := statedReference(member)
		if !ok {
			continue
		}
		target, resolved := g.r.resolveEnd(member.OwnerScope, ref)
		if !resolved {
			g.unresolved(kind.String()+" membership", sym, ref)
			continue
		}
		if to := g.drawn(target); to != nil && to != from {
			g.add(Edge{From: from.ID, To: to.ID, Kind: kind, Label: kind.String(), Origin: symbolOrigin(member)})
		}
	}
}

// statedReference is the element a require, assume, assert or frame member
// names rather than declares, and the edge the membership draws to it.
func statedReference(member *symbols.Symbol) (EdgeKind, ast.Node, bool) {
	switch decl := member.Decl.(type) {
	case *ast.RequireMember:
		ref := ast.ConstraintReferenceOf(decl)
		return EdgeRequire, ref, ref != nil
	case *ast.AssumeMember:
		ref := ast.ConstraintReferenceOf(decl)
		return EdgeAssume, ref, ref != nil
	case *ast.Usage:
		rel := decl.ReferenceSubsetting()
		if rel == nil || rel.Target == nil {
			return 0, nil, false
		}
		switch {
		case decl.PrefixKeyword == "assert":
			return EdgeAssert, rel.Target, true
		case decl.Kind == ast.UsageFramedConcern:
			return EdgeFrame, rel.Target, true
		}
	}
	return 0, nil, false
}

// structuralEdgeKind is the edge a declared relationship draws, and its label.
// featureEdges draws each feature of sym that is not itself drawn as an edge
// from sym to the drawn types of the feature, named by the feature: the
// association a block diagram draws for a part property.
func (g *generalGraph) featureEdges(sym *symbols.Symbol, from *Node) {
	if sym.Scope == nil {
		return
	}
	// AllMembers keeps declaration order across named and unnamed features.
	for _, member := range sym.Scope.AllMembers() {
		if !featureDecl(member) || g.drawn(member) != nil || !generalNodeKind(g.r, member) {
			continue
		}
		kind := g.r.membershipKind(member)
		role := g.requirementRole(sym, member)
		for _, typ := range g.roleTypes(member, role) {
			if to := g.drawn(typ); to != nil {
				edge := Edge{From: from.ID, To: to.ID, Kind: kind, Label: role, ToLabel: symbols.LastSegment(g.r.fqn(member)), Origin: symbolOrigin(member),
					ElementID: g.r.elementID(member)}
				// Unnamed features of one type read the same and are still one edge each.
				g.addKeyed(edge, member.Name == "" || edge.Kind == EdgeImport || g.exposed != nil)
			}
		}
	}
}

// requirementRole names the edge a requirement graph draws to a requirement's
// subject, actor or stakeholder; "" for any other feature or graph.
func (g *generalGraph) requirementRole(owner, member *symbols.Symbol) string {
	if g.kind != KindRequirement || !isRequirement(owner) {
		return ""
	}
	switch decl := member.Decl.(type) {
	case *ast.SubjectMember:
		return "«subject»"
	case *ast.Usage:
		switch decl.Kind {
		case ast.UsageActor:
			return "«actor»"
		case ast.UsageStakeholder:
			return "«stakeholder»"
		}
	}
	return ""
}

// roleTypes is what the edge of a feature goes to: its declared types, and for
// a role declared without one the types of the features it redefines or subsets.
func (g *generalGraph) roleTypes(member *symbols.Symbol, role string) []*symbols.Symbol {
	types := g.r.drawnTypes(member)
	if len(types) > 0 || role == "" || g.drawn(member) != nil {
		return types
	}
	for _, typ := range g.r.model.DeclaredFeatureTypes(member) {
		if original := semantics.OriginalPortDefinitionOf(typ); original != nil {
			typ = original
		}
		types = append(types, typ)
	}
	return types
}

// requirementParties draws, beside a requirement, the model's own types of its
// subject, actors and stakeholders.
func (g *generalGraph) requirementParties(sym *symbols.Symbol) {
	if sym.Scope == nil {
		return
	}
	for _, member := range sym.Scope.AllMembers() {
		role := g.requirementRole(sym, member)
		if role == "" {
			continue
		}
		for _, typ := range g.roleTypes(member, role) {
			if g.drawn(typ) == nil && !g.r.libraryDeclared(typ) && generalNodeKind(g.r, typ) {
				g.node(typ)
			}
		}
	}
}

// featureDecl reports whether member is declared as a feature of its owner: a
// usage, or the subject parameter of a requirement or case.
func featureDecl(member *symbols.Symbol) bool {
	switch member.Decl.(type) {
	case *ast.Usage, *ast.SubjectMember:
		return true
	}
	return false
}

func structuralEdgeKind(kind ast.RelationshipKind) (EdgeKind, string, bool) {
	switch kind {
	case ast.RelSpecializes:
		return EdgeSpecialization, "", true
	case ast.RelSubsets:
		return EdgeSubsetting, "", true
	case ast.RelRedefines:
		return EdgeRedefinition, "", true
	case ast.RelReferences:
		return EdgeReferenceSubsetting, "references", true
	case ast.RelTyping:
		return EdgeTyping, "", true
	}
	return 0, "", false
}

// packageEdges draws a package's containment by a drawn package and its
// imports of drawn packages, or of members of them.
func (g *generalGraph) packageEdges(pkg *symbols.Symbol) {
	node := g.drawn(pkg)
	if pkg.OwnerScope != nil {
		if owner := g.drawn(pkg.OwnerScope.Owner()); owner != nil && owner != node {
			g.add(Edge{From: owner.ID, To: node.ID, Kind: EdgeContainment, Origin: symbolOrigin(pkg)})
		}
	}
	if pkg.Scope == nil {
		return
	}
	g.aliasEdges(pkg, node)
	g.importEdges(pkg, node)
}

// aliasEdges draws the package's aliases of drawn elements as unowned memberships.
func (g *generalGraph) aliasEdges(pkg *symbols.Symbol, node *Node) {
	for _, member := range pkg.Scope.Members() {
		if member.Kind != symbols.SymbolAlias {
			continue
		}
		target, ok := g.r.resolver.ResolveAliasTarget(member)
		if !ok || target == nil {
			if alias, isAlias := member.Decl.(*ast.Alias); isAlias && alias.For != nil {
				g.unresolved("alias", pkg, alias.For)
			}
			continue
		}
		if to := g.drawn(target); to != nil && to != node {
			g.add(Edge{From: node.ID, To: to.ID, Kind: EdgeUnownedMembership, ToLabel: member.Name, Origin: symbolOrigin(member)})
		}
	}
}

// importEdges draws the package's imports of drawn packages, or of members of them.
func (g *generalGraph) importEdges(pkg *symbols.Symbol, node *Node) {
	for _, imp := range pkg.Scope.Imports() {
		if imp == nil || imp.IsExpose || imp.Imported == nil {
			continue
		}
		target, ok := g.r.resolver.ImportTarget(pkg.Scope, imp)
		if !ok || target == nil {
			g.unresolved("import", pkg, imp.Imported)
			continue
		}
		label := importLabel(imp)
		to := g.drawn(target)
		if to == nil && target.OwnerScope != nil && imp.Kind == ast.ImportMembership {
			if to = g.drawn(target.OwnerScope.Owner()); to != nil {
				label += " ::" + target.Name
			}
		}
		if to != nil && to != node {
			g.add(Edge{From: node.ID, To: to.ID, Kind: EdgeImport, Label: label, Origin: nodeOrigin(pkg.DocName, imp),
				ElementID: g.r.importID(pkg, imp)})
		}
	}
}

// importLabel is an import edge's text as §8.2.3 writes it: `«import»`, `*`
// after it for a namespace import, `**` for a recursive one.
func importLabel(imp *ast.Import) string {
	label := "«import»"
	if imp.Visibility == ast.VisibilityPrivate {
		label = "«private import»"
	}
	return label + importSuffix(imp)
}

// exposeLabel is an expose edge's label, suffixed as an import's is.
func exposeLabel(imp *ast.Import) string {
	return "«expose»" + importSuffix(imp)
}

// importSuffix is what an import or expose brings in beyond the named element.
func importSuffix(imp *ast.Import) string {
	switch {
	case imp.IsRecursive:
		return "**"
	case imp.Kind == ast.ImportNamespace:
		return "*"
	}
	return ""
}

// requirementRelationships finds, in declaration order across the model's own
// documents, the satisfy, verify, derive, refine and allocate relationships
// with an end the rendering draws, drawing the other end beside it.
func (g *generalGraph) requirementRelationships() []Edge {
	var out []Edge
	for _, sym := range g.r.modelElements() {
		switch {
		case sym.Kind == symbols.SymbolSatisfyRequirementUsage:
			out = append(out, g.satisfyEdges(sym)...)
		case sym.Kind == symbols.SymbolVerificationCaseDef || sym.Kind == symbols.SymbolVerificationCaseUsage:
			out = append(out, g.verifyEdges(sym)...)
		case sym.Kind == symbols.SymbolAllocationUsage:
			out = append(out, g.allocateEdges(sym)...)
		case sym.Kind == symbols.SymbolConnectionUsage && g.r.annotatedBy(sym, derivationMetadata):
			out = append(out, g.deriveEdges(sym)...)
		case sym.Kind == symbols.SymbolDependency && g.r.annotatedBy(sym, refinementMetadata):
			out = append(out, g.refineEdges(sym)...)
		}
	}
	return out
}

// The library metadata that marks a derivation connection and its ends
// (RequirementDerivation) and a refinement dependency (ModelingMetadata).
const (
	derivationMetadata = "RequirementDerivation::DerivationMetadata"
	originalMetadata   = "RequirementDerivation::OriginalRequirementMetadata"
	derivedMetadata    = "RequirementDerivation::DerivedRequirementMetadata"
	refinementMetadata = "ModelingMetadata::Refinement"
)

// annotatedBy reports whether metadata of the named library type annotates sym.
func (r *Renderer) annotatedBy(sym *symbols.Symbol, typeFQN string) bool {
	for _, md := range r.model.ElementMetadataOf(sym) {
		if r.fqn(md.Type) == typeFQN {
			return true
		}
	}
	return false
}

// modelElements are the elements the model's own documents declare, each
// document in index order and each body in declaration order.
func (r *Renderer) modelElements() []*symbols.Symbol {
	idx := r.resolver.Index()
	if idx == nil {
		return nil
	}
	var out []*symbols.Symbol
	seen := map[*symbols.Symbol]bool{}
	var walk func(scope *symbols.Scope)
	walk = func(scope *symbols.Scope) {
		if scope == nil {
			return
		}
		members := append(slices.Clone(scope.Members()), scope.AnonymousMembers()...)
		sort.SliceStable(members, func(i, j int) bool { return members[i].DeclSpan.Offset < members[j].DeclSpan.Offset })
		for _, member := range members {
			if seen[member] || member.OwnerScope != scope || member.Implied() {
				continue
			}
			seen[member] = true
			out = append(out, member)
			walk(member.Scope)
		}
	}
	for _, doc := range idx.Documents() {
		if !idx.IsLibraryDocument(doc) {
			walk(idx.DocumentRoot(doc))
		}
	}
	return out
}

// relate is the edge between two relationship ends when the rendering draws
// one of them, drawing the other beside it; a library element is not drawn.
// Overlaying another rendering, it draws an undrawn end only when exposed.
func (g *generalGraph) relate(from, to *symbols.Symbol, kind EdgeKind, origin *symbols.Symbol) (Edge, bool) {
	if g.exposed == nil && g.drawn(from) == nil && g.drawn(to) == nil {
		return Edge{}, false
	}
	for _, end := range []*symbols.Symbol{from, to} {
		if g.drawn(end) != nil {
			continue
		}
		if g.r.libraryDeclared(end) || g.exposed != nil && !g.exposed[symbols.KeyOf(end)] {
			return Edge{}, false
		}
	}
	return Edge{From: g.node(from).ID, To: g.node(to).ID, Kind: kind, Label: "«" + kind.String() + "»", Origin: symbolOrigin(origin)}, true
}

// resolvedEnds resolves both ends of a relationship, reporting an end that
// does not resolve when the other is drawn.
func (g *generalGraph) resolvedEnds(name string, rel *symbols.Symbol, scope *symbols.Scope, from, to ast.Node) (*symbols.Symbol, *symbols.Symbol, bool) {
	source, okFrom := g.r.resolveEnd(scope, from)
	target, okTo := g.r.resolveEnd(scope, to)
	switch {
	case okFrom && okTo:
		return source, target, true
	case okFrom && g.drawn(source) != nil && to != nil:
		g.unresolved(name, rel, to)
	case okTo && g.drawn(target) != nil && from != nil:
		g.unresolved(name, rel, from)
	}
	return nil, nil, false
}

// satisfyEdges draws `satisfy R by x`: from x, or from the element owning the
// satisfy when it names no subject, to R.
func (g *generalGraph) satisfyEdges(sym *symbols.Symbol) []Edge {
	ends, ok := semantics.SatisfyEndsOf(sym)
	if !ok {
		return nil
	}
	requirement := sym
	if !ends.DeclaresRequirement {
		if ends.Requirement == nil {
			return nil
		}
		resolved, ok := g.r.resolveEnd(sym.OwnerScope, ends.Requirement)
		if !ok {
			return nil
		}
		requirement = resolved
	} else {
		requirement = g.declaredRequirement(sym)
	}
	var satisfier *symbols.Symbol
	if ends.Satisfier != nil {
		resolved, ok := g.r.resolveEnd(sym.OwnerScope, ends.Satisfier)
		if !ok {
			if g.drawn(requirement) != nil {
				g.unresolved("satisfy", sym, ends.Satisfier)
			}
			return nil
		}
		satisfier = resolved
	} else if sym.OwnerScope != nil {
		satisfier = sym.OwnerScope.Owner()
	}
	if satisfier == nil {
		return nil
	}
	if edge, ok := g.relate(satisfier, requirement, EdgeSatisfy, sym); ok {
		return []Edge{edge}
	}
	return nil
}

// verifyEdges draws, from a verification case, an edge to each requirement
// the `verify` members of its objectives name.
func (g *generalGraph) verifyEdges(verification *symbols.Symbol) []Edge {
	var out []Edge
	for _, objective := range g.objectivesOf(verification) {
		for _, member := range append(slices.Clone(objective.Scope.Members()), objective.Scope.AnonymousMembers()...) {
			for _, requirement := range g.verified(verification, member) {
				if edge, ok := g.relate(verification, requirement, EdgeVerify, member); ok {
					out = append(out, edge)
				}
			}
		}
	}
	return out
}

// objectivesOf is the objectives a verification case runs, as the runtime
// places them: inherited ones first, each replaced by one redefining or renaming it.
func (g *generalGraph) objectivesOf(verification *symbols.Symbol) []*symbols.Symbol {
	m := g.r.model
	var out []*symbols.Symbol
	place := func(obj *symbols.Symbol) {
		for i, prev := range out {
			if prev == obj || slices.Contains(m.AllRedefinedFeatures(prev), obj) {
				return
			}
			name := m.EffectiveNameOf(obj)
			if slices.Contains(m.AllRedefinedFeatures(obj), prev) || name != "" && name == m.EffectiveNameOf(prev) {
				out[i] = obj
				return
			}
		}
		out = append(out, obj)
	}
	sources := m.MemberSources(verification)
	for i := len(sources) - 1; i >= 0; i-- {
		for _, obj := range ownObjectives(sources[i]) {
			place(obj)
		}
	}
	for _, obj := range ownObjectives(verification) {
		place(obj)
	}
	return out
}

// ownObjectives is the objectives sym declares in its own body.
func ownObjectives(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil || sym.Scope == nil {
		return nil
	}
	var out []*symbols.Symbol
	for _, member := range append(slices.Clone(sym.Scope.Members()), sym.Scope.AnonymousMembers()...) {
		if usage, ok := member.Decl.(*ast.Usage); ok && usage.Kind == ast.UsageObjective && member.Scope != nil {
			out = append(out, member)
		}
	}
	return out
}

// verified is the requirement a `verify` member names: the one it subsets, or
// the definition a declared requirement is typed by.
func (g *generalGraph) verified(verification, member *symbols.Symbol) []*symbols.Symbol {
	usage, ok := member.Decl.(*ast.Usage)
	if !ok || !usage.IsVerifiedRequirement() {
		return nil
	}
	if usage.DeclaresRequirement {
		return []*symbols.Symbol{g.declaredRequirement(member)}
	}
	rel := usage.ReferenceSubsetting()
	if rel == nil || rel.Target == nil {
		return nil
	}
	target, ok := g.r.resolveEnd(member.OwnerScope, rel.Target)
	if !ok {
		if g.drawn(verification) != nil {
			g.unresolved("verify", member, rel.Target)
		}
		return nil
	}
	return []*symbols.Symbol{target}
}

// allocateEdges draws a binary `allocate x to y` from x to y.
func (g *generalGraph) allocateEdges(sym *symbols.Symbol) []Edge {
	ends := g.r.model.ConnectorEndAttachments(sym)
	if len(ends) != 2 {
		return nil
	}
	source, target, ok := g.resolvedEnds("allocation", sym, sym.OwnerScope, ends[0].Attachment, ends[1].Attachment)
	if !ok {
		return nil
	}
	if edge, ok := g.relate(source, target, EdgeAllocate, sym); ok {
		return []Edge{edge}
	}
	return nil
}

// deriveEdges draws, for a #derivation connection, an edge from each #derive
// end's requirement to each #original end's.
func (g *generalGraph) deriveEdges(sym *symbols.Symbol) []Edge {
	if sym.Scope == nil {
		return nil
	}
	var originals, derived []*symbols.Symbol
	for _, end := range append(slices.Clone(sym.Scope.Members()), sym.Scope.AnonymousMembers()...) {
		usage, ok := end.Decl.(*ast.Usage)
		if !ok || !usage.IsEnd {
			continue
		}
		isOriginal, isDerived := g.r.annotatedBy(end, originalMetadata), g.r.annotatedBy(end, derivedMetadata)
		if !isOriginal && !isDerived {
			continue
		}
		target, ok := g.endTarget(sym, end, "derivation")
		if !ok {
			continue
		}
		if isOriginal {
			originals = append(originals, target)
		} else {
			derived = append(derived, target)
		}
	}
	var out []Edge
	for _, d := range derived {
		for _, o := range originals {
			if edge, ok := g.relate(d, o, EdgeDerive, sym); ok {
				out = append(out, edge)
			}
		}
	}
	return out
}

// declaredRequirement is the requirement a member declaring one stands for:
// the type it is declared with, else the requirement it subsets or redefines,
// else the member itself.
func (g *generalGraph) declaredRequirement(member *symbols.Symbol) *symbols.Symbol {
	if types := g.r.drawnTypes(member); len(types) > 0 {
		return types[0]
	}
	for _, rel := range semantics.RelationshipsOf(member) {
		if rel == nil || rel.Target == nil || rel.Kind != ast.RelSubsets && rel.Kind != ast.RelRedefines {
			continue
		}
		if target, ok := g.r.generalizationTarget(member, rel); ok {
			return target
		}
	}
	return member
}

// endTarget is the element an end of the relationship rel names, by reference
// subsetting or by subsetting; one naming no element is skipped, one naming
// an element that does not resolve is noticed.
func (g *generalGraph) endTarget(rel, end *symbols.Symbol, name string) (*symbols.Symbol, bool) {
	usage, ok := end.Decl.(*ast.Usage)
	if !ok {
		return nil, false
	}
	ref := usage.ReferenceSubsetting()
	if ref == nil {
		for _, r := range semantics.RelationshipsOf(end) {
			if r != nil && r.Target != nil && r.Kind == ast.RelSubsets {
				ref = r
				break
			}
		}
	}
	if ref == nil || ref.Target == nil {
		return nil, false
	}
	target, ok := g.r.resolveEnd(end.OwnerScope, ref.Target)
	if !ok {
		g.unresolved(name, rel, ref.Target)
		return nil, false
	}
	return target, true
}

// derivation reports whether a connection, or a connection def, has an end
// annotated as a derivation's original or derived requirement.
func (g *generalGraph) derivation(sym *symbols.Symbol) bool {
	if sym.Scope == nil {
		return false
	}
	for _, end := range append(slices.Clone(sym.Scope.Members()), sym.Scope.AnonymousMembers()...) {
		if g.r.annotatedBy(end, originalMetadata) || g.r.annotatedBy(end, derivedMetadata) {
			return true
		}
	}
	return false
}

// refineEdges draws a #refinement dependency from each client to each supplier.
func (g *generalGraph) refineEdges(sym *symbols.Symbol) []Edge {
	return g.dependencyEdges(sym, EdgeRefine, "refinement")
}

// dependencyEdges draws a dependency as an edge of the kind from each client
// to each supplier.
func (g *generalGraph) dependencyEdges(sym *symbols.Symbol, kind EdgeKind, name string) []Edge {
	dep, ok := sym.Decl.(*ast.Dependency)
	if !ok {
		return nil
	}
	if dependencyDot(dep) {
		return g.naryDependency(sym, kind, name, dep)
	}
	var out []Edge
	for _, client := range dep.Clients {
		for _, supplier := range dep.Suppliers {
			source, target, ok := g.resolvedEnds(name, sym, sym.OwnerScope, client, supplier)
			if !ok {
				continue
			}
			edge, ok := g.relate(source, target, kind, sym)
			if !ok {
				continue
			}
			if kind == EdgeDependency {
				edge.Label = g.dependencyLabel(sym)
			}
			out = append(out, edge)
		}
	}
	return out
}

// dependencyLabel is the name a dependency of no particular kind is drawn
// with, which the notation makes optional; a name a migration made up is none.
func (g *generalGraph) dependencyLabel(sym *symbols.Symbol) string {
	if !sym.Named() || g.r.model.NameSynthesized(sym) {
		return ""
	}
	return localName(sym)
}

// naryDependency draws a dependency of several clients or suppliers as §8.2.3.3's n-ary dot:
// a dashed headless link from each client, a dependency arrow (a refinement's «refine») to each supplier.
func (g *generalGraph) naryDependency(sym *symbols.Symbol, kind EdgeKind, name string, dep *ast.Dependency) []Edge {
	clients, suppliers := g.hubEnds(name, sym, dep.Clients), g.hubEnds(name, sym, dep.Suppliers)
	// A dot with no client or no supplier would show half a dependency.
	if !g.hubAdmitsAny(clients) || !g.hubAdmitsAny(suppliers) {
		return nil
	}
	label := ""
	if kind == EdgeDependency {
		label = g.dependencyLabel(sym)
	}
	dot, ok := g.hub(sym, dependencyDotKind, label, append(slices.Clone(clients), suppliers...))
	if !ok {
		return nil
	}
	var out []Edge
	for _, client := range clients {
		if end := g.hubEnd(client); end != nil {
			out = append(out, Edge{From: end.ID, To: dot.ID, Kind: EdgeDependencyClient, Origin: symbolOrigin(sym)})
		}
	}
	for _, supplier := range suppliers {
		if end := g.hubEnd(supplier); end != nil {
			edge := Edge{From: dot.ID, To: end.ID, Kind: kind, Origin: symbolOrigin(sym)}
			if kind != EdgeDependency {
				edge.Label = "«" + kind.String() + "»"
			}
			out = append(out, edge)
		}
	}
	return out
}

// hubAdmitsAny reports whether some end is drawn or may be drawn for a hub.
func (g *generalGraph) hubAdmitsAny(ends []*symbols.Symbol) bool {
	for _, end := range ends {
		if g.drawn(end) != nil || g.hubAdmits(end) {
			return true
		}
	}
	return false
}

// hubEnds resolves the ends of an n-ary relationship, reporting one that does
// not resolve as resolvedEnds does.
func (g *generalGraph) hubEnds(name string, rel *symbols.Symbol, targets []*ast.QualifiedName) []*symbols.Symbol {
	var ends []*symbols.Symbol
	for _, target := range qualifiedNodes(targets) {
		if end, ok := g.r.resolveEnd(rel.OwnerScope, target); ok {
			ends = append(ends, end)
		} else if target != nil && g.hubDrawn(rel) {
			g.unresolved(name, rel, target)
		}
	}
	return ends
}

// qualifiedNodes are qualified names as the nodes resolveEnd reads.
func qualifiedNodes(names []*ast.QualifiedName) []ast.Node {
	nodes := make([]ast.Node, 0, len(names))
	for _, name := range names {
		if name != nil {
			nodes = append(nodes, name)
		}
	}
	return nodes
}

// hubDrawn reports whether a node of the graph draws an end of the n-ary
// relationship rel, so a missing end is worth a notice.
func (g *generalGraph) hubDrawn(rel *symbols.Symbol) bool {
	for _, end := range g.relationshipTargets(rel) {
		if g.drawn(end) != nil {
			return true
		}
	}
	return false
}

// relationshipTargets are the ends of an n-ary relationship that resolve.
func (g *generalGraph) relationshipTargets(rel *symbols.Symbol) []*symbols.Symbol {
	var targets []ast.Node
	switch decl := rel.Decl.(type) {
	case *ast.Dependency:
		targets = append(qualifiedNodes(decl.Clients), qualifiedNodes(decl.Suppliers)...)
	default:
		for _, end := range g.r.model.ConnectorEndAttachments(rel) {
			targets = append(targets, end.Attachment)
		}
	}
	var ends []*symbols.Symbol
	for _, target := range targets {
		if end, ok := g.r.resolveEnd(rel.OwnerScope, target); ok {
			ends = append(ends, end)
		}
	}
	return ends
}

// hub is the dot node of the n-ary relationship sym, admitted as relate admits a line (some end
// drawn, or relationships exposed; two or more ends drawn or admissible); ok is false for none.
func (g *generalGraph) hub(sym *symbols.Symbol, kind, label string, ends []*symbols.Symbol) (*Node, bool) {
	// Admittance is settled before hubEnd draws any end, so an unrelated
	// relationship brings no node into the view.
	drawn := 0
	for _, end := range ends {
		if g.drawn(end) != nil {
			drawn++
		}
	}
	if g.exposed == nil && drawn == 0 {
		return nil, false
	}
	admitted := 0
	for _, end := range ends {
		if g.drawn(end) != nil || g.hubAdmits(end) {
			admitted++
		}
	}
	if admitted < 2 {
		return nil, false
	}
	key := symbols.KeyOf(sym)
	if dot, ok := g.nodes[key]; ok {
		// The box a tree drew for the exposed relationship becomes its dot.
		dot.Kind, dot.Type, dot.Typings, dot.Compartments, dot.Children = kind, "", nil, nil, nil
		return dot, true
	}
	r := g.r
	dot := r.naryDot(g.ids.take(), kind, label, g.view, sym, g.out)
	r.notesOf(g.view, sym, dot.ID, g.out)
	g.nodes[key] = dot
	g.order = append(g.order, sym)
	g.out.Roots = append(g.out.Roots, dot)
	return dot, true
}

// hubAdmits reports whether the graph may draw a node for an undrawn end, as
// relate admits one: no library element, and an exposed one where exposing.
func (g *generalGraph) hubAdmits(end *symbols.Symbol) bool {
	return !g.r.libraryDeclared(end) && (g.exposed == nil || g.exposed[symbols.KeyOf(end)])
}

// hubEnd is the node at an end of an n-ary relationship: the one drawing it,
// or a plain node for an admitted end; nil for an end the graph leaves out.
func (g *generalGraph) hubEnd(end *symbols.Symbol) *Node {
	if node := g.drawn(end); node != nil {
		return node
	}
	if !g.hubAdmits(end) {
		return nil
	}
	return g.node(end)
}

// connectionEdges draws a binary connection as a named line between its ends, and one of more
// ends as §8.2.3.13's n-ary dot with a segment to each end, labelled with the end's role.
func (g *generalGraph) connectionEdges(sym *symbols.Symbol) []Edge {
	ends := g.r.model.ConnectorEndAttachments(sym)
	if nary(len(ends)) {
		return g.naryConnection(sym, ends)
	}
	if len(ends) != 2 {
		return nil
	}
	source, target, ok := g.resolvedEnds("connection", sym, sym.OwnerScope, ends[0].Attachment, ends[1].Attachment)
	if !ok {
		return nil
	}
	edge, ok := g.relate(source, target, EdgeConnection, sym)
	if !ok {
		return nil
	}
	edge.Label = g.r.connectorLabel(sym)
	return []Edge{edge}
}

// naryConnection draws a connection of more than two ends as its dot and segments.
func (g *generalGraph) naryConnection(sym *symbols.Symbol, ends []semantics.ConnectorEndAttachment) []Edge {
	var targets []*symbols.Symbol
	var labels []string // the role at each end of targets, in step with it
	for _, end := range ends {
		target, ok := g.r.resolveEnd(sym.OwnerScope, end.Attachment)
		if !ok {
			if end.Attachment != nil && g.hubDrawn(sym) {
				g.unresolved("connection", sym, end.Attachment)
			}
			continue
		}
		label := ""
		if end.EndFeature != nil {
			label = g.r.usageLabel(end.EndFeature)
		}
		targets, labels = append(targets, target), append(labels, label)
	}
	dot, ok := g.hub(sym, connectionDotKind, g.r.connectorName(sym), targets)
	if !ok {
		return nil
	}
	var out []Edge
	for i, target := range targets {
		if end := g.hubEnd(target); end != nil {
			out = append(out, Edge{From: dot.ID, To: end.ID, ToLabel: labels[i], Kind: EdgeConnection, Origin: symbolOrigin(sym)})
		}
	}
	return out
}

// verifyMemberEdges draws, from the verification case whose objective holds
// a `verify` member, an edge to each requirement the member names.
func (g *generalGraph) verifyMemberEdges(member *symbols.Symbol) []Edge {
	objective := member.Owner()
	if objective == nil || objective.Owner() == nil {
		return nil
	}
	verification := objective.Owner()
	var out []Edge
	for _, requirement := range g.verified(verification, member) {
		if edge, ok := g.relate(verification, requirement, EdgeVerify, member); ok {
			out = append(out, edge)
		}
	}
	return out
}

// relationshipEdges are the edges a dependency-like relationship draws: a
// verify member, a satisfy, an allocation, a dependency (a refinement when so
// annotated), a connection or connection def whose ends are a derivation's, a
// plain connection. ok is false when sym is no such relationship.
func (g *generalGraph) relationshipEdges(sym *symbols.Symbol) (edges []Edge, ok bool) {
	if usage, isUsage := sym.Decl.(*ast.Usage); isUsage && usage.IsVerifiedRequirement() {
		return g.verifyMemberEdges(sym), true
	}
	switch {
	case sym.Kind == symbols.SymbolSatisfyRequirementUsage:
		return g.satisfyEdges(sym), true
	case sym.Kind == symbols.SymbolAllocationUsage:
		return g.allocateEdges(sym), true
	case sym.Kind == symbols.SymbolDependency && g.r.annotatedBy(sym, refinementMetadata):
		return g.refineEdges(sym), true
	case sym.Kind == symbols.SymbolDependency:
		return g.dependencyEdges(sym, EdgeDependency, "dependency"), true
	case sym.Kind == symbols.SymbolConnectionDef && g.derivation(sym):
		return g.deriveEdges(sym), true
	case sym.Kind == symbols.SymbolConnectionUsage && (g.r.annotatedBy(sym, derivationMetadata) || g.derivation(sym)):
		return g.deriveEdges(sym), true
	case sym.Kind == symbols.SymbolConnectionUsage:
		return g.connectionEdges(sym), true
	}
	return nil, false
}

// exposedRelationships draws, on a rendering of another kind whose nodes drawn
// stand for their elements, the dependency-like relationships view exposes
// between the nodes of their ends, following their Route annotations (an n-ary
// one's dot and segments are not steered; a notice says so): the graphical
// notation draws a dependency between any two element nodes a view shows. An exposed end no node draws yet gets a plain node, so the line has
// both ends. It returns the exposed elements drawn this way.
func (r *Renderer) exposedRelationships(view *symbols.Symbol, exposed []*symbols.Symbol, ids *nodeIDs,
	drawn map[symbols.ElementKey]*Node, out *Rendering) map[*symbols.Symbol]bool {
	g := &generalGraph{r: r, view: view, kind: out.Kind, out: out, ids: ids, nodes: drawn,
		edges: map[generalEdgeKey]bool{}, exposed: map[symbols.ElementKey]bool{}}
	for _, sym := range exposed {
		g.exposed[symbols.KeyOf(sym)] = true
	}
	used := map[*symbols.Symbol]bool{}
	for _, sym := range exposed {
		edges, ok := g.relationshipEdges(sym)
		if !ok {
			continue
		}
		used[sym] = true
		out.drawn.noteExposedEdge(sym)
		if len(edges) == 0 {
			out.Notices = append(out.Notices, fmt.Sprintf("%s %s is drawn between the nodes of its ends; the view does not show both, so no edge is drawn",
				declKind(sym), r.notationName(sym)))
		}
		var route []Point
		if g.hubbed(sym) {
			if len(r.dotRoute(view, sym, out)) > 0 {
				out.Notices = append(out.Notices, fmt.Sprintf("%s %s states a route; its ends are drawn as a dot and segments, which the route does not steer",
					declKind(sym), r.notationName(sym)))
			}
		} else {
			route = r.routeOf(view, sym, out)
		}
		for _, edge := range edges {
			edge.Route = route
			edge.Style = r.edgeDress(view, sym, edge.From, edge.To, out)
			g.add(edge)
		}
	}
	for _, sym := range g.order {
		used[sym] = true
	}
	return used
}

// hubbed reports whether sym is drawn as an n-ary dot, whose segments no single
// Route steers, as the interconnection walk's naryConnection also holds.
func (g *generalGraph) hubbed(sym *symbols.Symbol) bool {
	node := g.drawn(sym)
	return node != nil && (node.Kind == connectionDotKind || node.Kind == dependencyDotKind)
}
