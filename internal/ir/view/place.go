package view

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Drawn is what one rendering of a view draws: the elements it positions as
// nodes and those it steers as edges, by their declarations; a member drawn as
// an owner's — the start or done a body inherits — by the owner as well.
type Drawn struct {
	nodes, edges map[ast.Node]bool
	steered      map[Origin]bool                // origins of the edges a plain Route steers
	lanes        map[Origin][]DrawnLane         // origins of the performers drawn as swimlanes
	generalEdged map[Origin]bool                // origins of the elements whose edge to a general a Route naming it steers
	inherited    map[Origin]map[string]bool     // owner origin -> local names of the members drawn as its own
	members      map[ast.Node]map[ast.Node]bool // member decl -> owner decls it is drawn as a member of
	memberEdges  map[ast.Node]map[ast.Node]bool // member decl -> owner decls an edge is drawn for it as a member of
	generals     map[ast.Node]map[ast.Node]bool // element decl -> decls of the generals it is drawn with an edge to
	nestedIn     map[string]string              // node id -> qualified name of the nested view that drew it
	exposedEdges map[Origin]bool                // origins of the relationships the rendered view exposes, drawn as edges
	edgeViews    map[Origin]string              // origin of an association line -> qualified name of the nested view that drew it, "" for the rendered view
	readIn       map[drawnIn]bool               // what each view of the rendering, the rendered one or one nested in it, drew
	membersIn    map[drawnMemberIn]bool         // the members each of those views drew as an owner's
	applied      map[*semantics.LayoutSite]bool // the Layout and Style annotations the rendering read, each as about the element it names
	dots         map[drawnIn]bool               // what each of those views drew as an n-ary dot and its segments
}

// drawnIn is one element a view drew as a node or as an edge, by their declarations.
type drawnIn struct {
	view, elem ast.Node
	edge       bool
}

// Node reports whether the rendering draws sym as a node a Layout positions.
func (d *Drawn) Node(sym *symbols.Symbol) bool {
	return d != nil && sym != nil && d.nodes[sym.Decl]
}

// MemberNode reports whether the rendering draws sym as a node of owner's: one
// element inherited by many bodies is drawn once per body, and a Layout naming
// it as one inheriting owner's positions that body's alone. One naming it as
// the declaring owner's positions every body's, as a member the rendering draws
// as no owner's in particular is drawn for every owner.
func (d *Drawn) MemberNode(owner, sym *symbols.Symbol) bool {
	if d == nil || sym == nil {
		return false
	}
	owners, ok := d.members[sym.Decl]
	if !ok || owner != nil && sym.Owner() != nil && sym.Owner().Decl == owner.Decl {
		return d.Node(sym)
	}
	return owner != nil && owners[owner.Decl]
}

// MemberEdge reports whether the rendering draws an edge for sym as a member of owner's,
// steered by the Route naming it as that owner's, as MemberNode reports of its node.
func (d *Drawn) MemberEdge(owner, sym *symbols.Symbol) bool {
	if d == nil || sym == nil {
		return false
	}
	owners, ok := d.memberEdges[sym.Decl]
	if !ok || owner != nil && sym.Owner() != nil && sym.Owner().Decl == owner.Decl {
		return d.Edge(sym)
	}
	return owner != nil && owners[owner.Decl]
}

// NodePerOwner reports whether the rendering draws sym as a node once for each owner having it.
func (d *Drawn) NodePerOwner(sym *symbols.Symbol) bool {
	if d == nil || sym == nil {
		return false
	}
	_, ok := d.members[sym.Decl]
	return ok
}

// EdgePerOwner reports whether the rendering draws sym's edge once for each owner having it.
func (d *Drawn) EdgePerOwner(sym *symbols.Symbol) bool {
	if d == nil || sym == nil {
		return false
	}
	_, ok := d.memberEdges[sym.Decl]
	return ok
}

// noteMemberEdge records that an edge is drawn for member as owner's.
func (d *Drawn) noteMemberEdge(owner, member *symbols.Symbol) {
	if d == nil || owner == nil || member == nil || owner.Decl == nil || member.Decl == nil {
		return
	}
	owners, ok := d.memberEdges[member.Decl]
	if !ok {
		owners = map[ast.Node]bool{}
		d.memberEdges[member.Decl] = owners
	}
	owners[owner.Decl] = true
}

