package view

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view/route"
)

func (w *dotWriter) clearBorderPoint(box nodeBox, point Point) (Point, bool) {
	obstacles := w.drawnBoxes()
	for held := range w.held {
		obstacles = append(obstacles, nodeBox{low: held, high: held})
	}
	if clearOf(obstacles, point) {
		return point, true
	}
	best, found := point, false
	try := func(start, end Point) {
		p, ok := start, clearOf(obstacles, start)
		if !ok {
			p, ok = clearAlong(obstacles, start, end)
		}
		if ok && (!found || nearer(p, best, point)) {
			best, found = p, true
		}
	}
	if point.X == box.low.X || point.X == box.high.X {
		try(point, Point{X: point.X, Y: box.low.Y})
		try(point, Point{X: point.X, Y: box.high.Y})
	}
	if point.Y == box.low.Y || point.Y == box.high.Y {
		try(point, Point{X: box.low.X, Y: point.Y})
		try(point, Point{X: box.high.X, Y: point.Y})
	}
	if found {
		return best, true
	}
	for _, x := range [2]float64{box.low.X, box.high.X} {
		if start := (Point{X: x, Y: point.Y}); start != point {
			try(start, Point{X: x, Y: box.low.Y})
			try(start, Point{X: x, Y: box.high.Y})
		}
	}
	for _, y := range [2]float64{box.low.Y, box.high.Y} {
		if start := (Point{X: point.X, Y: y}); start != point {
			try(start, Point{X: box.low.X, Y: y})
			try(start, Point{X: box.high.X, Y: y})
		}
	}
	return best, found
}

// arranged is r laid out and routed for the orthogonal DOT form, with the
// notices to write: every node is given the box the layout settled it in and
// every edge the route libavoid found, so the writer's positioned path writes
// pin nodes and stated edge positions and Graphviz only draws. The layout is
// Graphviz's layered one when a dot is found, the grid otherwise. A rendering
// the model positions, a tree (whose edges meet no port) and a build with no
// router keep Graphviz routing them, as the other routings do.
func (r *Rendering) arranged(ctx context.Context, options Options, direction Direction) (*Rendering, []string, error) {
	return r.arrangeOrtho(ctx, options, direction, nil)
}

func (r *Rendering) arrangeOrtho(ctx context.Context, options Options, direction Direction, layeredErr error) (*Rendering, []string, error) {
	if r.Kind == KindTree || len(r.Edges) == 0 || placeRendering(r).positioned() {
		return r, nil, nil
	}
	a, notices := r.orthoLayout(ctx, options, direction, layeredErr)
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	edges, err := a.routeEdges(r, nil)
	if err != nil {
		return nil, nil, err
	}
	if a.unrouted {
		return r, []string{"lines ortho routed by Graphviz, which ignores port positions: this build has no router"}, nil
	}
	return a.positionedRendering(r, edges), notices, nil
}

func (r *Rendering) orthoLayout(ctx context.Context, options Options, direction Direction, layeredErr error) (arranger, []string) {
	skin := skinOf(options.Style)
	labels := labelsOf(r.Roots, skin.cameo, nil, r.Shown)
	labels.skin = skin
	if skin.modern() {
		labels.nested = r.nestedFeatures()
		labels.dotPalette = options.Palette
		if labels.dotPalette == "" {
			labels.dotPalette = PaletteOkabeIto
		}
	}
	a := newArranger(labels, r.portViewOver(options.Ports, r.Edges))
	sources := map[string]bool{}
	for _, edge := range r.Edges {
		if edge.FromPort != "" {
			sources[edge.FromPort] = true
		}
	}
	a.side = func(port Port) route.Side {
		return [...]route.Side{leftSide: route.West, rightSide: route.East, topSide: route.North, bottomSide: route.South}[dotPortSide(port, sources, direction)]
	}
	a.pixelPins = true
	a.foregroundNotes = func(candidate *Rendering) []drawioBox {
		w := newDOTWriter(candidate, options, true)
		_, over := w.noteLayers()
		var notes []drawioBox
		for _, i := range over {
			if note := w.notes[i]; note.HasSize {
				notes = append(notes, drawioBox{X: note.X, Y: note.Y, Width: note.Width, Height: note.Height})
			}
		}
		return notes
	}
	if skin.modern() {
		a.headerInlets = a.topContainerInlets(r)
	}
	a.portRoom = func(port Port) float64 {
		return dotPinSize + dotPinLabelWidth(a.ports.pinLabel(port)) + 2*dotMarginWidth
	}
	var notices []string
	if layeredErr == nil {
		a.positions, layeredErr = r.layeredContext(ctx, &a, direction, false)
	}
	if ctx.Err() != nil {
		return a, nil
	}
	if layeredErr != nil {
		notices = append(notices, fmt.Sprintf("lines ortho laid out on a grid, not layered: %v", layeredErr))
	}
	a.layout(r)
	return a, notices
}

func (a *arranger) topContainerInlets(r *Rendering) map[string]int {
	top := map[string]int{}
	tree := r.nodeTree()
	for _, edge := range r.Edges {
		for _, end := range [][3]string{{edge.From, edge.FromPort, edge.To}, {edge.To, edge.ToPort, edge.From}} {
			owner := tree.nodes[end[0]]
			if owner == nil || end[1] == "" || end[0] == end[2] || !tree.within(end[0], end[2]) {
				continue
			}
			ports := a.ports.of(owner)
			for _, pin := range ports {
				if pin.ID == end[1] && !pin.Geometry.placed() && a.portSide(pin) == route.North {
					top[owner.ID] = 0
					for _, peer := range ports {
						if a.portSide(peer) == route.North {
							top[owner.ID]++
						}
					}
					break
				}
			}
		}
	}
	return top
}

