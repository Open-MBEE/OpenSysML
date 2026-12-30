package view

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// dotPinSize is the side, in pixels, of the square a node's port is drawn as on
// its border, Cameo's pin.
const dotPinSize = 12

// dotEmptyCell pads a port strip so the pins sit between the corners, a pin's name clear of the next pin.
const dotEmptyCell = `<td width="6"></td>`

// dotPinPts is the type a port's name is set in beside its square.
const dotPinPts = 8

// dotPortEnds is where the routes of the edges meet each port, by port ID, and
// the waypoint they go on to: a route's first waypoint at its source port, its
// last at its target port, and the mean of those for a port several routes meet.
func dotPortEnds(edges []Edge) map[string]routeEnd {
	sums := map[string]routeEnd{}
	counts := map[string]int{}
	meet := func(port string, at, next Point) {
		if port == "" {
			return
		}
		sum := sums[port]
		sums[port] = routeEnd{at: Point{X: sum.at.X + at.X, Y: sum.at.Y + at.Y}, next: Point{X: sum.next.X + next.X, Y: sum.next.Y + next.Y}}
		counts[port]++
	}
	for _, edge := range edges {
		if n := len(edge.Route); n > 1 {
			meet(edge.FromPort, edge.Route[0], edge.Route[1])
			meet(edge.ToPort, edge.Route[n-1], edge.Route[n-2])
		}
	}
	ends := make(map[string]routeEnd, len(sums))
	for port, sum := range sums {
		n := float64(counts[port])
		ends[port] = routeEnd{node: port, at: Point{X: sum.at.X / n, Y: sum.at.Y / n}, next: Point{X: sum.next.X / n, Y: sum.next.Y / n}}
	}
	return ends
}

// pinnedRoute is an edge's route with each end at a drawn pin brought onto the
// pin: an end the pin's box holds stays, one off it — as of a pin several
// routes meet at different points — moves to where the pin's border faces the
// next waypoint, so every route touches the one square.
func (w *dotWriter) pinnedRoute(edge Edge) []Point {
	route := edge.Route
	from, hasFrom := w.pins[edge.FromPort]
	to, hasTo := w.pins[edge.ToPort]
	if hasFrom && edge.FromPort != "" {
		route = append([]Point{from.faces(route[0], route[1])}, route[1:]...)
	}
	if hasTo && edge.ToPort != "" {
		n := len(route)
		route = append(slices.Clone(route[:n-1]), to.faces(route[n-1], route[n-2]))
	}
	authored := edge.Route
	if len(authored) == 2 && w.lines == LinesOrtho && hasFrom && hasTo &&
		authored[0] != authored[1] && straightPinRoute(authored) && (!from.holds(authored[0]) || !to.holds(authored[1])) {
		minLength := math.Hypot(route[1].X-route[0].X, route[1].Y-route[0].Y)
		if aligned := alignPinRoute(authored, from, to, minLength); aligned != nil {
			return aligned
		}
	}
	return route
}

func straightPinRoute(route []Point) bool {
	horizontal, vertical := true, true
	for _, point := range route[1:] {
		horizontal = horizontal && point.Y == route[0].Y
		vertical = vertical && point.X == route[0].X
	}
	return horizontal || vertical
}

