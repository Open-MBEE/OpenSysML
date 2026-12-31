package view

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/route"
)

// arranger lays a rendering's boxes out and routes its edges: the step the
// draw.io form and the orthogonal DOT form share. A box is settled where a
// Layout states it, where a layered layout put it (positions), or on a
// deterministic grid; the edges left unrouted are then routed by libavoid
// around the settled boxes, inside the container both ends lie in.
type arranger struct {
	labels       labeller
	ports        portView
	boxes        map[string]drawioBox  // node ID -> its box in canvas coordinates
	positions    map[string]drawioBox  // node ID -> the box a layered layout gave it, taken ahead of the grid
	side         func(Port) route.Side // the border a drawn port sits on; nil is the draw.io form's
	portRoom     func(Port) float64    // the border length a drawn port and its name take; nil takes none
	pixelPins    bool                  // pins sit on half pixels, where the DOT form centres its pin squares
	unrouted     bool                  // this build has no router; the form routes on opening
	routed       map[int]bool          // the edges (by index) the router gave their route
	unroutable   []int                 // the edges (by index) the router found no path for
	crowded      []string              // what a flow drawn around its placed swimlanes covers of another's, each a notice
	inward       map[int]drawioEnds    // per edge, the ends that lead into the port's owner
	beside       map[string]bool       // the flows whose free nodes sit beside their placed swimlanes, not under
	grid         int                   // nodes and notes laid on the grid for want of a position
	extent       drawioBox             // the bounds of everything placed
	between      map[string]bool       // the steps with no name the nodes their edges reach place
	edges        []Edge                // the rendering's edges, which place those steps
	headerInlets map[string]int        // top-side ports on containers with an inward connection

	foregroundNotes func(*Rendering) []drawioBox
}

// newArranger is an arranger with nothing settled yet, sizing boxes by labels
// and drawing the ports of ports.
func newArranger(labels labeller, ports portView) arranger {
	return arranger{labels: labels, ports: ports, boxes: map[string]drawioBox{}, beside: map[string]bool{}, routed: map[int]bool{}, inward: map[int]drawioEnds{}}
}

// layout settles a box for every node: the stated one, or one fitted to the
// label and the children, on a deterministic grid when nothing places it.
func (a *arranger) layout(r *Rendering) {
	var placed, unplaced []*Node
	// Swimlanes placed alone pin no node, yet each is drawn where its Layout says: the flow
	// no Layout places is drawn around them.
	placement := placeRendering(r)
	lanesAlone := !placement.pinned
	a.between, a.edges = map[string]bool{}, r.Edges
	for _, step := range placement.steps {
		a.between[step.ID] = placement.derived[step.ID]
	}
	around := map[string]drawioBox{}
	for _, root := range r.Roots {
		at, framesLanes := a.aroundLanes(root)
		switch {
		case root.Geometry.placed():
			around[root.ID] = drawioBox{X: root.Geometry.X, Y: root.Geometry.Y}
			placed = append(placed, root)
		case lanesAlone && framesLanes:
			around[root.ID] = at
			placed = append(placed, root)
		default:
			unplaced = append(unplaced, root)
		}
	}
	for _, root := range placed {
		at := around[root.ID]
		if _, framesLanes := a.aroundLanes(root); lanesAlone && framesLanes {
			// Its free nodes go beside its lanes when under them they cover more of another flow's lanes.
			if under := a.coversOtherLanes(root, at, r.Roots); under > 0 {
				a.beside[root.ID] = true
				if a.coversOtherLanes(root, at, r.Roots) >= under {
					delete(a.beside, root.ID)
				}
			}
		}
		a.settle(root, at)
		// A Layout may place what a root holds past its frame: the grid starts under that too.
		a.extend(a.drawnAround(root))
	}
	for _, picture := range r.Pictures {
		a.extend(drawioBox{X: picture.X, Y: picture.Y, Width: picture.Width, Height: picture.Height})
	}
	for _, note := range r.Notes {
		if note.HasSize {
			a.extend(drawioBox{X: note.X, Y: note.Y, Width: note.Width, Height: note.Height})
		}
	}
	for _, edge := range r.Edges {
		for _, p := range edge.Route {
			a.extend(drawioBox{X: p.X, Y: p.Y})
		}
	}
	gridded := a.settlePositioned(unplaced)
	sizes := make([]drawioBox, len(gridded))
	for i, root := range gridded {
		sizes[i] = a.fitted(root)
	}
	origin := drawioBox{X: drawioGridGap, Y: drawioGridGap}
	if a.grid = len(gridded); len(placed) > 0 || a.extent.Width > 0 {
		origin.Y = a.extent.bottom() + drawioGridGap
		origin.X = math.Min(drawioGridGap, a.extent.X)
	}
	for i, box := range drawioGrid(sizes, origin, drawioGridGap) {
		a.settle(gridded[i], box)
		a.extend(box)
	}
	tree := r.nodeTree()
	a.growLaneFrames(r.Roots, tree)
	a.reflowLaneRoots(r, tree)
	a.crowded = a.crowdedLanes(r.Roots)
}

func (a *arranger) reflowLaneRoots(r *Rendering, tree nodeTree) {
	blocked := a.laneReflowObstacles(r)
	roots := r.Roots
	for _, root := range roots {
		if root.Geometry.placed() || root.Geometry != nil && root.Geometry.HasSize {
			continue
		}
		frame := a.boxes[root.ID]
		if !slices.ContainsFunc(root.Children, func(child *Node) bool { return child.Kind == swimlaneKind }) {
			continue
		}
		group := []*Node{root}
		bounds := a.drawnAround(root)
		for _, other := range roots {
			if other != root && (bounds.overlaps(a.boxes[other.ID]) || frame.overlaps(a.drawnAround(other))) {
				group = append(group, other)
			}
		}
		if len(group) > 1 || slices.ContainsFunc(root.Children, func(child *Node) bool {
			return child.Kind == swimlaneKind && !frame.contains(a.boxes[child.ID])
		}) {
			a.tryLaneReflow(group, tree, blocked)
		}
	}
}

func (a *arranger) laneReflowObstacles(r *Rendering) func(map[string]drawioBox) bool {
	var pictures, notes []drawioBox
	for _, picture := range r.Pictures {
		if picture.Above && pictureRefusal(picture, r.PictureGuard) == nil {
			pictures = append(pictures, drawioBox{X: picture.X, Y: picture.Y, Width: picture.Width, Height: picture.Height})
		}
	}
	for _, note := range r.Notes {
		if note.HasSize {
			notes = append(notes, drawioBox{X: note.X, Y: note.Y, Width: note.Width, Height: note.Height})
		}
	}
	return func(boxes map[string]drawioBox) bool {
		if a.reflowCovers(boxes, pictures) {
			return true
		}
		if !a.reflowCovers(boxes, notes) {
			return false
		}
		if a.foregroundNotes == nil {
			return true
		}
		trial := *a
		trial.boxes = boxes
		return a.reflowCovers(boxes, a.foregroundNotes(trial.positionedRendering(r, r.Edges)))
	}
}

func (a *arranger) reflowCovers(boxes map[string]drawioBox, obstacles []drawioBox) bool {
	for _, obstacle := range obstacles {
		for id, box := range boxes {
			if box.overlaps(obstacle) && !a.boxes[id].overlaps(obstacle) {
				return true
			}
		}
	}
	return false
}

func (a *arranger) tryLaneReflow(group []*Node, tree nodeTree, blocked func(map[string]drawioBox) bool) {
	for _, beside := range []bool{true, false} {
		if a.tryLaneReflowSide(group, tree, blocked, beside) {
			return
		}
	}
}

