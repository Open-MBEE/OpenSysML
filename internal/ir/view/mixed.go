package view

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// renderMixed combines structural, behavioral, case and tree nodes on one canvas.
func (r *Renderer) renderMixed(view *symbols.Symbol, exposed []*symbols.Symbol, out *Rendering) {
	w := &mixedWalk{r: r, view: view, ids: &nodeIDs{}, out: out,
		nodes: map[*symbols.Symbol]*Node{}, seen: map[*symbols.Symbol]bool{},
		cases:           &caseWalk{r: r, view: view, ids: nil, drawn: map[*symbols.Symbol]*Node{}, occurrences: map[*symbols.Symbol][]*Node{}, roleCase: map[*Node]*Node{}, out: out, deferIncludes: true},
		structureOwners: map[*symbols.Symbol]bool{}, deferredMembers: map[*symbols.Symbol][]*symbols.Symbol{},
		behaviors: map[*Node]bool{}, memberEdged: map[*symbols.Symbol]bool{}, pinned: map[*symbols.Symbol]declaredPin{}}
	w.cases.ids = w.ids
	for _, elem := range exposed {
		w.render(elem, true, nil)
	}
	w.renderStructures()
	w.cases.resolveIncludedCases()
	w.rememberCaseNodes()
	w.membershipEdges()
	w.referenceEdges()
	rerank(out.Roots)
}

// mixedWalk tracks the nodes and deferred structural work of one mixed rendering.
type mixedWalk struct {
	r               *Renderer
	view            *symbols.Symbol
	ids             *nodeIDs
	out             *Rendering
	nodes           map[*symbols.Symbol]*Node
	order           []*symbols.Symbol
	seen            map[*symbols.Symbol]bool
	cases           *caseWalk
	structures      []*mixedStructure
	structureOwners map[*symbols.Symbol]bool
	structureOrder  []*symbols.Symbol
	deferredMembers map[*symbols.Symbol][]*symbols.Symbol
	// behaviors are the nodes the state and action renderers built, whose
	// children are a behavior's body, drawn in that diagram's own notation.
	behaviors map[*Node]bool
	// memberEdged marks each member whose membership membershipEdges drew.
	memberEdged map[*symbols.Symbol]bool
	// pinned are the ports a structure declares and draws as pins; each has its place in
	// order, as a member drawn as a node has.
	pinned map[*symbols.Symbol]declaredPin
	// last is the edge drawn last, an edge of a pin included: the one the next edge of a
	// pin follows. edges is how many edges the rendering had when last was read.
	last  *EdgeData
	edges int
}

// lastEdge is the edge drawn last, an edge of a pin included, nil when none is drawn yet.
func (w *mixedWalk) lastEdge() *EdgeData {
	if n := len(w.out.Edges); n != w.edges {
		w.last, w.edges = followed(w.out.Edges[n-1]), n
	}
	return w.last
}

// pinEdge keeps edge, which ends at the pin port, with the pin, in its place after the
// edge drawn last.
func (w *mixedWalk) pinEdge(port *Port, edge EdgeData) {
	kept := &PortEdge{Edge: edge, After: w.lastEdge()}
	port.Relationships = append(port.Relationships, kept)
	w.last = &kept.Edge
}

// mixedStructure records a structure queued for the interconnection builder.
type mixedStructure struct {
	sym    *symbols.Symbol
	parent *Node
	index  int
	placed bool
}

