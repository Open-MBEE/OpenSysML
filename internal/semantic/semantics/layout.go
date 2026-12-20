package semantics

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// LayoutCoordinateLimit bounds a coordinate or size a DiagramLayout annotation
// states, either side of the origin: past it the routers have no room to draw.
const LayoutCoordinateLimit = 1e7

// Qualified names of the DiagramLayout metadata definitions in the bundled
// library.
const (
	LayoutFQN  = "DiagramLayout::Layout"
	RouteFQN   = "DiagramLayout::Route"
	CanvasFQN  = "DiagramLayout::Canvas"
	StyleFQN   = "DiagramLayout::Style"
	NoteFQN    = "DiagramLayout::Note"
	PictureFQN = "DiagramLayout::Picture"
	// ArrangementFQN and RankFQN say how a view is laid out where nothing is
	// positioned; DirectionFQN is the enumeration Arrangement's direction takes.
	ArrangementFQN = "DiagramLayout::Arrangement"
	RankFQN        = "DiagramLayout::Rank"
	DirectionFQN   = "DiagramLayout::Direction"
)

// LayoutFQNs lists every DiagramLayout metadata definition.
var LayoutFQNs = []string{LayoutFQN, RouteFQN, CanvasFQN, StyleFQN, NoteFQN, PictureFQN, ArrangementFQN, RankFQN}

// IsLayoutFQN reports whether fqn names a DiagramLayout metadata definition.
func IsLayoutFQN(fqn string) bool {
	switch fqn {
	case LayoutFQN, RouteFQN, CanvasFQN, StyleFQN, NoteFQN, PictureFQN, ArrangementFQN, RankFQN:
		return true
	}
	return false
}

// Layout is the geometry one Layout annotation binds: the top-left corner of
// the annotated element in pixels, y down, and its size when both were given.
type Layout struct {
	X, Y          float64
	Width, Height float64
	// Unplaced marks an annotation binding no x and y: one that only folds
	// (collapsed) or hides (the show… switches), leaving the place to the tool.
	Unplaced  bool
	HasSize   bool
	Collapsed bool
	// Hidden are the compartments and the keyword line the annotation's show…
	// switches turn off for the element's symbol.
	Hidden HiddenParts
}

// HiddenParts are the parts of a symbol's box a Layout's show… switches bound
// false turn off: a compartment each, and the «kind» line of showKeyword.
type HiddenParts struct {
	Attributes, Parts, References, Ports, Constraints, Items, Actions bool
	Keyword                                                           bool
}

// Any reports whether any part is hidden.
func (h HiddenParts) Any() bool {
	return h != HiddenParts{}
}

// Hides reports whether the compartment named as the graphical notation
// heads it ("attributes", "parts", "ports", …) is hidden; "references" is the
// `ref` rows, whichever compartment lists them.
func (h HiddenParts) Hides(compartment string) bool {
	switch compartment {
	case "attributes":
		return h.Attributes
	case "parts":
		return h.Parts
	case "references":
		return h.References
	case "ports":
		return h.Ports
	case "constraints":
		return h.Constraints
	case "items":
		return h.Items
	case "actions":
		return h.Actions
	}
	return false
}

// layoutSwitches are Layout's show… attributes and the part of the box each
// hides when bound false.
var layoutSwitches = map[string]func(*HiddenParts) *bool{
	"showAttributes":  func(h *HiddenParts) *bool { return &h.Attributes },
	"showParts":       func(h *HiddenParts) *bool { return &h.Parts },
	"showReferences":  func(h *HiddenParts) *bool { return &h.References },
	"showPorts":       func(h *HiddenParts) *bool { return &h.Ports },
	"showConstraints": func(h *HiddenParts) *bool { return &h.Constraints },
	"showItems":       func(h *HiddenParts) *bool { return &h.Items },
	"showActions":     func(h *HiddenParts) *bool { return &h.Actions },
	"showKeyword":     func(h *HiddenParts) *bool { return &h.Keyword },
}

// Waypoint is one point of a Route, in the units of Layout.
type Waypoint struct {
	X, Y float64
}

// Route is the waypoints one Route annotation binds, in the order written.
type Route struct {
	Points []Waypoint
}

// Canvas is the drawing surface one Canvas annotation binds: its unit, and its
// extent when both width and height were given.
type Canvas struct {
	Unit          string
	Width, Height float64
	HasSize       bool
}

// Style is how a Style annotation draws its element: "#RRGGBB" colours and a
// line width and font size in points, each the zero value when unstated.
type Style struct {
	Fill, Line, Text string
	LineWidth        float64
	Font             string
	FontSize         float64
	Bold, Italic     bool
}

// Empty reports whether the style states nothing.
func (s Style) Empty() bool { return s == Style{} }

// Note is one Note annotation: a text box at X, Y, sized when HasSize, drawn
// anchored to the annotated element, or free when it annotates the view.
type Note struct {
	Text          string
	X, Y          float64
	Width, Height float64
	HasSize       bool
}

// Picture is one Picture annotation: the file at Location (relative to the
// annotation's file) filling the box at X, Y, drawn over the elements when Above.
type Picture struct {
	Location      string
	X, Y          float64
	Width, Height float64
	Alt           string
	Above         bool
}

// LayoutProblem is a binding of a DiagramLayout annotation that could not be
// read as the geometry it stands for, located at the node stating it.
type LayoutProblem struct {
	Node    ast.Node
	Message string
}