func newDrawn() *Drawn {
	return &Drawn{nodes: map[ast.Node]bool{}, edges: map[ast.Node]bool{}, steered: map[Origin]bool{}, lanes: map[Origin][]DrawnLane{}, generalEdged: map[Origin]bool{},
		inherited: map[Origin]map[string]bool{}, members: map[ast.Node]map[ast.Node]bool{}, memberEdges: map[ast.Node]map[ast.Node]bool{}, generals: map[ast.Node]map[ast.Node]bool{}, nestedIn: map[string]string{}, exposedEdges: map[Origin]bool{},
		edgeViews: map[Origin]string{}, applied: map[*semantics.LayoutSite]bool{}, readIn: map[drawnIn]bool{}, dots: map[drawnIn]bool{}, membersIn: map[drawnMemberIn]bool{}}
}

// Steers reports whether a plain Route about the element declared at origin
// steers the edge of kind drawn for it: its membership edge, or its own edge
// to a general when no membership edge took the Route (relationshipRoute); the
// edge to a general drawn beside a membership edge has none an edit writes yet.
func (d *Drawn) Steers(origin Origin, kind EdgeKind) bool {
	if d == nil || !d.steered[origin] {
		return false
	}
	return !(kind == EdgeTyping || kind == EdgeSpecialization) || !d.generalEdged[origin]
}

// Inherits reports whether the rendering drew the member named name as the
// element at owner's own, placed by a Layout about owner's name and its.
func (d *Drawn) Inherits(owner Origin, name string) bool {
	return d != nil && d.inherited[declared(owner)][name]
}

// declared is origin without the name span, which a behavior view's node does not carry.
func declared(origin Origin) Origin {
	origin.Name = Origin{}.Name
	return origin
}

// DrawnLane is one swimlane a rendering draws for a performer: the nodes it is drawn in,
// outermost first.
type DrawnLane struct {
	Holders []Origin
}

// Lanes are the swimlanes a rendering draws for performer. A Layout about the performer
// places the first of them, drawn or folded away; the others are drawn around their nodes.
func (d *Drawn) Lanes(performer *symbols.Symbol) []DrawnLane {
	if d == nil || performer == nil {
		return nil
	}
	return d.lanes[nodeOrigin(performer.DocName, performer.Decl)]
}

// noteLane records a swimlane of performer drawn in holders, outermost first.
func (d *Drawn) noteLane(performer Origin, holders []*Node) {
	if d == nil {
		return
	}
	lane := DrawnLane{Holders: make([]Origin, len(holders))}
	for i, holder := range holders {
		lane.Holders[i] = holder.Origin
	}
	d.lanes[performer] = append(d.lanes[performer], lane)
}

// noteSteered records that a plain Route about elem steers an edge drawn for it.
func (d *Drawn) noteSteered(elem *symbols.Symbol) {
	if d != nil && elem != nil && elem.Decl != nil {
		d.steered[elem.Origin()] = true
	}
}

// noteGeneralEdged records that elem's edge to a general follows a Route
// naming that general, not a plain Route about elem.
func (d *Drawn) noteGeneralEdged(elem *symbols.Symbol) {
	if d != nil && elem != nil && elem.Decl != nil {
		d.generalEdged[elem.Origin()] = true
	}
}

// noteNestedView records that the nested view named view drew nodes and all under them,
// but for those a view nested in it drew: its body is the one whose annotations they read.
func (d *Drawn) noteNestedView(view string, nodes []*Node) {
	if d == nil {
		return
	}
	for _, node := range nodes {
		if _, ok := d.nestedIn[node.ID]; !ok {
			d.nestedIn[node.ID] = view
			d.noteNestedView(view, node.Children)
		}
	}
}

// noteExposedEdge records that the rendered view exposes rel and draws it as edges, read from its own body.
func (d *Drawn) noteExposedEdge(rel *symbols.Symbol) {
	if d != nil && rel != nil && rel.Decl != nil {
		d.exposedEdges[rel.Origin()] = true
	}
}

// noteEdgeView records that the view named view, "" for the rendered one, drew the association
// line of def: the view whose body states the line's Route.
func (d *Drawn) noteEdgeView(def *symbols.Symbol, view string) {
	if d == nil || def == nil || def.Decl == nil {
		return
	}
	if _, ok := d.edgeViews[def.Origin()]; !ok {
		d.edgeViews[def.Origin()] = view
	}
}

