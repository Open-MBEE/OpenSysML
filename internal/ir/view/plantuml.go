package view

import (
	"fmt"
	"slices"
	"strings"
)

const (
	lineStyleKey = ";line:"
	textStyleKey = ";text:"
)

// PlantUML is the PlantUML form of a rendering: a class diagram of a tree, a
// nested rectangle diagram of an interconnection, a state diagram of a state
// or action rendering, and a sequence diagram of a sequence, in the Standard
// B&W style with its rules written into the file. What the rendering could
// not represent is written as `'` comments, so no notice is lost.
func (r *Rendering) PlantUML() (string, error) {
	return r.PlantUMLWith(Options{})
}

// PlantUMLWith is the PlantUML form written with options: drawn in the stated
// direction (PlantUML draws top to bottom or left to right, so a reversed
// direction takes its nearest and is noted as not represented; the empty
// direction leaves PlantUML's default) and filled from the stated palette by
// keyword family, as the DOT form is. A rendering some Layout positions draws
// the nodes the DOT form draws: the placed ones, and the unplaced ones too under
// UnplacedStrip. Placement itself is written as comments, PlantUML having no
// absolute positions; for pinned positions use the DOT form.
func (r *Rendering) PlantUMLWith(options Options) (string, error) {
	if !r.supportsForm(FormPlantUML) {
		return "", r.wrongFormError(FormPlantUML)
	}
	if err := options.Palette.check(); err != nil {
		return "", err
	}
	if err := options.Unplaced.check(); err != nil {
		return "", err
	}
	if err := options.Ports.check(); err != nil {
		return "", err
	}
	if err := options.Lines.check(); err != nil {
		return "", err
	}
	if r.Run && r.Kind == KindTimeline {
		return r.runTimelinePlantUML(options), nil
	}
	r = r.sharingRoles(options.Roles).showing(options.Show).settleUnplaced(options.Unplaced, options.Compartments, FormPlantUML)
	w := &plantumlWriter{kind: r.Kind, order: r.rankOrder(), borders: r.Kind.paletteBorders(), fills: familyFills{palette: options.Palette, tree: r.Kind == KindTree, sequence: r.Kind == KindSequence},
		labels: labelsOf(r.Roots, false, nil, r.Shown), ports: r.portView(options.Ports), links: options.Links,
		writtenPorts: make(map[string]struct{}), nesting: r.nestingEdges()}
	w.labels.listedPin = r.listedPin(func(node *Node, port Port) bool { return r.Kind == KindMixed && drawsPort(w.ports.of(node), port) })
	w.labels.pinLines = r.Kind == KindTree
	for _, root := range r.Roots {
		w.fills.collect(root)
	}
	var notices []string
	options.Direction = r.flow(options.Direction)
	direction, reversed := plantumlDirection(options.Direction)
	if options.Direction == "" && r.Kind == KindCase {
		direction, reversed = plantumlDirection(DirectionLeftRight)
	}
	if !r.Kind.SupportsDirection() {
		direction = ""
	} else if reversed {
		notices = append(notices, fmt.Sprintf("direction %s; PlantUML draws no reversed direction, so the diagram reads %s",
			options.Direction, strings.TrimSuffix(direction, " direction")))
	}
	if placed, routed := r.countGeometry(); placed+routed > 0 || r.Canvas != nil {
		notices = append(notices, fmt.Sprintf("%d positioned node(s) and %d route(s) kept as comments; PlantUML pins no position, the dot form does", placed, routed))
	}
	if options.Style != "" && options.Style != StylePilot {
		notices = append(notices, styleNotice(options.Style))
	}
	if r.Kind == KindMixed {
		notices = append(notices, w.mixedContainmentNotices(r.Roots)...)
	}
	if r.Kind == KindAction {
		if pins := r.undrawnPins(w.labels.lists); len(pins) > 0 {
			notices = append(notices, fmt.Sprintf("%d pin(s) not drawn (%s); PlantUML's state grammar has no pin, so the edges name them",
				len(pins), strings.Join(pins, ", ")))
		}
	}
	notices = append(notices, r.visualNotices(noFontOrEdgeStyle, true)...)
	b := &w.b
	b.WriteString("@startuml\n")
	if r.Run {
		fmt.Fprintf(b, "' run — %s rendering", r.Kind)
	} else if r.View == "" {
		fmt.Fprintf(b, "' %s rendering", r.Kind)
	} else {
		fmt.Fprintf(b, "' %s — %s rendering", r.View, r.Kind)
	}
	if r.Stated != "" {
		fmt.Fprintf(b, " (%s)", r.Stated)
	}
	b.WriteString("\n")
	for _, notice := range slices.Concat(r.notices(), notices) {
		fmt.Fprintf(b, "' not represented: %s\n", notice)
	}
	w.writeMainframe(r, b)
	w.writeStyle(hasDot(r.Roots))
	if direction != "" {
		b.WriteString(direction + "\n")
	}
	if statement := options.Lines.plantumlStatement(); statement != "" {
		b.WriteString(statement + "\n")
	}
	r.writeGeometryComments(b, "'")
	switch r.Kind {
	case KindTree, KindRequirement, KindDefinition, KindPackage:
		w.writeClassDiagram(r)
	case KindInterconnection:
		w.writeRectangleDiagram(r)
	case KindCase, KindMixed:
		w.writeCaseMixedDiagram(r, r.Kind == KindMixed)
	case KindState, KindAction:
		w.writeStateDiagram(r)
	case KindSequence:
		w.writeSequenceDiagram(r)
	}
	b.WriteString("@enduml\n")
	return b.String(), nil
}

