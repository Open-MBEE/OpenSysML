package view

import (
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/ir/imagefile"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view/route"
)

// Drawio writes the rendering as an uncompressed diagrams.net (draw.io) file:
// one mxGraphModel whose vertices and edges carry the rendering's geometry.
func (r *Rendering) Drawio() (string, error) { return r.DrawioWith(Options{}) }

// DrawioWith writes the rendering as a draw.io file under options; every semantic
// cell is an <object> carrying the element's qualified name, kind, view and declaration.
func (r *Rendering) DrawioWith(options Options) (string, error) {
	return r.drawioContext(context.Background(), options)
}

func (r *Rendering) drawioContext(ctx context.Context, options Options) (string, error) {
	r, w, err := r.drawioPrepare(ctx, options, nil)
	if err != nil {
		return "", err
	}
	return w.document(r, options), nil
}

// drawioPrepare checks options and normalizes the rendering the way the file
// shows it — shown elements, folded compartments, stand-ins dropped, partial
// placement omitted — and settles every box, so that the rendering returned is
// the one whose node ids and edge indices the file's cell ids name.
func (r *Rendering) drawioPrepare(ctx context.Context, options Options, unpolished map[int][]Point) (*Rendering, *drawioWriter, error) {
	if !r.supportsForm(FormDrawio) {
		return nil, nil, r.wrongFormError(FormDrawio)
	}
	if err := options.Palette.check(); err != nil {
		return nil, nil, err
	}
	if err := options.Unplaced.check(); err != nil {
		return nil, nil, err
	}
	if err := options.Ports.check(); err != nil {
		return nil, nil, err
	}
	r = r.sharingRoles(options.Roles).showing(options.Show)
	if options.Unplaced != UnplacedStrip || options.Compartments.automatic() {
		r = foldCompartments(withoutStandIns(r), options.Compartments)
	}
	if p := placeRendering(r); p.partial() && options.Unplaced != UnplacedStrip {
		r = p.omit(r)
	}
	w := &drawioWriter{
		arranger:  newArranger(labelsOf(r.Roots, false, nil, r.Shown), r.portView(options.Ports)),
		fills:     familyFills{palette: options.Palette, tree: r.Kind == KindTree, sequence: r.Kind == KindSequence},
		names:     map[string]drawioName{},
		links:     options.Links,
		view:      r.View,
		cells:     map[string]bool{},
		portBoxes: map[string]drawioBox{},
		fqns:      map[string]bool{},
		items:     map[string]bool{},
		steered:   map[drawioSteered]bool{},
	}
	if r.Kind == KindAction {
		w.used = r.usedPorts(w.ports)
		w.labels.listedPin = r.listedPin(func(node *Node, port Port) bool { return w.used[node.ID][port.ID] })
	}
	for _, root := range r.Roots {
		w.fills.collect(root)
		w.collectItems(root)
	}
	w.layer(ctx, r, options)
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	w.layout(r)
	w.render = drawioRenderOptions(r, options, w.layered)
	if w.layered != "" && options.Direction != "" {
		w.render += " " + drawioDirectionOption + string(options.Direction)
	}
	for _, edge := range r.Edges {
		if len(edge.Route) > 0 {
			w.steered[drawioSteered{edge.Origin, edge.InheritedBy, edge.Kind}] = true
		}
	}
	edges, err := w.routeEdges(r, unpolished)
	if err != nil {
		return nil, nil, err
	}
	routed := *r
	routed.Edges = edges
	r = &routed
	w.edgeIDs = drawioEdgeIDs(r.Edges)
	return r, w, nil
}

// placing is the layout the draw.io form settles the nodes no Layout places with: empty is
// Graphviz's layered layout where a dot runs and the grid where none does.
type placing string

// placingGrid is the grid whatever the host runs, the baseline of a file the grid laid out.
const placingGrid placing = "grid"

// layer takes the box Graphviz's layered layout gives every node of a rendering nothing places,
// ahead of the grid; a Layout, a Route, a picture or a placed note or swimlane keeps the grid.
func (w *drawioWriter) layer(ctx context.Context, r *Rendering, options Options) {
	nodes := drawioNodes(r.Roots)
	if options.placing == placingGrid || len(nodes) == 0 || placeRendering(r).positioned() ||
		slices.ContainsFunc(r.Notes, func(note Note) bool { return note.HasSize }) ||
		slices.ContainsFunc(nodes, func(node *Node) bool { return node.Geometry.placed() }) {
		return
	}
	if slices.ContainsFunc(nodes, func(node *Node) bool { return node.Kind == swimlaneKind }) {
		w.gridded = "the layered layout sets no swimlanes side by side"
		return
	}
	version, err := graphvizVersion(ctx)
	if err != nil {
		w.gridded = err.Error()
		return
	}
	positions, err := r.layeredContext(ctx, &w.arranger, r.flow(options.Direction), true)
	if err != nil {
		w.gridded = err.Error()
		return
	}
	for id, box := range positions {
		box.X, box.Y = box.X+drawioGridGap, box.Y+drawioGridGap
		positions[id] = box
	}
	w.positions, w.layered = positions, drawioLayeredBy+version
}

// graphvizVersions holds the version each dot reported, by its path, size and modification time.
var graphvizVersions sync.Map

// graphvizVersion is the version of the dot the layered layout runs, asked of each dot once.
func graphvizVersion(ctx context.Context) (string, error) {
	path, err := layout.Locate()
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("%s %d %d", path, info.Size(), info.ModTime().UnixNano())
	if version, ok := graphvizVersions.Load(key); ok {
		return version.(string), nil
	}
	ctx, cancel := context.WithTimeout(ctx, layeredTimeout)
	defer cancel()
	version, err := layout.VersionContext(ctx, path)
	if err != nil {
		return "", err
	}
	graphvizVersions.Store(key, version)
	return version, nil
}

// drawioLayeredBy opens the record of the layout that placed a file's nodes: Graphviz's, then its version.
const drawioLayeredBy = "graphviz:"

// drawioWriter composes one draw.io file from a rendering.
type drawioWriter struct {
	// layered records the layered layout that placed the nodes, gridded why the grid did instead; both empty
	// where the rendering is not one the layered layout places.
	layered, gridded string
	// top is the cell the drawing's cells are children of: the view frame, the layer where there is none.
	top string
	// sections counts the body sections being written, whose nodes get no fqn.
	sections int
	arranger
	fills familyFills
	used  map[string]map[string]bool
	links Links
	view  string
	// render is the record of the options that decide which elements the file draws, written on every semantic cell.
	render    string
	cells     map[string]bool        // the cell IDs written, the ends an edge may attach to
	portBoxes map[string]drawioBox   // port cell ID -> its box in canvas coordinates
	fqns      map[string]bool        // the qualified names written on cells so far
	items     map[string]bool        // the item boxes the flows on a connection line are drawn as, and the n-ary dots
	names     map[string]drawioName  // cell ID -> where its label shows the declared name
	edgeIDs   map[[2]string]string   // edge ends -> its cell ID, the anchor an edge note joins
	steered   map[drawioSteered]bool // the edges a Route of the model gives waypoints, not the router alone
	b         strings.Builder
}

// drawioSteered names an edge by what its Route is about: its element, the owner inheriting it, its kind.
type drawioSteered struct {
	origin, inheritedBy Origin
	kind                EdgeKind
}

// drawioBox is an axis-aligned box in canvas coordinates: the top-left corner
// and the size, as DiagramLayout states them and draw.io stores them.
type drawioBox struct {
	X, Y, Width, Height float64
}

// relativeTo is the box in a parent's coordinates: draw.io stores a child
// vertex's geometry relative to its parent's top-left corner.
func (b drawioBox) relativeTo(parent drawioBox) drawioBox {
	return drawioBox{X: b.X - parent.X, Y: b.Y - parent.Y, Width: b.Width, Height: b.Height}
}

// right and bottom are the box's far edges.
func (b drawioBox) right() float64  { return b.X + b.Width }
func (b drawioBox) bottom() float64 { return b.Y + b.Height }