// render dispatches one symbol to its mixed-view node builder.
func (w *mixedWalk) render(sym *symbols.Symbol, exposed bool, parent *Node) {
	if sym == nil {
		return
	}
	if mixedStructural(sym) {
		if node := w.nodes[sym]; node != nil {
			w.seen[sym] = true
			w.attachBuiltStructure(node, parent)
			return
		}
	}
	if w.seen[sym] {
		if exposed && mixedStructural(sym) && !w.queued(sym) {
			// Walked as an exposed structure's member, it is exposed itself too.
			w.queueStructure(sym, parent)
		}
		return
	}
	w.seen[sym] = true

	if sym.Kind == symbols.SymbolPackage || sym.Kind == symbols.SymbolNamespace {
		node := w.packageNode(sym, exposed)
		w.remember(sym, node)
		w.append(node, parent)
		for _, member := range w.traversedMembers(sym) {
			w.render(member, false, node)
		}
		return
	}

	if caseFamily(sym) {
		w.renderCase(sym, exposed, parent)
		return
	}

	if stateLike(sym) {
		if node := w.r.renderState(w.view, sym, w.ids, w.out, w.remember); node != nil {
			w.remember(sym, node)
			w.behaviors[node] = true
			w.append(node, parent)
		}
		return
	}
	if behaviorKind(sym.Kind) {
		if node, ok := w.r.renderAction(w.view, sym, w.ids, w.out, w.remember); ok {
			w.remember(sym, node)
			w.behaviors[node] = true
			w.append(node, parent)
			for _, member := range w.traversedMembers(sym) {
				w.render(member, false, node)
			}
		}
		return
	}
	if w.r.drawsConnector(sym) || mixedStructural(sym) {
		w.queueStructure(sym, parent)
		return
	}

	node := w.r.treeNodeShallow(treeWalk{view: w.view, ids: w.ids, path: expansion{}, out: w.out}, sym, nil, exposed)
	w.remember(sym, node)
	w.append(node, parent)
	for _, member := range w.traversedMembers(sym) {
		w.render(member, false, node)
	}
}

// nestedCalc reports whether a member is a calc usage nested in a behavior's
// body as a step of its own, not a directed or result parameter drawn as a pin.
func nestedCalc(member *symbols.Symbol) bool {
	usage, ok := member.Decl.(*ast.Usage)
	return ok && member.Kind == symbols.SymbolCalcUsage && usage.Direction == ast.DirNone && !usage.IsResult
}

// renderCase draws a case family through the case walk under parent, marks the
// members that walk absorbed as seen, and renders the rest beside it.
func (w *mixedWalk) renderCase(sym *symbols.Symbol, exposed bool, parent *Node) {
	w.cases.container = parent
	w.cases.render(sym, exposed, nil)
	w.cases.container = nil
	w.rememberCaseNodes()
	for _, member := range w.r.containedMembers(sym) {
		if semantics.IsActorUsage(member) || semantics.IsSubjectUsage(member) || semantics.IsObjectiveUsage(member) {
			w.seen[member] = true
		} else if isReferencedIncludedCase(member) {
			w.seen[member] = true
		}
	}
	for _, member := range w.traversedMembers(sym) {
		w.render(member, false, parent)
	}
}

// traversedMembers lists the members mixedWalk.render visits under sym: of a
// behavior, the nested calcs alone, which its action graph draws no node for.
func (w *mixedWalk) traversedMembers(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil || stateLike(sym) {
		return nil
	}
	if behaviorKind(sym.Kind) {
		var calcs []*symbols.Symbol
		for _, member := range w.r.containedMembers(sym) {
			if nestedCalc(member) {
				calcs = append(calcs, member)
			}
		}
		return calcs
	}
	members := w.r.containedMembers(sym)
	if !caseFamily(sym) {
		return members
	}
	traversed := make([]*symbols.Symbol, 0, len(members))
	for _, member := range members {
		if semantics.IsActorUsage(member) || semantics.IsSubjectUsage(member) ||
			semantics.IsObjectiveUsage(member) || isReferencedIncludedCase(member) {
			continue
		}
		traversed = append(traversed, member)
	}
	return traversed
}

// packageNode creates the shared package cluster for a mixed view.
func (w *mixedWalk) packageNode(sym *symbols.Symbol, exposed bool) *Node {
	name := localName(sym)
	if exposed {
		name = w.r.notationName(sym)
	}
	node := &Node{ID: w.ids.take(), Kind: declKind(sym), Name: name,
		NameSynthesized: w.r.model.NameSynthesized(sym), Type: w.r.headType(sym),
		Typings: w.r.headTypings(sym), Origin: symbolOrigin(sym),
		Geometry: w.r.geometryOf(w.view, sym, w.out)}
	w.r.typeRole(node, sym)
	w.r.dress(w.view, sym, node, w.out)
	return node
}

// queueStructure defers a feature subtree to the interconnection builder.
func (w *mixedWalk) queueStructure(sym *symbols.Symbol, parent *Node) {
	entry := &mixedStructure{sym: sym, parent: parent}
	if !w.r.drawsConnector(sym) {
		entry.placed = true
		if parent == nil {
			entry.index = len(w.out.Roots)
			w.out.Roots = append(w.out.Roots, nil)
		} else {
			entry.index = len(parent.Children)
			parent.Children = append(parent.Children, nil)
		}
	}
	w.structures = append(w.structures, entry)
	w.walkStructureMembers(sym)
}

