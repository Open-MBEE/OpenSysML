package view

import (
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

func TestDOTSidePairProperties(t *testing.T) {
	dot := installedDot(t)
	for _, tc := range []struct {
		name                string
		height, width, tall float64
		wired, free, placed int
		vertical            bool
		ownerGap            float64
	}{
		{"short to tall", 24, 100, 60, 3, 0, 0, false, 200},
		{"crowded fallback", 36, 48, 36, 1, 5, 0, false, 200},
		{"wide labels", 36, 100, 36, 1, 2, 2, false, 200},
		{"room for inferred", 48, 100, 60, 1, 3, 0, false, 200},
		{"vertical pair", 60, 80, 60, 2, 0, 0, true, 200},
		{"touching owners", 60, 100, 60, 1, 0, 0, false, 0},
		{"one-pin owner gap", 60, 100, 60, 1, 0, 0, false, dotPinSize},
		{"TouchingPins2Repro", 60, 100, 60, 2, 0, 0, false, 2 * dotPinSize},
		{"half-pixel pin clearance", 60, 100, 60, 2, 0, 0, false, 2*dotPinSize + 0.5},
		{"one-pin clearance", 60, 100, 60, 2, 0, 0, false, 3 * dotPinSize},
		{"two-pin vertical clearance", 60, 100, 60, 2, 0, 0, true, 4 * dotPinSize},
	} {
		for _, direction := range []Direction{DirectionLeftRight, DirectionRightLeft, DirectionTopBottom, DirectionBottomTop} {
			t.Run(tc.name+"/"+string(direction), func(t *testing.T) {
				reverse := direction == DirectionRightLeft || direction == DirectionBottomTop
				start, end, centre := 160.0, 160.0+tc.ownerGap, 140.0
				if tc.ownerGap <= 4*dotPinSize {
					centre = 150
				}
				place := func(x, height, width float64) *Geometry {
					y := centre - height/2
					if tc.vertical {
						x, y, width, height = y, x, height, width
					}
					return &Geometry{X: x, Y: y, Width: width, Height: height, HasSize: true}
				}
				a := &Node{ID: "n1", Name: "a", Geometry: place(60, tc.height, 100)}
				b := &Node{ID: "n2", Name: "b", Geometry: place(end, tc.tall, tc.width)}
				if reverse {
					a, b = b, a
					start, end = end, start
				}
				r := &Rendering{Kind: KindInterconnection, Canvas: &Canvas{Width: 600, Height: 600, HasSize: true},
					Roots: []*Node{{ID: "sys", Name: "System", Children: []*Node{a, b}}}}
				for i := range tc.wired {
					out, in := fmt.Sprintf("%s.%d", a.ID, i), fmt.Sprintf("%s.%d", b.ID, i)
					outPort := Port{ID: out, Name: fmt.Sprintf("out%d", i), Direction: PortOut}
					inPort := Port{ID: in, Name: fmt.Sprintf("in%d", i), Direction: PortIn}
					p, q := Point{X: start, Y: centre}, Point{X: end, Y: centre}
					if tc.ownerGap < 2*dotPinSize {
						outPort.Geometry = &Geometry{X: start, Y: centre - 9}
						inPort.Geometry = &Geometry{X: end, Y: centre + 9}
					}
					a.Ports = append(a.Ports, outPort)
					b.Ports = append(b.Ports, inPort)
					if tc.vertical {
						p, q = Point{X: p.Y, Y: p.X}, Point{X: q.Y, Y: q.X}
					}
					r.Edges = append(r.Edges, Edge{From: a.ID, To: b.ID, FromPort: out, ToPort: in, Kind: EdgeConnection, Route: []Point{p, q}})
				}
				for i := range tc.placed {
					b.Ports = append(b.Ports, Port{ID: fmt.Sprintf("%s.p%d", b.ID, i), Name: fmt.Sprintf("placed%d", i),
						Direction: PortIn, Geometry: &Geometry{X: end, Y: 128}})
				}
				for i := range tc.free {
					name := fmt.Sprintf("free%d", i)
					if tc.placed > 0 {
						name = fmt.Sprintf("telemetryChannel%c", 'A'+i)
					}
					b.Ports = append(b.Ports, Port{ID: fmt.Sprintf("%s.f%d", b.ID, i), Name: name, Direction: PortIn})
				}
				render := func(direction Direction, lines Lines) string {
					got, err := r.DOTWith(Options{Direction: direction, Lines: lines, Ports: PortsFull})
					if err != nil {
						t.Fatal(err)
					}
					return got
				}
				// Pinned spline output retains develop's endpoint clipping, without ortho lane alignment.
				got, baseline := render(direction, LinesOrtho), render(DirectionTopBottom, LinesSplines)
				all := append(append([]Port(nil), a.Ports...), b.Ports...)
				boxes, oldBoxes := pinnedBoxes(t, got), pinnedBoxes(t, baseline)
				labels, oldLabels := graphvizPinLabels(t, dot, got), graphvizPinLabels(t, dot, baseline)
				for i, pin := range all {
					if _, ok := labels[pin.ID]; !ok {
						t.Errorf("label %s is missing", pin.ID)
					}
					for _, other := range all[:i] {
						if boxes[pin.ID].overlap(boxes[other.ID]) > 0 {
							t.Errorf("pin %s overlaps %s", pin.ID, other.ID)
						}
						if labels[pin.ID].overlap(labels[other.ID]) > oldLabels[pin.ID].overlap(oldLabels[other.ID])+0.01 {
							t.Errorf("label %s overlaps %s more than develop", pin.ID, other.ID)
						}
					}
					owner := strings.SplitN(pin.ID, ".", 2)[0]
					if !pinTouchesAnySide(boxes[owner], boxes[pin.ID]) && pinTouchesAnySide(oldBoxes[owner], oldBoxes[pin.ID]) {
						t.Errorf("pin %s detached where develop stayed attached", pin.ID)
					}
				}
				routes := dotRoutedEdge.FindAllStringSubmatch(got, -1)
				if len(routes) != tc.wired {
					t.Fatalf("expected %d explicit routes, got %d", tc.wired, len(routes))
				}
				axis, sign := leftSide, -1.0
				if tc.vertical {
					axis, sign = topSide, 1
				}
				span := func(pos string) (low, high, length float64) {
					points, start, end := dotPosPoints(t, pos)
					low, high = axis.along(start), axis.along(start)
					for _, point := range append(points, end) {
						at := axis.along(point)
						low, high = min(low, at), max(high, at)
					}
					return low, high, math.Hypot(end.X-start.X, end.Y-start.Y)
				}
				develop := map[[2]string]string{}
				for _, route := range dotRoutedEdge.FindAllStringSubmatch(baseline, -1) {
					develop[[2]string{route[1], route[2]}] = route[3]
				}
				rows := map[float64]bool{}
				for _, route := range routes {
					from, to := boxes[route[1]], boxes[route[2]]
					shared := max(axis.along(from.low), axis.along(to.low)) <= min(axis.along(from.high), axis.along(to.high))
					legacy, ok := develop[[2]string{route[1], route[2]}]
					if !ok {
						t.Fatalf("route %s to %s is missing from develop", route[1], route[2])
					}
					oldLow, oldHigh, oldLength := span(legacy)
					allowed := oldHigh - oldLow
					gap := max(axis.through(from.low), axis.through(to.low)) - min(axis.through(from.high), axis.through(to.high))
					if shared && !(gap < oldLength && route[3] == legacy) {
						allowed = 0
					}
					low, high, length := span(route[3])
					if length < oldLength || length == 0 && oldLength > 0 {
						t.Errorf("route %s to %s has length %g, develop has %g: %s", route[1], route[2], length, oldLength, route[3])
					}
					if high-low > allowed {
						t.Errorf("route %s to %s deviates by %g, want at most %g: %s", route[1], route[2], high-low, allowed, route[3])
					}
					if low == high {
						if rows[low] {
							t.Errorf("route %s to %s shares row %g", route[1], route[2], low)
						}
						rows[low] = true
						if at := sign * low; at < max(axis.along(from.low), axis.along(to.low)) || at > min(axis.along(from.high), axis.along(to.high)) {
							t.Errorf("straight route %s to %s misses its pins: %s", route[1], route[2], route[3])
						}
					}
				}
			})
		}
	}
}

func graphvizPinLabels(t *testing.T, dot, source string) map[string]nodeBox {
	t.Helper()
	cmd := exec.Command(dot, "-Kneato", "-n2", "-Tjson")
	cmd.Stdin = strings.NewReader(source)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var graph struct {
		Objects []struct {
			Name, XLabel, XLP, Label, Pos string
		}
	}
	if err := json.Unmarshal(out, &graph); err != nil {
		t.Fatal(err)
	}
	labels := map[string]nodeBox{}
	for _, object := range graph.Objects {
		if x, y, ok := strings.Cut(object.XLP, ","); ok && object.XLabel != "" {
			width, height := dotTextExtent([]string{object.XLabel}, dotPinPts)
			labels[object.Name] = labelBox(Point{X: dotNumber(t, x), Y: dotNumber(t, y)}, width, height)
		}
		if pin, ok := strings.CutSuffix(object.Name, ":label"); ok && object.Label != "" {
			if x, y, ok := strings.Cut(object.Pos, ","); ok {
				width, height := dotTextExtent([]string{object.Label}, dotPinPts)
				labels[pin] = labelBox(Point{X: dotNumber(t, x), Y: dotNumber(t, y)}, width, height)
			}
		}
	}
	return labels
}

func pinTouchesAnySide(box, pin nodeBox) bool {
	vertical := (pin.high.X == box.low.X || pin.low.X == box.high.X) && pin.low.Y < box.high.Y && pin.high.Y > box.low.Y
	horizontal := (pin.high.Y == box.low.Y || pin.low.Y == box.high.Y) && pin.low.X < box.high.X && pin.high.X > box.low.X
	return vertical || horizontal
}

func TestDOTCrowdedSidePinMixes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		height   float64
		placedY  []float64
		wiredY   []float64
		free     int
		overflow bool
	}{
		{"one", 36, nil, []float64{18}, 0, false},
		{"two", 48, []float64{10}, []float64{30}, 0, false},
		{"height 36", 36, []float64{8}, []float64{28}, 1, false},
		{"height 48", 48, nil, []float64{24}, 3, false},
		{"colliding reservations", 60, []float64{30}, []float64{30}, 1, false},
		{"noncolliding reservations", 60, []float64{12, 24}, []float64{36}, 1, false},
		{"room for gaps", 80, []float64{15}, []float64{40, 65}, 1, false},
		{"only inferred", 48, nil, nil, 4, false},
		{"overhang", 36, nil, []float64{18}, 3, true},
		{"colliding placed and overflow", 36, []float64{12, 12}, []float64{24}, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sender := &Node{ID: "n1", Name: "sender", Geometry: &Geometry{X: 60, Y: 120, Width: 100, Height: tc.height, HasSize: true}}
			receiver := &Node{ID: "n2", Name: "receiver", Geometry: &Geometry{X: 320, Y: 120, Width: 100, Height: tc.height, HasSize: true}}
			r := &Rendering{Kind: KindInterconnection, Canvas: &Canvas{Width: 600, Height: 300, HasSize: true},
				Roots: []*Node{{ID: "n0", Name: "System", Children: []*Node{sender, receiver}}},
			}
			add := func(name string) *Port {
				receiver.Ports = append(receiver.Ports, Port{ID: fmt.Sprintf("n2.%d", len(receiver.Ports)), Name: name, Direction: PortIn})
				return &receiver.Ports[len(receiver.Ports)-1]
			}
			wantY := map[string]float64{}
			for i, y := range tc.placedY {
				port := add(fmt.Sprintf("placed%c", 'A'+i))
				port.Geometry = &Geometry{X: 314, Y: 120 + y}
				collides := false
				for j, other := range tc.placedY {
					collides = collides || j != i && math.Abs(other-y) < dotPinSize
				}
				for _, wire := range tc.wiredY {
					collides = collides || math.Abs(wire-y) < dotPinSize
				}
				if !collides {
					wantY[port.ID] = y - 180
				}
			}
			for i, y := range tc.wiredY {
				port := add(fmt.Sprintf("wired%c", 'A'+i))
				if !tc.overflow {
					wantY[port.ID] = y - 180
				}
				out := Port{ID: fmt.Sprintf("n1.%d", i), Name: fmt.Sprintf("output%c", 'A'+i), Direction: PortOut}
				sender.Ports = append(sender.Ports, out)
				r.Edges = append(r.Edges, Edge{From: sender.ID, To: receiver.ID, FromPort: out.ID, ToPort: port.ID,
					Kind: EdgeConnection, Route: []Point{{X: 160, Y: 120 + y}, {X: 320, Y: 120 + y}}})
			}
			if len(r.Edges) == 0 {
				r.Edges = []Edge{{From: sender.ID, To: receiver.ID, Kind: EdgeConnection, Route: []Point{{X: 160, Y: 150}, {X: 320, Y: 150}}}}
			}
			for i := range tc.free {
				add(fmt.Sprintf("free%c", 'A'+i))
			}
			got, err := r.DOTWith(Options{Direction: DirectionLeftRight, Lines: LinesOrtho, Ports: PortsFull})
			if err != nil {
				t.Fatal(err)
			}
			boxes := pinnedBoxes(t, got)
			owner := boxes[receiver.ID]
			for i, port := range receiver.Ports {
				pin := boxes[port.ID]
				if tc.overflow && strings.HasPrefix(port.Name, "free") {
					if pin.high.Y != owner.low.Y {
						t.Errorf("%s not on the fallback top side: %v", port.Name, pin)
					}
				} else if pin.centre().X != 314 {
					t.Errorf("%s not on the west side: %v", port.Name, pin)
				}
				if y, ok := wantY[port.ID]; ok && pin.centre().Y != y {
					t.Errorf("%s moved vertically from %g to %g", port.Name, y, pin.centre().Y)
				}
				for _, prior := range receiver.Ports[:i] {
					if pin.overlaps(boxes[prior.ID]) {
						t.Errorf("%s (%v) overlaps %s (%v)", port.Name, pin.centre(), prior.Name, boxes[prior.ID].centre())
					}
				}
			}
			routes := dotRoutedEdge.FindAllStringSubmatch(got, -1)
			if len(routes) != len(r.Edges) {
				t.Fatalf("emitted %d explicit routes, want %d", len(routes), len(r.Edges))
			}
			for _, edge := range routes {
				if y, ok := wantY[edge[2]]; ok {
					want := fmt.Sprintf("160,%[1]g 160,%[1]g 320,%[1]g 320,%[1]g", -y)
					if edge[3] != want {
						t.Errorf("route to %s = %s, want %s", edge[2], edge[3], want)
					}
				}
			}
			frame := clusterBoxes(t, got)["n0"]
			checkCrowdedPinAttachments(t, boxes, receiver, frame)
			checkCrowdedPinAttachments(t, boxes, sender, frame)
			if tc.overflow {
				checkDevelopPinFallback(t, r, got, sender, receiver)
			} else {
				checkCrowdedPinLabels(t, got, boxes, receiver.Ports, frame)
			}
			checkCrowdedRoutes(t, routes, boxes)
			if t.Failed() {
				t.Log(got)
			}
		})
	}
}

