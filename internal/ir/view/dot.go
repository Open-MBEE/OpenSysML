package view

import (
	"context"
	"errors"
	"fmt"
	"html"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

const (
	arrowTailDiamond = "arrowtail=diamond"
	shapeBox         = "shape=box"
	shapeNote        = "shape=note"
	dirNone          = "dir=none"
)

// DOT is the Graphviz form of a graph-shaped rendering: a `digraph`, written
// as text like the Mermaid form, with no Graphviz installed. A node with
// children is a `subgraph "cluster_<id>"` (a tree draws containment as edges,
// as its Mermaid form does) holding an invisible anchor node `"<id>"`, so an
// edge can be clipped at the border. Edge kinds parallel the Mermaid arrows:
//
//	EdgeKind        Mermaid  DOT
//	EdgeConnection  ---      arrowhead=none
//	EdgeTransition  -->      solid, arrowhead=vee
//	EdgeSuccession  -.->     style=dashed, arrowhead=vee
//	EdgeFlow        -->      solid, default (filled) arrowhead
//	EdgeBinding     ---      arrowhead=none
//	(containment)   ---      arrowhead=none
//
// The full table, one row per SysML v2 §8.2.3 production, is the notation
// table of docs/project/view-rendering-forms.md, which a test holds this to.
//
// DiagramLayout geometry is written as Graphviz reads it (pinned `pos`, `bb`,
// `pos` splines, pinned canvas corners); docs/project/view-rendering-forms.md#geometry
// has the rules. A drawing some Layout positions leaves the nodes none does
// undrawn, or sets them in a strip below it when asked (Options.Unplaced).
func (r *Rendering) DOT() (string, error) {
	return r.DOTWith(Options{})
}

// DOTWith writes DOT with the selected style, palette, direction and placement options.
func (r *Rendering) DOTWith(options Options) (string, error) {
	return r.dotContext(context.Background(), options)
}

func (r *Rendering) dotContext(ctx context.Context, options Options) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !r.supportsForm(FormDot) {
		return "", r.wrongFormError(FormDot)
	}
	if err := options.Palette.check(); err != nil {
		return "", err
	}
	if err := options.Unplaced.check(); err != nil {
		return "", err
	}
	if err := options.Style.check(); err != nil {
		return "", err
	}
	options.Style = StyleFor(FormDot, options.Style)
	if err := options.Ports.check(); err != nil {
		return "", err
	}
	if err := options.Lines.check(); err != nil {
		return "", err
	}
	if err := options.Compartments.check(); err != nil {
		return "", err
	}
	r = r.sharingRoles(options.Roles).showing(options.Show)
	direction := r.flow(options.Direction)
	if direction == "" && r.Kind == KindCase {
		direction = DirectionLeftRight
	}
	options.Direction = direction
	if options.Unplaced != UnplacedStrip || options.Compartments.automatic() {
		r = foldCompartments(withoutStandIns(r), options.Compartments)
	}
	original, arranged := r, r
	var notices []string
	placementOptions := options
	pilotLanes := options.Style.modern() && hasDOTSwimlanes(r)
	if pilotLanes {
		placementOptions.Style, placementOptions.Palette = StylePilot, PaletteNone
	}
	if options.Lines == LinesOrtho {
		var err error
		if arranged, notices, err = r.arranged(ctx, placementOptions, direction); err != nil {
			return "", err
		}
	}
	w, laidOut, edges, blocked := orthoLabelLayout(arranged, placementOptions, arranged != original)
	w.placeBlockedEdgeLabels(edges, blocked)
	w.notices = append(w.notices, notices...)
	if !pilotLanes {
		return w.writeDOT(laidOut, edges, direction), nil
	}
	positioned := w.placement.positioned()
	snapshot, err := snapshotDOT(ctx, w.writeDOT(laidOut, edges, direction), positioned, w.routed > 0)
	if gone := ctx.Err(); gone != nil {
		return "", gone
	}
	if err != nil {
		if !errors.Is(err, context.DeadlineExceeded) {
			return "", err
		}
		if options.Lines == LinesOrtho && arranged != original {
			arranged, notices, err = original.arrangeOrtho(ctx, placementOptions, direction, err)
			if err != nil {
				return "", err
			}
			w, laidOut, edges, blocked = orthoLabelLayout(arranged, placementOptions, arranged != original)
			w.placeBlockedEdgeLabels(edges, blocked)
			positioned = w.placement.positioned()
		}
	}
	if snapshot == nil && !positioned {
		w, laidOut, edges, blocked = orthoLabelLayout(arranged, options, arranged != original)
		w.placeBlockedEdgeLabels(edges, blocked)
		w.notices = append(w.notices, notices...)
		return w.writeDOT(laidOut, edges, direction), nil
	}
	w = newDOTWriter(laidOut, placementOptions, arranged != original)
	w.notices = append(w.notices, notices...)
	edges = w.settleEdges(laidOut, options.Unplaced)
	if arranged != original {
		edges = w.routeObstructedAnchorPins(edges)
	}
	w.placeBlockedEdgeLabels(edges, w.prepareOrthoLabels(edges))
	w.snapshot = snapshot
	w.applySwimlaneStyle(options, edges)
	dot := w.writeDOT(laidOut, edges, direction)
	return dot, w.snapshotError
}

func (w *dotWriter) writeDOT(r *Rendering, edges []Edge, direction Direction) string {
	paired := w.reciprocalTransitions(edges)
	b := &w.b
	w.writeHeader(r)
	if r.View == "" {
		b.WriteString("digraph {\n")
	} else {
		fmt.Fprintf(b, "digraph %s {\n", dotQuote(r.View))
	}
	fmt.Fprintf(b, "  graph [%s];\n", strings.Join(w.graphAttributes(direction), ", "))
	fmt.Fprintf(b, "  node [%s];\n", strings.Join(w.skin.nodeDefaults(), ", "))
	fmt.Fprintf(b, "  edge [%s];\n", strings.Join(w.skin.edgeDefaults(), ", "))
	w.writeCanvas()
	if r.Empty() && len(w.notes) == 0 {
		w.writeEmpty(r, edges)
		return b.String()
	}
	depth := 1
	framed := w.skin.cameo || r.Frame != nil || r.ExpansionFoldNotice != ""
	// A positioned frame holds its own corners and compartments alone: a cluster of the drawing
	// would be nested in it, and neato draws no nested cluster unless run with -n (writeNode).
	around := framed && !w.placement.positioned()
	if framed {
		w.openFrame(r, edges)
		if around {
			depth = 2
		} else {
			w.closeFrame(r)
		}
	}
	w.writePictures(depth, false)
	under, over := w.noteLayers()
	w.writeNotes(under, depth, true)
	for _, root := range w.drawOrder(r.Roots) {
		w.writeNode(root, depth)
	}
	b.WriteString(w.pinLabelNodes.String())
	w.writeNotes(over, depth, false)
	w.writePictures(depth, true)
	if around {
		w.closeFrame(r)
	}
	order := r.rankOrder()
	for i, edge := range edges {
		attrs := w.dotEdgeAttributes(edge, i, paired)
		if len(w.rankLinks) > 0 && order.against(edge.From, edge.To) {
			// An edge against the ranks ranks nothing, or it would undo the rank links.
			attrs = append(attrs, "constraint=false")
		}
		w.writeEdge(w.anchorPinEdge(edge, i), attrs)
	}
	for _, link := range w.rankLinks {
		w.writeEdge(Edge{From: link.From, To: link.To}, []string{dotStyleInvis})
	}
	w.writeAnchors(w.notes, edges)
	b.WriteString("}\n")
	return b.String()
}

// writeEmpty writes the placeholder of a rendering with nothing to draw, inside
// the view frame when the view has one; the Cameo style stays frameless here.
func (w *dotWriter) writeEmpty(r *Rendering, edges []Edge) {
	framed := r.Frame != nil && !w.skin.cameo
	indent := "  "
	if framed {
		w.openFrame(r, edges)
		w.writeFrameCompartments(r)
		indent = "    "
	}
	w.writeDOTNode("empty", indent, []string{"shape=plaintext", dotLabelPrefix + dotQuote(r.EmptyReason())})
	if framed {
		w.b.WriteString("  }\n")
	}
	w.b.WriteString("}\n")
}

// settleEdges places what the drawing leaves unplaced and settles which edges
// are drawn, noting the clipped and routed ones and the routes too short to draw.
func (w *dotWriter) settleEdges(r *Rendering, unplaced Unplaced) []Edge {
	for _, note := range w.notes {
		if note.Anchor != "" && w.draws(note.Anchor) && w.clipped(note.Anchor, "") {
			w.compound = true
		}
	}
	edges := w.edges
	switch {
	case w.placement.partial():
		edges = w.settleUnplaced(r.Roots, edges, unplaced)
	case w.placement.picturedOnly():
		w.stripUnplaced(r.Roots, edges)
		w.notices = append(w.notices, fmt.Sprintf("%d node(s) without a position, drawn in a strip below the picture(s)", w.placement.unplaced()))
	}
	edges = w.drawnEdges(w.rowEdges(r, edges))
	if !w.tree {
		edges = w.nestedIn(edges)
	}
	for _, edge := range edges {
		if w.clipped(edge.From, edge.To) || w.clipped(edge.To, edge.From) {
			w.compound = true
		}
		if len(edge.Route) > 1 {
			w.routed++
		}
		if len(edge.Route) == 1 {
			p := edge.Route[0]
			w.notices = append(w.notices, fmt.Sprintf("route of %s->%s is one waypoint, (%s, %s); a line needs two", edge.From, edge.To, formatCoord(p.X), formatCoord(p.Y)))
		}
	}
	if !w.placement.positioned() {
		// A positioned drawing pins every node; only one Graphviz lays out is ranked.
		for _, link := range r.rankLinks() {
			if !w.draws(link.From) || !w.draws(link.To) {
				continue
			}
			w.rankLinks = append(w.rankLinks, link)
			if w.clipped(link.From, link.To) || w.clipped(link.To, link.From) {
				w.compound = true
			}
		}
	}
	return edges
}