func (a *arranger) tryLaneReflowSide(group []*Node, tree nodeTree, blocked func(map[string]drawioBox) bool, beside bool) bool {
	boxes := maps.Clone(a.boxes)
	var frames []drawioBox
	for _, root := range group {
		if root.Geometry.placed() || root.Geometry != nil && root.Geometry.HasSize {
			return false
		}
		at, anchored := a.aroundLanes(root)
		if !anchored {
			return false
		}
		frame := a.lanesFrame(root, at)
		frame.Y += drawioNestedGap
		frame.Height -= drawioNestedGap + drawioNestedPad
		frame.Width -= drawioNestedPad
		for _, child := range root.Children {
			box := boxes[child.ID]
			if child.Geometry.placed() {
				if !a.reflowLaneMembers(child, box, boxes, tree) {
					return false
				}
				continue
			}
			corner := Point{X: frame.right() + drawioNestedGap, Y: frame.Y + a.headroom(root)}
			if !beside {
				corner = Point{X: at.X + drawioNestedPad, Y: frame.bottom() + drawioNestedGap}
			}
			if !a.moveLaneBranch(child, corner, boxes, tree) {
				return false
			}
			bounds := a.laneBranchBounds(child, boxes, tree)
			frame.Width = max(frame.Width, bounds.right()-frame.X)
			frame.Height = max(frame.Height, bounds.bottom()-frame.Y)
		}
		if a.laneFrameOverlaps(frame, frames, group, tree) {
			return false
		}
		boxes[root.ID] = frame
		frames = append(frames, frame)
	}
	if blocked(boxes) {
		return false
	}
	a.boxes = boxes
	for _, frame := range frames {
		a.extend(frame)
	}
	return true
}

// laneFrameOverlaps reports whether a reflowed frame overlaps one already placed or a box outside the group.
func (a *arranger) laneFrameOverlaps(frame drawioBox, frames []drawioBox, group []*Node, tree nodeTree) bool {
	for _, other := range frames {
		if frame.overlaps(other) {
			return true
		}
	}
	for id, other := range a.boxes {
		if !slices.ContainsFunc(group, func(member *Node) bool { return tree.within(member.ID, id) }) && frame.overlaps(other) {
			return true
		}
	}
	return false
}

func (a *arranger) reflowLaneMembers(lane *Node, frame drawioBox, boxes map[string]drawioBox, tree nodeTree) bool {
	if lane.Kind != swimlaneKind {
		return false
	}
	y := frame.Y + a.headroom(lane)
	bounds := make([]drawioBox, len(lane.Children))
	var moved []int
	for i, child := range lane.Children {
		bounds[i] = a.laneBranchBounds(child, boxes, tree)
		if !frame.contains(bounds[i]) {
			if !a.moveLaneBranch(child, Point{X: frame.X + drawioNestedPad, Y: y}, boxes, tree) {
				return false
			}
			bounds[i] = a.laneBranchBounds(child, boxes, tree)
			moved = append(moved, i)
		}
		if !frame.contains(bounds[i]) {
			return false
		}
		y = max(y, bounds[i].bottom()+drawioNestedGap)
	}
	for _, i := range moved {
		for j, other := range bounds {
			if i != j && bounds[i].overlaps(other) {
				return false
			}
		}
	}
	return true
}

func (a *arranger) laneBranchBounds(root *Node, boxes map[string]drawioBox, tree nodeTree) drawioBox {
	bounds := boxes[root.ID]
	for id, box := range boxes {
		if tree.within(root.ID, id) {
			x, y := min(bounds.X, box.X), min(bounds.Y, box.Y)
			bounds = drawioBox{X: x, Y: y, Width: max(bounds.right(), box.right()) - x, Height: max(bounds.bottom(), box.bottom()) - y}
		}
	}
	return bounds
}

func (a *arranger) moveLaneBranch(root *Node, at Point, boxes map[string]drawioBox, tree nodeTree) bool {
	for id, node := range tree.nodes {
		if !tree.within(root.ID, id) {
			continue
		}
		if node.Geometry.placed() || node.Geometry != nil && node.Geometry.HasSize ||
			slices.ContainsFunc(a.ports.of(node), func(port Port) bool { return port.Geometry.placed() }) {
			return false
		}
	}
	for _, edge := range a.edges {
		if len(edge.Route) > 0 && (tree.within(root.ID, edge.From) || tree.within(root.ID, edge.To)) {
			return false
		}
	}
	bounds := a.laneBranchBounds(root, boxes, tree)
	for id, box := range boxes {
		if tree.within(root.ID, id) {
			box.X, box.Y = at.X+(box.X-bounds.X), at.Y+(box.Y-bounds.Y)
			boxes[id] = box
		}
	}
	return true
}

// settlePositioned settles the nodes the layered layout placed where it put
// them and returns the rest, for the grid.
func (a *arranger) settlePositioned(nodes []*Node) []*Node {
	var left []*Node
	for _, node := range nodes {
		if at, ok := a.positions[node.ID]; ok {
			a.settle(node, at)
			a.extend(a.boxes[node.ID])
		} else {
			left = append(left, node)
		}
	}
	return left
}

// extend grows the placed extent to cover a box.
func (a *arranger) extend(box drawioBox) {
	if a.extent.Width == 0 && a.extent.Height == 0 && a.extent.X == 0 && a.extent.Y == 0 {
		a.extent = box
		return
	}
	x, y := math.Min(a.extent.X, box.X), math.Min(a.extent.Y, box.Y)
	right, bottom := math.Max(a.extent.right(), box.right()), math.Max(a.extent.bottom(), box.bottom())
	a.extent = drawioBox{X: x, Y: y, Width: right - x, Height: bottom - y}
}

// drawioGrid lays boxes of the given sizes in rows from origin, as many a row
// as fits a square, each row as tall as its tallest box; the order is kept.
func drawioGrid(sizes []drawioBox, origin drawioBox, gap float64) []drawioBox {
	boxes := make([]drawioBox, len(sizes))
	if len(sizes) == 0 {
		return boxes
	}
	columns := int(math.Ceil(math.Sqrt(float64(len(sizes)))))
	x, y, rowHeight := origin.X, origin.Y, 0.0
	for i, size := range sizes {
		if i > 0 && i%columns == 0 {
			x, y, rowHeight = origin.X, y+rowHeight+gap, 0
		}
		boxes[i] = drawioBox{X: x, Y: y, Width: size.Width, Height: size.Height}
		x += size.Width + gap
		rowHeight = math.Max(rowHeight, size.Height)
	}
	return boxes
}

// settle fixes a node's box at a corner, sized as fitted sizes it, and settles
// the nodes under it.
func (a *arranger) settle(node *Node, at drawioBox) {
	size := a.fitted(node)
	box := drawioBox{X: at.X, Y: at.Y, Width: size.Width, Height: size.Height}
	a.boxes[node.ID] = box
	a.settleChildren(node, box)
}

func (a *arranger) growLaneFrames(nodes []*Node, tree nodeTree) {
	for _, node := range nodes {
		a.growLaneFrames(node.Children, tree)
		if node.Geometry != nil && node.Geometry.HasSize {
			continue
		}
		original := a.boxes[node.ID]
		box := a.laneFrame(node, original)
		if box != original && !a.frameGrowthCollides(node.ID, original, box, tree) {
			a.boxes[node.ID] = box
			a.extend(box)
		}
	}
}

func (a *arranger) laneFrame(node *Node, box drawioBox) drawioBox {
	headroom := a.headroom(node)
	for _, child := range node.Children {
		lane, settled := a.boxes[child.ID]
		if child.Kind != swimlaneKind || !settled {
			continue
		}
		right, bottom := max(box.right(), lane.right()), max(box.bottom(), lane.bottom())
		if !node.Geometry.placed() {
			box.X = min(box.X, lane.X)
			if lane.Y < box.Y+headroom {
				box.Y = lane.Y - headroom - drawioNestedGap
			}
		}
		box.Width, box.Height = right-box.X, bottom-box.Y
	}
	return box
}

func (a *arranger) frameGrowthCollides(id string, original, grown drawioBox, tree nodeTree) bool {
	for otherID, other := range tree.nodes {
		if other.Kind == swimlaneKind ||
			tree.within(id, otherID) || tree.within(otherID, id) {
			continue
		}
		if neighbour, settled := a.boxes[otherID]; settled && grown.overlaps(neighbour) {
			x, y := max(grown.X, neighbour.X), max(grown.Y, neighbour.Y)
			shared := drawioBox{X: x, Y: y, Width: min(grown.right(), neighbour.right()) - x,
				Height: min(grown.bottom(), neighbour.bottom()) - y}
			if !original.contains(shared) {
				return true
			}
		}
	}
	return false
}