// overlaps reports whether b and o share an area.
func (b drawioBox) overlaps(o drawioBox) bool {
	return b.X < o.right() && o.X < b.right() && b.Y < o.bottom() && o.Y < b.bottom()
}

// contains reports whether o lies within b.
func (b drawioBox) contains(o drawioBox) bool {
	return o.X >= b.X && o.Y >= b.Y && o.right() <= b.right() && o.bottom() <= b.bottom()
}

// The spacing the grid lays unplaced nodes out with, and the padding a
// container keeps about its nested children, in draw.io pixels.
const (
	// drawioGridGap leaves a corridor between neighbours for the router: its
	// clearance on both sides, the two half port squares, and one nudging lane.
	drawioGridGap = 2*route.Clearance + route.PortSize + route.Nudging
	// drawioNestedGap parts nested members from each other and from their
	// header by the same corridor.
	drawioNestedGap   = drawioGridGap
	drawioNestedPad   = 16
	drawioPortSize    = 12
	drawioMinWidth    = 100
	drawioPageWidth   = 827
	drawioPageHeight  = 1169
	drawioGlyphSize   = 20
	drawioFinalSize   = 30
	drawioChoiceSize  = 40
	drawioBarLength   = 120
	drawioBarWidth    = 10
	drawioJunctionDim = 12
)

// drawioGlyphSizeOf is the fixed size a notation symbol is drawn at, when the
// node is one: a dot, a ring, a bar, a diamond.
func drawioGlyphSizeOf(node *Node) (width, height float64, ok bool) {
	switch {
	case !isSymbolKind(node.Kind) || isPortKind(node.Kind):
		return 0, 0, false
	case node.Kind == "final":
		return drawioFinalSize, drawioFinalSize, true
	case node.Kind == "junction", isDotKind(node.Kind):
		return drawioJunctionDim, drawioJunctionDim, true
	case isBarKind(node.Kind):
		return drawioBarLength, drawioBarWidth, true
	case isHistoryKind(node.Kind):
		return drawioFinalSize, drawioFinalSize, true
	case node.Kind == "decision" || node.Kind == "choice" || node.Kind == "merge":
		return drawioChoiceSize, drawioChoiceSize, true
	default:
		return drawioGlyphSize, drawioGlyphSize, true
	}
}

// document writes the whole file: the leading comments, the model and its cells.
func (w *drawioWriter) document(r *Rendering, options Options) string {
	w.b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	title := r.View + " — " + string(r.Kind) + " rendering"
	if r.Stated != "" {
		title += " (" + r.Stated + ")"
	}
	w.comment(title)
	if r.blank() {
		w.comment(r.blankReason(FormDrawio))
	}
	if w.grid > 0 {
		w.comment(fmt.Sprintf(`%d node(s) were not laid out and sit on a grid: the draw.io desktop command line (32 or later) arranges them with its normalize option and layout [{"layout":"elkLayered"}], the editor with Arrange › Layout`, w.grid))
	}
	for _, notice := range w.notices(r, options) {
		w.comment("notice: " + notice)
	}
	w.b.WriteString(`<mxfile host="OpenSysML" type="device" compressed="false">` + "\n")
	w.b.WriteString("  <diagram")
	w.attr("id", drawioDiagramID(r.View))
	w.attr("name", r.View)
	w.b.WriteString(">\n")
	w.b.WriteString(`    <mxGraphModel dx="0" dy="0" grid="1" gridSize="10" guides="1" tooltips="1" connect="1" arrows="1" fold="1" page="1" pageScale="1"`)
	width, height := drawioPage(r.Canvas, w.frameRoom(r))
	w.attr("pageWidth", formatCoord(width))
	w.attr("pageHeight", formatCoord(height))
	if r.Canvas != nil && r.Canvas.Unit != "" {
		w.attr("unit", r.Canvas.Unit)
	}
	w.b.WriteString(` math="0" shadow="0">` + "\n")
	// The page records its view and the render options too, as draw.io keeps a page's data: on its root cell,
	// which outlives every cell a user deletes and which renaming the page does not change.
	w.b.WriteString("      <root>\n        <object label=\"\"")
	w.attr("view", w.view)
	w.attr("render", w.render)
	w.b.WriteString(" id=\"0\">\n          <mxCell/>\n        </object>\n        <mxCell id=\"1\" parent=\"0\"/>\n")
	w.top = "1"
	if r.Frame != nil {
		w.top = drawioFrameID
	}
	w.writeFrame(r, width, height)
	refusals := r.pictureRefusals()
	for i, picture := range r.Pictures {
		if !picture.Above && refusals[i] == nil {
			w.writePicture(i, picture)
		}
	}
	for _, root := range r.Roots {
		w.writeNode(root, w.top, "")
	}
	for i, edge := range r.Edges {
		w.writeEdge(i, edge)
	}
	w.writeNotes(r)
	for i, picture := range r.Pictures {
		if picture.Above && refusals[i] == nil {
			w.writePicture(i, picture)
		}
	}
	w.b.WriteString("      </root>\n    </mxGraphModel>\n  </diagram>\n</mxfile>\n")
	return w.b.String()
}

// frameRoom is the drawing's extent grown for the frame's info compartments, so that on a page fitted
// to it one the margin does not hold lies beside the drawing, and the top-right one beside the name.
func (w *drawioWriter) frameRoom(r *Rendering) drawioBox {
	extent := w.extent
	if r.Frame == nil {
		return extent
	}
	tab, _ := w.labels.dotTextBox([]string{r.Frame.NameLine()})
	var right, bottom float64
	for _, c := range r.Frame.Compartments() {
		cw, ch := w.labels.dotTextBox(c.Lines)
		switch {
		case c.Corner != FrameTopRight:
			if ch > drawioGridGap {
				bottom = math.Max(bottom, ch)
			}
		case ch > extent.Y:
			right = cw
		}
		if c.Corner == FrameTopRight {
			extent.Width = math.Max(extent.Width, tab+8+cw-drawioGridGap-extent.X)
		}
	}
	extent.Width += right
	extent.Height += bottom
	return extent
}

// drawioPage is the page the model states: the canvas's size when it has one,
// else A4 portrait grown to hold the drawing.
func drawioPage(canvas *Canvas, extent drawioBox) (width, height float64) {
	if canvas != nil && canvas.HasSize {
		return canvas.Width, canvas.Height
	}
	return math.Max(drawioPageWidth, math.Ceil(extent.right()+drawioGridGap)), math.Max(drawioPageHeight, math.Ceil(extent.bottom()+drawioGridGap))
}

// drawioRenderOptions records the options that decide which elements an export draws — the depth, what is included,
// shown, folded and left unplaced — so an import can tell a cell the user deleted from one the export never wrote.
func drawioRenderOptions(r *Rendering, options Options, layered string) string {
	parts := []string{"depth=" + strconv.Itoa(r.Depth)}
	// Included elements the view draws anyway add no cell and move none, so they are no difference.
	included := 0
	if r.includeDrew {
		included = len(r.Included) + len(r.IncludedPastFilters)
	}
	if included > 0 {
		parts = append(parts, "include="+strconv.Itoa(included))
	}
	for _, option := range []struct{ name, value, byDefault string }{
		{"ports", string(options.Ports), string(PortsMinimal)},
		{"compartments", string(options.Compartments), string(CompartmentsPositioned)},
		{"roles", string(options.Roles), string(RolesSeparate)},
		{"unplaced", string(options.Unplaced), string(UnplacedOmit)},
	} {
		if option.value != "" && option.value != option.byDefault {
			parts = append(parts, option.name+"="+option.value)
		}
	}
	shown := make([]string, 0, len(options.Show))
	for element, on := range options.Show {
		shown = append(shown, string(element)+":"+strconv.FormatBool(on))
	}
	if len(shown) > 0 {
		slices.Sort(shown)
		parts = append(parts, "show="+strings.Join(shown, ","))
	}
	if layered != "" {
		parts = append(parts, drawioLayoutOption+layered)
	}
	return strings.Join(parts, " ")
}

