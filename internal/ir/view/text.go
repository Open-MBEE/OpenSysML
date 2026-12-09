package view

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Text is the human-readable form of a rendering, written to no particular
// width. It is plain text without markup, so it reads the same on any terminal
// (the «keyword» marks, the `…` of elided rows and the `×` of a size are its
// only characters beyond ASCII); a positioned node ends in `at (x, y)` and,
// when sized, `size W×H`.
func (r *Rendering) Text() string { return r.TextWidth(WidthUnbounded) }

// TextWidth is the human-readable form of a rendering: a header saying what was
// rendered and how, the nodes as an indented tree, the edges beneath it, and
// what the rendering could not represent. It is what the REPL prints. A table's
// tabular columns are written to fit width, wrapping their cells; WidthUnbounded
// writes each column as wide as its widest cell.
func (r *Rendering) TextWidth(width int) string { return r.textWith(Options{Width: width}) }

// TextLines is a range of the text form's lines, counted from zero, End excluded.
type TextLines struct {
	Start, End int
}

// ErrNoRendering is returned for a nil rendering.
var ErrNoRendering = errors.New("no rendering")

// TextTree is the text form written to options, with the lines its node tree takes;
// the range is empty when it writes none (a table, an empty rendering, a timeline).
func (r *Rendering) TextTree(options Options) (string, TextLines, error) {
	if r == nil {
		return "", TextLines{}, ErrNoRendering
	}
	if err := options.check(); err != nil {
		return "", TextLines{}, err
	}
	text, tree := r.textAndTree(options)
	return text, tree, nil
}

// textWith is the text form written to options' width, listing under each part
// of an interconnection or mixed rendering the ports options' Ports display
// draws.
func (r *Rendering) textWith(options Options) string {
	text, _ := r.textAndTree(options)
	return text
}

// textAndTree is textWith with the lines its node tree takes, which a
// statement row's multi-line literal spans more than one of.
func (r *Rendering) textAndTree(options Options) (string, TextLines) {
	r = r.sharingRoles(options.Roles).showing(options.Show)
	if options.Compartments.automatic() {
		r = foldCompartments(r, options.Compartments)
	}
	width := options.Width
	pictureNotices := refusedPictureNotices(r.Pictures, r.pictureRefusals())
	var b strings.Builder
	if r.Run {
		fmt.Fprintf(&b, "run - %s rendering", r.Kind)
	} else if r.View == "" {
		fmt.Fprintf(&b, "%s rendering", r.Kind)
	} else {
		fmt.Fprintf(&b, "%s - %s rendering", r.View, r.Kind)
	}
	if r.Stated != "" {
		fmt.Fprintf(&b, " (%s)", r.Stated)
	} else if !r.Run {
		b.WriteString(" (the view states no rendering; a tree is the default)")
	}
	b.WriteString("\n")
	if r.Run && r.Kind == KindTimeline {
		b.WriteString("\n")
		writeRunTimelineText(&b, r)
		writeNotices(&b, r.notices())
		return b.String(), TextLines{}
	}
	writeHeaderText(&b, r.Header)
	if r.Empty() {
		b.WriteString("\n" + r.EmptyReason() + "\n")
		writeNotices(&b, slices.Concat(r.notices(), pictureNotices))
		return b.String(), TextLines{}
	}
	b.WriteString("\n")
	if r.Kind.Tabular() {
		writeTableText(&b, r.Columns, r.Rows, width)
		writeNotices(&b, slices.Concat(r.notices(), pictureNotices))
		return b.String(), TextLines{}
	}
	if c := r.Canvas; c != nil {
		b.WriteString(canvasText(c) + "\n\n")
	}
	labels := map[string]string{}
	names := map[*Node]string{}
	if !r.Shown.Has(ElementQualifiers) {
		names = simpleNames(r.Roots, nil)
	}
	ports := r.portView(options.Ports)
	tree := TextLines{Start: strings.Count(b.String(), "\n")}
	for _, root := range r.Roots {
		writeNodeText(&b, root, 0, labels, names, ports, r.Shown)
	}
	tree.End = strings.Count(b.String(), "\n")
	edges := hiddenEdges(r)
	if len(edges) > 0 {
		fmt.Fprintf(&b, "\n%s:\n", edgeSectionName(r.Kind))
		for _, edge := range edges {
			b.WriteString(edgeText(edge, labels, ports) + "\n")
		}
	}
	if len(r.Notes) > 0 {
		b.WriteString("\nnotes:\n")
		for _, note := range r.Notes {
			b.WriteString(noteText(note, labels) + "\n")
		}
	}
	if len(r.Pictures) > 0 {
		b.WriteString("\npictures:\n")
		for _, picture := range r.Pictures {
			b.WriteString(pictureText(picture) + "\n")
		}
	}
	writeNotices(&b, slices.Concat(r.notices(), pictureNotices, r.visualNotices(noStyleInText, false)))
	return b.String(), tree
}

