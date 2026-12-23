package view

import (
	"encoding/json"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

func TestDOTOrthoContainerAnchorClearsAmplify(t *testing.T) {
	checkMixedViewAnchorEdge(t, "n1.0", "^input", "n1")
}

func TestDOTOrthoContainerAnchorClearsMix(t *testing.T) {
	checkMixedViewAnchorEdge(t, "n2.1", "b", "cluster_n2")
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
				if edge.Tail != graph.Objects[objects["n0"]].ID || edge.Head != graph.Objects[objects[pin]].ID {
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
