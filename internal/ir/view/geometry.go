package view

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Point is one position on a rendering's canvas, in pixels from the top-left
// corner, y increasing downward.
type Point struct {
	X, Y float64
}

// Geometry is where a DiagramLayout::Layout draws a node; HasSize says Width and
// Height were given, Hidden what its show… switches leave out, unclipped.
type Geometry struct {
	X, Y          float64
	Width, Height float64
	// Unplaced marks a Layout stating no x and y, one that only folds or hides
	// and leaves the node for the form to lay out.
	Unplaced  bool
	HasSize   bool
	Collapsed bool
	Hidden    semantics.HiddenParts
}

// geometryFromLayout is the Geometry a resolved Layout gives.
func geometryFromLayout(l *semantics.Layout) *Geometry {
	return &Geometry{X: l.X, Y: l.Y, Width: l.Width, Height: l.Height, Unplaced: l.Unplaced, HasSize: l.HasSize, Collapsed: l.Collapsed, Hidden: l.Hidden}
}

// placed reports whether g positions its node; a nil or fold-only Geometry does not.
func (g *Geometry) placed() bool {
	return g != nil && !g.Unplaced
}

// centre is the middle of the geometry, its corner when it has no size.
func (g *Geometry) centre() Point {
	if !g.HasSize {
		return Point{X: g.X, Y: g.Y}
	}
	return Point{X: g.X + g.Width/2, Y: g.Y + g.Height/2}
}

// Canvas is the drawing surface a view states with DiagramLayout::Canvas: its
// unit, and its extent when HasSize.
type Canvas struct {
	Unit          string
	Width, Height float64
	HasSize       bool
}

// Style is how a DiagramLayout::Style draws a node or edge: "#RRGGBB" colours,
// a line width and font size in points; an empty field is the drawing style's.
type Style struct {
	Fill, Line, Text string
	LineWidth        float64
	Font             string
	FontSize         float64
	Bold, Italic     bool
}

// styleFromSemantics is the Style a resolved Style annotation gives.
func styleFromSemantics(s *semantics.Style) *Style {
	return &Style{Fill: s.Fill, Line: s.Line, LineWidth: s.LineWidth, Text: s.Text, Font: s.Font, FontSize: s.FontSize, Bold: s.Bold, Italic: s.Italic}
}

// Note is a note box drawn on the canvas, from a DiagramLayout::Note: its text,
// the node it is anchored to (or the edge, by its end nodes; neither for one
// free on the surface), the top-left corner of its box and its size when HasSize.
// Origin is where the Note annotation is stated: one annotation `about` several
// elements yields a Note per element, all of one Origin, drawn as one box.
type Note struct {
	Text          string
	Anchor        string
	EdgeFrom      string
	EdgeTo        string
	X, Y          float64
	Width, Height float64
	HasSize       bool
	Origin        Origin
}

// Picture is a DiagramLayout::Picture drawn on the canvas: its file as the view
// states it, the view's directory ("" in no file), its box, alt text, and z-order.
type Picture struct {
	Location      string
	Dir           string
	X, Y          float64
	Width, Height float64
	Alt           string
	Above         bool
	// Origin is where the Picture annotation was declared.
	Origin Origin
}

// Path is the picture's file as a path from the working directory: Location
// under Dir, or Location itself when it is absolute or Dir is unknown.
func (p Picture) Path() string {
	if p.Dir == "" || filepath.IsAbs(p.Location) {
		return p.Location
	}
	return filepath.Join(p.Dir, filepath.FromSlash(p.Location))
}

// picturesOf adds to out the Pictures drawn on view in declaration order, each located
// from the file stating it; one that does not read is noticed.
func (r *Renderer) picturesOf(view *symbols.Symbol, out *Rendering) {
	out.Pictures = append(out.Pictures, r.statedPictures(view, out)...)
}

// undrawnPicturesOf notices the Pictures view states when out is of a kind
// that draws none, a table or a sequence, so they are not silently dropped.
func (r *Renderer) undrawnPicturesOf(view *symbols.Symbol, out *Rendering) {
	if pictures := r.statedPictures(view, out); len(pictures) > 0 {
		out.Notices = append(out.Notices, pictureNotice(pictures, fmt.Sprintf("%s %s rendering draws no picture", out.Kind.article(), out.Kind)))
	}
}

