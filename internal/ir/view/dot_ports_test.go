package view

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"
)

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
				wantY[port.ID] = y - 180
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
			checkCrowdedPinLabels(t, got, boxes, receiver.Ports, frame)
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
			checkCrowdedPinLabels(t, got, boxes, append(slices.Clone(a.Ports), b.Ports...), frame)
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
	xlp := regexp.MustCompile(`xlp="([^,]+),([^"]+)"`)
	labels := map[string]nodeBox{}
	for _, node := range dotPinnedNode.FindAllStringSubmatch(got, -1) {
		id, attrs := node[1], node[2]
		if !strings.HasPrefix(id, "n1.") {
			continue
		}
		pos := xlp.FindStringSubmatch(attrs)
		if pos == nil {
			t.Errorf("no explicit label position for %s", id)
			continue
		}
		at := Point{X: dotNumber(t, pos[1]), Y: -dotNumber(t, pos[2])}
		pin := boxes[id]
		_, name, _ := strings.Cut(attrs, `xlabel="`)
		name, _, _ = strings.Cut(name, `"`)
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
	xlp := regexp.MustCompile(`xlp="([^,]+),([^"]+)"`)
	attrs := map[string]string{}
	for _, node := range dotPinnedNode.FindAllStringSubmatch(dot, -1) {
		attrs[node[1]] = node[2]
	}
	labels := map[string]nodeBox{}
	for _, port := range ports {
		pos := xlp.FindStringSubmatch(attrs[port.ID])
		_, name, _ := strings.Cut(attrs[port.ID], `xlabel="`)
		name, _, _ = strings.Cut(name, `"`)
		if strings.TrimPrefix(name, "^") != port.Name {
			t.Errorf("pin %s (%s) lacks its own named label", port.ID, port.Name)
			continue
		}
		pin := boxes[port.ID]
		if pos == nil {
			t.Errorf("pin %s (%s) lacks its own named and positioned label", port.ID, port.Name)
			continue
		}
		at := Point{X: dotNumber(t, pos[1]), Y: -dotNumber(t, pos[2])}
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