// alignPinRoute selects a common lane through both pin boxes, without moving
// either box or changing a waypoint already on that lane.
func alignPinRoute(route []Point, from, to nodeBox, minLength float64) []Point {
	side := leftSide
	if route[0].X == route[1].X {
		side = topSide
	}
	low := max(side.along(from.low), side.along(to.low))
	high := min(side.along(from.high), side.along(to.high))
	if low > high {
		return nil
	}
	at := (low + high) / 2
	end := func(pin nodeBox, authored, next Point) Point {
		if pin.holds(authored) && side.along(authored) == at {
			return authored
		}
		x := side.through(pin.high)
		if side.through(next) < side.through(authored) {
			x = side.through(pin.low)
		}
		if side.across() {
			return Point{X: at, Y: x}
		}
		return Point{X: x, Y: at}
	}
	first, last := end(from, route[0], route[1]), end(to, route[1], route[0])
	delta := side.through(last) - side.through(first)
	if delta == 0 {
		return nil
	}
	if length := math.Abs(delta); length < minLength {
		direction := math.Copysign(1, delta)
		extra := math.Ceil((minLength-length)*2) / 2
		firstExtra := 0.0
		if first != route[0] {
			outer := side.through(from.low)
			if delta < 0 {
				outer = side.through(from.high)
			}
			firstExtra = min(extra, math.Abs(side.through(first)-outer))
		}
		extend := func(p Point, offset float64) Point {
			if side.across() {
				p.Y += offset
			} else {
				p.X += offset
			}
			return p
		}
		extended := extend(last, direction*(extra-firstExtra))
		if !to.holds(extended) || last == route[1] && extended != last {
			return nil
		}
		first, last = extend(first, -direction*firstExtra), extended
	}
	return []Point{first, last}
}

// faces is end when the box holds it, else the point of the box's border on
// the way from its centre toward next; the centre when next is the centre.
func (b nodeBox) faces(end, next Point) Point {
	if b.holds(end) {
		return end
	}
	return b.toward(next)
}

// holds reports whether p lies in the box, its border included.
func (b nodeBox) holds(p Point) bool {
	return p.X >= b.low.X && p.X <= b.high.X && p.Y >= b.low.Y && p.Y <= b.high.Y
}

// placePorts uses stated placement, then route endpoints, then the flow direction.
func (w *dotWriter) placePorts(node *Node, ends map[string]routeEnd, plan *pinPlan) {
	for _, child := range node.Children {
		w.placePorts(child, ends, plan)
	}
	box, ok := w.boxes[node.ID]
	ports := w.ports.of(node)
	if !ok || len(ports) == 0 {
		return
	}
	var free, baselineFree [4][]Port
	var sides [4][]boundarySymbol
	frame, boxed := w.boxes[w.nodes.parents[node.ID]]
	horizontal := w.direction == DirectionLeftRight || w.direction == DirectionRightLeft
	for _, port := range ports {
		end, ok := ends[port.ID]
		switch {
		case port.Geometry.placed() && node.Geometry.placed():
			at := port.Geometry.centre()
			centre := box.centre()
			side := box.nearestSide(at, Point{X: at.X - centre.X, Y: at.Y - centre.Y})
			w.pins[port.ID] = pinBox(box, side, at)
			sides[side] = append(sides[side], boundarySymbol{id: port.ID, box: w.pins[port.ID], at: at, from: at, routed: ok})
		case port.Geometry.placed():
			// The node is boxed round the port: its square stays centred on its Layout.
			at := port.Geometry.centre()
			w.pins[port.ID] = pinAround(Point{X: halfPixel(at.X), Y: halfPixel(at.Y)})
		case ok:
			side := box.pinSide(end.at, end.next)
			w.pins[port.ID] = pinBox(box, side, end.at)
			sides[side] = append(sides[side], boundarySymbol{id: port.ID, box: w.pins[port.ID], at: end.at, from: end.next, routed: true})
		default:
			side := w.portSide(port)
			free[side] = append(free[side], port)
			legacy := dotPortSide(port, w.sources, DirectionTopBottom)
			baselineFree[legacy] = append(baselineFree[legacy], port)
		}
	}
	candidate, failed := spreadPins(box, sides, free, horizontal)
	for id, pin := range candidate {
		w.pins[id] = pin
	}
	if !horizontal {
		return
	}
	baseline, _ := spreadPins(box, sides, baselineFree, false)
	for side := leftSide; side <= bottomSide; side++ {
		var ids []string
		for _, symbol := range sides[side] {
			ids = append(ids, symbol.id)
		}
		for _, port := range free[side] {
			ids = append(ids, port.ID)
			pin := candidate[port.ID]
			if w.lines == LinesOrtho && len(ends) > 0 && boxed && !frame.stated &&
				(!frame.holds(pin.low) || !frame.holds(pin.high)) {
				failed[side] = true
			}
		}
		for _, port := range baselineFree[side] {
			ids = append(ids, port.ID)
		}
		plan.joinSide(ids, failed[side])
	}
	plan.addOwner(baseline, candidate)
}