// edgeText is an edge as one line: its ends, its label, and its route when it has one.
func edgeText(edge Edge, labels map[string]string, ports portView) string {
	line := fmt.Sprintf("  %s %s %s", endLabel(labels, edge.From, edge.FromPort), edgeArrow(edge.Kind), endLabel(labels, edge.To, edge.ToPort))
	if label := textEdgeLabel(edge, ports); label != "" {
		line += ": " + label
	}
	if len(edge.Route) > 0 {
		line += " via"
		for _, p := range edge.Route {
			line += fmt.Sprintf(" (%s, %s)", formatCoord(p.X), formatCoord(p.Y))
		}
	}
	return line
}

// pictureText is a picture as one line: its file, its corner and size, its
// alternative text, and whether it is drawn over the nodes.
func pictureText(p Picture) string {
	line := fmt.Sprintf("  %s at (%s, %s) size %s×%s", strconv.Quote(p.Location), formatCoord(p.X), formatCoord(p.Y), formatCoord(p.Width), formatCoord(p.Height))
	if p.Alt != "" {
		line += " alt " + strconv.Quote(p.Alt)
	}
	if p.Above {
		line += " above"
	}
	return line
}

// noteText is a note as one line: its text, the node it is anchored on, and its
// corner and size when positioned.
func noteText(note Note, labels map[string]string) string {
	line := "  " + strconv.Quote(note.Text)
	if note.Anchor != "" {
		line += " on " + labelOr(labels, note.Anchor)
	} else if note.EdgeFrom != "" {
		line += " on " + labelOr(labels, note.EdgeFrom) + " -> " + labelOr(labels, note.EdgeTo)
	}
	if note.HasSize {
		line += fmt.Sprintf(" at (%s, %s) size %s×%s", formatCoord(note.X), formatCoord(note.Y), formatCoord(note.Width), formatCoord(note.Height))
	} else if note.X != 0 || note.Y != 0 {
		line += fmt.Sprintf(" at (%s, %s)", formatCoord(note.X), formatCoord(note.Y))
	}
	return line
}

// EmptyReason says why a rendering shows nothing: a view exposing nothing, one
// whose filter rejects or whose expose does not reach any element, or one whose
// exposed elements this kind of rendering cannot show, which the notices then
// account for one by one.
func (r *Rendering) EmptyReason() string {
	if r.Run {
		switch r.Kind {
		case KindTimeline:
			return "the run recorded no state; the rendering is empty"
		case KindSequence:
			return "the run recorded no message; the rendering is empty"
		}
	}
	if r.emptyReason != "" {
		return r.emptyReason
	}
	if len(r.Notices) > 0 {
		return fmt.Sprintf("the rendering is empty: nothing the view exposes is shown by %s %s rendering",
			r.Kind.article(), r.Kind)
	}
	return "the view exposes nothing; the rendering is empty"
}

// blank reports whether a form that draws no picture shows nothing of the
// rendering: it has no node, edge or row, whether or not it has pictures.
func (r *Rendering) blank() bool {
	return len(r.Roots) == 0 && len(r.Edges) == 0 && len(r.Rows) == 0 && len(r.Lanes) == 0
}

// blankReason is EmptyReason or, for a rendering of pictures alone, that
// form does not draw them.
func (r *Rendering) blankReason(form Form) string {
	if r.Empty() {
		return r.EmptyReason()
	}
	return fmt.Sprintf("the view shows %d picture(s), which the %s form does not draw", len(r.Pictures), form)
}