// statedPictures reads the Pictures view states, in order, each located from
// the file stating it; one that does not read is noticed on out.
func (r *Renderer) statedPictures(view *symbols.Symbol, out *Rendering) []Picture {
	var pictures []Picture
	out.PictureGuard = r.pictureGuard
	for _, site := range r.model.PicturesOf(view) {
		r.noteLayoutProblems(site, view, out)
		if site.Picture == nil {
			continue
		}
		p := site.Picture
		dir := source.Dir(r.model.SourceFileOf(site.Origin()))
		pictures = append(pictures, Picture{Location: p.Location, Dir: dir, X: p.X, Y: p.Y, Width: p.Width, Height: p.Height, Alt: p.Alt, Above: p.Above, Origin: site.Origin()})
	}
	return pictures
}

// styleOf is the Style colouring elem in view (nil view: inline Style only),
// nil when none does; a Style that does not read as one is noticed.
func (r *Renderer) styleOf(view, elem *symbols.Symbol, out *Rendering) *Style {
	site, ok := r.model.StyleOf(view, elem)
	if !ok {
		return nil
	}
	r.noteLayoutProblems(site, elem, out)
	if site.Style == nil {
		return nil
	}
	s := site.Style
	return styleFromSemantics(s)
}

// notesOf adds to out the Notes annotating elem in view, anchored to the node
// with ID anchor (empty: free on the canvas); one that does not read is noticed.
func (r *Renderer) notesOf(view, elem *symbols.Symbol, anchor string, out *Rendering) {
	for _, site := range r.model.NotesOf(view, elem) {
		r.noteLayoutProblems(site, elem, out)
		if site.Note == nil {
			continue
		}
		n := site.Note
		out.Notes = append(out.Notes, Note{Text: n.Text, Anchor: anchor, X: n.X, Y: n.Y, Width: n.Width, Height: n.Height, HasSize: n.HasSize, Origin: site.Origin()})
	}
}

// edgeNotesOf adds to out the Notes annotating elem in view, anchored to the
// edge from one node to another.
func (r *Renderer) edgeNotesOf(view, elem *symbols.Symbol, from, to string, out *Rendering) {
	before := len(out.Notes)
	r.notesOf(view, elem, "", out)
	for i := before; i < len(out.Notes); i++ {
		out.Notes[i].EdgeFrom, out.Notes[i].EdgeTo = from, to
	}
}

// edgeDress is the Style of the edge elem from one node to another in view,
// adding the Notes anchored to it.
func (r *Renderer) edgeDress(view, elem *symbols.Symbol, from, to string, out *Rendering) *Style {
	r.edgeNotesOf(view, elem, from, to, out)
	return r.styleOf(view, elem, out)
}

// declaredEdgeDress is edgeDress for the edge lowered from decl, declared under elem.
func (r *Renderer) declaredEdgeDress(view, elem *symbols.Symbol, decl ast.Node, from, to string, out *Rendering) *Style {
	sym, ok := r.model.SymbolDeclaring(documentScope(elem), decl)
	if !ok {
		return nil
	}
	return r.edgeDress(view, sym, from, to, out)
}

// symbolEdgeDress is edgeDress for the edge sym declares, nil for no symbol.
func (r *Renderer) symbolEdgeDress(view, sym *symbols.Symbol, from, to string, out *Rendering) *Style {
	if sym == nil {
		return nil
	}
	return r.edgeDress(view, sym, from, to, out)
}

// dress gives node the Style of elem in view and adds the Notes anchored to it.
func (r *Renderer) dress(view, elem *symbols.Symbol, node *Node, out *Rendering) *Node {
	node.Style = r.styleOf(view, elem, out)
	r.notesOf(view, elem, node.ID, out)
	return node
}

// declaredDress is dress for the node lowered from decl, declared under elem.
func (r *Renderer) declaredDress(view, elem *symbols.Symbol, decl ast.Node, node *Node, out *Rendering) *Node {
	sym, ok := r.model.SymbolDeclaring(documentScope(elem), decl)
	if !ok {
		return node
	}
	return r.dress(view, sym, node, out)
}