// writeHeader writes the comment lines ahead of the graph: view, kind, stated
// source, what is not represented, canvas and layout engine.
func (w *dotWriter) writeHeader(r *Rendering) {
	b := &w.b
	if r.View != "" {
		fmt.Fprintf(b, "// view: %s\n", r.View)
	}
	fmt.Fprintf(b, "// kind: %s\n", r.Kind)
	if r.Stated != "" {
		fmt.Fprintf(b, "// stated: %s\n", r.Stated)
	}
	for _, notice := range slices.Concat(r.notices(), w.notices) {
		writeDOTNotice(b, notice)
	}
	if c := r.Canvas; c != nil {
		b.WriteString("// canvas:")
		if c.Unit != "" {
			b.WriteString(" unit=" + c.Unit)
		}
		if c.HasSize {
			fmt.Fprintf(b, " w=%s h=%s", formatCoord(c.Width), formatCoord(c.Height))
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(b, "// layout: %s\n", w.engine())
}

func writeDOTNotice(b *strings.Builder, notice string) {
	const prefix = "// not represented: "
	// Leave room below Graphviz's physical-line limit, including the prefix.
	const maxContent = 8<<10 - len(prefix) - 1
	for line := range strings.SplitSeq(strings.ToValidUTF8(notice, "\uFFFD"), "\n") {
		for len(line) > maxContent {
			end := maxContent
			for !utf8.RuneStart(line[end]) {
				end--
			}
			b.WriteString(prefix)
			b.WriteString(line[:end])
			b.WriteByte('\n')
			line = line[end:]
		}
		b.WriteString(prefix)
		b.WriteString(line)
		b.WriteByte('\n')
	}
}

// openFrame opens the Cameo diagram frame: a cluster round the whole drawing,
// headed `kind [Type] Owner [ Name ]` at its top left, on the canvas when one
// is sized, else round everything placed.
func (w *dotWriter) openFrame(r *Rendering, edges []Edge) {
	fmt.Fprintf(&w.b, "  subgraph %s {\n", dotQuote(dotFrameCluster))
	// What a cluster inside the frame takes from it: a positioned frame is written round none.
	titles := []string{"labeljust=l"}
	if w.skin.cameo {
		titles = append(titles, dotFontSizeAttr(cameoFontSize))
	}
	if w.placement.positioned() {
		w.titles = titles
	}
	attrs := []string{"labeljust=l", dotLabelTop}
	header := w.viewFrameName(r.Frame)
	if w.skin.cameo {
		header = w.frameHeader(r)
		attrs = append(attrs, dotFontSizeAttr(cameoFontSize), dotColorAttr(cameoFrameColor), dotPenWidthOne)
	} else {
		attrs = append(attrs, "penwidth=0.5")
	}
	if r.ExpansionFoldNotice != "" {
		if header != "" {
			header += "<br align=\"left\"/>"
		}
		header += dotEscape(r.ExpansionFoldNotice)
	}
	fmt.Fprintf(&w.b, "    label=<%s>;\n", header)
	for _, attr := range append(attrs, "margin="+formatCoord(dotFrameMargin)) {
		fmt.Fprintf(&w.b, "    %s;\n", attr)
	}
	if bb := w.snapshotCluster(dotFrameCluster); bb != "" {
		fmt.Fprintf(&w.b, "    bb=%s;\n", dotQuote(bb))
		if !w.placement.positioned() {
			if lp := w.snapshot.nodes[dotFrameCluster].LP; lp != "" {
				fmt.Fprintf(&w.b, "    lp=%s;\n", dotQuote(lp))
			}
		}
	}
	if w.placement.positioned() {
		styling := w.labels
		if w.swimlaneStyle != nil {
			w.labels = w.swimlaneStyle.legacy
			header = w.viewFrameName(r.Frame)
			if r.ExpansionFoldNotice != "" {
				if header != "" {
					header += "<br align=\"left\"/>"
				}
				header += dotEscape(r.ExpansionFoldNotice)
			}
		}
		w.frame = w.layoutFrame(r, edges, header)
		w.labels = styling
		if w.snapshot == nil {
			fmt.Fprintf(&w.b, "    bb=%s;\n", dotQuote(w.dotBB(w.frame.box)))
		}
		w.writeCorners(dotFrameCorner, w.frame.box, "    ")
	}
}

// closeFrame writes the frame's info compartments and closes its cluster.
func (w *dotWriter) closeFrame(r *Rendering) {
	w.writeFrameCompartments(r)
	w.b.WriteString("  }\n")
}

// dotFrameCorner is the ID prefix of the sizeless points that hold a positioned frame to its box.
const dotFrameCorner = "frame_"

// dotClusterCorner is the ID prefix of the points that hold the cluster drawn for a node to its box.
func dotClusterCorner(id string) string { return id + ":corner" }

// writeCorners pins sizeless points round a positioned cluster's box, numbered after prefix: neato
// run without -n reads no `bb` and draws a cluster round its nodes, so the points hold it to its box.
func (w *dotWriter) writeCorners(prefix string, box nodeBox, indent string) {
	for i, point := range w.holdingPoints(box) {
		w.writeInvisiblePoint(prefix+strconv.Itoa(i), point, indent)
	}
}

// dotFrameLayout is where a positioned drawing's frame and its info compartments
// are drawn, in pixels: the frame's box, and each compartment's by its corner.
type dotFrameLayout struct {
	box   nodeBox
	cells map[string]nodeBox
}

// layoutFrame is a positioned frame, widened to hold its header and compartments, each
// in a band outside the drawing or, on a sized canvas, at a corner nothing is drawn at.
func (w *dotWriter) layoutFrame(r *Rendering, edges []Edge, header string) dotFrameLayout {
	extent := w.extent(edges)
	sized := w.canvas != nil && w.canvas.HasSize
	box, pad := extent, 0.0
	if !sized {
		pad = dotFrameMargin
		box = nodeBox{low: Point{X: extent.low.X - pad, Y: extent.low.Y - pad - dotFrameHeader},
			high: Point{X: extent.high.X + pad, Y: extent.high.Y + pad}}
	}
	sizes := map[string]Point{}
	if r.Frame != nil && !w.skin.cameo {
		for _, c := range r.Frame.Compartments() {
			width, height := w.labels.dotTextBox(strings.Split(strings.Join(c.Lines, "\n"), "\n"))
			sizes[c.Corner] = Point{X: width, Y: height}
		}
	}
	layout := dotFrameLayout{box: box, cells: map[string]nodeBox{}}
	if len(sizes) == 0 {
		return layout
	}
	top, left, right := sizes[FrameTopRight], sizes[FrameBottomLeft], sizes[FrameBottomRight]
	inner := math.Max(extent.high.X-extent.low.X, math.Max(top.X, left.X+right.X))
	box.high.X = math.Max(extent.low.X+inner+pad, box.low.X+w.frameHeaderWidth(header))
	low, high, tall := box.low.X+pad, box.high.X-pad, extent.high.Y-extent.low.Y
	if top.Y > 0 {
		cell := nodeBox{low: Point{X: high - top.X, Y: extent.low.Y}, high: Point{X: high, Y: extent.low.Y + top.Y}}
		if !sized || top.Y > tall || w.drawnOver(edges, cell) {
			cell.low.Y, cell.high.Y = extent.low.Y-top.Y, extent.low.Y
			box.low.Y = cell.low.Y - pad - dotFrameHeader
		}
		layout.cells[FrameTopRight] = cell
	}
	if band := math.Max(left.Y, right.Y); band > 0 {
		floor := extent.high.Y
		cells := func() []nodeBox {
			return []nodeBox{{low: Point{X: low, Y: floor - left.Y}, high: Point{X: low + left.X, Y: floor}},
				{low: Point{X: high - right.X, Y: floor - right.Y}, high: Point{X: high, Y: floor}}}
		}
		placed := cells()
		above := layout.cells[FrameTopRight]
		if !sized || band > tall || placed[0].overlap(above) > 0 || placed[1].overlap(above) > 0 || w.drawnOver(edges, placed...) {
			floor += band
			box.high.Y = floor + pad
			placed = cells()
		}
		if left.Y > 0 {
			layout.cells[FrameBottomLeft] = placed[0]
		}
		if right.Y > 0 {
			layout.cells[FrameBottomRight] = placed[1]
		}
	}
	layout.box = box
	return layout
}

// drawnOver reports whether a box, picture, label or route covers any of the cells.
func (w *dotWriter) drawnOver(edges []Edge, cells ...nodeBox) bool {
	for _, cell := range cells {
		if width, height := cell.size(); width <= 0 || height <= 0 {
			continue
		}
		if w.cellDrawnOver(edges, cell) {
			return true
		}
	}
	return false
}

// cellDrawnOver reports whether a node, note, picture, placed label or route already occupies the cell.
func (w *dotWriter) cellDrawnOver(edges []Edge, cell nodeBox) bool {
	for _, box := range w.boxes {
		if cell.overlap(box) > 0 {
			return true
		}
	}
	for _, box := range w.noteBoxes {
		if cell.overlap(box) > 0 {
			return true
		}
	}
	for _, picture := range w.pictures {
		if cell.overlap(pictureBox(picture)) > 0 {
			return true
		}
	}
	if w.placer != nil && slices.ContainsFunc(w.placer.placed, func(label nodeBox) bool {
		return cell.overlap(label) > 0
	}) {
		return true
	}
	for _, edge := range edges {
		for i := 1; i < len(edge.Route); i++ {
			if cell.crossing(edge.Route[i-1], edge.Route[i]) > 0 {
				return true
			}
		}
	}
	return false
}

// frameHeaderWidth is the width a frame needs for its header: its widest line, measured
// bold at the graph's font size, the widest any part is set, and the cluster's margins.
func (w *dotWriter) frameHeaderWidth(header string) float64 {
	var width float64
	for _, line := range dotLineBreak.Split(header, -1) {
		width = math.Max(width, dotTextWidth(html.UnescapeString(dotTag.ReplaceAllString(line, "")), dotFontSize, true))
	}
	return width + 2*dotFrameMargin
}

// A line break of an HTML-like label, and any tag of one.
var (
	dotLineBreak = regexp.MustCompile(`<br[^>]*>`)
	dotTag       = regexp.MustCompile(`<[^>]*>`)
)

// The frame cluster's name, the margin it keeps round the drawing and the
// height of its header line, in points.
const (
	dotFrameCluster = "cluster_frame"
	dotFrameMargin  = 8
	dotFrameHeader  = 20
)

// viewFrameName is the view frame's name compartment (§8.2.3.26) as HTML-like
// label content: `«view»` at the keyword size, the view's name in bold and its
// view definition after the colon. A rendering of exposed elements alone, with
// no view, is headed by nothing.
func (w *dotWriter) viewFrameName(frame *Frame) string {
	if frame == nil {
		return ""
	}
	name := w.labels.sized(w.labels.size(), w.labels.keywordSize(), w.labels.keywordText("«view»")) + " <b>" + dotEscape(DisplayText(frame.Name)) + "</b>"
	if frame.Type != "" {
		name += " : " + dotEscape(DisplayText(frame.Type))
	}
	return name
}

// writeFrameCompartments writes the frame's info compartments (§8.2.3.26,
// view-frame-info-compartment-tr/bl/br) as borderless text nodes inside the
// frame: the exposes at the top right, the filters at the bottom left, the
// view's annotations at the bottom right. A positioned drawing pins each at its
// corner; an unpositioned one ranks the top compartment first and the bottom
// ones last, Graphviz choosing where along the rank they sit.
func (w *dotWriter) writeFrameCompartments(r *Rendering) {
	if r.Frame == nil || w.skin.cameo {
		return
	}
	for _, c := range r.Frame.Compartments() {
		id := dotFrameCompartmentID(c.Corner)
		attrs := []string{"shape=none", dotMarginZero, dotLabelAttribute("<" + w.labels.sized(w.labels.size(), w.labels.keywordSize(), dotEscape(strings.Join(c.Lines, "\n"))) + ">")}
		if w.placement.positioned() {
			cell := w.frame.cells[c.Corner]
			width, height := cell.size()
			attrs = append(attrs, w.dotPin(cell.centre()), dotWidthAttr(width), dotHeightAttr(height))
		}
		if w.placement.positioned() {
			w.writeDOTNode(id, "    ", attrs)
			continue
		}
		rank := "max"
		if c.Corner == FrameTopRight {
			rank = "min"
		}
		fmt.Fprintf(&w.b, "    { rank=%s; %s [%s]; }\n", rank, dotQuote(id), strings.Join(w.snapshotNode(id, attrs), ", "))
	}
}

// dotFrameCompartmentID is the node ID of a frame info compartment by its corner.
func dotFrameCompartmentID(corner string) string { return "frame_" + corner }

// frameHeader is the Cameo frame's header text as HTML-like label content:
// the diagram kind in bold, the first drawn root's type in brackets and its
// name, then the diagram's name in brackets.
func (w *dotWriter) frameHeader(r *Rendering) string {
	parts := []string{"<b>" + cameoFrameKind(r.Kind) + "</b>"}
	for _, root := range r.Roots {
		if !w.draws(root.ID) {
			continue
		}
		if typ := cameoFrameType(root.Kind); typ != "" {
			parts = append(parts, "["+dotEscape(typ)+"]")
		}
		if root.ID == w.frameRoot {
			parts = append(parts, dotEscape(DisplayText(w.labels.name(root))))
		}
		break
	}
	if r.View != "" {
		parts = append(parts, "[ "+dotEscape(viewTitle(r.View))+" ]")
	}
	return strings.Join(parts, " ")
}

// framedRoot is the ID of the root a Cameo frame's header names, the first drawn root when
// it shows a name; "" under the Pilot's skin, whose frame names the view alone.
func (w *dotWriter) framedRoot(roots []*Node) string {
	if !w.skin.cameo {
		return ""
	}
	for _, root := range roots {
		if !w.draws(root.ID) {
			continue
		}
		if shown(root) != "" {
			return root.ID
		}
		break
	}
	return ""
}

// viewTitle is the view's own name as a frame shows it, read from the view's
// qualified name as the notation writes it: the last name, unquoted and decoded.
func viewTitle(view string) string {
	if names, ok := source.QualifiedNameSegments(view); ok {
		return glyphs(names[len(names)-1])
	}
	return DisplayText(symbols.LastSegment(view))
}

// dotBB is a pixel box as a Graphviz `bb`, lower-left then upper-right.
func (w *dotWriter) dotBB(box nodeBox) string {
	return w.dotPoint(Point{X: box.low.X, Y: box.high.Y}) + "," + w.dotPoint(Point{X: box.high.X, Y: box.low.Y})
}

// newDOTWriter is the writer for r with every node that has a box placed in
// it, the clusters and the palette's families collected. A positioned drawing
// omits the nodes it places nowhere before the labels are needed — under
// UnplacedStrip none is — and keeps the notes of the nodes left drawn and, under
// the minimal display, the pins of the edges left drawn. An arranged drawing
// is one the writer itself laid out and routed for the orthogonal lines, so
// its nodes keep the names an unpositioned drawing gives them.
func newDOTWriter(r *Rendering, options Options, arranged bool) *dotWriter {
	skin := skinOf(options.Style)
	if skin.modern() && options.Palette == "" {
		options.Palette = PaletteOkabeIto
	}
	w := &dotWriter{kind: r.Kind, tree: r.Kind == KindTree, nesting: r.nestingEdges(), nodes: r.nodeTree(), action: r.Kind == KindAction, clusters: map[string]bool{}, enclosing: map[string][]string{}, canvas: r.Canvas,
		placement: placeRendering(r), drawn: map[string]bool{}, boxes: map[string]nodeBox{}, spread: map[string]boundarySide{}, pins: map[string]nodeBox{}, ported: map[string]*Node{}, omitted: map[string]bool{},
		held: map[Point]string{}, edgePoints: map[string]Point{},
		fills: familyFills{palette: options.Palette, tree: r.Kind == KindTree, sequence: r.Kind == KindSequence}, skin: skin, pictures: r.Pictures, pictureRefusals: r.pictureRefusals(), links: options.Links}
	w.notices = append(w.notices, refusedPictureNotices(w.pictures, w.pictureRefusals)...)
	w.sources = map[string]bool{}
	for _, edge := range r.Edges {
		if edge.FromPort != "" {
			w.sources[edge.FromPort] = true
		}
	}
	w.collectDrawn(r.Roots)
	edges := r.Edges
	if w.placement.partial() && options.Unplaced != UnplacedStrip {
		w.omitUnplaced(r.Roots)
		edges, _ = w.placement.keptEdges(w.placement.foldOmitted(r.Roots, r.Edges, w.nesting))
	}
	w.ports = r.portViewOver(options.Ports, edges)
	w.lines = options.Lines
	w.fullArrangedLabels = arranged && skin.modern()
	w.direction = r.flow(options.Direction)
	w.labels = labelsOf(r.Roots, skin.cameo || w.placement.positioned() && !arranged, w.omitted, r.Shown)
	w.labels.skin = skin
	if skin.modern() {
		w.labels.dotPalette = options.Palette
		w.fills.palette = PaletteNone
	}
	w.labels.nested = r.nestedFeatures()
	w.frameRoot = w.framedRoot(r.Roots)
	w.placeNodes(r.Roots, r.Edges)
	w.edges = w.ledEdges(r.Edges)
	w.collectPorts(r.Roots)
	w.placeAllPorts(r.Roots, w.edges)
	w.notes = w.drawnNotes(r.Notes)
	w.placeNotes(w.notes)
	w.shareNotes()
	for _, root := range r.Roots {
		if !w.tree {
			w.collectClusters(root, nil)
		}
		w.fills.collect(root)
	}
	w.noticeClippedRows(r.Roots)
	return w
}

// noticeClippedRows notices the compartment rows the stated boxes under nodes
// have no room for, which their labels leave unwritten.
func (w *dotWriter) noticeClippedRows(nodes []*Node) {
	if w.fullArrangedLabels {
		return
	}
	clipped := 0
	var walk func(nodes []*Node)
	walk = func(nodes []*Node) {
		for _, node := range nodes {
			walk(node.Children)
			if _, stated := w.boxes[node.ID]; !stated || node.Geometry == nil || !node.Geometry.HasSize || len(w.labels.compartments(node)) == 0 {
				continue
			}
			width := node.Geometry.Width
			height, _ := w.headroom(node)
			if !dotHoldsALine(width, height) {
				clipped += w.labels.rowCount(node)
				continue
			}
			_, n := w.labels.dotFittedLabel(node, width, height)
			clipped += n
		}
	}
	walk(nodes)
	if clipped > 0 {
		w.notices = append(w.notices, fmt.Sprintf("%d compartment row(s) with no room in the stated size of their node's box, left unwritten", clipped))
	}
}

// placeAllPorts finds the box of every port of every boxed node under roots;
// it is run again once a strip boxes the nodes the drawing left unplaced.
func (w *dotWriter) placeAllPorts(roots []*Node, edges []Edge) {
	ends := dotPortEnds(edges)
	plan := newPinPlan()
	for _, root := range roots {
		w.placePorts(root, ends, plan)
	}
	w.finishPinPlan(plan, edges)
}

// drawnNotes drops the notes anchored to a node or edge end the drawing
// declares but omits; an anchor it never declared keeps the note, drawn free.
func (w *dotWriter) drawnNotes(notes []Note) []Note {
	kept := make([]Note, 0, len(notes))
	for _, note := range notes {
		switch {
		case note.Anchor != "" && w.omits(note.Anchor):
			w.notices = append(w.notices, fmt.Sprintf("note on %s, a node the rendering draws no box for; no note is drawn", note.Anchor))
		case note.EdgeFrom != "" && (w.omits(note.EdgeFrom) || w.omits(note.EdgeTo)):
			w.notices = append(w.notices, fmt.Sprintf("note on edge %s->%s, an edge the rendering draws no node for; no note is drawn", note.EdgeFrom, note.EdgeTo))
		default:
			kept = append(kept, note)
		}
	}
	return kept
}

// omits reports whether the node id is declared yet left undrawn.
func (w *dotWriter) omits(id string) bool { return w.drawn[id] && w.omitted[id] }

// settleUnplaced settles the nodes a positioned drawing leaves unplaced, as
// asked: boxed in a strip below the drawing, or left undrawn with the edges
// at them; either is noticed. The edges left to write are returned.
func (w *dotWriter) settleUnplaced(roots []*Node, edges []Edge, unplaced Unplaced) []Edge {
	count := w.placement.unplaced()
	if unplaced == UnplacedStrip {
		w.stripUnplaced(roots, edges)
		w.notices = append(w.notices, fmt.Sprintf("%d node(s) without a position, drawn in a strip below the drawing", count))
		return edges
	}
	kept, dropped := w.placement.keptEdges(w.placement.foldOmitted(roots, edges, w.nesting))
	w.notices = append(w.notices, w.placement.omitNotice(dropped))
	return kept
}

// nestedIn drops the memberships a cluster's nesting draws: Graphviz cannot clip an edge at
// a cluster holding its other end, and would run it from the cluster's invisible anchor.
func (w *dotWriter) nestedIn(edges []Edge) []Edge {
	kept := make([]Edge, 0, len(edges))
	for _, edge := range edges {
		if w.clusters[edge.From] && nestedMembership(edge, w.nodes) {
			continue
		}
		kept = append(kept, edge)
	}
	return kept
}

// omitUnplaced marks every node under nodes that has no place as undrawn.
func (w *dotWriter) omitUnplaced(nodes []*Node) {
	for _, node := range nodes {
		if !w.placement.placed[node.ID] {
			w.omitted[node.ID] = true
		}
		w.omitUnplaced(node.Children)
	}
}

// dotStripGap is the space, in pixels, between the drawing and the strip of
// unplaced nodes below it, and between the boxes in the strip.
const dotStripGap = 24

// stripUnplaced boxes the unplaced nodes in rows in a strip below everything
// the drawing places — the canvas, every box, every route — as wide as that.
func (w *dotWriter) stripUnplaced(roots []*Node, edges []Edge) {
	w.stated = make(map[string]bool, len(w.boxes))
	for id := range w.boxes {
		w.stated[id] = true
	}
	extent := w.extent(edges)
	corner := Point{X: extent.low.X, Y: extent.high.Y + dotStripGap}
	packed := w.packRows(w.unplacedTops(roots), corner, extent.high.X-extent.low.X)
	w.stripLabelBounds = nodeBox{
		low:  Point{X: extent.low.X, Y: extent.high.Y},
		high: Point{X: max(extent.high.X, packed.high.X), Y: packed.high.Y + dotStripGap},
	}
	w.placeAllPorts(roots, edges)
}

// extent is the box round everything placed: the sized canvas, every box and
// every route's waypoints.
func (w *dotWriter) extent(edges []Edge) nodeBox {
	var extent *nodeBox
	add := func(box nodeBox) {
		if extent == nil {
			extent = &box
			return
		}
		*extent = extent.union(box)
	}
	if c := w.canvas; c != nil && c.HasSize {
		add(nodeBox{high: Point{X: c.Width, Y: c.Height}})
	}
	for _, box := range w.boxes {
		add(box)
	}
	for _, box := range w.noteBoxes {
		add(box)
	}
	for _, picture := range w.pictures {
		add(pictureBox(picture))
	}
	for _, edge := range edges {
		for _, p := range edge.Route {
			add(nodeBox{low: p, high: p})
		}
	}
	if w.placer != nil {
		for _, box := range w.placer.placed {
			add(box)
		}
	}
	return *extent
}

// unplacedTops are the unplaced nodes the strip packs as items, in walk order:
// an unplaced cluster packs its own members, a tree's nodes are each an item.
func (w *dotWriter) unplacedTops(nodes []*Node) []*Node {
	var tops []*Node
	for _, node := range nodes {
		if !w.stated[node.ID] {
			tops = append(tops, node)
			if !w.tree {
				continue
			}
		}
		tops = append(tops, w.unplacedTops(node.Children)...)
	}
	return tops
}

// packRows boxes nodes in rows from corner, a gap apart, wrapping before a box
// would overrun across (a box wider than that has a row to itself); the box
// round them all. Corners fall on whole pixels.
func (w *dotWriter) packRows(nodes []*Node, corner Point, across float64) nodeBox {
	corner = Point{X: math.Ceil(corner.X), Y: math.Ceil(corner.Y)}
	packed := nodeBox{low: corner, high: corner}
	at, rowHeight := corner, 0.0
	for _, node := range nodes {
		box := w.stripBox(node, at, across)
		if box.high.X > corner.X+across && at.X > corner.X {
			at, rowHeight = Point{X: corner.X, Y: math.Ceil(at.Y + rowHeight + dotStripGap)}, 0
			box = w.stripBox(node, at, across)
		}
		packed = packed.union(box)
		rowHeight = math.Max(rowHeight, box.high.Y-box.low.Y)
		at.X = math.Ceil(box.high.X + dotStripGap)
	}
	return packed
}

// stripBox boxes an unplaced node with its top-left corner at corner: a plain
// node in its label's box, a cluster round its title and its members packed in
// rows below it, a margin about them.
func (w *dotWriter) stripBox(node *Node, corner Point, across float64) nodeBox {
	if len(node.Children) == 0 || w.tree {
		width, height := w.labels.dotBox(node)
		box := nodeBox{low: corner, high: Point{X: corner.X + width, Y: corner.Y + height}}
		w.boxes[node.ID] = box
		return box
	}
	_, title := w.labels.dotLabelExtent(node)
	inner := Point{X: corner.X + dotClusterMargin, Y: corner.Y + title + dotClusterMargin}
	members := w.packRows(w.unplacedTops(node.Children), inner, math.Max(across-2*dotClusterMargin, 1))
	box := nodeBox{low: corner, high: Point{X: members.high.X + dotClusterMargin, Y: members.high.Y + dotClusterMargin}}
	w.boxes[node.ID] = box
	return box
}

// dotWriter holds what one rendering's DOT form needs across nodes and edges.
type dotWriter struct {
	b                strings.Builder
	kind             Kind
	direction        Direction
	pinLabelBoxes    []nodeBox
	fallbackPins     map[string]bool
	tree             bool                    // containment as edges, not clusters
	nesting          map[[2]string]bool      // the tree's children whose membership is an edge of its own
	nodes            nodeTree                // every node by ID with its parent, for the memberships a cluster draws
	action           bool                    // the pins name what a flow carries
	sources          map[string]bool         // port IDs an edge leaves from
	clusters         map[string]bool         // node IDs drawn as clusters
	enclosing        map[string][]string     // node ID -> the cluster IDs around it
	compound         bool                    // an edge is clipped at a cluster
	rankLinks        []rankLink              // the unseen edges ranking siblings
	lines            Lines                   // the edge routing asked for
	canvas           *Canvas                 // the surface positions are flipped against
	placement        *placement              // which nodes have a place, shared with every form
	drawn            map[string]bool         // node ID -> in the rendering's trees
	frame            dotFrameLayout          // where a positioned drawing's frame and its compartments are drawn
	boxes            map[string]nodeBox      // node ID -> the box it is drawn in, for every node that has one
	spread           map[string]boundarySide // node ID -> the side of its cluster a port member was spread along, its routes ending on it
	pins             map[string]nodeBox      // port ID -> the box its pin is drawn in, for every port of a boxed node
	ported           map[string]*Node        // port ID -> the node it is a port of
	ports            portView                // the ports drawn of each node, and how they are named
	stated           map[string]bool         // node IDs the drawing itself boxes, once a strip adds boxes of its own
	held             map[Point]string        // the sizeless points pinned so far, by position
	edgePoints       map[string]Point        // positions of cluster anchors and notes, by ID
	headerPins       map[int]bool            // which routed edge ends have a separate header pin and whether it is the head
	borderPoints     int                     // number of edge border points declared
	omitted          map[string]bool         // node IDs left undrawn for want of a box
	edges            []Edge                  // the rendering's edges, each route led on to the ends it stopped short of
	routed           int                     // edges with a route to write
	notices          []string                // geometry the form cannot draw
	fills            familyFills             // the palette fills, by keyword family
	labels           labeller                // the node labels, headed relative to the roots' namespace
	skin             dotSkin                 // the drawing style's defaults
	links            Links
	notes            []Note       // the notes the drawing keeps, those of the nodes it draws
	noteBoxes        []nodeBox    // where each positioned note is drawn, by index in notes
	placer           *labelPlacer // where the routed edges' labels went, once one is placed
	pinLabels        map[string]Point
	pinLabelNodes    strings.Builder
	orthoLabels      map[int][3]Point
	segments         [][2]Point // the routed edges' segments, which a label's cover counts crossing
	segmentStrokes   []float64
	noteShown        []int     // note index -> the index of the note drawn for it, itself unless a twin at the same place is
	pictures         []Picture // the pictures drawn, each at its stated bounds
	pictureRefusals  []error
	stripLabelBounds nodeBox
	frameRoot        string   // the root the Cameo frame header names, drawn untitled
	titles           []string // the title attributes a positioned frame's clusters would take from it were they inside

	fullArrangedLabels bool
	swimlaneStyle      *dotSwimlaneStyle
	snapshot           *dotLayoutSnapshot
	snapshotError      error
}

// The Standard B&W style, after the sysmlbw PlantUML skin: Helvetica text,
// white fills, thin #181818 lines, edge text a point smaller than node text.
const (
	dotFontName      = "Helvetica"
	dotLineColor     = "#181818"
	dotEdgeFontPts   = 13
	dotPenWidthOne   = "penwidth=1"
	dotFillBlack     = "fillcolor=black"
	dotShapePoint    = "shape=point"
	dotStyleInvis    = "style=invis"
	dotLabelPrefix   = "label="
	dotFillWhite     = "fillcolor=white"
	dotArrowheadNone = "arrowhead=none"
	dotArrowheadVee  = "arrowhead=vee"
	dotStyleFilled   = "style=filled"
	dotStyleDashed   = "style=dashed"
	dotFixedSize     = "fixedsize=true"
	dotMarginZero    = "margin=0"
	dotShapeCircle   = "shape=circle"
	dotLabelTop      = "labelloc=t"
	dotDirBack       = "dir=back"
	dotHTMLLabel     = "label=<"
)

// dotSkin is a drawing style's defaults: what the `node` and `edge` statements
// open the digraph with, and what a node or edge is measured against.
type dotSkin struct {
	style    DrawingStyle
	cameo    bool    // the Cameo look; false is the Pilot Standard B&W
	font     string  // the text font
	fontSize float64 // node text, in points
	edgePts  float64 // edge text, in points
	line     string  // the default pen
	text     string  // the default text colour; empty is black
}

func (s dotSkin) modern() bool { return s.style.modern() }

func (s dotSkin) editorial() bool { return s.style == StyleEditorial }

// skinOf is the skin of an already selected drawing style.
func skinOf(style DrawingStyle) dotSkin {
	switch style {
	case StyleBlueprint:
		return dotSkin{style: style, font: "Liberation Sans", fontSize: 12, edgePts: 10, line: "#5B789D", text: "#142740"}
	case StyleEditorial:
		return dotSkin{style: style, font: "DejaVu Sans", fontSize: 12, edgePts: 10, line: "#656F6C", text: "#202B2A"}
	}
	if style == StyleCameo {
		return dotSkin{cameo: true, font: cameoFontName, fontSize: cameoFontSize, edgePts: cameoSmallPts, line: cameoLineColor, text: cameoTextColor}
	}
	return dotSkin{font: dotFontName, fontSize: dotFontSize, edgePts: dotEdgeFontPts, line: dotLineColor}
}

// nodeDefaults is the `node` statement the digraph opens with; a node lists only
// what it deviates in. The Cameo skin fills with a block's orange gradient.
func (s dotSkin) nodeDefaults() []string {
	if s.modern() {
		return []string{shapeBox, dotStyleFilled, dotFillWhite, dotColorAttr(s.line),
			dotFontAttr(s.font), dotFontSizeAttr(s.fontSize), dotFontColorAttr(s.text), dotPenWidthOne}
	}
	if s.cameo {
		return []string{shapeBox, dotStyleFilled, dotFillAttr(cameoBlockFill), "gradientangle=0", dotColorAttr(cameoBlockLine),
			dotFontAttr(s.font), dotFontSizeAttr(s.fontSize), dotFontColorAttr(s.text), dotPenWidthOne}
	}
	return []string{shapeBox, dotStyleFilled, dotFillWhite, dotColorAttr(s.line),
		dotFontAttr(s.font), dotFontSizeAttr(s.fontSize), "penwidth=0.5"}
}

// edgeDefaults is the `edge` statement the digraph opens with. Cameo draws
// open arrowheads, which a connection or containment edge then takes off.
func (s dotSkin) edgeDefaults() []string {
	if s.modern() {
		return []string{dotColorAttr(s.line), dotFontAttr(s.font), dotFontSizeAttr(s.edgePts),
			dotFontColorAttr(s.text), dotPenWidthOne}
	}
	if s.cameo {
		return []string{dotColorAttr(cameoEdgeColor), dotFontAttr(s.font), dotFontSizeAttr(s.edgePts),
			dotFontColorAttr(s.text), dotPenWidthOne, "arrowhead=open"}
	}
	return []string{dotColorAttr(s.line), dotFontAttr(s.font), dotFontSizeAttr(s.edgePts), dotPenWidthOne}
}

// fill is the skin's fill and pen for a plain node of the kind, beyond the
// node defaults: Cameo's state and action gradients; the Pilot's are the defaults.
func (s dotSkin) fill(kind string) []string {
	if !s.cameo {
		return nil
	}
	fill, pen := cameoFill(kind)
	if fill == cameoBlockFill {
		return nil
	}
	return []string{dotFillAttr(fill), dotColorAttr(pen)}
}

// rounded reports whether the skin rounds a plain node of the kind: the Pilot
// rounds usages, Cameo states and actions.
func (s dotSkin) rounded(kind string) bool {
	if s.modern() || controlKinds[kind] || kind == swimlaneKind {
		return false
	}
	if s.cameo {
		return cameoRounded(kind)
	}
	return !isDefinitionKind(kind)
}

// dotStyleAttributes is what a Style sets on a node or edge after the skin;
// coloured leaves out the fill and pen colour the palette branch wrote.
func dotStyleAttributes(style *Style, coloured bool) []string {
	if style == nil {
		return nil
	}
	var attrs []string
	if style.Fill != "" && !coloured {
		attrs = append(attrs, dotFillAttr(style.Fill))
	}
	if style.Line != "" && !coloured {
		attrs = append(attrs, dotColorAttr(style.Line))
	}
	if style.LineWidth > 0 {
		attrs = append(attrs, dotPenWidthAttr(style.LineWidth))
	}
	if style.Text != "" {
		attrs = append(attrs, dotFontColorAttr(style.Text))
	}
	if style.Font != "" {
		attrs = append(attrs, dotFontAttr(style.Font))
	}
	if style.FontSize > 0 {
		attrs = append(attrs, dotFontSizeAttr(style.FontSize))
	}
	return attrs
}

// styledLabel applies the requested emphasis to HTML-like label text.
func (s dotSkin) styledLabel(attr string, style *Style) string {
	if style == nil || !(style.Bold || style.Italic) || !strings.HasPrefix(attr, dotHTMLLabel) {
		return attr
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(attr, dotHTMLLabel), ">")
	if s.modern() && strings.HasPrefix(inner, "<table ") {
		var styled strings.Builder
		for cell := range strings.SplitAfterSeq(inner, "</td>") {
			if start := strings.LastIndex(cell, "<td"); start >= 0 && strings.HasSuffix(cell, "</td>") {
				if end := strings.IndexByte(cell[start:], '>'); end >= 0 {
					end += start + 1
					styled.WriteString(cell[:end])
					if content := strings.TrimSuffix(cell[end:], "</td>"); content != "" {
						styled.WriteString(dotStyledText(content, style))
					}
					styled.WriteString("</td>")
					continue
				}
			}
			styled.WriteString(cell)
		}
		return dotHTMLLabel + styled.String() + ">"
	}
	return dotHTMLLabel + dotStyledText(inner, style) + ">"
}

func dotStyledText(inner string, style *Style) string {
	if style.Italic && !dotWrapped(inner, "i") {
		inner = "<i>" + inner + "</i>"
	}
	if style.Bold && !dotWrapped(inner, "b") {
		inner = "<b>" + inner + "</b>"
	}
	return inner
}

// dotWrapped reports whether an HTML-like label is one element of the tag.
func dotWrapped(inner, tag string) bool {
	opening, closing := "<"+tag+">", "</"+tag+">"
	return strings.HasPrefix(inner, opening) && strings.HasSuffix(inner, closing) &&
		!strings.Contains(inner[len(opening):len(inner)-len(closing)], closing)
}

// dotOverridden drops every attribute a later one of the same name replaces,
// so a Style's fill or pen stands alone rather than after the skin's.
func dotOverridden(attrs []string) []string {
	kept := attrs[:0:0]
	for i, attr := range attrs {
		name, _, _ := strings.Cut(attr, "=")
		later := false
		for _, other := range attrs[i+1:] {
			if otherName, _, _ := strings.Cut(other, "="); otherName == name {
				later = true
				break
			}
		}
		if !later {
			kept = append(kept, attr)
		}
	}
	return kept
}

// dotStyled is attrs with what a Style sets after them, the Style's pen width
// replacing the one the notation gave.
func dotStyled(attrs []string, style *Style) []string {
	if style != nil && style.LineWidth > 0 {
		attrs = slices.DeleteFunc(attrs, func(attr string) bool { return strings.HasPrefix(attr, dotPenWidthName+"=") })
	}
	return append(attrs, dotStyleAttributes(style, false)...)
}

// dotPenWidthAttr is the `penwidth` attribute of a line width in points.
func dotPenWidthAttr(width float64) string { return dotPenWidthName + "=" + formatCoord(width) }

const dotPenWidthName = "penwidth"

// dotColorAttr and dotFontAttr are the quoted `color` and `fontname` attributes.
func dotColorAttr(color string) string     { return "color=" + dotQuote(color) }
func dotFontAttr(name string) string       { return "fontname=" + dotQuote(name) }
func dotFillAttr(color string) string      { return "fillcolor=" + dotQuote(color) }
func dotFontColorAttr(color string) string { return "fontcolor=" + dotQuote(color) }
func dotFontSizeAttr(pts float64) string   { return "fontsize=" + formatCoord(pts) }
func dotXLabelAttr(text string) string     { return "xlabel=" + dotQuote(text) }
func dotWidthAttr(px float64) string       { return "width=" + dotInches(px) }
func dotHeightAttr(px float64) string      { return "height=" + dotInches(px) }

// nodeBox is where a node is drawn, top-left to bottom-right in pixels; stated
// when the Layout gives its size and not only its corner.
type nodeBox struct {
	low, high Point
	stated    bool
}

// centre is the middle of the box, the point Graphviz pins a node at.
func (b nodeBox) centre() Point {
	return Point{X: (b.low.X + b.high.X) / 2, Y: (b.low.Y + b.high.Y) / 2}
}

// size is the box's width and height, to a millionth of a pixel so the
// subtraction leaves no float dust.
func (b nodeBox) size() (width, height float64) {
	return math.Round((b.high.X-b.low.X)*1e6) / 1e6, math.Round((b.high.Y-b.low.Y)*1e6) / 1e6
}

// encloses reports whether other lies within b and is the smaller of the two.
func (b nodeBox) encloses(other nodeBox) bool {
	return other != b && other.low.X >= b.low.X && other.low.Y >= b.low.Y &&
		other.high.X <= b.high.X && other.high.Y <= b.high.Y
}

// routeEnd is where a route ends at a node, and the waypoint it goes on to;
// open when the route stops short of the node, at an elided node's place.
type routeEnd struct {
	node     string
	at, next Point
	open     bool
}

// routeEnds is where the edge's route ends at each of its ends; none for an
// edge without a route.
func (e Edge) routeEnds() []routeEnd {
	n := len(e.Route)
	if n < 2 {
		return nil
	}
	return []routeEnd{
		{node: e.From, at: e.Route[0], next: e.Route[1], open: e.openFrom},
		{node: e.To, at: e.Route[n-1], next: e.Route[n-2], open: e.openTo},
	}
}

// reachingEnds is the ends of the routes that reach a node, out of ends; the
// ends that stop short of it when none reaches it, as the place it has.
func reachingEnds(ends []routeEnd) []routeEnd {
	var reaching []routeEnd
	for _, end := range ends {
		if !end.open {
			reaching = append(reaching, end)
		}
	}
	if len(reaching) == 0 {
		return ends
	}
	return reaching
}

// ledEdges is edges with every route that stops short of an end led on to it,
// from the point of the end's box's border facing where the route stops, when
// that is not the point itself; an end with no box is left short. A route that
// reaches a boundary symbol spread along its cluster's side ends on the
// symbol's border instead, facing the waypoint before.
func (w *dotWriter) ledEdges(edges []Edge) []Edge {
	led := make([]Edge, 0, len(edges))
	for _, edge := range edges {
		if box, ok := w.boxes[edge.From]; ok && edge.openFrom {
			at := edge.Route[0]
			if lead := box.faces(at, at); lead != at {
				edge.Route = append([]Point{lead}, edge.Route...)
			}
			edge.openFrom = false
		} else if ok && w.spreadAlongSide(edge.From) && len(edge.Route) > 1 {
			edge.Route = append([]Point{box.toward(edge.Route[1])}, edge.Route[1:]...)
		}
		n := len(edge.Route)
		if box, ok := w.boxes[edge.To]; ok && edge.openTo {
			at := edge.Route[n-1]
			if lead := box.faces(at, at); lead != at {
				edge.Route = append(slices.Clone(edge.Route), lead)
			}
			edge.openTo = false
		} else if ok && w.spreadAlongSide(edge.To) && n > 1 {
			edge.Route = append(slices.Clone(edge.Route[:n-1]), box.toward(edge.Route[n-2]))
		}
		led = append(led, edge)
	}
	return led
}

// placeNodes finds the box of every node that has one: the one its Layout
// states; for a cluster with none, the one round its placed members; else the
// one the routes of its edges meet — those that reach it, or failing any, those
// that stop short of it. Only a node with none of these is unplaced.
func (w *dotWriter) placeNodes(roots []*Node, edges []Edge) {
	ends := map[string][]routeEnd{}
	for _, edge := range edges {
		for _, end := range edge.routeEnds() {
			ends[end.node] = append(ends[end.node], end)
		}
	}
	var derived []*Node
	for _, root := range roots {
		w.placeNode(root, ends, &derived)
	}
	for _, root := range roots {
		w.pinLayoutPorts(root, nil)
	}
	for _, root := range roots {
		w.spreadBoundaries(root, ends)
	}
	// A node placed by its neighbours waits for one of them to have a box; one with none takes
	// its place under its siblings.
	for waiting := derived; len(waiting) > 0; {
		var later []*Node
		for _, node := range waiting {
			if box, ok := w.derivedBox(node, edges); ok {
				w.boxes[node.ID] = box
			} else {
				later = append(later, node)
			}
		}
		if len(later) == len(waiting) {
			for _, node := range later {
				w.boxes[node.ID] = w.besideSiblings(node)
			}
			break
		}
		waiting = later
	}
	// A cluster boxed round its members ahead of a node outside it is boxed again clear of that node.
	for _, root := range roots {
		w.reboxClusters(root)
	}
}

// reboxClusters recomputes, members first, the box of every cluster under node
// boxed round its members, once nodes placed by their neighbours have theirs
// and spread boundary symbols their new places.
func (w *dotWriter) reboxClusters(node *Node) {
	for _, child := range node.Children {
		w.reboxClusters(child)
	}
	if _, ok := w.boxes[node.ID]; !ok || len(node.Children) == 0 || w.tree {
		return
	}
	switch {
	case node.Geometry.placed() && !node.Geometry.HasSize:
		w.boxes[node.ID] = w.clusterBox(node)
	case !node.Geometry.placed():
		if members := w.titledBox(node); members != nil {
			w.boxes[node.ID] = *members
		}
	}
}

// placeNode records the box of every placed node under and including node,
// members first so a cluster can be boxed round them; a node placed by its
// neighbours is collected for boxing once every neighbour has a box.
func (w *dotWriter) placeNode(node *Node, ends map[string][]routeEnd, derived *[]*Node) {
	for _, child := range node.Children {
		w.placeNode(child, ends, derived)
	}
	if !w.placement.placed[node.ID] {
		return
	}
	cluster := len(node.Children) > 0 && !w.tree
	switch {
	case w.placement.derived[node.ID]:
		*derived = append(*derived, node)
	case node.Geometry.placed() && cluster:
		w.boxes[node.ID] = w.clusterBox(node)
	case node.Geometry.placed():
		w.boxes[node.ID] = w.statedBox(node)
	case cluster && w.membersBox(node) != nil:
		w.boxes[node.ID] = *w.titledBox(node)
	case pinPlaced(node):
		w.boxes[node.ID] = pinsBox(node)
	default:
		w.boxes[node.ID] = w.routedBox(node, reachingEnds(ends[node.ID]))
	}
}

// pinsBox is the box of a node no Layout places round the ports pinned on it that one does
// place: each port's square centred on its Layout, the node a margin out from them.
func pinsBox(node *Node) nodeBox {
	var box *nodeBox
	for _, port := range node.Ports {
		if !port.Geometry.placed() {
			continue
		}
		at := port.Geometry.centre()
		pin := pinAround(Point{X: halfPixel(at.X), Y: halfPixel(at.Y)})
		grown := nodeBox{low: Point{X: pin.low.X - dotClusterMargin, Y: pin.low.Y - dotClusterMargin},
			high: Point{X: pin.high.X + dotClusterMargin, Y: pin.high.Y + dotClusterMargin}}
		if box == nil {
			box = &grown
			continue
		}
		*box = box.union(grown)
	}
	return *box
}

// statedBox is the box a Layout places a plain node in: from its top-left
// corner, the stated size or the one fitted to its label.
func (w *dotWriter) statedBox(node *Node) nodeBox {
	g := node.Geometry
	width, height := w.labels.dotBox(node)
	return nodeBox{low: Point{X: g.X, Y: g.Y}, high: Point{X: g.X + width, Y: g.Y + height}, stated: g.HasSize}
}

// routedBox is the box a node with no Layout takes from the routes that meet
// it, sized to its label: centred one reach back from each route's end along
// its end segment, so the route meets the border, at their mean under several.
// A bar the routes reach sideways stands upright.
func (w *dotWriter) routedBox(node *Node, ends []routeEnd) nodeBox {
	width, height := w.labels.dotBox(node)
	if isBarKind(node.Kind) && routesSideways(ends) {
		width, height = height, width
	}
	var sum Point
	for _, end := range ends {
		centre := end.at
		if d := math.Hypot(end.next.X-end.at.X, end.next.Y-end.at.Y); d > 0 {
			ux, uy := (end.next.X-end.at.X)/d, (end.next.Y-end.at.Y)/d
			reach := dotReach(w.round(node), width, height, ux, uy)
			centre = Point{X: end.at.X - ux*reach, Y: end.at.Y - uy*reach}
		}
		sum.X += centre.X
		sum.Y += centre.Y
	}
	n := float64(len(ends))
	c := Point{X: sum.X / n, Y: sum.Y / n}
	return nodeBox{low: Point{X: c.X - width/2, Y: c.Y - height/2}, high: Point{X: c.X + width/2, Y: c.Y + height/2}}
}

// routesSideways reports whether the routes meeting a node run more across than
// up and down where they end, summed over all of them.
func routesSideways(ends []routeEnd) bool {
	var dx, dy float64
	for _, end := range ends {
		dx += math.Abs(end.next.X - end.at.X)
		dy += math.Abs(end.next.Y - end.at.Y)
	}
	return dx > dy
}

// dotEndGap is the space, in pixels, between a start or final node placed by
// its neighbours and the nearest of them.
const dotEndGap = 20

// derivedBox is the box of a start or final node its neighbours place: centred
// over the nodes its edges go to and dotEndGap above the topmost, or under the
// nodes its edges come from and dotEndGap below the lowest.
func (w *dotWriter) derivedBox(node *Node, edges []Edge) (nodeBox, bool) {
	width, height := w.labels.dotBox(node)
	if !endKind(node.Kind) {
		if box, ok := w.betweenBox(node, edges, width, height); ok {
			return box, true
		}
	}
	start := node.Kind == startKind || node.Kind == "initial"
	if !endKind(node.Kind) {
		// A node with no name only the nodes after it place stands above them.
		start = !slices.ContainsFunc(edges, func(e Edge) bool {
			_, boxed := w.boxes[e.From]
			return e.To == node.ID && boxed
		})
	}
	var sum, n float64
	edge := math.Inf(1)
	if !start {
		edge = math.Inf(-1)
	}
	for _, e := range edges {
		other, ok := edgeOtherEnd(e, node.ID)
		if !ok {
			continue
		}
		box, ok := w.boxes[other]
		if !ok {
			continue
		}
		sum += box.centre().X
		n++
		if start {
			edge = math.Min(edge, box.low.Y)
		} else {
			edge = math.Max(edge, box.high.Y)
		}
	}
	if n == 0 {
		return nodeBox{}, false
	}
	cx := sum / n
	if start {
		return nodeBox{low: Point{X: cx - width/2, Y: edge - dotEndGap - height}, high: Point{X: cx + width/2, Y: edge - dotEndGap}}, true
	}
	return nodeBox{low: Point{X: cx - width/2, Y: edge + dotEndGap}, high: Point{X: cx + width/2, Y: edge + dotEndGap + height}}, true
}

// besideSiblings is the box of a node with no name and no edge: dotEndGap under the lowest
// of the boxed nodes drawn beside it, at the left of the leftmost.
func (w *dotWriter) besideSiblings(node *Node) nodeBox {
	width, height := w.labels.dotBox(node)
	left, bottom := math.Inf(1), math.Inf(-1)
	if parent := w.placement.parents[node.ID]; parent != nil {
		for _, sibling := range parent.Children {
			if box, ok := w.boxes[sibling.ID]; ok && sibling != node {
				left, bottom = math.Min(left, box.low.X), math.Max(bottom, box.high.Y)
			}
		}
	}
	if math.IsInf(left, 0) {
		left, bottom = 0, -dotEndGap
	}
	return nodeBox{low: Point{X: left, Y: bottom + dotEndGap}, high: Point{X: left + width, Y: bottom + dotEndGap + height}}
}

// betweenBox is the box of a node with no name its neighbours place: centred midway between
// the nodes its edges come from and those they go to, when both sides have a box.
func (w *dotWriter) betweenBox(node *Node, edges []Edge, width, height float64) (nodeBox, bool) {
	var from, to Point
	var froms, tos float64
	for _, e := range edges {
		other, ok := edgeOtherEnd(e, node.ID)
		box, boxed := w.boxes[other]
		if !ok || !boxed || other == node.ID {
			continue
		}
		c := box.centre()
		if e.To == node.ID {
			from, froms = Point{X: from.X + c.X, Y: from.Y + c.Y}, froms+1
		} else {
			to, tos = Point{X: to.X + c.X, Y: to.Y + c.Y}, tos+1
		}
	}
	if froms == 0 || tos == 0 {
		return nodeBox{}, false
	}
	cx, cy := (from.X/froms+to.X/tos)/2, (from.Y/froms+to.Y/tos)/2
	return nodeBox{low: Point{X: cx - width/2, Y: cy - height/2}, high: Point{X: cx + width/2, Y: cy + height/2}}, true
}

// dotReach is the distance from the centre of a node's shape to its border along
// a unit direction: a round shape's radius, the edge of a box otherwise.
func dotReach(round bool, width, height, ux, uy float64) float64 {
	if round {
		return width / 2
	}
	reach := math.Inf(1)
	if ux != 0 {
		reach = math.Min(reach, width/2/math.Abs(ux))
	}
	if uy != 0 {
		reach = math.Min(reach, height/2/math.Abs(uy))
	}
	return reach
}

// engine is the Graphviz command the text is written for: `neato -n` keeps every
// node where it is pinned, `-n2` keeps the routes too and draws the other edges.
// Every node drawn in a positioned drawing is pinned, so plain `neato` is never named.
func (w *dotWriter) engine() string {
	switch {
	case w.snapshot != nil:
		return "nop2"
	case !w.placement.positioned():
		return "dot"
	case w.routed > 0:
		return "neato -n2"
	}
	return "neato -n"
}

// graphvizEngines are the layout engines a `// layout:` header may name.
var graphvizEngines = map[string]bool{
	"dot": true, "neato": true, "nop2": true, "fdp": true, "sfdp": true, "circo": true, "twopi": true, "osage": true, "patchwork": true,
}

// DOTLayout reads the `// layout:` header among the comment lines ahead of a
// DOT graph: the Graphviz engine it names and the flags after it (`-n`,
// `-n2`). A source without a header, or naming no engine, reports none.
func DOTLayout(source string) (engine string, flags []string) {
	for _, line := range strings.Split(source, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "//") {
			return "", nil
		}
		spec, ok := strings.CutPrefix(line, "// layout:")
		if !ok {
			continue
		}
		fields := strings.Fields(spec)
		if len(fields) == 0 || !graphvizEngines[fields[0]] {
			return "", nil
		}
		return fields[0], fields[1:]
	}
	return "", nil
}

// collectClusters records every node under node that is drawn as a cluster
// and the clusters each node sits in, outermost first.
func (w *dotWriter) collectClusters(node *Node, around []string) {
	w.enclosing[node.ID] = around
	if len(node.Children) == 0 {
		return
	}
	w.clusters[node.ID] = true
	around = append(around[:len(around):len(around)], node.ID)
	for _, child := range node.Children {
		w.collectClusters(child, around)
	}
}

// clipped reports whether an edge's end at node is clipped at node's cluster:
// node is a cluster that does not enclose the other end.
func (w *dotWriter) clipped(node, other string) bool {
	return w.clusters[node] && !slices.Contains(w.enclosing[other], node)
}

// collectDrawn records the ID of every node in the rendering's trees.
func (w *dotWriter) collectDrawn(nodes []*Node) {
	for _, node := range nodes {
		w.drawn[node.ID] = true
		w.collectDrawn(node.Children)
	}
}

// draws reports whether the DOT declares a node for id: it is in the
// rendering's trees and not left undrawn for want of a place.
func (w *dotWriter) draws(id string) bool { return w.drawn[id] && !w.omitted[id] }

// drawnEdges is edges without those at an ID the DOT declares no node for,
// each noticed rather than written to an undeclared node.
func (w *dotWriter) drawnEdges(edges []Edge) []Edge {
	kept := make([]Edge, 0, len(edges))
	for _, edge := range edges {
		if w.draws(edge.From) && w.draws(edge.To) {
			kept = append(kept, edge)
			continue
		}
		w.notices = append(w.notices, fmt.Sprintf("edge %s->%s has an end the rendering draws no node for; no edge is drawn", edge.From, edge.To))
	}
	return kept
}

// dotClusterName is the subgraph name of the cluster drawn for a node.
func dotClusterName(id string) string { return "cluster_" + id }

// graphAttributes is the graph attribute list: the font, the layout direction
// when one is stated, `compound` when an edge is clipped at a cluster, the
// `splines` routing when one is asked for, and the pixel scale when a node is
// positioned.
func (w *dotWriter) graphAttributes(direction Direction) []string {
	attrs := []string{dotFontAttr(w.skin.font)}
	if w.skin.text != "" {
		attrs = append(attrs, dotFontColorAttr(w.skin.text))
	}
	if direction != "" {
		attrs = append(attrs, "rankdir="+string(direction))
	}
	if w.skin.modern() {
		background := "#F5F8FC"
		if w.skin.editorial() {
			background = "#FAF9F6"
		}
		attrs = append(attrs, "bgcolor="+dotQuote(background))
	}
	if w.compound && !w.placement.positioned() {
		attrs = append(attrs, "compound=true")
	}
	if attr := w.lines.dotAttribute(); attr != "" {
		attrs = append(attrs, attr)
	}
	if w.snapshot != nil {
		attrs = append(attrs, "layout=nop2", "inputscale=72", "dpi=72")
	} else if w.placement.positioned() {
		attrs = append(attrs, "layout=neato", "inputscale=72", "dpi=72")
	}
	return attrs
}

// dotCanvasCorners are the nodes that hold a positioned drawing to its canvas.
var dotCanvasCorners = [2]string{"canvas:0", "canvas:1"}

// writeCanvas pins an invisible, sizeless point at each corner of a sized
// canvas, so the drawing's `bb` is the canvas; it needs an engine that keeps pins.
func (w *dotWriter) writeCanvas() {
	c := w.canvas
	if c == nil || !c.HasSize || !w.placement.positioned() {
		return
	}
	for i, corner := range [2]Point{{}, {X: c.Width, Y: c.Height}} {
		w.writeInvisiblePoint(dotCanvasCorners[i], corner, "  ")
	}
}

// flipY turns a y-down pixel coordinate into Graphviz's y-up point: measured
// from the canvas's bottom edge when it has a height, negated otherwise.
func (w *dotWriter) flipY(y float64) float64 {
	if w.canvas != nil && w.canvas.HasSize {
		return w.canvas.Height - y
	}
	return -y
}

// dotPoint is a pixel point as a Graphviz point, `x,y`.
func (w *dotWriter) dotPoint(p Point) string {
	return formatCoord(p.X) + "," + formatCoord(w.flipY(p.Y))
}

// dotInches is a pixel length in inches, at Graphviz's 72 points to the inch.
func dotInches(px float64) string {
	return formatCoord(px / 72)
}

// drawOrder moves a placed sibling ahead of the siblings its box encloses, which
// Graphviz would otherwise paint it over, as it paints in file order.
func (w *dotWriter) drawOrder(nodes []*Node) []*Node {
	ordered := make([]*Node, 0, len(nodes))
	for _, node := range nodes {
		at := len(ordered)
		if box, ok := w.boxes[node.ID]; ok {
			at = slices.IndexFunc(ordered, func(other *Node) bool {
				inner, ok := w.boxes[other.ID]
				return ok && box.encloses(inner)
			})
			if at < 0 {
				at = len(ordered)
			}
		}
		ordered = slices.Insert(ordered, at, node)
	}
	return ordered
}

// writeNode writes one node: a cluster holding its children, a plain node
// otherwise. A tree writes the node and a containment edge to each child
// instead, except a child whose membership the tree draws as an edge of its
// own. An omitted node writes nothing but the nodes under it, in its place.
func (w *dotWriter) writeNode(node *Node, depth int) {
	indent := strings.Repeat("  ", depth)
	if w.omitted[node.ID] {
		for _, child := range w.drawOrder(node.Children) {
			w.writeNode(child, depth)
		}
		return
	}
	if len(node.Children) == 0 || w.tree {
		w.writeDOTNode(node.ID, indent, w.dotNodeAttributes(node))
		w.writePins(node, indent)
		for _, child := range w.drawOrder(node.Children) {
			w.writeNode(child, depth)
			if !w.omitted[child.ID] && !w.compartmentRow(node, child) && !w.nesting[[2]string{node.ID, child.ID}] {
				w.writeEdge(Edge{From: node.ID, To: child.ID}, w.skin.containmentAttributes())
			}
		}
		return
	}
	fmt.Fprintf(&w.b, "%ssubgraph %s {\n", indent, dotQuote(dotClusterName(node.ID)))
	for _, attr := range w.dotClusterAttributes(node) {
		fmt.Fprintf(&w.b, "%s  %s;\n", indent, attr)
	}
	w.writeDOTNode(node.ID, indent+"  ", w.dotAnchorAttributes(node))
	box, boxed := w.boxes[node.ID]
	if boxed = boxed && box.low != box.high; boxed {
		w.writeCorners(dotClusterCorner(node.ID), box, indent+"  ")
	}
	if !boxed {
		w.writePins(node, indent+"  ")
	}
	// Without -n neato draws no nested cluster and draws a cluster round all it holds: the clusters
	// under a boxed one, its border's pins and a node outside its box are written after it.
	var beside []*Node
	for _, child := range w.drawOrder(node.Children) {
		if inner, ok := w.boxes[child.ID]; boxed && (w.clusters[child.ID] || !ok || !box.holds(inner.low) || !box.holds(inner.high)) {
			beside = append(beside, child)
			continue
		}
		w.writeNode(child, depth+1)
	}
	fmt.Fprintf(&w.b, "%s}\n", indent)
	if boxed {
		w.writePins(node, indent)
	}
	for _, child := range beside {
		w.writeNode(child, depth)
	}
}

// rowEdges folds the membership and typing edges of the children a tree draws
// as compartment rows by their geometry into their owner's labelled edge to
// each drawn type, as foldCompartments does for the rows it makes; every other
// edge at such a row is drawn as it is.
func (w *dotWriter) rowEdges(r *Rendering, edges []Edge) []Edge {
	if !w.tree {
		return edges
	}
	f := &folder{mode: CompartmentsPositioned, owners: map[string]string{}, rows: map[string]*Node{}, nesting: r.nestingEdges()}
	var walk func(node *Node)
	walk = func(node *Node) {
		for _, child := range node.Children {
			if w.compartmentRow(node, child) {
				f.record(child, node.ID)
				continue
			}
			walk(child)
		}
	}
	for _, root := range r.Roots {
		walk(root)
	}
	if len(f.rows) == 0 {
		return edges
	}
	folded, _ := f.foldMemberships(edges)
	for _, edge := range folded {
		if w.draws(edge.From) && w.draws(edge.To) {
			f.grey(edge.row)
		}
	}
	return folded
}

// compartmentRow reports whether child is drawn inside parent's box, a
// compartment row of it, where the row already says what an edge would.
func (w *dotWriter) compartmentRow(parent, child *Node) bool {
	outer, ok := w.boxes[parent.ID]
	if !ok {
		return false
	}
	inner, ok := w.boxes[child.ID]
	return ok && outer.encloses(inner)
}

// writeEdge joins ports, nodes, or cluster anchors. A positioned cluster end
// that needs clipping uses a border point rather than Graphviz's compound edges.
func (w *dotWriter) writeEdge(edge Edge, attrs []string) {
	from, to := w.portEnd(edge.From, edge.FromPort), w.portEnd(edge.To, edge.ToPort)
	clipFrom := from == "" && w.clipped(edge.From, edge.To)
	clipTo := to == "" && w.clipped(edge.To, edge.From)
	if w.placement.positioned() {
		if clipFrom {
			toward, ok := w.edgeCentre(edge.To, edge.ToPort)
			from = w.writeBorderPoint(edge.From, toward, ok, edge.Route, false)
		}
		if clipTo {
			toward, ok := w.edgeCentre(edge.From, edge.FromPort)
			to = w.writeBorderPoint(edge.To, toward, ok, edge.Route, true)
		}
	} else {
		if clipFrom {
			attrs = append(attrs, "ltail="+dotQuote(dotClusterName(edge.From)))
		}
		if clipTo {
			attrs = append(attrs, "lhead="+dotQuote(dotClusterName(edge.To)))
		}
		attrs = w.splineTitleClearance(edge, to, attrs)
	}
	if from == "" {
		from = dotQuote(edge.From)
	}
	if to == "" {
		to = dotQuote(edge.To)
	}
	if from == to && edge.From != edge.To {
		from, to = dotQuote(edge.From), dotQuote(edge.To)
	}
	attrs = w.snapshotEdge(from, to, attrs)
	if len(attrs) == 0 {
		fmt.Fprintf(&w.b, "  %s -> %s;\n", from, to)
		return
	}
	if w.lines == LinesOrtho && len(edge.Route) < 2 {
		// Graphviz places no label on an orthogonal edge it routes; an xlabel it does.
		for i, attr := range attrs {
			if strings.HasPrefix(attr, dotLabelPrefix) {
				attrs[i] = "x" + attr
			}
		}
	}
	fmt.Fprintf(&w.b, "  %s -> %s [%s];\n", from, to, strings.Join(attrs, ", "))
}

// A vertically ranked succession flow into a nested member uses a side attachment
// rather than running through the centered title of the receiving container.
func (w *dotWriter) splineTitleClearance(edge Edge, to string, attrs []string) []string {
	if !w.skin.modern() || w.lines.routed() || w.swimlaneStyle != nil || edge.Kind != EdgeSuccessionFlow {
		return attrs
	}
	switch w.direction {
	case "", DirectionTopBottom, DirectionBottomTop:
	default:
		return attrs
	}
	if to != "" || w.clusters[edge.To] {
		return attrs
	}
	for _, cluster := range w.enclosing[edge.To] {
		if !w.nodes.within(cluster, edge.From) {
			return append(attrs, "headport=e")
		}
	}
	return attrs
}

func (w *dotWriter) edgeCentre(id, port string) (Point, bool) {
	if pin, ok := w.pins[port]; ok {
		return pin.centre(), true
	}
	if point, ok := w.edgePoints[id]; ok {
		return point, true
	}
	box, ok := w.boxes[id]
	return box.centre(), ok
}

func (w *dotWriter) writeBorderPoint(id string, toward Point, known bool, route []Point, head bool) string {
	box, ok := w.boxes[id]
	if !ok || box.low == box.high {
		return ""
	}
	anchor := w.edgePoints[id]
	if n := len(route); n > 1 {
		end, next := route[0], route[1]
		if head {
			end, next = route[n-1], route[n-2]
		}
		if box.holds(end) && (end.X == box.low.X || end.X == box.high.X || end.Y == box.low.Y || end.Y == box.high.Y) {
			return w.borderPoint(box, end)
		}
		if next != anchor {
			toward, known = next, true
		}
	}
	if !known || toward == anchor {
		return ""
	}
	dx, dy := toward.X-anchor.X, toward.Y-anchor.Y
	x, y := box.high.X, box.high.Y
	if dx < 0 {
		x = box.low.X
	}
	if dy < 0 {
		y = box.low.Y
	}
	if dy == 0 || dx != 0 && (x-anchor.X)/dx <= (y-anchor.Y)/dy {
		return w.borderPoint(box, Point{X: x, Y: anchor.Y + dy*((x-anchor.X)/dx)})
	}
	return w.borderPoint(box, Point{X: anchor.X + dx*((y-anchor.Y)/dy), Y: y})
}

func (w *dotWriter) borderPoint(box nodeBox, point Point) string {
	if id, ok := w.held[point]; ok {
		return dotQuote(id)
	}
	if w.lines == LinesOrtho {
		var ok bool
		point, ok = w.clearBorderPoint(box, point)
		if !ok {
			return ""
		}
	}
	id := "edge-border:" + strconv.Itoa(w.borderPoints)
	w.borderPoints++
	w.writeInvisiblePoint(id, point, "  ")
	return dotQuote(id)
}

func (w *dotWriter) writeInvisiblePoint(id string, point Point, indent string) {
	w.held[point] = id
	w.writeDOTNode(id, indent, append(slices.Clone(dotInvisibleAttributes), w.dotPin(point)))
}

// dotAnnotationAttributes draws an annotation node (§8.2.3.4) as the note
// shape: its keyword over its name in bold, then its locale or language and
// its body in plain type; an unnamed comment is its text alone. A stated box
// pins and sizes it as it does any node.
func (w *dotWriter) dotAnnotationAttributes(node *Node) []string {
	attrs := []string{shapeNote}
	if w.skin.cameo {
		attrs = append(attrs, dotFillAttr(cameoNoteFill), dotColorAttr(cameoLineColor))
	}
	attrs = append(attrs, w.fillAttributes(node)...)
	if node.Geometry != nil && node.Geometry.HasSize {
		return append(attrs, w.dotStatedLabel(node)...)
	}
	return append(attrs, w.labels.dotAnnotationLabel(node))
}

// dotNodeAttributes is a plain node's attribute list: the shape and style its
// Kind chooses, its family colours under a palette, its label, then its
// position and size when a box places it.
func (w *dotWriter) dotNodeAttributes(node *Node) []string {
	var attrs []string
	stated := node.Geometry != nil && node.Geometry.HasSize
	switch {
	case node.Kind == startKind && !w.symbol(node):
		attrs = []string{dotShapePoint, dotFillBlack, `label=""`}
	case w.symbol(node):
		attrs = w.dotSymbolAttributes(node)
	case itemBox(node):
		// An item box on a connection line has no border: text and arrow alone.
		attrs = []string{"shape=plaintext", dotMarginZero, w.labels.dotLabel(node)}
	case node.Kind == "initial" || node.Kind == "final":
		attrs = w.dotPseudostateAttributes(node)
	case node.Kind == terminateKind:
		attrs = w.dotTerminateAttributes(node)
	case w.pinned(node):
		attrs = w.dotPinnedAttributes(node, w.labels.dotLabel(node))
	case annotationKind(node.Kind):
		attrs = w.dotAnnotationAttributes(node)
	default:
		attrs = w.dotPlainAttributes(node, stated)
	}
	for i, attr := range attrs {
		attrs[i] = w.skin.styledLabel(attr, node.Style)
	}
	attrs = dotOverridden(append(attrs, dotStyleAttributes(node.Style, w.fills.filled(node))...))
	if box, ok := w.boxes[node.ID]; ok {
		width, height := box.size()
		attrs = append(attrs, w.dotPin(box.centre()))
		if node.Kind != startKind || w.symbol(node) {
			attrs = append(attrs, dotWidthAttr(width), dotHeightAttr(height))
		}
		if stated || w.symbol(node) {
			attrs = append(attrs, dotFixedSize)
		}
	}
	if collapsed(node) {
		attrs = append(attrs, `comment="collapsed"`)
	}
	attrs = append(attrs, w.dotLinkAttributes(node.Origin, node.ElementID)...)
	return attrs
}

// dotPlainAttributes are the shape, fill and label of a node no special drawing applies to.
func (w *dotWriter) dotPlainAttributes(node *Node, stated bool) []string {
	var attrs []string
	if (w.kind == KindCase || w.kind == KindMixed) && caseNodeKind(node.Kind) {
		attrs = append(attrs, "shape=ellipse")
	} else if w.kind == KindCase || w.kind == KindMixed {
		switch node.Kind {
		case "objective":
			attrs = append(attrs, shapeNote)
		case "actor", "subject":
			attrs = append(attrs, shapeBox)
		default:
			if w.skin.rounded(node.Kind) {
				attrs = append(attrs, `style="rounded,filled"`)
			}
		}
	} else if w.skin.rounded(node.Kind) {
		attrs = append(attrs, `style="rounded,filled"`)
	}
	attrs = append(attrs, w.fillAttributes(node)...)
	if stated && !w.fullArrangedLabels {
		attrs = append(attrs, w.dotStatedLabel(node)...)
	} else if w.fullArrangedLabels {
		attrs = append(attrs, w.labels.dotLabel(node), dotMarginZero)
	} else {
		attrs = append(attrs, w.labels.dotLabel(node))
	}
	return attrs
}

// pinned reports whether a plain node is drawn as dotPinnedAttributes draws it: an
// unboxed node with a drawn port or pin, whose squares sit on its box's outer edge.
func (w *dotWriter) pinned(node *Node) bool {
	stated := node.Geometry != nil && node.Geometry.HasSize
	return !stated && !w.pinNode(node) && len(w.ports.of(node)) > 0
}

// dotStatedLabel is a stated box's label attributes: the label fitted to the
// box's width and its headroom with no margin taken off them, set at the top
// when that is a header strip; when the room holds no line even at the floor,
// the head is set outside as `xlabel`.
func (w *dotWriter) dotStatedLabel(node *Node) []string {
	width := node.Geometry.Width
	height, header := w.headroom(node)
	if !dotHoldsALine(width, height) {
		attrs := []string{`label=""`}
		if headed(node) {
			attrs = append(attrs, dotXLabelAttr(w.labels.head(node)))
		}
		return attrs
	}
	label, _ := w.labels.dotFittedLabel(node, width, height)
	attrs := []string{label, dotMarginZero}
	if header {
		attrs = append(attrs, dotLabelTop)
	}
	return attrs
}

// dotHoldsALine reports whether a box has room for one line at the floor size,
// were it the ellipsis alone.
func dotHoldsALine(width, height float64) bool {
	return width >= dotTextWidth("…", dotFitFloor, true) && height >= dotLineHeight(dotFitFloor)
}

// headroom is the height a stated box has for its title: the strip above the
// topmost stated box it encloses (header), or the whole box when it encloses none.
func (w *dotWriter) headroom(node *Node) (height float64, header bool) {
	box := w.boxes[node.ID]
	top := box.high.Y
	for _, inner := range w.boxes {
		if inner.stated && box.encloses(inner) && inner.low.Y < top {
			top, header = inner.low.Y, true
		}
	}
	return top - box.low.Y, header
}

// isSymbolKind reports whether a kind has a notation symbol a stated box is drawn
// as, with no text inside it: the control and pseudo-state nodes and a port.
func isSymbolKind(kind string) bool {
	switch kind {
	case startKind, "initial", "final", terminateKind, "merge", "decision", "choice", "junction":
		return true
	}
	return isBarKind(kind) || isHistoryKind(kind) || isPortKind(kind) || isDotKind(kind)
}

// isHistoryKind reports whether a kind is a history pseudo-state, drawn as a
// ring lettered H (shallow) or H* (deep).
func isHistoryKind(kind string) bool {
	return kind == shallowHistoryKind || kind == deepHistoryKind
}

// The history pseudo-state kinds, as the lowered state graph names them.
const (
	shallowHistoryKind = "shallow history"
	deepHistoryKind    = "deep history"
)

// isBarKind reports whether a kind is drawn as a fork or join bar.
func isBarKind(kind string) bool {
	return kind == "fork" || kind == "join"
}

// symbol reports whether a node is drawn as its notation symbol: a symbol kind
// in a stated box, and every one but a port in the Cameo look.
func (w *dotWriter) symbol(node *Node) bool {
	stated := node.Geometry != nil && node.Geometry.HasSize
	return isDotKind(node.Kind) || isSymbolKind(node.Kind) && (stated || w.skin.cameo && !isPortKind(node.Kind))
}

// cameoSymbolSize is the size, in points, the Cameo look draws a symbol at with
// no stated box: a bar lying across, a diamond, a dot.
func cameoSymbolSize(kind string) (width, height float64) {
	switch {
	case isBarKind(kind):
		return cameoBarWidth, cameoBarHeight
	case kind == "decision" || kind == "merge" || kind == "choice":
		return cameoDiamondWidth, cameoDiamondHeight
	}
	return dotPseudostateSize, dotPseudostateSize
}

// round reports whether a node is drawn round, so an edge reaches its border
// at its radius: the start point, the pseudo-states, and a junction or
// terminate action drawn as its symbol.
func (w *dotWriter) round(node *Node) bool {
	switch node.Kind {
	case startKind, "initial", "final", terminateKind:
		return true
	case "junction", shallowHistoryKind, deepHistoryKind:
		return w.symbol(node)
	}
	return isDotKind(node.Kind)
}

// isPortKind reports whether a kind is a port usage: `port`, `ref port`, but no
// `port def`.
func isPortKind(kind string) bool {
	return slices.Contains(strings.Fields(kind), "port") && !isDefinitionKind(kind)
}

// dotSymbolAttributes draws a symbol kind as the notation's symbol: a diamond,
// a filled bar or a port's square (the default box at the stated size), the
// filled dot or double ring. A given name or a type is set outside as `xlabel`;
// a synthesized name is not drawn. The Pilot look draws them only in a stated
// box; the Cameo look always, a bar with no box at Cameo's default size.
func (w *dotWriter) dotSymbolAttributes(node *Node) []string {
	var attrs []string
	_, boxed := w.boxes[node.ID]
	switch node.Kind {
	case "decision", "merge", "choice":
		attrs = append([]string{"shape=diamond"}, w.skin.fill(node.Kind)...)
	case "fork", "join":
		attrs = []string{dotFillBlack}
	case startKind, "initial", "junction", connectionDotKind, connectionDefDotKind, dependencyDotKind:
		attrs = []string{dotShapeCircle, dotFillBlack}
	case "final":
		attrs = []string{"shape=doublecircle", dotFillBlack}
	case terminateKind:
		attrs = []string{dotShapeCircle, dotFillWhite, dotTerminateLabel, dotMarginZero}
	case shallowHistoryKind:
		attrs = []string{dotShapeCircle, dotFillWhite, `label="H"`, dotMarginZero}
	case deepHistoryKind:
		attrs = []string{dotShapeCircle, dotFillWhite, `label="H*"`, dotMarginZero}
	default:
		attrs = append(attrs, w.fillAttributes(node)...)
	}
	if !boxed && !isPortKind(node.Kind) {
		width, height := cameoSymbolSize(node.Kind)
		attrs = append(attrs, dotWidthAttr(width), dotHeightAttr(height), dotFixedSize)
	}
	if !isHistoryKind(node.Kind) && node.Kind != terminateKind {
		attrs = append(attrs, `label=""`)
	}
	if headed(node) {
		attrs = append(attrs, dotXLabelAttr(w.labels.head(node)))
	}
	return attrs
}

// dotTerminateLabel is the X of a terminate node's crossed circle (§8.2.3.17
// terminate-node), set in the circle in place of a label.
const dotTerminateLabel = `label=<<b>✕</b>>`

// boxFill is the colour a plain node's box is filled with: the palette's for its
// family, else its Style's, else the skin's for its kind.
func (w *dotWriter) boxFill(node *Node) string {
	switch {
	case w.fills.filled(node):
		return w.fills.fill(node)
	case node.Style != nil && node.Style.Fill != "":
		return node.Style.Fill
	case w.skin.cameo:
		fill, _ := cameoFill(node.Kind)
		return fill
	}
	return "white"
}

// fillAttributes is a plain node's fill beyond the node defaults: the palette's
// family colours when one fills it, else the skin's fill for its kind.
func (w *dotWriter) fillAttributes(node *Node) []string {
	if w.fills.filled(node) {
		attrs := []string{dotFillAttr(w.fills.fill(node)), dotColorAttr(w.fills.color(node))}
		if !w.skin.cameo {
			attrs = append(attrs, dotPenWidthOne)
		}
		return attrs
	}
	return w.skin.fill(node.Kind)
}

// dotTerminateAttributes is an unboxed terminate node's shape: the crossed
// circle of the notation at the pseudo-state's size, its name outside it.
func (w *dotWriter) dotTerminateAttributes(node *Node) []string {
	attrs := []string{dotShapeCircle, dotFillWhite, dotTerminateLabel, dotMarginZero, dotWidthAttr(dotPseudostateSize), dotFixedSize}
	if shown(node) != "" {
		attrs = append(attrs, dotXLabelAttr(w.labels.head(node)))
	}
	return attrs
}

// dotPseudostateSize is the diameter, in points, of an initial or final
// pseudo-state drawn as the UML filled dot, with no name to show: 0.2in.
const dotPseudostateSize = 14.4

// dotPseudostateAttributes is an initial or final node's shape and label: the
// UML filled black dot, or double ring, when it has no given name to show, a
// labelled circle when the rendering names it. A placed one keeps its placed size.
func (w *dotWriter) dotPseudostateAttributes(node *Node) []string {
	shape := dotShapeCircle
	if node.Kind == "final" {
		shape = "shape=doublecircle"
	}
	if shown(node) != "" {
		return []string{shape, w.labels.dotLabel(node)}
	}
	attrs := []string{shape, dotFillBlack, `label=""`}
	if _, ok := w.boxes[node.ID]; !ok {
		attrs = append(attrs, dotWidthAttr(dotPseudostateSize))
	}
	return attrs
}

// Graphviz's defaults a label-fitted box is estimated with: 14pt text at 0.6em
// a glyph (0.66em in bold) and 1.2em a line, a 0.11in by 0.055in margin, a
// 0.75in by 0.5in node.
const (
	dotFontSize     = 14
	dotGlyphEm      = 0.6
	dotBoldGlyphEm  = 0.66
	dotLineEm       = 1.2
	dotMarginWidth  = 7.92
	dotMarginHeight = 3.96
	dotNodeWidth    = 54
	dotNodeHeight   = 36
	dotPointSize    = 3.6
)

// dotBox is the box a positioned node is centred in, in points: the stated
// size, or one fitted to its label so Graphviz has no cause to grow it.
func (l labeller) dotBox(node *Node) (width, height float64) {
	if g := node.Geometry; g != nil && g.HasSize {
		return g.Width, g.Height
	}
	if node.Kind == startKind && !l.skin.cameo {
		return dotPointSize, dotPointSize
	}
	if (node.Kind == "initial" || node.Kind == "final") && shown(node) == "" || node.Kind == terminateKind {
		return dotPseudostateSize, dotPseudostateSize
	}
	if l.skin.cameo && isSymbolKind(node.Kind) && !isPortKind(node.Kind) {
		return cameoSymbolSize(node.Kind)
	}
	width, height = l.dotLabelExtent(node)
	width = math.Ceil(width + 2*dotMarginWidth)
	height = math.Ceil(height + 2*dotMarginHeight)
	if node.Kind == "initial" || node.Kind == "final" {
		side := math.Max(dotNodeHeight, math.Ceil(math.Hypot(width, height)))
		return side, side
	}
	return math.Max(dotNodeWidth, width), math.Max(dotNodeHeight, height)
}

// dotLabelExtent is a label's text extent in points: its widest line by its
// lines' summed heights, the head in bold glyphs and the keyword line at 10pt.
func (l labeller) dotLabelExtent(node *Node) (width, height float64) {
	return l.measureDOTLabel(node, func(text string, size float64, bold bool) (float64, float64) {
		glyph := dotGlyphEm
		if bold {
			glyph = dotBoldGlyphEm
		}
		return float64(utf8.RuneCountInString(text)) * size * glyph, size * dotLineEm
	})
}

func (l labeller) measureDOTLabel(node *Node, measure func(string, float64, bool) (float64, float64)) (width, height float64) {
	line := func(text string, size float64, bold bool) {
		w, h := measure(text, size, bold)
		width = math.Max(width, w)
		height += h
	}
	base := l.sizeOf(node)
	if keyword := l.keyword(node); keyword != "" {
		line(keyword, l.keywordSize(), false)
	}
	for _, head := range l.headLines(node) {
		line(head, base, true)
	}
	for _, detail := range l.details(node) {
		line(detail, base, false)
	}
	if compartments := l.compartments(node); len(compartments) > 0 {
		for _, compartment := range compartments {
			line(compartment.Name, l.keywordSize(), false)
			for _, row := range compartment.Rows {
				for _, text := range strings.Split(l.rowText(row), "\n") {
					line(text, base, false)
				}
			}
			height += dotCompartmentChrome
		}
		width += dotCompartmentPadding
	}
	if l.elided(node) {
		line(ellipsisMark, base, false)
	}
	return width, height
}

// dotTextBox is the box round lines of plain text at the label size, in points,
// with a node's margin about them: what a note with no stated size takes.
func (l labeller) dotTextBox(lines []string) (width, height float64) {
	width, height = dotTextExtent(lines, l.size())
	return math.Max(dotNodeWidth, math.Ceil(width+2*dotMarginWidth)), math.Max(dotNodeHeight, math.Ceil(height+2*dotMarginHeight))
}

// dotTextExtent is the extent, in points, of lines of plain text at a font size.
func dotTextExtent(lines []string, size float64) (width, height float64) {
	for _, line := range lines {
		width = math.Max(width, float64(utf8.RuneCountInString(line))*size*dotGlyphEm)
		height += size * dotLineEm
	}
	return width, height
}

// size is the label font size the skin draws in, the Pilot's 14pt by default.
func (l labeller) size() float64 {
	if l.skin.fontSize == 0 {
		return dotFontSize
	}
	return l.skin.fontSize
}

// sizeOf is the font size a node's label is drawn in: its Style's when that
// sets one, else the skin's.
func (l labeller) sizeOf(node *Node) float64 {
	if node.Style != nil && node.Style.FontSize > 0 {
		return node.Style.FontSize
	}
	return l.size()
}

// keywordSize is the guillemet keyword line's font size under the skin.
func (l labeller) keywordSize() float64 {
	if l.skin.cameo {
		return cameoSmallPts
	}
	return dotKeywordPointSize
}

// dotFitFloor is the smallest font size, in points, a stated box's label shrinks to.
const dotFitFloor = 8

// The Cameo compartment table's chrome about its text, in points: the padding
// either side of a cell, and that of its two cells stacked (the rule between
// them is drawn within it).
const (
	dotCellPadding        = 2
	dotCompartmentPadding = 2 * dotCellPadding
	dotCompartmentChrome  = 4 * dotCellPadding
)

// dotFittedLabel is a node's label composed to fit a stated box, in a fixed
// order: the head and its keyword line together, wrapped at the box's width
// and shrunk from the node's size to the largest at which both fit; failing
// that at the floor, the head alone, shrunk the same way, and the keyword
// dropped; then the detail lines, then the compartments, each while height
// remains. A head too tall even at the floor is cut to the lines that fit and
// ellipsized. A Cameo label with detail lines is set in the compartment table,
// so it is fitted to the box less the table's chrome; when no detail line fits
// there, no table is written and the title alone is fitted to the whole box.
func (l labeller) dotFittedLabel(node *Node, width, height float64) (label string, clipped int) {
	parts := l.fitUnaccentedLabel(node, width, height)
	if accent := l.labelAccent(node); accent != "" {
		band := l.fitParts(node, width-dotCompartmentPadding-dotTitleAccentBorder, height-dotCompartmentChrome-dotTitleAccentBorder, l.elided(node))
		if band.headFits && band.head != "<b></b>" && band.head != "" &&
			(band.keyword != "" || parts.keyword == "") && len(band.details) >= len(parts.details) &&
			band.clipped <= parts.clipped && (band.elided || !parts.elided) {
			band.accent = accent
			parts = band
		}
	}
	return dotLabelAttribute(l.assemble(parts)), parts.clipped
}

func (l labeller) fitUnaccentedLabel(node *Node, width, height float64) labelParts {
	if l.compartmented(node) {
		parts := l.fitParts(node, width-dotCompartmentPadding, height-dotCompartmentChrome, l.elided(node))
		if len(parts.details) == 0 && len(parts.compartments) == 0 {
			parts = l.fitTitle(node, width, height)
			parts.details, parts.compartments = nil, nil
			parts.clipped = l.rowCount(node)
		}
		return parts
	}
	return l.fitTitle(node, width, height)
}

// fitTitle fits a label without compartments: in the padded table the ellipsis
// sets when the mark has room there, else as plain lines in the whole box.
func (l labeller) fitTitle(node *Node, width, height float64) labelParts {
	if l.elided(node) {
		if parts := l.fitParts(node, width-dotCompartmentPadding, height-dotCompartmentPadding, true); parts.elided {
			return parts
		}
	}
	return l.fitParts(node, width, height, false)
}

// fitParts is a node's label fitted to a box, by part, in dotFittedLabel's
// order; mark asks for the ellipsis row when the box has room for it.
func (l labeller) fitParts(node *Node, width, height float64, mark bool) labelParts {
	base := l.sizeOf(node)
	size, head, keyword, fits := l.fitHead(node, width, height, base)
	parts := labelParts{headFits: fits}
	parts.head = l.sized(base, size, "<b>"+dotEscapeLines(head)+"</b>")
	left := height - float64(len(head))*dotLineHeight(size)
	if len(keyword) > 0 {
		keywordSize := l.fittedKeywordSize(size, base)
		left -= float64(len(keyword)) * dotLineHeight(keywordSize)
		parts.keyword = l.sized(base, keywordSize, l.keywordText(dotEscapeLines(keyword)))
	}
	// The ellipsis keeps its padded row at the foot of the box ahead of the compartments.
	if row := dotLineHeight(size) + dotCompartmentPadding; mark && row <= left {
		left -= row
		parts.elided = true
	}
	room := fits
	for _, line := range l.details(node) {
		wrapped := dotWrap(line, width, size, false)
		used := float64(len(wrapped)) * dotLineHeight(size)
		if !room || used > left || dotOverruns(wrapped, width, size, false) {
			room = false
			break
		}
		left -= used
		parts.details = append(parts.details, l.sized(base, size, dotEscapeLines(wrapped)))
	}
	nameSize := math.Round(size * l.keywordSize() / base)
	for _, compartment := range l.compartments(node) {
		fitted := labelCompartment{name: l.sized(base, nameSize, dotEscape(compartment.Name))}
		below := left - dotLineHeight(nameSize)
		for _, row := range compartment.Rows {
			wrapped := dotWrap(l.rowText(row), width, size, false)
			used := float64(len(wrapped)) * dotLineHeight(size)
			if !room || used > below || dotOverruns(wrapped, width, size, false) {
				room = false
				parts.clipped++
				continue
			}
			below -= used
			fitted.rows = append(fitted.rows, dotGreyed(row, l.sized(base, size, dotEscapeLines(wrapped))))
		}
		if len(fitted.rows) == 0 {
			continue
		}
		left = below
		parts.compartments = append(parts.compartments, fitted)
	}
	return parts
}

// dotGreyed greys a row's markup when the row is the element inside a textual
// compartment that a folded edge or note ends at.
func dotGreyed(row *Node, html string) string {
	if !row.Greyed {
		return html
	}
	return `<font color="gray">` + html + `</font>`
}

// fitHead fits a node's head and, when the node shows one, its keyword line
// into a box together: at each size from the node's down to the floor the head
// is wrapped at the box's width and the keyword set at its size under that,
// and the largest size at which both fit is taken, whole words before broken
// ones. When no size holds them both the keyword is dropped and the head alone
// is fitted as dotFitText fits it. The keyword is returned wrapped, empty when
// dropped or not shown.
func (l labeller) fitHead(node *Node, width, height, base float64) (size float64, head, keyword []string, fits bool) {
	text := l.headLines(node)
	if word := l.keyword(node); word != "" {
		for _, whole := range []bool{true, false} {
			for size = base; size >= dotFitFloor; size-- {
				head, ok := dotWrapAll(text, width, size, true, whole)
				if !ok {
					continue
				}
				keywordSize := l.fittedKeywordSize(size, base)
				keyword := dotWrap(word, width, keywordSize, false)
				if dotOverruns(keyword, width, keywordSize, false) {
					continue
				}
				used := float64(len(head))*dotLineHeight(size) + float64(len(keyword))*dotLineHeight(keywordSize)
				if used <= height {
					return size, head, keyword, true
				}
			}
		}
	}
	size, head, fits = dotFitText(text, true, width, height, base)
	return size, head, nil, fits
}

// fittedKeywordSize is the keyword line's font size under a head shrunk from
// its node's size: shrunk in the same proportion, never below the floor.
func (l labeller) fittedKeywordSize(size, base float64) float64 {
	return math.Max(dotFitFloor, math.Round(size*l.keywordSize()/base))
}

// compartmented reports whether a node's label is set in a compartment table:
// when it has compartments of member rows, or detail lines under its title in
// Cameo's skin.
func (l labeller) compartmented(node *Node) bool {
	return len(l.compartments(node)) > 0 || l.ruledDetails() && len(l.details(node)) > 0
}

func (l labeller) ruledDetails() bool { return l.skin.cameo || l.skin.modern() }

// labelParts is a node's label as HTML-like content, by part: the keyword line
// when the node has one, the bold head, its detail lines, then its
// compartments; clipped counts the compartment rows a stated box had no room
// for.
type labelParts struct {
	accent        string
	head, keyword string
	headFits      bool
	mark          string
	details       []string
	compartments  []labelCompartment
	clipped       int
	// elided sets the ellipsis under the compartments for the rows a Layout hid.
	elided bool
}

// labelCompartment is one compartment of a label: its name over its rows.
type labelCompartment struct {
	name string
	rows []string
}

// keywordText is the keyword line's markup: italic for the Pilot, plain for Cameo.
func (l labeller) keywordText(text string) string {
	if l.skin.cameo {
		return text
	}
	return "<i>" + text + "</i>"
}

// assemble is the HTML-like label of the parts, the keyword above the name as
// the block notation's header stacks them. The Pilot sets the details under
// the title line by line; Cameo sets them in a compartment under a rule.
func (l labeller) assemble(parts labelParts) string {
	title := parts.head
	if parts.keyword != "" && title == "" {
		title = parts.keyword
	} else if parts.keyword != "" {
		title = parts.keyword + "<br/>" + title
	}
	if parts.mark != "" {
		title = l.sized(l.size(), l.keywordSize(), parts.mark) + `<br align="left"/>` + title
	}
	if len(parts.compartments) == 0 && !parts.elided && parts.accent == "" {
		if !l.ruledDetails() {
			return "<" + strings.Join(append([]string{title}, parts.details...), "<br/>") + ">"
		}
		if len(parts.details) == 0 {
			return "<" + title + ">"
		}
		return fmt.Sprintf(`<<table border="0" cellborder="0" cellspacing="0" cellpadding="%d"><tr><td>%s</td></tr><hr/><tr><td align="left">%s</td></tr></table>>`,
			dotCellPadding, title, strings.Join(parts.details, "<br/>"))
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<<table border="0" cellborder="0" cellspacing="0" cellpadding="%d">`, dotCellPadding)
	switch {
	case len(parts.details) == 0:
		fmt.Fprintf(&b, "<tr>%s</tr>", modernTitleCell(title, parts.accent))
	case l.ruledDetails():
		fmt.Fprintf(&b, `<tr>%s</tr><hr/><tr><td align="left">%s</td></tr>`, modernTitleCell(title, parts.accent), strings.Join(parts.details, "<br/>"))
	default:
		fmt.Fprintf(&b, "<tr><td>%s</td></tr>", strings.Join(append([]string{title}, parts.details...), "<br/>"))
	}
	for _, compartment := range parts.compartments {
		fmt.Fprintf(&b, `<hr/><tr><td>%s</td></tr>`, compartment.name)
		if len(compartment.rows) > 0 {
			fmt.Fprintf(&b, `<tr><td align="left">%s</td></tr>`, strings.Join(compartment.rows, "<br/>"))
		}
	}
	if parts.elided {
		fmt.Fprintf(&b, `<tr><td align="left">%s</td></tr>`, ellipsisMark)
	}
	b.WriteString("</table>>")
	return b.String()
}

// dotFitText wraps lines of text into a box at the largest font size, from the
// one given down to the floor, at which they fit with their words whole, else at
// the largest at which they fit with a word broken; when none does, the floor's
// wrapping is cut to the lines the height holds, the last ellipsized, as is any
// line still wider than the box (a lone glyph wrapping cannot narrow). Each
// entry is wrapped separately at the box's width and the wrappings
// concatenated; a whole-word pass fails when any entry must break a word.
func dotFitText(text []string, bold bool, width, height, from float64) (size float64, lines []string, fits bool) {
	for _, whole := range []bool{true, false} {
		for size = from; size >= dotFitFloor; size-- {
			var ok bool
			if lines, ok = dotWrapAll(text, width, size, bold, whole); !ok {
				continue
			}
			if float64(len(lines))*dotLineHeight(size) <= height {
				return size, lines, true
			}
		}
	}
	size = dotFitFloor
	lines, _ = dotWrapAll(text, width, size, bold, false)
	down := max(1, int(height/dotLineHeight(size)))
	cut := len(lines) > down
	if cut {
		lines = lines[:down]
	}
	for i, line := range lines {
		if (cut && i == len(lines)-1) || dotTextWidth(line, size, bold) > width {
			lines[i] = dotEllipsize(line, width, size, bold)
		}
	}
	return size, lines, false
}

// dotWrapAll wraps each entry of a text at a box's width and concatenates the
// wrappings; it fails when a line is still wider than the box or, when words
// are to stay whole, when any entry must break one.
func dotWrapAll(text []string, width, size float64, bold, whole bool) (lines []string, ok bool) {
	for _, entry := range text {
		if whole && dotBreaksAWord(entry, width, size, bold) {
			return nil, false
		}
		lines = append(lines, dotWrap(entry, width, size, bold)...)
	}
	return lines, !dotOverruns(lines, width, size, bold)
}

// dotOverruns reports whether any line is wider than a width at a font size.
func dotOverruns(lines []string, width, size float64, bold bool) bool {
	for _, line := range lines {
		if dotTextWidth(line, size, bold) > width {
			return true
		}
	}
	return false
}

// dotEllipsize cuts a line to the runes that fit across a width with an ellipsis
// after them.
func dotEllipsize(line string, width, size float64, bold bool) string {
	runes := []rune(line)
	for len(runes) > 0 && dotTextWidth(string(runes)+"…", size, bold) > width {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}

// dotBreaksAWord reports whether wrapping text across a width must break a
// word: one wider than the line.
func dotBreaksAWord(text string, width, size float64, bold bool) bool {
	for _, word := range strings.Fields(text) {
		if dotTextWidth(word, size, bold) > width {
			return true
		}
	}
	return false
}

// dotWrap word-wraps text to lines no wider than width at a font size, breaking
// a word wider than that at the rune it overruns. A ":" that would end a line
// instead leads the type name after it onto the next, where the two fit together.
func dotWrap(text string, width, size float64, bold bool) []string {
	fits := func(line, word string) bool { // word fits on line, joined by a space when line is not empty
		if line != "" {
			word = line + " " + word
		}
		return dotTextWidth(word, size, bold) <= width
	}
	var lines []string
	line := ""
	words := strings.Fields(text)
	for i := 0; i < len(words); i++ {
		word := words[i]
		if word == ":" && i+1 < len(words) && !fits(line, ": "+words[i+1]) && fits("", ": "+words[i+1]) {
			word, i = ": "+words[i+1], i+1
		}
		if line != "" && fits(line, word) {
			line += " " + word
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
		runes := []rune(word)
		for !fits("", string(runes)) && len(runes) > 1 {
			cut := len(runes) - 1
			for cut > 1 && !fits("", string(runes[:cut])) {
				cut--
			}
			lines = append(lines, string(runes[:cut]))
			runes = runes[cut:]
		}
		line = string(runes)
	}
	if line != "" || len(lines) == 0 {
		lines = append(lines, line)
	}
	return lines
}

// dotEscapeLines joins lines as HTML-like label text, each escaped.
func dotEscapeLines(lines []string) string {
	escaped := make([]string, len(lines))
	for i, line := range lines {
		escaped[i] = dotEscape(line)
	}
	return strings.Join(escaped, "<br/>")
}

// sized wraps label text in a `<font point-size>` when its size is not the
// base its node is drawn in.
func (l labeller) sized(base, size float64, text string) string {
	if size == base {
		return text
	}
	return fmt.Sprintf(`<font point-size="%s">%s</font>`, formatCoord(size), text)
}

// dotPin pins a node at a pixel point: `pos="x,y!"` and `pin=true`.
func (w *dotWriter) dotPin(centre Point) string {
	return fmt.Sprintf("pos=%s, pin=true", dotQuote(w.dotPoint(centre)+"!"))
}

// dotAnchorAttributes pins a placed cluster's invisible anchor at its centre
// or at its corner when it has no extent (anchorPoint).
func (w *dotWriter) dotAnchorAttributes(node *Node) []string {
	attrs := slices.Clone(dotInvisibleAttributes)
	if box, ok := w.boxes[node.ID]; ok {
		point := w.anchorPoint(node, box)
		w.edgePoints[node.ID] = point
		attrs = append(attrs, w.dotPin(point))
	}
	return attrs
}

func (w *dotWriter) dotLinkAttributes(origin Origin, elementID string) []string {
	url, ok := w.links.URL(origin, elementID)
	if !ok {
		return nil
	}
	site, _ := w.links.Sites(origin)
	tooltip := site.QualifiedName
	if tooltip == "" {
		tooltip = fmt.Sprintf("%s:%d:%d", site.File, site.Line, site.Col)
	}
	return []string{"URL=" + dotQuote(url), "tooltip=" + dotQuote(tooltip)}
}

// dotInvisibleAttributes draw a node as nothing: a cluster's anchor, a canvas corner.
var dotInvisibleAttributes = []string{dotShapePoint, dotStyleInvis, "width=0", "height=0", `label=""`}

// dotClusterAttributes is a cluster's attribute statements: its label (fitted to
// its headroom when its box is stated, at the least one line at the floor, since a
// cluster's label has no outside to go to), a dashed border for an orthogonal
// region, its black border at the skin's thickness (a package's heavier than an
// element's), and its box as `bb` when it has an extent.
func (w *dotWriter) dotClusterAttributes(node *Node) []string {
	label := w.labels.dotLabel(node)
	heading, fitted := w.swimlaneHeading(node)
	switch g := node.Geometry; {
	case fitted:
		label = heading
	case node.ID == w.frameRoot:
		label = w.labels.dotFramedLabel(node)
	case g != nil && g.HasSize && w.placement.placed[node.ID] && !w.fullArrangedLabels:
		height, _ := w.headroom(node)
		label, _ = w.labels.dotFittedLabel(node, g.Width, math.Max(height, dotLineHeight(dotFitFloor)))
	}
	attrs := append([]string{w.skin.styledLabel(label, node.Style)}, w.titles...)
	if w.skin.modern() && (w.swimlaneStyle == nil || fitted || node.Kind != swimlaneKind) {
		attrs = append(attrs, "labeljust=c", dotLabelTop)
	}
	attrs = dotStyled(append(attrs, w.clusterStyle(node)...), node.Style)
	if bb := w.snapshotCluster(dotClusterName(node.ID)); bb != "" {
		attrs = append(attrs, "bb="+dotQuote(bb))
		if lp := w.snapshot.nodes[dotClusterName(node.ID)].LP; lp != "" &&
			(!w.placement.positioned() || w.swimlaneStyle.pilotPosition[node.ID]) {
			attrs = append(attrs, "lp="+dotQuote(lp))
		}
	} else if box, ok := w.boxes[node.ID]; ok && box.low != box.high {
		attrs = append(attrs, "bb="+dotQuote(w.dotBB(box)))
	}
	if g := node.Geometry; g != nil && g.Collapsed {
		attrs = append(attrs, `comment="collapsed"`)
	}
	attrs = append(attrs, w.dotLinkAttributes(node.Origin, node.ElementID)...)
	return attrs
}

// clusterStyle is a cluster's border and fill under the skin: the Pilot's black
// border, dashed for a region; Cameo's rounded, gradient-filled state or action.
func (w *dotWriter) clusterStyle(node *Node) []string {
	if w.skin.modern() {
		attrs := []string{dotColorAttr(w.skin.line), dotPenWidthOne}
		if dashedFrameKind(node.Kind) {
			if w.swimlaneStyle != nil {
				attrs = append(attrs, "bgcolor=transparent")
			}
			return append(attrs, dotStyleDashed)
		}
		if w.skin.editorial() {
			return attrs
		}
		return append(attrs, dotStyleFilled, dotFillWhite)
	}
	if !w.skin.cameo {
		attrs := []string{}
		if dashedFrameKind(node.Kind) {
			attrs = append(attrs, dotStyleDashed)
		}
		return append(attrs, "color=black", "penwidth="+dotClusterPenwidth(node))
	}
	if dashedFrameKind(node.Kind) {
		return []string{`style="rounded,dashed"`, dotColorAttr(cameoLineColor), dotPenWidthOne}
	}
	fill, pen := cameoFill(node.Kind)
	style := dotStyleFilled
	if cameoRounded(node.Kind) {
		style = `style="rounded,filled"`
	}
	return []string{style, dotFillAttr(fill), "gradientangle=0", dotColorAttr(pen), dotPenWidthOne}
}

// dotClusterPenwidth is a cluster's border thickness: the skin's package
// thickness for a package, its element thickness for every other cluster,
// regions included.
func dotClusterPenwidth(node *Node) string {
	if slices.Contains(strings.Fields(node.Kind), "package") {
		return "1.5"
	}
	return "0.5"
}

// dotClusterMargin is the space Graphviz keeps between a cluster's border and
// its members, in points.
const dotClusterMargin = 8

// clusterBox is a Layout-positioned cluster's box: the stated one, or its
// corner grown round its placed members (the corner alone with none).
func (w *dotWriter) clusterBox(node *Node) nodeBox {
	g := node.Geometry
	corner := Point{X: g.X, Y: g.Y}
	if g.HasSize {
		return nodeBox{low: corner, high: Point{X: g.X + g.Width, Y: g.Y + g.Height}, stated: true}
	}
	box := nodeBox{low: corner, high: corner}
	if members := w.membersBox(node); members != nil {
		box = box.union(*members)
		// The title is written from the stated corner, which stays put: the box grows away from it.
		if width, _ := w.titleExtent(node); box.high.X-box.low.X < width {
			box.high.X = box.low.X + width
		}
	}
	return box
}

// titleExtent is the room a cluster's title takes at the top of its box, in points: the extent
// of the label it is drawn with (dotClusterAttributes), which Graphviz writes inside the border.
func (w *dotWriter) titleExtent(node *Node) (width, height float64) {
	if node.ID == w.frameRoot {
		width, height = w.labels.dotFramedExtent(node)
	} else {
		width, height = w.labels.dotLabelExtent(node)
		if w.labels.labelAccent(node) != "" {
			width += dotCompartmentPadding + dotTitleAccentBorder
			height += dotCompartmentPadding + dotTitleAccentBorder
		}
	}
	return math.Ceil(width), math.Ceil(height)
}

// spreadAlongSide reports whether the node is a port member spread along its cluster's side.
func (w *dotWriter) spreadAlongSide(id string) bool {
	_, ok := w.spread[id]
	return ok
}

// titledBox is the box of a cluster nothing places but its members: the box round them, with its title's
// height above them as far as no node outside the cluster is drawn there, widened evenly to its title's width.
func (w *dotWriter) titledBox(node *Node) *nodeBox {
	box := w.membersBox(node)
	if box == nil {
		return nil
	}
	_, height := w.titleExtent(node)
	top := box.low.Y - height
	for id, other := range w.boxes {
		drawn := w.nodes.nodes[id]
		if drawn == nil || len(drawn.Children) > 0 && !w.tree || w.nodes.within(node.ID, id) ||
			other.high.X <= box.low.X || other.low.X >= box.high.X {
			continue
		}
		if other.low.Y < box.low.Y && other.high.Y > top {
			top = min(other.high.Y, box.low.Y)
		}
	}
	box.low.Y = top
	if width, _ := w.titleExtent(node); box.high.X-box.low.X < width {
		centre := box.centre().X
		box.low.X, box.high.X = centre-width/2, centre+width/2
	}
	return box
}

// membersBox is the box a margin round a cluster's placed members, a member spread along a side on
// the border; nil while no member has a box with an extent.
func (w *dotWriter) membersBox(node *Node) *nodeBox {
	var box *nodeBox
	for _, child := range node.Children {
		member, ok := w.boxes[child.ID]
		if !ok || !w.placement.extent[child.ID] {
			continue
		}
		grown := nodeBox{low: Point{X: member.low.X - dotClusterMargin, Y: member.low.Y - dotClusterMargin},
			high: Point{X: member.high.X + dotClusterMargin, Y: member.high.Y + dotClusterMargin}}
		if side, ok := w.spread[child.ID]; ok {
			switch side {
			case leftSide:
				grown.low.X = member.low.X
			case rightSide:
				grown.high.X = member.high.X
			case topSide:
				grown.low.Y = member.low.Y
			case bottomSide:
				grown.high.Y = member.high.Y
			}
		}
		if box == nil {
			box = &grown
			continue
		}
		*box = box.union(grown)
	}
	return box
}

// union is the smallest box holding both b and other.
func (b nodeBox) union(other nodeBox) nodeBox {
	return nodeBox{low: Point{X: math.Min(b.low.X, other.low.X), Y: math.Min(b.low.Y, other.low.Y)},
		high: Point{X: math.Max(b.high.X, other.high.X), Y: math.Max(b.high.Y, other.high.Y)}}
}

// dotEdgeAttributes writes an edge's labels, line style and explicit route.
func (w *dotWriter) dotEdgeAttributes(edge Edge, index int, paired map[[2]string]bool) []string {
	var attrs []string
	from, label, to := w.edgeTexts(edge)
	if label != "" {
		value := dotQuote(label)
		if edge.Kind == EdgeTransition && paired[[2]string{edge.To, edge.From}] {
			value = fmt.Sprintf(`<<table border="0" cellborder="0" cellspacing="0" cellpadding="%d"><tr><td>%s</td></tr></table>>`,
				labelGap, dotEscape(label))
		}
		attrs = append(attrs, dotLabelAttribute(value))
	}
	if from != "" {
		attrs = append(attrs, "taillabel="+dotQuote(from))
	}
	if to != "" {
		attrs = append(attrs, "headlabel="+dotQuote(to))
	}
	switch edge.Kind {
	case EdgeConnection:
		attrs = append(attrs, dotArrowheadNone)
		if !w.skin.cameo {
			attrs = append(attrs, dotPenWidthAttr(pilotConnectionStroke))
		}
	case EdgeTransition:
		attrs = append(attrs, dotArrowheadVee)
	case EdgeSuccession:
		attrs = append(attrs, dotStyleDashed, dotArrowheadVee)
	case EdgeBinding:
		attrs = append(attrs, dotArrowheadNone)
	case EdgeSpecialization, EdgeSubsetting:
		attrs = append(attrs, "arrowhead=empty")
	case EdgeRedefinition:
		// The figure's bar crosses the line at the triangle's base, where onormaltee sets its tee.
		attrs = append(attrs, "arrowhead=onormaltee")
	case EdgeTyping:
		// No arrowhead sets a dot beside the line, so the class marks the edge for DrawDOTGlyphs to dot.
		attrs = append(attrs, "arrowhead=empty", "class="+dotDefinitionClass)
	case EdgeComposition:
		if caseNotation(w.kind) {
			attrs = append(attrs, arrowTailDiamond, dotDirBack)
		} else {
			attrs = append(attrs, dotDirBack, arrowTailDiamond)
		}
	case EdgeReference:
		attrs = append(attrs, dotDirBack, "arrowtail=odiamond")
	case EdgeContainment:
		// Graphviz has no circle-plus: a `+` tail label is set on the hollow circle, and the class has DrawDOTGlyphs draw the plus in it.
		attrs = append(attrs, dotDirBack, "arrowtail=odot", `taillabel="+"`, "labeldistance=0.4", "labelangle=0", dotClass(dotOwnedMembershipClass))
	case EdgeImport, EdgeDerive, EdgeRefine, EdgeDependency:
		attrs = append(attrs, dotArrowheadVee, dotStyleDashed)
	case EdgeSatisfy, EdgeVerify, EdgeAllocate, EdgeInclude, EdgePerform, EdgeExhibit:
		attrs = append(attrs, dotArrowheadVee)
	case EdgeAssociation:
		attrs = append(attrs, dirNone)
	case EdgeAnchor:
		attrs = append(attrs, dirNone, dotStyleDashed)
	case EdgeSuccessionFlow:
		attrs = append(attrs, dotStyleDashed)
	case EdgeRequire, EdgeAssume, EdgeAssert, EdgeFrame, EdgeEvent, EdgeMessage:
		attrs = append(attrs, dotArrowheadVee)
	case EdgePortion:
		// Graphviz has no three-quarter circle: a filled circle stands at the occurrence end for DrawDOTGlyphs to open.
		attrs = append(attrs, dotDirBack, "arrowtail=dot", dotClass(dotPortionClass))
	case EdgeReferenceSubsetting:
		// The hollow triangle, with one dot behind its base that DrawDOTGlyphs makes the notation's four.
		attrs = append(attrs, "arrowhead=onormaldot", dotClass(dotReferenceSubsettingClass))
	case EdgeUnownedMembership:
		attrs = append(attrs, dotDirBack, "arrowtail=odot")
	case EdgeExpose:
		attrs = append(attrs, dotArrowheadVee, dotStyleDashed)
	case EdgeDependencyClient:
		attrs = append(attrs, dirNone, dotStyleDashed)
	}
	palette := w.labels.dotPalette
	if w.swimlaneStyle != nil {
		palette = w.swimlaneStyle.palette
	}
	if accent := semanticAccent(palette, semanticEdgeFamily(edge.Kind)); accent != "" {
		attrs = append(attrs, dotColorAttr(modernInk(accent)))
	}
	attrs = dotStyled(attrs, edge.Style)
	if len(edge.Route) > 1 {
		route := w.pinnedRoute(edge)
		attrs = append(attrs, "pos="+dotQuote(w.dotSpline(route, dotArrowtailed(attrs), dotArrowheaded(attrs))))
		at, prepared := w.orthoLabels[index]
		position := func(text string, end labelEnd) string {
			if prepared {
				return dotQuote(w.dotPoint(at[end]))
			}
			return dotQuote(w.dotPoint(w.placeLabel(route, text, w.edgePts(edge), end)))
		}
		if label != "" {
			attrs = append(attrs, "lp="+position(label, labelMid))
		}
		if from != "" {
			attrs = append(attrs, "tail_lp="+position(from, labelFrom))
		}
		if to != "" {
			attrs = append(attrs, "head_lp="+position(to, labelTo))
		}
	}
	attrs = append(attrs, w.dotLinkAttributes(edge.Origin, edge.ElementID)...)
	return attrs
}

func (w *dotWriter) reciprocalTransitions(edges []Edge) map[[2]string]bool {
	if w.placement.positioned() || w.lines == LinesOrtho {
		return nil
	}
	pairs := map[[2]string]bool{}
	for _, edge := range edges {
		if _, label, _ := w.edgeTexts(edge); label != "" && edge.Kind == EdgeTransition && edge.From != edge.To {
			pairs[[2]string{edge.From, edge.To}] = true
		}
	}
	return pairs
}

// dotArrowheaded reports whether an edge with these attributes draws a head at
// its end: one drawn forward or both ways whose head is not taken off.
func dotArrowheaded(attrs []string) bool {
	if slices.Contains(attrs, dotDirBack) || slices.Contains(attrs, dirNone) {
		return false
	}
	return !slices.Contains(attrs, "arrowhead=none")
}

// dotArrowtailed reports whether an edge with these attributes draws a tail
// arrow at its start: one drawn backward or both ways whose tail is not taken off.
func dotArrowtailed(attrs []string) bool {
	if !slices.Contains(attrs, dotDirBack) && !slices.Contains(attrs, "dir=both") {
		return false
	}
	return !slices.Contains(attrs, "arrowtail=none")
}

// dotArrowLength is the length, in points, of Graphviz's default arrowhead.
const dotArrowLength = 10

// dotSpline is a polyline of waypoints as Graphviz's cubic B-spline: each
// segment's ends are its own control points, so the curve is the polyline. An
// arrow at either end keeps the waypoint it points at, `s,x,y` for a tail and
// `e,x,y` for a head, the curve stopping an arrow's length short of it, which
// is what Graphviz draws the arrow between.
func (w *dotWriter) dotSpline(route []Point, arrowtailed, arrowheaded bool) string {
	var points []string
	if arrowtailed {
		tip := route[0]
		route = append([]Point{dotArrowBase(reversed(route))}, route[1:]...)
		points = append(points, "s,"+w.dotPoint(tip))
	}
	if arrowheaded {
		tip := route[len(route)-1]
		route = append(slices.Clone(route[:len(route)-1]), dotArrowBase(route))
		points = append(points, "e,"+w.dotPoint(tip))
	}
	points = append(points, w.dotPoint(route[0]))
	for i := 1; i < len(route); i++ {
		from, to := w.dotPoint(route[i-1]), w.dotPoint(route[i])
		points = append(points, from, to, to)
	}
	return strings.Join(points, " ")
}

// reversed is route from its last waypoint to its first.
func reversed(route []Point) []Point {
	out := slices.Clone(route)
	slices.Reverse(out)
	return out
}

// dotArrowBase is where a route's curve stops for the arrow at its end: an
// arrow's length back from the last waypoint along the last segment, at the
// segment's midpoint at most so a short segment keeps its direction.
func dotArrowBase(route []Point) Point {
	n := len(route)
	from, tip := route[n-2], route[n-1]
	d := math.Hypot(tip.X-from.X, tip.Y-from.Y)
	if d == 0 {
		return tip
	}
	back := math.Min(dotArrowLength, d/2)
	x, y := tip.X-(tip.X-from.X)/d*back, tip.Y-(tip.Y-from.Y)/d*back
	switch {
	case from.X == tip.X:
		return Point{X: tip.X, Y: y}
	case from.Y == tip.Y:
		return Point{X: x, Y: tip.Y}
	default:
		return Point{X: halfPixel(x), Y: halfPixel(y)}
	}
}

// placeLabel is where a routed edge's text, drawn at pts points, is centred,
// at the end it names, clear of its route and every other, the drawn boxes and
// notes, the canvas's edge and the labels placed before it (labelPlacer); the
// drawing's labels are placed in the order its edges are written.
func (w *dotWriter) placeLabel(route []Point, text string, pts float64, end labelEnd) Point {
	if w.placer == nil {
		w.initLabelPlacer(w.edges)
	}
	return w.placer.place(route, text, pts, end)
}

func (w *dotWriter) initLabelPlacer(edges []Edge) {
	w.placer = &labelPlacer{
		extent: func(text string, pts float64) (width, height float64) { return dotTextExtent([]string{text}, pts) },
		cover:  w.labelCover,
	}
	for _, edge := range edges {
		if len(edge.Route) < 2 {
			continue
		}
		route := w.pinnedRoute(edge)
		stroke := w.edgeStroke(edge)
		for i := 1; i < len(route); i++ {
			w.segments = append(w.segments, [2]Point{route[i-1], route[i]})
			w.segmentStrokes = append(w.segmentStrokes, stroke)
		}
	}
}

const pilotConnectionStroke = 3

func (w *dotWriter) edgeStroke(edge Edge) float64 {
	if edge.Style != nil && edge.Style.LineWidth > 0 {
		return edge.Style.LineWidth
	}
	if edge.Kind == EdgeConnection && !w.skin.cameo {
		return pilotConnectionStroke
	}
	return 1
}

// edgePts is the size an edge's texts are drawn in: its Style's font size, else
// the skin's; Graphviz's labelfontsize defaults to it and nothing sets another.
func (w *dotWriter) edgePts(edge Edge) float64 {
	if edge.Style != nil && edge.Style.FontSize > 0 {
		return edge.Style.FontSize
	}
	if w.swimlaneStyle != nil {
		return skinOf(StylePilot).edgePts
	}
	return w.skin.edgePts
}

// labelCover is how much of a label's box lies on a node's box, a note or off
// the canvas, as an area in whole square pixels, and how much of the routed
// edges' lines run through it, as a length in whole pixels.
func (w *dotWriter) labelCover(label nodeBox) (area, lines float64) {
	return w.labelCoverIn(label, w.canvasLabelBounds())
}

func (w *dotWriter) canvasLabelBounds() nodeBox {
	if w.canvas != nil && w.canvas.Width > 0 && w.canvas.Height > 0 {
		return nodeBox{high: Point{X: w.canvas.Width, Y: w.canvas.Height}}
	}
	return nodeBox{}
}

func (w *dotWriter) labelCoverIn(label, region nodeBox) (area, lines float64) {
	return w.labelCoverage(label, region, w.orthoLabels != nil)
}

func (w *dotWriter) labelCoverage(label, region nodeBox, strict bool) (area, lines float64) {
	width, height := label.high.X-label.low.X, label.high.Y-label.low.Y
	for i, segment := range w.segments {
		box := label
		if strict {
			stroke := w.segmentStrokes[i]
			box = labelBox(label.centre(), width+stroke, height+stroke)
		}
		crossing := box.crossing(segment[0], segment[1])
		lines += crossing
		if strict && crossing > 0 {
			lines += labelGap
		}
	}
	cover := 0.0
	for id, box := range w.boxes {
		if !w.clusters[id] {
			cover += label.overlap(box)
		}
	}
	if strict {
		if w.placer.bounds != (nodeBox{}) {
			cover += width*height - label.overlap(w.placer.bounds)
		}
		for _, pin := range w.pins {
			cover += label.overlap(pin)
		}
	}
	for _, box := range w.noteBoxes {
		cover += label.overlap(box)
	}
	for _, box := range w.pinLabelBoxes {
		cover += label.overlap(box)
	}
	if region != (nodeBox{}) {
		cover += width*height - label.overlap(region)
	}
	if strict {
		const roundingNoise = 1e-8
		return max(0, cover-roundingNoise), max(0, lines-roundingNoise)
	}
	return math.Round(cover), math.Round(lines)
}

// crossing is the length of the segment from p to q that lies in the box.
func (b nodeBox) crossing(p, q Point) float64 {
	dx, dy := q.X-p.X, q.Y-p.Y
	enter, leave := 0.0, 1.0
	for _, side := range [][2]float64{{-dx, p.X - b.low.X}, {dx, b.high.X - p.X}, {-dy, p.Y - b.low.Y}, {dy, b.high.Y - p.Y}} {
		d, room := side[0], side[1]
		if d == 0 {
			if room < 0 {
				return 0
			}
			continue
		}
		if t := room / d; d < 0 {
			enter = math.Max(enter, t)
		} else {
			leave = math.Min(leave, t)
		}
	}
	if enter >= leave {
		return 0
	}
	return (leave - enter) * math.Hypot(dx, dy)
}

// overlap is the area the two boxes share.
func (b nodeBox) overlap(o nodeBox) float64 {
	w := math.Min(b.high.X, o.high.X) - math.Max(b.low.X, o.low.X)
	h := math.Min(b.high.Y, o.high.Y) - math.Max(b.low.Y, o.low.Y)
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h
}

// edgeTexts are the texts an edge is drawn with: the names of its ends, set at
// them, about its own label. An action's flow at a pin is labelled by its own
// name alone, the drawn pins naming what it carries, where an
// interconnection's connector at a port keeps its label, the port naming only
// where it attaches; under Cameo's look a transition reads
// `trigger [guard] / effect` with the `accept` keyword off and every name bare,
// as Cameo writes it.
func (w *dotWriter) edgeTexts(edge Edge) (from, label, to string) {
	label = edge.Label
	if w.action && (edge.FromPort != "" || edge.ToPort != "") {
		label = pinnedEdgeLabel(edge)
		if label == "" && edge.Kind == EdgeBinding {
			label = bindingKeyword
		}
	}
	if !w.skin.cameo {
		return edge.FromLabel, label, edge.ToLabel
	}
	label = bareNames(label)
	if edge.Kind == EdgeTransition {
		label = strings.TrimPrefix(label, "accept ")
	}
	return DisplayText(bareNames(edge.FromLabel)), DisplayText(label), DisplayText(bareNames(edge.ToLabel))
}

// halfPixel rounds a coordinate to the nearest half pixel.
func halfPixel(v float64) float64 { return math.Round(v*2) / 2 }

// containmentAttributes is a tree's containment edge, Mermaid's `---`; Cameo
// draws it as UML composition, a filled diamond at the owner.
func (s dotSkin) containmentAttributes() []string {
	if s.cameo {
		return []string{dotArrowheadNone, dotDirBack, arrowTailDiamond}
	}
	return []string{dotArrowheadNone}
}

// dotNoteID is the node ID of the i-th note of a rendering.
func dotNoteID(i int) string { return fmt.Sprintf("note:%d", i) }

// dotPictureID is the node ID of the i-th picture of a rendering.
func dotPictureID(i int) string { return fmt.Sprintf("picture:%d", i) }

// pictureBox is the box a picture fills, from its corner and size.
func pictureBox(p Picture) nodeBox {
	return nodeBox{low: Point{X: p.X, Y: p.Y}, high: Point{X: p.X + p.Width, Y: p.Y + p.Height}, stated: true}
}

// writePictures writes the pictures under (above false) or over the nodes as image
// nodes; Graphviz paints nodes in written order, each edge right after its tail.
func (w *dotWriter) writePictures(depth int, above bool) {
	for i, p := range w.pictures {
		if p.Above != above {
			continue
		}
		if w.pictureRefusals[i] != nil {
			continue
		}
		attrs := []string{"shape=none", `style=""`, `label=""`, "image=" + dotQuote(p.Path()), "imagescale=both", dotFixedSize,
			dotWidthAttr(p.Width), dotHeightAttr(p.Height), w.dotPin(pictureBox(p).centre())}
		if p.Alt != "" {
			attrs = append(attrs, "tooltip="+dotQuote(p.Alt))
		}
		w.writeDOTNode(dotPictureID(i), strings.Repeat("  ", depth), attrs)
	}
}

// placeNotes boxes every note in a positioned drawing, at its corner in its
// stated size or one fitted to its text; an unpositioned drawing lays notes out.
func (w *dotWriter) placeNotes(notes []Note) {
	if !w.placement.positioned() {
		return
	}
	w.noteBoxes = make([]nodeBox, len(notes))
	for i, note := range notes {
		width, height := note.Width, note.Height
		if !note.HasSize {
			width, height = w.labels.dotTextBox(w.noteLines(note))
		}
		w.noteBoxes[i] = nodeBox{low: Point{X: note.X, Y: note.Y}, high: Point{X: note.X + width, Y: note.Y + height}, stated: note.HasSize}
	}
}

// shareNotes draws one note for the notes of one Origin, as one Note annotation
// `about` several elements comes out: each keeps its anchor and shares the
// first's node. Notes stated separately stay separate, alike or not.
func (w *dotWriter) shareNotes() {
	w.noteShown = make([]int, len(w.notes))
	first := map[Origin]int{}
	for i, note := range w.notes {
		w.noteShown[i] = i
		if !note.Origin.Located() {
			continue
		}
		if j, seen := first[note.Origin]; seen {
			w.noteShown[i] = j
		} else {
			first[note.Origin] = i
		}
	}
}

// noteShared reports whether note i is drawn as an earlier note's node.
func (w *dotWriter) noteShared(i int) bool { return w.noteShown[i] != i }

// cameoCommentKeyword heads a note in the Cameo look.
const cameoCommentKeyword = "«comment»"

// noteLines is a note's label text by line: Cameo heads it with «comment».
func (w *dotWriter) noteLines(note Note) []string {
	lines := strings.Split(note.Text, "\n")
	if w.skin.cameo {
		return append([]string{cameoCommentKeyword}, lines...)
	}
	return lines
}

// noteLayers is the notes split at the z-order Graphviz paints in file order:
// a note whose stated box encloses a drawn node's is written before the nodes,
// behind them as a Cameo text box drawn as a group frame goes — an enclosing
// frame ahead of the frames inside it; every other note is written after them,
// on top, as a note inside a node's box stays.
func (w *dotWriter) noteLayers() (under, over []int) {
	for i := range w.notes {
		if w.noteShared(i) {
			continue
		}
		if w.noteEnclosesNode(i) {
			under = w.layerUnder(under, i)
			continue
		}
		over = append(over, i)
	}
	return under, over
}

// layerUnder places note i before the first note whose box it encloses, so an
// outer frame is painted before, and under, the frames inside it.
func (w *dotWriter) layerUnder(under []int, i int) []int {
	for at, j := range under {
		if w.noteBoxes[i].encloses(w.noteBoxes[j]) {
			return append(under[:at], append([]int{i}, under[at:]...)...)
		}
	}
	return append(under, i)
}

// noteEnclosesNode reports whether the i-th note's stated box holds the box of
// a node the drawing declares.
func (w *dotWriter) noteEnclosesNode(i int) bool {
	if i >= len(w.noteBoxes) || !w.noteBoxes[i].stated {
		return false
	}
	box := w.noteBoxes[i]
	for id, inner := range w.boxes {
		if w.draws(id) && box.encloses(inner) {
			return true
		}
	}
	return false
}

// writeNotes writes each indexed note as a `shape=note` node, white under
// either skin, pinned in its box when the drawing is positioned; top captions
// the note at the top of its box, for a note written under nodes it frames.
func (w *dotWriter) writeNotes(indices []int, depth int, top bool) {
	indent := strings.Repeat("  ", depth)
	for _, i := range indices {
		note := w.notes[i]
		id := dotNoteID(i)
		attrs := []string{shapeNote}
		if w.skin.cameo {
			attrs = append(attrs, dotFillAttr(cameoNoteFill), dotColorAttr(cameoLineColor))
		}
		var box *nodeBox
		if w.noteBoxes != nil {
			box = &w.noteBoxes[i]
		}
		attrs = append(attrs, w.dotNoteLabel(note, box)...)
		if top {
			attrs = append(attrs, dotLabelTop)
		}
		if box != nil {
			centre := box.centre()
			w.edgePoints[id] = centre
			attrs = append(attrs, w.dotPin(centre), dotWidthAttr(box.high.X-box.low.X), dotHeightAttr(box.high.Y-box.low.Y))
			if box.stated {
				attrs = append(attrs, dotFixedSize)
			}
		}
		w.writeDOTNode(id, indent, attrs)
	}
}

// dotNoteLabel is a note's label attributes: its text at the label size, or fitted
// to a stated box as a node's label is — a Cameo header only when it fits across
// and a body line still fits below it — set outside as `xlabel` when the box holds
// no line.
func (w *dotWriter) dotNoteLabel(note Note, box *nodeBox) []string {
	lines := strings.Split(note.Text, "\n")
	header := ""
	if w.skin.cameo {
		header = fmt.Sprintf(`<font point-size="%d">%s</font><br/>`, cameoSmallPts, cameoCommentKeyword)
	}
	if box == nil || !box.stated {
		if w.skin.cameo {
			return []string{dotLabelAttribute("<" + header + dotEscapeLines(lines) + ">")}
		}
		return []string{dotLabelAttribute(dotQuote(note.Text))}
	}
	width, height := box.high.X-box.low.X, box.high.Y-box.low.Y
	if !dotHoldsALine(width, height) {
		return []string{`label=""`, dotXLabelAttr(note.Text)}
	}
	if w.skin.cameo {
		body := height - dotLineHeight(cameoSmallPts)
		if body >= dotLineHeight(dotFitFloor) && dotTextWidth(cameoCommentKeyword, cameoSmallPts, false) <= width {
			height = body
		} else {
			header = ""
		}
	}
	size, fitted, _ := dotFitText(lines, false, width, height, w.labels.size())
	return []string{dotMarginZero, dotLabelAttribute("<" + header + w.labels.sized(w.labels.size(), size, dotEscapeLines(fitted)) + ">")}
}

// writeAnchors writes each anchored note's anchor: a dashed line with no
// arrowhead, clipped at the anchor's cluster when that is one. A note on an
// edge anchors to a sizeless point on the edge's route; on an unrouted edge, to
// the edge's tail end, the nearest Graphviz can draw.
func (w *dotWriter) writeAnchors(notes []Note, edges []Edge) {
	attrs := []string{dotStyleDashed, dotArrowheadNone}
	for i, note := range notes {
		id := dotNoteID(w.noteShown[i])
		switch {
		case note.Anchor != "":
			if w.draws(note.Anchor) {
				w.writeEdge(Edge{From: id, To: note.Anchor}, attrs)
			}
		case note.EdgeFrom != "":
			if !w.draws(note.EdgeFrom) || !w.draws(note.EdgeTo) {
				continue
			}
			route := edgeRoute(edges, note.EdgeFrom, note.EdgeTo)
			if len(route) < 2 || !w.placement.positioned() {
				w.writeEdge(Edge{From: id, To: note.EdgeFrom}, attrs)
				continue
			}
			point := dotNoteID(i) + ":on"
			w.writeDOTNode(point, "  ", []string{dotShapePoint, "width=0", "height=0", dotStyleInvis, w.dotPin(routeMidpoint(route))})
			w.writeEdge(Edge{From: id, To: point}, attrs)
		}
	}
}

// edgeRoute is the stated route of the first edge from one node to another,
// nil when none is routed.
func edgeRoute(edges []Edge, from, to string) []Point {
	for _, edge := range edges {
		if edge.From == from && edge.To == to && len(edge.Route) >= 2 {
			return edge.Route
		}
	}
	return nil
}

// longestSegment is the ends of a route's longest segment.
func longestSegment(route []Point) (from, to Point) {
	best, length := 1, -1.0
	for i := 1; i < len(route); i++ {
		if d := math.Hypot(route[i].X-route[i-1].X, route[i].Y-route[i-1].Y); d > length {
			best, length = i, d
		}
	}
	return route[best-1], route[best]
}

// routeMidpoint is the middle of a route's longest segment.
func routeMidpoint(route []Point) Point {
	from, to := longestSegment(route)
	return Point{X: (from.X + to.X) / 2, Y: (from.Y + to.Y) / 2}
}

// dotKeywordPointSize is the font size of the guillemet keyword line, under the
// 14pt Graphviz draws the rest of a label in.
const dotKeywordPointSize = 10

// dotLabel is a node's label attribute, an HTML-like label for nodes and clusters
// alike: the keyword line smaller and in italics, the head in bold under it, then
// the notes, one line each. A state's name is bold too, where the Pilot's is plain:
// the label's extent estimate (dotLabelExtent) and the other forms are kept to.
func (l labeller) dotLabel(node *Node) string {
	if bodySectionKind(node.Kind) {
		return dotLabelAttribute("<" + l.sized(l.sizeOf(node), l.keywordSize(), dotEscape(l.head(node))) + ">")
	}
	var parts labelParts
	parts.accent = l.labelAccent(node)
	if head := l.head(node); head != "" {
		parts.head = "<b>" + dotEscape(head) + "</b>"
	}
	parts.mark = l.mark(node)
	if keyword := l.keyword(node); keyword != "" {
		parts.keyword = l.sized(l.sizeOf(node), l.keywordSize(), l.keywordText(dotEscape(keyword)))
	}
	for _, line := range l.parallel(node) {
		parts.head += "<br/>" + l.sized(l.sizeOf(node), l.keywordSize(), l.keywordText(dotEscape(line)))
	}
	for _, line := range l.details(node) {
		parts.details = append(parts.details, dotEscape(line))
	}
	base := l.sizeOf(node)
	for _, compartment := range l.compartments(node) {
		fitted := labelCompartment{name: l.sized(base, l.keywordSize(), dotEscape(compartment.Name))}
		for _, row := range compartment.Rows {
			fitted.rows = append(fitted.rows, dotGreyed(row, dotEscape(l.rowText(row))))
		}
		parts.compartments = append(parts.compartments, fitted)
	}
	parts.elided = l.elided(node)
	return dotLabelAttribute(l.assemble(parts))
}

// dotAnnotationLabel is an annotation node's label: the keyword line at its
// size, the name in bold when there is one, and the remaining lines plain.
func (l labeller) dotAnnotationLabel(node *Node) string {
	var lines []string
	if keyword := l.keyword(node); keyword != "" {
		lines = append(lines, l.sized(l.sizeOf(node), l.keywordSize(), l.keywordText(dotEscape(keyword))))
	}
	head := dotEscape(l.head(node))
	if shown(node) != "" {
		head = "<b>" + head + "</b>"
	}
	lines = append(lines, head)
	for _, line := range l.details(node) {
		lines = append(lines, dotEscape(line))
	}
	return dotLabelAttribute("<" + strings.Join(lines, "<br/>") + ">")
}

// dotFramedLabel is the cluster label of the root a Cameo frame's header names:
// the header shows its kind and name, so the cluster keeps only its type and
// detail lines, and is unlabelled when it has none.
func (l labeller) dotFramedLabel(node *Node) string {
	var lines []string
	if node.Type != "" {
		lines = append(lines, dotEscape(l.typeText(node)))
	}
	for _, line := range l.details(node) {
		lines = append(lines, dotEscape(line))
	}
	if len(lines) == 0 {
		return `label=""`
	}
	return dotLabelAttribute("<" + strings.Join(lines, "<br/>") + ">")
}

// dotFramedExtent is the text extent in points of the label dotFramedLabel writes.
func (l labeller) dotFramedExtent(node *Node) (width, height float64) {
	var lines []string
	if node.Type != "" {
		lines = append(lines, l.typeText(node))
	}
	return dotTextExtent(append(lines, l.details(node)...), l.sizeOf(node))
}

// dotLabelAttribute is the `label=` attribute holding a quoted or HTML-like label.
func dotLabelAttribute(label string) string {
	return dotLabelPrefix + label
}

// dotEscape writes text as HTML-like label content: `&`, `<`, `>`, `"` and `'`
// become entities so no name reads as markup, and a newline becomes `<br/>`.
func dotEscape(text string) string {
	return strings.ReplaceAll(html.EscapeString(text), "\n", "<br/>")
}

// dotQuote writes text as a double-quoted DOT string; every ID and label goes
// through it, so none is written bare. A newline becomes a `\n` line break.
func dotQuote(text string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return `"` + replacer.Replace(text) + `"`
}
