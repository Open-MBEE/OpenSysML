package view

import "math"

// layoutTrial is one prepared layout: its writer, the model it draws, its settled edges and the labels left blocked.
type layoutTrial struct {
	writer  *dotWriter
	model   *Rendering
	edges   []Edge
	blocked blockedOrthoLabels
}

func orthoLabelLayout(r *Rendering, options Options, arranged bool) (*dotWriter, *Rendering, []Edge, blockedOrthoLabels) {
	prepare := func(model *Rendering) layoutTrial {
		w := newDOTWriter(model, options, arranged)
		edges := w.settleEdges(model, options.Unplaced)
		if arranged {
			edges = w.routeObstructedAnchorPins(edges)
		}
		return layoutTrial{w, model, edges, w.prepareOrthoLabels(edges)}
	}
	current := prepare(r)
	if !arranged || r.Canvas != nil || len(current.writer.pictures) != 0 || len(current.writer.notes) != 0 {
		return current.writer, current.model, current.edges, current.blocked
	}
	const maxTrials = 256
	for trials := 0; len(current.blocked) != 0 && trials < maxTrials; {
		var improved bool
		var deferred []layoutTrial
		for _, seam := range current.writer.labelSeams(current.edges, current.blocked) {
			if trials == maxTrials {
				break
			}
			trials++
			next := prepare(seam.open(current.model))
			if !next.blocked.fewerThan(current.blocked) {
				if len(next.blocked) <= len(current.blocked) && !current.blocked.containedIn(next.blocked) {
					deferred = append(deferred, next)
				}
				continue
			}
			current = narrowSeam(seam, current.model, next, prepare, &trials, maxTrials)
			improved = true
			break
		}
		if !improved {
			if cleared, ok := clearDeferred(deferred, prepare, &trials, maxTrials); ok {
				current = cleared
			}
			break
		}
	}
	return current.writer, current.model, current.edges, current.blocked
}

// narrowSeam bisects a seam that unblocked labels down to the least space that still unblocks them.
func narrowSeam(seam labelSeam, r *Rendering, best layoutTrial, prepare func(*Rendering) layoutTrial, trials *int, maxTrials int) layoutTrial {
	low, high := 0.0, seam.space
	for high-low > 1 && *trials < maxTrials {
		*trials++
		seam.space = math.Floor((low + high) / 2)
		compact := prepare(seam.open(r))
		if !compact.blocked.containedIn(best.blocked) {
			low = seam.space
		} else {
			high = seam.space
			best = compact
		}
	}
	return best
}

// clearDeferred opens one more seam in each layout that moved the blocked labels and returns the first left with none.
func clearDeferred(deferred []layoutTrial, prepare func(*Rendering) layoutTrial, trials *int, maxTrials int) (layoutTrial, bool) {
	for _, partial := range deferred {
		for _, seam := range partial.writer.labelSeams(partial.edges, partial.blocked) {
			if *trials == maxTrials {
				return layoutTrial{}, false
			}
			*trials++
			if next := prepare(seam.open(partial.model)); len(next.blocked) == 0 {
				next.blocked = nil
				return next, true
			}
		}
	}
	return layoutTrial{}, false
}

// A label seam opens an empty strip between tracks without changing the route topology.
type labelSeam struct {
	at, space  float64
	horizontal bool
}

// seamSet collects the distinct seams that clear the drawn boxes, in the order they are proposed.
type seamSet struct {
	obstacles []nodeBox
	seams     []labelSeam
	seen      map[labelSeam]bool
}

func (s *seamSet) add(at, extent float64, horizontal bool) {
	for _, side := range []float64{-0.25, 0.25} {
		for _, size := range []float64{0.5, 1, 2} {
			seam := labelSeam{at + side, math.Ceil(size * (extent + labelGap)), horizontal}
			if !s.seen[seam] && seam.clear(s.obstacles) {
				s.seams = append(s.seams, seam)
				s.seen[seam] = true
			}
		}
	}
}