// settleChildren places a container's children: placed ones keep their stated offset,
// the rest fill a grid under the header, compartments and placed children.
func (a *arranger) settleChildren(node *Node, box drawioBox) {
	if len(node.Children) == 0 {
		return
	}
	shift := a.childShift(node, box)
	var unplaced []*Node
	for _, child := range node.Children {
		switch {
		case child.Geometry.placed():
			a.settle(child, drawioBox{X: child.Geometry.X + shift.X, Y: child.Geometry.Y + shift.Y})
		case holdsPlaced(child):
			a.settleHeld(child, shift)
		default:
			unplaced = append(unplaced, child)
		}
	}
	unplaced = a.settleBetween(node, a.settlePositioned(unplaced))
	lanes, unplaced := swimlanesOf(unplaced)
	sizes := make([]drawioBox, len(unplaced))
	for i, child := range unplaced {
		sizes[i] = a.fitted(child)
	}
	// Under a header the router needs a channel; a container of stated size keeps
	// the pad (its children must fit) — not around body sections, sized with the channel.
	gap := drawioNestedGap
	if g := node.Geometry; g != nil && g.HasSize && !sectionsOnly(unplaced) {
		gap = drawioNestedPad
	}
	origin := drawioBox{X: box.X + drawioNestedPad, Y: box.Y + a.headroom(node) + gap}
	for _, child := range unplaced {
		origin.X = math.Max(origin.X, box.X+drawioNestedPad+a.pinReach(child, route.West))
	}
	for _, child := range node.Children {
		if a.settledFirst(child) {
			origin.Y = math.Max(origin.Y, a.boxes[child.ID].bottom()+gap)
		}
	}
	if a.beside[node.ID] {
		origin = drawioBox{X: box.X + drawioNestedPad, Y: box.Y + a.headroom(node) + gap}
		for _, child := range node.Children {
			if a.settledFirst(child) {
				origin.X = math.Max(origin.X, a.boxes[child.ID].right()+gap)
			}
		}
	}
	origin.Y = a.settleLanes(lanes, origin, gap)
	for i, child := range drawioGrid(sizes, origin, gap) {
		a.settle(unplaced[i], child)
	}
}

// settledFirst reports whether child is settled before the grid, which starts clear of it: one
// placed or holding placed nodes, or a step with no name settled by the nodes its edges reach.
func (a *arranger) settledFirst(child *Node) bool {
	_, settled := a.boxes[child.ID]
	return child.Geometry.placed() || holdsPlaced(child) || a.between[child.ID] && settled
}

// settleBetween settles the unnamed steps under parent by the settled nodes their edges reach,
// each clear of the nodes settled beside it, and returns the rest, for the grid.
func (a *arranger) settleBetween(parent *Node, nodes []*Node) []*Node {
	var waiting, left []*Node
	for _, node := range nodes {
		if a.between[node.ID] {
			waiting = append(waiting, node)
		} else {
			left = append(left, node)
		}
	}
	for both := true; len(waiting) > 0; {
		var later []*Node
		for _, node := range waiting {
			if at, ok := a.betweenBox(node, both); ok {
				a.settle(node, a.clearOf(parent, node, at))
			} else {
				later = append(later, node)
			}
		}
		if len(later) == len(waiting) {
			if !both {
				return append(left, later...)
			}
			both = false
		}
		waiting = later
	}
	return left
}

// clearOf is at, moved down until a box of node's size there covers no node settled under parent.
func (a *arranger) clearOf(parent, node *Node, at drawioBox) drawioBox {
	size := a.fitted(node)
	at.Width, at.Height = size.Width, size.Height
	for moved := true; moved; {
		moved = false
		for _, sibling := range parent.Children {
			if box, settled := a.boxes[sibling.ID]; settled && sibling != node && box.overlaps(at) {
				at.Y, moved = box.bottom()+drawioNestedPad, true
			}
		}
	}
	return at
}

// betweenBox is where an unnamed step is drawn: midway between the settled nodes before and after
// it or, with both unset and one side settled, a gap under the lowest before or over the topmost after.
func (a *arranger) betweenBox(node *Node, both bool) (drawioBox, bool) {
	size := a.fitted(node)
	var from, to Point
	var froms, tos float64
	top, bottom := math.Inf(1), math.Inf(-1)
	for _, e := range a.edges {
		other, ok := edgeOtherEnd(e, node.ID)
		box, settled := a.boxes[other]
		if !ok || !settled || other == node.ID {
			continue
		}
		cx, cy := box.X+box.Width/2, box.Y+box.Height/2
		if e.To == node.ID {
			from, froms, bottom = Point{X: from.X + cx, Y: from.Y + cy}, froms+1, math.Max(bottom, box.bottom())
		} else {
			to, tos, top = Point{X: to.X + cx, Y: to.Y + cy}, tos+1, math.Min(top, box.Y)
		}
	}
	switch {
	case froms > 0 && tos > 0:
		cx, cy := (from.X/froms+to.X/tos)/2, (from.Y/froms+to.Y/tos)/2
		return drawioBox{X: math.Round(cx - size.Width/2), Y: math.Round(cy - size.Height/2)}, true
	case both:
		return drawioBox{}, false
	case froms > 0:
		return drawioBox{X: math.Round(from.X/froms - size.Width/2), Y: bottom + drawioNestedGap}, true
	case tos > 0:
		return drawioBox{X: math.Round(to.X/tos - size.Width/2), Y: top - drawioNestedGap - size.Height}, true
	}
	return drawioBox{}, false
}

// holdsBetween reports whether a step with no name the nodes round it place is drawn in node,
// or in a node drawn in it.
func (a *arranger) holdsBetween(node *Node) bool {
	return slices.ContainsFunc(node.Children, func(child *Node) bool { return a.between[child.ID] || a.holdsBetween(child) })
}

// holdsPlaced reports whether node is a swimlane the model leaves unplaced holding a node it places.
func holdsPlaced(node *Node) bool {
	if node.Kind != swimlaneKind || node.Geometry.placed() {
		return false
	}
	for _, child := range node.Children {
		if child.Geometry.placed() {
			return true
		}
	}
	return false
}

// settleHeld draws a swimlane no Layout places around the nodes it holds:
// its placed nodes sit where the flow's frame puts them, the rest in a grid under them.
func (a *arranger) settleHeld(lane *Node, shift drawioBox) {
	var unplaced []*Node
	var bounds drawioBox
	cover := func(child *Node) {
		box := a.boxes[child.ID]
		if bounds.Width == 0 && bounds.Height == 0 {
			bounds = box
			return
		}
		x, y := math.Min(bounds.X, box.X), math.Min(bounds.Y, box.Y)
		bounds = drawioBox{X: x, Y: y, Width: math.Max(bounds.right(), box.right()) - x, Height: math.Max(bounds.bottom(), box.bottom()) - y}
	}
	for _, child := range lane.Children {
		if child.Geometry.placed() {
			a.settle(child, drawioBox{X: child.Geometry.X + shift.X, Y: child.Geometry.Y + shift.Y})
			cover(child)
		} else {
			unplaced = append(unplaced, child)
		}
	}
	sizes := make([]drawioBox, len(unplaced))
	for i, child := range unplaced {
		sizes[i] = a.fitted(child)
	}
	for i, at := range drawioGrid(sizes, drawioBox{X: bounds.X, Y: bounds.bottom() + drawioNestedGap}, drawioNestedGap) {
		a.settle(unplaced[i], at)
		cover(unplaced[i])
	}
	left, top := a.laneMargins(lane)
	width, _ := a.labels.dotBox(lane)
	a.boxes[lane.ID] = drawioBox{X: bounds.X - left, Y: bounds.Y - top,
		Width: math.Max(math.Max(width, drawioMinWidth), bounds.Width+2*left), Height: bounds.Height + top + drawioNestedPad}
}