// EdgeView is the qualified name of the view that drew the association line declared at origin,
// "" for the rendered view; ok is false for an edge that is no association line.
func (d *Drawn) EdgeView(origin Origin) (view string, ok bool) {
	if d == nil {
		return "", false
	}
	view, ok = d.edgeViews[origin]
	return view, ok
}

// noteIn records that view, the rendered one or one nested in it, drew elem reading its own body.
func (d *Drawn) noteIn(view, elem *symbols.Symbol, asEdge bool) {
	if d != nil && view != nil && elem != nil && view.Decl != nil && elem.Decl != nil {
		d.readIn[drawnIn{view.Decl, elem.Decl, asEdge}] = true
	}
}

// drawnMemberIn is one member a view drew as owner's, by their declarations.
type drawnMemberIn struct{ view, owner, member ast.Node }

// noteMemberIn records that view, the rendered one or one nested in it, drew member as owner's.
func (d *Drawn) noteMemberIn(view, owner, member *symbols.Symbol) {
	if d != nil && view != nil && owner != nil && member != nil {
		d.membersIn[drawnMemberIn{view.Decl, owner.Decl, member.Decl}] = true
	}
}

// MemberNodeIn reports whether view, the rendered one or one nested in it, drew sym as a node
// of owner's reading its own body: what a Layout in its body naming sym as owner's positions.
func (d *Drawn) MemberNodeIn(view, owner, sym *symbols.Symbol) bool {
	return d != nil && view != nil && owner != nil && sym != nil && d.membersIn[drawnMemberIn{view.Decl, owner.Decl, sym.Decl}]
}

// Applied reports whether the rendering read site, a Layout or a Style about one element, for a
// node or an edge it drew: one it did not read changes nothing of the rendering when edited.
func (d *Drawn) Applied(site *semantics.LayoutSite) bool {
	return d != nil && d.applied[site]
}

// noteDot records that view drew elem as an n-ary dot with a segment to each end.
func (d *Drawn) noteDot(view, elem *symbols.Symbol) {
	if d != nil && view != nil && elem != nil && view.Decl != nil && elem.Decl != nil {
		d.dots[drawnIn{view.Decl, elem.Decl, true}] = true
	}
}

// Dot reports whether view, the rendered one or one nested in it, drew sym as an n-ary dot and
// its segments, which no Route steers.
func (d *Drawn) Dot(view, sym *symbols.Symbol) bool {
	return d != nil && view != nil && sym != nil && d.dots[drawnIn{view.Decl, sym.Decl, true}]
}

// NodeIn reports whether view, the rendered one or one nested in it, drew sym as a node a
// Layout in view's body positions.
func (d *Drawn) NodeIn(view, sym *symbols.Symbol) bool {
	return d != nil && view != nil && sym != nil && d.readIn[drawnIn{view.Decl, sym.Decl, false}]
}

// EdgeIn reports whether view, the rendered one or one nested in it, drew sym as an edge a
// Route in view's body steers.
func (d *Drawn) EdgeIn(view, sym *symbols.Symbol) bool {
	return d != nil && view != nil && sym != nil && d.readIn[drawnIn{view.Decl, sym.Decl, true}]
}

// NestedView is the qualified name of the nested view that drew the node with id, "" when
// the rendered view drew it itself.
func (d *Drawn) NestedView(id string) string {
	if d == nil {
		return ""
	}
	return d.nestedIn[id]
}

// noteInherited records that the member named name is drawn as owner's own.
func (d *Drawn) noteInherited(owner *symbols.Symbol, name string) {
	if d == nil || owner == nil || owner.Decl == nil {
		return
	}
	at := declared(owner.Origin())
	names, ok := d.inherited[at]
	if !ok {
		names = map[string]bool{}
		d.inherited[at] = names
	}
	names[name] = true
}

// Edge reports whether the rendering draws sym as an edge a Route steers.
func (d *Drawn) Edge(sym *symbols.Symbol) bool {
	return d != nil && sym != nil && d.edges[sym.Decl]
}

// Specialization reports whether the rendering draws an edge from sym to
// general for the specialization, typing or subsetting sym states: the edge a
// Route about sym naming general steers.
func (d *Drawn) Specialization(sym, general *symbols.Symbol) bool {
	return d != nil && sym != nil && general != nil && d.generals[sym.Decl][general.Decl]
}