// geometryOf is the Geometry positioning elem in view (nil view: inline Layout
// only), nil when none does; a Layout that does not read as geometry is noticed.
func (r *Renderer) geometryOf(view, elem *symbols.Symbol, out *Rendering) *Geometry {
	out.drawn.note(elem, false)
	out.drawn.noteIn(view, elem, false)
	site, ok := r.model.LayoutOf(view, elem)
	return r.siteGeometry(site, ok, elem, out)
}

// geometryUnder is geometryOf for a member owner declares, drawn in owner's node: a Layout naming
// it through another usage of the nodes owner is drawn in is not about it.
func (r *Renderer) geometryUnder(view, owner, elem *symbols.Symbol, out *Rendering) *Geometry {
	if owner == nil {
		return r.geometryOf(view, elem, out)
	}
	out.drawn.note(elem, false)
	out.drawn.noteIn(view, elem, false)
	out.noteOwned(elem)
	site, ok := r.model.LayoutThrough(view, out.ownersTo(owner), elem)
	return r.siteGeometry(site, ok, elem, out)
}

func (r *Renderer) siteGeometry(site *semantics.LayoutSite, ok bool, elem *symbols.Symbol, out *Rendering) *Geometry {
	if !ok {
		return nil
	}
	r.noteLayoutProblems(site, elem, out)
	if site.Layout == nil {
		return nil
	}
	return geometryFromLayout(site.Layout)
}

// memberGeometryOf is the Geometry positioning, in view, the member owner has
// under name — the `start` or `done` a body inherits rather than declares —
// through a Layout naming it as owner's (`about Acquire::start`).
func (r *Renderer) memberGeometryOf(view, owner *symbols.Symbol, name string, out *Rendering) *Geometry {
	if owner == nil {
		return nil
	}
	member, found := r.model.LookupMember(owner, name)
	if found {
		out.drawn.noteMember(owner, member)
		out.drawn.noteMemberIn(view, owner, member)
	}
	out.drawn.noteInherited(owner, nameText(name)) // as a drawn cell spells it
	site, ok := r.model.MemberLayoutThrough(view, out.ownersTo(owner), name)
	if !ok {
		return nil
	}
	if found {
		// The Layout may name the member as a general's of owner: it places this node.
		out.drawn.noteMember(r.model.MemberLayoutOwner(site, member), member)
	}
	r.noteLayoutProblems(site, owner, out)
	if site.Layout == nil {
		return nil
	}
	return geometryFromLayout(site.Layout)
}

// memberDress gives node the Style of, and adds the Notes anchored to, the
// member owner has under name in view, resolved as memberGeometryOf resolves
// its Layout.
func (r *Renderer) memberDress(view, owner *symbols.Symbol, name string, node *Node, out *Rendering) {
	if owner == nil {
		return
	}
	if style := r.memberStyleOf(view, owner, name, false, out); style != nil {
		node.Style = style
	}
	r.memberNotesOf(view, owner, name, node.ID, out)
}

// memberStyleOf is the Style of the member owner has under name in view: the one naming
// it as owner's, else the declaring owner's; nil when none is stated. It colours the
// member's edge when asEdge, else its node.
func (r *Renderer) memberStyleOf(view, owner *symbols.Symbol, name string, asEdge bool, out *Rendering) *Style {
	site, ok := r.model.MemberStyleThrough(view, out.ownersTo(owner), name)
	if !ok {
		return nil
	}
	if member, found := r.model.LookupMember(owner, name); found {
		// The Style may name the member as a general's of owner: it colours this one.
		if via := r.model.MemberLayoutOwner(site, member); asEdge {
			out.drawn.noteMemberEdge(via, member)
		} else {
			out.drawn.noteMember(via, member)
		}
	}
	r.noteLayoutProblems(site, owner, out)
	s := site.Style
	if s == nil {
		return nil
	}
	return styleFromSemantics(s)
}

// memberNotesOf adds to out the Notes about the member owner has under name in
// view, anchored to anchor: those naming it as owner's, and the declaring
// owner's — not one naming it as another inheriting owner's.
func (r *Renderer) memberNotesOf(view, owner *symbols.Symbol, name, anchor string, out *Rendering) {
	for _, site := range r.model.MemberNotesThrough(view, out.ownersTo(owner), name) {
		r.noteLayoutProblems(site, owner, out)
		if n := site.Note; n != nil {
			out.Notes = append(out.Notes, Note{Text: n.Text, Anchor: anchor, X: n.X, Y: n.Y, Width: n.Width, Height: n.Height, HasSize: n.HasSize, Origin: site.Origin()})
		}
	}
}