func (a *arranger) positionedRendering(r *Rendering, edges []Edge) *Rendering {
	out := r.Clone()
	out.Edges = edges
	var place func(nodes []*Node)
	place = func(nodes []*Node) {
		for _, node := range nodes {
			if box, ok := a.boxes[node.ID]; ok {
				// A Layout that only folds or hides keeps doing so where the box puts the
				// node. A port drawn as a node of its own keeps the box its label fits, as
				// the unpositioned form draws it: a sized one would be a pin on its owner.
				placed := Geometry{X: box.X, Y: box.Y, Width: box.Width, Height: box.Height, HasSize: !isPortKind(node.Kind)}
				if g := node.Geometry; g != nil {
					placed.Collapsed, placed.Hidden = g.Collapsed, g.Hidden
				}
				node.Geometry = &placed
			}
			place(node.Children)
		}
	}
	place(out.Roots)
	return out
}

type orthoLabelID struct {
	pin  string
	edge int
	end  labelEnd
}

type blockedOrthoLabels []orthoLabel

func (b blockedOrthoLabels) fewerThan(other blockedOrthoLabels) bool {
	return len(b) < len(other) && b.containedIn(other)
}

func (b blockedOrthoLabels) containedIn(other blockedOrthoLabels) bool {
	for _, label := range b {
		if !slices.ContainsFunc(other, func(other orthoLabel) bool { return label.orthoLabelID == other.orthoLabelID }) {
			return false
		}
	}
	return true
}

func (b blockedOrthoLabels) texts() []string {
	texts := make([]string, 0, len(b))
	for _, label := range b {
		texts = append(texts, label.text)
	}
	return texts
}

func (w *dotWriter) prepareOrthoLabels(edges []Edge) blockedOrthoLabels {
	if w.lines != LinesOrtho || !w.placement.positioned() {
		return nil
	}
	w.orthoLabels = make(map[int][3]Point)
	w.pinLabels = make(map[string]Point)
	w.initLabelPlacer(edges)
	canvas := w.canvasLabelBounds()
	labels := w.pinOrthoLabels(canvas, w.anchorRunSegments(edges))
	obstacles := w.labelObstacles()
	for i, edge := range edges {
		if len(edge.Route) >= 2 {
			labels = append(labels, w.edgeOrthoLabels(i, edge, canvas, obstacles)...)
		}
	}
	return w.seatOrthoLabels(labels)
}

// anchorRunSegments are the cleared boxes around every segment of an edge that ends at a header pin.
func (w *dotWriter) anchorRunSegments(edges []Edge) []nodeBox {
	var anchorSegments []nodeBox
	for i, edge := range edges {
		if _, header := w.headerPins[i]; !header {
			continue
		}
		path := w.pinnedRoute(edge)
		for j := 1; j < len(path); j++ {
			a, b := path[j-1], path[j]
			anchorSegments = append(anchorSegments, anchorExpandedBox(nodeBox{
				low:  Point{X: min(a.X, b.X), Y: min(a.Y, b.Y)},
				high: Point{X: max(a.X, b.X), Y: max(a.Y, b.Y)},
			}, anchorRunClearance+w.edgeStroke(edge)/2))
		}
	}
	return anchorSegments
}

// labelObstacles are the drawn boxes and the stroked boxes of every routed segment.
func (w *dotWriter) labelObstacles() []nodeBox {
	obstacles := w.drawnBoxes()
	for i, segment := range w.segments {
		a, b := segment[0], segment[1]
		half := w.segmentStrokes[i] / 2
		obstacles = append(obstacles, nodeBox{
			low:  Point{X: min(a.X, b.X) - half, Y: min(a.Y, b.Y) - half},
			high: Point{X: max(a.X, b.X) + half, Y: max(a.Y, b.Y) + half},
		})
	}
	return obstacles
}

// addLabelSpots appends each point where the label fits inside its bounds and covers nothing in the region.
func (w *dotWriter) addLabelSpots(label *orthoLabel, points []Point, seen map[Point]bool, region nodeBox, bounds ...nodeBox) {
	for _, point := range points {
		point = Point{X: math.Round(point.X*10) / 10, Y: math.Round(point.Y*10) / 10}
		if seen[point] {
			continue
		}
		box := labelBox(point, label.width, label.height)
		padded := labelBox(point, label.width+labelGap, label.height+labelGap)
		if slices.ContainsFunc(bounds, func(bound nodeBox) bool { return !bound.encloses(padded) }) {
			continue
		}
		area, lines := w.labelCoverIn(box, region)
		if area == 0 && lines == 0 {
			seen[point] = true
			label.spots = append(label.spots, orthoLabelSpot{point, box, padded})
		}
	}
}

// pinOrthoLabels are the labels of the drawn pins, each with the spots open to it.
func (w *dotWriter) pinOrthoLabels(canvas nodeBox, anchorSegments []nodeBox) []orthoLabel {
	var labels []orthoLabel
	for _, id := range slices.Sorted(maps.Keys(w.pins)) {
		node := w.ported[id]
		if node == nil || w.omitted[node.ID] {
			continue
		}
		for _, port := range w.ports.of(node) {
			if port.ID != id {
				continue
			}
			if text := w.ports.pinLabel(port); text != "" {
				labels = append(labels, w.pinOrthoLabel(node, port, text, canvas, anchorSegments))
			}
			break
		}
	}
	return labels
}

