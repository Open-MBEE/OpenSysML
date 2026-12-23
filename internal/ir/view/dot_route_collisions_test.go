package view

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestDOTOrthoDenseConnectorLabelsFollowOwnRoute(t *testing.T) {
	t.Setenv("OPENSYSML_DOT", installedDot(t))
	options := orthoOptions
	options.Ports = PortsFull
	dot, err := render(t, "route-collisions.sysml", "RouteCollisions::densePorts").DOTWith(options)
	if err != nil {
		t.Fatal(err)
	}
	labelAttr := regexp.MustCompile(`label="([^"]+)".* lp="([^"]+)"`)
	pathAttr := regexp.MustCompile(` pos="([^"]+)"`)
	var paths [][]Point
	labels := map[string]nodeBox{}
	for line := range strings.SplitSeq(dot, "\n") {
		if !strings.Contains(line, " -> ") {
			continue
		}
		pathMatch, labelMatch := pathAttr.FindStringSubmatch(line), labelAttr.FindStringSubmatch(line)
		if pathMatch == nil {
			t.Fatalf("connector is not routed: %s", line)
		}
		var path []Point
		for _, field := range strings.Fields(pathMatch[1]) {
			if strings.HasPrefix(field, "e,") || strings.HasPrefix(field, "s,") {
				field = field[2:]
			}
			xy := coords(t, field)
			path = append(path, Point{X: xy[0], Y: xy[1]})
		}
		paths = append(paths, path)
		if labelMatch == nil {
			t.Fatalf("connector has no positioned label: %s", line)
		}
		name := labelMatch[1]
		xy := coords(t, labelMatch[2])
		width, height := dotTextExtent([]string{name}, dotEdgeFontPts)
		box := labelBox(Point{X: xy[0], Y: xy[1]}, width, height)
		dist := math.Inf(1)
		for i := 1; i < len(path); i++ {
			a, b := path[i-1], path[i]
			if a == b {
				continue
			}
			dx := max(0, box.low.X-max(a.X, b.X), min(a.X, b.X)-box.high.X)
			dy := max(0, box.low.Y-max(a.Y, b.Y), min(a.Y, b.Y)-box.high.Y)
			dist = min(dist, math.Hypot(dx, dy))
		}
		if dist > labelGap+0.5 {
			t.Errorf("%s is %.1f px from its own route", name, dist)
		}
		for other, placed := range labels {
			if box.overlap(placed) > 0.01 {
				t.Errorf("%s overlaps %s", name, other)
			}
		}
		labels[name] = box
	}
	for _, prefix := range []string{"first", "second", "third", "fourth", "fifth"} {
		if _, ok := labels[prefix+"LongTelemetryTransmission"]; !ok {
			t.Errorf("missing %s connector label", prefix)
		}
	}
	for name, box := range labels {
		for _, path := range paths {
			for i := 1; i < len(path); i++ {
				if box.crossing(path[i-1], path[i]) > 0.01 {
					t.Errorf("%s crosses route segment %v -> %v", name, path[i-1], path[i])
				}
			}
		}
	}
}

