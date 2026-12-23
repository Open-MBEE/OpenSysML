package view

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

func TestModernDOTOrthoTopContainerPortRoutesAroundTitle(t *testing.T) {
	dot := installedDot(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "interconnection-ports.sysml", "ToasterViews::rigView")
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			opts := Options{Style: style, Lines: LinesOrtho, Direction: DirectionBottomTop, Ports: PortsFull}
			source, err := drawing.DOTWith(opts)
			if err != nil {
				t.Fatal(err)
			}
			pos := regexp.MustCompile(`(?m)^  "n4\.0" -> "n5\.0" \[[^\n]*\bpos="([^"]+)"`).FindStringSubmatch(source)
			if pos == nil {
				t.Fatal("reading -> durationIn has no explicit route")
			}
			points, _, _ := dotPosPoints(t, pos[1])
			if len(points) < 2 || !orthogonalSegments(points) {
				t.Errorf("reading -> durationIn is not orthogonal: %s", pos[1])
			}
			graph := renderLaneParity(t, dot, drawing, opts)
			objects := map[string]laneParityObject{}
			for _, obj := range graph.Objects {
				objects[obj.Name] = obj
			}
			sensor, pin := objects["cluster_n4"], objects["n4.0"]
			label, ok := clusterTitleInk(sensor, "sensor")
			if !ok || pin.Pos == "" {
				t.Fatal("missing sensor title or reading port")
			}
			frame := graphvizBox(t, strings.Split(sensor.BB, ","))
			port := pin.bounds(t)
			if delta := port.low.Y - frame.high.Y; delta < -.1 || delta > .1 {
				t.Errorf("reading port is not on the top border: delta %g", delta)
			}
			member := objects["n5.0"]
			if member.Pos == "" {
				t.Fatal("missing durationIn port")
			}
			for _, edge := range graph.Edges {
				if edge.Tail != pin.ID || edge.Head != member.ID {
					continue
				}
				if edge.Pos == "" || laneHeadingMeetsRoute(label, edge.Pos) {
					t.Errorf("missing route or route crosses sensor title: %s", edge.Pos)
				}
				return
			}
			t.Error("reading -> durationIn was not drawn")
		})
	}
}

func TestModernDOTOrthoKeepsMultipleTopPortRoutesAligned(t *testing.T) {
	dot := installedDot(t)
	t.Setenv(layout.EnvVar, dot)
	const model = `
package InwardPorts {
	private import Views::*;
	port def Signal;
	part def Sensor {
		port primary : Signal;
		port secondary : Signal;
	}
	part def Rig {
		part sensor : Sensor {
			part probe {
				port sense : ~Signal;
			}
			connection primaryFeed connect primary to probe.sense;
			connection secondaryFeed connect secondary to probe.sense;
		}
	}
	view structure {
		expose Sensor;
		expose Rig;
		render asInterconnectionDiagram;
	}
}`
	r, idx := loadSources(t, []string{"inward-ports.sysml"}, [][]byte{[]byte(model)})
	drawing, err := r.Render(lookup(t, idx, "InwardPorts::structure"))
	if err != nil {
		t.Fatal(err)
	}
	positions := regexp.MustCompile(`(?m)^  "n[0-9]+\.[01]" -> "n[0-9]+\.0" \[[^\n]*\bpos="([^"]+)"`)
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			source, err := drawing.DOTWith(Options{
				Style: style, Lines: LinesOrtho, Direction: DirectionBottomTop, Ports: PortsFull,
			})
			if err != nil {
				t.Fatal(err)
			}
			routes := positions.FindAllStringSubmatch(source, -1)
			if len(routes) != 2 {
				t.Fatalf("got %d explicit inward routes, want 2", len(routes))
			}
			for _, route := range routes {
				points, _, _ := dotPosPoints(t, route[1])
				if len(points) < 2 || !orthogonalSegments(points) {
					t.Errorf("inward route is not orthogonal: %s", route[1])
				}
			}
		})
	}
}

func TestModernDOTOrthoKeepsGridFallbackTopPortRouteAligned(t *testing.T) {
	t.Setenv(layout.EnvVar, "no-such-dot")
	drawing := render(t, "typed-usage-inherited.sysml", "TypedUsageViews::rocketLinks")
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			source, err := drawing.DOTWith(Options{
				Style: style, Lines: LinesOrtho, Direction: DirectionTopBottom, Ports: PortsFull,
			})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(source, "lines ortho laid out on a grid, not layered:") {
				t.Fatal("expected grid fallback")
			}
			pos := regexp.MustCompile(`(?m)^  "n2\.0" -> "n0\.0" \[[^\n]*\bpos="([^"]+)"`).FindStringSubmatch(source)
			if pos == nil {
				t.Fatal("status -> telemetry has no explicit route")
			}
			points, _, _ := dotPosPoints(t, pos[1])
			if len(points) < 2 || !orthogonalSegments(points) {
				t.Errorf("status -> telemetry is not orthogonal: %s", pos[1])
			}
		})
	}
}