func TestDOTCrowdedSideCollidingWiresStayClear(t *testing.T) {
	for _, direction := range []Direction{DirectionLeftRight, DirectionRightLeft} {
		t.Run(string(direction), func(t *testing.T) {
			ax, bx, start, end, obstacleX := 60.0, 360.0, 160.0, 360.0, 180.0
			if direction == DirectionRightLeft {
				ax, bx, start, end, obstacleX = 360, 60, 360, 160, 270
			}
			a := &Node{ID: "n1", Name: "a", Geometry: &Geometry{X: ax, Y: 120, Width: 100, Height: 60, HasSize: true},
				Ports: []Port{{ID: "n1.0", Name: "out0", Direction: PortOut}, {ID: "n1.1", Name: "out1", Direction: PortOut},
					{ID: "n1.2", Name: "freeA", Direction: PortUndirected}}}
			b := &Node{ID: "n2", Name: "b", Geometry: &Geometry{X: bx, Y: 90, Width: 100, Height: 60, HasSize: true},
				Ports: []Port{{ID: "n2.0", Name: "in0", Direction: PortIn}, {ID: "n2.1", Name: "in1", Direction: PortIn},
					{ID: "n2.2", Name: "freeB", Direction: PortIn}}}
			c := &Node{ID: "n3", Name: "c", Geometry: &Geometry{X: obstacleX, Y: 148, Width: 70, Height: 32, HasSize: true}}
			r := &Rendering{Kind: KindInterconnection, Canvas: &Canvas{Width: 600, Height: 300, HasSize: true},
				Roots: []*Node{{ID: "n0", Name: "System", Children: []*Node{a, b, c}}},
			}
			for i := range 2 {
				r.Edges = append(r.Edges, Edge{From: a.ID, To: b.ID, FromPort: a.Ports[i].ID, ToPort: b.Ports[i].ID,
					Kind: EdgeConnection, Route: []Point{{X: start, Y: 135}, {X: end, Y: 135}}})
			}
			got, err := r.DOTWith(Options{Direction: direction, Lines: LinesOrtho, Ports: PortsFull})
			if err != nil {
				t.Fatal(err)
			}
			boxes, frame := pinnedBoxes(t, got), clusterBoxes(t, got)["n0"]
			checkCrowdedPinAttachments(t, boxes, a, frame)
			checkCrowdedPinAttachments(t, boxes, b, frame)
			checkDevelopPinFallback(t, r, got, a, b)
			routes := dotRoutedEdge.FindAllStringSubmatch(got, -1)
			if len(routes) != 2 {
				t.Fatalf("expected two explicit routes:\n%s", got)
			}
			checkCrowdedRoutes(t, routes, boxes)
			y := map[float64]bool{}
			for _, route := range routes {
				points, _, _ := dotPosPoints(t, route[3])
				y[points[0].Y] = true
			}
			if !y[174] || !y[156] {
				t.Errorf("expected distinct symmetric routes about y=165, got %v", y)
			}
		})
	}
}