// routeOf is the waypoints the edge declared as elem follows in view, nil when
// no Route annotation gives any, resolved as geometryOf resolves a Layout.
func (r *Renderer) routeOf(view, elem *symbols.Symbol, out *Rendering) []Point {
	out.drawn.noteSteered(elem)
	return r.unsteeredRoute(view, elem, out)
}

// memberRouteOf is the waypoints the edge drawn for member under owner follows in
// view: by the Route naming member as owner's, as inheritedGeometryOf places its node.
func (r *Renderer) memberRouteOf(view, owner, member *symbols.Symbol, out *Rendering) []Point {
	if !r.hasMember(owner, member) {
		return r.routeOf(view, member, out)
	}
	out.drawn.noteSteered(member)
	out.drawn.note(member, true)
	out.drawn.noteMemberEdge(owner, member)
	site, ok := r.model.MemberRouteOf(view, owner, member.Name)
	if !ok {
		return nil
	}
	out.drawn.noteMemberEdge(r.model.MemberLayoutOwner(site, member), member)
	return r.routePoints(site, member, out)
}

// unsteeredRoute is the waypoints a Route about elem states while the edges
// drawn for elem cannot follow them; elem is not marked steered, so a round
// trip refuses to reroute it instead of writing a Route nothing follows.
func (r *Renderer) unsteeredRoute(view, elem *symbols.Symbol, out *Rendering) []Point {
	out.drawn.note(elem, true)
	out.drawn.noteIn(view, elem, true)
	site, ok := r.model.RouteOf(view, elem)
	if !ok {
		return nil
	}
	return r.routePoints(site, elem, out)
}

// dotRoute is unsteeredRoute for elem drawn in view as an n-ary dot, which an edit refuses to route.
func (r *Renderer) dotRoute(view, elem *symbols.Symbol, out *Rendering) []Point {
	out.drawn.noteDot(view, elem)
	return r.unsteeredRoute(view, elem, out)
}

// specializationRouteOf is the waypoints the edge drawn from elem to general,
// for the specialization, typing or subsetting elem states, follows in view:
// those of a Route about elem naming general, nil when none gives any.
func (r *Renderer) specializationRouteOf(view, elem, general *symbols.Symbol, out *Rendering) []Point {
	out.drawn.noteSpecialization(elem, general)
	out.drawn.noteGeneralEdged(elem)
	site, ok := r.model.SpecializationRouteOf(view, elem, general)
	if !ok {
		return nil
	}
	return r.routePoints(site, elem, out)
}

// routePoints is the waypoints a Route site about elem binds, nil when it
// reads none; its problems are noticed on out.
func (r *Renderer) routePoints(site *semantics.LayoutSite, elem *symbols.Symbol, out *Rendering) []Point {
	r.noteLayoutProblems(site, elem, out)
	if site.Route == nil {
		return nil
	}
	route := make([]Point, 0, len(site.Route.Points))
	for _, p := range site.Route.Points {
		route = append(route, Point{X: p.X, Y: p.Y})
	}
	return route
}

// declaredRouteOf is the route of the edge lowered from decl, a transition,
// succession or flow declared under elem; nil when decl declares no element.
func (r *Renderer) declaredRouteOf(view, elem *symbols.Symbol, decl ast.Node, out *Rendering) []Point {
	edge, ok := r.model.SymbolDeclaring(documentScope(elem), decl)
	if !ok {
		return nil
	}
	return r.symbolRouteOf(view, edge, out)
}

// symbolRouteOf is the route of the edge the symbol edge declares, nil for no symbol.
func (r *Renderer) symbolRouteOf(view, edge *symbols.Symbol, out *Rendering) []Point {
	if edge == nil {
		return nil
	}
	if !annotatable(edge) {
		return r.unsteeredRoute(view, edge, out)
	}
	return r.routeOf(view, edge, out)
}