// LayoutSite is one DiagramLayout annotation of an element: where it was
// stated, the geometry it binds, and the bindings that could not be read.
type LayoutSite struct {
	// TypeFQN is LayoutFQN, RouteFQN, CanvasFQN, StyleFQN, NoteFQN, PictureFQN,
	// ArrangementFQN or RankFQN.
	TypeFQN string
	// Node states the annotation; Scope is where it is declared.
	Node  ast.Node
	Scope *symbols.Scope
	// About marks an annotation stated away from the element with an `about`
	// clause.
	About bool
	// View is the view whose body states an `about` annotation or a Note, so
	// the site applies in that view alone; nil for an inline annotation and for
	// one stated outside every view, which apply in every view.
	View *symbols.Symbol
	// Via is the namespace an `about` clause named the element through, when
	// qualified: `about Acquire::start` positions the start Acquire inherits.
	Via *symbols.Symbol
	// Through is every namespace that qualified name passes, outermost first and Via last:
	// `about Plant::tank1::valve::seat` is about the seat of tank1's valve, not tank2's.
	Through []*symbols.Symbol
	// General is the element a Route names with `ref :>> general : G;`: the
	// Route steers the edge drawn from the annotated element to G for its
	// specialization, not an edge the element declares itself. Nil otherwise.
	General *symbols.Symbol
	// Exactly one of the eight is set when the annotation reads; all are nil when a
	// binding it needs has a Problem.
	Layout      *Layout
	Route       *Route
	Canvas      *Canvas
	Style       *Style
	Note        *Note
	Picture     *Picture
	Arrangement *Arrangement
	Rank        *Rank
	// PointCount is the number of values a Route binds to points, whether or
	// not they read as waypoints.
	PointCount int
	// Bindings are the features the annotation's body binds, in declaration order.
	Bindings []MetadataBinding
	// Problems are the bindings that could not be read: a value that is not a
	// constant of the feature's type, a Route with an odd number of values.
	Problems []LayoutProblem
}

// Applies reports whether the site carries geometry a rendering can use.
func (s *LayoutSite) Applies() bool {
	return s != nil && (s.Layout != nil || s.Route != nil || s.Canvas != nil || s.Style != nil || s.Note != nil || s.Picture != nil ||
		s.Arrangement != nil || s.Rank != nil)
}

// Origin is where the annotation is stated: the document its scope belongs to
// and the span of its node.
func (s *LayoutSite) Origin() symbols.Origin {
	if s == nil {
		return symbols.Origin{}
	}
	return symbols.NodeOrigin(symbols.DocNameOf(s.Scope), s.Node)
}

// InView reports whether the site positions its element in view: an `about`
// annotation stated in the view's body, or one applying in every view.
func (s *LayoutSite) InView(view *symbols.Symbol) bool {
	return s.View == nil || sameElement(s.View, view)
}

// StatedInBodyOf reports whether the annotation is declared in the body of
// view or a namespace nested in it, inline or with an `about` clause.
func (s *LayoutSite) StatedInBodyOf(view *symbols.Symbol) bool {
	if s == nil || view == nil {
		return false
	}
	enclosing := enclosingView(s.Scope)
	return enclosing != nil && sameElement(enclosing, view)
}