func checkDevelopPinFallback(t *testing.T, r *Rendering, got string, owners ...*Node) {
	t.Helper()
	baseline, err := r.DOTWith(Options{Direction: DirectionTopBottom, Lines: LinesOrtho, Ports: PortsFull})
	if err != nil {
		t.Fatal(err)
	}
	pins := func(dot string) map[string]string {
		attrs := map[string]string{}
		for _, match := range dotPinnedNode.FindAllStringSubmatch(dot, -1) {
			attrs[match[1]] = match[2]
		}
		return attrs
	}
	actual, expected := pins(got), pins(baseline)
	for _, owner := range owners {
		for _, port := range owner.Ports {
			if want := expected[port.ID]; want == "" || actual[port.ID] != want {
				t.Errorf("%s fallback pin/label attrs = %q, develop = %q", port.ID, actual[port.ID], want)
			}
		}
	}
}

func checkCrowdedPinAttachments(t *testing.T, boxes map[string]nodeBox, owner *Node, frame nodeBox) {
	t.Helper()
	box := boxes[owner.ID]
	for i, port := range owner.Ports {
		pin := boxes[port.ID]
		vertical := (pin.high.X == box.low.X || pin.low.X == box.high.X) && pin.low.Y < box.high.Y && pin.high.Y > box.low.Y
		horizontal := (pin.high.Y == box.low.Y || pin.low.Y == box.high.Y) && pin.low.X < box.high.X && pin.high.X > box.low.X
		if !vertical && !horizontal {
			t.Errorf("%s pin %v is detached from %s %v", port.Name, pin, owner.Name, box)
		}
		if !frame.holds(pin.low) || !frame.holds(pin.high) {
			t.Errorf("%s pin %v is outside %v", port.Name, pin, frame)
		}
		for _, prior := range owner.Ports[:i] {
			if pin.overlaps(boxes[prior.ID]) {
				t.Errorf("%s overlaps %s", port.Name, prior.Name)
			}
		}
	}
}