// laneMargins is what a swimlane keeps left of and above the nodes it holds: the pad and its header.
func (a *arranger) laneMargins(lane *Node) (left, top float64) {
	return drawioNestedPad, a.headroom(lane) + drawioNestedGap
}

// swimlanesOf splits the swimlanes off nodes, both in their order.
func swimlanesOf(nodes []*Node) (lanes, rest []*Node) {
	for _, node := range nodes {
		if node.Kind == swimlaneKind {
			lanes = append(lanes, node)
		} else {
			rest = append(rest, node)
		}
	}
	return lanes, rest
}

// settleLanes sets swimlanes side by side from origin, attached on their vertical edges and
// as tall as the tallest (SysML v2 §8.2.3.17), and returns where the nodes under them start.
func (a *arranger) settleLanes(lanes []*Node, origin drawioBox, gap float64) float64 {
	if len(lanes) == 0 {
		return origin.Y
	}
	x, height := origin.X, 0.0
	for _, lane := range lanes {
		a.settle(lane, drawioBox{X: x, Y: origin.Y})
		x, height = a.boxes[lane.ID].right(), math.Max(height, a.boxes[lane.ID].Height)
	}
	for _, lane := range lanes {
		box := a.boxes[lane.ID]
		box.Height = height
		a.boxes[lane.ID] = box
	}
	return origin.Y + height + gap
}

// aroundLanes is the corner putting an unplaced container's placed swimlanes where their
// Layouts say, when swimlanes are all it holds placed.
func (a *arranger) aroundLanes(node *Node) (drawioBox, bool) {
	minX, minY, found := math.Inf(1), math.Inf(1), false
	for _, child := range node.Children {
		switch {
		case child.Geometry.placed() && child.Kind == swimlaneKind:
			minX, minY, found = math.Min(minX, child.Geometry.X), math.Min(minY, child.Geometry.Y), true
		case child.Geometry.placed() || holdsPlaced(child):
			return drawioBox{}, false
		}
	}
	if !found || node.Geometry.placed() {
		return drawioBox{}, false
	}
	return drawioBox{X: minX - drawioNestedPad, Y: minY - a.headroom(node) - drawioNestedGap}, true
}

// lanesFrame is the least box an unplaced container draws around its placed swimlanes, from
// the corner aroundLanes gives it.
func (a *arranger) lanesFrame(node *Node, at drawioBox) drawioBox {
	right, bottom := at.X, at.Y
	for _, child := range node.Children {
		if child.Geometry.placed() && child.Kind == swimlaneKind {
			size := a.fitted(child)
			right, bottom = math.Max(right, child.Geometry.X+size.Width), math.Max(bottom, child.Geometry.Y+size.Height)
		}
	}
	return drawioBox{X: at.X, Y: at.Y, Width: right + drawioNestedPad - at.X, Height: bottom + drawioNestedPad - at.Y}
}

// crowdedLanes says, for each placed swimlane of a flow in roots that another flow's frame is
// drawn over, which of that flow's lanes is stated too near it and the gap that clears it.
func (a *arranger) crowdedLanes(roots []*Node) []string {
	var notices []string
	for _, over := range roots {
		frame, drawn := a.boxes[over.ID]
		if !drawn {
			continue
		}
		for _, under := range roots {
			if _, drawn := a.boxes[under.ID]; under == over || !drawn {
				continue
			}
			for _, covered := range under.Children {
				box := a.boxes[covered.ID]
				if covered.Kind != swimlaneKind || !covered.Geometry.placed() || !frame.overlaps(box) {
					continue
				}
				covers := []string{fmt.Sprintf("swimlane %s (%s)", covered.Name, frame.shared(box))}
				covers = append(covers, a.coveredSteps(frame, covered.Children)...)
				if around := a.boxes[under.ID]; frame.overlaps(around) {
					covers = append(covers, fmt.Sprintf("the frame of %s (%s)", under.Name, frame.shared(around)))
				}
				if notice := a.crowdNotice(over, frame, covered, box, a.drawnAround(under), strings.Join(covers, ", ")); notice != "" {
					notices = append(notices, notice)
				}
			}
		}
	}
	return notices
}

// crowdNotice names the placed swimlane of the flow over nearest the swimlane covered, which
// over's frame is drawn across, and what keeps the frame clear of past, all its flow draws.
func (a *arranger) crowdNotice(over *Node, frame drawioBox, covered *Node, box, past drawioBox, covers string) string {
	// How far the frame moves each way to leave past behind it.
	lower, higher := past.bottom()-frame.Y, frame.bottom()-past.Y
	right, left := past.right()-frame.X, frame.right()-past.X
	moved := fmt.Sprintf("the swimlanes of %s", over.Name)
	held := ""
	if over.Geometry.placed() {
		// A Layout holds the frame where it is, so moving the lanes alone leaves it over the other.
		moved, held = "that frame and what it holds", ", which its Layout places,"
	}
	notice, least := "", math.Inf(1)
	for _, lane := range over.Children {
		own := a.boxes[lane.ID]
		if lane.Kind != swimlaneKind || !lane.Geometry.placed() {
			continue
		}
		var stated, needed, shift float64
		var axis, away string
		switch {
		case own.Y >= box.bottom():
			stated, shift, axis, away = own.Y-box.bottom(), lower, "below", "lower"
			needed = stated + lower
		case own.bottom() <= box.Y:
			stated, shift, axis, away = box.Y-own.bottom(), higher, "above", "higher"
			needed = stated + higher
		case own.X >= box.right():
			stated, shift, axis, away = own.X-box.right(), right, "right of", "further right"
			needed = stated + right
		case own.right() <= box.X:
			stated, shift, axis, away = box.X-own.right(), left, "left of", "further left"
			needed = stated + left
		default:
			// The two Layouts overlap as stated: the shortest move apart clears them.
			stated, shift, away = -1, lower, "lower"
			for _, way := range []struct {
				by   float64
				away string
			}{{higher, "higher"}, {right, "further right"}, {left, "further left"}} {
				if way.by < shift {
					shift, away = way.by, way.away
				}
			}
		}
		if stated >= least {
			continue
		}
		least = stated
		drawn := fmt.Sprintf("the frame of %s%s is drawn over %s; Layouts placing %s %g px %s keep them clear",
			over.Name, held, covers, moved, math.Ceil(shift), away)
		switch {
		case stated < 0:
			notice = fmt.Sprintf("swimlane %s is placed over swimlane %s (%s), in another flow: %s", lane.Name, covered.Name, own.shared(box), drawn)
		case over.Geometry.placed() && stated == 0:
			notice = fmt.Sprintf("swimlane %s is placed directly %s swimlane %s, in another flow: %s", lane.Name, axis, covered.Name, drawn)
		case over.Geometry.placed():
			notice = fmt.Sprintf("swimlane %s is placed %g px %s swimlane %s, in another flow: %s", lane.Name, stated, axis, covered.Name, drawn)
		case stated == 0:
			notice = fmt.Sprintf("swimlane %s is placed directly %s swimlane %s, in another flow: the frame of %s needs %g px there and is drawn over %s; a Layout that far apart keeps them clear",
				lane.Name, axis, covered.Name, over.Name, math.Ceil(needed), covers)
		default:
			notice = fmt.Sprintf("swimlane %s is placed %g px %s swimlane %s, in another flow: the frame of %s needs %g px there and is drawn over %s; a Layout that far apart keeps them clear",
				lane.Name, stated, axis, covered.Name, over.Name, math.Ceil(needed), covers)
		}
	}
	return notice
}

// drawnAround is the box around node and all that is drawn under it.
func (a *arranger) drawnAround(node *Node) drawioBox {
	box := a.boxes[node.ID]
	for _, child := range node.Children {
		if _, drawn := a.boxes[child.ID]; !drawn {
			continue
		}
		o := a.drawnAround(child)
		x, y := math.Min(box.X, o.X), math.Min(box.Y, o.Y)
		box = drawioBox{X: x, Y: y, Width: math.Max(box.right(), o.right()) - x, Height: math.Max(box.bottom(), o.bottom()) - y}
	}
	return box
}