func TestDOTOrthoPortAndImportLabelsClearOfRoutesAndPins(t *testing.T) {
	t.Setenv("OPENSYSML_DOT", installedDot(t))
	for _, fixture := range []struct {
		file, view string
		options    Options
		ports      bool
	}{
		{"route-collisions.sysml", "RouteCollisions::densePorts", Options{Lines: LinesOrtho, Ports: PortsFull, Show: AllShown()}, true},
		{"general.sysml", "GeneralViews::packageView", Options{Lines: LinesOrtho, Show: AllShown()}, false},
	} {
		t.Run(fixture.view, func(t *testing.T) {
			r := render(t, fixture.file, fixture.view).showing(fixture.options.Show)
			arranged, _, err := r.arranged(t.Context(), fixture.options, "")
			if err != nil {
				t.Fatal(err)
			}
			w, _, edges, blocked := orthoLabelLayout(arranged, fixture.options, true)
			if len(blocked) != 0 {
				t.Fatalf("labels could not be placed: %q", blocked.texts())
			}
			var placed []struct {
				text string
				box  nodeBox
			}
			check := func(text string, at Point, pts float64) {
				width := dotTextWidth(text, pts, false)
				box := labelBox(at, width, dotLineHeight(pts))
				for i, route := range w.segments {
					stroke := w.segmentStrokes[i]
					if labelBox(at, width+stroke, dotLineHeight(pts)+stroke).crossing(route[0], route[1]) > 0.01 {
						t.Errorf("%q at %v crosses %v", text, at, route)
					}
				}
				for id, pin := range w.pins {
					if box.overlap(pin) > 0.01 {
						t.Errorf("%q at %v overlaps pin %s", text, at, id)
					}
				}
				for _, other := range placed {
					if box.overlap(other.box) > 0.01 {
						t.Errorf("%q at %v overlaps %q", text, at, other.text)
					}
				}
				placed = append(placed, struct {
					text string
					box  nodeBox
				}{text, box})
			}
			count := 0
			if fixture.ports {
				for id := range w.pins {
					for _, port := range w.ports.of(w.ported[id]) {
						if port.ID != id {
							continue
						}
						text := w.ports.pinLabel(port)
						at, ok := w.pinLabels[id]
						if text != "" && !ok {
							t.Fatalf("unpositioned port label %q", text)
						}
						if ok {
							width := dotPinLabelWidth(text)
							label := labelBox(at, width, max(dotPinPts*dotLineEm, dotLineHeight(dotPinPts)))
							pin := w.pins[id]
							dx := max(0, label.low.X-pin.high.X, pin.low.X-label.high.X)
							dy := max(0, label.low.Y-pin.high.Y, pin.low.Y-label.high.Y)
							if distance := math.Hypot(dx, dy); distance > dotPinSize+0.1 {
								t.Errorf("%q is %.1f px from its own pin", text, distance)
							}
							check(text, at, dotPinPts)
							count++
						}
					}
				}
			}
			for i, edge := range edges {
				from, label, to := w.edgeTexts(edge)
				for end, text := range [3]string{label, from, to} {
					if text == "" {
						continue
					}
					at, ok := w.orthoLabels[i]
					if !ok {
						t.Fatalf("unpositioned %q", text)
					}
					check(text, at[end], w.edgePts(edge))
					if !fixture.ports && strings.HasPrefix(text, "«private import»") {
						count++
					}
				}
			}
			if count == 0 || len(w.segments) == 0 {
				t.Fatal("no positioned labels or routes checked")
			}
		})
	}
}

func TestDOTOrthoConnectorClearsNestedPart(t *testing.T) {
	t.Setenv("OPENSYSML_DOT", installedDot(t))
	r := render(t, "interconnection-ports.sysml", "ToasterViews::rigView")
	arranged, _, err := r.arranged(t.Context(), orthoOptions, "")
	if err != nil {
		t.Fatal(err)
	}
	nodes := arranged.nodeTree().nodes
	for _, edge := range arranged.Edges {
		if edge.Label != "feed" {
			continue
		}
		if len(edge.Route) < 2 {
			t.Fatal("feed has no explicit route")
		}
		assertRouteClears(t, edge.Route, nodes[edge.To].Geometry)
		return
	}
	t.Fatal("missing feed")
}

func TestDOTOrthoTransitionClearsSource(t *testing.T) {
	t.Setenv("OPENSYSML_DOT", installedDot(t))
	r := render(t, "state.sysml", "MachineViews::vehicleStates")
	arranged, _, err := r.arranged(t.Context(), orthoOptions, "")
	if err != nil {
		t.Fatal(err)
	}
	nodes := arranged.nodeTree().nodes
	for _, edge := range arranged.Edges {
		if shown(nodes[edge.From]) == "off" && shown(nodes[edge.To]) == "operating" {
			if len(edge.Route) < 2 {
				t.Fatal("transition has no explicit route")
			}
			assertRouteClears(t, edge.Route, nodes[edge.From].Geometry)
			return
		}
	}
	t.Fatal("missing off to operating transition")
}

