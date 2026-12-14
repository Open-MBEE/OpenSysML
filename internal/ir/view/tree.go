package view

import (
	"fmt"
	"slices"
	"sort"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// maxTreeDepth bounds how deep a containment tree is walked, so a model whose
// members reach back into their own owner still renders.
const maxTreeDepth = 16

// treeDepth is the containment bound treeNode and treeDescendants share,
// which a test may lower through Renderer.treeDepthBound.
func (r *Renderer) treeDepth() int {
	if r.treeDepthBound > 0 {
		return r.treeDepthBound
	}
	return maxTreeDepth
}

// renderTree renders the exposed elements as a containment tree: each element
// with its kind and name, the elements declared in it beneath it, and each view
// nested in the rendered view as a subtree of its own. Each node is placed by
// the Layout that positions its element in the view it is shown under. The
// relationships between the drawn elements — specialization, composition and
// typing — are drawn as edges once every node is (treeEdges).
func (r *Renderer) renderTree(view *symbols.Symbol, exposed []*symbols.Symbol, out *Rendering) {
	fold := r.prepareExpansionFold(view, exposed, out, KindTree)
	ids := &nodeIDs{}
	query := r.treeQuery(view, out, exposed)
	out.sites = map[*Node]treeSite{}
	members := func(sym *symbols.Symbol) []*symbols.Symbol {
		return append(r.walkMembers(view, sym), r.annotatingMembers(sym)...)
	}
	var descendants map[symbols.ElementKey]bool
	if query != nil {
		descendants = query.exposedDescendants(exposed, true)
	} else if fold != nil {
		descendants = fold.q.exposedDescendants(exposed, true)
	} else {
		descendants = r.exposedDescendants(view, exposed, members)
	}
	for _, elem := range exposed {
		if descendants[symbols.KeyOf(elem)] {
			continue
		}
		// An annotation exposed on its own is the note of §8.2.3.4, named as a root is.
		if annotatingSymbol(elem) {
			if node := r.annotationNode(ids, view, elem, out); node != nil {
				node.Name = r.notationName(elem)
				out.Roots = append(out.Roots, node)
			}
			continue
		}
		walk := treeWalk{view: view, ids: ids, path: expansion{}, out: out, query: query, fold: fold}
		out.Roots = append(out.Roots, r.treeNode(walk, elem, nil, 0, true))
	}
	out.Roots = append(out.Roots, r.nestedViewNodes(view, ids, map[*symbols.Symbol]bool{view: true}, out)...)
	r.exposedRelationships(view, exposed, ids, r.treeEdges(out), out)
}

// exposedDescendants is the key of each exposed element a surviving root's
// walk by members already draws — a fixpoint, since an element whose
// containers are all suppressed must stand as a root itself.
func (r *Renderer) exposedDescendants(view *symbols.Symbol, exposed []*symbols.Symbol, members func(*symbols.Symbol) []*symbols.Symbol) map[symbols.ElementKey]bool {
	by := make([]map[symbols.ElementKey]bool, len(exposed))
	for i, elem := range exposed {
		by[i] = r.treeDescendants(view, elem, members)
	}
	suppressed := map[symbols.ElementKey]bool{}
	for range exposed {
		changed := false
		for i, elem := range exposed {
			key := symbols.KeyOf(elem)
			contained := false
			for j := range exposed {
				if j == i || suppressed[symbols.KeyOf(exposed[j])] {
					continue
				}
				if by[j][key] {
					contained = true
					break
				}
			}
			if contained && !suppressed[key] {
				suppressed[key] = true
				changed = true
			} else if !contained && suppressed[key] {
				delete(suppressed, key)
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return suppressed
}

// treeDescendants is the set of element keys the walk given by members draws
// below sym, dry-run by the same walk: a member is drawn even when the guard
// stubs its node.
func (r *Renderer) treeDescendants(view, sym *symbols.Symbol, members func(*symbols.Symbol) []*symbols.Symbol) map[symbols.ElementKey]bool {
	out := map[symbols.ElementKey]bool{}
	bound := r.walkBound(view)
	// An element inherited into several places is walked once per depth it
	// is first reached at: shallower, it reaches more.
	visited := map[*symbols.Symbol]int{}
	var walk func(sym *symbols.Symbol, path expansion, depth int)
	walk = func(sym *symbols.Symbol, path expansion, depth int) {
		if path[sym] {
			return
		}
		if shallowest, ok := visited[sym]; ok && shallowest <= depth {
			return
		}
		visited[sym] = depth
		recursive, added := r.enter(path, sym)
		defer leave(path, added)
		folded := depth >= bound || r.collapsedIn(view, sym)
		for _, member := range members(sym) {
			if recursive != nil && !declares(sym, member) {
				continue
			}
			if treeParameter(sym, member) {
				out[symbols.KeyOf(member)] = true
				continue
			}
			if folded && !pinnedAt(sym, member) {
				continue
			}
			out[symbols.KeyOf(member)] = true
			walk(member, path, depth+1)
		}
	}
	walk(sym, expansion{}, 0)
	return out
}

// nestedViewNodes renders the views nested in view as subtrees, each holding
// what it exposes and the views nested in it in turn.
func (r *Renderer) nestedViewNodes(view *symbols.Symbol, ids *nodeIDs, rendered map[*symbols.Symbol]bool, out *Rendering) []*Node {
	nested, err := r.model.NestedViews(view)
	if err != nil || len(nested) == 0 {
		return nil
	}
	var nodes []*Node
	for _, sub := range nested {
		if rendered[sub] {
			out.Notices = append(out.Notices, fmt.Sprintf("nested view %s is nested in itself; rendered once", r.notationName(sub)))
			continue
		}
		rendered[sub] = true
		node := &Node{ID: ids.take(), Kind: declKind(sub), Name: r.notationName(sub), NameSynthesized: r.model.NameSynthesized(sub),
			Type: r.headType(sub), Typings: r.headTypings(sub), Origin: symbolOrigin(sub), Geometry: r.geometryOf(view, sub, out)}
		r.typeRole(node, sub)
		r.dress(view, sub, node, out)
		exposed, err := r.model.ExposedElements(sub)
		if err == nil {
			query := r.treeQuery(sub, out, exposed)
			var descendants map[symbols.ElementKey]bool
			if query != nil {
				descendants = query.exposedDescendants(exposed, false)
			} else {
				descendants = r.exposedDescendants(sub, exposed, func(sym *symbols.Symbol) []*symbols.Symbol { return r.walkMembers(sub, sym) })
			}
			for _, elem := range exposed {
				if descendants[symbols.KeyOf(elem)] {
					continue
				}
				walk := treeWalk{view: sub, ids: ids, path: expansion{}, out: out, query: query, fold: out.expansionPlans[sub]}
				if !out.expansionFolding {
					walk.fold = nil
				}
				node.Children = append(node.Children, r.treeNode(walk, elem, nil, 0, true))
			}
		}
		node.Children = append(node.Children, r.nestedViewNodes(sub, ids, rendered, out)...)
		out.drawn.noteNestedView(r.notationName(sub), node.Children)
		if len(node.Children) == 0 {
			node.Detail = detailWith(node.Detail, "exposes nothing")
		}
		nodes = append(nodes, node)
	}
	return nodes
}

// treeWalk is what one walk down a tree shares between its nodes: the view
// (nil outside any view), the node ids, the expansion path and the rendering.
type treeWalk struct {
	view       *symbols.Symbol
	ids        *nodeIDs
	path       expansion
	out        *Rendering
	query      *treeQuery
	fold       *expansionFold
	occurrence string
	insideFold bool
}

// treeNode renders one element and what it declares. qualified names the node by
// qualified name, which is what an exposed element is reported by; a member
// nested in it is named as it was declared.
func (r *Renderer) treeNode(walk treeWalk, sym, owner *symbols.Symbol, depth int, qualified bool) *Node {
	walk.occurrence = r.occurrenceName(walk.occurrence, sym)
	var foldKey treeQueryKey
	var representative expansionRepresentative
	canFold := false
	if walk.fold != nil {
		foldKey, representative, canFold = walk.fold.representative(sym, owner, walk.path, depth, qualified)
	}
	key, previous := walk.queried(sym, owner, depth, qualified)
	if previous != nil {
		return previous
	}
	view, out := walk.view, walk.out
	node := r.treeNodeShallow(walk, sym, owner, qualified)
	if walk.query != nil {
		defer walk.query.remember(key, depth, node)
	}
	if walk.path[sym] {
		return node
	}
	if walk.query != nil {
		walk.query.ancestors[sym] = true
		defer delete(walk.query.ancestors, sym)
	}
	if walk.fold != nil {
		walk.fold.q.ancestors[sym] = true
		defer delete(walk.fold.q.ancestors, sym)
	}
	recursive, added := r.enter(walk.path, sym)
	defer leave(walk.path, added)
	defer out.under(sym)()
	if recursive != nil {
		node.Detail = detailWith(node.Detail, recursionNote(recursive))
	}
	// A parameter is a pin of its owner's node, drawn at every depth. At the depth
	// bound, or collapsed, an element keeps its ports and pins — they count at
	// their owner's depth — and nothing else nested is drawn.
	bound, cut := walk.bound(r), 0
	folded := depth >= bound || collapsed(node)
	skipped := false
	foldsBefore := out.foldedOccurrences
	insideFold := walk.insideFold
	for _, member := range walk.members(r, sym) {
		if recursive != nil && !declares(sym, member) {
			continue
		}
		if treeParameter(sym, member) {
			r.pinParameter(view, node, sym, member, out)
			continue
		}
		if folded && !pinnedAt(sym, member) {
			if depth >= bound {
				cut++
			}
			continue
		}
		if canFold && walk.fold.omits(out.ownersTo(sym), member) {
			skipped = true
			continue
		}
		walk.insideFold = insideFold || canFold
		child := r.treeNode(walk, member, sym, depth+1, false)
		child.Inherited = !declares(sym, member)
		node.Children = append(node.Children, child)
	}
	if cut > 0 {
		node.Detail = detailWith(node.Detail, cutNote(bound))
		out.depthCut += cut
	}
	if recursive == nil && !folded {
		node.Children = append(node.Children, r.annotationChildren(walk.ids, view, sym, out)...)
	}
	if walk.fold != nil {
		walk.recordFold(sym, node, representative, foldKey, depth, skipped, !insideFold && out.foldedOccurrences == foldsBefore)
	}
	return node
}

// occurrenceName is the name of sym's occurrence under the occurrence named outer, sym's own notation name at a root.
func (r *Renderer) occurrenceName(outer string, sym *symbols.Symbol) string {
	if outer == "" {
		return r.notationName(sym)
	}
	return outer + "::" + localName(sym)
}

// queried is sym's key in the walk's query and the node the query already drew for it at depth, if any.
func (walk treeWalk) queried(sym, owner *symbols.Symbol, depth int, qualified bool) (treeQueryKey, *Node) {
	if walk.query == nil {
		return treeQueryKey{}, nil
	}
	key := walk.query.key(sym, owner, walk.path, qualified)
	key.chain = walk.query.chain(walk.out)
	return key, walk.query.node(key, depth)
}

// bound is the depth the walk draws to: its query's, else the view's.
func (walk treeWalk) bound(r *Renderer) int {
	if walk.query != nil {
		return walk.query.bound
	}
	return r.walkBound(walk.view)
}

// members is the members of sym the walk draws: its query's, else the view's.
func (walk treeWalk) members(r *Renderer, sym *symbols.Symbol) []*symbols.Symbol {
	if walk.query != nil {
		return walk.query.members(sym)
	}
	return r.walkMembers(walk.view, sym)
}

// recordFold notes the fold of sym's node when a member was skipped, else remembers the occurrence,
// drawn whole, as the representative of its key.
func (walk treeWalk) recordFold(sym *symbols.Symbol, node *Node, representative expansionRepresentative, key treeQueryKey, depth int, skipped, whole bool) {
	if skipped {
		walk.fold.note(walk.out, sym, node, representative)
	} else if whole {
		walk.fold.remember(key, depth, walk.occurrence)
	}
}

// annotationChildren are the annotation nodes of what sym declares in its body
// (§8.2.3.4), nested under its node so a folding lists them as its `doc`
// compartment; the tree's edges join each to the elements it annotates.
func (r *Renderer) annotationChildren(ids *nodeIDs, view, sym *symbols.Symbol, out *Rendering) []*Node {
	var nodes []*Node
	filters := r.walkFilters(view)
	for _, member := range r.annotatingMembers(sym) {
		if !r.admits(filters, member) {
			continue
		}
		if node := r.annotationNode(ids, view, member, out); node != nil {
			nodes = append(nodes, node)
		}
	}
	return nodes
}

// treeNodeShallow draws sym without recursively drawing its members; one on
// the path being expanded above it is noted as already shown.
func (r *Renderer) treeNodeShallow(walk treeWalk, sym, owner *symbols.Symbol, qualified bool) *Node {
	view, out := walk.view, walk.out
	if walk.query != nil {
		node := &Node{ID: walk.ids.take(), Origin: symbolOrigin(sym), Geometry: walk.query.geometryOf(sym, owner, out)}
		out.noteTreeSite(node, view, sym)
		return node
	}
	name := r.notationName(sym)
	if !qualified {
		name = localName(sym)
	}
	node := &Node{ID: walk.ids.take(), Kind: declKind(sym), Name: name, NameSynthesized: r.model.NameSynthesized(sym),
		Type: r.headType(sym), Typings: r.headTypings(sym), Value: r.declValue(sym), Origin: symbolOrigin(sym), Geometry: r.inheritedGeometryOf(view, owner, sym, out),
		Style: r.inheritedStyleOf(view, owner, sym, out), Referential: r.referenceRow(sym)}
	r.typeRole(node, sym)
	out.noteTreeSite(node, view, sym)
	node.Text = r.successionText(sym)
	if walk.path[sym] {
		node.Detail = detailWith(node.Detail, "already shown")
		return node
	}
	r.notesOf(view, sym, node.ID, out)
	return node
}

// successionText is the `first a then b` a succession row of a compartment
// reads (SysML v2.1 §8.2.3.18, the successions compartment); "" for anything else.
func (r *Renderer) successionText(sym *symbols.Symbol) string {
	doc := symbolOrigin(sym).Doc
	switch decl := sym.Decl.(type) {
	case *ast.Usage:
		if decl.Kind != ast.UsageSuccession || len(decl.ConnectorEnds) != 2 {
			return ""
		}
		first, then := r.nodeText(doc, decl.ConnectorEnds[0].Target), r.nodeText(doc, decl.ConnectorEnds[1].Target)
		if first == "" || then == "" {
			return ""
		}
		return "first " + first + " then " + then
	case *ast.EntryMember:
		return "entry"
	case *ast.DoMember:
		return "do"
	case *ast.ExitMember:
		return "exit"
	case *ast.SuccessionEdge:
		// A `then b` edge reads as written: its source only where the author named one; a
		// member-attached `then action b` names the member it sequences to.
		then := endName(decl.Target)
		if _, final := decl.TargetMember.(*ast.FinalNode); then == "" && final {
			then = "done"
		}
		if then == "" && decl.TargetMember != nil && sym.OwnerScope != nil {
			if member := sym.OwnerScope.MemberDeclaring(decl.TargetMember); member != nil {
				then = localName(member)
			}
		}
		if then == "" {
			return ""
		}
		if decl.SourceImplied || decl.Source == nil {
			return "then " + then
		}
		return "first " + endName(decl.Source) + " then " + then
	}
	return ""
}

// expansion is what a walk is drawing above the element at hand: each element
// on the path down to it and each type those elements are typed by. An element
// reached again through its own typing shows what it declares itself and is
// noted, rather than unfolded without end; the depth bound stops everything else.
type expansion map[*symbols.Symbol]bool

// enter marks sym and its declared types as being expanded, returning what
// leave undoes. A type of sym already being expanded above is returned as well,
// and then sym alone is marked: the walk shows its own members and no inherited one.
func (r *Renderer) enter(path expansion, sym *symbols.Symbol) (recursive *symbols.Symbol, added []*symbols.Symbol) {
	types := r.drawnTypes(sym)
	for _, typ := range types {
		if path[typ] {
			recursive, types = typ, nil
			break
		}
	}
	for _, elem := range append(slices.Clone(types), sym) {
		if !path[elem] {
			path[elem] = true
			added = append(added, elem)
		}
	}
	return recursive, added
}

func leave(path expansion, added []*symbols.Symbol) {
	for _, elem := range added {
		delete(path, elem)
	}
}

// recursionNote says why an element typed by what is being expanded above it
// shows only what it declares itself.
func recursionNote(typ *symbols.Symbol) string {
	return fmt.Sprintf("recursive through %s; inherited members not shown", localName(typ))
}

// effectiveMembers returns the elements a containment walk shows beneath an
// element: the members it declares in its own body, in declaration order, then
// those it inherits from its definitions and from the features it redefines or
// subsets (its effective features, KerML Type::feature), source by source in
// declaration order. A redefining member stands in for the one it redefines,
// in its place, and the own members declared after it follow it there, so
// refining a part in a usage body does not move it. The connectors a definition
// declares without a name come along with its named members. A variant is a
// choice, not a feature of what the variation types, and a member the standard
// library declares stays out: an attribute typed by a library quantity does not
// unfold into it.
func (r *Renderer) effectiveMembers(sym *symbols.Symbol) []*symbols.Symbol {
	own := r.containedMembers(sym)
	if sym == nil {
		return nil
	}
	standsIn := r.standIns(sym, own)
	inherited := r.inheritedMembers(sym, own, standsIn)
	at := make(map[*symbols.Symbol]int, len(inherited))
	for i, member := range inherited {
		if standIn := standsIn[member]; standIn != nil {
			if _, ok := at[standIn]; !ok {
				at[standIn] = i
			}
		}
	}
	// Own members by the inherited slot they follow: -1 before every inherited
	// member, otherwise the slot of the last redefining member declared before them.
	follow := map[int][]*symbols.Symbol{}
	slot := -1
	for _, member := range own {
		if i, ok := at[member]; ok {
			slot = i
			continue
		}
		follow[slot] = append(follow[slot], member)
	}
	out := make([]*symbols.Symbol, 0, len(own)+len(inherited))
	seen := make(map[*symbols.Symbol]bool, len(own)+len(inherited))
	emit := func(member *symbols.Symbol) {
		if !seen[member] {
			seen[member] = true
			out = append(out, member)
		}
	}
	for _, member := range follow[-1] {
		emit(member)
	}
	for i, member := range inherited {
		if standIn := standsIn[member]; standIn != nil {
			member = standIn
		}
		emit(member)
		for _, member := range follow[i] {
			emit(member)
		}
	}
	return out
}

// declares reports whether member is declared in sym's own body. Its scope says so where
// Owner does not: an annotation body resolved against its metadata definition is owned by it.
func declares(sym, member *symbols.Symbol) bool {
	return sym != nil && member != nil && sym.Scope != nil && member.OwnerScope == sym.Scope
}

// standIns maps each inherited feature an own member masks (KerML 7.4.7), by clause or by
// parameter position, to that member; a redefinition masking nothing stands in for none.
func (r *Renderer) standIns(sym *symbols.Symbol, own []*symbols.Symbol) map[*symbols.Symbol]*symbols.Symbol {
	out := map[*symbols.Symbol]*symbols.Symbol{}
	for _, member := range own {
		for _, base := range r.model.MaskingRedefinedFeatures(member) {
			if !declares(sym, base) && out[base] == nil {
				out[base] = member
			}
		}
	}
	return out
}

// inheritedMembers returns the members sym inherits that a containment walk shows, source
// by source in declaration order, the ones an own member masks (standsIn) kept in place.
func (r *Renderer) inheritedMembers(sym *symbols.Symbol, own []*symbols.Symbol, standsIn map[*symbols.Symbol]*symbols.Symbol) []*symbols.Symbol {
	seen := make(map[*symbols.Symbol]bool, len(own))
	for _, member := range own {
		seen[member] = true
	}
	shown := map[*symbols.Symbol]bool{}
	for _, member := range r.model.MembersOf(sym) {
		// A feature sym's own notation implies (a transition's link) is its own, and no content a tree draws.
		if r.model.ImpliedMemberNamed(sym, r.model.EffectiveNameOf(member)) == member {
			continue
		}
		if member != sym && !seen[member] && !declares(sym, member) && member.IsFeature() && !semantics.IsVariant(member) &&
			r.contentKind(member) && !r.libraryDeclared(member) {
			shown[member] = true
		}
	}
	var out []*symbols.Symbol
	add := func(member *symbols.Symbol) {
		if !seen[member] {
			seen[member] = true
			out = append(out, member)
		}
	}
	for _, source := range r.model.MemberSources(sym) {
		if source == sym || source.Scope == nil {
			continue
		}
		anonymous := map[*symbols.Symbol]bool{}
		for _, member := range source.Scope.AnonymousMembers() {
			anonymous[member] = true
		}
		for _, member := range r.containedMembers(source) {
			if shown[member] || standsIn[member] != nil || (anonymous[member] && !r.libraryDeclared(member)) {
				add(member)
			}
		}
	}
	for _, member := range r.model.MembersOfIncludingRedefined(sym) {
		if shown[member] || standsIn[member] != nil {
			add(member)
		}
	}
	return out
}

// containedMembers returns what an element declares in its own body, in
// declaration order. A reference member is anonymous, so the two member lists
// a scope keeps are merged by source position rather than concatenated.
func (r *Renderer) containedMembers(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil || sym.Scope == nil {
		return nil
	}
	var out []*symbols.Symbol
	seen := map[*symbols.Symbol]bool{}
	for _, list := range [][]*symbols.Symbol{sym.Scope.Members(), sym.Scope.AnonymousMembers()} {
		for _, member := range list {
			if member == sym || seen[member] || member.Implied() || !r.contentKind(member) {
				continue
			}
			seen[member] = true
			out = append(out, member)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].DeclSpan.Offset < out[j].DeclSpan.Offset })
	return out
}

// contentKind reports whether a member is model content a rendering shows, as
// against what only describes a picture of it or its migration: a view's `render`
// members, the DiagramLayout annotations and the migration's markers.
// Ordinary metadata on an element is content.
func (r *Renderer) contentKind(sym *symbols.Symbol) bool {
	if !containedKind(sym) {
		return false
	}
	// A `#M` prefix is drawn in its element's heading («#M part def»), not as a member.
	if sym.IsPrefixMetadata() {
		return false
	}
	if sym.Kind == symbols.SymbolRenderingUsage && sym.OwnerScope != nil {
		if owner := sym.OwnerScope.Owner(); owner != nil && semantics.IsView(owner) {
			return false
		}
	}
	return !r.model.IsLayoutAnnotation(sym) && !r.model.IsMigrationAnnotation(sym)
}

// containedKind reports whether a member is an element of the model a rendering
// shows, as against the annotations and bookkeeping declarations that carry no
// structure: documentation, comments, aliases and the ends of a connect clause,
// which are shown as the connection itself.
func containedKind(sym *symbols.Symbol) bool {
	if sym.Name == "" && semantics.IsFlowPayload(sym) {
		// The payload an `of T` clause implies is the flow's typing, not a nested member.
		return false
	}
	switch sym.Kind {
	case symbols.SymbolComment, symbols.SymbolDocumentation, symbols.SymbolTextualRepresentation,
		symbols.SymbolAlias, symbols.SymbolDependency, symbols.SymbolRelationship,
		symbols.SymbolConnectorEnd, symbols.SymbolUnknown:
		return false
	}
	return true
}

// detailWith adds a note to a node's detail, keeping what it already said.
func detailWith(detail, note string) string {
	if detail == "" {
		return note
	}
	return detail + ", " + note
}

// declValue is the value a usage is bound to, as the notation writes it
// after the `=`, or "" when it declares none: the expression spelled out, or
// its source text for a form (an invocation, a constructor) nothing spells.
func (r *Renderer) declValue(sym *symbols.Symbol) string {
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || usage.Value == nil {
		return ""
	}
	if text := expressionText(usage.Value); text != "" {
		return text
	}
	return r.nodeText(sym.Origin().Doc, usage.Value)
}
