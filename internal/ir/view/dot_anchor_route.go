package view

import (
	"maps"
	"slices"
	"strconv"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/route"
)

const dotHeaderPinPrefix = "header-pin:"

func (w *dotWriter) anchorPinEdge(edge Edge, i int) Edge {
	head, ok := w.headerPins[i]
	if !ok {
		return edge
	}
	end, point := &edge.From, edge.Route[0]
	if head {
		end, point = &edge.To, edge.Route[len(edge.Route)-1]
	}
	*end = dotHeaderPinPrefix + *end + ":" + strconv.Itoa(i)
	w.writeInvisiblePoint(*end, point, "  ")
	return edge
}

func (w *dotWriter) routeObstructedAnchorPins(edges []Edge) []Edge {
	if w.lines != LinesOrtho {
		return edges
	}
	used := map[Point]bool{}
	w.headerPins = map[int]bool{}
	for i, edge := range edges {
		if len(edge.Route) != 0 {
			continue
		}
		owner, member, pin := edge.From, edge.To, edge.ToPort
		reversed := edge.ToPort == "" && edge.FromPort != ""
		if reversed {
			owner, member, pin = edge.To, edge.From, edge.FromPort
		} else if edge.FromPort != "" {
			continue
		}
		if !w.clusters[owner] || w.clipped(owner, member) {
			continue
		}
		path, header := w.routeAnchorPin(owner, member, pin, edges, used)
		if len(path) > 1 {
			if header {
				used[path[0]] = true
				w.headerPins[i] = reversed
			}
			if reversed {
				slices.Reverse(path)
			}
			edges[i].Route = path
			w.routed++
		}
	}
	return edges
}

func (w *dotWriter) routeAnchorPin(owner, member, pin string, edges []Edge, used map[Point]bool) ([]Point, bool) {
	container, boxed := w.boxes[owner]
	target, pinned := w.pins[pin]
	body, drawn := w.boxes[member]
	if !boxed || !pinned || !drawn {
		return nil, false
	}
	anchor := w.anchorPoint(w.nodes.nodes[owner], container)
	// A cluster is transparent to its members, but an outside edge must
	// reach its pin from the outside rather than run across the cluster.
	blockBody := !w.clusters[member] || !body.holds(anchor)
	var obstacles []nodeBox
	for _, id := range slices.Sorted(maps.Keys(w.boxes)) {
		if !w.omitted[id] && (!w.clusters[id] || id == member && blockBody) {
			obstacles = append(obstacles, w.boxes[id])
		}
	}
	for _, id := range slices.Sorted(maps.Keys(w.pins)) {
		if id != pin {
			obstacles = append(obstacles, w.pins[id])
		}
	}
	for _, note := range w.noteBoxes {
		if !note.encloses(container) {
			obstacles = append(obstacles, note)
		}
	}
	for _, picture := range w.pictures {
		obstacles = append(obstacles, pictureBox(picture))
	}
	to := target.centre()
	if !anchorPathBlocked(obstacles, []Point{anchor, target.toward(anchor)}) {
		return nil, false
	}
	side := body.nearestSide(to, Point{X: to.X - body.centre().X, Y: to.Y - body.centre().Y})
	portSide := [...]route.Side{leftSide: route.West, rightSide: route.East, topSide: route.North, bottomSide: route.South}[side]
	if !blockBody {
		portSide = opposite(portSide)
	}
	bounds := anchorRouteBox(container)
	const minHeader, maxHeaderInset = 24, 42
	if height, ok := w.headroom(w.nodes.nodes[owner]); ok && height >= minHeader {
		headerObstacles := slices.Clone(obstacles)
		for _, id := range slices.Sorted(maps.Keys(w.boxes)) {
			if id != member && !w.omitted[id] && w.clusters[id] &&
				slices.Contains(w.enclosing[id], owner) && !slices.Contains(w.enclosing[member], id) {
				headerObstacles = append(headerObstacles, w.boxes[id])
			}
		}
		at := Point{X: body.centre().X, Y: container.low.Y + min(height/2, maxHeaderInset)}
		for used[at] {
			at.X += dotPinSize
		}
		if at.X < container.high.X-dotAnchorClearance && clearOf(headerObstacles, at) {
			if path := routeDOTAnchor(at, target, portSide, headerObstacles, bounds, true); len(path) > 0 {
				if blocked := w.anchorLaneObstacles(path, edges); len(blocked) > 0 {
					if alternate := routeDOTAnchor(at, target, portSide, append(headerObstacles, blocked...), bounds, true); len(alternate) > 0 &&
						len(w.anchorLaneObstacles(alternate, edges)) < len(blocked) {
						path = alternate
					}
					path = w.separateAnchorLanes(path, edges, container, headerObstacles)
				}
				return path, true
			}
		}
	}
	return routeDOTAnchor(anchor, target, portSide, obstacles, bounds, false), false
}