func orthogonalSegments(points []Point) bool {
	for i := 1; i < len(points); i++ {
		if points[i-1].X != points[i].X && points[i-1].Y != points[i].Y {
			return false
		}
	}
	return true
}

func TestModernDOTOrthoRoutesAroundNestedConstraintTitle(t *testing.T) {
	dot := installedDot(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "interconnection-constraints.sysml", "ParametricViews::mixedView")
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			opts := Options{Style: style, Lines: LinesOrtho, Direction: DirectionBottomTop, Ports: PortsFull}
			graph := renderLaneParity(t, dot, drawing, opts)
			var title nodeBox
			names := map[int]string{}
			for _, obj := range graph.Objects {
				names[obj.ID] = obj.Name
				if obj.Name == "cluster_n2" {
					title, _ = clusterTitleInk(obj, "mix")
				}
			}
			if title.low == title.high {
				t.Fatal("missing mix title")
			}
			for _, edge := range graph.Edges {
				if laneHeadingMeetsRoute(title, edge.Pos) {
					t.Errorf("%s -> %s crosses mix title: %s", names[edge.Tail], names[edge.Head], edge.Pos)
				}
			}
		})
	}
}

func TestModernDOTSplinesClearNestedTitles(t *testing.T) {
	dot := installedDot(t)
	drawing := render(t, "notation-glyphs.sysml", "NotationGlyphs::Diagrams::lineGlyphs")
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		for _, direction := range []Direction{DirectionTopBottom, DirectionBottomTop} {
			t.Run(string(style)+"/"+string(direction), func(t *testing.T) {
				graph := renderLaneParity(t, dot, drawing, Options{Style: style, Lines: LinesSplines, Direction: direction})
				for _, obj := range graph.Objects {
					if obj.Name != "cluster_n3" {
						continue
					}
					label, ok := clusterTitleInk(obj, "^b")
					if !ok || len(graph.Edges) == 0 {
						t.Fatal("missing title or spline")
					}
					for _, edge := range graph.Edges {
						if laneHeadingMeetsRoute(label, edge.Pos) {
							t.Errorf("spline crosses title ^b: %s", edge.Pos)
						}
					}
					return
				}
				t.Fatal("missing cluster for ^b")
			})
		}
	}
}

func TestModernDOTOrthoNestedBottomTopHeadings(t *testing.T) {
	dot := installedDot(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "ortho-nested-flow.sysml", "NestedFlow::structure")
	tree := drawing.nodeTree()
	opts := Options{Lines: LinesOrtho, Direction: DirectionBottomTop, Ports: PortsFull}
	for _, style := range []DrawingStyle{StylePilot, StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			opts.Style = style
			graph := renderLaneParity(t, dot, drawing, opts)
			for _, title := range []string{"Station", "bay"} {
				var id string
				var label nodeBox
				for _, obj := range graph.Objects {
					cluster, ok := strings.CutPrefix(obj.Name, "cluster_")
					if !ok || tree.nodes[cluster] == nil {
						continue
					}
					if bounds, found := clusterTitleInk(obj, title); found {
						id, label = cluster, bounds
						break
					}
				}
				if id == "" {
					t.Errorf("missing %s heading", title)
					continue
				}
				for _, obj := range graph.Objects {
					if obj.Name == dotClusterName(id) || obj.Style == "invis" {
						continue
					}
					var box nodeBox
					switch {
					case obj.BB != "":
						obstacle, ok := strings.CutPrefix(obj.Name, "cluster_")
						if !ok || tree.nodes[obstacle] == nil || tree.within(obstacle, id) {
							continue
						}
						box = graphvizBox(t, strings.Split(obj.BB, ","))
					case obj.Pos != "":
						box = obj.bounds(t)
					default:
						continue
					}
					if label.overlap(box) > .25 {
						t.Errorf("%s heading overlaps %s (%q)", title, obj.Name, obj.text())
					}
				}
				for _, edge := range graph.Edges {
					if laneHeadingMeetsRoute(label, edge.Pos) {
						t.Errorf("%s heading overlaps route %s", title, edge.Pos)
					}
				}
			}
		})
	}
}

func clusterTitleInk(obj laneParityObject, title string) (nodeBox, bool) {
	var size float64
	for _, op := range obj.Label {
		if op.Op == "F" {
			size = op.Size
		}
		if op.Op != "T" || op.Text != title || size == 0 {
			continue
		}
		x, y := op.Pt[0], op.Pt[1]
		switch op.Align {
		case "c":
			x -= op.Width / 2
		case "r":
			x -= op.Width
		}
		return nodeBox{low: Point{X: x, Y: y}, high: Point{X: x + op.Width, Y: y + .7*size}}, true
	}
	return nodeBox{}, false
}