// pinOrthoLabel is the label of one pin with the spots open to it inside the pin node's enclosing boxes.
func (w *dotWriter) pinOrthoLabel(node *Node, port Port, text string, canvas nodeBox, anchorSegments []nodeBox) orthoLabel {
	id := port.ID
	width := dotPinLabelWidth(text)
	height := max(dotPinPts*dotLineEm, dotLineHeight(dotPinPts))
	points := w.pinLabelSpots(node, port, width, height)
	label := orthoLabel{
		orthoLabelID: orthoLabelID{pin: id},
		pinSide:      pinLabelSide{node.ID, w.pinNodeSide(node, port)},
		pinRoom:      labelBox(w.pins[id].centre(), 2*width+3*dotPinSize, 2*height+3*dotPinSize),
		text:         text, width: width, height: height, first: labelBox(points[0], width, height),
	}
	stripped := w.stated != nil && !w.stated[node.ID]
	var bounds []nodeBox
	for _, owner := range w.enclosing[node.ID] {
		if box, ok := w.boxes[owner]; ok && !(stripped && w.stated[owner]) {
			bounds = append(bounds, box)
		}
	}
	region := canvas
	if stripped {
		region = w.stripLabelBounds
	}
	w.addLabelSpots(&label, points, make(map[Point]bool), region, bounds...)
	label.preferClear(func(box nodeBox) bool {
		return !slices.ContainsFunc(anchorSegments, func(segment nodeBox) bool { return box.overlap(segment) > 0 })
	})
	return label
}

// edgeOrthoLabels are the middle and end labels of one routed edge, each with the spots open to it.
func (w *dotWriter) edgeOrthoLabels(i int, edge Edge, canvas nodeBox, obstacles []nodeBox) []orthoLabel {
	var labels []orthoLabel
	from, label, to := w.edgeTexts(edge)
	path := w.pinnedRoute(edge)
	gap := max(labelGap, w.edgeStroke(edge)/2+1)
	_, header := w.headerPins[i]
	if header {
		gap = anchorRunClearance + w.edgeStroke(edge)/2 + 1
	}
	bounds := w.edgeLabelBounds(edge)
	for end, text := range [3]string{label, from, to} {
		if text == "" {
			continue
		}
		pts := w.edgePts(edge)
		width, height := dotTextExtent(strings.Split(text, "\n"), pts)
		spots := func(width, height float64) []Point {
			if end == int(labelMid) {
				return allMidCandidates(path, width, height, gap)
			}
			return slices.Concat(endCandidates(path, width, height, labelEnd(end), gap)...)
		}
		points := spots(width, height)
		nominalWidth, nominalHeight := width, height
		for _, line := range strings.Split(text, "\n") {
			width = max(width, dotTextWidth(line, pts, false))
		}
		height = max(height, float64(strings.Count(text, "\n")+1)*dotLineHeight(pts))
		label := orthoLabel{orthoLabelID: orthoLabelID{edge: i, end: labelEnd(end)}, text: text, width: width, height: height, first: labelBox(points[0], width, height)}
		seen := make(map[Point]bool)
		w.placer.bounds = bounds
		w.addLabelSpots(&label, points, seen, canvas)
		w.placer.bounds = nodeBox{}
		w.addLabelSpots(&label, points, seen, canvas)
		w.addLabelSpots(&label, spots(width, height), seen, canvas)
		if end == int(labelMid) && len(label.spots) == 0 {
			w.addLabelSpots(&label, routeGapSpots(path, obstacles, nominalWidth, nominalHeight, width, height, gap), seen, canvas)
		}
		if header {
			label.preferClear(w.clearAnchorLabel)
		}
		labels = append(labels, label)
	}
	return labels
}

// seatOrthoLabels records the spot each label was fitted to and returns the labels left without one.
func (w *dotWriter) seatOrthoLabels(labels []orthoLabel) blockedOrthoLabels {
	var blocked blockedOrthoLabels
	for i, spot := range fitOrthoLabelSides(labels) {
		label := labels[i]
		if spot == nil {
			blocked = append(blocked, label)
			continue
		}
		if label.pin != "" {
			w.pinLabels[label.pin] = spot.point
		} else {
			at := w.orthoLabels[label.edge]
			at[label.end] = spot.point
			w.orthoLabels[label.edge] = at
		}
		w.placer.placed = append(w.placer.placed, spot.padded)
	}
	return blocked
}

func (w *dotWriter) clearAnchorLabel(box nodeBox) bool {
	box = anchorExpandedBox(box, anchorRunClearance)
	for id, cluster := range w.boxes {
		if w.clusters[id] && !w.omitted[id] && box.overlap(cluster) > 0 && !cluster.encloses(box) {
			return false
		}
	}
	for i, segment := range w.segments {
		margin := anchorExpandedBox(box, w.segmentStrokes[i]/2)
		if margin.crossing(segment[0], segment[1]) > 0 {
			return false
		}
	}
	return true
}

func (w *dotWriter) edgeLabelBounds(edge Edge) nodeBox {
	for _, id := range slices.Backward(w.enclosing[edge.From]) {
		if slices.Contains(w.enclosing[edge.To], id) {
			return w.boxes[id]
		}
	}
	return nodeBox{}
}