// noteSpecialization records that the rendering drew an edge from elem to general.
func (d *Drawn) noteSpecialization(elem, general *symbols.Symbol) {
	if d == nil || elem == nil || general == nil || elem.Decl == nil || general.Decl == nil {
		return
	}
	generals, ok := d.generals[elem.Decl]
	if !ok {
		generals = map[ast.Node]bool{}
		d.generals[elem.Decl] = generals
	}
	generals[general.Decl] = true
}

// note records that the rendering drew elem; a nil Drawn collects nothing.
func (d *Drawn) note(elem *symbols.Symbol, asEdge bool) {
	if d == nil || elem == nil || elem.Decl == nil {
		return
	}
	if asEdge {
		d.edges[elem.Decl] = true
	} else {
		d.nodes[elem.Decl] = true
	}
}

// noteMember records that the rendering drew member as owner's.
func (d *Drawn) noteMember(owner, member *symbols.Symbol) {
	if d == nil || owner == nil || member == nil || owner.Decl == nil || member.Decl == nil {
		return
	}
	d.note(member, false)
	owners, ok := d.members[member.Decl]
	if !ok {
		owners = map[ast.Node]bool{}
		d.members[member.Decl] = owners
	}
	owners[owner.Decl] = true
}

// DrawnIn renders view and reports what the rendering draws: the elements a
// Layout or Route stated in the view's body can apply to. A view that does
// not render is the error Render gives.
func (r *Renderer) DrawnIn(view *symbols.Symbol) (*Drawn, error) {
	drawn := newDrawn()
	if _, err := r.render(view, drawn, true); err != nil {
		return nil, err
	}
	return drawn, nil
}

// NodesOf renders view and counts the nodes it draws of sym; 0 for a view that does not render.
func (r *Renderer) NodesOf(view, sym *symbols.Symbol) int {
	rendering, err := r.render(view, newDrawn(), true)
	if err != nil || rendering == nil || sym == nil {
		return 0
	}
	n, origin := 0, declared(sym.Origin())
	for _, node := range drawioNodes(rendering.Roots) {
		if declared(node.Origin) == origin {
			n++
		}
	}
	return n
}

// LoneNodeOf reports whether view draws one node of sym and draws it as no owner's in particular:
// every annotation naming sym, through whatever path, is then about that node.
func (r *Renderer) LoneNodeOf(view, sym *symbols.Symbol) bool {
	drawn := newDrawn()
	rendering, err := r.render(view, drawn, true)
	if err != nil || rendering == nil || sym == nil {
		return false
	}
	n, origin := 0, declared(sym.Origin())
	for _, node := range drawioNodes(rendering.Roots) {
		if declared(node.Origin) == origin {
			n++
		}
	}
	return n == 1 && !rendering.owned[sym.Decl] && len(drawn.members[sym.Decl]) == 0
}

// DrawnExposed renders elements in the kind asked for, as RenderExposed does for a
// pseudo-view, and reports what the rendering draws: what an inline Layout applies to there.
func (r *Renderer) DrawnExposed(exposed []*symbols.Symbol, kind Kind) (*Drawn, error) {
	drawn := newDrawn()
	if _, err := r.renderExposed(exposed, kind, "", drawn); err != nil {
		return nil, err
	}
	return drawn, nil
}

// draws reports how a rendering of kind shows sym: as a node a Layout positions,
// as an edge a Route steers, or not at all. The answer is the classification the
// renderer of that kind draws by.
func (r *Renderer) draws(kind Kind, sym *symbols.Symbol) (node, edge bool) {
	if sym == nil {
		return false, false
	}
	switch kind {
	case KindTree:
		return r.contentKind(sym), false
	case KindInterconnection:
		return featureLike(sym), r.drawsConnector(sym)
	case KindState:
		return stateLike(sym), isTransition(sym) || sym.Kind == symbols.SymbolSuccessionUsage
	case KindAction:
		return actionLike(sym), sym.Kind == symbols.SymbolSuccessionUsage || isFlowUsage(sym)
	case KindRequirement, KindDefinition:
		return generalNodeKind(r, sym), false
	case KindPackage:
		return sym.Kind == symbols.SymbolPackage, false
	case KindSequence:
		return lifelineLike(sym) && !behaviorLike(sym), isFlowUsage(sym)
	case KindCase:
		if caseFamily(sym) {
			return !isReferencedIncludedCase(sym), isIncludedCase(sym) || hasCaseOwner(sym)
		}
		role := caseRole(sym)
		return role, role
	case KindMixed:
		role := caseRole(sym)
		return featureLike(sym) || stateLike(sym) || actionLike(sym) ||
				(caseFamily(sym) && !isReferencedIncludedCase(sym)) || role || r.contentKind(sym),
			r.drawsConnector(sym) || isTransition(sym) || sym.Kind == symbols.SymbolSuccessionUsage || isFlowUsage(sym) ||
				isIncludedCase(sym) || (caseFamily(sym) && hasCaseOwner(sym)) || role || r.mixedReferenceEdge(sym)
	}
	return false, false
}