// LayoutSitesOf returns the DiagramLayout annotations of sym in the order
// AnnotationSitesOf lists them, memoized: inline ones first, then `about`
// ones, each in declaration order.
func (m *Model) LayoutSitesOf(sym *symbols.Symbol) []*LayoutSite {
	if m == nil || sym == nil {
		return nil
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.layoutSites[sym]; ok {
		return cached
	}
	var out []*LayoutSite
	for _, a := range m.annotationsOf(sym) {
		if a.typ == nil || a.node == nil {
			continue
		}
		fqn := m.fqnOf(a.typ)
		if !IsLayoutFQN(fqn) {
			continue
		}
		site := &LayoutSite{TypeFQN: fqn, Node: a.node, Scope: a.scope, About: a.about, Via: a.via, Through: a.through}
		if a.about || fqn == NoteFQN {
			site.View = enclosingView(a.scope)
		}
		bindings := metadataBindings(valueScope(a.scope, a.node), metadataBody(a.node))
		site.Bindings = bindings
		switch fqn {
		case LayoutFQN:
			m.readLayout(site, bindings)
		case RouteFQN:
			m.readRoute(site, bindings)
		case CanvasFQN:
			m.readCanvas(site, bindings)
		case StyleFQN:
			m.readStyle(site, bindings)
		case NoteFQN:
			m.readNote(site, bindings)
		case PictureFQN:
			m.readPicture(site, bindings)
		case ArrangementFQN:
			m.readArrangement(site, sym, bindings)
		case RankFQN:
			m.readRank(site, sym)
		}
		out = append(out, site)
	}
	if m.aboutBuilding {
		return out
	}
	journal(m, m.layoutSites, sym, sym.Decl)
	m.layoutSites[sym] = out
	return out
}

// IsLayoutAnnotation reports whether sym is a metadata usage typed by one of
// the DiagramLayout definitions: a statement about a picture, not model content.
func (m *Model) IsLayoutAnnotation(sym *symbols.Symbol) bool {
	return IsLayoutFQN(m.annotationTypeFQN(sym))
}

// annotationTypeFQN is the qualified name of the metadata definition sym
// states as a metadata usage or prefix metadata, "" for any other symbol.
func (m *Model) annotationTypeFQN(sym *symbols.Symbol) string {
	if m == nil || sym == nil || m.resolver == nil {
		return ""
	}
	var a annotation
	var ok bool
	switch decl := sym.Decl.(type) {
	case *ast.Usage:
		if decl.Kind != ast.UsageMetadata {
			return ""
		}
		a, ok = m.usageAnnotation(sym.OwnerScope, decl)
	case *ast.PrefixMetadata:
		a, ok = m.prefixAnnotation(sym.OwnerScope, decl)
	}
	if !ok || a.typ == nil {
		return ""
	}
	return m.fqnOf(a.typ)
}

// LayoutSiteDeclaredBy is the DiagramLayout annotation sym declares — a metadata
// usage, inline or with an `about` clause — as the site of the element it
// annotates, with that element; nil for any other symbol.
func (m *Model) LayoutSiteDeclaredBy(sym *symbols.Symbol) (*LayoutSite, *symbols.Symbol) {
	if !m.IsLayoutAnnotation(sym) {
		return nil, nil
	}
	for _, elem := range m.annotatedElementsOf(sym) {
		for _, site := range m.LayoutSitesOf(elem) {
			if site.Node == sym.Decl {
				return site, elem
			}
		}
	}
	return nil, nil
}

// LayoutOf resolves the Layout of elem as drawn in view: the first Layout
// annotation stated in the view's body, else the first one applying in every
// view. With no view — a rendering of elements outside any view — only the
// latter apply. The site is returned whether or not it reads as geometry, so
// what it could not read is reported rather than dropped.
func (m *Model) LayoutOf(view, elem *symbols.Symbol) (*LayoutSite, bool) {
	return m.resolveSite(view, elem, LayoutFQN)
}

// MemberLayoutOf resolves the Layout of the member owner has under name, as
// drawn in view. A member is one element for every namespace inheriting it —
// the `start` and `done` every body has come from the library, the states a
// usage has from its definition — so the sites resolve among those naming it as
// owner's: `about Acquire::start`, or `about start` stated where Acquire is the
// nearest namespace having a start. An inheriting owner falls back to the
// declaring owner's sites: an inline Layout on the member, one qualified through
// the declaring owner, or one stated unqualified where no other namespace has
// the member. A site naming the member as another inheritor's is not owner's.
func (m *Model) MemberLayoutOf(view, owner *symbols.Symbol, name string) (*LayoutSite, bool) {
	return pickSite(view, m.memberSitesOf(owner, name, LayoutFQN))
}

// MemberStyleOf resolves the Style of the member owner has under name, as drawn
// in view, as MemberLayoutOf resolves a Layout.
func (m *Model) MemberStyleOf(view, owner *symbols.Symbol, name string) (*LayoutSite, bool) {
	return pickSite(view, m.memberSitesOf(owner, name, StyleFQN))
}

// MemberNotesOf lists every Note of the member owner has under name, drawn in
// view: those naming the member as owner's, as MemberLayoutOf resolves them,
// then the declaring owner's; every one applying in view applies, as NotesOf.
func (m *Model) MemberNotesOf(view, owner *symbols.Symbol, name string) []*LayoutSite {
	return m.MemberNotesThrough(view, []*symbols.Symbol{owner}, name)
}

// MemberNotesThrough is MemberNotesOf for the member drawn under owners, as MemberLayoutThrough.
func (m *Model) MemberNotesThrough(view *symbols.Symbol, owners []*symbols.Symbol, name string) []*LayoutSite {
	var out []*LayoutSite
	for _, site := range m.memberSitesThrough(owners, name, NoteFQN) {
		if site.InView(view) {
			out = append(out, site)
		}
	}
	return out
}

// memberSitesOf lists the annotations of type typeFQN naming owner's member name as owner's,
// then as a general's it comes through, nearest first, then through another definition typing
// the owner, then as the declaring owner's.
func (m *Model) memberSitesOf(owner *symbols.Symbol, name, typeFQN string) []*LayoutSite {
	member, ok := m.LookupMember(owner, name)
	if !ok {
		return nil
	}
	declares := sameElement(member.Owner(), owner)
	generals := m.AllSupertypes(owner)
	through := make([][]*LayoutSite, len(generals))
	var owners, typing, inherited []*LayoutSite
	for _, site := range m.LayoutSitesOf(member) {
		if site.TypeFQN != typeFQN {
			continue
		}
		via := m.memberSiteOwner(site, member, name)
		general := -1
		if via != nil && !sameElement(via, member.Owner()) {
			general = slices.IndexFunc(generals, func(general *symbols.Symbol) bool { return sameElement(via, general) })
		}
		switch {
		case sameElement(via, owner), via == nil && declares:
			owners = append(owners, site)
		case general >= 0:
			through[general] = append(through[general], site)
		case via != nil && !sameElement(via, member.Owner()) && m.Conforms(via, member.Owner()) && m.locates(via, owner, member):
			// One through a definition inheriting the member, typing the owner, is nearer than the declaration's.
			typing = append(typing, site)
		case via == nil || m.locates(via, owner, member):
			inherited = append(inherited, site)
		}
	}
	return slices.Concat(owners, slices.Concat(through...), typing, inherited)
}

// MemberRouteOf resolves the Route of the edge drawn for the member owner has
// under name in view, as MemberLayoutOf resolves that member's Layout.
func (m *Model) MemberRouteOf(view, owner *symbols.Symbol, name string) (*LayoutSite, bool) {
	sites := m.memberSitesOf(owner, name, RouteFQN)
	return pickSite(view, slices.DeleteFunc(sites, func(site *LayoutSite) bool { return site.General != nil }))
}

// GeneralsMemberRouteOf resolves the Route owner's member name takes from a general in view
// once owner states none of its own: what an emptied Route of owner's own overrides.
func (m *Model) GeneralsMemberRouteOf(view, owner *symbols.Symbol, name string) (*LayoutSite, bool) {
	return m.generalsMemberSiteOf(view, owner, name, RouteFQN)
}

// GeneralsMemberStyleOf resolves the Style owner's member name takes from a general in view
// once owner states none of its own: what an emptied Style of owner's own overrides.
func (m *Model) GeneralsMemberStyleOf(view, owner *symbols.Symbol, name string) (*LayoutSite, bool) {
	return m.generalsMemberSiteOf(view, owner, name, StyleFQN)
}

// generalsMemberSiteOf is the annotation of a kind owner's member name takes from a general in view.
func (m *Model) generalsMemberSiteOf(view, owner *symbols.Symbol, name, typeFQN string) (*LayoutSite, bool) {
	member, ok := m.LookupMember(owner, name)
	if !ok {
		return nil, false
	}
	sites := m.memberSitesOf(owner, name, typeFQN)
	return pickSite(view, slices.DeleteFunc(sites, func(site *LayoutSite) bool {
		return site.General != nil || sameElement(m.memberSiteOwner(site, member, name), owner)
	}))
}

// MemberLayoutThrough is MemberLayoutOf for the member drawn under owners, the nodes it is drawn
// in outermost first: a Layout naming it through another usage of one of them is not about it.
func (m *Model) MemberLayoutThrough(view *symbols.Symbol, owners []*symbols.Symbol, name string) (*LayoutSite, bool) {
	return pickSite(view, m.memberSitesThrough(owners, name, LayoutFQN))
}

// MemberStyleThrough resolves a Style as MemberLayoutThrough resolves a Layout.
func (m *Model) MemberStyleThrough(view *symbols.Symbol, owners []*symbols.Symbol, name string) (*LayoutSite, bool) {
	return pickSite(view, m.memberSitesThrough(owners, name, StyleFQN))
}

// memberSitesThrough is memberSitesOf the last of owners, less the sites naming the member
// through another chain of owners, those naming more of this chain first.
func (m *Model) memberSitesThrough(owners []*symbols.Symbol, name, typeFQN string) []*LayoutSite {
	if len(owners) == 0 {
		return nil
	}
	return m.sitesNamedThrough(m.memberSitesOf(owners[len(owners)-1], name, typeFQN), owners)
}

// LayoutThrough is LayoutOf for elem drawn under owners, outermost first: a Layout naming it
// through another usage of one of them is not about it.
func (m *Model) LayoutThrough(view *symbols.Symbol, owners []*symbols.Symbol, elem *symbols.Symbol) (*LayoutSite, bool) {
	return pickSite(view, m.sitesThrough(owners, elem, LayoutFQN))
}

// StyleThrough resolves a Style as LayoutThrough resolves a Layout.
func (m *Model) StyleThrough(view *symbols.Symbol, owners []*symbols.Symbol, elem *symbols.Symbol) (*LayoutSite, bool) {
	return pickSite(view, m.sitesThrough(owners, elem, StyleFQN))
}

func (m *Model) sitesThrough(owners []*symbols.Symbol, elem *symbols.Symbol, typeFQN string) []*LayoutSite {
	var sites []*LayoutSite
	for _, site := range m.LayoutSitesOf(elem) {
		if site.TypeFQN == typeFQN {
			sites = append(sites, site)
		}
	}
	return m.sitesNamedThrough(sites, owners)
}

// sitesNamedThrough is the sites NamedThrough owners, those naming more of the chain first.
func (m *Model) sitesNamedThrough(sites []*LayoutSite, owners []*symbols.Symbol) []*LayoutSite {
	var out []*LayoutSite
	named := map[*LayoutSite]int{}
	for _, site := range sites {
		if n, ok := m.NamedThrough(site, owners); ok {
			named[site] = n
			out = append(out, site)
		}
	}
	// Of two naming as many owners, the one through an inheriting namespace is nearer than the declaration's.
	slices.SortStableFunc(out, func(a, b *LayoutSite) int {
		return cmp.Or(named[b]-named[a], cmp.Compare(boolInt(m.inheritsAlong(b.Through)), boolInt(m.inheritsAlong(a.Through))))
	})
	return out
}

// NamedThrough reports whether site, about a member of the last of owners, names it through that
// chain or through the declaring owner one of them inherits from, and how many it names above the last.
func (m *Model) NamedThrough(site *LayoutSite, owners []*symbols.Symbol) (int, bool) {
	path := site.Through
	if len(path) == 0 || len(owners) == 0 || !sameElement(path[len(path)-1], owners[len(owners)-1]) {
		return 0, true
	}
	exact := 0
	for i, j := len(path)-2, len(owners)-2; i >= 0 && j >= 0; i, j = i-1, j-1 {
		if sameElement(path[i], owners[j]) {
			exact++
			continue
		}
		return exact, m.locates(path[i], owners[j], owners[j+1])
	}
	return exact, true
}

// PlacesUnder reports whether site, about target, names member on its way to target, and if so
// whether it is about member as drawn under owners or about something nested in that node.
func (m *Model) PlacesUnder(site *LayoutSite, target *symbols.Symbol, owners []*symbols.Symbol, member *symbols.Symbol) (named, placed bool) {
	path := append(slices.Clone(site.Through), target)
	for k, step := range path {
		if !sameElement(step, member) {
			continue
		}
		if k == 0 || len(owners) == 0 {
			return true, true
		}
		named = true
		if sameElement(path[k-1], owners[len(owners)-1]) {
			_, placed = m.NamedThrough(&LayoutSite{Through: path[:k]}, owners)
		} else {
			placed = m.locates(path[k-1], owners[len(owners)-1], member)
		}
		if placed {
			return true, true
		}
	}
	return named, false
}

// locates reports whether namespace, named in an `about` above member where member is drawn in
// usage, only locates member: it declares it, does not inherit it, or is a type of usage.
func (m *Model) locates(namespace, usage, member *symbols.Symbol) bool {
	declaring := member.Owner()
	return sameElement(declaring, namespace) || !m.Conforms(namespace, declaring) || !namespace.IsFeature() && m.Conforms(usage, namespace)
}

// AboutDeclared reports whether site is about sym as declared, wherever it is drawn: it names sym
// through no namespace that inherits the one named after it.
func (m *Model) AboutDeclared(site *LayoutSite, sym *symbols.Symbol) bool {
	path := slices.Clone(site.Through)
	if via := m.MemberLayoutOwner(site, sym); len(path) == 0 && via != nil {
		// An unqualified `about` names the member through the body that states it.
		path = append(path, via)
	}
	return !m.inheritsAlong(append(path, sym))
}

// AboutUsage reports whether site names sym through a usage inheriting the one named after it:
// it is then about sym in that usage, not in every usage a definition types.
func (m *Model) AboutUsage(site *LayoutSite, sym *symbols.Symbol) bool {
	path := append(slices.Clone(site.Through), sym)
	for i := 1; i < len(path); i++ {
		if path[i-1].IsFeature() && m.inheritsAlong(path[i-1:i+1]) {
			return true
		}
	}
	return false
}

// inheritsAlong reports whether a namespace of path inherits the one named after it.
func (m *Model) inheritsAlong(path []*symbols.Symbol) bool {
	for i := 1; i < len(path); i++ {
		if declaring := path[i].Owner(); !sameElement(declaring, path[i-1]) && m.Conforms(path[i-1], declaring) {
			return true
		}
	}
	return false
}

// NamesUsage reports whether site, NamedThrough owners, names every one of them that inherits
// the next: it is then about the member drawn under this chain alone, not every chain's.
func (m *Model) NamesUsage(site *LayoutSite, owners []*symbols.Symbol) bool {
	n, ok := m.NamedThrough(site, owners)
	for j := 0; ok && j < len(owners)-1; j++ {
		if !sameElement(owners[j+1].Owner(), owners[j]) {
			return n >= len(owners)-1-j
		}
	}
	return ok
}

// MemberLayoutOwner is the namespace a Layout site positions member as a member
// of, by the rule MemberLayoutOf resolves by: the namespace a qualified `about`
// names it through, the referent of an unqualified one, else the declaring
// owner. Nil for an inline Layout, which every inheriting owner may fall back to.
func (m *Model) MemberLayoutOwner(site *LayoutSite, member *symbols.Symbol) *symbols.Symbol {
	if m == nil || member == nil {
		return nil
	}
	return m.memberSiteOwner(site, member, member.Name)
}

// memberSiteOwner is MemberLayoutOwner for member as owners have it under name.
func (m *Model) memberSiteOwner(site *LayoutSite, member *symbols.Symbol, name string) *symbols.Symbol {
	if site == nil || !site.About {
		return nil
	}
	if site.Via != nil {
		return site.Via
	}
	if via := m.memberReferent(site.Scope, member, name); via != nil {
		return via
	}
	return member.Owner()
}

// memberReferent is the namespace an unqualified `about name` stated in scope
// names member through: the nearest one enclosing scope that has member under
// name, nil when none does.
func (m *Model) memberReferent(scope *symbols.Scope, member *symbols.Symbol, name string) *symbols.Symbol {
	for sc := scope; sc != nil; sc = sc.Parent() {
		owner := sc.Owner()
		if owner == nil {
			continue
		}
		if found, ok := m.LookupMember(owner, name); ok && sameElement(found, member) {
			return owner
		}
	}
	return nil
}

// RouteOf resolves the Route of the element an edge is declared as — a
// connector, flow, transition or succession — as drawn in view, as LayoutOf
// resolves a Layout. A Route naming a general steers another edge and is
// passed over.
func (m *Model) RouteOf(view, elem *symbols.Symbol) (*LayoutSite, bool) {
	var sites []*LayoutSite
	for _, site := range m.LayoutSitesOf(elem) {
		if site.TypeFQN == RouteFQN && site.General == nil {
			sites = append(sites, site)
		}
	}
	return pickSite(view, sites)
}

// SpecializationRouteOf resolves the Route of the edge drawn from elem to
// general for the specialization, typing or subsetting elem states, as drawn in
// view: a Route about elem naming general, picked as RouteOf picks.
func (m *Model) SpecializationRouteOf(view, elem, general *symbols.Symbol) (*LayoutSite, bool) {
	var sites []*LayoutSite
	for _, site := range m.LayoutSitesOf(elem) {
		if site.TypeFQN == RouteFQN && site.General != nil && sameElement(site.General, general) {
			sites = append(sites, site)
		}
	}
	return pickSite(view, sites)
}

// StyleOf resolves the Style of elem as drawn in view, as LayoutOf resolves a
// Layout.
func (m *Model) StyleOf(view, elem *symbols.Symbol) (*LayoutSite, bool) {
	return m.resolveSite(view, elem, StyleFQN)
}

// NotesOf lists every Note of elem drawn in view, in declaration order: those
// stated in the view's body and those applying in every view. Unlike a Layout,
// every Note applies; an element may carry several. With a nil view only the
// latter apply. A view's own notes are free notes.
func (m *Model) NotesOf(view, elem *symbols.Symbol) []*LayoutSite {
	var out []*LayoutSite
	for _, site := range m.LayoutSitesOf(elem) {
		if site.TypeFQN == NoteFQN && site.InView(view) {
			out = append(out, site)
		}
	}
	return out
}

// PicturesOf lists every Picture of view in declaration order, those in its
// body and those applying in every view; one on anything but a view draws nothing.
func (m *Model) PicturesOf(view *symbols.Symbol) []*LayoutSite {
	if view == nil {
		return nil
	}
	var out []*LayoutSite
	for _, site := range m.LayoutSitesOf(view) {
		if site.TypeFQN == PictureFQN && site.InView(view) {
			out = append(out, site)
		}
	}
	return out
}

// CanvasOf resolves the Canvas of view: the first Canvas annotation stated in
// the view's body. One stated elsewhere sizes nothing; the layout pass
// reports it.
func (m *Model) CanvasOf(view *symbols.Symbol) (*LayoutSite, bool) {
	if view == nil {
		return nil, false
	}
	for _, site := range m.LayoutSitesOf(view) {
		if site.TypeFQN == CanvasFQN && site.StatedInBodyOf(view) {
			return site, true
		}
	}
	return nil, false
}

// resolveSite picks the site of one type that positions elem in view: a
// view-local one first, then one applying in every view, each first-wins.
func (m *Model) resolveSite(view, elem *symbols.Symbol, typeFQN string) (*LayoutSite, bool) {
	var sites []*LayoutSite
	for _, site := range m.LayoutSitesOf(elem) {
		if site.TypeFQN == typeFQN {
			sites = append(sites, site)
		}
	}
	return pickSite(view, sites)
}

// pickSite is the site among sites that applies in view: a view-local one
// first, then one applying in every view, each first-wins.
func pickSite(view *symbols.Symbol, sites []*LayoutSite) (*LayoutSite, bool) {
	if view != nil {
		for _, site := range sites {
			if site.View != nil && sameElement(site.View, view) {
				return site, true
			}
		}
	}
	for _, site := range sites {
		if site.View == nil {
			return site, true
		}
	}
	return nil, false
}

// SymbolDeclaring returns the symbol registered for decl, so a node of a
// lowered graph is traced back to the element whose annotations position it.
// The subtree of scope is searched first, then every other document of the
// model: a lowered graph inherits content from definitions declared anywhere.
func (m *Model) SymbolDeclaring(scope *symbols.Scope, decl ast.Node) (*symbols.Symbol, bool) {
	if m == nil || decl == nil {
		return nil, false
	}
	if sym, ok := m.symbolDeclaringUnder(scope, decl); ok {
		return sym, true
	}
	if m.resolver == nil || m.resolver.Index() == nil {
		return nil, false
	}
	idx := m.resolver.Index()
	for _, name := range idx.Documents() {
		if root := idx.DocumentRoot(name); root != scope {
			if sym, ok := m.symbolDeclaringUnder(root, decl); ok {
				return sym, true
			}
		}
	}
	return nil, false
}

// symbolDeclaringUnder is the symbol scope's subtree registers for decl,
// memoized per scope.
func (m *Model) symbolDeclaringUnder(scope *symbols.Scope, decl ast.Node) (*symbols.Symbol, bool) {
	if scope == nil {
		return nil, false
	}
	defer m.ownScope(scope).LeaveDoc()
	index, ok := m.declSymbols[scope]
	if !ok {
		index = make(map[ast.Node]*symbols.Symbol)
		indexDeclarations(scope, index, make(map[*symbols.Scope]bool))
		journal(m, m.declSymbols, scope, scope.Node())
		m.declSymbols[scope] = index
	}
	sym, ok := index[decl]
	return sym, ok
}

// indexDeclarations records the first symbol registered for each declaration
// under scope.
func indexDeclarations(scope *symbols.Scope, index map[ast.Node]*symbols.Symbol, seen map[*symbols.Scope]bool) {
	if scope == nil || seen[scope] {
		return
	}
	seen[scope] = true
	scope.ForEachMember(func(sym *symbols.Symbol) bool {
		if sym.Decl != nil {
			if _, dup := index[sym.Decl]; !dup {
				index[sym.Decl] = sym
			}
		}
		indexDeclarations(sym.Scope, index, seen)
		return true
	})
	for _, child := range scope.Children() {
		indexDeclarations(child, index, seen)
	}
}

// enclosingView is the nearest view whose body scope encloses, nil when no
// view does.
func enclosingView(scope *symbols.Scope) *symbols.Symbol {
	for sc := scope; sc != nil; sc = sc.Parent() {
		if owner := sc.Owner(); owner != nil && IsView(owner) {
			return owner
		}
	}
	return nil
}

// sameElement reports whether two symbols stand for one declaration, which a
// re-indexed twin of a symbol does as well as the symbol itself.
func sameElement(a, b *symbols.Symbol) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a == b || (a.Decl != nil && a.Decl == b.Decl)
}