// endLabel is the label an edge names its end by: the node's, and the port's
// under it — `part.port` — where the edge ends at a port the text writes.
func endLabel(labels map[string]string, node, port string) string {
	if label, ok := labels[port]; ok && port != "" {
		return label
	}
	return labels[node]
}

// writeNodeText writes one node and its children, and records the label an edge
// names the node by. A body's start is named by the body it starts. In an
// interconnection or mixed view, the node's ports the display draws are written
// under it,
// each a line of its own, and recorded as `node.port`; elsewhere they are left
// to the edges' labels, which an action's flows name their pins in.
// rowLine is a compartment row's line of the text form: its kind, name, type
// and value, as the graph forms' compartment rows read.
func rowLine(row *Node) string {
	if row.Kind == statementRowKind {
		return row.Text
	}
	// The individuals compartment says `individual`; its rows keep the keyword alone.
	line := row.Kind
	if individualUsage(row.Kind) {
		line = strings.TrimPrefix(row.Kind, individualPrefix)
	}
	if name := shown(row); name != "" {
		line += " " + usagePrefix(row.Inherited) + name
	} else if row.Text != "" {
		line += " " + row.Text
	}
	if row.Type != "" {
		line += " : " + row.Type
	}
	if row.Value != "" {
		line += " = " + row.Value
	}
	return line
}

func writeNodeText(b *strings.Builder, node *Node, depth int, labels map[string]string, names map[*Node]string, ports portView, shown Shown) {
	name, ok := names[node]
	if !ok {
		name = node.Name
	}
	labels[node.ID] = nodeLabel(node, name)
	b.WriteString(strings.Repeat("  ", depth) + nodeHeadLine(node, name, shown) + "\n")
	writeNodeParts(b, node, depth, labels, ports)
	elided := node.Elided && shown.Has(ElementCompartments)
	for _, child := range node.Children {
		if hiddenRow(node, child) {
			elided = elided || shown.Has(ElementCompartments)
			continue
		}
		writeNodeText(b, child, depth+1, labels, names, ports, shown)
		if child.Kind == startKind {
			labels[child.ID] = "start of " + labels[node.ID]
		}
		// A proxy on a lifeline is named through it, `producer.publish_source_event`.
		if ports.sequence {
			labels[child.ID] = labels[node.ID] + "." + labels[child.ID]
		}
	}
	if elided {
		b.WriteString(strings.Repeat("  ", depth+1) + ellipsisMark + "\n")
	}
}

// nodeHeadLine is a node's own line: its kind, name and type, then what its
// kind shows of its text, detail, placement and folding.
func nodeHeadLine(node *Node, name string, shown Shown) string {
	line := node.Kind
	if name != "" {
		line += " " + usagePrefix(node.Inherited) + name
	}
	if node.Type != "" {
		line += " : " + node.Type
	}
	if itemBox(node) && name == "" && node.Text != "" {
		line += " " + node.Text
	}
	if node.Parallel && shown.Has(ElementKeywords) {
		line += " parallel"
	}
	if node.Detail != "" && (annotationKind(node.Kind) || shown.Has(ElementCompartments)) {
		line += " (" + node.Detail + ")"
	}
	if annotationKind(node.Kind) && node.Text != "" {
		line += " " + strconv.Quote(node.Text)
	}
	if g := node.Geometry; g.placed() {
		line += fmt.Sprintf(" at (%s, %s)", formatCoord(g.X), formatCoord(g.Y))
		if g.HasSize {
			line += fmt.Sprintf(" size %s×%s", formatCoord(g.Width), formatCoord(g.Height))
		}
	}
	if collapsed(node) {
		line += " collapsed"
	}
	if keywordHidden(node) {
		line += " keyword hidden"
	}
	return line
}

// writeNodeParts writes a node's compartments with their rows, then its ports
// when the view's kind shows them, labelling each row and port as it goes.
func writeNodeParts(b *strings.Builder, node *Node, depth int, labels map[string]string, ports portView) {
	for _, compartment := range node.Compartments {
		b.WriteString(strings.Repeat("  ", depth+1) + compartment.Name + "\n")
		for _, row := range compartment.Rows {
			labels[row.ID] = nodeLabel(row, row.Name)
			b.WriteString(strings.Repeat("  ", depth+2) + rowLine(row) + "\n")
		}
	}
	if ports.interconnection || ports.action || ports.tree || ports.sequence {
		for _, port := range ports.of(node) {
			labels[port.ID] = labels[node.ID] + "." + port.Name
			b.WriteString(strings.Repeat("  ", depth+1) + pinLine(port, ports) + "\n")
		}
	}
}

