package view

import (
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// treeSite is the element a tree node draws and the view it is shown under,
// nil outside any view.
type treeSite struct {
	sym  *symbols.Symbol
	view *symbols.Symbol
}

// noteTreeSite records what a tree node draws, for the edges a tree adds once
// every node is drawn; a rendering of another kind records nothing.
func (r *Rendering) noteTreeSite(node *Node, view, sym *symbols.Symbol) {
	if r.sites != nil {
		r.sites[node] = treeSite{sym: sym, view: view}
	}
}

// treeGraph draws the relationship edges of a tree between the nodes it has,
// as the graphical notation's general view draws them: a specialization,
// subsetting or redefinition from an element to its general one; the typing
// of a usage to its definition; and the feature membership of each structural
// usage drawn under its owner, a composition (filled diamond at the owner) or
// a reference (hollow diamond) from the owner to the usage, which the writers
// draw in place of the containment line. A relationship edge is drawn only
// between two drawn nodes, never from a node to one nested in it.
type treeGraph struct {
	r      *Renderer
	out    *Rendering
	nodes  map[symbols.ElementKey]*Node // the first node drawn for each element
	parent map[string]string            // node ID -> the ID of the node it is nested in
	edges  map[treeEdgeKey]bool
	lined  map[linedEdge]bool // typing edges an association line stands for
}

// treeEdgeKey identifies an edge a tree draws once: a relationship between
// two nodes, or the membership of one usage, which two anonymous usages of one
// type never share.
type treeEdgeKey struct {
	from, to, label string
	kind            EdgeKind
	usage           symbols.ElementKey
}

// treeEdges adds to out the relationship edges between the nodes of its tree,
// in the order of the nodes they leave. An element drawn more than once draws
// its edges from the first node, the one that shows its members; the nodes
// drawn for each element are returned.
func (r *Renderer) treeEdges(out *Rendering) map[symbols.ElementKey]*Node {
	g := &treeGraph{r: r, out: out, nodes: map[symbols.ElementKey]*Node{}, parent: map[string]string{}, edges: map[treeEdgeKey]bool{}, lined: map[linedEdge]bool{}}
	// An element is indexed where it is declared — as a root, exposed by a
	// nested view, or nested in the node of its owner — not where a usage of
	// its owner draws it as inherited: a relationship arrow joins declarations,
	// not one usage's copy to another's.
	var index func(node, parent *Node)
	indexed := map[*Node]bool{}
	index = func(node, parent *Node) {
		if parent != nil && (!out.query || !indexed[node]) {
			g.parent[node.ID] = parent.ID
		}
		parentSite, inElement := out.sites[parent]
		if site, ok := out.sites[node]; ok && (!inElement || declaredUnder(parentSite.sym, site.sym)) {
			key := symbols.KeyOf(site.sym)
			if _, drawn := g.nodes[key]; !drawn {
				g.nodes[key] = node
			}
		}
		if out.query && indexed[node] {
			return
		}
		if out.query {
			indexed[node] = true
		}
		for _, child := range node.Children {
			index(child, node)
		}
	}
	for _, root := range out.Roots {
		index(root, nil)
	}
	g.associationLines()
	var walk func(node *Node)
	walked := map[*Node]bool{}
	walk = func(node *Node) {
		if out.query && walked[node] {
			return
		}
		if out.query {
			walked[node] = true
		}
		if site, ok := out.sites[node]; ok && g.nodes[symbols.KeyOf(site.sym)] == node {
			g.edgesOf(node, site)
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	for _, root := range out.Roots {
		walk(root)
	}
	out.sites = nil
	return g.nodes
}

// nestingEdges are the edges of a tree from a node to one nested directly in
// it — the feature memberships treeEdges draws — keyed by the two node IDs.
// A writer draws the membership glyph where the pair would get a containment
// line, and the containment line between every other node and its child.
func (r *Rendering) nestingEdges() map[[2]string]bool {
	parents := map[string]string{}
	var index func(nodes []*Node, parent string)
	index = func(nodes []*Node, parent string) {
		for _, node := range nodes {
			parents[node.ID] = parent
			index(node.Children, node.ID)
		}
	}
	index(r.Roots, "")
	nesting := map[[2]string]bool{}
	for _, edge := range r.Edges {
		if edge.Kind == EdgeAnchor {
			// An annotation node hangs on its links alone, not on a containment line.
			if parent, ok := parents[edge.From]; ok && parent != "" {
				nesting[[2]string{parent, edge.From}] = true
			}
			continue
		}
		if !membershipEdge(edge.Kind) {
			continue
		}
		if parent, ok := parents[edge.To]; ok && parent != "" && parent == edge.From {
			nesting[[2]string{edge.From, edge.To}] = true
		}
	}
	return nesting
}

// nestedMembership reports whether edge is the own membership of the node nested directly in
// edge.From — declared where the node was, so the nesting draws it — not a relationship stated about it.
func nestedMembership(edge Edge, tree nodeTree) bool {
	child := tree.nodes[edge.To]
	if !membershipEdge(edge.Kind) || child == nil || tree.parents[edge.To] != edge.From {
		return false
	}
	return !edge.Origin.Located() || (edge.Origin.Doc == child.Origin.Doc && edge.Origin.Span == child.Origin.Span)
}

// featureMembership is what the diamond of a nested usage's membership edge says of the usage.
type featureMembership struct {
	reference    bool   // the model's own usage is referential: the diamond is hollow
	multiplicity string // the usage's multiplicity as written, `[4]`; "" for none, or none shown
}

// nestedFeatures is, for each usage a nesting form draws inside its owner with no membership
// edge, what the edge said of it: the usage's label carries that instead. A tree nests nothing.
func (r *Rendering) nestedFeatures() map[string]featureMembership {
	if r.Kind == KindTree {
		return nil
	}
	tree, nested := r.nodeTree(), map[string]featureMembership{}
	for _, edge := range r.Edges {
		if (edge.Kind == EdgeComposition || edge.Kind == EdgeReference) && nestedMembership(edge, tree) {
			nested[edge.To] = featureMembership{reference: edge.Kind == EdgeReference && !edge.libraryMember, multiplicity: edge.ToLabel}
		}
	}
	return nested
}

// declaredUnder reports whether a node drawn in the node of parent draws sym
// as a declaration: parent is sym's owner, or a view exposing it.
func declaredUnder(parent, sym *symbols.Symbol) bool {
	if parent == nil || sym == nil {
		return false
	}
	return parent == sym.Owner() || parent.Kind == symbols.SymbolViewUsage || parent.Kind == symbols.SymbolViewDef
}

// associationLines redraws each connection def the tree would show as a box
// as a line between the nodes of its two end types, the way a block definition
// diagram draws an association, and drops its node. Each end is named at its
// end of the line; the def's own name is the line's, unless a migration made
// the name up.
func (g *treeGraph) associationLines() {
	var prune func(nodes []*Node) []*Node
	visited, removed := map[*Node]bool{}, map[*Node]bool{}
	prune = func(nodes []*Node) []*Node {
		kept := nodes[:0]
		for _, node := range nodes {
			if g.out.query && visited[node] {
				if !removed[node] {
					kept = append(kept, node)
				}
				continue
			}
			if g.out.query {
				visited[node] = true
			}
			site := g.out.sites[node]
			if line, ok := g.associationLine(node, site); ok && nary(len(line.ends)) {
				g.drawAssociationDot(node, site, line)
			} else if ok {
				g.drawAssociation(node, site, line)
				removed[node] = true
				continue
			}
			node.Children = prune(node.Children)
			kept = append(kept, node)
		}
		return kept
	}
	g.out.Roots = prune(g.out.Roots)
}

// drawAssociation replaces node, the box of a connection def, with the line
// between its end types; the notes anchored on the box move to the line.
func (g *treeGraph) drawAssociation(node *Node, site treeSite, line association) {
	def := site.sym
	delete(g.nodes, symbols.KeyOf(def))
	name := ""
	if !g.r.model.NameSynthesized(def) {
		name = localName(def)
	}
	edge := Edge{From: line.from.ID, To: line.to.ID, Kind: EdgeAssociation, Name: name, Label: name, Origin: symbolOrigin(def),
		Route: g.r.routeOf(site.view, def, g.out), Style: node.Style}
	var labels [2]string
	for i := range line.ends {
		labels[i] = g.associationEndLabel(&edge, site, line, i)
	}
	edge.FromLabel, edge.ToLabel = labels[0], labels[1]
	if g.node(line.types[0]).ID == edge.To && g.node(line.types[1]).ID != edge.To {
		edge.FromLabel, edge.ToLabel = labels[1], labels[0]
	}
	g.add(edge, def)
	g.out.drawn.noteEdgeView(def, g.out.drawn.NestedView(node.ID))
	for i := range g.out.Notes {
		if n := &g.out.Notes[i]; n.Anchor == node.ID {
			n.Anchor, n.EdgeFrom, n.EdgeTo = "", edge.From, edge.To
		}
	}
}

// associationEndLabel is the label at end i of the line; an end crossing a
// property stands for that property's typing by the end's type, a
// composition when the property is composite.
func (g *treeGraph) associationEndLabel(edge *Edge, site treeSite, line association, i int) string {
	end := line.ends[i]
	p := line.crossed[i]
	if p == nil {
		if g.r.model.NameSynthesized(end) {
			return ""
		}
		return g.r.usageLabel(end)
	}
	g.lined[linedEdge{symbols.KeyOf(p), symbols.KeyOf(line.types[i])}] = true
	label := g.r.usageLabel(p)
	if g.r.model.UsageIsComposite(p) && edge.Kind != EdgeComposition {
		from, to := g.node(p.Owner()).ID, g.node(line.types[i]).ID
		if from != edge.From {
			// The def's route runs from its first end's type to its second's.
			slices.Reverse(edge.Route)
		}
		edge.Kind, edge.From, edge.To = EdgeComposition, from, to
	}
	if edge.Route == nil {
		edge.Route = g.r.routeOf(site.view, p, g.out)
	}
	if edge.Style == nil {
		edge.Style = g.r.styleOf(site.view, p, g.out)
	}
	return label
}

// linedEdge is the typing of a property by one of its types that an
// association line stands for; the property's other types keep their edges.
type linedEdge struct {
	property, typ symbols.ElementKey
}

// association is a connection def drawn as a line or an n-ary dot: its end types' nodes, its
// ends and their types, and for each end of a binary def the drawn property it crosses, or nil.
type association struct {
	from, to *Node
	typed    []*Node
	ends     []*symbols.Symbol
	types    []*symbols.Symbol
	crossed  [2]*symbols.Symbol
}

// drawAssociationDot redraws a connection def of more than two ends as §8.2.3.13's n-ary dot
// where its box stood, a segment to each end's type labelled with the end's role.
func (g *treeGraph) drawAssociationDot(node *Node, site treeSite, line association) {
	def := site.sym
	node.Kind, node.Compartments, node.Children, node.Type, node.Typings = connectionDefDotKind, nil, nil, "", nil
	if route := g.r.dotRoute(site.view, def, g.out); len(route) > 0 {
		g.out.Notices = append(g.out.Notices, fmt.Sprintf("connection def %s states a route; its %d ends are drawn as a dot and segments, which the route does not steer",
			localName(def), len(line.ends)))
	}
	if g.r.model.NameSynthesized(def) {
		node.Name = ""
	}
	for i, end := range line.ends {
		label := ""
		if !g.r.model.NameSynthesized(end) {
			label = g.r.usageLabel(end)
		}
		g.add(Edge{From: node.ID, To: line.typed[i].ID, Kind: EdgeAssociation, ToLabel: label, Origin: symbolOrigin(def),
			Style: g.r.styleOf(site.view, end, g.out)}, end)
	}
}

// associationLine is the line the connection def of node is drawn as: between
// the nodes of its two ends' types, each one drawn definition the def is not
// nested in. An end crossing a part or reference property of a drawn owner
// stands for that property's typing by the end's type: the association is
// one line, a composition when the property is composite, and the property's
// node, when drawn, keeps its membership edge alone. A def with other ends, with
// inherited ends, with a specialization or other relationship a box would
// draw, with a member a box would show (a qualifier of an end included), or
// with an end type the tree does not draw stays a box.
func (g *treeGraph) associationLine(node *Node, site treeSite) (line association, ok bool) {
	def := site.sym
	if !associationDefinition(def) || g.nodes[symbols.KeyOf(def)] != node {
		return line, false
	}
	line.ends = g.r.model.EndFeatures(def)
	if len(line.ends) < 2 {
		return line, false
	}
	for _, rel := range semantics.RelationshipsOf(def) {
		if _, _, ok := structuralEdgeKind(rel.Kind); ok && rel.Target != nil {
			return line, false
		}
	}
	members := g.r.containedMembers(def)
	line.types, line.typed = make([]*symbols.Symbol, len(line.ends)), make([]*Node, len(line.ends))
	typed := line.typed
	for i, end := range line.ends {
		if !slices.Contains(members, end) || g.endHasContent(end) {
			return line, false
		}
		types := g.r.drawnTypes(end)
		if len(types) != 1 {
			return line, false
		}
		line.types[i] = types[0]
		typed[i] = g.node(types[0])
		if typed[i] == nil || typed[i] == node || g.nested(node, typed[i]) || types[0].Kind == symbols.SymbolConnectionDef {
			return line, false
		}
	}
	for _, member := range members {
		if !slices.Contains(line.ends, member) {
			return line, false
		}
	}
	if nary(len(line.ends)) {
		return line, true
	}
	for i, end := range line.ends {
		p := g.r.model.CrossFeature(end)
		if p == nil || !structuralUsage(p) || g.node(p.Owner()) != typed[1-i] || !slices.Contains(g.r.drawnTypes(p), line.types[i]) {
			continue
		}
		line.crossed[i] = p
	}
	line.from, line.to = typed[0], typed[1]
	return line, true
}

// edgesOf draws what the element of node states of itself — its
// specializations and its typings, each to a drawn node, but a typing an
// association line stands for — and the membership of each structural usage
// drawn beneath it, declared or inherited, as the composition or reference
// from node to the usage's node; a member the depth bound hides is drawn as no
// edge. A usage's Style dresses its membership edge as it does its node, a
// Route about the usage steers the edge from the owner declaring it, and its
// Notes stay anchored to the node, where the usage is named.
func (g *treeGraph) edgesOf(node *Node, site treeSite) {
	sym := site.sym
	// An annotation nested under its owner is linked by the owner's walk below.
	if annotatingSymbol(sym) {
		if g.parent[node.ID] == "" {
			g.annotationLinks(nil, node, sym, site.view)
		}
		return
	}
	for _, rel := range semantics.RelationshipsOf(sym) {
		if rel == nil || rel.Target == nil {
			continue
		}
		kind, label, ok := structuralEdgeKind(rel.Kind)
		if !ok {
			continue
		}
		target, resolved := g.r.generalizationTarget(sym, rel)
		if !resolved || kind == EdgeTyping && g.lined[linedEdge{symbols.KeyOf(sym), symbols.KeyOf(target)}] {
			continue
		}
		if to := g.node(target); to != nil && to != node && !g.nested(node, to) {
			g.add(Edge{From: node.ID, To: to.ID, Kind: kind, Label: label, Origin: nodeOrigin(sym.DocName, rel),
				ElementID: g.r.structuralID(sym, rel, kind, target),
				Route:     g.r.specializationRouteOf(site.view, sym, target, g.out)}, nil)
		}
	}
	if semantics.IsView(sym) {
		g.exposeEdges(node, sym)
	}
	for _, child := range node.Children {
		member := g.out.sites[child].sym
		if annotatingSymbol(member) {
			g.annotationLinks(node, child, member, site.view)
			continue
		}
		if !structuralUsage(member) {
			continue
		}
		edge := Edge{From: node.ID, To: child.ID, Origin: symbolOrigin(member), Style: g.r.styleOf(site.view, member, g.out)}
		g.r.memberEdge(member, &edge)
		if declares(sym, member) {
			edge.Route = g.r.routeOf(site.view, member, g.out)
		}
		g.add(edge, member)
	}
}

// annotationLinks draws the annotation links of the annotation node child,
// nested under node: a dashed line from the annotation to the node of each
// drawn element it annotates (§8.2.3.4 annotation-link), its owner's node
// when it names none.
func (g *treeGraph) annotationLinks(node, child *Node, member, view *symbols.Symbol) {
	for _, target := range g.r.annotatedElements(member) {
		to := g.node(target)
		if target == member.Owner() && to == nil {
			to = node
		}
		if to == nil || to == child {
			continue
		}
		g.add(Edge{From: child.ID, To: to.ID, Kind: EdgeAnchor, Origin: symbolOrigin(member),
			Route: g.r.routeOf(view, member, g.out), Style: g.r.styleOf(view, member, g.out)}, member)
	}
}

// exposeEdges draws a view's exposures of drawn elements, one edge per expose
// statement, labelled as the notation writes it; an exposed element nested in
// the view's node is shown by the nesting.
func (g *treeGraph) exposeEdges(node *Node, view *symbols.Symbol) {
	if view.Scope == nil {
		return
	}
	for _, imp := range view.Scope.Imports() {
		if imp == nil || !imp.IsExpose || imp.Imported == nil {
			continue
		}
		target, ok := g.r.resolver.ImportTarget(view.Scope, imp)
		if !ok || target == nil {
			continue
		}
		to := g.node(target)
		if to == nil || to == node || g.nested(node, to) {
			continue
		}
		g.add(Edge{From: node.ID, To: to.ID, Kind: EdgeExpose, Label: exposeLabel(imp), Origin: nodeOrigin(view.DocName, imp),
			ElementID: g.r.importID(view, imp)}, nil)
	}
}

// membershipEdge reports an edge kind drawn for the membership of a member in its owner.
func membershipEdge(kind EdgeKind) bool {
	switch kind {
	case EdgeComposition, EdgeReference, EdgeContainment, EdgeRequire, EdgeAssume, EdgeAssert, EdgeFrame, EdgeEvent, EdgePortion:
		return true
	}
	return false
}

// memberEdge is the one rule for the glyph of an owner → member edge (SysML v2 §8.2.3): the
// named relationship's own glyph, else the feature membership's diamond, else the circle-plus.
func (r *Renderer) memberEdge(member *symbols.Symbol, edge *Edge) {
	if kind, label, ok := memberRelationship(member); ok {
		edge.Kind, edge.Label = kind, label
		return
	}
	if !member.Kind.IsFeature() {
		edge.Kind = EdgeContainment
		return
	}
	edge.Kind, edge.ToLabel = r.membershipKind(member), r.usageMultiplicity(member)
	edge.libraryMember = r.resolver != nil && r.resolver.Index().IsLibraryDocument(member.DocName)
}

// membershipKind is the edge a usage's feature membership is drawn as: a
// composition for a composite usage, a reference for a referential one — a
// `ref`, an attribute, a port outside a port, an end, a directed or an
// enumeration usage — as the model derives Feature::isComposite.
func (r *Renderer) membershipKind(usage *symbols.Symbol) EdgeKind {
	if r.model.UsageIsComposite(usage) {
		return EdgeComposition
	}
	return EdgeReference
}

// endHasContent reports whether an end declares more than its cross feature,
// such as a qualifier, which only a box shows.
func (g *treeGraph) endHasContent(end *symbols.Symbol) bool {
	for _, member := range g.r.containedMembers(end) {
		if _, cross := member.Decl.(*ast.CrossFeatureMember); !cross {
			return true
		}
	}
	return false
}

// node is the node drawing sym, nil when the tree draws none.
func (g *treeGraph) node(sym *symbols.Symbol) *Node {
	if sym == nil {
		return nil
	}
	return g.nodes[symbols.KeyOf(sym)]
}

// nested reports whether one of two nodes is drawn inside the other.
func (g *treeGraph) nested(a, b *Node) bool {
	return g.encloses(a.ID, b.ID) || g.encloses(b.ID, a.ID)
}

// encloses reports whether the node outer is an ancestor of the node inner.
func (g *treeGraph) encloses(outer, inner string) bool {
	for id, ok := g.parent[inner]; ok; id, ok = g.parent[id] {
		if id == outer {
			return true
		}
	}
	return false
}

// add records an edge once; usage is the member the edge stands for, nil for
// a relationship clause.
func (g *treeGraph) add(edge Edge, usage *symbols.Symbol) {
	key := treeEdgeKey{from: edge.From, to: edge.To, label: edge.text(), kind: edge.Kind, usage: symbols.KeyOf(usage)}
	if g.edges[key] {
		return
	}
	g.edges[key] = true
	g.out.Edges = append(g.out.Edges, edge)
}

// structuralUsage reports whether sym is a usage whose typing a block
// definition diagram draws as a composition or reference from its owner: a
// part, item, port, attribute, occurrence, enumeration or bare `ref` usage.
// A behavior, connector or other usage keeps its typing as an edge of its own.
func structuralUsage(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if _, ok := sym.Decl.(*ast.Usage); !ok {
		return false
	}
	switch sym.Kind {
	case symbols.SymbolPartUsage, symbols.SymbolItemUsage, symbols.SymbolPortUsage, symbols.SymbolAttributeUsage,
		symbols.SymbolOccurrenceUsage, symbols.SymbolIndividualUsage, symbols.SymbolEnumerationUsage, symbols.SymbolReferenceUsage:
		return true
	}
	return false
}

// usageLabel is a usage's name and multiplicity as the notation writes them,
// `wheels[4]`: the label at the type's end of the edge standing for a usage
// drawn as no node of its own. A name a migration made up is left out, as the
// node drawing the usage leaves it.
func (r *Renderer) usageLabel(sym *symbols.Symbol) string {
	label := ""
	if !r.model.NameSynthesized(sym) {
		label = nameText(sym.Name)
	}
	return label + r.usageMultiplicity(sym)
}

// usageMultiplicity is a usage's multiplicity as written, `[4]`, the label at
// the usage's end of its membership edge; "" for a usage declaring none.
func (r *Renderer) usageMultiplicity(sym *symbols.Symbol) string {
	var mult *ast.Multiplicity
	switch decl := sym.Decl.(type) {
	case *ast.Usage:
		mult = decl.Multiplicity
		if mult == nil && decl.CrossFeature != nil {
			// An end's cross multiplicity, `end [0..1] ref trailer`, is how many
			// of it one of the other end's type is linked to.
			mult = decl.CrossFeature.Multiplicity
		}
	case *ast.SubjectMember:
		mult = decl.Multiplicity
	}
	if mult == nil {
		return ""
	}
	return r.multiplicityText(sym.DocName, mult)
}

// multiplicityText spells a multiplicity as written, `[4]` or `[0..*]`, from
// the source when the rendering holds it and from the bounds otherwise.
func (r *Renderer) multiplicityText(doc string, m *ast.Multiplicity) string {
	if text := r.nodeText(doc, m); text != "" {
		return text
	}
	lower := multiplicityBound(m.Lower)
	if !m.IsRange {
		return "[" + lower + "]"
	}
	return "[" + lower + ".." + multiplicityBound(m.Upper) + "]"
}

// multiplicityBound spells one bound of a multiplicity: a literal as written,
// `*` for the unbounded one, a name as the notation refers to it, an
// expression over them with its operators.
func multiplicityBound(node ast.Node) string {
	if text := expressionText(node); text != "" {
		return text
	}
	return "?"
}

// expressionText spells an expression as the notation writes it, grouped where the
// operators' precedence would otherwise read it back differently; another form spells as "".
func expressionText(node ast.Node) string {
	return ast.ExprPrinter{}.Text(node)
}
