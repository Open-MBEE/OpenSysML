package view

import (
	"maps"
	"slices"
	"strconv"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/route"
)

func (w *dotWriter) routeObstructedAnchorPins(edges []Edge) []Edge {
	if w.lines != LinesOrtho {
		return edges
	}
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
		if path := w.routeAnchorPin(owner, member, pin); len(path) > 1 {
			if reversed {
				slices.Reverse(path)
			}
			edges[i].Route = path
			w.routed++
		}
	}
	return edges
}

func (w *dotWriter) routeAnchorPin(owner, member, pin string) []Point {
	container, boxed := w.boxes[owner]
	target, pinned := w.pins[pin]
	body, drawn := w.boxes[member]
	if !boxed || !pinned || !drawn {
		return nil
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
	from, to := anchor, target.centre()
	if !anchorPathBlocked(obstacles, []Point{from, target.toward(from)}) {
		return nil
	}
	side := body.nearestSide(to, Point{X: to.X - body.centre().X, Y: to.Y - body.centre().Y})
	portSide := [...]route.Side{leftSide: route.West, rightSide: route.East, topSide: route.North, bottomSide: route.South}[side]
	if !blockBody {
		portSide = opposite(portSide)
	}
	const halfAnchor = 0.5
	shapes := []route.Shape{
		{ID: "anchor", Box: route.Box{X: from.X - halfAnchor, Y: from.Y - halfAnchor, Width: 2 * halfAnchor, Height: 2 * halfAnchor}},
		{ID: "pin", Box: anchorRouteBox(target), Ports: []route.Port{{ID: "end", Side: portSide, Offset: 0.5, Flush: true}}},
	}
	for i, obstacle := range obstacles {
		shapes = append(shapes, route.Shape{ID: strconv.Itoa(i), Box: anchorRouteBox(obstacle)})
	}
	bounds := anchorRouteBox(container)
	routes, err := route.Routes(shapes, []route.Edge{{From: "anchor", To: "pin", ToPort: "end"}}, &bounds)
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
