package view

import (
	"math"
	"strings"
)

func orthoLabelLayout(r *Rendering, options Options, arranged bool) (*dotWriter, *Rendering, []Edge) {
	prepare := func(model *Rendering) (*dotWriter, []Edge, []int) {
		w := newDOTWriter(model, options, arranged)
		edges := w.settleEdges(model, options.Unplaced)
		return w, edges, w.prepareOrthoLabels(edges)
	}
	w, edges, blocked := prepare(r)
	if !arranged || r.Canvas != nil || len(w.pictures) != 0 || len(w.notes) != 0 {
		return w, r, edges
	}
	const maxTrials = 96
	for trials := 0; len(blocked) != 0 && trials < maxTrials; {
		var improved bool
		for _, seam := range w.labelSeams(edges, blocked) {
			if trials == maxTrials {
				break
			}
			trials++
			trial := seam.open(r)
			next, nextEdges, nextBlocked := prepare(trial)
			if len(nextBlocked) >= len(blocked) {
				continue
			}
			low, high := 0.0, seam.space
			for high-low > 1 && trials < maxTrials {
				trials++
				seam.space = math.Floor((low + high) / 2)
				compact := seam.open(r)
				writer, compactEdges, remaining := prepare(compact)
				if len(remaining) > len(nextBlocked) {
					low = seam.space
				} else {
					high = seam.space
					next, trial, nextEdges, nextBlocked = writer, compact, compactEdges, remaining
				}
			}
			w, r, edges, blocked = next, trial, nextEdges, nextBlocked
			improved = true
			break
		}
		if !improved {
			break
		}
	}
	return w, r, edges
}

// A label seam opens an empty strip between tracks without changing the route topology.
type labelSeam struct {
	at, space  float64
	horizontal bool
}

func (w *dotWriter) labelSeams(edges []Edge, blocked []int) []labelSeam {
	obstacles := w.drawnBoxes()
	for id := range w.clusters {
		if box, ok := w.boxes[id]; ok {
			height, _ := w.headroom(w.nodes.nodes[id])
			box.high.Y = box.low.Y + height
			obstacles = append(obstacles, box)
		}
	}
	var seams []labelSeam
	seen := map[labelSeam]bool{}
	for _, i := range blocked {
		edge := edges[i]
		_, label, _ := w.edgeTexts(edge)
		width, height := dotTextExtent(strings.Split(label, "\n"), w.edgePts(edge))
		path := w.pinnedRoute(edge)
		add := func(at, extent float64, horizontal bool) {
			for _, side := range []float64{-0.25, 0.25} {
				for _, size := range []float64{0.5, 1, 2} {
					s := labelSeam{at + side, math.Ceil(size * (extent + labelGap)), horizontal}
					if !seen[s] && s.clear(obstacles) {
						seams = append(seams, s)
						seen[s] = true
					}
				}
			}
		}
		for j := 1; j < len(path); j++ {
			a, b := path[j-1], path[j]
			if a == b || a.X != b.X && a.Y != b.Y {
				continue
			}
			if a.Y == b.Y {
				add(a.Y, height, true)
				for _, segment := range w.segments {
					x := segment[0].X
					if x == segment[1].X && min(a.X, b.X) < x && x < max(a.X, b.X) {
						add(x, width, false)
					}
				}
			} else {
				add(a.X, width, false)
				for _, segment := range w.segments {
					y := segment[0].Y
					if y == segment[1].Y && min(a.Y, b.Y) < y && y < max(a.Y, b.Y) {
						add(y, height, true)
					}
				}
			}
		}
	}
	return seams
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