// queued reports whether sym is already queued for the interconnection builder.
func (w *mixedWalk) queued(sym *symbols.Symbol) bool {
	for _, entry := range w.structures {
		if entry.sym == sym {
			return true
		}
	}
	return false
}

// walkStructureMembers collects structural descendants into the shared node map.
func (w *mixedWalk) walkStructureMembers(sym *symbols.Symbol) {
	if !w.structureOwners[sym] {
		w.structureOwners[sym] = true
		w.structureOrder = append(w.structureOrder, sym)
	}
	for _, member := range w.r.containedMembers(sym) {
		if w.seen[member] {
			continue
		}
		switch {
		case w.r.drawsConnector(member):
			w.seen[member] = true
		case mixedStructural(member):
			w.seen[member] = true
			w.walkStructureMembers(member)
		default:
			w.deferredMembers[sym] = append(w.deferredMembers[sym], member)
		}
	}
}

// discoverDeferredStructureMembers finds structures and connectors behind deferred members.
func (w *mixedWalk) discoverDeferredStructureMembers() {
	queued := map[*symbols.Symbol]bool{}
	for _, entry := range w.structures {
		queued[entry.sym] = true
	}
	visited := map[*symbols.Symbol]bool{}
	var discover func(*symbols.Symbol)
	discover = func(sym *symbols.Symbol) {
		if sym == nil || visited[sym] {
			return
		}
		visited[sym] = true
		switch {
		case w.r.drawsConnector(sym):
			if !queued[sym] {
				w.structures = append(w.structures, &mixedStructure{sym: sym})
				queued[sym] = true
			}
			w.seen[sym] = true
		case mixedStructural(sym):
			if !w.structureOwners[sym] {
				if !queued[sym] {
					w.structures = append(w.structures, &mixedStructure{sym: sym})
					queued[sym] = true
				}
				w.walkStructureMembers(sym)
			}
			for _, member := range w.deferredMembers[sym] {
				discover(member)
			}
		default:
			for _, member := range w.traversedMembers(sym) {
				discover(member)
			}
		}
	}
	for i := 0; i < len(w.structureOrder); i++ {
		for _, member := range w.deferredMembers[w.structureOrder[i]] {
			discover(member)
		}
	}
}

// renderStructures builds all queued feature subtrees in one shared-ID pass.
func (w *mixedWalk) renderStructures() {
	if len(w.structures) == 0 {
		return
	}
	w.discoverDeferredStructureMembers()
	exposed := make([]*symbols.Symbol, len(w.structures))
	for i, entry := range w.structures {
		exposed[i] = entry.sym
	}
	temp := &Rendering{drawn: w.out.drawn}
	members, pins := w.r.renderInterconnectionWithIDs(w.view, exposed, temp, w.ids, true)
	var index func(*symbols.Symbol)
	index = func(sym *symbols.Symbol) {
		node := members[sym]
		if pin, pinned := pins[sym]; pinned && node == nil && w.nodes[sym] == nil {
			if _, known := w.pinned[sym]; !known {
				w.pinned[sym] = pin
				w.order = append(w.order, sym)
			}
			return
		}
		if node == nil || w.nodes[sym] != nil {
			return
		}
		w.remember(sym, node)
		w.seen[sym] = true
		for _, member := range w.r.containedMembers(sym) {
			index(member)
		}
	}
	for _, entry := range w.structures {
		index(entry.sym)
	}
	adopted := w.renderDeferredStructureMembers(members, w.structureOrder)
	roots := map[*Node]bool{}
	for _, root := range temp.Roots {
		roots[root] = true
	}
	for _, entry := range w.structures {
		node := members[entry.sym]
		if !entry.placed || node == nil || !roots[node] {
			continue
		}
		if entry.parent == nil {
			w.out.Roots[entry.index] = node
		} else {
			entry.parent.Children[entry.index] = node
		}
	}
	w.removeStructuralSlots(adopted)
	w.out.Edges = append(w.out.Edges, temp.Edges...)
	w.out.Notes = append(w.out.Notes, temp.Notes...)
	w.out.Notices = append(w.out.Notices, temp.Notices...)
	w.out.depthCut += temp.depthCut
}