func checkCrowdedRoutes(t *testing.T, routes [][]string, boxes map[string]nodeBox) {
	t.Helper()
	for _, route := range routes {
		points, start, end := dotPosPoints(t, route[3])
		source, _, _ := strings.Cut(route[1], ".")
		target, _, _ := strings.Cut(route[2], ".")
		for i, point := range points {
			if point.Y != start.Y {
				t.Errorf("authored route %s to %s is not horizontal: %v", route[1], route[2], points)
			}
			if i == 0 {
				continue
			}
			for id, box := range boxes {
				if id != source && id != target && !strings.Contains(id, ".") &&
					box.crossing(Point{X: points[i-1].X, Y: -points[i-1].Y}, Point{X: point.X, Y: -point.Y}) > 0 {
					t.Errorf("route %v to %v crosses %s %v", start, end, id, box)
				}
			}
		}
	}
}

func TestDOTCrowdedSideKeepsAuthoredPinsAndNearbyLabels(t *testing.T) {
	r := &Rendering{Kind: KindInterconnection,
		Canvas: &Canvas{Width: 500, Height: 300, HasSize: true},
		Roots: []*Node{
			{ID: "n0", Name: "sender", Geometry: &Geometry{X: 60, Y: 120, Width: 100, Height: 60, HasSize: true},
				Ports: []Port{{ID: "n0.0", Name: "output", Direction: PortOut}}},
			{ID: "n1", Name: "receiver", Geometry: &Geometry{X: 320, Y: 120, Width: 100, Height: 36, HasSize: true},
				Ports: []Port{
					{ID: "n1.0", Name: "placedPort", Direction: PortIn, Geometry: &Geometry{X: 314, Y: 128}},
					{ID: "n1.1", Name: "wiredPort", Direction: PortIn},
					{ID: "n1.2", Name: "freePort", Direction: PortIn},
				}},
		},
		Edges: []Edge{{From: "n0", To: "n1", FromPort: "n0.0", ToPort: "n1.1",
			Kind: EdgeConnection, Route: []Point{{X: 160, Y: 148}, {X: 320, Y: 148}}}},
	}
	got, err := r.DOTWith(Options{Direction: DirectionLeftRight, Lines: LinesOrtho, Ports: PortsFull})
	if err != nil {
		t.Fatal(err)
	}
	boxes := pinnedBoxes(t, got)
	for id, want := range map[string]Point{"n1.0": {X: 314, Y: -172}, "n1.1": {X: 314, Y: -152}} {
		if at := boxes[id].centre(); at != want {
			t.Errorf("%s moved from %v to %v", id, want, at)
		}
		if boxes[id].overlaps(boxes["n1.2"]) {
			t.Errorf("%s overlaps the inferred free pin", id)
		}
	}
	edge := dotRoutedEdge.FindStringSubmatch(got)
	if edge == nil || edge[3] != "160,152 160,152 320,152 320,152" {
		t.Errorf("authored route changed: %v", edge)
	}
	labels := map[string]nodeBox{}
	for _, node := range dotPinnedNode.FindAllStringSubmatch(got, -1) {
		id := node[1]
		if !strings.HasPrefix(id, "n1.") {
			continue
		}
		name, at, ok := positionedPinLabel(t, got, id, node[2])
		if !ok {
			t.Errorf("no explicit label position for %s", id)
			continue
		}
		pin := boxes[id]
		width, height := dotTextExtent([]string{name}, dotPinPts)
		if gap := math.Abs(at.Y - pin.centre().Y); gap-(dotPinSize/2+height/2+labelGap) > 1e-6 {
			t.Errorf("%s is %.1f points from its pin vertically", name, gap)
		}
		bounds := labelBox(at, width, height)
		for prior, label := range labels {
			if bounds.overlaps(label) {
				t.Errorf("%s overlaps %s", name, prior)
			}
		}
		for other, box := range boxes {
			if bounds.overlaps(box) {
				t.Errorf("%s overlaps node or pin %s", name, other)
			}
		}
		labels[name] = bounds
	}
	if len(labels) != 3 {
		t.Errorf("expected three labeled pins on the crowded side, got %v", labels)
	}
}