func (w *dotWriter) placeBlockedEdgeLabels(edges []Edge, blocked blockedOrthoLabels) {
	legacy := labelPlacer{
		cover: func(box nodeBox) (float64, float64) {
			return w.labelCoverage(box, w.canvasLabelBounds(), false)
		},
	}
	for _, label := range blocked {
		if label.pin != "" {
			continue
		}
		if legacy.placed == nil {
			legacy.placed = slices.Clone(w.placer.placed)
		}
		edge := edges[label.edge]
		path := w.pinnedRoute(edge)
		nominalWidth, nominalHeight := dotTextExtent([]string{label.text}, w.edgePts(edge))
		groups := labelCandidateGroups(path, nominalWidth, nominalHeight, label.end)
		baseline := legacy
		baseline.placed = slices.Clip(legacy.placed)
		original := baseline.choose(groups, nominalWidth, nominalHeight)
		width, height := label.width+labelGap, label.height+labelGap
		free := func(at Point) bool {
			area, lines := w.labelCoverage(labelBox(at, label.width, label.height), nodeBox{}, true)
			box := labelBox(at, width, height)
			return area == 0 && lines == 0 && !slices.ContainsFunc(legacy.placed, func(other nodeBox) bool {
				return box.overlap(other) > 0
			})
		}
		groups = fallbackLabelCandidates(groups, path, w.edgeLabelBounds(edge), width, height, w.edgeStroke(edge), original, free)
		at := legacy.choose(groups, width, height)
		box := legacy.placed[len(legacy.placed)-1]
		if canvas := w.canvasLabelBounds(); canvas == (nodeBox{}) || canvas.encloses(box) {
			w.placer.placed = append(w.placer.placed, box)
		}
		positions := w.orthoLabels[label.edge]
		positions[label.end] = at
		w.orthoLabels[label.edge] = positions
	}
}

func fallbackLabelCandidates(groups [][]Point, path []Point, bounds nodeBox, width, height, stroke float64, baseline Point, free func(Point) bool) [][]Point {
	clamp := func(at Point) Point { return clampLabel(at, bounds, width, height) }
	clearsRoute := func(at Point) bool { return labelClearsRoute(at, path, width-labelGap+stroke, height-labelGap+stroke) }
	var clearClamped, clearOriginal, clamped, unobstructedClamped [][]Point
	for _, group := range groups {
		var projected, original, all, open []Point
		for _, at := range group {
			point := clamp(at)
			all = append(all, point)
			if clearsRoute(point) {
				projected = append(projected, point)
				if free(point) {
					open = append(open, point)
				}
			}
			if clearsRoute(at) {
				original = append(original, at)
			}
		}
		if len(projected) != 0 {
			clearClamped = append(clearClamped, projected)
		}
		if len(original) != 0 {
			clearOriginal = append(clearOriginal, original)
		}
		if len(open) != 0 {
			unobstructedClamped = append(unobstructedClamped, open)
		}
		clamped = append(clamped, all)
	}
	if len(unobstructedClamped) != 0 {
		return unobstructedClamped
	}
	if clamp(baseline) != baseline && free(baseline) {
		return [][]Point{{baseline}}
	}
	if len(clearClamped) != 0 {
		return clearClamped
	}
	if len(clearOriginal) != 0 {
		return clearOriginal
	}
	return clamped
}

// clampLabel moves a label centre inside the bounds on each axis the label fits.
func clampLabel(at Point, bounds nodeBox, width, height float64) Point {
	if bounds.high.X-bounds.low.X >= width {
		at.X = max(bounds.low.X+width/2, min(at.X, bounds.high.X-width/2))
	}
	if bounds.high.Y-bounds.low.Y >= height {
		at.Y = max(bounds.low.Y+height/2, min(at.Y, bounds.high.Y-height/2))
	}
	return at
}

// labelClearsRoute reports whether a label box of the given size at a point crosses no segment of the route.
func labelClearsRoute(at Point, path []Point, width, height float64) bool {
	box := labelBox(at, width, height)
	for i := 1; i < len(path); i++ {
		if box.crossing(path[i-1], path[i]) > 0 {
			return false
		}
	}
	return true
}

func routeGapSpots(path []Point, obstacles []nodeBox, nominalWidth, nominalHeight, width, height, gap float64) []Point {
	var spots []Point
	for i := 1; i < len(path); i++ {
		a, b := path[i-1], path[i]
		if a == b {
			continue
		}
		for _, side := range []float64{-1, 1} {
			spots = segmentGapSpots(spots, a, b, side, obstacles, nominalWidth, nominalHeight, width, height, gap)
		}
	}
	return spots
}

// segmentGapSpots appends the spots beside one route segment that sit just past each obstacle on the given side.
func segmentGapSpots(spots []Point, a, b Point, side float64, obstacles []nodeBox, nominalWidth, nominalHeight, width, height, gap float64) []Point {
	for _, box := range obstacles {
		if a.Y == b.Y {
			y := a.Y + side*(nominalHeight/2+gap)
			if y+height/2 >= box.low.Y && y-height/2 <= box.high.Y {
				for _, x := range []float64{box.low.X - width/2 - 0.25, box.high.X + width/2 + 0.25} {
					spots = append(spots, Point{X: max(min(a.X, b.X), min(max(a.X, b.X), x)), Y: y})
				}
			}
		} else if a.X == b.X {
			x := a.X + side*(nominalWidth/2+gap)
			if x+width/2 >= box.low.X && x-width/2 <= box.high.X {
				for _, y := range []float64{box.low.Y - height/2 - 0.25, box.high.Y + height/2 + 0.25} {
					spots = append(spots, Point{X: x, Y: max(min(a.Y, b.Y), min(max(a.Y, b.Y), y))})
				}
			}
		}
	}
	return spots
}

type orthoLabel struct {
	orthoLabelID
	pinSide       pinLabelSide
	pinRoom       nodeBox
	text          string
	width, height float64
	spots         []orthoLabelSpot
	first         nodeBox
}