// renderDeferredStructureMembers attaches members after their structural owners are indexed,
// and is the owner node each member's node now hangs from.
func (w *mixedWalk) renderDeferredStructureMembers(members map[*symbols.Symbol]*Node, owners []*symbols.Symbol) map[*Node]*Node {
	adopted := map[*Node]*Node{}
	for _, sym := range owners {
		owner := members[sym]
		if owner == nil {
			continue
		}
		for _, member := range w.deferredMembers[sym] {
			w.render(member, false, owner)
		}
		if collapsed(owner) {
			// A collapsed owner draws nothing beneath it, so a member drawn elsewhere stays there.
			continue
		}
		w.adoptMembers(sym, owner, members, adopted)
	}
	return adopted
}

// adoptMembers orders owner's children as sym declares its members, the children that are
// no member of it after them, and records owner as the place of each member's node.
func (w *mixedWalk) adoptMembers(sym *symbols.Symbol, owner *Node, members map[*symbols.Symbol]*Node, adopted map[*Node]*Node) {
	existingChildren := append([]*Node(nil), owner.Children...)
	var children []*Node
	directMembers := map[*Node]bool{}
	for _, member := range w.r.containedMembers(sym) {
		if w.r.drawsConnector(member) {
			continue
		}
		node := members[member]
		if node == nil {
			node = w.nodes[member]
		}
		if pin, pinned := w.pinned[member]; pinned && pin.node == owner {
			pin.port().AfterChild = lastChildID(children)
		}
		if node != nil && !directMembers[node] {
			children = append(children, node)
			directMembers[node] = true
			adopted[node] = owner
		}
	}
	for _, child := range existingChildren {
		if !directMembers[child] {
			children = append(children, child)
		}
	}
	owner.Children = children
}

// removeStructuralSlots drops the temporary structural placeholders, and every
// placement of an adopted node other than the one under its owner.
func (w *mixedWalk) removeStructuralSlots(adopted map[*Node]*Node) {
	compact := func(parent *Node, nodes []*Node) []*Node {
		out := nodes[:0]
		for _, node := range nodes {
			if owner, ok := adopted[node]; node != nil && (!ok || owner == parent) {
				out = append(out, node)
			}
		}
		return out
	}
	var walk func(*Node)
	walk = func(node *Node) {
		node.Children = compact(node, node.Children)
		for _, child := range node.Children {
			walk(child)
		}
	}
	w.out.Roots = compact(nil, w.out.Roots)
	for _, root := range w.out.Roots {
		walk(root)
	}
}

// mixedStructural reports symbols rendered through the interconnection builder:
// the structures (a case's subject among them), and the constraints bound to their values.
func mixedStructural(sym *symbols.Symbol) bool {
	if semantics.IsSubjectUsage(sym) {
		return true
	}
	switch sym.Kind {
	case symbols.SymbolPartDef, symbols.SymbolPartUsage, symbols.SymbolItemDef, symbols.SymbolItemUsage,
		symbols.SymbolPortDef, symbols.SymbolPortUsage, symbols.SymbolConnectionDef, symbols.SymbolConnectionUsage,
		symbols.SymbolInterfaceDef, symbols.SymbolInterfaceUsage, symbols.SymbolAllocationDef, symbols.SymbolAllocationUsage,
		symbols.SymbolConstraintDef, symbols.SymbolConstraintUsage:
		return true
	}
	return false
}

// append attaches a shared node beneath its parent or to the rendering roots.
func (w *mixedWalk) append(node, parent *Node) {
	if parent == nil {
		w.out.Roots = append(w.out.Roots, node)
		return
	}
	parent.Children = append(parent.Children, node)
}

// attachBuiltStructure places an indexed feature without duplicating it.
func (w *mixedWalk) attachBuiltStructure(node, parent *Node) {
	siblings := w.out.Roots
	if parent != nil {
		siblings = parent.Children
	}
	for _, sibling := range siblings {
		if sibling == node {
			return
		}
	}
	w.append(node, parent)
}