// readLayout reads a Layout body: x and y are reals, required unless the body
// only folds or hides (collapsed, the show… switches); width and height an
// optional pair with them.
func (m *Model) readLayout(site *LayoutSite, bindings []MetadataBinding) {
	layout := &Layout{}
	var hasX, hasY, hasWidth, hasHeight bool
	for _, b := range bindings {
		switch b.Feature {
		case "x":
			hasX = m.readReal(site, b, &layout.X)
		case "y":
			hasY = m.readReal(site, b, &layout.Y)
		case "width":
			hasWidth = m.readReal(site, b, &layout.Width)
		case "height":
			hasHeight = m.readReal(site, b, &layout.Height)
		case "collapsed":
			m.readBool(site, b, &layout.Collapsed)
		default:
			if hidden, ok := layoutSwitches[b.Feature]; ok {
				show := true
				if m.readBool(site, b, &show) && !show {
					*hidden(&layout.Hidden) = true
				}
			}
		}
	}
	placed := bindsFeature(bindings, "x") && bindsFeature(bindings, "y")
	if !placed {
		if !foldsOrHides(bindings) || bindsFeature(bindings, "x") || bindsFeature(bindings, "y") || bindsFeature(bindings, "width") || bindsFeature(bindings, "height") {
			site.Problems = append(site.Problems, LayoutProblem{Node: site.Node, Message: "Layout binds no x and y to place the element at"})
			return
		}
		layout.Unplaced = true
		site.Layout = layout
		return
	}
	if !hasX || !hasY {
		return
	}
	layout.HasSize = hasWidth && hasHeight
	// A box of no extent leaves the routers nothing to draw round.
	if (hasWidth && layout.Width == 0) || (hasHeight && layout.Height == 0) {
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node, Message: "width and height of Layout must not be 0"})
		return
	}
	if hasWidth != hasHeight {
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node, Message: "Layout binds one of width and height; a size needs both"})
	}
	site.Layout = layout
}