// annotatable reports whether an annotation can be stated about sym at all: in a view's
// body by its qualified name, or in its own body where its production admits one.
func annotatable(sym *symbols.Symbol) bool {
	if sym == nil || sym.Decl == nil {
		return false
	}
	if qualifiedName(sym) {
		return true
	}
	edge, isEdge := sym.Decl.(*ast.SuccessionEdge)
	if !isEdge || sym.OwnerScope == nil || sym.OwnerScope.Node() == nil {
		return true
	}
	return ast.SuccessionAdmitsBody(sym.OwnerScope.Node(), edge)
}

// qualifiedName reports whether sym and every owner up to its document declare a name.
func qualifiedName(sym *symbols.Symbol) bool {
	if !sym.Named() {
		return false
	}
	for scope := sym.OwnerScope; scope != nil && scope.Owner() != nil; scope = scope.Owner().OwnerScope {
		if !scope.Owner().Named() {
			return false
		}
	}
	return true
}

// declaredNameSynthesized reports whether a migration made up the name of the
// element decl declares under elem, as declaredRouteOf finds that element.
func (r *Renderer) declaredNameSynthesized(elem *symbols.Symbol, decl ast.Node) bool {
	sym, ok := r.model.SymbolDeclaring(documentScope(elem), decl)
	return ok && r.model.NameSynthesized(sym)
}

// declaredStandIn reports whether a migration made up the element decl
// declares under elem for no element of its source.
func (r *Renderer) declaredStandIn(elem *symbols.Symbol, decl ast.Node) bool {
	sym, ok := r.model.SymbolDeclaring(documentScope(elem), decl)
	return ok && r.model.StandIn(sym)
}

// declaredSymbol is the element decl declares under elem, nil when it declares none.
func (r *Renderer) declaredSymbol(elem *symbols.Symbol, decl ast.Node) *symbols.Symbol {
	sym, ok := r.model.SymbolDeclaring(documentScope(elem), decl)
	if !ok {
		return nil
	}
	return sym
}

// declaredGeometryOf is the Geometry of the node lowered from decl, a state,
// region or action node declared under elem; nil when decl declares no element.
func (r *Renderer) declaredGeometryOf(view, elem *symbols.Symbol, decl ast.Node, out *Rendering) *Geometry {
	node, ok := r.model.SymbolDeclaring(documentScope(elem), decl)
	if !ok {
		return nil
	}
	return r.geometryOf(view, node, out)
}

// inherits reports whether owner draws member as one it inherits — a part of
// its type, a state of its definition — rather than one it declares.
func (r *Renderer) inherits(owner, member *symbols.Symbol) bool {
	return r.hasMember(owner, member) && member.Owner().Decl != owner.Decl
}

// inheritedBy is the owner a node drawn for member under owner is placed as a member
// of, zero when owner declares member or knows it by no name.
func (r *Renderer) inheritedBy(owner, member *symbols.Symbol) Origin {
	if !r.inherits(owner, member) {
		return Origin{}
	}
	return symbolOrigin(owner)
}

// hasMember reports whether owner knows member by its name, declared or inherited:
// a Layout naming it as owner's then places the node drawn under owner.
func (r *Renderer) hasMember(owner, member *symbols.Symbol) bool {
	if owner == nil || member == nil || member.Owner() == nil || member.Name == "" {
		return false
	}
	found, ok := r.model.LookupMember(owner, member.Name)
	return ok && found.Decl == member.Decl
}

// inheritedGeometryOf is the Geometry of member drawn under owner's node: the Layout
// naming it as owner's — not one naming it as another inheritor's — else member's own.
func (r *Renderer) inheritedGeometryOf(view, owner, member *symbols.Symbol, out *Rendering) *Geometry {
	if r.inherits(owner, member) {
		return r.memberGeometryOf(view, owner, member.Name, out)
	}
	if r.hasMember(owner, member) {
		// One owner declares is placed by the Layouts naming it as owner's, never an inheritor's.
		out.drawn.note(member, false)
		out.drawn.noteIn(view, member, false)
		out.noteOwned(member)
		site, ok := r.model.MemberLayoutThrough(view, out.ownersTo(owner), member.Name)
		return r.siteGeometry(site, ok, member, out)
	}
	return r.geometryUnder(view, owner, member, out)
}