// remember indexes one semantic symbol and its shared node.
func (w *mixedWalk) remember(sym *symbols.Symbol, node *Node) {
	if sym == nil || node == nil || w.nodes[sym] != nil {
		return
	}
	w.nodes[sym] = node
	w.order = append(w.order, sym)
}

// rememberCaseNodes indexes case-specific nodes over generic feature nodes.
func (w *mixedWalk) rememberCaseNodes() {
	for _, sym := range w.cases.order {
		node := w.cases.drawn[sym]
		if node == nil {
			continue
		}
		if w.nodes[sym] == nil {
			w.remember(sym, node)
		} else {
			w.nodes[sym] = node
		}
	}
}

func (w *mixedWalk) nodesFor(sym *symbols.Symbol) []*Node {
	if sym == nil {
		return nil
	}
	if occurrences := w.cases.occurrences[sym]; len(occurrences) > 0 {
		return occurrences
	}
	if node := w.nodes[sym]; node != nil {
		return []*Node{node}
	}
	return nil
}

// ownedWithin reports whether sym is declared in namespace, at any depth.
func ownedWithin(sym, namespace *symbols.Symbol) bool {
	for owner := sym.Owner(); owner != nil; owner = owner.Owner() {
		if owner == namespace {
			return true
		}
	}
	return false
}

func referenceTargetNode(sym *symbols.Symbol) ast.Node {
	if usage := caseUsage(sym); usage != nil {
		if reference := usage.ReferenceSubsetting(); reference != nil {
			return reference.Target
		}
	}
	return nil
}

func referenceQualifiedName(target ast.Node) *ast.QualifiedName {
	switch target := target.(type) {
	case *ast.QualifiedName:
		return target
	case *ast.FeatureReference:
		return target.Name
	}
	return nil
}

func (w *mixedWalk) qualifyingReferenceCase(from, to *symbols.Symbol, reference ast.Node) *Node {
	qn := referenceQualifiedName(reference)
	if from == nil || qn == nil || len(qn.Parts) < 2 || w.r.resolver == nil {
		return nil
	}
	prefix := &ast.QualifiedName{Global: qn.Global, Parts: qn.Parts[:len(qn.Parts)-1]}
	sym, ok := w.r.resolver.ResolveQualified(from.OwnerScope, prefix)
	if !ok || !caseFamily(sym) {
		return nil
	}
	caseNode := w.cases.drawn[sym]
	if caseNode == nil {
		return nil
	}
	for _, occurrence := range w.cases.occurrences[to] {
		if w.cases.roleCase[occurrence] == caseNode {
			return caseNode
		}
	}
	return nil
}

// followed is edge as the membership drawn after it names it: by what tells it from the
// rendering's other edges, its ends, its kind and where it was declared.
func followed(edge Edge) *EdgeData {
	return &EdgeData{From: edge.From, To: edge.To, FromPort: edge.FromPort, ToPort: edge.ToPort, Kind: edge.Kind, Origin: edge.Origin}
}

// Follows reports whether the edge of a pin comes right after edge in the rendering's order.
func (m *PortEdge) Follows(edge EdgeData) bool {
	after := m.After
	return after != nil && edge.From == after.From && edge.To == after.To && edge.FromPort == after.FromPort &&
		edge.ToPort == after.ToPort && edge.Kind == after.Kind && edge.Origin == after.Origin
}

// membershipEdges draws one edge, with memberEdge's glyph, from an owner's node to each
// member nested in it; behavior bodies, case roles and parameters keep their own notation.
func (w *mixedWalk) membershipEdges() {
	drawn := map[*Node]*symbols.Symbol{}
	for _, sym := range w.order {
		if node := w.nodes[sym]; node != nil && drawn[node] == nil {
			drawn[node] = sym
		}
	}
	pinned := map[*Port]*symbols.Symbol{}
	for sym, pin := range w.pinned {
		pinned[pin.port()] = sym
	}
	m := &membershipWalk{w: w, drawn: drawn, pinned: pinned}
	for _, root := range w.out.Roots {
		m.walk(root, false)
	}
}

// lastChildID places a pin among children now in declaration order, the deferred members
// among them: after the last one before it, "" before every child.
func lastChildID(children []*Node) string {
	if n := len(children); n > 0 {
		return children[n-1].ID
	}
	return ""
}