// shared is the size of what b and o both cover, as a notice states it.
func (b drawioBox) shared(o drawioBox) string {
	return fmt.Sprintf("%g×%g px", math.Min(b.right(), o.right())-math.Max(b.X, o.X), math.Min(b.bottom(), o.bottom())-math.Max(b.Y, o.Y))
}

// coveredSteps names the nodes under nodes, a swimlane's, that frame is drawn over, and by how much.
func (a *arranger) coveredSteps(frame drawioBox, nodes []*Node) []string {
	var names []string
	for _, node := range nodes {
		if box, drawn := a.boxes[node.ID]; drawn && frame.overlaps(box) {
			names = append(names, fmt.Sprintf("its step %s (%s)", node.Name, frame.shared(box)))
		}
		names = append(names, a.coveredSteps(frame, node.Children)...)
	}
	return names
}

// coversOtherLanes is the area root, drawn from at, covers of the frames the other roots draw
// around their placed swimlanes.
func (a *arranger) coversOtherLanes(root *Node, at drawioBox, roots []*Node) float64 {
	size := a.fitted(root)
	box := drawioBox{X: at.X, Y: at.Y, Width: size.Width, Height: size.Height}
	area := 0.0
	for _, other := range roots {
		corner, framesLanes := a.aroundLanes(other)
		if other == root || !framesLanes {
			continue
		}
		frame := a.lanesFrame(other, corner)
		width := math.Min(box.right(), frame.right()) - math.Max(box.X, frame.X)
		height := math.Min(box.bottom(), frame.bottom()) - math.Max(box.Y, frame.Y)
		if width > 0 && height > 0 {
			area += width * height
		}
	}
	return area
}

// childShift is what a container's placed children move by: as far as a placed
// container was moved from its stated place, else the offset putting their bounds under its header.
func (a *arranger) childShift(node *Node, box drawioBox) drawioBox {
	if node.Geometry.placed() {
		// What is placed in it is placed on the page as it is: an unplaced container moving it moves them alike.
		return drawioBox{X: box.X - node.Geometry.X, Y: box.Y - node.Geometry.Y}
	}
	if bodySectionKind(node.Kind) {
		// A body section is no element and never placed: its nodes are placed
		// relative to its frame, so a moved one stays where it was put.
		return drawioBox{X: box.X + drawioNestedPad, Y: box.Y + a.headroom(node) + drawioNestedGap}
	}
	minX, minY, found := math.Inf(1), math.Inf(1), false
	for _, child := range node.Children {
		if child.Geometry.placed() {
			minX, minY, found = math.Min(minX, child.Geometry.X), math.Min(minY, child.Geometry.Y), true
		}
		if !holdsPlaced(child) {
			continue
		}
		// A lane's placed nodes are the container's: the lane drawn around them is what is hugged.
		left, top := a.laneMargins(child)
		for _, held := range child.Children {
			if held.Geometry.placed() {
				minX, minY, found = math.Min(minX, held.Geometry.X-left), math.Min(minY, held.Geometry.Y-top), true
			}
		}
	}
	if !found {
		return drawioBox{}
	}
	return drawioBox{X: box.X + drawioNestedPad - minX, Y: box.Y + a.headroom(node) + drawioNestedGap - minY}
}

// fitted is the size a node is drawn at: the stated one, else the one the
// layered layout grew a container to, else a glyph's fixed size, else the
// label's box grown to enclose the children settled under it.
func (a *arranger) fitted(node *Node) drawioBox {
	if g := node.Geometry; g != nil && g.HasSize {
		stated := drawioBox{X: g.X, Y: g.Y, Width: g.Width, Height: g.Height}
		if !a.holdsBetween(node) {
			return drawioBox{Width: g.Width, Height: g.Height}
		}
		// No Layout places a step with no name, so the stated frame grows to hold where it is
		// drawn, and the frame round one that grew grows with it.
		probe := a.probe()
		probe.settleChildren(node, stated)
		right, bottom := stated.right(), stated.bottom()
		for _, child := range node.Children {
			box, settled := probe.boxes[child.ID]
			if !a.between[child.ID] && !a.holdsBetween(child) || !settled || stated.contains(box) {
				continue
			}
			right, bottom = math.Max(right, box.right()+drawioNestedPad), math.Max(bottom, box.bottom()+drawioNestedPad)
		}
		return drawioBox{Width: right - g.X, Height: bottom - g.Y}
	}
	if at, ok := a.positions[node.ID]; ok && len(node.Children) > 0 {
		return drawioBox{Width: at.Width, Height: at.Height}
	}
	if width, height, ok := drawioGlyphSizeOf(node); ok {
		return drawioBox{Width: width, Height: height}
	}
	width, height := a.labels.dotBox(node)
	if a.pixelPins && a.labels.skin.modern() {
		labelWidth, labelHeight := a.orthoLabelExtent(node)
		width, height = max(width, a.inletWidth(node, labelWidth)), max(height, labelHeight)
	}
	if len(a.labels.compartments(node)) > 0 || len(node.Children) > 0 {
		width = math.Max(width, drawioMinWidth)
	}
	width, height = math.Max(width, a.portsRoom(node, route.North, route.South)), math.Max(height, a.portsRoom(node, route.West, route.East))
	if len(node.Children) == 0 {
		return drawioBox{Width: width, Height: height}
	}
	// Children are settled from the container's corner, placed ones sitting at
	// their absolute Layouts, so their extent is known; settle moves them after.
	corner := drawioBox{Width: width, Height: height}
	if g := node.Geometry; g.placed() {
		corner.X, corner.Y = g.X, g.Y
	}
	probe := a.probe()
	probe.settleChildren(node, corner)
	right, bottom := 0.0, 0.0
	for _, child := range node.Children {
		right = math.Max(right, probe.boxes[child.ID].right()+a.pinReach(child, route.East)-corner.X)
		bottom = math.Max(bottom, probe.boxes[child.ID].bottom()+a.pinReach(child, route.South)-corner.Y)
	}
	return drawioBox{Width: math.Max(width, right+drawioNestedPad), Height: math.Max(height, bottom+drawioNestedPad)}
}

// probe is an arranger sizing and placing as a does, with nothing settled,
// for measuring a container's children before they are settled under it.
func (a *arranger) probe() *arranger {
	return &arranger{labels: a.labels, ports: a.ports, positions: a.positions, side: a.side, portRoom: a.portRoom, pixelPins: a.pixelPins, beside: a.beside, between: a.between, edges: a.edges, headerInlets: a.headerInlets, boxes: map[string]drawioBox{}}
}

// headroom is the height of a node's header and compartments, under which its
// nested children sit.
func (a *arranger) headroom(node *Node) float64 {
	if a.pixelPins && a.labels.skin.modern() {
		_, height := a.orthoLabelExtent(node)
		return height
	}
	height := a.headerHeight(node)
	for _, compartment := range a.compartments(node) {
		height += a.compartmentHeight(node, compartment)
	}
	return height + a.ellipsisHeight(node)
}

func (a *arranger) orthoLabelExtent(node *Node) (float64, float64) {
	measure := func(text string, size float64, bold bool) (float64, float64) {
		return dotTextWidth(text, size, bold || node.Style != nil && node.Style.Bold), dotLineHeight(size)
	}
	width, height := a.labels.measureDOTLabel(node, measure)
	details := len(a.labels.details(node)) > 0
	accent := a.labels.labelAccent(node) != ""
	elided := a.labels.elided(node)
	table := details || accent || len(a.labels.compartments(node)) > 0 || elided
	if details {
		height += dotCompartmentChrome
	} else if table {
		height += dotCompartmentPadding
	}
	if accent {
		width += dotTitleAccentBorder
		height += dotTitleAccentBorder
	}
	if elided {
		height += dotCompartmentPadding
	}
	if table {
		width += dotCompartmentPadding
	}
	for _, line := range a.labels.parallel(node) {
		lineWidth, lineHeight := measure(line, a.labels.keywordSize(), false)
		width = max(width, lineWidth)
		height += lineHeight
	}
	if a.labels.mark(node) != "" {
		height += dotLineHeight(a.labels.keywordSize())
	}
	return math.Ceil(width + 2*dotMarginWidth), math.Ceil(height + 2*dotMarginHeight)
}

