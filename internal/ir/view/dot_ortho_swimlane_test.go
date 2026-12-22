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
	for _, tc := range []struct{ view, action string }{
		{"LaneSubflows::nestedView", "shape"},
		{"NestedReview::nestedView", "build"},
	} {
		drawing := render(t, "action-swimlane-ortho.sysml", tc.view)
		lane := laneOf(t, drawing, tc.action)
		subflow := findNode(t, lane.Children, tc.action)
		for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
			t.Run(tc.view+"/"+string(style), func(t *testing.T) {
				graph := renderOrthoSwimlanes(t, dot, drawing, style)
				laneBox := renderedOrthoLaneBox(t, graph[dotClusterName(lane.ID)])
				cluster := graph[dotClusterName(subflow.ID)]
				frame := renderedOrthoLaneBox(t, cluster)
				if !laneBox.encloses(frame) {
					t.Errorf("subflow %+v is outside lane %+v", frame, laneBox)
				}
				for _, step := range subflow.Children {
					obj := graph[step.ID]
					if box := renderedOrthoLaneBox(t, obj); !frame.encloses(box) || !slices.Contains(cluster.Nodes, obj.GVID) {
						t.Errorf("%s %+v is outside subflow %+v", step.Name, box, frame)
					}
				}
			})
		}
	}
}

func TestModernDOTOrthoPacksSwimlaneFallback(t *testing.T) {
	dot := graphvizPath(t)
	t.Setenv(layout.EnvVar, "no-such-dot")
	for _, tc := range []struct {
		view, first   string
		width, height float64
	}{
		{"LaneSubflows::compactView", "cut", 160, 90},
		{"LaneSubflows::shortView", "cut", 100, 130},
		{"WrapReview::laneView", "load", 168, 90},
	} {
		drawing := render(t, "action-swimlane-ortho.sysml", tc.view)
		lane := laneOf(t, drawing, tc.first)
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
				if tc.height == 90 && (first.high.X > second.low.X || first.low.Y != second.low.Y) {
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

func TestModernDOTOrthoPacksAuthoredLaneInFlowDirection(t *testing.T) {
	dot := graphvizPath(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "action-swimlane-ortho.sysml", "SizedLaneReview::directionView")
	lane := laneOf(t, drawing, "load")
	load, weld := findNode(t, lane.Children, "load"), findNode(t, lane.Children, "weld")
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		for _, direction := range Directions() {
			t.Run(string(style)+"/"+string(direction), func(t *testing.T) {
				graph := renderOrthoSwimlanesIn(t, dot, drawing, style, direction)
				box := renderedOrthoLaneBox(t, graph[dotClusterName(lane.ID)])
				first, second := renderedOrthoLaneBox(t, graph[load.ID]), renderedOrthoLaneBox(t, graph[weld.ID])
				inOrder := map[Direction]bool{
					DirectionLeftRight: first.high.X <= second.low.X,
					DirectionRightLeft: first.low.X >= second.high.X,
					DirectionTopBottom: first.low.Y >= second.high.Y,
					DirectionBottomTop: first.high.Y <= second.low.Y,
				}
				if !box.encloses(first) || !box.encloses(second) || !inOrder[direction] {
					t.Errorf("load %+v and weld %+v are not in %s order inside lane %+v", first, second, direction, box)
				}
			})
		}
	}
}

func TestModernDOTOrthoKeepsLaneClearOfTerminal(t *testing.T) {
	dot := graphvizPath(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "action-swimlane-ortho.sysml", "WrapReview::laneView")
	lane := laneOf(t, drawing, "load")
	load, weld := findNode(t, lane.Children, "load"), findNode(t, lane.Children, "weld")
	done := findNode(t, drawing.Roots, "done")
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			graph := renderOrthoSwimlanes(t, dot, drawing, style)
			box := renderedOrthoLaneBox(t, graph[dotClusterName(lane.ID)])
			first, second := renderedOrthoLaneBox(t, graph[load.ID]), renderedOrthoLaneBox(t, graph[weld.ID])
			if !box.encloses(first) || !box.encloses(second) || first.high.X > second.low.X || first.low.Y != second.low.Y {
				t.Errorf("expected one row in lane %+v, got %+v and %+v", box, first, second)
			}
			end := renderedOrthoLaneBox(t, graph[done.ID])
			if box.overlap(end) > 0 {
				t.Errorf("terminal %+v overlaps lane %+v", end, box)
			}
		})
	}
}

func TestModernDOTOrthoClearsLaneAndLayeredSiblings(t *testing.T) {
	dot := graphvizPath(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "action-swimlane-ortho.sysml", "LaneClearance::clearanceView")
	lane := laneOf(t, drawing, "work")
	fetch := findNode(t, drawing.Roots, "fetch")
	ship := findNode(t, drawing.Roots, "ship")
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			graph := renderOrthoSwimlanesIn(t, dot, drawing, style, DirectionTopBottom)
			laneBox := renderedOrthoLaneBox(t, graph[dotClusterName(lane.ID)])
			first := renderedOrthoLaneBox(t, graph[fetch.ID])
			last := renderedOrthoLaneBox(t, graph[ship.ID])
			if first.overlap(last) > 0 || first.overlap(laneBox) > 0 || last.overlap(laneBox) > 0 {
				t.Errorf("fetch %+v, ship %+v and bench %+v must not overlap", first, last, laneBox)
			}
		})
	}
}

func TestModernDOTOrthoSeparatesPinsBetweenLaneRows(t *testing.T) {
	dot := graphvizPath(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "action-swimlane-ortho.sysml", "LanePins::pinView")
	lane := laneOf(t, drawing, "load")
	load, weld := findNode(t, lane.Children, "load"), findNode(t, lane.Children, "weld")
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		for _, direction := range []Direction{DirectionTopBottom, DirectionLeftRight} {
			t.Run(string(style)+"/"+string(direction), func(t *testing.T) {
				graph := renderOrthoSwimlanesIn(t, dot, drawing, style, direction)
				laneBox := renderedOrthoLaneBox(t, graph[dotClusterName(lane.ID)])
				output := renderedOrthoLaneBox(t, graph[load.Ports[0].ID])
				input := renderedOrthoLaneBox(t, graph[weld.Ports[0].ID])
				if output.low.Y <= input.high.Y || !laneBox.encloses(output) || !laneBox.encloses(input) {
					t.Errorf("output %+v and input %+v must be separated inside lane %+v", output, input, laneBox)
				}
				if width, _ := laneBox.size(); math.Abs(width-lane.Geometry.Width) > 0.1 {
					t.Errorf("lane is %g pt wide, want %g", width, lane.Geometry.Width)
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
	return renderOrthoSwimlanesIn(t, dot, drawing, style, DirectionLeftRight)
}

func renderOrthoSwimlanesIn(t *testing.T, dot string, drawing *Rendering, style DrawingStyle, direction Direction) map[string]orthoSwimlaneObject {
	t.Helper()
	source, err := drawing.DOTWith(Options{Style: style, Lines: LinesOrtho, Direction: direction})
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