// pinBox is the box of a pin on side of box that a route meets at end: just
// outside the border, touching it, level with end along the side.
func pinBox(box nodeBox, side boundarySide, end Point) nodeBox {
	border := Point{X: math.Min(math.Max(end.X, box.low.X), box.high.X), Y: math.Min(math.Max(end.Y, box.low.Y), box.high.Y)}
	return box.sideBox(side, pinAround(Point{}), side.along(border), true)
}

// pinLayoutPorts boxes every port member a Layout sizes as the notation's square, on the side of
// its owner's stated box nearest the Layout's centre: the source rectangle gives a place, not a size.
func (w *dotWriter) pinLayoutPorts(node *Node, owner *nodeBox) {
	box, boxed := w.boxes[node.ID]
	if boxed && w.layoutPinned(node) {
		box = w.layoutPinBox(node, owner)
		w.boxes[node.ID] = box
	}
	var stated *nodeBox
	if boxed && box.stated {
		stated = &box
	}
	for _, child := range node.Children {
		w.pinLayoutPorts(child, stated)
	}
}

// layoutPinned reports whether node is a port drawn as a square where its sized Layout puts it:
// not a cluster, which is boxed round its drawn members instead.
func (w *dotWriter) layoutPinned(node *Node) bool {
	cluster := len(node.Children) > 0 && !w.tree
	return !cluster && isPortKind(node.Kind) && node.Geometry.placed() && node.Geometry.HasSize
}

// layoutPinBox is the square of a port a Layout sizes: on the side of owner nearest the Layout's
// centre, level with it, or centred on the Layout when no stated box bounds the owner.
func (w *dotWriter) layoutPinBox(node *Node, owner *nodeBox) nodeBox {
	at := node.Geometry.centre()
	if owner == nil {
		return pinAround(Point{X: halfPixel(at.X), Y: halfPixel(at.Y)})
	}
	centre := owner.centre()
	side := owner.nearestSide(at, Point{X: at.X - centre.X, Y: at.Y - centre.Y})
	w.spread[node.ID] = side
	return pinBox(*owner, side, at)
}

// pinAround is a pin's box centred on a point.
func pinAround(centre Point) nodeBox {
	half := float64(dotPinSize) / 2
	return nodeBox{low: Point{X: centre.X - half, Y: centre.Y - half}, high: Point{X: centre.X + half, Y: centre.Y + half}, stated: true}
}

// pinNode reports whether a port is written as a node of its own: one of a boxed node, drawn on its
// border, or of a cluster, drawn inside it. An unplaced plain node's is a square of its label instead.
func (w *dotWriter) pinNode(node *Node) bool {
	_, boxed := w.boxes[node.ID]
	return boxed || w.clusters[node.ID]
}

