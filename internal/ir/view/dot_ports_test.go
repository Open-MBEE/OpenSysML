package view

import (
	"math"
	"regexp"
	"strings"
	"testing"
)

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