// drawioLayoutOption names, in a file's record of its render options, the layout that placed its nodes; a file the grid laid out has none.
const drawioLayoutOption = "layout="

// drawioDirectionOption names, in that record, the direction a layered file was asked to flow in over the view's own.
const drawioDirectionOption = "direction="

// drawioDirectionOf is the direction a record of render options names, empty when it names none.
func drawioDirectionOf(render string) Direction {
	for _, field := range strings.Fields(render) {
		if name, ok := strings.CutPrefix(field, drawioDirectionOption); ok {
			// The file is its author's: a name that is no direction is not handed to Graphviz.
			direction, _ := ParseDirection(name)
			return direction
		}
	}
	return ""
}

// drawioLayoutOf splits a record of render options into the layout it names and the rest, less the layout's direction.
func drawioLayoutOf(render string) (layout, rest string) {
	fields := strings.Fields(render)
	kept := fields[:0]
	for _, field := range fields {
		if name, ok := strings.CutPrefix(field, drawioLayoutOption); ok {
			layout = name
			continue
		}
		if strings.HasPrefix(field, drawioDirectionOption) {
			continue
		}
		kept = append(kept, field)
	}
	return layout, strings.Join(kept, " ")
}

// drawioDiagramID is the diagram's stable identifier, the view's name made safe
// for an XML ID.
func drawioDiagramID(view string) string {
	return strings.NewReplacer("::", "-", " ", "_").Replace(view)
}

// LaneNotices says which flows of a view placing a swimlane are drawn over another flow's placed
// swimlane and its steps, the Layouts stated nearer than the frame between them needs.
func (r *Rendering) LaneNotices(options Options) []string {
	if r.Kind != KindAction || !slices.ContainsFunc(drawioNodes(r.Roots), func(n *Node) bool { return n.Kind == swimlaneKind && n.Geometry.placed() }) {
		return nil
	}
	_, w, err := r.drawioPrepare(context.Background(), options, nil)
	if err != nil {
		return nil
	}
	return w.crowded
}

// notices are what the file does not represent, written as leading comments.
func (w *drawioWriter) notices(r *Rendering, options Options) []string {
	notices := append([]string(nil), r.notices()...)
	if w.unrouted {
		notices = append(notices, "edges not routed: this build runs no router; draw.io routes them when the file opens")
	}
	notices = append(notices, w.crowded...)
	for _, i := range w.unroutable {
		notices = append(notices, fmt.Sprintf("edge %s not routed: the router found no path at this layout; draw.io routes it when the file opens", w.edgeName(r.Edges[i])))
	}
	if options.Style != "" && options.Style != StylePilot {
		notices = append(notices, styleNotice(options.Style))
	}
	if options.Lines.routed() {
		notices = append(notices, linesNotice(options.Lines, FormDrawio))
	}
	if w.gridded != "" {
		notices = append(notices, "laid out on a grid, not layered: "+w.gridded)
	}
	if direction := r.flow(options.Direction); direction != "" && w.layered == "" {
		notices = append(notices, fmt.Sprintf("direction %s not applied; draw.io keeps the stated positions and the grid", direction))
	}
	if r.Kind == KindAction {
		if pins := r.undrawnPins(func(node *Node, port Port) bool { return w.used[node.ID][port.ID] || w.labels.lists(node, port) }); len(pins) > 0 {
			notices = append(notices, fmt.Sprintf("%d pin(s) not drawn (%s); draw.io draws the pins an edge ends at", len(pins), strings.Join(pins, ", ")))
		}
	}
	if len(r.Pictures) > 0 {
		notices = append(notices, refusedPictureNotices(r.Pictures, r.pictureRefusals())...)
	}
	return notices
}

// comment writes one leading XML comment; a comment holds no `--`, however long the run of hyphens.
func (w *drawioWriter) comment(text string) {
	for strings.Contains(text, "--") {
		text = strings.ReplaceAll(text, "--", "- -")
	}
	w.b.WriteString("<!-- " + text + " -->\n")
}

// attr writes one attribute, its value escaped by encoding/xml.
func (w *drawioWriter) attr(name, value string) {
	w.b.WriteString(" " + name + `="`)
	_ = xml.EscapeText(&w.b, []byte(value))
	w.b.WriteString(`"`)
}

// The indentation of what the writer puts under <root>: a cell or the <object>
// wrapping one, what sits inside it, and what sits inside the wrapped cell.
const (
	drawioCellIndent        = "        "
	drawioCellBodyIndent    = drawioCellIndent + "  "
	drawioWrappedBodyIndent = drawioCellBodyIndent + "  "
)

// openCell opens a plain cell under <root>, up to its attributes.
func (w *drawioWriter) openCell() {
	w.b.WriteString(drawioCellIndent + "<mxCell")
}

// closeCell closes a plain cell under <root>.
func (w *drawioWriter) closeCell() {
	w.b.WriteString(drawioCellIndent + "</mxCell>\n")
}

// drawioObject are the attributes a semantic cell's <object> carries.
type drawioObject struct {
	id, label, fqn, kind, link string
	name                       drawioName
}

// drawioName is where a cell's label shows the declared name of its element,
// the token a rename of the cell rewrites; Len 0 when the label shows none.
type drawioName struct {
	Offset, Len int
}

// openObject writes the <object> wrapper of a semantic cell and opens the cell
// it wraps, up to its attributes; the view is every cell's, the fqn and link those with one.
func (w *drawioWriter) openObject(o drawioObject) {
	w.b.WriteString(drawioCellIndent + "<object")
	w.attr("id", o.id)
	w.attr("label", o.label)
	if o.fqn != "" {
		w.attr("fqn", o.fqn)
		w.fqns[o.fqn] = true
	}
	w.attr("kind", o.kind)
	w.attr("view", w.view)
	if w.fills.palette != "" {
		w.attr("palette", string(w.fills.palette))
	}
	w.attr("render", w.render)
	if o.link != "" {
		w.attr("link", o.link)
	}
	if o.name.Len > 0 && w.names != nil {
		w.names[o.id] = o.name
	}
	w.b.WriteString(">\n" + drawioCellBodyIndent + "<mxCell")
}

// closeObject closes the cell openObject opened and its <object> wrapper.
func (w *drawioWriter) closeObject() {
	w.b.WriteString(drawioCellBodyIndent + "</mxCell>\n" + drawioCellIndent + "</object>\n")
}

// nodeName locates shown(node)'s token in the label headerLines joins: after
// the keyword line and the head's usage prefix, as the labeller places it.
func (w *drawioWriter) nodeName(node *Node) drawioName {
	before, name := w.labels.headName(node)
	if name == "" {
		return drawioName{}
	}
	offset := len(before)
	if keyword := w.labels.keyword(node); keyword != "" {
		offset += len(keyword) + 1
	}
	return drawioName{Offset: offset, Len: len(name)}
}

// drawioPortName locates a port's name in its pin label, after the usage prefix
// displayName writes; a synthesized name is drawn as none.
func drawioPortName(port Port) drawioName {
	if port.Name == "" || port.NameSynthesized {
		return drawioName{}
	}
	return drawioName{Offset: len(usagePrefix(port.Inherited)), Len: len(port.Name)}
}

// drawioEdgeName is an edge's whole label when that is its name alone; a label
// carrying a trigger, guard or pins shows no name to rename.
func drawioEdgeName(edge Edge) drawioName {
	if edge.Name == "" || edge.Label != edge.Name {
		return drawioName{}
	}
	return drawioName{Len: len(edge.Label)}
}

// link is a declaration's site, `file:line`, or the link template's URL when
// one is set; nothing for an origin with no source.
func (w *drawioWriter) link(origin Origin, elementID string) string {
	if url, ok := w.links.URL(origin, elementID); ok {
		return url
	}
	if !origin.Located() || w.links.Sites == nil {
		return ""
	}
	site, ok := w.links.Sites(origin)
	if !ok || site.File == "" {
		return ""
	}
	return fmt.Sprintf("%s:%d", site.File, site.Line)
}