func (l *orthoLabel) preferClear(free func(nodeBox) bool) {
	var spots []orthoLabelSpot
	for _, spot := range l.spots {
		if free(spot.box) {
			spots = append(spots, spot)
		}
	}
	if len(spots) != 0 {
		l.spots = spots
	}
}

type pinLabelSide struct {
	node string
	side boundarySide
}

func fitOrthoLabelSides(labels []orthoLabel) []*orthoLabelSpot {
	spots := fitOrthoLabels(labels)
	fallback := make(map[pinLabelSide]bool)
	var bySide map[pinLabelSide][]int
	for {
		var pending []pinLabelSide
		for i, label := range labels {
			if label.pin != "" && spots[i] == nil && !fallback[label.pinSide] {
				fallback[label.pinSide] = true
				pending = append(pending, label.pinSide)
			}
		}
		if len(pending) == 0 {
			return spots
		}
		if bySide == nil {
			bySide = pinLabelsBySide(labels)
		}
		spreadFallback(labels, bySide, fallback, pending)
		remaining := slices.Clone(labels)
		for i, label := range remaining {
			if label.pin != "" && fallback[label.pinSide] {
				remaining[i].spots = nil
			}
		}
		spots = fitOrthoLabels(remaining)
	}
}

// pinLabelsBySide indexes the pin labels by the node side they sit on.
func pinLabelsBySide(labels []orthoLabel) map[pinLabelSide][]int {
	bySide := make(map[pinLabelSide][]int)
	for i, label := range labels {
		if label.pin != "" {
			bySide[label.pinSide] = append(bySide[label.pinSide], i)
		}
	}
	return bySide
}

// spreadFallback marks every side whose pin labels crowd a side already falling back, transitively.
func spreadFallback(labels []orthoLabel, bySide map[pinLabelSide][]int, fallback map[pinLabelSide]bool, pending []pinLabelSide) {
	for len(pending) != 0 {
		side := pending[0]
		pending = pending[1:]
		// Automatic labels can also crowd an adjacent side, including one across the same wire.
		for _, member := range bySide[side] {
			for _, neighbor := range labels {
				if neighbor.pin != "" && !fallback[neighbor.pinSide] && labels[member].pinRoom.overlap(neighbor.pinRoom) > 0 {
					fallback[neighbor.pinSide] = true
					pending = append(pending, neighbor.pinSide)
				}
			}
		}
	}
}

type orthoLabelSpot struct {
	point       Point
	box, padded nodeBox
}

func fitOrthoLabels(labels []orthoLabel) []*orthoLabelSpot {
	fit := &orthoLabelFit{labels: labels, placed: make([]*orthoLabelSpot, len(labels)), budget: 8192}
	var pending []int
	for i, label := range labels {
		if len(label.spots) == 0 {
			continue
		}
		fit.available++
		pending = append(pending, i)
		for j := range label.spots {
			spot := &label.spots[j]
			if fit.free(spot) {
				fit.placed[i] = spot
				break
			}
		}
	}
	if !slices.Contains(fit.placed, nil) {
		return fit.placed
	}
	fit.best = slices.Clone(fit.placed)
	for _, spot := range fit.best {
		if spot != nil {
			fit.bestCount++
		}
	}
	if fit.bestCount == fit.available {
		return fit.best
	}

	fit.required = slices.Clone(fit.best)
	for i := range fit.placed {
		fit.placed[i] = nil
	}
	fit.search(pending, 0)
	return fit.best
}

// orthoLabelFit is one search for the placement that seats the most labels within a step budget.
type orthoLabelFit struct {
	labels                 []orthoLabel
	placed, required, best []*orthoLabelSpot
	bestCount, available   int
	budget                 int
}

func (f *orthoLabelFit) free(spot *orthoLabelSpot) bool {
	for _, occupied := range f.placed {
		if occupied != nil && spot.box.overlap(occupied.padded) > 0 {
			return false
		}
	}
	return true
}

// fewestChoices picks the pending label with the fewest free spots; ok is false when a required label has none.
func (f *orthoLabelFit) fewestChoices(todo []int) (pick int, viable []*orthoLabelSpot, ok bool) {
	for j, i := range todo {
		var next []*orthoLabelSpot
		for k := range f.labels[i].spots {
			spot := &f.labels[i].spots[k]
			if f.free(spot) {
				next = append(next, spot)
			}
		}
		if len(next) == 0 && f.required[i] != nil {
			return 0, nil, false
		}
		if j == 0 || len(next) < len(viable) {
			pick, viable = j, next
		}
	}
	return pick, viable, true
}

func (f *orthoLabelFit) search(todo []int, count int) {
	if count+len(todo) <= f.bestCount || f.budget == 0 {
		return
	}
	f.budget--
	if len(todo) == 0 {
		f.best, f.bestCount = slices.Clone(f.placed), count
		return
	}
	pick, viable, ok := f.fewestChoices(todo)
	if !ok {
		return
	}
	i := todo[pick]
	todo[pick], todo[len(todo)-1] = todo[len(todo)-1], i
	defer func() { todo[pick], todo[len(todo)-1] = i, todo[pick] }()
	rest := todo[:len(todo)-1]
	for _, spot := range viable {
		f.placed[i] = spot
		f.search(rest, count+1)
		if f.bestCount == f.available || f.budget == 0 {
			break
		}
	}
	f.placed[i] = nil
	if f.required[i] == nil {
		f.search(rest, count)
	}
}