// readRoute reads a Route body: points is a sequence of reals, x and y
// alternating, so an odd count leaves a point without its y; general, when
// typed, is the element the steered specialization edge is drawn to.
func (m *Model) readRoute(site *LayoutSite, bindings []MetadataBinding) {
	var values []float64
	var elements []ast.Node
	ok := m.readGeneral(site)
	for _, b := range bindings {
		if b.Feature != "points" || b.Value == nil {
			continue
		}
		for _, elem := range pointValues(b.Value) {
			elements = append(elements, elem)
			var v float64
			if !m.readRealValue(site, b.Scope, elem, "points", &v) {
				ok = false
			}
			values = append(values, v)
		}
	}
	site.PointCount = len(values)
	if len(values)%2 == 1 {
		site.Problems = append(site.Problems, LayoutProblem{Node: elements[len(elements)-1],
			Message: fmt.Sprintf("Route binds %d values to points; waypoints are x, y pairs, so the count must be even", len(values))})
		ok = false
	}
	if !ok {
		return
	}
	route := &Route{Points: make([]Waypoint, 0, len(values)/2)}
	for i := 0; i+1 < len(values); i += 2 {
		route.Points = append(route.Points, Waypoint{X: values[i], Y: values[i+1]})
	}
	site.Route = route
}