// fqn is a node's qualified name: the declaration's when its site is known, else the
// exposed name under its container's; a synthesized name is none.
func (w *drawioWriter) fqn(node *Node, parent string) string {
	if name := w.siteName(node.Origin); name != "" {
		return name
	}
	return fqnOf(node, parent)
}

// siteName is the qualified name a declaration's site states, when Sites knows it.
func (w *drawioWriter) siteName(origin Origin) string {
	if w.links.Sites == nil || !origin.Located() {
		return ""
	}
	site, ok := w.links.Sites(origin)
	if !ok {
		return ""
	}
	return site.QualifiedName
}

// fqnOf is a node's qualified name from its label: a root's name as the view
// exposes it, a nested node's under its container's; a synthesized name is none,
// but a start or done is the owner's member a Layout names it as.
func fqnOf(node *Node, parent string) string {
	if node.Member != "" && parent != "" {
		return parent + "::" + node.Member
	}
	if node.Name == "" || node.NameSynthesized {
		return ""
	}
	if parent == "" || strings.Contains(node.Name, "::") {
		return node.Name
	}
	return parent + "::" + node.Name
}

// writeNode writes a node's cell under a parent cell, then its compartments,
// ports and children; a node the rendering lists twice is drawn where first met.
func (w *drawioWriter) writeNode(node *Node, parent, parentFQN string) {
	if w.cells[node.ID] {
		return
	}
	box := w.boxes[node.ID]
	rel := box
	if parent != w.top {
		rel = box.relativeTo(w.boxes[parent])
	}
	fqn := w.fqn(node, parentFQN)
	if w.sections > 0 || bodySectionKind(node.Kind) {
		fqn = "" // a body section and its nodes: the body is an anonymous action, so no name reaches them
	}
	if node.Kind == swimlaneKind {
		fqn = "" // a swimlane is no element: its nodes keep the names the flow gives them
	}
	nested := fqn
	if nested == "" {
		nested = parentFQN
	}
	compartments := w.compartments(node)
	header := w.headerHeight(node)
	ellipsis := w.ellipsisHeight(node)
	label, name := strings.Join(w.headerLines(node), "\n"), w.nodeName(node)
	if isDotKind(node.Kind) {
		// §8.2.3.13's cdot-label: the name alone beside the dot, nothing for none.
		label, name = "", drawioName{}
		if before, head := w.labels.headName(node); head != "" {
			label, name = before+head, drawioName{Offset: len(before), Len: len(head)}
		}
	}
	w.openObject(drawioObject{id: node.ID, label: label, fqn: fqn, kind: node.Kind, link: w.link(node.Origin, node.ElementID), name: name})
	w.attr("style", w.nodeStyle(node, header, len(compartments) > 0 || ellipsis > 0))
	w.b.WriteString(` vertex="1"`)
	if collapsed(node) {
		w.b.WriteString(` collapsed="1"`)
	}
	w.attr("parent", parent)
	w.b.WriteString(">\n")
	if collapsed(node) {
		w.geometry(drawioWrappedBodyIndent, drawioBox{X: rel.X, Y: rel.Y, Width: rel.Width, Height: header}, &rel)
	} else {
		w.geometry(drawioWrappedBodyIndent, rel, nil)
	}
	w.closeObject()
	w.cells[node.ID] = true
	y := header
	for i, compartment := range compartments {
		height := w.compartmentHeight(node, compartment)
		w.writeCompartment(fmt.Sprintf("%s:c%d", node.ID, i), node, compartment, drawioBox{Y: y, Width: box.Width, Height: height})
		y += height
	}
	w.writeMark(node)
	if ellipsis > 0 {
		// A stated box too short for the mark keeps it inside, at its lower left.
		y = math.Min(y, math.Max(0, box.Height-ellipsis))
		w.writeTextCell(node.ID+":ellipsis", node, ellipsisMark, drawioBox{Y: y, Width: box.Width, Height: ellipsis})
	}
	w.writePorts(node, nested)
	if bodySectionKind(node.Kind) {
		w.sections++
		defer func() { w.sections-- }()
	}
	for _, child := range node.Children {
		w.writeNode(child, node.ID, nested)
	}
}

// writeCompartment writes one compartment as a text cell stacked in its node.
func (w *drawioWriter) writeCompartment(id string, node *Node, compartment Compartment, box drawioBox) {
	w.writeTextCell(id, node, strings.Join(w.compartmentLines(compartment), "\n"), box)
}

// writeTextCell writes a text cell stacked in its node: a compartment, or the
// ellipsis under them.
func (w *drawioWriter) writeTextCell(id string, node *Node, value string, box drawioBox) {
	w.openCell()
	w.attr("id", id)
	w.attr("value", value)
	w.attr("style", "text;html=0;whiteSpace=wrap;strokeColor=inherit;fillColor=none;align=left;verticalAlign=top;spacingLeft=4;spacingRight=4;overflow=hidden;rotatable=0;portConstraint=eastwest;"+drawioFontStyle(node.Style))
	w.b.WriteString(` vertex="1"`)
	w.attr("parent", node.ID)
	w.b.WriteString(">\n")
	w.geometry(drawioCellBodyIndent, box, nil)
	w.closeCell()
}

// writePorts writes a node's drawn ports as small border cells, inputs left, outputs
// right, the rest along the top, each at a fraction of the edge unless its Layout places it.
func (w *drawioWriter) writePorts(node *Node, fqn string) {
	ports := w.ports.of(node)
	if len(ports) == 0 {
		return
	}
	sides := map[PortDirection][]Port{}
	for _, port := range ports {
		sides[drawioPortSide(port)] = append(sides[drawioPortSide(port)], port)
	}
	box := w.boxes[node.ID]
	for _, port := range ports {
		side := drawioPortSide(port)
		index, count := drawioPortIndex(sides[side], port), len(sides[side])
		fraction := float64(index+1) / float64(count+1)
		id := node.ID + ":" + port.ID
		portFQN := w.siteName(port.Origin)
		if portFQN == "" && fqn != "" && port.Name != "" && !port.NameSynthesized {
			portFQN = fqn + "::" + port.Name
		}
		w.openObject(drawioObject{id: id, label: w.ports.pinLabel(port), fqn: portFQN, kind: drawioPortKind(port), link: w.link(port.Origin, port.ElementID), name: drawioPortName(port)})
		w.attr("style", drawioPortStyle(port, side)+drawioStyleOf(nil, ""))
		w.b.WriteString(` vertex="1"`)
		w.attr("parent", node.ID)
		w.b.WriteString(">\n")
		w.portGeometry(drawioWrappedBodyIndent, port, box, side, fraction)
		w.portBoxes[id] = portCellBox(box, routeSide(side), fraction, port.Geometry)
		w.closeObject()
		w.writePinArrow(node, id, port, box, side, fraction)
		w.cells[id] = true
	}
}

// portGeometry writes a port cell's geometry: where its Layout places it,
// relative to its owner's box, else at its fraction of the owner's side.
func (w *drawioWriter) portGeometry(indent string, port Port, box drawioBox, side PortDirection, fraction float64) {
	if g := port.Geometry; g.placed() {
		size := drawioBox{Width: drawioPortSize, Height: drawioPortSize}
		if g.HasSize {
			size = drawioBox{Width: g.Width, Height: g.Height}
		}
		w.geometry(indent, drawioBox{X: g.X - box.X, Y: g.Y - box.Y, Width: size.Width, Height: size.Height}, nil)
		return
	}
	w.relativeGeometry(indent, side, fraction)
}

