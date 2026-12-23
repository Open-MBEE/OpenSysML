package view

import (
	"context"
	"fmt"
	"math"
	"slices"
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
	if r.Kind == KindTree || len(r.Edges) == 0 || placeRendering(r).positioned() {
		return r, nil, nil
	}
	a, notices := r.orthoLayout(ctx, options, direction)
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	edges, err := a.routeEdges(r)
	if err != nil {
		return nil, nil, err
	}
	if a.unrouted {
		return r, []string{"lines ortho routed by Graphviz, which ignores port positions: this build has no router"}, nil
	}
	return a.positionedRendering(r, edges), notices, nil
}

func (r *Rendering) orthoLayout(ctx context.Context, options Options, direction Direction) (arranger, []string) {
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
	if skin.modern() {
		a.headerInlets = a.topContainerInlets(r)
	}
	a.portRoom = func(port Port) float64 {
		width, _ := dotTextExtent([]string{a.ports.pinLabel(port)}, dotPinPts)
		return dotPinSize + width + 2*dotMarginWidth
	}
	var notices []string
	positions, err := r.layeredContext(ctx, &a, direction, false)
	if ctx.Err() != nil {
		return a, nil
	}
	if err != nil {
		notices = append(notices, fmt.Sprintf("lines ortho laid out on a grid, not layered: %v", err))
	}
	a.positions = positions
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

// layeredTimeout is how long Graphviz is given to place a rendering before the grid lays it out instead.
var layeredTimeout = 15 * time.Second

// layered is the box Graphviz's layered layout settles every node in, or why the grid lays the
// drawing out instead; wrapped, the siblings no edge reaches fill rows and containers keep a router's room apart and about their members.
func (r *Rendering) layered(a *arranger, direction Direction, wrapped bool) (map[string]drawioBox, error) {
	return r.layeredContext(context.Background(), a, direction, wrapped)
}

func (r *Rendering) layeredContext(ctx context.Context, a *arranger, direction Direction, wrapped bool) (map[string]drawioBox, error) {
	path, err := layout.Locate()
	if err != nil {
		return nil, err
	}
	g := layout.Graph{Direction: string(direction), Gap: drawioGridGap, Pad: drawioNestedPad}
	for _, root := range r.Roots {
		g.Nodes = append(g.Nodes, a.layoutNode(root))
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
func (a *arranger) layoutNode(node *Node) layout.Node {
	out := layout.Node{ID: node.ID}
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
	out.Width, out.Height = math.Max(width, drawioMinWidth), a.headroom(node)
	if a.labels.skin.modern() {
		reach := max(a.pinReach(node, route.North), a.pinReach(node, route.South))
		if reach > 0 {
			out.Beside = reach + route.Clearance
		}
	}
	for _, child := range node.Children {
		out.Children = append(out.Children, a.layoutNode(child))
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