func (w *dotWriter) pinLabelSpots(node *Node, port Port, width, height float64) []Point {
	pin := w.pins[port.ID]
	at := pin.centre()
	left, right := pin.low.X-labelGap-width/2, pin.high.X+labelGap+width/2
	above, below := pin.low.Y-labelGap-height/2, pin.high.Y+labelGap+height/2
	up := w.pinNodeSide(node, port) == topSide
	away := below
	if up {
		away = above
	}
	near := []Point{
		{X: left, Y: at.Y}, {X: right, Y: at.Y}, {X: at.X, Y: away}, {X: left, Y: away}, {X: right, Y: away},
	}
	if !w.pinNodeSide(node, port).across() {
		nearY := away - math.Copysign(labelGap/2, away-at.Y)
		near = append([]Point{{X: at.X, Y: nearY}, {X: left, Y: nearY}, {X: right, Y: nearY}}, near...)
		near = append(near, Point{X: left, Y: at.Y - labelGap/2}, Point{X: left, Y: at.Y + labelGap/2},
			Point{X: right, Y: at.Y - labelGap/2}, Point{X: right, Y: at.Y + labelGap/2})
	}
	step := math.Copysign(height+labelGap, away-at.Y)
	for j := 0; j <= 5; j++ {
		y := away + float64(j)*step
		for _, gap := range []float64{labelGap, labelGap / 2} {
			near = append(near, Point{X: at.X - gap - width/2, Y: y}, Point{X: at.X + gap + width/2, Y: y})
		}
		if y != away {
			near = append(near, Point{X: left, Y: y}, Point{X: right, Y: y}, Point{X: at.X, Y: y})
		}
	}
	var trackSide []Point
	for _, segment := range w.segments {
		a, b := segment[0], segment[1]
		if a.X != b.X || a == b || math.Abs(a.X-at.X) > width {
			continue
		}
		for j := 0; j <= 5; j++ {
			y := away + float64(j)*step
			if y+height/2 < min(a.Y, b.Y) || y-height/2 > max(a.Y, b.Y) {
				continue
			}
			for _, offset := range []float64{-width/2 - labelGap/2, width/2 + labelGap/2} {
				x := a.X + offset
				if math.Abs(x-at.X) <= width/2+dotPinSize+labelGap {
					trackSide = append(trackSide, Point{X: x, Y: y})
				}
			}
		}
	}
	spots := append(near, trackSide...)
	for _, point := range near {
		if point.Y != at.Y {
			spots = append(spots, Point{X: point.X, Y: 2*at.Y - point.Y})
		}
	}
	return slices.DeleteFunc(spots, func(point Point) bool {
		label := labelBox(point, width, height)
		dx := max(0, label.low.X-pin.high.X, pin.low.X-label.high.X)
		dy := max(0, label.low.Y-pin.high.Y, pin.low.Y-label.high.Y)
		return math.Hypot(dx, dy) > dotPinSize
	})
}

func dotPinLabelWidth(text string) float64 {
	if text == "" {
		return 0
	}
	width, _ := dotTextExtent([]string{text}, dotPinPts)
	return max(width, dotTextWidth(text, dotPinPts, false))
}

// layeredTimeout is how long Graphviz is given to place a rendering before the grid lays it out instead.
var layeredTimeout = 15 * time.Second

// layeredContext returns the Graphviz boxes or the reason the grid lays them out instead.
// Wrapped siblings no edge reaches fill rows and containers keep routing room around their members.
func (r *Rendering) layeredContext(ctx context.Context, a *arranger, direction Direction, wrapped bool) (map[string]drawioBox, error) {
	path, err := layout.Locate()
	if err != nil {
		return nil, err
	}
	g := layout.Graph{Direction: string(direction), Gap: drawioGridGap, Pad: drawioNestedPad}
	var labelRoom, routeRoom map[string]float64
	if a.pixelPins {
		labelRoom, routeRoom = a.labelRoom(r)
	}
	for _, root := range r.Roots {
		g.Nodes = append(g.Nodes, a.layoutNode(root, labelRoom, routeRoom))
	}
	g.Edges = r.layeredEdges()
	if wrapped {
		g.Room, g.Pad = drawioGridGap, drawioNestedGap
		g.Edges = append(g.Edges, r.wrapLinks(g.Edges)...)
	}
	g.TopHeaders = a.pixelPins && a.labels.skin.modern()
	if g.TopHeaders {
		g.Pad = max(g.Pad, drawioNestedGap)
	}
	ctx, cancel := context.WithTimeout(ctx, layeredTimeout)
	defer cancel()
	placed, err := layout.Place(ctx, path, g)
	if err != nil {
		return nil, err
	}
	boxes := make(map[string]drawioBox, len(placed))
	for id, box := range placed {
		boxes[id] = drawioBox(box)
	}
	return boxes, nil
}

func (a *arranger) labelRoom(r *Rendering) (map[string]float64, map[string]float64) {
	tree := r.nodeTree()
	widths, pad := map[string]float64{}, map[string]float64{}
	for _, edge := range r.Edges {
		notePortPadding(tree, pad, edge)
		if edge.Label == "" {
			continue
		}
		pts := a.labels.skin.edgePts
		if edge.Style != nil && edge.Style.FontSize > 0 {
			pts = edge.Style.FontSize
		}
		if edge.Kind != EdgeTransition {
			continue
		}
		width, _ := dotTextExtent(strings.Split(edge.Label, "\n"), pts)
		a.widenForTransitionLabel(tree, widths, edge, width)
	}
	return widths, pad
}

