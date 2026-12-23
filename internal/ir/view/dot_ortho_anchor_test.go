package view

import (
	"encoding/json"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view/route"
)

func TestDOTOrthoContainerAnchorClearsAmplify(t *testing.T) {
	checkMixedViewAnchorEdge(t, "n1.0", "^input", "n1")
}

func TestDOTOrthoContainerPinClearsUnrelatedCluster(t *testing.T) {
	checkMixedViewAnchorEdge(t, "n1.0", "^input", "cluster_n2")
}

func TestDOTOrthoContainerAnchorClearsMix(t *testing.T) {
	checkMixedViewAnchorEdge(t, "n2.1", "b", "cluster_n2")
}

func TestDOTOrthoContainerPinsReachHeader(t *testing.T) {
	checkMixedViewDOT(t, func(t *testing.T, source string) {
		box := regexp.MustCompile(`(?s)subgraph "cluster_n0" \{[^{}]*?\bbb="([^"]+)"`).FindStringSubmatch(source)
		if box == nil {
			t.Fatal("missing Amplifier bounding box")
		}
		bounds := strings.Split(box[1], ",")
		top := graphvizAnchorNumber(t, bounds[3])
		for _, pin := range []string{"n1.0", "n1.1", "n2.1"} {
			path := mixedViewDOTPath(t, source, pin)
			if path[0].Y < top-64 || path[0].Y > top {
				t.Errorf("route to %s starts at %v, away from header at y=%.2f", pin, path[0], top)
			}
		}
	})
}

func TestDOTOrthoContainerPinRoutesSeparate(t *testing.T) {
	checkMixedViewDOT(t, func(t *testing.T, source string) {
		for _, pair := range [][2]string{{"n2.0", "n2.1"}, {"n1.0", "n1.1"}, {"n1.0", "n2.1"}} {
			a, b := mixedViewDOTPath(t, source, pair[0]), mixedViewDOTPath(t, source, pair[1])
			for i := 1; i < len(a); i++ {
				for j := 1; j < len(b); j++ {
					if anchorLanesTooClose(a[i-1], a[i], b[j-1], b[j]) {
						t.Errorf("routes to %s and %s share lanes %v–%v and %v–%v", pair[0], pair[1], a[i-1], a[i], b[j-1], b[j])
					}
				}
			}
		}
	})
}

func TestDOTOrthoContainerPinLanesHaveRoom(t *testing.T) {
	checkMixedViewDOTDirections(t, func(t *testing.T, source string) {
		paths := mixedViewDOTRunPaths(t, source)
		for aIndex, a := range paths {
			for bIndex, b := range paths[aIndex+1:] {
				for i := 1; i < len(a); i++ {
					for j := 1; j < len(b); j++ {
						p, q, u, v := a[i-1], a[i], b[j-1], b[j]
						if p.Y == q.Y && u.Y == v.Y {
							p, q, u, v = Point{p.Y, p.X}, Point{q.Y, q.X}, Point{u.Y, u.X}, Point{v.Y, v.X}
						}
						if p.X == q.X && u.X == v.X {
							gap := math.Abs(p.X - u.X)
							overlap := min(max(p.Y, q.Y), max(u.Y, v.Y)) - max(min(p.Y, q.Y), min(u.Y, v.Y))
							if gap < 8 && overlap >= 8 || gap <= 2.5 && overlap > 2 {
								t.Errorf("runs %d and %d: gap %g, overlap %g at %v–%v and %v–%v", aIndex, aIndex+1+bIndex, gap, overlap, p, q, u, v)
							}
						}
					}
				}
			}
		}
	})
}

func TestDOTOrthoContainerRunClearsMixPins(t *testing.T) {
	checkMixedViewDOTDirections(t, func(t *testing.T, source string) {
		for _, pin := range []string{"n2.0", "n2.1"} {
			line := mixedViewDOTLine(t, source, dotQuote(pin)+" [shape=box,")
			box := labelBox(mixedViewDOTAttrPoint(t, line, "pos"), dotPinSize+6.02, dotPinSize+6.02)
			for _, other := range []string{"n1.0", "n1.1", "n2.0", "n2.1"} {
				if pin == other {
					continue
				}
				path := mixedViewDOTOptionalPath(t, source, other)
				for i := 1; i < len(path); i++ {
					if box.crossing(path[i-1], path[i]) > 0 {
						t.Errorf("route to %s comes within 3 units of pin %s: %v–%v", other, pin, path[i-1], path[i])
					}
				}
			}
			label := mixedViewDOTLine(t, source, dotQuote(pin+":label")+" [")
			at := mixedViewDOTAttrPoint(t, label, "pos")
			name := map[string]string{"n2.0": "a", "n2.1": "b"}[pin]
			labelBox := labelBox(at, dotPinLabelWidth(name)+6.02, max(dotPinPts*dotLineEm, dotLineHeight(dotPinPts))+6.02)
			for _, line := range strings.Split(source, "\n") {
				if !strings.Contains(line, " -> ") || !strings.Contains(line, `"header-pin:`) {
					continue
				}
				if pos := orthoPosAttr.FindStringSubmatch(line); pos != nil {
					path, _, _ := dotPosPoints(t, pos[1])
					for i := 1; i < len(path); i++ {
						if labelBox.crossing(path[i-1], path[i]) > 0 {
							t.Errorf("anchor route %v–%v comes within 3 units of %s label at %v", path[i-1], path[i], name, at)
						}
					}
				}
			}
		}
	})
}