func (w *dotWriter) labelSeams(edges []Edge, blocked blockedOrthoLabels) []labelSeam {
	obstacles := w.drawnBoxes()
	for id := range w.clusters {
		if box, ok := w.boxes[id]; ok {
			height, _ := w.headroom(w.nodes.nodes[id])
			box.high.Y = box.low.Y + height
			obstacles = append(obstacles, box)
		}
	}
	set := &seamSet{obstacles: obstacles, seen: map[labelSeam]bool{}}
	for _, label := range blocked {
		w.seamsAtCrossings(set, label)
	}
	for _, label := range blocked {
		if label.pin == "" {
			w.seamsAlongRoute(set, label, w.pinnedRoute(edges[label.edge]))
		}
	}
	for _, label := range blocked {
		if label.pin != "" {
			w.seamsAtPin(set, label)
		}
	}
	for _, label := range blocked {
		w.seamsAtSegments(set, label)
	}
	return set.seams
}

// seamsAtCrossings proposes a seam at each drawn segment the label's first position crosses.
func (w *dotWriter) seamsAtCrossings(set *seamSet, label orthoLabel) {
	box := label.first
	for _, segment := range w.segments {
		a, b := segment[0], segment[1]
		if a == b || box.crossing(a, b) <= 0 {
			continue
		}
		if a.X == b.X {
			set.add(a.X, box.high.X-box.low.X, false)
		} else if a.Y == b.Y {
			set.add(a.Y, box.high.Y-box.low.Y, true)
		}
	}
}

// seamsAlongRoute proposes seams at each leg of the label's own route and at the segments crossing that leg.
func (w *dotWriter) seamsAlongRoute(set *seamSet, label orthoLabel, path []Point) {
	width, height := label.width, label.height
	for j := 1; j < len(path); j++ {
		a, b := path[j-1], path[j]
		if a == b || a.X != b.X && a.Y != b.Y {
			continue
		}
		if a.Y == b.Y {
			set.add(a.Y, height, true)
			for _, segment := range w.segments {
				x := segment[0].X
				if x == segment[1].X && min(a.X, b.X) < x && x < max(a.X, b.X) {
					set.add(x, width, false)
				}
			}
			continue
		}
		set.add(a.X, width, false)
		for _, segment := range w.segments {
			y := segment[0].Y
			if y == segment[1].Y && min(a.Y, b.Y) < y && y < max(a.Y, b.Y) {
				set.add(y, height, true)
			}
		}
	}
}

// seamsAtPin proposes seams above and below a pinned label's pin and at the vertical segments near it.
func (w *dotWriter) seamsAtPin(set *seamSet, label orthoLabel) {
	box := w.pins[label.pin]
	set.add(box.low.Y, label.height, true)
	set.add(box.high.Y, label.height, true)
	for _, segment := range w.segments {
		a, b := segment[0], segment[1]
		if a.X == b.X && math.Abs(a.X-box.centre().X) <= label.width+labelGap {
			set.add(a.X, label.width, false)
		}
	}
}

// seamsAtSegments proposes a seam at every drawn axis-aligned segment.
func (w *dotWriter) seamsAtSegments(set *seamSet, label orthoLabel) {
	for _, segment := range w.segments {
		a, b := segment[0], segment[1]
		if a != b && a.X == b.X {
			set.add(a.X, label.width, false)
		} else if a != b && a.Y == b.Y {
			set.add(a.Y, label.height, true)
		}
	}
}

func (s labelSeam) clear(boxes []nodeBox) bool {
	for _, box := range boxes {
		low, high := box.low.X, box.high.X
		if s.horizontal {
			low, high = box.low.Y, box.high.Y
		}
		if low < s.at && s.at < high {
			return false
		}
	}
	return true
}

func (s labelSeam) open(r *Rendering) *Rendering {
	out := r.Clone()
	shift := func(value float64) float64 {
		if value > s.at {
			return value + s.space
		}
		return value
	}
	move := func(g *Geometry) {
		if !g.placed() {
			return
		}
		if s.horizontal {
			g.Y, g.Height = shift(g.Y), shift(g.Y+g.Height)-shift(g.Y)
		} else {
			g.X, g.Width = shift(g.X), shift(g.X+g.Width)-shift(g.X)
		}
	}
	for _, node := range out.nodeTree().nodes {
		move(node.Geometry)
		for _, port := range node.Ports {
			move(port.Geometry)
		}
	}
	for i := range out.Edges {
		for j := range out.Edges[i].Route {
			p := &out.Edges[i].Route[j]
			if s.horizontal {
				p.Y = shift(p.Y)
			} else {
				p.X = shift(p.X)
			}
		}
	}
	return out
}