// inheritedStyleOf is the Style of member drawn under owner's node, resolved as
// inheritedGeometryOf resolves its Layout.
func (r *Renderer) inheritedStyleOf(view, owner, member *symbols.Symbol, out *Rendering) *Style {
	if owner == nil {
		return r.styleOf(view, member, out)
	}
	out.noteOwned(member)
	if r.hasMember(owner, member) {
		return r.memberStyleOf(view, owner, member.Name, false, out)
	}
	site, ok := r.model.StyleThrough(view, out.ownersTo(owner), member)
	if !ok {
		return nil
	}
	r.noteLayoutProblems(site, owner, out)
	if site.Style == nil {
		return nil
	}
	s := site.Style
	return styleFromSemantics(s)
}

// nodeGeometryOf is declaredGeometryOf for a graph node drawn as a member of
// owner under name: one declaration inherited by several bodies is drawn once
// per body, each positioned by the Layout naming it as that body's. A node owner
// has under no such name — anonymous, or shadowed — is positioned by its
// declaration alone.
func (r *Renderer) nodeGeometryOf(view, elem, owner *symbols.Symbol, decl ast.Node, name string, out *Rendering) *Geometry {
	if owner != nil && name != "" {
		if member, ok := r.model.LookupMember(owner, name); ok && member.Decl == decl {
			return r.memberGeometryOf(view, owner, name, out)
		}
	}
	return r.declaredGeometryOf(view, elem, decl, out)
}

// canvasOf is the Canvas view states, nil for a view stating none and for a
// rendering outside any view.
func (r *Renderer) canvasOf(view *symbols.Symbol, out *Rendering) *Canvas {
	site, ok := r.model.CanvasOf(view)
	if !ok {
		return nil
	}
	r.noteLayoutProblems(site, view, out)
	if site.Canvas == nil {
		return nil
	}
	return &Canvas{Unit: site.Canvas.Unit, Width: site.Canvas.Width, Height: site.Canvas.Height, HasSize: site.Canvas.HasSize}
}

// noteLayoutProblems records that the rendering read site and reports, once, the bindings of it
// that could not be read as geometry, so the annotation is not silently dropped.
func (r *Renderer) noteLayoutProblems(site *semantics.LayoutSite, elem *symbols.Symbol, out *Rendering) {
	if out.drawn != nil && (site.TypeFQN == semantics.LayoutFQN || site.TypeFQN == semantics.StyleFQN) {
		out.drawn.applied[site] = true
	}
	for _, problem := range site.Problems {
		notice := fmt.Sprintf("%s annotation of %s %s is not applied: %s",
			symbols.LastSegment(site.TypeFQN), declKind(elem), r.notationName(elem), problem.Message)
		if !slices.Contains(out.Notices, notice) {
			out.Notices = append(out.Notices, notice)
		}
	}
}

// formatCoord writes a coordinate in its shortest exact form: 120, not 120.0.
func formatCoord(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// documentScope is the outermost scope enclosing sym's declaration, under which
// every declaration of its document registers a symbol.
func documentScope(sym *symbols.Symbol) *symbols.Scope {
	scope := declScope(sym)
	for scope != nil && scope.Parent() != nil {
		scope = scope.Parent()
	}
	return scope
}

// under notes that the walk draws what follows nested in sym's node, until the returned call.
func (out *Rendering) under(sym *symbols.Symbol) func() {
	out.owners = append(out.owners, sym)
	return func() { out.owners = out.owners[:len(out.owners)-1] }
}

// noteOwned records that elem is drawn as a member of the node it nests in, which an
// annotation naming it through another owner is not about.
func (out *Rendering) noteOwned(elem *symbols.Symbol) {
	if elem == nil || elem.Decl == nil {
		return
	}
	if out.owned == nil {
		out.owned = map[ast.Node]bool{}
	}
	out.owned[elem.Decl] = true
}

// ownersTo is the elements a member of owner is drawn nested in, outermost first and owner
// last: the nodes the walk is under when it is drawing in owner's, else owner alone.
func (out *Rendering) ownersTo(owner *symbols.Symbol) []*symbols.Symbol {
	if n := len(out.owners); n > 0 && out.owners[n-1] == owner {
		return out.owners
	}
	return []*symbols.Symbol{owner}
}

// within notes that what follows is drawn nested in owners, outermost first, until the returned call.
func (out *Rendering) within(owners []*symbols.Symbol) func() {
	before := out.owners
	out.owners = owners
	return func() { out.owners = before }
}