func TestDOTOrthoContainerBindingLabelClearsMixBorder(t *testing.T) {
	checkMixedViewDOTDirections(t, func(t *testing.T, source string) {
		match := regexp.MustCompile(`(?s)subgraph "cluster_n2" \{[^{}]*?\bbb="([^"]+)"`).FindStringSubmatch(source)
		if match == nil {
			t.Fatal("missing mix bounding box")
		}
		xy := strings.Split(match[1], ",")
		lo, hi := graphvizAnchorPoint(t, xy[:2]), graphvizAnchorPoint(t, xy[2:])
		at := mixedViewDOTAttrPoint(t, mixedViewDOTLine(t, source, ` -> "n2.1" [`), "lp")
		height := dotLineHeight(dotEdgeFontPts)
		box := labelBox(at, dotTextWidth("=", dotEdgeFontPts, false)+6, height+6)
		for _, side := range [][2]Point{{lo, {X: hi.X, Y: lo.Y}}, {lo, {X: lo.X, Y: hi.Y}}, {hi, {X: lo.X, Y: hi.Y}}, {hi, {X: hi.X, Y: lo.Y}}} {
			if box.crossing(side[0], side[1]) > 0 {
				t.Fatalf("binding label at %v is within 3 units of mix border %v–%v", at, side[0], side[1])
			}
		}
		for _, path := range mixedViewDOTRunPaths(t, source) {
			for i := 1; i < len(path); i++ {
				if box.crossing(path[i-1], path[i]) > 0 {
					t.Errorf("route %v–%v comes within 3 units of the binding label at %v", path[i-1], path[i], at)
				}
			}
		}
	})
}

func TestDOTOrthoContainerRunDoesNotCrossMixPinApproach(t *testing.T) {
	checkMixedViewDOTDirections(t, func(t *testing.T, source string) {
		a, b := mixedViewDOTPath(t, source, "n2.0"), mixedViewDOTPath(t, source, "n2.1")
		a, b = compactMixedViewDOTPath(a), compactMixedViewDOTPath(b)
		stub, tip := a[len(a)-2], a[len(a)-1]
		for i := 1; i < len(b); i++ {
			p, q := b[i-1], b[i]
			inside := func(a, b, x float64) bool { return min(a, b) < x && x < max(a, b) }
			if stub.Y == tip.Y && p.X == q.X && inside(stub.X, tip.X, p.X) && inside(p.Y, q.Y, tip.Y) ||
				stub.X == tip.X && p.Y == q.Y && inside(stub.Y, tip.Y, p.Y) && inside(p.X, q.X, tip.X) {
				t.Errorf("a pin approach %v–%v crosses b route %v–%v", stub, tip, p, q)
			}
		}
	})
}

