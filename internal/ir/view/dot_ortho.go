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
func (r *Rendering) arranged(options Options, direction Direction) (*Rendering, []string, error) {
	if r.Kind == KindTree || len(r.Edges) == 0 || placeRendering(r).positioned() {
		return r, nil, nil
	}
	skin := skinOf(options.Style)
	labels := labelsOf(r.Roots, skin.cameo, nil, r.Shown)
	labels.skin = skin
	a := newArranger(labels, r.portViewOver(options.Ports, r.Edges))
	sources := map[string]bool{}
	for _, edge := range r.Edges {
		if edge.FromPort != "" {
			sources[edge.FromPort] = true
		}
	}
	a.side = func(port Port) route.Side { return dotPortSide(port, sources) }
	a.pixelPins = true
	a.portRoom = func(port Port) float64 {
		return dotPinSize + dotPinLabelWidth(a.ports.pinLabel(port)) + 2*dotMarginWidth
	}
	var notices []string
	positions, err := r.layered(&a, direction, false)
	if err != nil {
		notices = append(notices, fmt.Sprintf("lines ortho laid out on a grid, not layered: %v", err))
	}
	a.positions = positions
	a.layout(r)
	edges, err := a.routeEdges(r)
	if err != nil {
		return nil, nil, err
	}
	if a.unrouted {
		return r, []string{"lines ortho routed by Graphviz, which ignores port positions: this build has no router"}, nil
	}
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
	return out, notices, nil
}

// dotPortSide is the border a port sits on in the DOT form, as portSide ranks
// it: an output, or an undirected port a connector leaves, below, the rest above.
func dotPortSide(port Port, sources map[string]bool) route.Side {
	if port.Direction == PortOut || port.Direction == PortUndirected && sources[port.ID] {
		return route.South
	}
	return route.North
}

func (w *dotWriter) prepareOrthoLabels(edges []Edge) []int {
	if w.lines != LinesOrtho || !w.placement.positioned() {
		return nil
	}
	w.orthoLabels = make(map[int][3]Point)
	w.pinLabels = make(map[string]Point)
	w.initLabelPlacer(edges)
	w.placer.alternateSegments = true
	w.placer.clearance = labelGap
	for _, id := range slices.Sorted(maps.Keys(w.pins)) {
		node := w.ported[id]
		if node == nil || w.omitted[node.ID] {
			continue
		}
		for _, port := range w.ports.of(node) {
			if port.ID == id {
				w.placePinLabel(node, port)
				break
			}
		}
	}
	pins := slices.Clone(w.placer.placed)
	order := make([]int, len(edges))
	for i := range order {
		order[i] = i
	}
	blocked := w.placeOrthoEdgeLabels(edges, order)
	for attempts := 0; len(blocked) != 0 && attempts < 4; attempts++ {
		priority := make(map[int]bool, len(blocked))
		for _, i := range blocked {
			priority[i] = true
		}
		slices.SortStableFunc(order, func(i, j int) int {
			if priority[i] == priority[j] {
				return 0
			}
			if priority[i] {
				return -1
			}
			return 1
		})
		saved, placed := w.orthoLabels, w.placer.placed
		w.orthoLabels = make(map[int][3]Point)
		w.placer.placed = slices.Clone(pins)
		next := w.placeOrthoEdgeLabels(edges, order)
		if len(next) >= len(blocked) {
			w.orthoLabels, w.placer.placed = saved, placed
			break
		}
		blocked = next
	}
	return blocked
}

func (w *dotWriter) placeOrthoEdgeLabels(edges []Edge, order []int) []int {
	var blocked []int
	for _, i := range order {
		edge := edges[i]
		if len(edge.Route) < 2 {
			continue
		}
		from, label, to := w.edgeTexts(edge)
		route := w.pinnedRoute(edge)
		for _, id := range slices.Backward(w.enclosing[edge.From]) {
			if slices.Contains(w.enclosing[edge.To], id) {
				w.placer.bounds = w.boxes[id]
				break
			}
		}
		var at [3]Point
		for end, text := range [3]string{label, from, to} {
			if text != "" {
				at[end] = w.placeLabel(route, text, w.edgePts(edge), labelEnd(end))
				if end == int(labelMid) && w.placer.conflict {
					blocked = append(blocked, i)
				}
			}
		}
		w.orthoLabels[i] = at
		w.placer.bounds = nodeBox{}
	}
	return blocked
}

func (w *dotWriter) placePinLabel(node *Node, port Port) {
	text := w.ports.pinLabel(port)
	if text == "" {
		return
	}
	pin := w.pins[port.ID]
	at := pin.centre()
	width, height := dotPinLabelWidth(text), dotPinPts*dotLineEm
	left, right := pin.low.X-labelGap-width/2, pin.high.X+labelGap+width/2
	above, below := pin.low.Y-labelGap-height/2, pin.high.Y+labelGap+height/2
	up := w.pinNodeSide(node, port) == topSide
	away := below
	if up {
		away = above
	}
	w.pinLabels[port.ID] = w.placer.choose([][]Point{{
		{X: left, Y: at.Y}, {X: right, Y: at.Y}, {X: at.X, Y: away}, {X: left, Y: away}, {X: right, Y: away},
	}}, width, height)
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

// layered is the box Graphviz's layered layout settles every node in, or why the grid lays the
// drawing out instead; wrapped, the siblings no edge reaches fill rows and containers keep a router's room apart and about their members.
func (r *Rendering) layered(a *arranger, direction Direction, wrapped bool) (map[string]drawioBox, error) {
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
	ctx, cancel := context.WithTimeout(context.Background(), layeredTimeout)
	defer cancel()
	placed, err := layout.PlaceContext(ctx, path, g)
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
	return widths, pad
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
	out.Width, out.Height = max(width, drawioMinWidth, labelRoom[node.ID]), a.headroom(node)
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
