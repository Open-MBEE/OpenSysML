package view

import (
	"encoding/json"
	"math"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

func TestModernDOTOrthoPlacesSwimlaneSubflow(t *testing.T) {
	dot := graphvizPath(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "action-swimlane-ortho.sysml", "LaneSubflows::nestedView")
	lane := laneOf(t, drawing, "shape")
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			graph := renderOrthoSwimlanes(t, dot, drawing, style)
			laneBox := renderedOrthoLaneBox(t, graph[dotClusterName(lane.ID)])
			shape := lane.Children[0]
			shapeBox := renderedOrthoLaneBox(t, graph[dotClusterName(shape.ID)])
			if !laneBox.encloses(shapeBox) {
				t.Errorf("subflow %+v is outside lane %+v", shapeBox, laneBox)
			}
			for _, step := range shape.Children {
				if box := renderedOrthoLaneBox(t, graph[step.ID]); !shapeBox.encloses(box) {
					t.Errorf("%s %+v is outside subflow %+v", step.Name, box, shapeBox)
				}
			}
		})
	}
}

func TestModernDOTOrthoPacksSwimlaneFallback(t *testing.T) {
	dot := graphvizPath(t)
	t.Setenv(layout.EnvVar, "no-such-dot")
	for _, tc := range []struct {
		view          string
		width, height float64
	}{
		{"LaneSubflows::compactView", 160, 90},
		{"LaneSubflows::shortView", 100, 130},
	} {
		drawing := render(t, "action-swimlane-ortho.sysml", tc.view)
		lane := laneOf(t, drawing, "cut")
		for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
			t.Run(tc.view+"/"+string(style), func(t *testing.T) {
				graph := renderOrthoSwimlanes(t, dot, drawing, style)
				laneBox := renderedOrthoLaneBox(t, graph[dotClusterName(lane.ID)])
				if width, height := laneBox.size(); math.Abs(width-tc.width) > 0.1 || math.Abs(height-tc.height) > 0.1 {
					t.Errorf("lane is %g × %g, want %g × %g", width, height, tc.width, tc.height)
				}
				first := renderedOrthoLaneBox(t, graph[lane.Children[0].ID])
				second := renderedOrthoLaneBox(t, graph[lane.Children[1].ID])
				if !laneBox.encloses(first) || !laneBox.encloses(second) {
					t.Errorf("expected both actions inside lane %+v, got %+v and %+v", laneBox, first, second)
				}
				if tc.width == 160 && (first.high.X > second.low.X || first.low.Y != second.low.Y) {
					t.Errorf("expected one row, got %+v and %+v", first, second)
				}
			})
		}
	}
}

func TestModernDOTOrthoEnclosesStatedSwimlanes(t *testing.T) {
	dot := graphvizPath(t)
	t.Setenv(layout.EnvVar, dot)
	for _, tc := range []struct {
		view, flow string
	}{
		{"SpacedLanes::sizedView", "SpacedLanes::run"},
		{"OrthogonalReview::laneView", "OrthogonalReview::cycle"},
		{"LaneSubflows::nestedView", "LaneSubflows::mill"},
		{"LaneSubflows::compactView", "LaneSubflows::assemble"},
		{"LaneSubflows::shortView", "LaneSubflows::assemble"},
	} {
		drawing := render(t, "action-swimlane-ortho.sysml", tc.view)
		flow := findNode(t, drawing.Roots, tc.flow)
		for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
			t.Run(tc.view+"/"+string(style), func(t *testing.T) {
				graph := renderOrthoSwimlanes(t, dot, drawing, style)
				frame := renderedOrthoLaneBox(t, graph[dotClusterName(flow.ID)])
				for _, lane := range flow.Children {
					if lane.Kind != swimlaneKind {
						continue
					}
					box := renderedOrthoLaneBox(t, graph[dotClusterName(lane.ID)])
					if !frame.encloses(box) {
						t.Errorf("%s lane %+v is outside %s frame %+v", lane.Name, box, flow.Name, frame)
					}
					if lane.Geometry != nil && lane.Geometry.HasSize {
						if width, _ := box.size(); math.Abs(width-lane.Geometry.Width) > 0.1 {
							t.Errorf("%s lane is %g pt wide, want %g", lane.Name, width, lane.Geometry.Width)
						}
					}
				}
			})
		}
	}
}