// plantumlWriter holds what one rendering's PlantUML form needs across nodes and edges.
type plantumlWriter struct {
	b            strings.Builder
	kind         Kind
	borders      bool        // whether a filled node's border takes the family colour; a participant's cannot
	fills        familyFills // the palette fills, by keyword family
	labels       labeller    // the node labels, headed relative to the roots' namespace
	ports        portView    // the ports drawn of each node, and how they are named
	links        Links
	writtenPorts map[string]struct{}
	nesting      map[[2]string]bool // the tree's children whose membership is an edge of its own
	order        rankOrder          // which edges run against the rank order
}

// countGeometry counts the nodes a Geometry positions and the edges with a route.
func (r *Rendering) countGeometry() (placed, routed int) {
	var walk func(node *Node)
	walk = func(node *Node) {
		if node.Geometry.placed() {
			placed++
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	for _, root := range r.Roots {
		walk(root)
	}
	for _, edge := range r.Edges {
		if len(edge.Route) > 0 {
			routed++
		}
	}
	return placed, routed
}

// plantumlDirection is the direction statement drawing in direction, or its
// nearest when PlantUML has none for it: a reversed direction reads forwards,
// which reversed reports. The empty direction states nothing.
func plantumlDirection(direction Direction) (statement string, reversed bool) {
	switch direction {
	case DirectionTopBottom:
		return "top to bottom direction", false
	case DirectionBottomTop:
		return "top to bottom direction", true
	case DirectionLeftRight:
		return "left to right direction", false
	case DirectionRightLeft:
		return "left to right direction", true
	}
	return "", false
}

// The Standard B&W style, after the sysmlbw PlantUML skin: sans-serif 14pt
// black text, white fills, thin #181818 lines, no shadows, definitions square
// and usages rounded, edge text a point smaller than node text, labels wrapped
// at 300 pixels.
const (
	plantumlFontName       = "SansSerif"
	plantumlFontSize       = 14
	plantumlEdgeFontSize   = 13
	plantumlLineColor      = "#181818"
	plantumlLineThickness  = "0.5"
	plantumlGroupThickness = "1.5"
	plantumlUsageRadius    = 20
	plantumlNoteColor      = "#FEFFDD"
	plantumlWrapWidth      = 300
)

// plantumlKeywordFontSize is the font size of the guillemet keyword line,
// under the name as the skin sets a stereotype.
const plantumlKeywordFontSize = 10

// writeStyle writes the style block every file carries: the skin's rules on
// every element, the UML black of the start and end dots and the fork and join
// bars, the corner radius a usage's stereotype rounds, the heavier border of a
// package and the dashed one of a region. Stereotypes are hidden: the label
// carries the keyword line.
func (w *plantumlWriter) writeStyle(dots bool) {
	b := &w.b
	b.WriteString("<style>\n")
	fmt.Fprintf(b, "root {\n  BackGroundColor white\n  FontName %s\n  FontSize %d\n  FontColor black\n  LineColor %s\n  HorizontalAlignment left\n}\n",
		plantumlFontName, plantumlFontSize, plantumlLineColor)
	fmt.Fprintf(b, "element {\n  BackGroundColor white\n  LineColor %s\n  LineThickness %s\n  RoundCorner 0\n  Shadowing 0.0\n}\n",
		plantumlLineColor, plantumlLineThickness)
	b.WriteString("start, end, activityBar {\n  BackGroundColor black\n}\n")
	fmt.Fprintf(b, "arrow {\n  LineColor %s\n  LineThickness 1\n  FontSize %d\n}\n", plantumlLineColor, plantumlEdgeFontSize)
	fmt.Fprintf(b, "note {\n  BackGroundColor %s\n  FontSize %d\n}\n", plantumlNoteColor, plantumlEdgeFontSize)
	fmt.Fprintf(b, ".%s {\n  RoundCorner %d\n}\n", plantumlUsageStereotype, plantumlUsageRadius)
	fmt.Fprintf(b, ".%s {\n  LineThickness %s\n}\n", plantumlPackageStereotype, plantumlGroupThickness)
	b.WriteString(".region {\n  LineStyle 4\n}\n")
	if dots {
		fmt.Fprintf(b, ".%s {\n  BackGroundColor black\n}\n", plantumlDotStereotype)
	}
	b.WriteString("</style>\n")
	fmt.Fprintf(b, "skinparam wrapWidth %d\n", plantumlWrapWidth)
	b.WriteString("hide stereotype\n")
}

// plantumlUsageStereotype and plantumlPackageStereotype are the stereotypes a
// usage and a package carry beside their keyword, so one style rule each
// rounds the usages and thickens the packages.
const (
	plantumlUsageStereotype   = "usage"
	plantumlPackageStereotype = "package"
	// plantumlDotStereotype fills the circle of an n-ary dot black.
	plantumlDotStereotype = "dot"
)

// writeClassDiagram writes a tree as a class diagram: every node a class, and
// containment an edge from a node to each child whose membership is not an
// edge of its own, as the Mermaid and DOT trees draw it. Empty compartments
// and the class circle are hidden.
func (w *plantumlWriter) writeClassDiagram(r *Rendering) {
	b := &w.b
	b.WriteString("hide circle\nhide empty members\n")
	if r.blank() {
		fmt.Fprintf(b, "class %s as empty\n", plantumlQuote(r.blankReason(FormPlantUML)))
		return
	}
	for _, root := range r.Roots {
		w.writeClassNode(root)
	}
	for _, edge := range r.Edges {
		w.writeEdge(edge)
	}
}

// writeClassNode writes one class and, in a tree, its children with the
// containment edge to each.
func (w *plantumlWriter) writeClassNode(node *Node) {
	if isDotKind(node.Kind) {
		w.writeDot(node, "")
		return
	}
	if annotationKind(node.Kind) {
		w.writeAnnotationNote(node, "")
	} else {
		fmt.Fprintf(&w.b, "class %s as %s%s\n", plantumlQuote(w.plantumlLabel(node)), node.ID, w.decoration(node))
	}
	for _, child := range node.Children {
		w.writeClassNode(child)
		if !w.nesting[[2]string{node.ID, child.ID}] {
			fmt.Fprintf(&w.b, "%s -- %s\n", node.ID, child.ID)
		}
	}
}

// writeDot writes the n-ary dot: PlantUML's circle, filled by the dot stereotype, its name beside it.
func (w *plantumlWriter) writeDot(node *Node, indent string) {
	fmt.Fprintf(&w.b, "%scircle %s as %s <<%s>>\n", indent, plantumlQuote(plantumlText(shown(node))), node.ID, plantumlDotStereotype)
}

// writeRectangleDiagram writes an interconnection as nested rectangles: a node
// with children or drawn ports is a rectangle block holding them, a port a
// `port` on the rectangle's border — named alone under the minimal display,
// `name : Type` under the full — a connection an undirected heavy line, a flow
// a dashed arrow, each ending at the port it names.
func (w *plantumlWriter) writeRectangleDiagram(r *Rendering) {
	if r.blank() {
		fmt.Fprintf(&w.b, "rectangle %s as empty\n", plantumlQuote(r.blankReason(FormPlantUML)))
		return
	}
	for _, root := range r.Roots {
		w.writeRectangleNode(root, 0)
	}
	for _, edge := range r.Edges {
		w.writeArrowEdge(edge, portOr(edge.FromPort, edge.From), portOr(edge.ToPort, edge.To), false)
	}
	w.writeRankLinks(r)
}

// portOr is the alias an edge ends at: the port when it names one, else the node.
func portOr(port, node string) string {
	if port != "" {
		return port
	}
	return node
}

// writeRectangleNode writes one rectangle, a block of its ports and children
// when it has any.
func (w *plantumlWriter) writeRectangleNode(node *Node, depth int) {
	indent := strings.Repeat("  ", depth)
	switch {
	case isDotKind(node.Kind):
		w.writeDot(node, indent)
		return
	case itemBox(node):
		fmt.Fprintf(&w.b, "%slabel %s as %s\n", indent, plantumlQuote(w.plantumlLabel(node)), node.ID)
		return
	}
	fmt.Fprintf(&w.b, "%srectangle %s as %s%s", indent, plantumlQuote(w.plantumlLabel(node)), node.ID, w.decoration(node))
	ports := w.ports.of(node)
	if len(node.Children) == 0 && len(ports) == 0 {
		w.b.WriteString("\n")
		return
	}
	w.b.WriteString(" {\n")
	for _, port := range ports {
		fmt.Fprintf(&w.b, "%s  port %s as %s\n", indent, plantumlQuote(plantumlText(w.ports.pinLabel(port))), port.ID)
	}
	for _, child := range node.Children {
		w.writeRectangleNode(child, depth+1)
	}
	fmt.Fprintf(&w.b, "%s}\n", indent)
}

// writeCaseMixedDiagram writes roots and relationships in the rectangle dialect.
func (w *plantumlWriter) writeCaseMixedDiagram(r *Rendering, mixed bool) {
	if r.blank() {
		fmt.Fprintf(&w.b, "rectangle %s as empty\n", plantumlQuote(r.blankReason(FormPlantUML)))
		return
	}
	for _, root := range r.Roots {
		w.writeCaseMixedNode(root, 0, mixed)
	}
	for _, edge := range r.Edges {
		w.writeEdge(edge)
	}
	w.writeRankLinks(r)
}

// writeRankLinks writes the hidden arrows that keep ranked siblings in rank
// order: PlantUML lays a hidden arrow out and draws none.
func (w *plantumlWriter) writeRankLinks(r *Rendering) {
	for _, link := range r.rankLinks() {
		fmt.Fprintf(&w.b, "%s -[hidden]-> %s\n", link.From, link.To)
	}
}

// mixedContainmentNotices reports case and actor children PlantUML cannot nest.
func (w *plantumlWriter) mixedContainmentNotices(roots []*Node) []string {
	var notices []string
	var walk func(*Node)
	walk = func(node *Node) {
		if caseNodeKind(node.Kind) || node.Kind == "actor" {
			for _, child := range node.Children {
				if caseNodeKind(child.Kind) {
					continue
				}
				element := "usecase"
				if node.Kind == "actor" {
					element = "actor"
				}
				name := strings.TrimSpace(node.Kind + " " + w.labels.name(node))
				notices = append(notices, fmt.Sprintf(
					"non-case children of %s are drawn flat; PlantUML %s elements cannot contain nodes", name, element))
				break
			}
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	for _, root := range roots {
		walk(root)
	}
	return notices
}

// writeCaseMixedContainer writes a mixed rectangle and its ports and children.
func (w *plantumlWriter) writeCaseMixedContainer(node *Node, depth int, mixed bool) {
	indent := strings.Repeat("  ", depth)
	fmt.Fprintf(&w.b, "%srectangle %s as %s%s {\n", indent, plantumlQuote(w.plantumlLabel(node)), node.ID, w.decoration(node))
	for _, port := range w.ports.of(node) {
		w.writtenPorts[port.ID] = struct{}{}
		fmt.Fprintf(&w.b, "%s  port %s as %s\n", indent, plantumlQuote(plantumlText(w.ports.pinLabel(port))), port.ID)
	}
	for _, child := range node.Children {
		w.writeCaseMixedNode(child, depth+1, mixed)
	}
	fmt.Fprintf(&w.b, "%s}\n", indent)
}

// writeCaseMixedNode writes one case/mixed node using native PlantUML elements.
func (w *plantumlWriter) writeCaseMixedNode(node *Node, depth int, mixed bool) {
	indent := strings.Repeat("  ", depth)
	label := plantumlQuote(w.plantumlLabel(node))
	switch {
	case slices.Contains(strings.Fields(node.Kind), "package"):
		fmt.Fprintf(&w.b, "%spackage %s as %s%s {\n", indent, label, node.ID, w.decoration(node))
		for _, child := range node.Children {
			w.writeCaseMixedNode(child, depth+1, mixed)
		}
		fmt.Fprintf(&w.b, "%s}\n", indent)
	case caseNodeKind(node.Kind):
		fmt.Fprintf(&w.b, "%susecase %s as %s%s\n", indent, label, node.ID, w.decoration(node))
		for _, child := range node.Children {
			w.writeCaseMixedNode(child, depth+1, mixed)
		}
	case node.Kind == "actor":
		fmt.Fprintf(&w.b, "%sactor %s as %s%s\n", indent, label, node.ID, w.decoration(node))
		for _, child := range node.Children {
			w.writeCaseMixedNode(child, depth+1, mixed)
		}
	case mixed && (len(node.Children) > 0 || len(w.ports.of(node)) > 0 && !controlKinds[node.Kind]):
		w.writeCaseMixedContainer(node, depth, mixed)
	case node.Kind == "subject":
		fmt.Fprintf(&w.b, "%srectangle %s as %s%s\n", indent, label, node.ID, w.decoration(node))
	case node.Kind == "objective":
		if url, ok := w.links.URL(node.Origin, node.ElementID); ok {
			note := strings.ReplaceAll(w.plantumlLabel(node), `\n`, "\n")
			fmt.Fprintf(&w.b, "%snote as %s%s\n", indent, node.ID, w.noteDecoration(node))
			for _, line := range strings.Split(note, "\n") {
				if line == "" {
					fmt.Fprintf(&w.b, "%s  \n", indent)
					continue
				}
				if strings.HasPrefix(line, "**") && strings.HasSuffix(line, "**") && len(line) > 4 {
					line = "**[[" + url + " " + plantumlNoteLinkText(line[2:len(line)-2]) + "]]**"
				} else {
					line = "[[" + url + " " + plantumlNoteLinkText(line) + "]]"
				}
				fmt.Fprintf(&w.b, "%s  %s\n", indent, line)
			}
			fmt.Fprintf(&w.b, "%send note\n", indent)
			return
		}
		fmt.Fprintf(&w.b, "%snote %s as %s%s\n", indent, label, node.ID, w.noteDecoration(node))
	case mixed && controlKinds[node.Kind]:
		fmt.Fprintf(&w.b, "%scircle %s as %s%s\n", indent, label, node.ID, w.decoration(node))
	default:
		fmt.Fprintf(&w.b, "%srectangle %s as %s%s\n", indent, label, node.ID, w.decoration(node))
		for _, child := range node.Children {
			w.writeCaseMixedNode(child, depth+1, mixed)
		}
	}
}

// writeStateDiagram writes a state or action rendering as a state diagram:
// bodies are composite states, entry transitions leave the `[*]` marker of
// their body, and every other edge is a transition. An action graph takes the
// same grammar, its control nodes as pseudostates, since PlantUML's activity
// grammar is procedural and cannot hold an arbitrary graph.
func (w *plantumlWriter) writeStateDiagram(r *Rendering) {
	b := &w.b
	b.WriteString("hide empty description\n")
	if r.blank() {
		fmt.Fprintf(b, "state %s as empty\n", plantumlQuote(r.blankReason(FormPlantUML)))
		return
	}
	starts := map[string][]Edge{}
	for _, root := range r.Roots {
		collectStarts(root, starts)
	}
	for _, edge := range r.Edges {
		if _, ok := starts[edge.From]; ok {
			starts[edge.From] = append(starts[edge.From], edge)
		}
	}
	for _, root := range r.Roots {
		w.writeStateNode(root, 0, starts)
	}
	for _, edge := range r.Edges {
		if _, ok := starts[edge.From]; ok {
			continue
		}
		w.writeEdge(edge)
	}
}

// writeStateNode writes one state and its substates. A body's start is the
// `[*]` marker inside that state, so its edges are written there after the substates.
func (w *plantumlWriter) writeStateNode(node *Node, depth int, starts map[string][]Edge) {
	indent := strings.Repeat("  ", depth)
	fmt.Fprintf(&w.b, "%sstate %s as %s%s", indent, plantumlQuote(w.plantumlLabel(node)), node.ID, w.decoration(node))
	if len(node.Children) == 0 {
		w.b.WriteString("\n")
		return
	}
	w.b.WriteString(" {\n")
	for _, child := range node.Children {
		if child.Kind != startKind {
			w.writeStateNode(child, depth+1, starts)
		}
	}
	for _, child := range node.Children {
		for _, edge := range starts[child.ID] {
			w.writeArrow(indent+"  ", plantumlArrowSpec{from: "[*]", to: edge.To, arrow: plantumlArrow(edge.Kind), label: edge.Label})
		}
	}
	fmt.Fprintf(&w.b, "%s}\n", indent)
}

// writeSequenceDiagram writes a sequence rendering: one participant per
// lifeline, declared before the messages, then the messages in the order the
// rendering settled on. A participant is filled under a palette like any usage.
func (w *plantumlWriter) writeSequenceDiagram(r *Rendering) {
	b := &w.b
	if r.blank() {
		fmt.Fprintf(b, "participant %s as empty\n", plantumlQuote(r.blankReason(FormPlantUML)))
		return
	}
	for _, node := range r.Roots {
		label := w.plantumlLabel(node)
		if r.Run {
			label = plantumlText(runParticipantLabel(node))
		}
		fmt.Fprintf(b, "participant %s as %s%s\n", plantumlQuote(label), node.ID, w.decoration(node))
	}
	participants := r.participants()
	for _, edge := range r.Edges {
		w.writeArrowEdge(edge, participants[edge.From], participants[edge.To], true)
	}
}

// participants maps every node of a sequence rendering to the lifeline it is
// drawn on: a lifeline to itself, a proxy on a lifeline to that lifeline, for
// a form whose arrows run between participants and know no point on a lifeline.
func (r *Rendering) participants() map[string]string {
	participants := map[string]string{}
	var walk func(node *Node, lifeline string)
	walk = func(node *Node, lifeline string) {
		participants[node.ID] = lifeline
		for _, child := range node.Children {
			walk(child, lifeline)
		}
	}
	for _, root := range r.Roots {
		walk(root, root.ID)
	}
	return participants
}

// plantumlSequenceArrow is each edge kind's arrow in a sequence diagram: the
// §8.2.3.9 message is a solid line with an open head, the succession a dashed
// one; a flow keeps its filled head.
func plantumlSequenceArrow(edge EdgeKind) string {
	switch edge {
	case EdgeMessage:
		return "->>"
	case EdgeSuccession:
		return "-->>"
	}
	return "->"
}

// writeEdge writes one edge as its kind's arrow, with its label when it carries one.
func (w *plantumlWriter) writeEdge(edge Edge) {
	from, to := edge.From, edge.To
	if w.kind == KindMixed {
		if _, written := w.writtenPorts[edge.FromPort]; written {
			from = edge.FromPort
		}
		if _, written := w.writtenPorts[edge.ToPort]; written {
			to = edge.ToPort
		}
	}
	w.writeArrowEdge(edge, from, to, false)
}

// plantumlArrowSpec is one arrow statement: its two aliases, the arrow between them, its
// text, and the element it links to; sequence marks a sequence diagram's message.
type plantumlArrowSpec struct {
	from, to, arrow, label string
	origin                 Origin
	elementID              string
	sequence               bool
}

// writeArrow writes one arrow statement between two aliases.
func (w *plantumlWriter) writeArrow(indent string, a plantumlArrowSpec) {
	link := ""
	if url, ok := w.links.URL(a.origin, a.elementID); ok {
		link = " [[" + url + "]]"
	}
	if a.label == "" {
		if link != "" && !a.sequence {
			fmt.Fprintf(&w.b, "%s%s %s %s :%s\n", indent, a.from, a.arrow, a.to, link)
			return
		}
		fmt.Fprintf(&w.b, "%s%s %s %s%s\n", indent, a.from, a.arrow, a.to, link)
		return
	}
	edgeText := plantumlEdgeText(w.kind, a.label)
	if a.sequence && link != "" {
		fmt.Fprintf(&w.b, "%s%s %s %s :%s %s\n", indent, a.from, a.arrow, a.to, link, edgeText)
		return
	}
	fmt.Fprintf(&w.b, "%s%s %s %s : %s%s\n", indent, a.from, a.arrow, a.to, edgeText, link)
}

// writeArrowEdge writes an edge as an arrow between its ends, an end name set
// at its end in quotes, `a "owner" *-- "wheels[4]" b`, the edge's own text
// after the colon.
func (w *plantumlWriter) writeArrowEdge(edge Edge, from, to string, sequence bool) {
	arrow := plantumlArrow(edge.Kind)
	if sequence {
		arrow = plantumlSequenceArrow(edge.Kind)
	} else if w.order.against(edge.From, edge.To) {
		arrow = plantumlUnranked(arrow)
	}
	if edge.FromLabel != "" {
		from += " " + plantumlQuote(plantumlEdgeText(w.kind, edge.FromLabel))
	}
	if edge.ToLabel != "" {
		to = plantumlQuote(plantumlEdgeText(w.kind, edge.ToLabel)) + " " + to
	}
	w.writeArrow("", plantumlArrowSpec{from: from, to: to, arrow: arrow, label: edge.Label, origin: edge.Origin, elementID: edge.ElementID, sequence: sequence})
}

// plantumlUnranked is arrow ranking nothing: an edge against the ranks, laid out
// like any other, would undo the hidden arrows that keep them.
func plantumlUnranked(arrow string) string {
	if style := strings.Index(arrow, "]"); style >= 0 {
		return arrow[:style] + ",norank" + arrow[style:]
	}
	line := strings.IndexAny(arrow, "-.")
	return arrow[:line+1] + "[norank]" + arrow[line+1:]
}

// plantumlEdgeText preserves case and mixed relationship guillemets in labels.
func plantumlEdgeText(kind Kind, text string) string {
	text = plantumlText(text)
	if kind == KindCase || kind == KindMixed {
		text = strings.NewReplacer("«", "<U+00AB>", "»", "<U+00BB>").Replace(text)
	}
	return text
}

// plantumlStyleColor is a Style's colours as PlantUML's inline colour,
// `#fill;line:RRGGBB;text:RRGGBB`; with no fill it opens `#;`.
func plantumlStyleColor(style *Style) string {
	color := "#" + strings.TrimPrefix(style.Fill, "#")
	if style.Line != "" {
		color += lineStyleKey + strings.TrimPrefix(style.Line, "#")
	}
	if style.Text != "" {
		color += textStyleKey + strings.TrimPrefix(style.Text, "#")
	}
	return color
}

// plantumlArrow is each edge kind's arrow, the §8.2.3 glyph as the Pilot's
// visualizer writes it; the notation table in the docs lists them.
func plantumlArrow(edge EdgeKind) string {
	switch edge {
	case EdgeConnection:
		return "-[thickness=3]-"
	case EdgeBinding:
		return "--"
	case EdgeSuccession:
		// An action is written in the state grammar, whose dashed arrow is this.
		return "-[dashed]->"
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
		return "-[dashed]->"
	case EdgeRequire, EdgeAssume, EdgeAssert, EdgeFrame, EdgeEvent, EdgeMessage:
		return "-->"
	case EdgePortion:
		// PlantUML has no three-quarter circle: its filled square stands at the occurrence end.
		return "#--"
	case EdgeReferenceSubsetting:
		return "--|>"
	case EdgeUnownedMembership:
		return "0--"
	case EdgeExpose:
		return "..>"
	}
	return "-->"
}

// decoration is what follows a node's alias: its stereotypes — the keyword,
// then the shape stereotype the style selects on when the keyword is not one
// itself — and its fill, with the border in the family colour, under a palette.
func (w *plantumlWriter) decoration(node *Node) string {
	var out strings.Builder
	if pseudostate := plantumlPseudostates[node.Kind]; pseudostate != "" {
		// PlantUML draws a pseudostate only when its stereotype stands alone.
		fmt.Fprintf(&out, " <<%s>>", pseudostate)
		if _, unlinked := plantumlUnlinkedPseudostates[pseudostate]; !unlinked || (w.kind != KindState && w.kind != KindAction) {
			if url, ok := w.links.URL(node.Origin, node.ElementID); ok {
				fmt.Fprintf(&out, " [[%s]]", url)
			}
		}
		return out.String()
	}
	if node.Kind != "" {
		fmt.Fprintf(&out, " <<%s>>", node.Kind)
	}
	if shape := plantumlShapeStereotype(node); shape != "" && shape != node.Kind {
		fmt.Fprintf(&out, " <<%s>>", shape)
	}
	if url, ok := w.links.URL(node.Origin, node.ElementID); ok {
		fmt.Fprintf(&out, " [[%s]]", url)
	}
	switch {
	case w.fills.filled(node):
		out.WriteString(" " + w.fills.fill(node))
		if w.borders {
			out.WriteString(lineStyleKey + strings.TrimPrefix(w.fills.color(node), "#"))
		}
		if node.Style != nil && node.Style.Text != "" {
			out.WriteString(textStyleKey + strings.TrimPrefix(node.Style.Text, "#"))
		}
	case node.Style != nil && (node.Style.Fill != "" || node.Style.Line != "" || node.Style.Text != ""):
		out.WriteString(" " + plantumlStyleColor(node.Style))
	}
	return out.String()
}

// writeAnnotationNote writes an annotation node (§8.2.3.4) as a PlantUML
// note, the folded-corner box, its label a line per row.
func (w *plantumlWriter) writeAnnotationNote(node *Node, indent string) {
	fmt.Fprintf(&w.b, "%snote as %s%s\n", indent, node.ID, w.noteDecoration(node))
	for _, line := range strings.Split(w.plantumlLabel(node), `\n`) {
		if line == "" {
			fmt.Fprintf(&w.b, "%s  \n", indent)
			continue
		}
		fmt.Fprintf(&w.b, "%s  %s\n", indent, line)
	}
	fmt.Fprintf(&w.b, "%send note\n", indent)
}

// noteDecoration styles a note node using the rendering's palette and annotation.
func (w *plantumlWriter) noteDecoration(node *Node) string {
	var out strings.Builder
	switch {
	case w.fills.filled(node):
		out.WriteString(" " + w.fills.fill(node))
		if w.borders {
			out.WriteString(lineStyleKey + strings.TrimPrefix(w.fills.color(node), "#"))
		}
		if node.Style != nil && node.Style.Text != "" {
			out.WriteString(textStyleKey + strings.TrimPrefix(node.Style.Text, "#"))
		}
	case node.Style != nil && (node.Style.Fill != "" || node.Style.Line != "" || node.Style.Text != ""):
		out.WriteString(" " + plantumlStyleColor(node.Style))
	}
	return out.String()
}

// plantumlPseudostates are PlantUML's pseudostate stereotypes by the control
// kinds they draw: the initial and final dots, the fork and join bars, the
// choice diamond (a merge and a junction too, PlantUML having no round
// junction), and the history circles.
var plantumlPseudostates = map[string]string{
	"initial": "start", "final": "end", terminateKind: "end", "fork": "fork", "join": "join",
	"decision": "choice", "choice": "choice", "merge": "choice", "junction": "choice",
	"shallow history": "history", "deep history": "history*",
}

// PlantUML does not retain links on these pseudostate stereotypes in SVG.
var plantumlUnlinkedPseudostates = map[string]struct{}{
	"start": {}, "fork": {}, "join": {}, "end": {}, "choice": {}, "history": {}, "history*": {},
}

// plantumlShapeStereotype is the stereotype the style block shapes a node by: `package`,
// `usage` (rounded), `region` for a swimlane's dashes; none for a definition or region.
func plantumlShapeStereotype(node *Node) string {
	switch {
	case slices.Contains(strings.Fields(node.Kind), plantumlPackageStereotype):
		return plantumlPackageStereotype
	case node.Kind == swimlaneKind:
		return "region"
	case node.Kind == "region", isDefinitionKind(node.Kind):
		return ""
	}
	return plantumlUsageStereotype
}

// plantumlLabel is a node's label ready to quote: the keyword line italic at
// the skin's stereotype size, the name line bold under it, every line escaped.
func (w *plantumlWriter) plantumlLabel(node *Node) string {
	var parts []string
	if keyword := w.labels.keyword(node); keyword != "" {
		parts = append(parts, marked(w.labels.mark(node), fmt.Sprintf("<size:%d>//%s//</size>", plantumlKeywordFontSize, plantumlText(keyword))))
	}
	if annotationKind(node.Kind) && shown(node) == "" {
		parts = append(parts, strings.Split(plantumlText(w.labels.head(node)), "\n")...)
	} else if head := w.labels.head(node); head != "" {
		parts = append(parts, "**"+plantumlText(head)+"**")
	}
	for _, line := range w.labels.parallel(node) {
		parts = append(parts, fmt.Sprintf("<size:%d>//%s//</size>", plantumlKeywordFontSize, plantumlText(line)))
	}
	for _, line := range w.labels.details(node) {
		parts = append(parts, plantumlText(line))
	}
	for _, line := range w.labels.parameterLines(node) {
		parts = append(parts, plantumlText(line))
	}
	for _, entry := range w.labels.compartmentEntries(node) {
		if entry.Greyed {
			parts = append(parts, "<color:gray>"+plantumlText(entry.Text)+"</color>")
			continue
		}
		parts = append(parts, plantumlText(entry.Text))
	}
	return strings.Join(parts, `\n`)
}

func plantumlNoteLinkText(text string) string {
	return strings.ReplaceAll(text, "]", "~]")
}

// plantumlQuote wraps text in double quotes for a PlantUML display name.
func plantumlQuote(text string) string {
	return `"` + text + `"`
}

// plantumlText escapes characters PlantUML could reinterpret as Creole syntax.
// Guillemets in case and mixed relationship labels are escaped separately.
func plantumlText(text string) string {
	runes := []rune(text)
	var out strings.Builder
	for i, c := range runes {
		switch {
		case c == '\n':
			out.WriteString(`\n`)
		case strings.ContainsRune(`"#\<>~`, c),
			strings.ContainsRune("*/_-[]", c) && (i > 0 && runes[i-1] == c || i+1 < len(runes) && runes[i+1] == c):
			fmt.Fprintf(&out, "<U+%04X>", c)
		default:
			out.WriteRune(c)
		}
	}
	return out.String()
}

// writeMainframe writes the view frame (§8.2.3.26) as PlantUML's mainframe: the
// frame round the diagram with the name compartment at its top-left corner.
// PlantUML has no corner compartments, so the frame's info contents follow the
// name as further lines of the compartment.
func (w *plantumlWriter) writeMainframe(r *Rendering, b *strings.Builder) {
	if r.Frame == nil {
		return
	}
	lines := []string{"<size:10>//«view»//</size> **" + plantumlText(DisplayText(r.Frame.Name)) + "**"}
	if r.Frame.Type != "" {
		lines[0] += " : " + plantumlText(DisplayText(r.Frame.Type))
	}
	for _, c := range r.Frame.Compartments() {
		for _, line := range c.Lines {
			lines = append(lines, "<size:10>"+plantumlText(line)+"</size>")
		}
	}
	fmt.Fprintf(b, "mainframe %s\n", strings.Join(lines, "\\n"))
}