// hiddenEdges is the rendering's edges without those at the children a
// node's Layout hides, which the text lists nowhere: a hidden member's
// membership and typing fold into its owner's labelled edge to each drawn
// type, as the positioned folding draws them, and every other edge at a
// hidden member, or at a node under one, is left out.
func hiddenEdges(r *Rendering) []Edge {
	f := &folder{mode: CompartmentsPositioned, owners: map[string]string{}, rows: map[string]*Node{}, nesting: r.nestingEdges()}
	var walk func(node *Node)
	walk = func(node *Node) {
		for _, child := range node.Children {
			if hiddenRow(node, child) {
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
		return r.Edges
	}
	edges, _, _ := f.foldEdges(r.Edges)
	return edges
}

// pinLine is a part port's `port <label>`, a tree parameter's direction, name
// and type, or an action pin's direction and name.
func pinLine(port Port, ports portView) string {
	switch {
	case ports.interconnectionPort(port):
		return cmp.Or(port.Kind, "port") + " " + ports.pinLabel(port)
	case ports.sequence:
		return "port " + port.displayName()
	case ports.tree:
		return parameterPinLine(port)
	}
	return strings.TrimSpace(port.Direction.String() + " " + port.displayName())
}

// textEdgeLabel is the text after an edge's ends: its texts folded into one,
// the end names about its own, except that an action edge attached to pins is
// labelled by its name, since the ends name the pins already.
func textEdgeLabel(edge Edge, ports portView) string {
	if ports.action && (edge.FromPort != "" || edge.ToPort != "") {
		return pinnedEdgeLabel(edge)
	}
	return edge.text()
}

// pinnedEdgeLabel is the label of an action edge whose pins name its ends: its
// own name, led by the keyword a succession flow is told from a flow by.
func pinnedEdgeLabel(edge Edge) string {
	if edge.Kind == EdgeSuccessionFlow {
		return successionFlowLabel(edge.Name)
	}
	return edge.Name
}

// writeTableText writes a tabular rendering as aligned columns, padding each
// cell to the widest one in its column and narrowing the columns to fit width.
// A trailing empty cell is left off, so no row ends in padding.
func writeTableText(b *strings.Builder, columns []string, rows [][]string, width int) {
	widths := columnWidths(columns, rows, width)
	writeTableRow(b, columns, widths)
	rule := make([]string, len(columns))
	for i := range rule {
		rule[i] = strings.Repeat("-", widths[i])
	}
	writeTableRow(b, rule, widths)
	for _, row := range rows {
		writeTableRow(b, row, widths)
	}
}

// writeTableRow writes one row, its cells padded to the column widths and
// wrapped over as many lines as a cell too wide for its column needs.
func writeTableRow(b *strings.Builder, cells []string, widths []int) {
	wrapped := make([][]string, len(cells))
	lines := 1
	for i, cell := range cells {
		wrapped[i] = wrapCell(cell, cellWidth(widths, i))
		if len(wrapped[i]) > lines {
			lines = len(wrapped[i])
		}
	}
	for line := 0; line < lines; line++ {
		text := ""
		for i, cell := range wrapped {
			part := ""
			if line < len(cell) {
				part = cell[line]
			}
			pad := cellWidth(widths, i) - utf8.RuneCountInString(part)
			if pad < 0 {
				pad = 0
			}
			text += part + strings.Repeat(" ", pad) + strings.Repeat(" ", columnGap)
		}
		b.WriteString(strings.TrimRight(text, " ") + "\n")
	}
}

// cellWidth is the width column i is written at, and 0 for a cell beyond the
// declared columns, which is written as it stands rather than dropped.
func cellWidth(widths []int, i int) int {
	if i < len(widths) {
		return widths[i]
	}
	return 0
}

// columnWidths are the widths the columns are written at: each as wide as its
// widest cell, narrowed to fit width.
func columnWidths(columns []string, rows [][]string, width int) []int {
	widths := make([]int, len(columns))
	for i, column := range columns {
		widths[i] = utf8.RuneCountInString(column)
	}
	for _, row := range rows {
		for i, cell := range row {
			if i < len(widths) && utf8.RuneCountInString(cell) > widths[i] {
				widths[i] = utf8.RuneCountInString(cell)
			}
		}
	}
	return fitWidths(widths, width)
}

// fitWidths narrows the widest column until the row fits width, stopping at
// minColumnWidth: a narrower terminal overflows rather than wrapping to nothing.
func fitWidths(widths []int, width int) []int {
	if width <= WidthUnbounded {
		return widths
	}
	total := columnGap * (len(widths) - 1)
	for _, w := range widths {
		total += w
	}
	for total > width {
		widest := 0
		for i, w := range widths {
			if w > widths[widest] {
				widest = i
			}
		}
		if widths[widest] <= minColumnWidth {
			break
		}
		widths[widest]--
		total--
	}
	return widths
}

// wrapCell breaks a cell over as many lines of width as it needs, at its spaces
// and mid-name where a name is longer than the column, so nothing is truncated.
func wrapCell(text string, width int) []string {
	if width <= 0 || utf8.RuneCountInString(text) <= width {
		return []string{text}
	}
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		switch {
		case line == "":
			line = word
		case utf8.RuneCountInString(line)+1+utf8.RuneCountInString(word) <= width:
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
		for utf8.RuneCountInString(line) > width {
			runes := []rune(line)
			lines = append(lines, string(runes[:width]))
			line = string(runes[width:])
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

// writeNotices writes what the rendering could not represent, so nothing is
// dropped silently.
func writeNotices(b *strings.Builder, notices []string) {
	if len(notices) == 0 {
		return
	}
	b.WriteString("\nnot represented:\n")
	for _, notice := range notices {
		b.WriteString("  - " + notice + "\n")
	}
}

// canvasText states the canvas a view draws on: its size when given, and its unit.
func canvasText(c *Canvas) string {
	line := "canvas"
	if c.HasSize {
		line += fmt.Sprintf(" size %s×%s", formatCoord(c.Width), formatCoord(c.Height))
	}
	if c.Unit != "" {
		line += " in " + c.Unit
	}
	return line
}

// labelOr is the label of the node with the given ID, else the ID itself.
func labelOr(labels map[string]string, id string) string {
	if label := labels[id]; label != "" {
		return label
	}
	return id
}

// nodeLabel names a node where an edge refers to it: its name, else its kind
// with the identity the rendering gave it.
func nodeLabel(node *Node, name string) string {
	if name != "" {
		return name
	}
	return fmt.Sprintf("%s %s", node.Kind, node.ID)
}

// edgeSectionName heads the edge list with what the edges of that kind are.
func edgeSectionName(kind Kind) string {
	switch kind {
	case KindState:
		return "transitions"
	case KindAction:
		return "flow"
	case KindSequence:
		return "messages"
	case KindTree, KindCase, KindMixed, KindRequirement, KindDefinition, KindPackage:
		return "relationships"
	}
	return "connections"
}

// edgeArrow is how an edge of each kind is drawn in text.
func edgeArrow(edge EdgeKind) string {
	switch edge {
	case EdgeConnection:
		return "--"
	case EdgeBinding:
		return "=="
	case EdgeFlow:
		return "=>"
	case EdgeSpecialization, EdgeSubsetting:
		return "--|>"
	case EdgeRedefinition:
		return "--||>"
	case EdgeTyping:
		return "--:|>"
	case EdgeComposition:
		return "*--"
	case EdgeReference:
		return "o--"
	case EdgeContainment:
		return "+--"
	case EdgeImport, EdgeDerive, EdgeRefine, EdgeDependency:
		return "..>"
	case EdgeAssociation:
		return "--"
	case EdgeAnchor, EdgeDependencyClient:
		return ".."
	case EdgeSuccessionFlow:
		return "~>"
	case EdgeRequire, EdgeAssume, EdgeAssert, EdgeFrame, EdgeEvent, EdgeMessage:
		return "->"
	case EdgePortion:
		return "@--"
	case EdgeReferenceSubsetting:
		return "--|>"
	case EdgeUnownedMembership:
		return "0--"
	case EdgeExpose:
		return "..>"
	}
	return "->"
}