// notePortPadding records the padding a container needs for an edge between its own ports or to its own border.
func notePortPadding(tree nodeTree, pad map[string]float64, edge Edge) {
	if edge.From == edge.To && edge.FromPort != "" && edge.ToPort != "" {
		if owner := tree.parents[edge.From]; owner != "" {
			pad[owner] = max(pad[owner], 2*route.Clearance+route.PortSize+route.Nudging)
		}
	}
	for _, id := range []string{edge.From, edge.To} {
		if node := tree.nodes[id]; node != nil && len(node.Children) != 0 &&
			tree.within(id, edge.From) && tree.within(id, edge.To) {
			pad[id] = max(pad[id], 2*route.Clearance+route.PortSize)
			if owner := tree.parents[id]; owner != "" {
				pad[owner] = max(pad[owner], route.Clearance+dotPinSize)
			}
		}
	}
}

// widenForTransitionLabel gives the nearest container holding both ends of a transition the width its label needs.
func (a *arranger) widenForTransitionLabel(tree nodeTree, widths map[string]float64, edge Edge, width float64) {
	for owner := tree.parents[edge.From]; owner != ""; owner = tree.parents[owner] {
		if !tree.within(owner, edge.To) || owner == edge.To {
			continue
		}
		if from, to := tree.nodes[edge.From], tree.nodes[edge.To]; from != nil && to != nil {
			fromWidth, _ := a.labels.dotBox(from)
			toWidth, _ := a.labels.dotBox(to)
			widths[owner] = max(widths[owner], max(fromWidth, toWidth)+width+2*(route.Clearance+labelGap))
		}
		break
	}
}

// layeredEdges are the edges the layered layout ranks the nodes by: the rendering's own, one against
// the rank order turned round, then the unseen links keeping ranked siblings in order.
func (r *Rendering) layeredEdges() []layout.Edge {
	var edges []layout.Edge
	order := r.rankOrder()
	for _, edge := range r.Edges {
		from, to := edge.From, edge.To
		if order.against(from, to) {
			// Laid out with the ranks it runs against; the edge is drawn as it reads.
			from, to = to, from
		}
		edges = append(edges, layout.Edge{From: from, To: to})
	}
	for _, link := range r.rankLinks() {
		edges = append(edges, layout.Edge{From: link.From, To: link.To})
	}
	return edges
}

// layoutNode is a node as the layered layout sizes it: a leaf at its fitted
// size, a container by its header, its members nested under it.
func (a *arranger) layoutNode(node *Node, labelRoom, routeRoom map[string]float64) layout.Node {
	out := layout.Node{ID: node.ID, Pad: routeRoom[node.ID]}
	if len(node.Children) == 0 {
		size := a.fitted(node)
		out.Width, out.Height = size.Width, size.Height
		return out
	}
	width, _ := a.labels.dotBox(node)
	if a.labels.skin.modern() {
		labelWidth, _ := a.orthoLabelExtent(node)
		width = max(width, a.inletWidth(node, labelWidth))
	}
	out.Width, out.Height = max(width, drawioMinWidth, labelRoom[node.ID]), a.headroom(node)
	if a.labels.skin.modern() {
		reach := max(a.pinReach(node, route.North), a.pinReach(node, route.South))
		if reach > 0 {
			out.Beside = reach + route.Clearance
		}
	}
	for _, child := range node.Children {
		out.Children = append(out.Children, a.layoutNode(child, labelRoom, routeRoom))
	}
	return out
}

// dotAnchorClearance is how far, in pixels, an orthogonal drawing keeps a
// cluster's anchor from the nodes and pins drawn in the cluster.
const dotAnchorClearance = 4

// anchorPoint is where a cluster's anchor is pinned: its box's centre, or under the orthogonal routing the nearest point clear
// of its nodes, the pins and the notes (the clearest where they leave less room), since Graphviz routes none once two nodes touch.
func (w *dotWriter) anchorPoint(node *Node, box nodeBox) Point {
	centre := box.centre()
	if w.lines != LinesOrtho {
		return centre
	}
	obstacles := w.anchorObstacles(node, box)
	if clearOf(obstacles, centre) {
		return centre
	}
	if p, found := nearestClearPoint(box, obstacles, centre); found {
		return p
	}
	return clearestPoint(box, obstacles, centre)
}

// anchorObstacles are the boxes a cluster's anchor keeps off: the nodes drawn in it, the pins and the notes not around it.
func (w *dotWriter) anchorObstacles(node *Node, box nodeBox) []nodeBox {
	var obstacles []nodeBox
	var members func(nodes []*Node)
	members = func(nodes []*Node) {
		for _, member := range nodes {
			if len(member.Children) > 0 || w.omitted[member.ID] {
				members(member.Children)
			} else if drawn, ok := w.boxes[member.ID]; ok {
				obstacles = append(obstacles, drawn)
			}
		}
	}
	members(node.Children)
	for _, pin := range w.pins {
		obstacles = append(obstacles, pin)
	}
	for _, note := range w.noteBoxes {
		if !note.encloses(box) {
			obstacles = append(obstacles, note)
		}
	}
	return obstacles
}

// holdingPoints are the points whose pins span a cluster's box: two opposite corners, or, for a corner on a node
// or a point already pinned under the orthogonal routing, a point clear of them on each of its two sides that has one.
func (w *dotWriter) holdingPoints(box nodeBox) []Point {
	corners := [2]Point{box.low, box.high}
	if w.lines != LinesOrtho {
		return corners[:]
	}
	obstacles := w.drawnBoxes()
	for point := range w.held {
		obstacles = append(obstacles, nodeBox{low: point, high: point})
	}
	var points []Point
	for i, corner := range corners {
		if clearOf(obstacles, corner) {
			points = append(points, corner)
			continue
		}
		opposite := corners[1-i]
		for _, end := range [2]Point{{X: opposite.X, Y: corner.Y}, {X: corner.X, Y: opposite.Y}} {
			if point, found := clearAlong(obstacles, corner, end); found {
				points = append(points, point)
			}
		}
	}
	return points
}