func assertRouteClears(t *testing.T, path []Point, geometry *Geometry) {
	t.Helper()
	const inset = 0.01
	box := nodeBox{low: Point{X: geometry.X + inset, Y: geometry.Y + inset},
		high: Point{X: geometry.X + geometry.Width - inset, Y: geometry.Y + geometry.Height - inset}}
	for i := 1; i < len(path); i++ {
		if path[i-1].X != path[i].X && path[i-1].Y != path[i].Y {
			t.Errorf("diagonal segment %v -> %v", path[i-1], path[i])
		}
		if box.crossing(path[i-1], path[i]) > inset {
			t.Errorf("segment %v -> %v enters node %v", path[i-1], path[i], box)
		}
	}
}

func TestDOTOrthoLabelsStayInViewFrame(t *testing.T) {
	for _, fixture := range []struct{ file, view, text string }{
		{"state.sysml", "MachineViews::vehicleStates", "accept Signal [temperature > 0]"},
		{"general.sysml", "GeneralViews::packageView", "«private import»*"},
		{"route-collisions.sysml", "RouteCollisions::stateLoops", "accept Signal"},
	} {
		t.Run(fixture.view, func(t *testing.T) {
			t.Setenv("OPENSYSML_DOT", installedDot(t))
			dot, err := render(t, fixture.file, fixture.view).DOTWith(orthoOptions)
			if err != nil {
				t.Fatal(err)
			}
			bb := regexp.MustCompile(`bb="([^"]+)"`).FindStringSubmatch(dot)
			if bb == nil {
				t.Fatal("missing frame box")
			}
			box := coords(t, bb[1])
			width, height := dotTextExtent([]string{fixture.text}, dotEdgeFontPts)
			count := 0
			for line := range strings.SplitSeq(dot, "\n") {
				if !strings.Contains(line, "label="+dotQuote(fixture.text)) {
					continue
				}
				lp := regexp.MustCompile(`[ ,]lp="([^"]+)"`).FindStringSubmatch(line)
				if lp == nil {
					t.Fatalf("label without an explicit position: %s", line)
				}
				at := coords(t, lp[1])
				if at[0]-width/2 < box[0] || at[1]-height/2 < box[1] || at[0]+width/2 > box[2] || at[1]+height/2 > box[3] {
					t.Errorf("%s at %v is outside frame %v", fixture.text, at, box)
				}
				count++
			}
			if count == 0 {
				t.Fatalf("missing %q", fixture.text)
			}
		})
	}
}

func coords(t *testing.T, text string) []float64 {
	t.Helper()
	var values []float64
	for part := range strings.SplitSeq(text, ",") {
		v, err := strconv.ParseFloat(part, 64)
		if err != nil {
			t.Fatal(err)
		}
		values = append(values, v)
	}
	return values
}

func TestDOTOrthoRoutesSamePartPorts(t *testing.T) {
	t.Setenv("OPENSYSML_DOT", installedDot(t))
	r := render(t, "route-collisions.sysml", "RouteCollisions::wiringView")
	arranged, _, err := r.arranged(t.Context(), orthoOptions, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, edge := range arranged.Edges {
		if edge.Label != "diagnosticLoop" {
			continue
		}
		if len(edge.Route) < 3 {
			t.Fatalf("same-part port loop has no explicit detour: %v", edge.Route)
		}
		assertRouteClears(t, edge.Route, arranged.nodeTree().nodes[edge.From].Geometry)
		return
	}
	t.Fatal("missing diagnosticLoop")
}

func TestDOTPadsReciprocalTransitionLabels(t *testing.T) {
	r := render(t, "route-collisions.sysml", "RouteCollisions::stateLoops")
	for _, lines := range []Lines{LinesSplines, LinesPolyline} {
		dot, err := r.DOTWith(Options{Lines: lines, Show: orthoOptions.Show})
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"raiseAlarm", "resetAlarm"} {
			if !strings.Contains(dot, `cellpadding="4"><tr><td>`+text) {
				t.Errorf("%s: transition %s gives dot no label clearance", lines, text)
			}
		}
		if !strings.Contains(dot, `label="accept Signal"`) {
			t.Errorf("%s: a nonreciprocal transition's label changed", lines)
		}
	}
}