// readGeneral reads the general a Route body names, `ref :>> general : G;`,
// into site.General; false when G resolves to no element.
func (m *Model) readGeneral(site *LayoutSite) bool {
	typeRef := metadataFeatureTyping(site.Node, "general")
	if typeRef == nil {
		return true
	}
	if general := m.resolveMetadataType(valueScope(site.Scope, site.Node), typeRef); general != nil {
		site.General = general
		return true
	}
	site.Problems = append(site.Problems, LayoutProblem{Node: typeRef,
		Message: fmt.Sprintf("Route names general %s, which resolves to no element", typeRef.Text())})
	return false
}

// typingTargetName is the name a usage's typing clause states, nil when it
// states none.
func typingTargetName(usage *ast.Usage) *ast.QualifiedName {
	for _, rel := range usage.Relationships {
		if rel == nil || rel.Kind != ast.RelTyping {
			continue
		}
		if qn := ast.AsQualifiedName(rel.Target); qn != nil && len(qn.Parts) > 0 {
			return qn
		}
	}
	return nil
}

// readCanvas reads a Canvas body: an optional unit string and an optional
// width and height pair.
func (m *Model) readCanvas(site *LayoutSite, bindings []MetadataBinding) {
	canvas := &Canvas{}
	ok := true
	var hasWidth, hasHeight bool
	for _, b := range bindings {
		switch b.Feature {
		case "unit":
			if b.Value == nil {
				continue
			}
			v := m.annotationValue(b.Scope, b.Value)
			if v.Kind != symbols.FilterValueString {
				site.Problems = append(site.Problems, LayoutProblem{Node: b.Value, Message: "unit of Canvas is not a constant string"})
				ok = false
				continue
			}
			canvas.Unit = v.Str
		case "width":
			hasWidth = m.readReal(site, b, &canvas.Width)
			ok = hasWidth && ok
		case "height":
			hasHeight = m.readReal(site, b, &canvas.Height)
			ok = hasHeight && ok
		}
	}
	if bindsFeature(bindings, "width") != bindsFeature(bindings, "height") {
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node, Message: "Canvas binds one of width and height; an extent needs both"})
	}
	if ok {
		canvas.HasSize = hasWidth && hasHeight
		site.Canvas = canvas
	}
}