// writePins writes the port nodes of a node: small squares, each named beside
// itself in small type, pinned on the node's border where the node is boxed.
func (w *dotWriter) writePins(node *Node, indent string) {
	if !w.pinNode(node) {
		return
	}
	var frame *nodeBox
	if enclosing := w.enclosing[node.ID]; len(enclosing) > 0 {
		if bounds, ok := w.boxes[enclosing[len(enclosing)-1]]; ok {
			frame = &bounds
		}
	}
	for _, port := range w.ports.of(node) {
		attrs := []string{"shape=box"}
		if port.Parameter {
			attrs = append(attrs, "style="+dotQuote("rounded,filled"), dotLabelPrefix+dotQuote(pinArrow(port.Direction, w.pinNodeSide(node, port))))
		} else {
			attrs = append(attrs, `label=""`)
		}
		text := w.ports.pinLabel(port)
		at, positioned := w.pinLabels[port.ID]
		if positioned {
			id := port.ID + ":label"
			pin, font := w.dotPin(at), ""
			if w.snapshot != nil {
				if pos := w.snapshot.nodes[id].Pos; pos != "" {
					pin = "pos=" + dotQuote(strings.TrimSuffix(pos, "!")+"!") + ", pin=true"
				}
				font = ", " + dotFontAttr(w.swimlaneStyle.legacy.skin.font)
			}
			fmt.Fprintf(&w.pinLabelNodes, "  %s [shape=plaintext, style=\"\", width=0, height=0, margin=0, label=%s, fontsize=%d, %s%s];\n",
				dotQuote(id), dotQuote(text), dotPinPts, pin, font)
		} else {
			attrs = append(attrs, "xlabel="+dotQuote(text))
		}
		attrs = append(attrs, "fontsize="+strconv.Itoa(dotPinPts),
			"width="+dotInches(dotPinSize), "height="+dotInches(dotPinSize), "fixedsize=true")
		if w.skin.cameo {
			attrs = append(attrs, "fillcolor="+dotQuote(cameoNoteFill), dotColorAttr(cameoActionLine))
		}
		if accent := semanticAccent(w.labels.dotPalette, "port"); accent != "" {
			attrs = append(attrs, dotFillAttr(modernTint(accent)), dotColorAttr(modernInk(accent)))
		}
		if box, ok := w.pins[port.ID]; ok {
			attrs = append(attrs, w.dotPin(box.centre()))
			if !positioned && text != "" && !w.fallbackPins[port.ID] && w.lines == LinesOrtho && w.routed > 0 &&
				(w.direction == DirectionLeftRight || w.direction == DirectionRightLeft) {
				side := w.pinNodeSide(node, port)
				if !side.across() {
					at := w.placeSidePinLabel(box, side, text, frame)
					attrs = append(attrs, "xlp="+dotQuote(w.dotPoint(at)))
				}
			}
		}
		w.writeDOTNode(port.ID, indent, attrs)
	}
}