func routeDOTAnchor(from Point, target nodeBox, portSide route.Side, obstacles []nodeBox, bounds route.Box, header bool) []Point {
	const halfAnchor = 0.5
	anchor := route.Shape{ID: "anchor", Box: route.Box{X: from.X - halfAnchor, Y: from.Y - halfAnchor, Width: 2 * halfAnchor, Height: 2 * halfAnchor}}
	edge := route.Edge{From: "anchor", To: "pin", ToPort: "end"}
	if header {
		anchor.Box.Y = from.Y - 2*halfAnchor
		anchor.Ports = []route.Port{{ID: "start", Side: route.South, Offset: 0.5, Flush: true}}
		edge.FromPort = "start"
	}
	shapes := []route.Shape{
		anchor,
		{ID: "pin", Box: anchorRouteBox(target), Ports: []route.Port{{ID: "end", Side: portSide, Offset: 0.5, Flush: true}}},
	}
	for i, obstacle := range obstacles {
		shapes = append(shapes, route.Shape{ID: strconv.Itoa(i), Box: anchorRouteBox(obstacle)})
	}
	routes, err := route.Routes(shapes, []route.Edge{edge}, &bounds)
	if err != nil || len(routes) == 0 || len(routes[0].Points) < 2 {
		return nil
	}
	path := make([]Point, len(routes[0].Points))
	for i, pt := range routes[0].Points {
		path[i] = Point(pt)
	}
	// Extend the first leg from the router's small anchor box to the actual
	// point, keeping the leg orthogonal and the target pin unchanged.
	if path[0].X == path[1].X && len(path) > 2 {
		path[1].X = from.X
	} else if path[0].Y == path[1].Y && len(path) > 2 {
		path[1].Y = from.Y
	} else if path[1].X != from.X && path[1].Y != from.Y {
		return nil
	}
	path[0] = from
	if anchorPathBlocked(obstacles, path) {
		return nil
	}
	return path
}

func (w *dotWriter) anchorLaneObstacles(path []Point, edges []Edge) []nodeBox {
	var blocked []nodeBox
	for _, edge := range edges {
		if len(edge.Route) < 2 {
			continue
		}
		other := w.pinnedRoute(edge)
		for i := 1; i < len(path); i++ {
			for j := 1; j < len(other); j++ {
				a, b := other[j-1], other[j]
				if !anchorLanesTooClose(path[i-1], path[i], a, b) {
					continue
				}
				blocked = append(blocked, nodeBox{
					low:  Point{X: min(a.X, b.X) - 0.5, Y: min(a.Y, b.Y) - 0.5},
					high: Point{X: max(a.X, b.X) + 0.5, Y: max(a.Y, b.Y) + 0.5},
				})
			}
		}
	}
	return blocked
}

func (w *dotWriter) separateAnchorLanes(path []Point, edges []Edge, bounds nodeBox, obstacles []nodeBox) []Point {
	conflicts := len(w.anchorLaneObstacles(path, edges))
	for i := 1; i+2 < len(path) && conflicts > 0; i++ {
		for _, offset := range [...]float64{route.Nudging, -route.Nudging, route.Nudging / 2, -route.Nudging / 2} {
			candidate := shiftedAnchorLane(path, i, offset)
			if candidate == nil || !bounds.holds(candidate[i]) || !bounds.holds(candidate[i+1]) ||
				anchorPathBlocked(obstacles, candidate[i-1:i+3]) {
				continue
			}
			if count := len(w.anchorLaneObstacles(candidate, edges)); count < conflicts {
				path, conflicts = candidate, count
				break
			}
		}
	}
	return path
}

func shiftedAnchorLane(path []Point, i int, offset float64) []Point {
	prev, a, b, next := path[i-1], path[i], path[i+1], path[i+2]
	if a.X == b.X && a.Y != b.Y && prev.Y == a.Y && b.Y == next.Y {
		if (a.X-prev.X)*(a.X+offset-prev.X) <= 0 || (next.X-b.X)*(next.X-b.X-offset) <= 0 {
			return nil
		}
		a.X, b.X = a.X+offset, b.X+offset
	} else if a.Y == b.Y && a.X != b.X && prev.X == a.X && b.X == next.X {
		if (a.Y-prev.Y)*(a.Y+offset-prev.Y) <= 0 || (next.Y-b.Y)*(next.Y-b.Y-offset) <= 0 {
			return nil
		}
		a.Y, b.Y = a.Y+offset, b.Y+offset
	} else {
		return nil
	}
	shifted := slices.Clone(path)
	shifted[i], shifted[i+1] = a, b
	return shifted
}

func anchorLanesTooClose(a, b, c, d Point) bool {
	const separation = 3
	overlap := func(a, b, c, d float64) bool {
		return min(max(a, b), max(c, d))-max(min(a, b), min(c, d)) > separation
	}
	close := func(a, b float64) bool { return max(a, b)-min(a, b) < separation }
	return a.X == b.X && c.X == d.X && close(a.X, c.X) && overlap(a.Y, b.Y, c.Y, d.Y) ||
		a.Y == b.Y && c.Y == d.Y && close(a.Y, c.Y) && overlap(a.X, b.X, c.X, d.X)
}

func anchorRouteBox(box nodeBox) route.Box {
	width, height := box.size()
	return route.Box{X: box.low.X, Y: box.low.Y, Width: width, Height: height}
}

func anchorPathBlocked(obstacles []nodeBox, path []Point) bool {
	for i := 1; i < len(path); i++ {
		from, to := path[i-1], path[i]
		for _, b := range obstacles {
			lo, hi := 0.0, 1.0
			clip := func(start, end, low, high float64) bool {
				if start == end {
					return start > low && start < high
				}
				a, z := (low-start)/(end-start), (high-start)/(end-start)
				lo = max(lo, min(a, z))
				hi = min(hi, max(a, z))
				return lo < hi
			}
			if clip(from.X, to.X, b.low.X, b.high.X) && clip(from.Y, to.Y, b.low.Y, b.high.Y) {
				return true
			}
		}
	}
	return false
}