func TestModernDOTOrthoContainerBindingKeepsRoute(t *testing.T) {
	t.Setenv(layout.EnvVar, installedDot(t))
	r := render(t, "interconnection-constraints.sysml", "ParametricViews::mixedView")
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		for _, dir := range []Direction{DirectionLeftRight, DirectionRightLeft, DirectionTopBottom, DirectionBottomTop} {
			for _, ports := range []Ports{PortsMinimal, PortsFull} {
				t.Run(string(style)+"/"+string(dir)+"/"+string(ports), func(t *testing.T) {
					options := orthoOptions
					options.Style, options.Direction, options.Ports = style, dir, ports
					source, err := r.DOTWith(options)
					if err != nil {
						t.Fatal(err)
					}
					path := mixedViewDOTPath(t, source, "n2.1")
					for i := 1; i < len(path); i++ {
						if a, b := path[i-1], path[i]; a.X != b.X && a.Y != b.Y {
							t.Errorf("binding route segment %v–%v is diagonal", a, b)
						}
					}
					mixedViewDOTAttrPoint(t, mixedViewDOTLine(t, source, ` -> "n2.1" [`), "lp")
					match := regexp.MustCompile(`(?s)subgraph "cluster_n2" \{[^{}]*?\bbb="([^"]+)"`).FindStringSubmatch(source)
					if match == nil {
						t.Fatal("missing mix bounding box")
					}
					xy := strings.Split(match[1], ",")
					mix := nodeBox{low: graphvizAnchorPoint(t, xy[:2]), high: graphvizAnchorPoint(t, xy[2:])}
					for i := 1; i < len(path); i++ {
						if mix.crossing(path[i-1], path[i]) > 0 {
							t.Errorf("binding route %v–%v crosses Mix", path[i-1], path[i])
						}
					}
					gain := mixedViewDOTPath(t, source, "n1.1")
					header := regexp.MustCompile(`(?s)subgraph "cluster_n0" \{[^{}]*?\bbb="([^"]+)"`).FindStringSubmatch(source)
					if header == nil {
						t.Fatal("missing Amplifier bounding box")
					}
					top := graphvizAnchorNumber(t, strings.Split(header[1], ",")[3])
					if gain[0].Y < top-64 || gain[0].Y > top {
						t.Errorf("gainIn route starts at %v, outside the Amplifier header strip at y=%g", gain[0], top)
					}
					for i := 1; i < len(gain); i++ {
						if mix.crossing(gain[i-1], gain[i]) > 0 {
							t.Errorf("gainIn route %v–%v crosses unrelated Mix", gain[i-1], gain[i])
						}
					}
				})
			}
		}
	}
}

func mixedViewDOTRunPaths(t *testing.T, source string) [][]Point {
	t.Helper()
	var paths [][]Point
	for _, line := range strings.Split(source, "\n") {
		if !strings.Contains(line, " -> ") {
			continue
		}
		if pos := orthoPosAttr.FindStringSubmatch(line); pos != nil {
			path, _, _ := dotPosPoints(t, pos[1])
			paths = append(paths, compactMixedViewDOTPath(path))
		}
	}
	return paths
}

func compactMixedViewDOTPath(path []Point) []Point {
	points := make([]route.Point, len(path))
	for i, p := range path {
		points[i] = route.Point(p)
	}
	points = route.CompactRoute(points)
	for i, p := range points {
		path[i] = Point(p)
	}
	return path[:len(points)]
}

func mixedViewDOTLine(t *testing.T, source, fragment string) string {
	t.Helper()
	for _, line := range strings.Split(source, "\n") {
		if strings.Contains(line, fragment) {
			return line
		}
	}
	t.Fatalf("missing %s", fragment)
	return ""
}

func mixedViewDOTAttrPoint(t *testing.T, line, attr string) Point {
	t.Helper()
	match := regexp.MustCompile(`\b` + attr + `="([^"]+)"`).FindStringSubmatch(line)
	if match == nil {
		t.Fatalf("missing %s: %s", attr, line)
	}
	return graphvizAnchorPoint(t, strings.Split(strings.TrimSuffix(match[1], "!"), ","))
}

func checkMixedViewDOT(t *testing.T, check func(*testing.T, string)) {
	t.Helper()
	checkMixedViewDOTIn(t, check, DirectionLeftRight, DirectionRightLeft)
}

func checkMixedViewDOTDirections(t *testing.T, check func(*testing.T, string)) {
	t.Helper()
	checkMixedViewDOTIn(t, check, DirectionLeftRight, DirectionRightLeft, DirectionTopBottom, DirectionBottomTop)
}

func checkMixedViewDOTIn(t *testing.T, check func(*testing.T, string), directions ...Direction) {
	t.Helper()
	t.Setenv(layout.EnvVar, installedDot(t))
	r := render(t, "interconnection-constraints.sysml", "ParametricViews::mixedView")
	for _, dir := range directions {
		t.Run(string(dir), func(t *testing.T) {
			options := orthoOptions
			options.Direction = dir
			source, err := r.DOTWith(options)
			if err != nil {
				t.Fatal(err)
			}
			check(t, source)
		})
	}
}

func mixedViewDOTPath(t *testing.T, source, to string) []Point {
	t.Helper()
	if points := mixedViewDOTOptionalPath(t, source, to); points != nil {
		return points
	}
	t.Fatalf("missing route to %s", to)
	return nil
}