func renderedOrthoLaneBox(t *testing.T, obj orthoSwimlaneObject) nodeBox {
	t.Helper()
	if obj.BB != "" {
		return graphvizBox(t, strings.Split(obj.BB, ","))
	}
	x, y, _ := strings.Cut(obj.Pos, ",")
	cx, cy := orthoLaneNumber(t, x), orthoLaneNumber(t, y)
	hw, hh := 36*orthoLaneNumber(t, obj.Width), 36*orthoLaneNumber(t, obj.Height)
	return nodeBox{low: Point{X: cx - hw, Y: cy - hh}, high: Point{X: cx + hw, Y: cy + hh}}
}

func TestModernDOTOrthoKeepsAuthoredSwimlanes(t *testing.T) {
	dot := graphvizPath(t)
	t.Setenv(layout.EnvVar, dot)
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		t.Run(string(style)+"/distinct titles", func(t *testing.T) {
			drawing := render(t, "action-swimlane-ortho.sysml", "SpacedLanes::sizedView")
			graph := renderOrthoSwimlanes(t, dot, drawing, style)
			for step, title := range map[string]string{"load": "line.'assembly arm'", "weld": "line.'assembly  arm'"} {
				lane := laneOf(t, drawing, step)
				cluster := graph[dotClusterName(lane.ID)]
				if !slices.ContainsFunc(cluster.Label, func(op struct{ Text string }) bool { return op.Text == title }) {
					t.Errorf("lane of %s did not draw %q: %+v", step, title, cluster.Label)
				}
				if !slices.ContainsFunc(cluster.Label, func(op struct{ Text string }) bool { return op.Text == "perform actions" }) {
					t.Errorf("lane of %s did not draw its perform actions detail: %+v", step, cluster.Label)
				}
			}
		})
		t.Run(string(style)+"/member inside lane", func(t *testing.T) {
			drawing := render(t, "action-swimlane-ortho.sysml", "OrthogonalReview::laneView")
			lane := laneOf(t, drawing, "load")
			graph := renderOrthoSwimlanes(t, dot, drawing, style)
			cluster := graph[dotClusterName(lane.ID)]
			box := graphvizBox(t, strings.Split(cluster.BB, ","))
			if width, _ := box.size(); width != 100 {
				t.Errorf("lane is %g pt wide, want 100", width)
			}
			for _, child := range lane.Children {
				if child.Name != "load" {
					continue
				}
				step := graph[child.ID]
				if !slices.Contains(cluster.Nodes, step.GVID) {
					t.Error("load is not in the lane's DOT subgraph")
				}
				x, y, _ := strings.Cut(step.Pos, ",")
				cx, cy := orthoLaneNumber(t, x), orthoLaneNumber(t, y)
				hw, hh := 36*orthoLaneNumber(t, step.Width), 36*orthoLaneNumber(t, step.Height)
				if !box.holds(Point{X: cx - hw, Y: cy - hh}) || !box.holds(Point{X: cx + hw, Y: cy + hh}) {
					t.Errorf("load at %g,%g is outside lane %+v", cx, cy, box)
				}
				if orthoLaneNumber(t, cluster.LWidth)*72 > 101 {
					t.Errorf("title is wider than its 100 pt lane: %s inches", cluster.LWidth)
				}
				return
			}
			t.Fatal("lane has no load action")
		})
	}
}

type orthoSwimlaneObject struct {
	Name, BB, Pos, Width, Height string
	LWidth                       string `json:"lwidth"`
	GVID                         int    `json:"_gvid"`
	Nodes                        []int
	Label                        []struct{ Text string } `json:"_ldraw_"`
}

func renderOrthoSwimlanes(t *testing.T, dot string, drawing *Rendering, style DrawingStyle) map[string]orthoSwimlaneObject {
	t.Helper()
	source, err := drawing.DOTWith(Options{Style: style, Lines: LinesOrtho, Direction: DirectionLeftRight})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(dot, "-Kneato", "-n2", "-Tjson")
	cmd.Stdin = strings.NewReader(source)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var graph struct{ Objects []orthoSwimlaneObject }
	if err := json.Unmarshal(out, &graph); err != nil {
		t.Fatal(err)
	}
	objects := make(map[string]orthoSwimlaneObject, len(graph.Objects))
	for _, obj := range graph.Objects {
		objects[obj.Name] = obj
	}
	return objects
}

func orthoLaneNumber(t *testing.T, text string) float64 {
	t.Helper()
	n, err := strconv.ParseFloat(text, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