// placeSidePinLabel finds room above or below a horizontal pin, trying
// farther out to the side if nearby boxes crowd its lane.
func (w *dotWriter) placeSidePinLabel(pin nodeBox, side boundarySide, text string, frame *nodeBox) Point {
	textWidth, textHeight := dotTextExtent(strings.Split(text, "\n"), dotPinPts)
	width, height := textWidth+2*labelGap, textHeight+2*labelGap
	x, outer := pin.low.X+width/2, pin.high.X+width/2
	if side == leftSide {
		x, outer = pin.high.X-width/2, pin.low.X-width/2
	}
	var obstacles []nodeBox
	inLane := func(box nodeBox) bool {
		return box.low.X < x+width/2 && box.high.X > x-width/2
	}
	add := func(box nodeBox) {
		if inLane(box) || box.low.X < outer+width/2 && box.high.X > outer-width/2 {
			obstacles = append(obstacles, box)
		}
	}
	for id, box := range w.boxes {
		if !w.clusters[id] {
			add(box)
		}
	}
	for _, box := range w.pins {
		add(box)
	}
	for _, box := range w.noteBoxes {
		add(box)
	}
	for i, picture := range w.pictures {
		if picture.Above && w.pictureRefusals[i] == nil {
			add(pictureBox(picture))
		}
	}
	outerObstacles := slices.Clone(obstacles)
	for _, box := range w.pinLabelBoxes {
		add(box)
	}
	slices.SortFunc(obstacles, func(a, b nodeBox) int { return cmp.Compare(a.low.Y, b.low.Y) })
	below := pin.high.Y
	for _, box := range obstacles {
		if inLane(box) && below < box.high.Y && below+height > box.low.Y {
			below = box.high.Y
		}
	}
	slices.SortFunc(obstacles, func(a, b nodeBox) int { return cmp.Compare(b.high.Y, a.high.Y) })
	above := pin.low.Y
	for _, box := range obstacles {
		if inLane(box) && above > box.low.Y && above-height < box.high.Y {
			above = box.low.Y
		}
	}
	upper, lower := Point{X: x, Y: above - height/2}, Point{X: x, Y: below + height/2}
	onCanvas := func(at Point) float64 {
		c := w.canvas
		if c == nil || !c.HasSize {
			return 0
		}
		b := labelBox(at, width, height)
		insideWidth := width - math.Max(0, -b.low.X) - math.Max(0, b.high.X-c.Width)
		insideHeight := height - math.Max(0, -b.low.Y) - math.Max(0, b.high.Y-c.Height)
		return math.Max(0, insideWidth) * math.Max(0, insideHeight)
	}
	inFrame := func(at Point) float64 {
		if frame == nil {
			return 0
		}
		label := labelBox(at, textWidth, textHeight)
		if frame.holds(label.low) && frame.holds(label.high) {
			return 0
		}
		return math.Min(0, label.overlap(*frame)-textWidth*textHeight)
	}
	compareCoverage := func(a, b Point) int {
		return cmp.Or(cmp.Compare(onCanvas(a), onCanvas(b)), cmp.Compare(inFrame(a), inFrame(b)))
	}
	at, displaced := lower, below > pin.high.Y
	preference := compareCoverage(upper, lower)
	if preference > 0 || preference == 0 && pin.low.Y-above < below-pin.high.Y {
		at, displaced = upper, above < pin.low.Y
	}
	if displaced || inFrame(at) < 0 {
		centre := pin.centre()
		found := false
		const labelSpacing = 0.25
		offset := textHeight/2 + labelGap/2
		offsets := []float64{0, offset, -offset, height / 2, -height / 2}
		ideal := centre.Y
		if frame != nil {
			top, bottom := frame.low.Y+textHeight/2, frame.high.Y-textHeight/2
			for _, neighbor := range w.pins {
				c := neighbor.centre()
				if centerline := c.X == centre.X; !centerline || c.Y < frame.low.Y || c.Y > frame.high.Y {
					continue
				}
				if c.Y < centre.Y {
					top += textHeight + labelSpacing
				} else if c.Y > centre.Y {
					bottom -= textHeight + labelSpacing
				}
			}
			if top <= bottom {
				ideal = math.Max(top, math.Min(ideal, bottom))
				offsets = append(offsets, ideal-centre.Y)
			}
		}
		nearby := make([]nodeBox, 0, len(w.pinLabelBoxes))
		for _, prior := range w.pinLabelBoxes {
			w, h := prior.size()
			prior = labelBox(prior.centre(), w-2*labelGap, h-2*labelGap)
			if prior.low.X >= outer+textWidth/2 || prior.high.X <= outer-textWidth/2 {
				continue
			}
			nearby = append(nearby, prior)
			offsets = append(offsets, prior.high.Y+textHeight/2+labelSpacing-centre.Y, prior.low.Y-textHeight/2-labelSpacing-centre.Y)
		}
		slices.SortStableFunc(offsets, func(a, b float64) int {
			a, b = centre.Y+a, centre.Y+b
			if c := cmp.Compare(math.Abs(a-ideal), math.Abs(b-ideal)); c != 0 || frame == nil {
				return c
			}
			middle := frame.centre().Y
			return cmp.Compare(math.Abs(a-middle), math.Abs(b-middle))
		})
		for _, d := range offsets {
			if math.Abs(d) > height/2 {
				continue
			}
			candidate := Point{X: outer, Y: centre.Y + d}
			bounds := labelBox(candidate, width, height)
			if side == leftSide {
				bounds.high.X = pin.low.X
			} else {
				bounds.low.X = pin.high.X
			}
			coverage := compareCoverage(candidate, at)
			label := labelBox(candidate, textWidth, textHeight)
			if (coverage > 0 || coverage == 0 && !found) &&
				!slices.ContainsFunc(outerObstacles, func(box nodeBox) bool { return bounds.overlap(box) > 0 }) &&
				!slices.ContainsFunc(nearby, func(box nodeBox) bool { return label.overlap(box) > 0 }) &&
				!w.routeCoversPinLabel(label) {
				at, found = candidate, true
			}
		}
	}
	w.pinLabelBoxes = append(w.pinLabelBoxes, labelBox(at, width, height))
	return at
}