// writePinArrow sets the pin's direction arrow (§8.2.3.17 pdh, pdv) as a text
// cell of the owner over the pin, placed as the pin is; a port with no
// direction gets none. The pin cell itself stays childless, a port of the owner.
func (w *drawioWriter) writePinArrow(node *Node, pin string, port Port, box drawioBox, side PortDirection, fraction float64) {
	if !port.Parameter {
		return
	}
	arrow := pinArrow(port.Direction, drawioPinSide(port, box, side))
	if arrow == "" {
		return
	}
	w.openCell()
	w.attr("id", pin+":arrow")
	w.attr("value", arrow)
	w.attr("style", "text;html=0;fontSize=8;align=center;verticalAlign=middle;strokeColor=none;fillColor=none;movable=0;resizable=0;rotatable=0;deletable=0;editable=0;connectable=0;")
	w.b.WriteString(` vertex="1"`)
	w.attr("parent", node.ID)
	w.b.WriteString(">\n")
	w.portGeometry(drawioCellBodyIndent, port, box, side, fraction)
	w.closeCell()
}

// drawioPinSide is the side of its owner a pin sits on: the one nearest its
// placed box, else the side its direction gives it (an input left, an output right).
func drawioPinSide(port Port, box drawioBox, side PortDirection) boundarySide {
	if g := port.Geometry; g.placed() {
		size := float64(drawioPortSize)
		w, h := size, size
		if g.HasSize {
			w, h = g.Width, g.Height
		}
		cx, cy := g.X+w/2-box.X, g.Y+h/2-box.Y
		nearest, best := leftSide, cx
		for _, candidate := range []struct {
			side boundarySide
			dist float64
		}{{rightSide, box.Width - cx}, {topSide, cy}, {bottomSide, box.Height - cy}} {
			if candidate.dist < best {
				nearest, best = candidate.side, candidate.dist
			}
		}
		return nearest
	}
	switch side {
	case PortIn:
		return leftSide
	case PortOut:
		return rightSide
	}
	return topSide
}

// drawioMarkStyle is the filled figure in a node's top-left corner: the send
// action's pentagon pointing out of the node, the accept action's notched flag.
func drawioMarkStyle(kind string) string {
	switch kind {
	case sendActionKind:
		return "shape=mxgraph.basic.polygon;polyCoords=[[0,0],[0.7,0],[1,0.5],[0.7,1],[0,1]];polyline=0;fillColor=#000000;strokeColor=none;movable=0;resizable=0;rotatable=0;deletable=0;editable=0;connectable=0;"
	case acceptActionKind:
		return "shape=mxgraph.basic.polygon;polyCoords=[[0,0],[1,0],[1,1],[0,1],[0.3,0.5]];polyline=0;fillColor=#000000;strokeColor=none;movable=0;resizable=0;rotatable=0;deletable=0;editable=0;connectable=0;"
	}
	return ""
}

// writeMark sets a node's corner figure as a cell at its top-left, inside the box.
func (w *drawioWriter) writeMark(node *Node) {
	style := drawioMarkStyle(node.Kind)
	if style == "" {
		return
	}
	w.openCell()
	w.attr("id", node.ID+":mark")
	w.attr("value", "")
	w.attr("style", style)
	w.b.WriteString(` vertex="1"`)
	w.attr("parent", node.ID)
	w.b.WriteString(">\n")
	w.geometry(drawioCellBodyIndent, drawioBox{X: 4, Y: 4, Width: drawioMarkWidth, Height: drawioMarkHeight}, nil)
	w.closeCell()
}

// The size of a node's corner figure.
const (
	drawioMarkWidth  = 12
	drawioMarkHeight = 9
)

// drawioPortKind names a port cell's kind: a pin's direction, else `port`.
func drawioPortKind(port Port) string {
	if port.Parameter {
		return "parameter"
	}
	return "port"
}

// drawioPortSide is the border a port sits on: PortIn the left, PortOut the
// right, every other the top.
func drawioPortSide(port Port) PortDirection {
	switch port.Direction {
	case PortIn, PortOut:
		return port.Direction
	}
	return PortUndirected
}

func drawioPortIndex(ports []Port, port Port) int {
	for i, p := range ports {
		if p.ID == port.ID {
			return i
		}
	}
	return 0
}

// drawioPortStyle is a port square's style: its label beside it, inside the owner.
func drawioPortStyle(port Port, side PortDirection) string {
	base := "rounded=0;whiteSpace=wrap;html=0;fontSize=10;"
	if port.Parameter {
		base = "rounded=1;arcSize=30;whiteSpace=wrap;html=0;fontSize=10;"
	}
	switch side {
	case PortIn:
		return base + "labelPosition=right;verticalLabelPosition=middle;align=left;verticalAlign=middle;"
	case PortOut:
		return base + "labelPosition=left;verticalLabelPosition=middle;align=right;verticalAlign=middle;"
	}
	return base + "labelPosition=center;verticalLabelPosition=top;align=center;verticalAlign=bottom;"
}

// relativeGeometry writes a port's geometry as a fraction of its owner's
// border, offset to centre the square on the edge.
func (w *drawioWriter) relativeGeometry(indent string, side PortDirection, fraction float64) {
	x, y := fraction, 0.0
	switch side {
	case PortIn:
		x, y = 0, fraction
	case PortOut:
		x, y = 1, fraction
	}
	w.openGeometry(indent)
	w.attr("x", formatCoord(x))
	w.attr("y", formatCoord(y))
	w.attr("width", formatCoord(drawioPortSize))
	w.attr("height", formatCoord(drawioPortSize))
	w.b.WriteString(` relative="1" as="geometry">` + "\n")
	w.b.WriteString(indent + `  <mxPoint x="-6" y="-6" as="offset"/>` + "\n")
	w.closeGeometry(indent)
}

// openGeometry opens a cell's mxGeometry at indent, up to its attributes.
func (w *drawioWriter) openGeometry(indent string) {
	w.b.WriteString(indent + "<mxGeometry")
}

// closeGeometry closes an mxGeometry opened at indent with children.
func (w *drawioWriter) closeGeometry(indent string) {
	w.b.WriteString(indent + "</mxGeometry>\n")
}

// geometry writes an mxGeometry: the box, and the full box a collapsed cell
// expands to.
func (w *drawioWriter) geometry(indent string, box drawioBox, alternate *drawioBox) {
	w.openGeometry(indent)
	if box.X != 0 {
		w.attr("x", formatCoord(box.X))
	}
	if box.Y != 0 {
		w.attr("y", formatCoord(box.Y))
	}
	w.attr("width", formatCoord(box.Width))
	w.attr("height", formatCoord(box.Height))
	w.b.WriteString(` as="geometry"`)
	if alternate == nil {
		w.b.WriteString("/>\n")
		return
	}
	w.b.WriteString(">\n")
	w.b.WriteString(indent + "  <mxRectangle")
	w.attr("width", formatCoord(alternate.Width))
	w.attr("height", formatCoord(alternate.Height))
	w.b.WriteString(` as="alternateBounds"/>` + "\n")
	w.closeGeometry(indent)
}

// writePoints writes a route's waypoints.
func (w *drawioWriter) writePoints(indent string, points []Point) {
	if len(points) == 0 {
		return
	}
	w.b.WriteString(indent + `<Array as="points">` + "\n")
	for _, p := range points {
		w.b.WriteString(indent + "  <mxPoint")
		w.attr("x", formatCoord(p.X))
		w.attr("y", formatCoord(p.Y))
		w.b.WriteString("/>\n")
	}
	w.b.WriteString(indent + "</Array>\n")
}