func checkCrowdedPinLabels(t *testing.T, dot string, boxes map[string]nodeBox, ports []Port, frame nodeBox) {
	t.Helper()
	attrs := map[string]string{}
	for _, node := range dotPinnedNode.FindAllStringSubmatch(dot, -1) {
		attrs[node[1]] = node[2]
	}
	labels := map[string]nodeBox{}
	for _, port := range ports {
		name, at, positioned := positionedPinLabel(t, dot, port.ID, attrs[port.ID])
		if strings.TrimPrefix(name, "^") != port.Name {
			t.Errorf("pin %s (%s) lacks its own named label", port.ID, port.Name)
			continue
		}
		pin := boxes[port.ID]
		if !positioned {
			t.Errorf("pin %s (%s) lacks its own named and positioned label", port.ID, port.Name)
			continue
		}
		width, height := dotTextExtent([]string{name}, dotPinPts)
		label := labelBox(at, width, height)
		if math.Abs(at.Y-pin.centre().Y) > dotPinSize/2+height/2+labelGap+1e-6 ||
			pin.low.X-label.high.X > 2*labelGap+1e-6 || label.low.X-pin.high.X > 2*labelGap+1e-6 {
			t.Errorf("%s label %v is not beside its pin %v", name, at, pin.centre())
		}
		if !frame.holds(label.low) || !frame.holds(label.high) {
			t.Errorf("%s label %v is outside the enclosing frame %v", name, label, frame)
		}
		for other, bounds := range labels {
			if label.overlap(bounds) > 1e-6 {
				t.Errorf("%s label overlaps %s", name, other)
			}
		}
		for id, box := range boxes {
			if label.overlap(box) > 1e-6 {
				t.Errorf("%s label overlaps %s", name, id)
			}
		}
		labels[name] = label
	}
}