// membershipWalk draws the membership edges of a mixed view: drawn is the symbol each node
// was first drawn for, pinned the member each pin stands for.
type membershipWalk struct {
	w      *mixedWalk
	drawn  map[*Node]*symbols.Symbol
	pinned map[*Port]*symbols.Symbol
}

func (m *membershipWalk) walk(node *Node, inBehavior bool) {
	w := m.w
	owner, inBehavior := m.drawn[node], inBehavior || w.behaviors[node]
	draws := owner != nil && !inBehavior && !caseNodeKind(node.Kind)
	m.pins(node, "", draws)
	for _, child := range node.Children {
		member := m.drawn[child]
		if draws && member != nil && declaredUnder(owner, member) && !parameterSymbol(node, child) {
			edge := Edge{From: node.ID, To: child.ID, Origin: symbolOrigin(member),
				Route: w.r.routeOf(w.view, member, w.out), Style: w.r.styleOf(w.view, member, w.out)}
			w.r.memberEdge(member, &edge)
			w.out.Edges = append(w.out.Edges, edge)
			w.memberEdged[member] = true
		}
		m.walk(child, inBehavior)
		m.pins(node, child.ID, draws)
	}
}

// pins places the memberships of the ports node pins right after its child of that ID,
// before every child for "". A node that draws no membership of a child draws no port's.
func (m *membershipWalk) pins(node *Node, afterChild string, draws bool) {
	w := m.w
	for i := range node.Ports {
		membership := node.Ports[i].Membership
		if membership == nil || !pinnedAfter(node, &node.Ports[i], afterChild) {
			continue
		}
		if !draws {
			node.Ports[i].Membership = nil
			continue
		}
		membership.After = w.lastEdge()
		w.last = &membership.Edge
		if member := m.pinned[&node.Ports[i]]; member != nil {
			w.memberEdged[member] = true
		}
	}
}

// pinnedAfter reports whether port is declared right after node's child of that ID; a port
// declared after a child the node no longer has comes before every child, which is "".
func pinnedAfter(node *Node, port *Port, afterChild string) bool {
	after := port.AfterChild
	if after == afterChild {
		return true
	}
	return afterChild == "" && !slices.ContainsFunc(node.Children, func(child *Node) bool { return child.ID == after })
}