// nodeStyle is a node cell's style: a swimlane stacking compartments and
// children under its header, a glyph's shape, a rounded or square box.
func (w *drawioWriter) nodeStyle(node *Node, header float64, compartmented bool) string {
	var style string
	switch {
	case isSymbolKind(node.Kind) && !isPortKind(node.Kind):
		style = drawioGlyphStyle(node)
	case compartmented && len(node.Children) == 0:
		style = fmt.Sprintf("swimlane;html=0;whiteSpace=wrap;fontStyle=1;align=center;verticalAlign=top;childLayout=stackLayout;horizontal=1;startSize=%s;horizontalStack=0;resizeParent=1;resizeParentMax=0;resizeLast=0;collapsible=1;marginBottom=0;", formatCoord(header))
	case compartmented || len(node.Children) > 0:
		style = fmt.Sprintf("swimlane;html=0;whiteSpace=wrap;fontStyle=1;align=center;verticalAlign=top;startSize=%s;collapsible=1;", formatCoord(header))
		if dashedFrameKind(node.Kind) {
			style = fmt.Sprintf("swimlane;html=0;whiteSpace=wrap;dashed=1;align=left;verticalAlign=top;startSize=%s;collapsible=0;", formatCoord(header))
		}
	default:
		style = w.plainStyle(node)
	}
	if w.labels.skin.rounded(node.Kind) && !strings.HasPrefix(style, "ellipse") && !strings.HasPrefix(style, "shape=") && !strings.HasPrefix(style, "rhombus") {
		style = strings.Replace(style, "rounded=0;", "rounded=1;arcSize=10;", 1)
		if strings.HasPrefix(style, "swimlane;") {
			style += "rounded=1;arcSize=10;"
		}
	}
	return style + drawioStyleOf(node.Style, w.fillOf(node))
}

// plainStyle is the shape of a node without compartments or children: a box,
// or the case notation's ellipse, note and actor.
func (w *drawioWriter) plainStyle(node *Node) string {
	switch {
	case itemBox(node):
		return "text;html=0;whiteSpace=wrap;align=center;verticalAlign=middle;"
	case caseNodeKind(node.Kind):
		return "ellipse;html=0;whiteSpace=wrap;align=center;verticalAlign=middle;"
	case node.Kind == "objective", annotationKind(node.Kind):
		return "shape=note;html=0;whiteSpace=wrap;size=14;align=left;verticalAlign=top;spacing=4;"
	case node.Kind == "actor":
		return "shape=umlActor;html=0;whiteSpace=wrap;verticalLabelPosition=bottom;verticalAlign=top;"
	}
	return "rounded=0;html=0;whiteSpace=wrap;align=center;verticalAlign=middle;"
}

// drawioGlyphStyle is a notation symbol's shape as the UML template draws it.
func drawioGlyphStyle(node *Node) string {
	labelled := ""
	if shown(node) != "" {
		labelled = "verticalLabelPosition=bottom;verticalAlign=top;"
	}
	switch {
	case node.Kind == "final":
		return "ellipse;shape=endState;html=0;fillColor=#000000;strokeColor=#000000;" + labelled
	case node.Kind == terminateKind:
		return "shape=umlDestroy;html=0;strokeWidth=2;" + labelled
	case isBarKind(node.Kind):
		return "shape=line;html=0;strokeWidth=6;strokeColor=#000000;fillColor=#000000;" + labelled
	case isHistoryKind(node.Kind):
		return "ellipse;html=0;whiteSpace=wrap;align=center;verticalAlign=middle;"
	case node.Kind == "decision" || node.Kind == "choice" || node.Kind == "merge":
		return "rhombus;html=0;whiteSpace=wrap;" + labelled
	}
	return "ellipse;html=0;fillColor=#000000;strokeColor=#000000;" + labelled
}

// fillOf is the palette's fill for a node, when the palette fills it.
func (w *drawioWriter) fillOf(node *Node) string {
	if w.fills.filled(node) {
		return w.fills.fill(node)
	}
	return ""
}

// drawioStyleOf maps a Style to draw.io style keys; fill is the palette's
// colour when the Style sets none.
func drawioStyleOf(style *Style, fill string) string {
	var parts []string
	if style != nil && style.Fill != "" {
		fill = style.Fill
	}
	if fill != "" {
		parts = append(parts, "fillColor="+fill)
	}
	if style != nil {
		if style.Line != "" {
			parts = append(parts, "strokeColor="+style.Line)
		}
		if style.LineWidth > 0 {
			parts = append(parts, drawioStrokeWidth+formatCoord(style.LineWidth))
		}
		if style.Text != "" {
			parts = append(parts, "fontColor="+style.Text)
		}
	}
	if font := drawioFontStyle(style); font != "" {
		parts = append(parts, strings.TrimSuffix(font, ";"))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ";") + ";"
}

// drawioStrokeWidth opens the draw.io key of a line's width.
const drawioStrokeWidth = "strokeWidth="

// drawioWithoutKey is a `;`-separated style without the entries key opens.
func drawioWithoutKey(style, key string) string {
	parts := strings.Split(style, ";")
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return strings.HasPrefix(part, key) }), ";")
}

// drawioFontStyle maps a Style's font to draw.io keys: family, size, and
// fontStyle's bit set (bold 1, italic 2).
func drawioFontStyle(style *Style) string {
	if style == nil {
		return ""
	}
	var parts []string
	if style.Font != "" {
		parts = append(parts, "fontFamily="+style.Font)
	}
	if style.FontSize > 0 {
		parts = append(parts, "fontSize="+formatCoord(style.FontSize))
	}
	if bits := drawioFontBits(style); bits > 0 {
		parts = append(parts, fmt.Sprintf("fontStyle=%d", bits))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ";") + ";"
}

func drawioFontBits(style *Style) int {
	bits := 0
	if style.Bold {
		bits |= 1
	}
	if style.Italic {
		bits |= 2
	}
	return bits
}

// drawioEdgeIDs are the edges' cell IDs by their ends, for a note anchored to an edge.
func drawioEdgeIDs(edges []Edge) map[[2]string]string {
	ids := map[[2]string]string{}
	for i, edge := range edges {
		key := [2]string{edge.From, edge.To}
		if _, ok := ids[key]; !ok {
			ids[key] = fmt.Sprintf("e%d", i)
		}
	}
	return ids
}

// writeEdge writes an edge between two cells, a port's when the edge names one,
// its route as waypoints and its end labels as child label cells.
func (w *drawioWriter) writeEdge(i int, edge Edge) {
	source, target := w.end(edge.From, edge.FromPort), w.end(edge.To, edge.ToPort)
	if !w.cells[source] || !w.cells[target] {
		return
	}
	id := fmt.Sprintf("e%d", i)
	// A route the router found ends exactly where it says: its ends become the
	// anchors on the two cells, its bends the waypoints between.
	points, anchors := edge.Route, ""
	if w.routed[i] && len(points) >= 2 {
		anchors = w.anchor("exit", source, points[0]) + w.anchor("entry", target, points[len(points)-1])
		points = points[1 : len(points)-1]
	} else if slices.Contains(w.unroutable, i) {
		// No route, but an end at a port still leaves through the port's face.
		anchors = w.faceAnchor("exit", source, w.inward[i]&drawioFrom != 0) + w.faceAnchor("entry", target, w.inward[i]&drawioTo != 0)
	}
	w.openObject(drawioObject{id: id, label: edge.Label, fqn: w.edgeFQN(edge), kind: edge.Kind.String(), link: w.link(edge.Origin, edge.ElementID), name: drawioEdgeName(edge)})
	w.attr("style", drawioEdgeFullStyle(edge, anchors))
	w.b.WriteString(` edge="1"`)
	w.attr("parent", w.top)
	w.attr("source", source)
	w.attr("target", target)
	w.b.WriteString(">\n")
	w.openGeometry(drawioWrappedBodyIndent)
	w.b.WriteString(` relative="1" as="geometry"`)
	if len(points) == 0 {
		w.b.WriteString("/>\n")
	} else {
		w.b.WriteString(">\n")
		w.writePoints(drawioWrappedBodyIndent+"  ", points)
		w.closeGeometry(drawioWrappedBodyIndent)
	}
	w.closeObject()
	w.endLabel(id+":from", id, edge.FromLabel, -0.8, edge.Style)
	w.endLabel(id+":to", id, edge.ToLabel, 0.8, edge.Style)
}