// ellipsisHeight is the height of the ellipsis cell under an elided node's
// compartments, zero for a node with every row listed.
func (a *arranger) ellipsisHeight(node *Node) float64 {
	if !a.labels.elided(node) {
		return 0
	}
	_, height := dotTextExtent([]string{ellipsisMark}, a.labels.sizeOf(node))
	return math.Ceil(height + 2*dotMarginHeight)
}

// headerHeight is the height of a node's title strip: its keyword, head and
// detail lines with a margin above and below.
func (a *arranger) headerHeight(node *Node) float64 {
	lines := a.headerLines(node)
	if len(lines) == 0 {
		return 2 * dotMarginHeight
	}
	_, height := dotTextExtent(lines, a.labels.sizeOf(node))
	return math.Ceil(height + 2*dotMarginHeight)
}

// compartmentHeight is the height of a compartment's cell: its name and rows.
func (a *arranger) compartmentHeight(node *Node, compartment Compartment) float64 {
	_, height := dotTextExtent(a.compartmentLines(compartment), a.labels.sizeOf(node))
	return math.Ceil(height + 2*dotMarginHeight)
}

// headerLines are the lines of a node's title: keyword, head and details.
func (a *arranger) headerLines(node *Node) []string {
	var lines []string
	if keyword := a.labels.keyword(node); keyword != "" {
		lines = append(lines, keyword)
	}
	lines = append(lines, a.labels.headLines(node)...)
	lines = append(lines, a.labels.details(node)...)
	return append(lines, a.labels.parameterLines(node)...)
}

// compartments are the compartments a node's cell stacks: those shown, less any a
// Layout hides or empties; a rowless heading of the children (`action flow`) stays.
func (a *arranger) compartments(node *Node) []Compartment {
	var out []Compartment
	for _, compartment := range a.labels.compartments(node) {
		var rows []*Node
		for _, row := range compartment.Rows {
			if !hiddenRow(node, row) {
				rows = append(rows, row)
			}
		}
		if len(rows) > 0 || len(compartment.Rows) == 0 {
			out = append(out, Compartment{Name: compartment.Name, Rows: rows})
		}
	}
	return out
}

// compartmentLines are a compartment cell's label lines: its name, then its rows.
func (a *arranger) compartmentLines(compartment Compartment) []string {
	lines := []string{compartment.Name}
	for _, row := range compartment.Rows {
		lines = append(lines, strings.Split(a.labels.rowText(row), "\n")...)
	}
	return lines
}