// hasCaseOwner reports whether sym is nested beneath a case-family symbol.
func hasCaseOwner(sym *symbols.Symbol) bool {
	for owner := sym.Owner(); owner != nil; owner = owner.Owner() {
		if caseFamily(owner) {
			return true
		}
	}
	return false
}

// mixedReferenceEdge reports whether sym contributes a reference between drawn nodes.
func (r *Renderer) mixedReferenceEdge(sym *symbols.Symbol) bool {
	if sym.Kind.IsFeature() {
		for _, target := range r.drawnTypes(sym) {
			if target.Kind.IsDefinition() {
				return true
			}
		}
	}
	for _, rel := range viewRelationshipsOf(sym) {
		if rel != nil && rel.Kind == ast.RelSpecializes && r.model.RelationshipTarget(sym, rel) != nil {
			return true
		}
	}
	if usage := caseUsage(sym); usage != nil && (usage.IsPerformedAction() || usage.IsExhibitedState()) {
		if r.model.ReferencedFeature(sym) != nil {
			return true
		}
		for _, rel := range viewRelationshipsOf(sym) {
			if rel == nil || rel.Kind != ast.RelTyping && rel.Kind != ast.RelReferences {
				continue
			}
			if r.model.RelationshipTarget(sym, rel) != nil {
				return true
			}
		}
	}
	return false
}

// DrawsSpecializationAnywhere reports whether some rendering draws an edge from
// sym to general: the tree draws one for each specialization, typing or
// subsetting between two elements it draws as nodes.
func (r *Renderer) DrawsSpecializationAnywhere(sym, general *symbols.Symbol) bool {
	if sym == nil || general == nil || !r.contentKind(sym) || !r.contentKind(general) {
		return false
	}
	for _, rel := range semantics.RelationshipsOf(sym) {
		if rel == nil || rel.Target == nil {
			continue
		}
		if _, _, ok := structuralEdgeKind(rel.Kind); !ok {
			continue
		}
		if target, resolved := r.generalizationTarget(sym, rel); resolved && target.Decl == general.Decl {
			return true
		}
	}
	return false
}

// DrawsAnywhere reports whether some rendering kind draws sym as a node and
// whether some draws it as an edge: what an annotation applying in every view
// can position.
func (r *Renderer) DrawsAnywhere(sym *symbols.Symbol) (node, edge bool) {
	for _, kind := range Kinds() {
		n, e := r.draws(kind, sym)
		node, edge = node || n, edge || e
	}
	return node, edge
}

// EdgePerOwner reports whether a rendering draws sym's edge once for each owner having it,
// as a case rendering draws a case's role: what a Route in no view steers owner by owner.
func EdgePerOwner(sym *symbols.Symbol) bool {
	return caseRole(sym) && caseFamily(sym.Owner())
}

// caseRole reports whether sym is a role a case rendering draws beside its case: an
// actor, the subject or the objective.
func caseRole(sym *symbols.Symbol) bool {
	return semantics.IsActorUsage(sym) || semantics.IsSubjectUsage(sym) || semantics.IsObjectiveUsage(sym)
}

// stateLike reports whether a state rendering draws sym as a node: a state
// machine, a state or a region.
func stateLike(sym *symbols.Symbol) bool {
	return sym.Kind == symbols.SymbolStateDef || sym.Kind == symbols.SymbolStateUsage
}

// isTransition reports whether sym is a named transition, an action usage a
// state rendering draws as an edge rather than a node.
func isTransition(sym *symbols.Symbol) bool {
	_, ok := sym.Decl.(*ast.TransitionMember)
	return ok
}

// actionLike reports whether an action rendering draws sym as a node: an action
// or calculation, or one of the control nodes of its flow.
func actionLike(sym *symbols.Symbol) bool {
	switch sym.Kind {
	case symbols.SymbolActionDef, symbols.SymbolCalcDef, symbols.SymbolCalcUsage:
		return true
	}
	return sym.Kind.IsActionUsage() && !isTransition(sym)
}