// drawnBoxes are the boxes of everything the drawing pins with an extent, in no order: the nodes, their pins,
// the notes, the pictures and the frame's compartments.
func (w *dotWriter) drawnBoxes() []nodeBox {
	var boxes []nodeBox
	for id, box := range w.boxes {
		if !w.clusters[id] && !w.omitted[id] {
			boxes = append(boxes, box)
		}
	}
	for _, pin := range w.pins {
		boxes = append(boxes, pin)
	}
	boxes = append(boxes, w.noteBoxes...)
	for _, picture := range w.pictures {
		boxes = append(boxes, pictureBox(picture))
	}
	for _, cell := range w.frame.cells {
		boxes = append(boxes, cell)
	}
	return boxes
}

// clearAlong is the point nearest from on the side from it to to that is clear of the obstacles, if there
// is one: one clearance off an obstacle's side, or to itself.
func clearAlong(obstacles []nodeBox, from, to Point) (Point, bool) {
	candidates := []Point{to}
	for _, o := range obstacles {
		if from.Y == to.Y {
			candidates = append(candidates, Point{X: o.low.X - dotAnchorClearance, Y: from.Y}, Point{X: o.high.X + dotAnchorClearance, Y: from.Y})
		} else {
			candidates = append(candidates, Point{X: from.X, Y: o.low.Y - dotAnchorClearance}, Point{X: from.X, Y: o.high.Y + dotAnchorClearance})
		}
	}
	best, found := from, false
	for _, p := range candidates {
		within := p.X >= math.Min(from.X, to.X) && p.X <= math.Max(from.X, to.X) && p.Y >= math.Min(from.Y, to.Y) && p.Y <= math.Max(from.Y, to.Y)
		if within && clearOf(obstacles, p) && (!found || nearer(p, best, from)) {
			best, found = p, true
		}
	}
	return best, found
}

// clearOf reports whether p lies a clearance or more off every obstacle.
func clearOf(obstacles []nodeBox, p Point) bool {
	for _, o := range obstacles {
		if p.X > o.low.X-dotAnchorClearance && p.X < o.high.X+dotAnchorClearance &&
			p.Y > o.low.Y-dotAnchorClearance && p.Y < o.high.Y+dotAnchorClearance {
			return false
		}
	}
	return true
}

// nearestClearPoint is the point inside the box nearest centre that is clear of the obstacles, if there is one.
func nearestClearPoint(box nodeBox, obstacles []nodeBox, centre Point) (Point, bool) {
	// Beside an obstacle the nearest clear point lies on a line one clearance off a box's side.
	xs, ys := []float64{centre.X}, []float64{centre.Y}
	for _, o := range obstacles {
		xs = append(xs, o.low.X-dotAnchorClearance, o.high.X+dotAnchorClearance)
		ys = append(ys, o.low.Y-dotAnchorClearance, o.high.Y+dotAnchorClearance)
	}
	best, found := centre, false
	for _, x := range xs {
		for _, y := range ys {
			p := Point{X: x, Y: y}
			if x <= box.low.X || x >= box.high.X || y <= box.low.Y || y >= box.high.Y || !clearOf(obstacles, p) {
				continue
			}
			if !found || nearer(p, best, centre) {
				best, found = p, true
			}
		}
	}
	return best, found
}

// clearestPoint is the point in the box farthest from the obstacles when none is a clearance off them all:
// the middle of a cell their sides cut the box into, so one touching nothing is found wherever there is one.
func clearestPoint(box nodeBox, obstacles []nodeBox, centre Point) Point {
	xs, ys := []float64{box.low.X, box.high.X}, []float64{box.low.Y, box.high.Y}
	for _, o := range obstacles {
		xs = append(xs, o.low.X, o.high.X)
		ys = append(ys, o.low.Y, o.high.Y)
	}
	xs, ys = middlesWithin(xs, box.low.X, box.high.X), middlesWithin(ys, box.low.Y, box.high.Y)
	best, room := centre, 0.0
	for _, x := range xs {
		for _, y := range ys {
			p, gap := Point{X: x, Y: y}, math.Inf(1)
			for _, o := range obstacles {
				gap = math.Min(gap, max(o.low.X-x, x-o.high.X, o.low.Y-y, y-o.high.Y))
			}
			if gap > room || gap == room && room > 0 && nearer(p, best, centre) {
				best, room = p, gap
			}
		}
	}
	return best
}

// middlesWithin is the midpoint of every two neighbouring values that lie from low to high.
func middlesWithin(values []float64, low, high float64) []float64 {
	slices.Sort(values)
	values = slices.Compact(values)
	var middles []float64
	for i := 1; i < len(values); i++ {
		if values[i-1] >= low && values[i] <= high {
			middles = append(middles, (values[i-1]+values[i])/2)
		}
	}
	return middles
}

// nearer reports whether p lies closer to the target than q, the upper and
// then the left one of two as close.
func nearer(p, q, target Point) bool {
	dp, dq := math.Hypot(p.X-target.X, p.Y-target.Y), math.Hypot(q.X-target.X, q.Y-target.Y)
	if dp != dq {
		return dp < dq
	}
	if p.Y != q.Y {
		return p.Y < q.Y
	}
	return p.X < q.X
}
