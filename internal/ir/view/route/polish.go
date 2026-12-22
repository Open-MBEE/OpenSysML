package route

import "math"

const (
	pixelJog         = 1.0
	strokeSeparation = 3
)

// Polish straightens pixel jogs and separates touching lanes in routes indexed by edge index.
// Only edges in this group may move, within its original scene.
func Polish(routes []Route, edges []Edge, shapes []Shape, bounds *Box) {
	sc := scene{routes: routes, ends: make(map[int][2]string, len(edges)), bounds: bounds}
	faces := make(map[string]Box, len(shapes))
	for _, shape := range shapes {
		sc.obstacles = append(sc.obstacles, obstacle{id: shape.ID, Obstacle: RoutingObstacle(shape)})
		faces[shape.ID] = shape.Box
	}
	for _, edge := range edges {
		sc.ends[edge.Index] = [2]string{edge.From, edge.To}
	}
	for _, edge := range edges {
		if edge.Index < 0 || edge.Index >= len(routes) || routes[edge.Index].Index != edge.Index {
			continue
		}
		current := &routes[edge.Index]
		p := lanePolisher{scene: &sc, edge: edge, faces: faces, shapes: shapes}
		current.Points = p.removePixelJogs(current.Points)
		current.Points = p.separateLanes(current.Points)
	}
}

type lanePolisher struct {
	*scene
	edge   Edge
	faces  map[string]Box
	shapes []Shape
}

func (p lanePolisher) removePixelJogs(points []Point) []Point {
	for i := 1; i+2 < len(points); {
		first, okFirst := orthogonalSegment(points[i-1], points[i])
		jog, okJog := orthogonalSegment(points[i], points[i+1])
		last, okLast := orthogonalSegment(points[i+1], points[i+2])
		if okFirst && okJog && okLast && jog.length <= pixelJog &&
			first.axis == last.axis && first.axis != jog.axis && first.direction == last.direction {
			firstLane, lastLane := lane(points[i], first.axis), lane(points[i+1], last.axis)
			// Keep the source attachment when both ends can move.
			if i+2 == len(points)-1 {
				if candidate := p.shiftLane(points, i+1, last.axis, firstLane); candidate != nil {
					points = candidate
					continue
				}
			}
			if i == 1 {
				if candidate := p.shiftLane(points, i-1, first.axis, lastLane); candidate != nil {
					points = candidate
					continue
				}
			}
		}
		i++
	}
	return points
}

func (p lanePolisher) separateLanes(points []Point) []Point {
	for i := 0; i+1 < len(points); {
		seg, ok := orthogonalSegment(points[i], points[i+1])
		if !ok || !p.nearLane(points[i], points[i+1]) {
			i++
			continue
		}
		before := len(points)
		for _, delta := range []float64{Nudging, -Nudging, Nudging / 2, -Nudging / 2} {
			if candidate := p.shiftLane(points, i, seg.axis, lane(points[i], seg.axis)+delta); candidate != nil {
				points = candidate
				break
			}
		}
		if len(points) < before {
			i = max(0, i-1)
		} else {
			i++
		}
	}
	return points
}

func lane(point Point, direction axis) float64 {
	if direction == horizontal {
		return point.Y
	}
	return point.X
}

func (p lanePolisher) shiftLane(points []Point, i int, direction axis, at float64) []Point {
	candidate := append([]Point(nil), points...)
	for j := i; j <= i+1; j++ {
		if direction == horizontal {
			candidate[j].Y = at
		} else {
			candidate[j].X = at
		}
		if p.bounds != nil && !inside(candidate[j], *p.bounds) {
			return nil
		}
	}
	if i == 0 && !p.slidesOnFace(candidate[0], direction, p.edge.From, p.edge.FromPort) ||
		i+2 == len(points) && !p.slidesOnFace(candidate[i+1], direction, p.edge.To, p.edge.ToPort) {
		return nil
	}
	for j := max(0, i-1); j <= min(i+1, len(points)-2); j++ {
		a, b := candidate[j], candidate[j+1]
		if a == b {
			continue
		}
		before, okBefore := orthogonalSegment(points[j], points[j+1])
		after, okAfter := orthogonalSegment(a, b)
		if !okBefore || !okAfter || before.axis != after.axis || before.direction != after.direction ||
			crossesObstacle(p.edge.Index, a, b, p.scene) || crossesPort(a, b, p.edge, p.shapes) || p.nearLane(a, b) {
			return nil
		}
	}
	candidate = CompactRoute(candidate)
	if addsCrossings(p.edge.Index, points, candidate, p.scene.routes) {
		return nil
	}
	return candidate
}

func (p lanePolisher) slidesOnFace(point Point, direction axis, id, port string) bool {
	box, ok := p.faces[id]
	if !ok || port != "" {
		return false
	}
	x, y := point.X, point.Y
	if direction == horizontal {
		return y > box.Y && y < box.Y+box.Height &&
			(math.Abs(x-box.X) <= pixelJog/2 || math.Abs(x-box.X-box.Width) <= pixelJog/2)
	}
	return x > box.X && x < box.X+box.Width &&
		(math.Abs(y-box.Y) <= pixelJog/2 || math.Abs(y-box.Y-box.Height) <= pixelJog/2)
}

func (p lanePolisher) nearLane(a, b Point) bool {
	for _, other := range p.scene.routes {
		if other.Index == p.edge.Index {
			continue
		}
		for i := 1; i < len(other.Points); i++ {
			if lanesWithin(a, b, other.Points[i-1], other.Points[i], strokeSeparation) {
				return true
			}
		}
	}
	return false
}