func (w *dotWriter) routeCoversPinLabel(bounds nodeBox) bool {
	for _, edge := range w.edges {
		if len(edge.Route) < 2 {
			continue
		}
		route := w.pinnedRoute(edge)
		for i := 1; i < len(route); i++ {
			if bounds.crossing(route[i-1], route[i]) > 0 {
				return true
			}
		}
	}
	return false
}

// pinNodeSide is the side of its node a pin node sits on: the one its box is
// nearest when both are placed, else the left for an input, the right for any
// other, where the Pilot's figures set them.
func (w *dotWriter) pinNodeSide(node *Node, port Port) boundarySide {
	if box, ok := w.pins[port.ID]; ok {
		if owner, ok := w.boxes[node.ID]; ok {
			return owner.nearestSide(box.centre(), Point{X: box.centre().X - owner.centre().X, Y: box.centre().Y - owner.centre().Y})
		}
	}
	if port.Direction == PortIn {
		return leftSide
	}
	return rightSide
}

func (w *dotWriter) portSide(port Port) boundarySide {
	return dotPortSide(port, w.sources, w.direction)
}

func dotPortSide(port Port, sources map[string]bool, direction Direction) boundarySide {
	entry, exit := topSide, bottomSide
	switch direction {
	case DirectionBottomTop:
		entry, exit = bottomSide, topSide
	case DirectionLeftRight:
		entry, exit = leftSide, rightSide
	case DirectionRightLeft:
		entry, exit = rightSide, leftSide
	}
	if port.Direction == PortOut || port.Direction == PortUndirected && sources[port.ID] {
		return exit
	}
	return entry
}

// dotPinnedAttributes puts inferred pins around the boxed body of an unplaced node's label.
func (w *dotWriter) dotPinnedAttributes(node *Node, label string) []string {
	var sides [4][]Port
	for _, port := range w.ports.of(node) {
		side := w.portSide(port)
		sides[side] = append(sides[side], port)
	}
	body := strings.TrimSuffix(strings.TrimPrefix(label, "label=<"), ">")
	box := []string{`border="1"`, `cellborder="0"`, `cellspacing="0"`, `cellpadding="6"`, "bgcolor=" + dotQuote(w.boxFill(node))}
	if w.skin.rounded(node.Kind) {
		box = append(box, `style="rounded"`)
	}
	content := fmt.Sprintf(`<table %s><tr><td>%s</td></tr></table>`, strings.Join(box, " "), body)
	var rows string
	if w.direction == DirectionLeftRight || w.direction == DirectionRightLeft {
		rows = w.dotPinColumns(sides[leftSide], sides[rightSide], content)
	} else {
		columns := 3*max(len(sides[topSide]), len(sides[bottomSide])) + 1
		rows = w.dotPinRow(sides[topSide], columns) + fmt.Sprintf(`<tr><td colspan="%d">%s</td></tr>`, columns, content) + w.dotPinRow(sides[bottomSide], columns)
	}
	// The box's table takes the fill: a filled node would paint the pin rows too.
	attrs := append([]string{"shape=plain", "style=solid"}, w.fillAttributes(node)...)
	return append(attrs, `label=<<table border="0" cellborder="0" cellspacing="0" cellpadding="0">`+rows+`</table>>`)
}