var externalPinLabelPosition = regexp.MustCompile(`xlp="([^,]+),([^"]+)"`)

func positionedPinLabel(t *testing.T, dot, id, attrs string) (string, Point, bool) {
	t.Helper()
	prefix := dotQuote(id+":label") + " ["
	for line := range strings.SplitSeq(dot, "\n") {
		if label, ok := strings.CutPrefix(strings.TrimSpace(line), prefix); ok {
			_, name, _ := strings.Cut(label, `label="`)
			name, _, _ = strings.Cut(name, `"`)
			if pos := orthoPinned.FindStringSubmatch(label); pos != nil {
				return name, Point{X: dotNumber(t, pos[1]), Y: -dotNumber(t, pos[2])}, true
			}
		}
	}
	_, name, _ := strings.Cut(attrs, `xlabel="`)
	name, _, _ = strings.Cut(name, `"`)
	if pos := externalPinLabelPosition.FindStringSubmatch(attrs); pos != nil {
		return name, Point{X: dotNumber(t, pos[1]), Y: -dotNumber(t, pos[2])}, true
	}
	return name, Point{}, false
}

func TestDOTAuthoredRouteKeepsItsPinsWhenFreePinsCoincide(t *testing.T) {
	place := func(x float64) *Geometry {
		return &Geometry{X: x, Y: 100, Width: 100, Height: 60, HasSize: true}
	}
	r := &Rendering{Kind: KindInterconnection,
		Roots: []*Node{
			{ID: "n0", Name: "sender", Geometry: place(30), Ports: []Port{
				{ID: "n0.0", Name: "free", Direction: PortOut},
				{ID: "n0.1", Name: "wired", Direction: PortOut},
			}},
			{ID: "n1", Name: "receiver", Geometry: place(300), Ports: []Port{
				{ID: "n1.0", Name: "wired", Direction: PortIn},
				{ID: "n1.1", Name: "free", Direction: PortIn},
			}},
		},
		Edges: []Edge{{From: "n0", To: "n1", FromPort: "n0.1", ToPort: "n1.0",
			Kind: EdgeConnection, Route: []Point{{X: 130, Y: 130}, {X: 300, Y: 130}}}},
	}
	for _, direction := range []Direction{DirectionTopBottom, DirectionLeftRight, DirectionRightLeft} {
		t.Run(string(direction), func(t *testing.T) {
			x1, x2 := 130.0, 300.0
			if direction == DirectionRightLeft {
				r.Roots[0].Geometry, r.Roots[1].Geometry = place(300), place(30)
				x1, x2 = x2, x1
				r.Edges[0].Route = []Point{{X: x1, Y: 130}, {X: x2, Y: 130}}
			}
			got, err := r.DOTWith(Options{Direction: direction, Lines: LinesOrtho, Ports: PortsFull})
			if err != nil {
				t.Fatal(err)
			}
			boxes := pinnedBoxes(t, got)
			for _, pair := range [][2]string{{"n0.0", "n0.1"}, {"n1.0", "n1.1"}} {
				free, wired := boxes[pair[0]], boxes[pair[1]]
				if free.low == free.high || wired.low == wired.high || free.overlaps(wired) {
					t.Fatalf("expected two separate pins %s and %s:\n%s", pair[0], pair[1], got)
				}
			}
			m := dotRoutedEdge.FindStringSubmatch(got)
			if m == nil || m[1] != "n0.1" || m[2] != "n1.0" {
				t.Fatalf("expected explicit route between the wired pins:\n%s", got)
			}
			points, _, _ := dotPosPoints(t, m[3])
			if len(points) != 4 || points[0] != (Point{X: x1, Y: -130}) || points[3] != (Point{X: x2, Y: -130}) ||
				points[1] != points[0] || points[2] != points[3] {
				t.Errorf("route moved off its authored waypoints: %v", points)
			}
		})
	}
}