// referenceEdges adds typing, specialization, perform and exhibit links between drawn nodes.
// One ending at a port drawn as a pin is kept with the pin.
func (w *mixedWalk) referenceEdges() {
	seen := map[string]bool{}
	add := func(from, to *symbols.Symbol, kind EdgeKind, label string, decl *symbols.Symbol, reference ast.Node, id string) {
		sources, targets := w.nodesFor(from), w.nodesFor(to)
		source, sourcePinned := w.pinned[from]
		target, targetPinned := w.pinned[to]
		sourcePinned, targetPinned = sourcePinned && len(sources) == 0, targetPinned && len(targets) == 0
		if sourcePinned || targetPinned {
			var starts []string
			end, holder := "", (*Port)(nil)
			if targetPinned {
				end, holder = target.port().ID, target.port()
			} else if node := w.nodes[to]; node != nil {
				end = node.ID
			}
			if sourcePinned {
				starts, holder = []string{source.port().ID}, source.port()
			} else {
				for _, node := range sources {
					if node != nil && !slices.Contains(starts, node.ID) {
						starts = append(starts, node.ID)
					}
				}
			}
			for _, start := range starts {
				key := start + "\x00" + end + "\x00" + kind.String() + "\x00" + label
				if end == "" || seen[key] {
					continue
				}
				seen[key] = true
				w.pinEdge(holder, EdgeData{From: start, To: end, Kind: kind, Label: label, Origin: symbolOrigin(decl), ElementID: id,
					Route: w.relationshipRoute(kind, decl, to), Style: w.r.edgeDress(w.view, decl, start, end, w.out)})
				if w.out.drawn != nil {
					w.out.drawn.note(decl, true)
				}
			}
			return
		}
		if len(sources) == 0 || len(targets) == 0 {
			return
		}
		perCaseTargets := 0
		for _, target := range targets {
			if w.cases.roleCase[target] != nil {
				perCaseTargets++
			}
		}
		var qualifier *Node
		if perCaseTargets > 1 {
			qualifier = w.qualifyingReferenceCase(from, to, reference)
		}
		drawnSources := map[string]bool{}
		emitted := false
		for _, source := range sources {
			if source == nil || drawnSources[source.ID] {
				continue
			}
			drawnSources[source.ID] = true
			targetsForSource := targets
			if perCaseTargets <= 1 {
				targetsForSource = []*Node{w.nodes[to]}
			} else {
				owner := w.cases.roleCase[source]
				if owner == nil {
					owner = qualifier
				}
				if owner != nil {
					targetsForSource = nil
					for _, target := range targets {
						if w.cases.roleCase[target] == owner {
							targetsForSource = append(targetsForSource, target)
						}
					}
				}
			}
			for _, target := range targetsForSource {
				if target == nil {
					continue
				}
				key := source.ID + "\x00" + target.ID + "\x00" + kind.String() + "\x00" + label
				if seen[key] {
					continue
				}
				seen[key] = true
				w.out.Edges = append(w.out.Edges, Edge{From: source.ID, To: target.ID, Kind: kind,
					Label: label, Origin: symbolOrigin(decl), ElementID: id, Route: w.relationshipRoute(kind, decl, to),
					Style: w.r.edgeDress(w.view, decl, source.ID, target.ID, w.out)})
				emitted = true
			}
		}
		if emitted && w.out.drawn != nil {
			w.out.drawn.note(decl, true)
		}
	}

	for _, sym := range w.order {
		specialLabel, specialKind := "", EdgeReference
		if usage := caseUsage(sym); usage != nil {
			switch {
			case usage.IsPerformedAction():
				specialLabel, specialKind = "«perform»", EdgePerform
			case usage.IsExhibitedState():
				specialLabel, specialKind = "«exhibit»", EdgeExhibit
			}
		}
		if sym.Kind.IsFeature() && specialLabel == "" {
			for _, target := range w.r.drawnTypes(sym) {
				if target.Kind.IsDefinition() {
					add(sym, target, EdgeTyping, "", sym, nil, w.r.typingID(sym, target))
				}
			}
		}
		for _, rel := range viewRelationshipsOf(sym) {
			if rel == nil || rel.Kind != ast.RelSpecializes {
				continue
			}
			if target := w.r.model.RelationshipTarget(sym, rel); target != nil {
				add(sym, target, EdgeSpecialization, "", sym, nil, w.r.relationshipID(sym, rel))
			}
		}
		if kind, ref, ok := statedReference(sym); ok && sym.Owner() != nil {
			if target, resolved := w.r.resolveEnd(sym.OwnerScope, ref); resolved {
				add(sym.Owner(), target, kind, "«"+kind.String()+"»", sym, ref, "")
			}
		}
		if semantics.IsView(sym) && sym.Scope != nil {
			for _, imp := range sym.Scope.Imports() {
				if imp == nil || !imp.IsExpose || imp.Imported == nil {
					continue
				}
				// A view exposing a namespace it is nested in is shown by the nesting.
				if target, resolved := w.r.resolver.ImportTarget(sym.Scope, imp); resolved && target != nil && !ownedWithin(sym, target) {
					add(sym, target, EdgeExpose, exposeLabel(imp), sym, imp.Imported, w.r.importID(sym, imp))
				}
			}
		}
		if specialLabel != "" {
			target := w.r.model.ReferencedFeature(sym)
			if target != nil {
				add(sym, target, specialKind, specialLabel, sym, referenceTargetNode(sym), "")
				continue
			}
			for _, rel := range viewRelationshipsOf(sym) {
				if rel == nil || rel.Kind != ast.RelTyping && rel.Kind != ast.RelReferences {
					continue
				}
				if target := w.r.model.RelationshipTarget(sym, rel); target != nil {
					add(sym, target, specialKind, specialLabel, sym, rel.Target, "")
					break
				}
			}
		}
	}
}

// relationshipRoute is the route of an edge decl states to target: a Route about decl, or,
// once decl's membership edge took that, a Route about decl naming target, as in a tree.
func (w *mixedWalk) relationshipRoute(kind EdgeKind, decl, target *symbols.Symbol) []Point {
	if w.memberEdged[decl] && (kind == EdgeTyping || kind == EdgeSpecialization) {
		return w.r.specializationRouteOf(w.view, decl, target, w.out)
	}
	return w.r.routeOf(w.view, decl, w.out)
}