// dotPinRow is one row of pins on a box's outer edge: a spacer cell, then for
// each port its bordered square, its name and a spacer, the spacers sharing
// the width the box leaves over; "" for no ports.
func (w *dotWriter) dotPinRow(ports []Port, columns int) string {
	if len(ports) == 0 {
		return ""
	}
	cells := []string{dotEmptyCell}
	for _, port := range ports {
		pin, name := w.dotPinCells(port)
		cells = append(cells, pin, name, dotEmptyCell)
	}
	for len(cells) < columns {
		cells = append(cells, dotEmptyCell)
	}
	return "<tr>" + strings.Join(cells, "") + "</tr>"
}

func (w *dotWriter) dotPinColumns(left, right []Port, content string) string {
	count := max(1, len(left), len(right))
	var rows strings.Builder
	for i := range count {
		rows.WriteString("<tr>")
		if i < len(left) {
			pin, name := w.dotPinCells(left[i])
			rows.WriteString(dotSidePinCell(pin) + name)
		} else {
			rows.WriteString("<td></td><td></td>")
		}
		if i == 0 {
			fmt.Fprintf(&rows, `<td rowspan="%d">%s</td>`, count, content)
		}
		if i < len(right) {
			pin, name := w.dotPinCells(right[i])
			rows.WriteString(name + dotSidePinCell(pin))
		} else {
			rows.WriteString("<td></td><td></td>")
		}
		rows.WriteString("</tr>")
	}
	return rows.String()
}

// dotSidePinCell keeps a square from stretching to the height of the body row.
func dotSidePinCell(pin string) string {
	return `<td><table border="0" cellborder="0" cellspacing="0" cellpadding="0"><tr>` + pin + `</tr></table></td>`
}

func (w *dotWriter) dotPinCells(port Port) (pin, name string) {
	pin = fmt.Sprintf(`<td port=%s border="1"%s fixedsize="true" width="%d" height="%d" bgcolor=%s>%s</td>`,
		dotQuote(port.ID), dotPinStyle(port), dotPinSize-2, dotPinSize-2, dotQuote(w.pinFill()), w.pinArrowCell(port))
	name = fmt.Sprintf(`<td align="left">%s</td>`, w.labels.sized(w.labels.size(), dotPinPts, dotEscape(w.ports.pinLabel(port))))
	return pin, name
}

// dotPinStyle rounds the cell of a parameter pin, as the notation draws one; a
// part's port keeps its square.
func dotPinStyle(port Port) string {
	if port.Parameter {
		return ` style="rounded"`
	}
	return ""
}

// pinArrowCell is the direction glyph of a parameter pin in a node label.
func (w *dotWriter) pinArrowCell(port Port) string {
	if !port.Parameter {
		return ""
	}
	arrow := pinArrow(port.Direction, w.portSide(port))
	if arrow == "" {
		return ""
	}
	return fmt.Sprintf(`<font point-size="%d">%s</font>`, dotPinArrowPts, arrow)
}

// dotPinArrowPts is the type size of the direction arrow inside a pin.
const dotPinArrowPts = 7

// pinFill is the fill of a pin's square: white, Cameo's note fill in its skin.
func (w *dotWriter) pinFill() string {
	if accent := semanticAccent(w.labels.dotPalette, "port"); accent != "" {
		return modernTint(accent)
	}
	if w.skin.cameo {
		return cameoNoteFill
	}
	return "white"
}

// portEnd is the DOT endpoint of an edge at a node's port: the pin node when the
// port is written as one, else the node's label cell; "" for no port, and for a
// port of a node the DOT declares none for, whose pins and cells it writes neither.
func (w *dotWriter) portEnd(node, port string) string {
	owner, ok := w.ported[port]
	if port == "" || !ok || !w.draws(owner.ID) {
		return ""
	}
	if w.pinNode(owner) {
		return dotQuote(port)
	}
	return dotQuote(node) + ":" + dotQuote(port)
}

// collectPorts records the node each port belongs to, by port ID.
func (w *dotWriter) collectPorts(nodes []*Node) {
	for _, node := range nodes {
		for _, port := range w.ports.of(node) {
			w.ported[port.ID] = node
		}
		w.collectPorts(node.Children)
	}
}