// readStyle reads a Style body, every feature optional: "#RRGGBB" colours, a
// positive lineWidth, a font, a fontSize, and the bold and italic booleans.
func (m *Model) readStyle(site *LayoutSite, bindings []MetadataBinding) {
	style := &Style{}
	ok := true
	for _, b := range bindings {
		switch b.Feature {
		case "fill":
			ok = m.readColor(site, b, &style.Fill) && ok
		case "line":
			ok = m.readColor(site, b, &style.Line) && ok
		case "lineWidth":
			if b.Value != nil {
				stated := m.readReal(site, b, &style.LineWidth)
				positive := stated && style.LineWidth > 0 && !math.IsInf(style.LineWidth, 1)
				if stated && !positive {
					site.Problems = append(site.Problems, LayoutProblem{Node: b.Value, Message: "lineWidth of Style is not a positive finite number"})
				}
				ok = positive && ok
			}
		case "text":
			ok = m.readColor(site, b, &style.Text) && ok
		case "font":
			if b.Value != nil {
				ok = m.readString(site, b, &style.Font) && ok
			}
		case "fontSize":
			if b.Value != nil {
				ok = m.readReal(site, b, &style.FontSize) && ok
			}
		case "bold":
			ok = m.readBool(site, b, &style.Bold) && ok
		case "italic":
			ok = m.readBool(site, b, &style.Italic) && ok
		}
	}
	if style.FontSize < 0 {
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node, Message: "fontSize of Style is negative"})
		ok = false
	}
	if ok {
		site.Style = style
	}
}

// readNote reads a Note body: text is a required string, x and y required
// reals, width and height an optional pair.
func (m *Model) readNote(site *LayoutSite, bindings []MetadataBinding) {
	note := &Note{}
	var hasText, hasX, hasY, hasWidth, hasHeight bool
	for _, b := range bindings {
		switch b.Feature {
		case "text":
			hasText = m.readString(site, b, &note.Text)
		case "x":
			hasX = m.readReal(site, b, &note.X)
		case "y":
			hasY = m.readReal(site, b, &note.Y)
		case "width":
			hasWidth = m.readReal(site, b, &note.Width)
		case "height":
			hasHeight = m.readReal(site, b, &note.Height)
		}
	}
	if !bindsFeature(bindings, "text") {
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node, Message: "Note binds no text to show"})
	}
	if !bindsFeature(bindings, "x") || !bindsFeature(bindings, "y") {
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node, Message: "Note binds no x and y to place the note at"})
	}
	if hasWidth != hasHeight {
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node, Message: "Note binds one of width and height; a size needs both"})
	}
	if !hasText || !hasX || !hasY {
		return
	}
	note.HasSize = hasWidth && hasHeight
	site.Note = note
}