// edgeFQN is the qualified name of an edge that is a declaration of its own (a connection,
// flow, transition…); a member's edge (composition, typing) or a name a cell carries gives none.
func (w *drawioWriter) edgeFQN(edge Edge) string {
	switch edge.Kind {
	case EdgeConnection, EdgeBinding, EdgeAssociation, EdgeFlow, EdgeMessage, EdgeSuccession, EdgeSuccessionFlow, EdgeTransition,
		EdgeRequire, EdgeAssume, EdgeAssert, EdgeFrame, EdgeEvent, EdgeImport, EdgeDependency, EdgeDependencyClient, EdgeDerive, EdgeRefine,
		EdgeExpose, EdgeSatisfy, EdgeVerify, EdgeAllocate, EdgeInclude, EdgePerform, EdgeExhibit:
	default:
		return ""
	}
	fqn := w.siteName(edge.Origin)
	if w.fqns[fqn] && !w.segment(edge) {
		return ""
	}
	return fqn
}

// collectItems notes the item boxes and n-ary dots under node: the ends segments share.
func (w *drawioWriter) collectItems(node *Node) {
	if itemBox(node) || isDotKind(node.Kind) {
		w.items[node.ID] = true
	}
	for _, child := range node.Children {
		w.collectItems(child)
	}
}

// segment reports whether edge is one segment of a connection line the flows on it
// split, or of an n-ary dot: every segment names the relationship, being one drawing.
func (w *drawioWriter) segment(edge Edge) bool {
	return w.items[edge.From] || w.items[edge.To]
}

// drawioEnds is a set of edge ends.
type drawioEnds uint8

const (
	drawioFrom drawioEnds = 1 << iota
	drawioTo
)

// edgeName names an edge in a notice by its qualified name or label, when it has one, and its
// cells, which the file's reader can find and which tell apart a declaration drawn twice.
func (w *drawioWriter) edgeName(edge Edge) string {
	ends := edge.From + " -> " + edge.To
	if fqn := w.siteName(edge.Origin); fqn != "" {
		return fqn + " (" + ends + ")"
	}
	if edge.Label != "" {
		return edge.Label + " (" + ends + ")"
	}
	return ends
}

// faceAnchor fixes an edge end at the middle of a port cell's outer face, or of its inner
// face when the edge leads into the port's owner; a node end is left to draw.io.
func (w *drawioWriter) faceAnchor(end, cell string, inward bool) string {
	owner, _, isPort := strings.Cut(cell, ":")
	port, ok := w.portBoxes[cell]
	box, known := w.boxes[owner]
	if !isPort || !ok || !known {
		return ""
	}
	cx, cy := port.X+port.Width/2, port.Y+port.Height/2
	fx, fy, best := 0.5, 0.0, cy-box.Y
	if d := box.right() - cx; d < best {
		fx, fy, best = 1, 0.5, d
	}
	if d := box.bottom() - cy; d < best {
		fx, fy, best = 0.5, 1, d
	}
	if cx-box.X < best {
		fx, fy = 0, 0.5
	}
	if inward {
		fx, fy = 1-fx, 1-fy
	}
	return fmt.Sprintf("%sX=%s;%sY=%s;%sPerimeter=0;", end, formatCoord(fx), end, formatCoord(fy), end)
}

// anchor fixes an edge end at p on its cell, as the fraction of the cell's box
// draw.io reads from exitX/exitY or entryX/entryY, taken exactly (no perimeter).
func (w *drawioWriter) anchor(end, cell string, p Point) string {
	box, ok := w.portBoxes[cell]
	if !ok {
		box = w.boxes[cell]
	}
	fraction := func(v, origin, size float64) string {
		f := 0.0
		if size > 0 {
			f = min(1, max(0, (v-origin)/size))
		}
		return strconv.FormatFloat(math.Round(f*10000)/10000, 'f', -1, 64)
	}
	return fmt.Sprintf("%sX=%s;%sY=%s;%sPerimeter=0;", end, fraction(p.X, box.X, box.Width), end, fraction(p.Y, box.Y, box.Height), end)
}

// end is the cell an edge end attaches to: the port's when the end names a
// drawn port, else the node's.
func (w *drawioWriter) end(node, port string) string {
	if port != "" && w.cells[node+":"+port] {
		return node + ":" + port
	}
	return node
}

// endLabel writes an end label as a label cell riding the edge near one end.
func (w *drawioWriter) endLabel(id, edge, text string, position float64, style *Style) {
	if text == "" {
		return
	}
	w.openCell()
	w.attr("id", id)
	w.attr("value", text)
	w.attr("style", "edgeLabel;html=0;align=center;verticalAlign=middle;resizable=0;"+drawioFontStyle(style))
	w.b.WriteString(` vertex="1" connectable="0"`)
	w.attr("parent", edge)
	w.b.WriteString(">\n")
	w.openGeometry(drawioCellBodyIndent)
	w.attr("x", formatCoord(position))
	w.b.WriteString(` relative="1" as="geometry"/>` + "\n")
	w.closeCell()
}

// drawioEdgeFullStyle is an edge's whole style: orthogonal routing unless a
// Route states the path, the anchors of a routed edge's ends, the kind's
// arrows, and its Style.
func drawioEdgeFullStyle(edge Edge, anchors string) string {
	routing := "edgeStyle=orthogonalEdgeStyle;"
	if len(edge.Route) > 0 {
		routing = "edgeStyle=none;"
	}
	kind := drawioEdgeStyle(edge.Kind)
	if edge.Style != nil && edge.Style.LineWidth > 0 {
		// The stated width stands in place of the one the notation gives the kind.
		kind = drawioWithoutKey(kind, drawioStrokeWidth) + ";" + drawioStrokeWidth + formatCoord(edge.Style.LineWidth)
	}
	style := routing + anchors + "rounded=0;html=0;" + kind + ";"
	if edge.Style != nil {
		if edge.Style.Line != "" {
			style += "strokeColor=" + edge.Style.Line + ";"
		}
		if edge.Style.Text != "" {
			style += "fontColor=" + edge.Style.Text + ";"
		}
		style += drawioFontStyle(edge.Style)
	}
	return style
}

// drawioEdgeStyle is the notation table's draw.io column for an edge kind: the
// source end's marker as startArrow, the target end's as endArrow.
func drawioEdgeStyle(kind EdgeKind) string {
	switch kind {
	case EdgeConnection:
		return "endArrow=none;strokeWidth=3"
	case EdgeBinding, EdgeAssociation:
		return "endArrow=none"
	case EdgeFlow:
		return "endArrow=block;endFill=1"
	case EdgeSuccession:
		return "dashed=1;endArrow=open"
	case EdgeTransition, EdgeRequire, EdgeAssume, EdgeAssert, EdgeFrame, EdgeEvent, EdgeMessage:
		return "endArrow=open"
	case EdgeSpecialization, EdgeSubsetting, EdgeRedefinition, EdgeReferenceSubsetting:
		return "endArrow=block;endFill=0"
	case EdgeTyping:
		return "endArrow=block;endFill=0"
	case EdgeComposition:
		return "startArrow=diamondThin;startFill=1;endArrow=none"
	case EdgeReference:
		return "startArrow=diamondThin;startFill=0;endArrow=none"
	case EdgeContainment:
		return "startArrow=circlePlus;startFill=0;endArrow=none"
	case EdgeImport, EdgeDependency, EdgeDerive, EdgeRefine, EdgeExpose, EdgeSatisfy, EdgeVerify, EdgeAllocate, EdgeInclude, EdgePerform, EdgeExhibit:
		return "dashed=1;endArrow=open"
	case EdgeAnchor, EdgeDependencyClient:
		return "dashed=1;endArrow=none"
	case EdgeSuccessionFlow:
		return "dashed=1;endArrow=block;endFill=1"
	case EdgePortion:
		return "startArrow=oval;startFill=1;endArrow=none"
	case EdgeUnownedMembership:
		return "startArrow=oval;startFill=0;endArrow=none"
	}
	return "endArrow=open"
}