func TestDOTPinTablesFollowEffectiveDirection(t *testing.T) {
	node := &Node{ID: "device", Kind: "part", Name: "device", Ports: []Port{
		{ID: "input", Name: "input", Direction: PortIn},
		{ID: "output", Name: "output", Direction: PortOut},
	}}
	for _, tc := range []struct {
		name          string
		stated, asked Direction
		first, last   string
		divider       string
	}{
		{"default", "", "", "input", "output", "colspan="},
		{"TB", DirectionLeftRight, DirectionTopBottom, "input", "output", "colspan="},
		{"BT", DirectionBottomTop, "", "output", "input", "colspan="},
		{"LR", DirectionLeftRight, "", "input", "output", "rowspan="},
		{"RL", DirectionLeftRight, DirectionRightLeft, "output", "input", "rowspan="},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &Rendering{Kind: KindInterconnection, Direction: tc.stated, Roots: []*Node{node}}
			got, err := r.DOTWith(Options{Direction: tc.asked, Ports: PortsFull})
			if err != nil {
				t.Fatal(err)
			}
			checkDOTSyntax(t, got)
			before, after, ok := strings.Cut(got, "<b>device</b>")
			if !ok || !strings.Contains(before, `port="`+tc.first+`"`) || !strings.Contains(after, `port="`+tc.last+`"`) || !strings.Contains(got, tc.divider) {
				t.Fatalf("want %s then device then %s around %s:\n%s", tc.first, tc.last, tc.divider, got)
			}
		})
	}
}