// readPicture reads a Picture body: location a required string, x, y, width
// and height required reals, alt an optional string, above an optional boolean.
func (m *Model) readPicture(site *LayoutSite, bindings []MetadataBinding) {
	pic := &Picture{}
	ok := true
	read := map[string]bool{}
	for _, b := range bindings {
		switch b.Feature {
		case "location":
			read[b.Feature] = m.readString(site, b, &pic.Location)
		case "x":
			read[b.Feature] = m.readReal(site, b, &pic.X)
		case "y":
			read[b.Feature] = m.readReal(site, b, &pic.Y)
		case "width":
			read[b.Feature] = m.readReal(site, b, &pic.Width)
		case "height":
			read[b.Feature] = m.readReal(site, b, &pic.Height)
		case "alt":
			if b.Value != nil {
				ok = m.readString(site, b, &pic.Alt) && ok
			}
		case "above":
			ok = m.readBool(site, b, &pic.Above) && ok
		}
	}
	if !bindsFeature(bindings, "location") {
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node, Message: "Picture binds no location to read the picture from"})
	}
	if !bindsFeature(bindings, "x") || !bindsFeature(bindings, "y") {
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node, Message: "Picture binds no x and y to place the picture at"})
	}
	if !bindsFeature(bindings, "width") || !bindsFeature(bindings, "height") {
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node, Message: "Picture binds no width and height to size the picture to"})
	}
	for _, feature := range []string{"location", "x", "y", "width", "height"} {
		ok = ok && read[feature]
	}
	if read["location"] && pic.Location == "" {
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node, Message: "location of Picture is empty"})
		ok = false
	} else if read["location"] && isURL(pic.Location) {
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node, Message: "location of Picture is a URL, not the path of a file the drawing tools can read"})
		ok = false
	}
	if (read["width"] && pic.Width <= 0) || (read["height"] && pic.Height <= 0) {
		site.Problems = append(site.Problems, LayoutProblem{Node: site.Node, Message: "width and height of Picture must be positive"})
		ok = false
	}
	if ok {
		site.Picture = pic
	}
}

// isURL reports a location with a scheme, http(s) or data, which names no file.
func isURL(location string) bool {
	return strings.Contains(location, "://") || strings.HasPrefix(strings.ToLower(location), "data:")
}

// readString reads one binding as a string, reporting a value that is not a
// constant string; false then and for a binding with no value.
func (m *Model) readString(site *LayoutSite, b MetadataBinding, into *string) bool {
	if b.Value == nil {
		return false
	}
	v := m.annotationValue(b.Scope, b.Value)
	if v.Kind != symbols.FilterValueString {
		site.Problems = append(site.Problems, LayoutProblem{Node: b.Value,
			Message: fmt.Sprintf("%s of %s is not a constant string", b.Feature, symbols.LastSegment(site.TypeFQN))})
		return false
	}
	*into = v.Str
	return true
}

// readColor reads one binding as a "#RRGGBB" colour; true for a binding with
// no value, which states no colour.
func (m *Model) readColor(site *LayoutSite, b MetadataBinding, into *string) bool {
	if b.Value == nil {
		return true
	}
	var s string
	if !m.readString(site, b, &s) {
		return false
	}
	if !IsHexColor(s) {
		site.Problems = append(site.Problems, LayoutProblem{Node: b.Value,
			Message: fmt.Sprintf("%s of %s is %q, not a colour written #RRGGBB", b.Feature, symbols.LastSegment(site.TypeFQN), s)})
		return false
	}
	*into = strings.ToUpper(s)
	return true
}

// IsHexColor reports whether s is a colour written #RRGGBB.
func IsHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, c := range s[1:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// readReal reads one binding as a real, reporting a value that is not a
// constant number; ok is false then and for a binding with no value.
func (m *Model) readReal(site *LayoutSite, b MetadataBinding, into *float64) bool {
	if b.Value == nil {
		return false
	}
	return m.readRealValue(site, b.Scope, b.Value, b.Feature, into)
}

func (m *Model) readRealValue(site *LayoutSite, scope *symbols.Scope, value ast.Node, feature string, into *float64) bool {
	v := m.annotationValue(scope, value)
	switch v.Kind {
	case symbols.FilterValueReal, symbols.FilterValueRational, symbols.FilterValueInt:
		n, _ := FilterNumber(v)
		number := n.AsReal()
		if math.IsNaN(number) || math.Abs(number) > LayoutCoordinateLimit {
			site.Problems = append(site.Problems, LayoutProblem{Node: value,
				Message: fmt.Sprintf("%s of %s is past the %d a drawing reaches from the origin", feature, symbols.LastSegment(site.TypeFQN), int(LayoutCoordinateLimit))})
			return false
		}
		*into = number
	default:
		site.Problems = append(site.Problems, LayoutProblem{Node: value,
			Message: fmt.Sprintf("%s of %s is not a constant number", feature, symbols.LastSegment(site.TypeFQN))})
		return false
	}
	return true
}

// readBool reads one binding as a boolean, reporting a value that is not a
// constant truth value.
func (m *Model) readBool(site *LayoutSite, b MetadataBinding, into *bool) bool {
	if b.Value == nil {
		return true
	}
	v := m.annotationValue(b.Scope, b.Value)
	if v.Kind != symbols.FilterValueBool {
		site.Problems = append(site.Problems, LayoutProblem{Node: b.Value,
			Message: fmt.Sprintf("%s of %s is not a constant boolean", b.Feature, symbols.LastSegment(site.TypeFQN))})
		return false
	}
	*into = v.Bool
	return true
}

// foldsOrHides reports whether a Layout body binds collapsed or a show… switch,
// the bindings that mean something without a place.
func foldsOrHides(bindings []MetadataBinding) bool {
	for _, b := range bindings {
		if b.Value == nil {
			continue
		}
		if _, ok := layoutSwitches[b.Feature]; ok || b.Feature == "collapsed" {
			return true
		}
	}
	return false
}

// bindsFeature reports whether the body binds feature to a value at all.
func bindsFeature(bindings []MetadataBinding, feature string) bool {
	for _, b := range bindings {
		if b.Feature == feature && b.Value != nil {
			return true
		}
	}
	return false
}

// pointValues is the values a Route binds to points: the sequence's elements,
// nothing for the empty sequence `()`.
func pointValues(value ast.Node) []ast.Node {
	if _, ok := value.(*ast.NullExpr); ok {
		return nil
	}
	return sequenceElements(value)
}