// writeNotes writes one note cell per annotation (its notes share an Origin), anchored
// to each subject; an unplaced note sits beside its first subject, else on the grid.
func (w *drawioWriter) writeNotes(r *Rendering) {
	groups := drawioNoteGroups(r.Notes)
	var loose [][]int
	sizes := []drawioBox{}
	for _, group := range groups {
		note := r.Notes[group[0]]
		if note.HasSize {
			w.writeNote(group, r.Notes, drawioBox{X: note.X, Y: note.Y, Width: note.Width, Height: note.Height})
			continue
		}
		width, height := w.labels.dotTextBox(strings.Split(note.Text, "\n"))
		if box, ok := w.boxes[note.Anchor]; ok && note.Anchor != "" {
			w.writeNote(group, r.Notes, drawioBox{X: box.right() + drawioNestedGap, Y: box.Y, Width: width, Height: height})
			continue
		}
		loose = append(loose, group)
		sizes = append(sizes, drawioBox{Width: width, Height: height})
	}
	origin := drawioBox{X: drawioGridGap, Y: w.extent.bottom() + drawioGridGap}
	if len(loose) > 0 && w.extent.Width > 0 {
		origin.X = math.Min(drawioGridGap, w.extent.X)
	}
	for j, box := range drawioGrid(sizes, origin, drawioGridGap) {
		w.writeNote(loose[j], r.Notes, box)
	}
}

// drawioNoteGroups groups the notes of one annotation, those sharing a located
// Origin, in the order their first note comes; a note with no origin is its own.
func drawioNoteGroups(notes []Note) [][]int {
	var groups [][]int
	at := map[Origin]int{}
	for i, note := range notes {
		if !note.Origin.Located() {
			groups = append(groups, []int{i})
			continue
		}
		if g, ok := at[note.Origin]; ok {
			groups[g] = append(groups[g], i)
			continue
		}
		at[note.Origin] = len(groups)
		groups = append(groups, []int{i})
	}
	return groups
}

// writeNote writes one note cell for a group of notes and an anchor edge to
// each subject the group names.
func (w *drawioWriter) writeNote(group []int, notes []Note, box drawioBox) {
	id := fmt.Sprintf("note%d", group[0])
	w.openCell()
	w.attr("id", id)
	w.attr("value", notes[group[0]].Text)
	w.attr("style", "shape=note;html=0;whiteSpace=wrap;size=14;align=left;verticalAlign=top;spacing=4;")
	w.b.WriteString(` vertex="1"`)
	w.attr("parent", w.top)
	w.b.WriteString(">\n")
	w.geometry(drawioCellBodyIndent, box, nil)
	w.closeCell()
	anchored := map[string]bool{}
	for _, i := range group {
		note := notes[i]
		target := ""
		switch {
		case note.Anchor != "" && w.cells[note.Anchor]:
			target = note.Anchor
		case note.EdgeFrom != "":
			target = w.edgeIDs[[2]string{note.EdgeFrom, note.EdgeTo}]
		}
		if target == "" || anchored[target] {
			continue
		}
		anchored[target] = true
		w.openCell()
		w.attr("id", fmt.Sprintf("%s:anchor%d", id, len(anchored)-1))
		w.attr("style", "edgeStyle=none;html=0;dashed=1;endArrow=none;")
		w.b.WriteString(` edge="1"`)
		w.attr("parent", w.top)
		w.attr("source", id)
		w.attr("target", target)
		w.b.WriteString(">\n" + drawioCellBodyIndent + `<mxGeometry relative="1" as="geometry"/>` + "\n")
		w.closeCell()
	}
}

// writePicture writes a picture as an image cell, the image embedded in its style.
func (w *drawioWriter) writePicture(i int, picture Picture) {
	src, ok := drawioPictureSource(picture)
	if !ok {
		return
	}
	w.openCell()
	w.attr("id", fmt.Sprintf("picture%d", i))
	w.attr("value", picture.Alt)
	w.attr("style", "shape=image;html=0;imageAspect=0;verticalLabelPosition=bottom;verticalAlign=top;image="+src+";")
	w.b.WriteString(` vertex="1"`)
	w.attr("parent", w.top)
	w.b.WriteString(">\n")
	w.geometry(drawioCellBodyIndent, drawioBox{X: picture.X, Y: picture.Y, Width: picture.Width, Height: picture.Height}, nil)
	w.closeCell()
}

// drawioPictureSource is a picture's image as draw.io keeps one in a style,
// `data:<type>,<base64>`; a remote or unsafe picture is none, as pictureRefusal reported.
func drawioPictureSource(picture Picture) (string, bool) {
	src := strings.TrimSpace(picture.Location)
	if strings.HasPrefix(strings.ToLower(src), "data:") {
		if CheckPicture(src, nil) != nil {
			return "", false
		}
		contentType, data, err := imagefile.DecodeDataURL(src)
		if err != nil {
			return "", false
		}
		return drawioImageData(contentType, data), true
	}
	if RemotePictureLocation(src) {
		return "", false
	}
	data, err := os.ReadFile(picture.Path()) // #nosec G304 -- pictures are intentionally loaded from their declared path.
	if err != nil {
		return "", false
	}
	contentType := imagefile.ContentType(data)
	if contentType == "" || CheckPicture(picture.Location, data) != nil {
		return "", false
	}
	return drawioImageData(contentType, data), true
}

// drawioImageData is image data as a draw.io style's image value.
func drawioImageData(contentType string, data []byte) string {
	return "data:" + contentType + "," + base64.StdEncoding.EncodeToString(data)
}

// drawioFrameID is the view frame's cell.
const drawioFrameID = "frame"

// writeFrame writes the view frame (§8.2.3.26) as draw.io's UML frame shape
// over the page, its name compartment the frame's tab, and each info
// compartment as a text cell at its corner: exposes top right, filters bottom
// left, the view's annotations bottom right.
func (w *drawioWriter) writeFrame(r *Rendering, width, height float64) {
	if r.Frame == nil {
		return
	}
	name := r.Frame.NameLine()
	tabWidth, tabHeight := w.labels.dotTextBox([]string{name})
	w.b.WriteString("        <mxCell")
	w.attr("id", drawioFrameID)
	w.attr("value", name)
	// The frame is the container of the drawing, so a layout of draw.io's arranges the nodes in it.
	w.attr("style", "shape=umlFrame;whiteSpace=wrap;html=1;fillColor=none;strokeWidth=0.5;container=1;collapsible=0;recursiveResize=0;width="+formatCoord(tabWidth+8)+";height="+formatCoord(tabHeight+4)+";")
	w.attr("vertex", "1")
	w.attr("parent", "1")
	w.b.WriteString(">\n")
	w.geometry(drawioWrappedBodyIndent, drawioBox{Width: width, Height: height}, nil)
	w.b.WriteString("        </mxCell>\n")
	for _, c := range r.Frame.Compartments() {
		cw, ch := w.labels.dotTextBox(c.Lines)
		// Placed relative to its corner, which no layout arranges and a resized frame keeps.
		corner := Point{X: 1}
		offset := Point{X: -cw}
		if c.Corner != FrameTopRight {
			corner.Y, offset.Y = 1, -ch
		}
		if c.Corner == FrameBottomLeft {
			corner.X, offset.X = 0, 0
		}
		w.b.WriteString("        <mxCell")
		w.attr("id", drawioFrameID+"_"+c.Corner)
		w.attr("value", strings.Join(c.Lines, "\n"))
		w.attr("style", "text;html=1;whiteSpace=wrap;align=left;verticalAlign=middle;fontSize=10;")
		w.attr("vertex", "1")
		w.attr("connectable", "0")
		w.attr("parent", drawioFrameID)
		w.b.WriteString(">\n")
		w.b.WriteString(drawioWrappedBodyIndent + "<mxGeometry")
		w.attr("x", formatCoord(corner.X))
		w.attr("y", formatCoord(corner.Y))
		w.attr("width", formatCoord(cw))
		w.attr("height", formatCoord(ch))
		w.b.WriteString(` relative="1" as="geometry">` + "\n")
		w.b.WriteString(drawioWrappedBodyIndent + "  <mxPoint")
		w.attr("x", formatCoord(offset.X))
		w.attr("y", formatCoord(offset.Y))
		w.b.WriteString(` as="offset"/>` + "\n")
		w.b.WriteString(drawioWrappedBodyIndent + "</mxGeometry>\n")
		w.b.WriteString("        </mxCell>\n")
	}
}