func mixedViewDOTOptionalPath(t *testing.T, source, to string) []Point {
	t.Helper()
	for _, line := range strings.Split(source, "\n") {
		if !strings.Contains(line, " -> "+dotQuote(to)+" [") {
			continue
		}
		if pos := orthoPosAttr.FindStringSubmatch(line); pos != nil {
			points, _, _ := dotPosPoints(t, pos[1])
			return points
		}
	}
	return nil
}

func checkMixedViewAnchorEdge(t *testing.T, pin, label, obstacle string) {
	t.Helper()
	dot := installedDot(t)
	t.Setenv(layout.EnvVar, dot)
	r := render(t, "interconnection-constraints.sysml", "ParametricViews::mixedView")
	for _, dir := range []Direction{DirectionLeftRight, DirectionRightLeft} {
		t.Run(string(dir), func(t *testing.T) {
			options := orthoOptions
			options.Direction = dir
			source, err := r.DOTWith(options)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(dot, "-Kneato", "-n2", "-Tjson")
			cmd.Stdin = strings.NewReader(source)
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			var graph struct {
				Objects []struct {
					Name, Label, XLabel, Pos, Width, Height, BB string
					ID                                          int `json:"_gvid"`
				}
				Edges []struct {
					Tail, Head int
					Pos        string
				}
			}
			if err := json.Unmarshal(out, &graph); err != nil {
				t.Fatal(err)
			}
			objects := make(map[string]int, len(graph.Objects))
			for i, obj := range graph.Objects {
				objects[obj.Name] = i
			}
			for _, name := range []string{"n0", pin, obstacle} {
				if _, ok := objects[name]; !ok {
					t.Fatalf("missing Graphviz object %s", name)
				}
			}
			got := graph.Objects[objects[pin]].XLabel
			if i, ok := objects[pin+":label"]; ok {
				got = graph.Objects[i].Label
			}
			if got != label {
				t.Fatalf("pin %s label = %q, want %q", pin, got, label)
			}
			box := graph.Objects[objects[obstacle]]
			var lo, hi Point
			if box.BB != "" {
				b := strings.Split(box.BB, ",")
				if len(b) != 4 {
					t.Fatalf("invalid Graphviz bounding box %q", box.BB)
				}
				lo = graphvizAnchorPoint(t, b[:2])
				hi = graphvizAnchorPoint(t, b[2:])
			} else {
				centre := graphvizAnchorPoint(t, strings.Split(box.Pos, ","))
				halfWidth, halfHeight := graphvizAnchorNumber(t, box.Width)*36, graphvizAnchorNumber(t, box.Height)*36
				lo = Point{X: centre.X - halfWidth, Y: centre.Y - halfHeight}
				hi = Point{X: centre.X + halfWidth, Y: centre.Y + halfHeight}
			}
			for _, edge := range graph.Edges {
				if edge.Head != graph.Objects[objects[pin]].ID {
					continue
				}
				tail := false
				for _, obj := range graph.Objects {
					if obj.ID == edge.Tail && (obj.Name == "n0" || strings.HasPrefix(obj.Name, dotHeaderPinPrefix+"n0:")) {
						tail = true
						break
					}
				}
				if !tail {
					continue
				}
				if edge.Pos == "" {
					t.Fatalf("missing Graphviz path to %s", label)
				}
				points, _, _ := dotPosPoints(t, edge.Pos)
				if len(points) < 4 || (len(points)-1)%3 != 0 {
					t.Fatalf("want a Graphviz spline to %s, got %q", label, edge.Pos)
				}
				for i := 0; i+3 < len(points); i += 3 {
					for j := 0; j <= 100; j++ {
						u := float64(j) / 100
						v := 1 - u
						a, b, c, d := v*v*v, 3*v*v*u, 3*v*u*u, u*u*u
						x := a*points[i].X + b*points[i+1].X + c*points[i+2].X + d*points[i+3].X
						y := a*points[i].Y + b*points[i+1].Y + c*points[i+2].Y + d*points[i+3].Y
						if x > lo.X+1 && x < hi.X-1 && y > lo.Y+1 && y < hi.Y-1 {
							t.Fatalf("edge to %s crosses %s at (%.1f, %.1f): %s", label, obstacle, x, y, edge.Pos)
						}
					}
				}
				return
			}
			t.Fatalf("missing Graphviz edge to %s", label)
		})
	}
}

func graphvizAnchorPoint(t *testing.T, xy []string) Point {
	t.Helper()
	if len(xy) != 2 {
		t.Fatalf("invalid Graphviz point %v", xy)
	}
	return Point{X: graphvizAnchorNumber(t, xy[0]), Y: graphvizAnchorNumber(t, xy[1])}
}

func graphvizAnchorNumber(t *testing.T, s string) float64 {
	t.Helper()
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