// routeEdges gives every edge the rendering leaves unrouted the path libavoid
// finds around the settled boxes, as the diagram panel routes it: edges are
// routed in groups by the container both ends lie in, kept inside it, with the
// containers an end lies in reduced to their headers so routes may cross them.
func (a *arranger) routeEdges(r *Rendering, unpolished map[int][]Point) ([]Edge, error) {
	edges := append([]Edge(nil), r.Edges...)
	tree := a.drawioTree(r)
	groups := a.routeGroups(edges, tree, lineWaypoints(r))
	type routingScene struct {
		edges  []route.Edge
		shapes []route.Shape
		bounds *route.Box
	}
	var scenes []routingScene
	routed := make([]route.Route, len(edges))
	for i, edge := range edges {
		routed[i].Index = i
		for _, point := range edge.Route {
			routed[i].Points = append(routed[i].Points, route.Point(point))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		g := routeGroup{key: key, edges: groups[key], all: edges, tree: tree}
		asked, shapes, bounds := a.routeGroupScene(g)
		routes, err := route.Routes(shapes, asked, bounds)
		if errors.Is(err, route.ErrUnavailable) {
			a.unrouted = true
			return edges, nil
		}
		if err != nil {
			return nil, err
		}
		for _, found := range routes {
			routed[found.Index] = found
			a.routed[found.Index] = true
		}
		scenes = append(scenes, routingScene{asked, shapes, bounds})
	}
	for _, scene := range scenes {
		recordUnpolished(unpolished, scene.edges, routed)
		route.Polish(routed, scene.edges, scene.shapes, scene.bounds)
		for _, edge := range scene.edges {
			i := edge.Index
			if !a.routed[i] {
				a.unroutable = append(a.unroutable, i)
				continue
			}
			for _, p := range routed[i].Points {
				edges[i].Route = append(edges[i].Route, Point{X: drawioRound(p.X), Y: drawioRound(p.Y)})
			}
		}
	}
	return edges, nil
}

// recordUnpolished notes, where asked, the inner points of each edge's route before polishing.
func recordUnpolished(unpolished map[int][]Point, edges []route.Edge, routed []route.Route) {
	if unpolished == nil {
		return
	}
	for _, edge := range edges {
		points := routed[edge.Index].Points
		if len(points) <= 2 {
			continue
		}
		for _, p := range points[1 : len(points)-1] {
			unpolished[edge.Index] = append(unpolished[edge.Index], Point{X: drawioRound(p.X), Y: drawioRound(p.Y)})
		}
	}
}

// routeGroups indexes the unrouted edges with settled ends by the container
// both ends lie in, "" for the canvas; a segment of a routed line is not unrouted.
func (a *arranger) routeGroups(edges []Edge, tree drawioTree, lines map[Origin]int) map[string][]int {
	groups := map[string][]int{}
	for i, edge := range edges {
		_, from := a.boxes[edge.From]
		_, to := a.boxes[edge.To]
		if len(edge.Route) > 0 || !from || !to || edge.Kind == EdgeConnection && lines[edge.Origin] > 0 {
			continue
		}
		// DOT joins an unpinned container-to-member edge at the anchor, not the header.
		if a.pixelPins && (a.dotAnchorEnd(tree, edge.From, edge.FromPort, edge.To) ||
			a.dotAnchorEnd(tree, edge.To, edge.ToPort, edge.From)) {
			continue
		}
		key := tree.commonContainer(edge.From, edge.To)
		if a.pixelPins && edge.From == edge.To {
			key = tree.parents[edge.From]
		}
		// A member drawn outside its container is not held by it.
		for key != "" && !(a.boxes[key].contains(a.boxes[edge.From]) && a.boxes[key].contains(a.boxes[edge.To])) {
			key = tree.parents[key]
		}
		groups[key] = append(groups[key], i)
	}
	return groups
}

func (a *arranger) dotAnchorEnd(tree drawioTree, owner, port, member string) bool {
	for parent := tree.parents[member]; parent != ""; parent = tree.parents[parent] {
		if parent == owner {
			return !slices.ContainsFunc(a.ports.of(tree.nodes[owner]), func(pin Port) bool { return pin.ID == port })
		}
	}
	return false
}

// routeGroup is one routing pass: the edges, by index into all, both of whose
// ends lie in the container key, "" for the canvas.
type routeGroup struct {
	key   string
	edges []int
	all   []Edge
	tree  drawioTree
}

// headersOnly are the containers an end of the group lies in: routes may
// cross them, so the router sees their headers alone.
func (g routeGroup) headersOnly() map[string]bool {
	exempt := map[string]bool{}
	for _, i := range g.edges {
		for _, end := range []string{g.all[i].From, g.all[i].To} {
			for p := g.tree.parents[end]; p != ""; p = g.tree.parents[p] {
				exempt[p] = true
			}
		}
	}
	return exempt
}

// routeGroupScene gathers the routing geometry inside the group's container.
func (a *arranger) routeGroupScene(g routeGroup) ([]route.Edge, []route.Shape, *route.Box) {
	header := a.boxes[g.key]
	if g.key != "" {
		header = a.routingHeader(g.tree.nodes[g.key], header)
	}
	asked, memberPins, portShapes := a.routeGroupEnds(g, header)
	shapes := a.routeGroupShapes(g, header, memberPins, portShapes)
	// An end at a port that is a shape of its own attaches there.
	for j := range asked {
		if _, ok := portShapes[asked[j].From+":"+asked[j].FromPort]; ok && asked[j].FromPort != "" {
			asked[j].From += ":" + asked[j].FromPort
		}
		if _, ok := portShapes[asked[j].To+":"+asked[j].ToPort]; ok && asked[j].ToPort != "" {
			asked[j].To += ":" + asked[j].ToPort
		}
	}
	if a.pixelPins {
		addLoopPins(shapes, asked)
	}
	var bounds *route.Box
	if g.key != "" {
		b := route.Box(a.boxes[g.key])
		bounds = &b
	}
	return asked, shapes, bounds
}

func addLoopPins(shapes []route.Shape, edges []route.Edge) {
	byID := make(map[string]*route.Shape, len(shapes))
	for i := range shapes {
		byID[shapes[i].ID] = &shapes[i]
	}
	for i := range edges {
		edge := &edges[i]
		if edge.From != edge.To || edge.FromPort != "" || edge.ToPort != "" {
			continue
		}
		shape := byID[edge.From]
		if shape == nil {
			continue
		}
		edge.FromPort, edge.ToPort = "\x00loop/from", "\x00loop/to"
		if !slices.ContainsFunc(shape.Ports, func(port route.Port) bool { return port.ID == edge.FromPort }) {
			shape.Ports = append(shape.Ports,
				route.Port{ID: edge.FromPort, Side: route.East, Offset: 0.25, Flush: true},
				route.Port{ID: edge.ToPort, Side: route.East, Offset: 0.75, Flush: true})
		}
	}
}

// routeGroupEnds is the group's edges as asked of the router: container-to-member
// edges leave a header pin (memberPins), those at a named port its cell (portShapes).
func (a *arranger) routeGroupEnds(g routeGroup, header drawioBox) (asked []route.Edge, memberPins []route.Port, portShapes map[string]route.Shape) {
	portShapes = map[string]route.Shape{}
	asked = make([]route.Edge, len(g.edges))
	for j, i := range g.edges {
		edge := g.all[i]
		asked[j] = route.Edge{Index: i, From: edge.From, To: edge.To, FromPort: edge.FromPort, ToPort: edge.ToPort}
		if g.key == "" || (edge.From != g.key && edge.To != g.key) || edge.From == edge.To {
			continue
		}
		member, port := edge.To, edge.FromPort
		if member == g.key {
			member, port = edge.From, edge.ToPort
		}
		// The container's own named port is a cell of its own: the edge
		// leaves it through its inner face, into the container.
		if shape, ok := a.portShape(g.tree.nodes[g.key], a.boxes[g.key], port, true); ok {
			portShapes[shape.ID] = shape
			if edge.From == g.key {
				a.inward[i] |= drawioFrom
			} else {
				a.inward[i] |= drawioTo
			}
			continue
		}
		pin := route.Port{ID: fmt.Sprintf("\x00member/%d", i), Side: route.South, Flush: true}
		pin.Offset = min(1, max(0, (a.boxes[member].X+a.boxes[member].Width/2-header.X)/header.Width))
		shared := false
		if a.pixelPins && a.labels.skin.modern() {
			for _, existing := range memberPins {
				if pin.Offset == existing.Offset {
					pin.ID = existing.ID
					shared = true
					break
				}
			}
		}
		if !shared {
			memberPins = append(memberPins, pin)
		}
		if edge.From == g.key {
			asked[j].FromPort = pin.ID
		} else {
			asked[j].ToPort = pin.ID
		}
	}
	return asked, memberPins, portShapes
}

// routeGroupShapes are the router's obstacles: the settled boxes (crossed ones
// as headers, the container's with memberPins) and the port cells, added to portShapes.
func (a *arranger) routeGroupShapes(g routeGroup, header drawioBox, memberPins []route.Port, portShapes map[string]route.Shape) []route.Shape {
	exempt := g.headersOnly()
	shapes := make([]route.Shape, 0, len(g.tree.order))
	for _, id := range g.tree.order {
		node := g.tree.nodes[id]
		box := a.boxes[id]
		if a.pixelPins && a.labels.skin.modern() && a.insideSolidContainer(g, id, exempt) {
			continue
		}
		if exempt[id] {
			box = a.routingHeader(node, box)
		}
		portBox := box
		if a.headerInlets[id] != 0 {
			portBox = a.boxes[id]
			portBox.Height = box.Height
		}
		ports, placed := a.routePorts(node, portBox)
		if a.headerInlets[id] != 0 {
			ports, placed = a.northPortsAsShapes(node, id, ports, placed)
		}
		if exempt[id] && a.pixelPins && a.labels.skin.modern() {
			ports, placed = a.southPortsBelowHeader(id, box, ports, placed)
		}
		for _, shape := range placed {
			// The container's port an edge enters it through keeps its inner face.
			if _, inward := portShapes[shape.ID]; !inward {
				portShapes[shape.ID] = shape
			}
		}
		shape := route.Shape{ID: id, Box: route.Box(box), Ports: ports}
		if id == g.key {
			shape.Box = route.Box(header)
			if a.pixelPins {
				shape.Ports = memberPins
			} else {
				shape.Ports = append(shape.Ports, memberPins...)
			}
		}
		shapes = append(shapes, shape)
	}
	for _, id := range slices.Sorted(maps.Keys(portShapes)) {
		shapes = append(shapes, portShapes[id])
	}
	return shapes
}

// northPortsAsShapes turns the north pins of a node with a header inlet into placed shapes and keeps the rest.
func (a *arranger) northPortsAsShapes(node *Node, id string, ports []route.Port, placed []route.Shape) ([]route.Port, []route.Shape) {
	var kept []route.Port
	for _, pin := range ports {
		if pin.Side == route.North {
			if cell, ok := a.portShape(node, a.boxes[id], pin.ID, false); ok {
				placed = append(placed, cell)
			}
		} else {
			kept = append(kept, pin)
		}
	}
	ports = kept
	return kept, placed
}

// southPortsBelowHeader moves the south pins of a container routed by its header alone to cells under its full box.
func (a *arranger) southPortsBelowHeader(id string, box drawioBox, ports []route.Port, placed []route.Shape) ([]route.Port, []route.Shape) {
	full := a.boxes[id]
	if full.Height != box.Height {
		var onHeader []route.Port
		for _, pin := range ports {
			if pin.Side != route.South {
				onHeader = append(onHeader, pin)
				continue
			}
			face := route.PortFace(route.Box(full), pin)
			cell := route.Box{X: face.X - dotPinSize/2, Y: full.bottom(), Width: dotPinSize, Height: dotPinSize}
			placed = append(placed, route.Shape{ID: id + ":" + pin.ID, Box: cell, Ports: []route.Port{
				{ID: pin.ID, Side: pin.Side, Offset: 0.5, Flush: true},
			}})
		}
		ports = onHeader
	}
	return ports, placed
}

func (a *arranger) insideSolidContainer(g routeGroup, id string, exempt map[string]bool) bool {
	for parent := g.tree.parents[id]; parent != ""; parent = g.tree.parents[parent] {
		if !exempt[parent] && parent != g.key && a.boxes[parent].contains(a.boxes[id]) {
			return true
		}
	}
	return false
}

func (a *arranger) routingHeader(node *Node, box drawioBox) drawioBox {
	box.Height = a.headroom(node)
	if a.headerInlets[node.ID] != 0 {
		width, _ := a.orthoLabelExtent(node)
		box.X += (box.Width - width) / 2
		box.Width = width
	}
	return box
}

func (a *arranger) inletWidth(node *Node, title float64) float64 {
	count := a.headerInlets[node.ID]
	if count == 0 {
		return title
	}
	return title + 2*(3*route.Clearance+float64(count)*(dotPinSize+route.Nudging))
}

// routePorts is where a node's drawn ports sit for the router: a port drawn
// on the border at a fraction is a pin of the node's shape; a positioned
// port, wherever it was put, is a shape of its own with a pin on its outer face.
func (a *arranger) routePorts(node *Node, box drawioBox) ([]route.Port, []route.Shape) {
	ports := a.ports.of(node)
	if len(ports) == 0 {
		return nil, nil
	}
	var pins []route.Port
	var shapes []route.Shape
	for _, port := range ports {
		if port.Geometry.placed() {
			shape, _ := a.portShape(node, box, port.ID, false)
			shapes = append(shapes, shape)
			continue
		}
		side, fraction := a.portPlace(node, port)
		size := float64(drawioPortSize)
		if length := box.Width; a.pixelPins {
			if !side.Vertical() {
				length = box.Height
			}
			fraction = halfPixel(fraction*length) / length
			size = dotPinSize
		}
		pins = append(pins, route.Port{ID: port.ID, Side: side, Offset: fraction, DrawnSize: size, Outside: a.pixelPins})
	}
	return pins, shapes
}

// portsRoom is the border length the drawn ports on the fuller of two
// opposite sides of a node take, so the node is drawn long enough for them.
func (a *arranger) portsRoom(node *Node, sides ...route.Side) float64 {
	if a.portRoom == nil {
		return 0
	}
	room := map[route.Side]float64{}
	widths := map[route.Side]float64{}
	counts := map[route.Side]int{}
	for _, port := range a.ports.of(node) {
		if !port.Geometry.placed() {
			side := a.portSide(port)
			width := a.portRoom(port)
			room[side] += width
			widths[side] = max(widths[side], width)
			counts[side]++
		}
	}
	longest := 0.0
	for _, side := range sides {
		if a.pixelPins && counts[side] > 1 {
			room[side] = widths[side] * float64(counts[side]+1)
		}
		longest = math.Max(longest, room[side])
	}
	return longest
}

// pinReach is how far the port squares on one side of a node reach past its border in a form
// drawing them outside it, as DOT does: room a container keeps there for a route to leave by.
func (a *arranger) pinReach(node *Node, side route.Side) float64 {
	if !a.pixelPins {
		return 0
	}
	for _, port := range a.ports.of(node) {
		if !port.Geometry.placed() && a.portSide(port) == side {
			return dotPinSize
		}
	}
	return 0
}

// portSide is the border a drawn port sits on: the form's choice, else the
// draw.io form's, inputs left, outputs right and the rest along the top.
func (a *arranger) portSide(port Port) route.Side {
	if a.side != nil {
		return a.side(port)
	}
	return routeSide(drawioPortSide(port))
}

// portPlace is where a node's drawn port sits on its border: its side and the
// fraction along it, the ports of a side spaced evenly in their order.
func (a *arranger) portPlace(node *Node, port Port) (route.Side, float64) {
	side := a.portSide(port)
	var peers []Port
	for _, p := range a.ports.of(node) {
		if a.portSide(p) == side {
			peers = append(peers, p)
		}
	}
	return side, float64(drawioPortIndex(peers, port)+1) / float64(len(peers)+1)
}

// portCellBox is a port cell's box on the page: its stated geometry at the
// port's size when it has one, else the square straddling its border.
func portCellBox(box drawioBox, side route.Side, fraction float64, g *Geometry) drawioBox {
	if g.placed() {
		size := drawioBox{Width: drawioPortSize, Height: drawioPortSize}
		if g.HasSize {
			size = drawioBox{Width: g.Width, Height: g.Height}
		}
		return drawioBox{X: g.X, Y: g.Y, Width: size.Width, Height: size.Height}
	}
	x, y := fraction, 0.0
	switch side {
	case route.West:
		x, y = 0, fraction
	case route.East:
		x, y = 1, fraction
	case route.South:
		y = 1
	}
	return drawioBox{
		X:      box.X + x*box.Width - drawioPortSize/2,
		Y:      box.Y + y*box.Height - drawioPortSize/2,
		Width:  drawioPortSize,
		Height: drawioPortSize,
	}
}

// portShape is a port cell of node as a shape of its own, named like the
// cell, with one flush pin at the middle of the face the edge leaves through:
// the face away from the owner, or the inner one for an edge into the owner.
func (a *arranger) portShape(node *Node, box drawioBox, portID string, inward bool) (route.Shape, bool) {
	if node == nil || portID == "" {
		return route.Shape{}, false
	}
	for _, port := range a.ports.of(node) {
		if port.ID != portID {
			continue
		}
		face, fraction := a.portPlace(node, port)
		cell := portCellBox(box, face, fraction, port.Geometry)
		if count := a.headerInlets[node.ID]; face == route.North && count != 0 && !port.Geometry.placed() {
			title, _ := a.orthoLabelExtent(node)
			verge := (box.Width - title) / 2
			pad := route.Clearance + dotPinSize/2
			slots := float64(count + 1)
			step := max(math.Floor(2*(verge-2*pad)/slots)/2, dotPinSize+dotBoundaryGap)
			first := halfPixel(box.X + (verge-step*float64(count-1))/2)
			cell.X = first + step*(math.Round(fraction*slots)-1) - cell.Width/2
		}
		if port.Geometry.placed() {
			face, _ = placedPortSide(box, port.Geometry)
		}
		if inward {
			face = opposite(face)
		}
		pin := route.Port{ID: port.ID, Side: face, Offset: 0.5, Flush: true}
		return route.Shape{ID: node.ID + ":" + port.ID, Box: route.Box(cell), Ports: []route.Port{pin}}, true
	}
	return route.Shape{}, false
}

func opposite(side route.Side) route.Side {
	switch side {
	case route.North:
		return route.South
	case route.South:
		return route.North
	case route.East:
		return route.West
	}
	return route.East
}

// routeSide is the router's side for the border a port direction puts it on.
func routeSide(side PortDirection) route.Side {
	switch side {
	case PortIn:
		return route.West
	case PortOut:
		return route.East
	}
	return route.North
}

// placedPortSide is the side a positioned port's centre is nearest and the
// fraction along it, as draw.io shows the port.
func placedPortSide(box drawioBox, g *Geometry) (route.Side, float64) {
	size := drawioBox{Width: drawioPortSize, Height: drawioPortSize}
	if g.HasSize {
		size = drawioBox{Width: g.Width, Height: g.Height}
	}
	cx, cy := g.X+size.Width/2, g.Y+size.Height/2
	fraction := func(v, from, span float64) float64 {
		if span <= 0 {
			return 0.5
		}
		return min(1, max(0, (v-from)/span))
	}
	side, best := route.North, cy-box.Y
	if d := box.right() - cx; d < best {
		side, best = route.East, d
	}
	if d := box.bottom() - cy; d < best {
		side, best = route.South, d
	}
	if cx-box.X < best {
		side = route.West
	}
	switch side {
	case route.North, route.South:
		return side, fraction(cx, box.X, box.Width)
	}
	return side, fraction(cy, box.Y, box.Height)
}

// drawioTree is the settled nodes by ID, each one's container, and the order
// they were settled in.
type drawioTree struct {
	nodes   map[string]*Node
	parents map[string]string
	order   []string
}

func (a *arranger) drawioTree(r *Rendering) drawioTree {
	tree := drawioTree{nodes: map[string]*Node{}, parents: map[string]string{}}
	var walk func(node *Node, parent string)
	walk = func(node *Node, parent string) {
		if _, ok := a.boxes[node.ID]; !ok {
			return
		}
		// A node shown in two places is one shape, where it first appears.
		if _, seen := tree.nodes[node.ID]; seen {
			return
		}
		tree.nodes[node.ID] = node
		tree.parents[node.ID] = parent
		tree.order = append(tree.order, node.ID)
		for _, child := range node.Children {
			walk(child, node.ID)
		}
	}
	for _, root := range r.Roots {
		walk(root, "")
	}
	return tree
}

// commonContainer is the innermost node holding both ends, one of them
// included when it holds the other; "" when they share none.
func (t drawioTree) commonContainer(a, b string) string {
	above := map[string]bool{}
	for p := a; p != ""; p = t.parents[p] {
		above[p] = true
	}
	for p := b; p != ""; p = t.parents[p] {
		if above[p] {
			return p
		}
	}
	return ""
}

// drawioRound trims a routed coordinate to a thousandth of a pixel.
func drawioRound(v float64) float64 { return math.Round(v*1000) / 1000 }

// sectionsOnly reports whether every node is a body section of its container.
func sectionsOnly(nodes []*Node) bool {
	for _, node := range nodes {
		if !bodySectionKind(node.Kind) {
			return false
		}
	}
	return len(nodes) > 0
}