// A pin a route meets sits outside its action, touching the border on one side:
// the side the route's end lies off, the farther one past a corner, and the
// nearest one for an end on or inside the box.
func TestPinBoxTouchesOneSideOutsideTheBox(t *testing.T) {
	box := nodeBox{low: Point{X: 0, Y: 0}, high: Point{X: 100, Y: 50}}
	for name, tc := range map[string]struct {
		end    Point
		centre Point
	}{
		"below":                {Point{X: 40, Y: 60}, Point{X: 40, Y: 56}},
		"right":                {Point{X: 130, Y: 20}, Point{X: 106, Y: 20}},
		"past corner, right":   {Point{X: 120, Y: 60}, Point{X: 106, Y: 50}},
		"past corner, below":   {Point{X: 105, Y: 80}, Point{X: 100, Y: 56}},
		"on the border":        {Point{X: 100, Y: 20}, Point{X: 106, Y: 20}},
		"inside, near the top": {Point{X: 50, Y: 4}, Point{X: 50, Y: -6}},
	} {
		pin := pinBox(box, box.pinSide(tc.end, tc.end), tc.end)
		if got := pin.centre(); got != tc.centre {
			t.Errorf("%s: pin centre = %v, want %v", name, got, tc.centre)
		}
		inside := pin.low.X < box.high.X && pin.high.X > box.low.X && pin.low.Y < box.high.Y && pin.high.Y > box.low.Y
		if inside {
			t.Errorf("%s: pin %v..%v overlaps the box", name, pin.low, pin.high)
		}
	}
}

// A flow into a pin of an action the drawing leaves unplaced is left undrawn
// with the action, and no edge is written to the pin or to a cell of the
// undeclared node, whether the action would be boxed or, having members,
// drawn as a cluster.
func TestPortEndOfOmittedOwnerIsNoEndpoint(t *testing.T) {
	for name, children := range map[string][]*Node{
		"plain":   nil,
		"cluster": {{ID: "inner", Kind: "action", Name: "inner"}},
	} {
		rendering := &Rendering{
			View: "V", Kind: KindAction,
			Roots: []*Node{
				{ID: "A", Kind: "action", Name: "a", Geometry: &Geometry{X: 10, Y: 10, Width: 100, Height: 40, HasSize: true},
					Ports: []Port{{ID: "A.0", Name: "result", Direction: PortOut}}},
				{ID: "B", Kind: "action", Name: "b", Children: children, Ports: []Port{{ID: "B.0", Name: "input", Direction: PortIn}}},
				{ID: "C", Kind: "action", Name: "c", Geometry: &Geometry{X: 10, Y: 100, Width: 100, Height: 40, HasSize: true}},
			},
			Edges: []Edge{
				{From: "A", To: "B", FromPort: "A.0", ToPort: "B.0", Kind: EdgeFlow},
				{From: "A", To: "C", Kind: EdgeSuccession},
			},
		}
		w := newDOTWriter(rendering, Options{}, false)
		if end := w.portEnd("B", "B.0"); end != "" {
			t.Errorf("%s: port end at the omitted owner is %q, want none", name, end)
		}
		if end := w.portEnd("A", "A.0"); end != `"A.0"` {
			t.Errorf("%s: port end at the drawn owner is %q, want the pin", name, end)
		}
		source, err := rendering.DOTWith(Options{})
		if err != nil {
			t.Fatalf("%s: DOTWith: %v", name, err)
		}
		checkDOTSyntax(t, source)
		if strings.Contains(source, `"B`) || strings.Count(source, " -> ") != 1 {
			t.Errorf("%s: an edge or node is written at the omitted action:\n%s", name, source)
		}
		if !strings.Contains(source, "without a position, left undrawn, and 1 edge(s) at them\n") {
			t.Errorf("%s: the undrawn flow is not noticed:\n%s", name, source)
		}
	}
}
