//go:build !js && !wasip1

package route

import (
	"reflect"
	"slices"
	"strconv"
	"testing"
)

// routeOrFail routes the edges, indexed by position, and returns each route
// under that position.
func routeOrFail(t *testing.T, shapes []Shape, edges []Edge, bounds *Box) map[int][]Point {
	t.Helper()
	indexed := make([]Edge, len(edges))
	for i, edge := range edges {
		edge.Index = i
		indexed[i] = edge
	}
	routes, err := Routes(shapes, indexed, bounds)
	if err != nil {
		t.Fatal(err)
	}
	byIndex := make(map[int][]Point, len(routes))
	for _, route := range routes {
		byIndex[route.Index] = route.Points
	}
	return byIndex
}

// An edge between two boxes with a third between them bends around it, every
// segment horizontal or vertical, from the source's border to the target's.
func TestRoutesDetourAroundAnObstacle(t *testing.T) {
	shapes := []Shape{
		{ID: "a", Box: Box{X: 40, Y: 70, Width: 120, Height: 60}},
		{ID: "b", Box: Box{X: 340, Y: 270, Width: 120, Height: 60}},
		{ID: "wall", Box: Box{X: 210, Y: 160, Width: 80, Height: 80}},
	}
	routes := routeOrFail(t, shapes, []Edge{{From: "a", To: "b"}}, nil)
	route := routes[0]
	if len(route) < 3 {
		t.Fatalf("route %v has no bend", route)
	}
	if !orthogonal(route) {
		t.Errorf("route %v is not orthogonal", route)
	}
	wall := shapes[2].Box
	for i := 1; i < len(route); i++ {
		if crossesBoxInterior(route[i-1], route[i], wall) {
			t.Errorf("segment %v-%v crosses the obstacle", route[i-1], route[i])
		}
	}
	if !onBorder(route[0], shapes[0].Box) || !onBorder(route[len(route)-1], shapes[1].Box) {
		t.Errorf("route %v does not run border to border", route)
	}
}

// An edge naming ports leaves and arrives at their faces.
func TestRoutesAttachAtNamedPorts(t *testing.T) {
	shapes := []Shape{
		{ID: "a", Box: Box{X: 0, Y: 0, Width: 100, Height: 50}, Ports: []Port{{ID: "out", Side: East, Offset: 0.5}}},
		{ID: "b", Box: Box{X: 300, Y: 200, Width: 100, Height: 50}, Ports: []Port{{ID: "in", Side: West, Offset: 0.5}}},
	}
	routes := routeOrFail(t, shapes, []Edge{{From: "a", To: "b", FromPort: "out", ToPort: "in"}}, nil)
	route := routes[0]
	if want := (Point{X: 105, Y: 25}); route[0] != want {
		t.Errorf("route starts at %v, want the port face %v", route[0], want)
	}
	if want := (Point{X: 295, Y: 225}); route[len(route)-1] != want {
		t.Errorf("route ends at %v, want the port face %v", route[len(route)-1], want)
	}
}

// The same input routes the same way every time, and an edge whose end is not
// among the shapes gets no route.
func TestRoutesAreDeterministicAndSkipUnknownEnds(t *testing.T) {
	shapes := []Shape{
		{ID: "a", Box: Box{X: 0, Y: 0, Width: 80, Height: 40}},
		{ID: "b", Box: Box{X: 200, Y: 0, Width: 80, Height: 40}},
		{ID: "c", Box: Box{X: 100, Y: 150, Width: 80, Height: 40}},
	}
	edges := []Edge{{From: "a", To: "b"}, {From: "b", To: "c"}, {From: "c", To: "a"}, {From: "a", To: "ghost"}}
	first := routeOrFail(t, shapes, edges, nil)
	for i := range edges {
		edges[i].Index = i
	}
	again, err := routeAll(shapes, edges, nil)
	if err != nil {
		t.Fatal(err)
	}
	second := make(map[int][]Point, len(again))
	for _, r := range again {
		second[r.Index] = r.Points
	}
	if !reflect.DeepEqual(first, second) {
		t.Errorf("routes differ between runs:\n%v\n%v", first, second)
	}
	for i := 0; i < 3; i++ {
		if len(first[i]) < 2 {
			t.Errorf("edge %d has route %v", i, first[i])
		}
	}
	if first[3] != nil {
		t.Errorf("the edge to an unknown shape got route %v", first[3])
	}
}

// Routes keep inside the bounds they are given.
func TestRoutesStayInsideBounds(t *testing.T) {
	bounds := Box{X: 0, Y: 0, Width: 400, Height: 200}
	shapes := []Shape{
		{ID: "a", Box: Box{X: 20, Y: 80, Width: 80, Height: 40}},
		{ID: "b", Box: Box{X: 300, Y: 80, Width: 80, Height: 40}},
	}
	routes := routeOrFail(t, shapes, []Edge{{From: "a", To: "b"}}, &bounds)
	for _, p := range routes[0] {
		if p.X < bounds.X || p.Y < bounds.Y || p.X > bounds.X+bounds.Width || p.Y > bounds.Y+bounds.Height {
			t.Errorf("point %v lies outside %v", p, bounds)
		}
	}
}

func TestCleanRouteDropsDoubledAndCollinearPoints(t *testing.T) {
	got := cleanRoute([]Point{{0, 0}, {0, 0}, {10, 0}, {20, 0}, {20, 5}, {20, 10}}, false)
	want := []Point{{0, 0}, {20, 0}, {20, 10}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("cleanRoute = %v, want %v", got, want)
	}
	if cleanRoute([]Point{{1, 1}, {1, 1}}, false) != nil {
		t.Error("a single point is a route")
	}
}

func TestCleanRouteKeepsReversals(t *testing.T) {
	path := []Point{{0, 0}, {10, 0}, {10, 10}, {10, 5}}
	if got := cleanRoute(path, true); !reflect.DeepEqual(got, path) {
		t.Errorf("cleanRoute = %v, want %v", got, path)
	}
}

func onBorder(p Point, box Box) bool {
	const eps = 1e-6
	onX := p.X >= box.X-PortSize && p.X <= box.X+box.Width+PortSize
	onY := p.Y >= box.Y-PortSize && p.Y <= box.Y+box.Height+PortSize
	atLeft := abs(p.X-box.X) < eps || abs(p.X-(box.X+box.Width)) < eps
	atTop := abs(p.Y-box.Y) < eps || abs(p.Y-(box.Y+box.Height)) < eps
	return (atLeft && onY) || (atTop && onX)
}

func crossesBoxInterior(a, b Point, box Box) bool {
	minX, maxX := min(a.X, b.X), max(a.X, b.X)
	minY, maxY := min(a.Y, b.Y), max(a.Y, b.Y)
	return maxX > box.X && minX < box.X+box.Width && maxY > box.Y && minY < box.Y+box.Height
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func TestRoutesAFlushPinUnderAGenericOne(t *testing.T) {
	owner := Shape{ID: "owner", Box: Box{X: 0, Y: 0, Width: 200, Height: 40}, Ports: []Port{{ID: "hdr", Side: South, Offset: 0.5, Flush: true}}}
	member := Shape{ID: "member", Box: Box{X: 60, Y: 120, Width: 80, Height: 40}}
	routes, err := Routes([]Shape{owner, member}, []Edge{{Index: 0, From: "owner", FromPort: "hdr", To: "member"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 {
		t.Fatalf("routes = %v, want the flush pin at the middle of the header's underside routed", routes)
	}
	if first := routes[0].Points[0]; first != (Point{X: 100, Y: 40}) {
		t.Errorf("route starts at %v, want the pin at (100, 40)", first)
	}
}

// A drawing routed before gets the routes the router gave it, in a copy of its
// own, and a drawing differing anywhere Routes reads is routed for itself.
func TestRoutesOfADrawingRoutedBeforeAreItsOwn(t *testing.T) {
	shapes := []Shape{
		{ID: "a", Box: Box{X: 0, Y: 0, Width: 80, Height: 40}, Ports: []Port{{ID: "p", Side: East, Offset: 0.5}}},
		{ID: "b", Box: Box{X: 300, Y: 200, Width: 80, Height: 40}},
	}
	edges := []Edge{{Index: 0, From: "a", FromPort: "p", To: "b"}}
	bounds := &Box{X: -100, Y: -100, Width: 600, Height: 500}
	want, err := routeAll(shapes, edges, bounds)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := Routes(shapes, edges, bounds)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("routes %v, want the router's %v", got, want)
		}
		got[0].Points[0].X += 1000
	}

	key := routeKey(shapes, edges, bounds)
	vary := map[string]func(s []Shape, e []Edge, b **Box){
		"shape id":     func(s []Shape, _ []Edge, _ **Box) { s[1].ID = "c" },
		"shape box":    func(s []Shape, _ []Edge, _ **Box) { s[1].Box.Height++ },
		"port id":      func(s []Shape, _ []Edge, _ **Box) { s[0].Ports[0].ID = "q" },
		"port side":    func(s []Shape, _ []Edge, _ **Box) { s[0].Ports[0].Side = South },
		"port offset":  func(s []Shape, _ []Edge, _ **Box) { s[0].Ports[0].Offset = 0.25 },
		"port flush":   func(s []Shape, _ []Edge, _ **Box) { s[0].Ports[0].Flush = true },
		"port size":    func(s []Shape, _ []Edge, _ **Box) { s[0].Ports[0].DrawnSize = 12 },
		"port outside": func(s []Shape, _ []Edge, _ **Box) { s[0].Ports[0].Outside = true },
		"port owner":   func(s []Shape, _ []Edge, _ **Box) { s[1].Ports, s[0].Ports = s[0].Ports, nil },
		"edge index":   func(_ []Shape, e []Edge, _ **Box) { e[0].Index = 1 },
		"edge ends":    func(_ []Shape, e []Edge, _ **Box) { e[0].From, e[0].To = "b", "a" },
		"edge port":    func(_ []Shape, e []Edge, _ **Box) { e[0].FromPort, e[0].ToPort = "", "p" },
		"bounds":       func(_ []Shape, _ []Edge, b **Box) { *b = &Box{X: -100, Y: -100, Width: 600, Height: 501} },
		"no bounds":    func(_ []Shape, _ []Edge, b **Box) { *b = nil },
		"no edge":      func(_ []Shape, e []Edge, _ **Box) { e[0] = Edge{} },
		"split string": func(s []Shape, _ []Edge, _ **Box) { s[0].ID, s[0].Ports[0].ID = "ap", "" },
	}
	for name, change := range vary {
		s := []Shape{shapes[0], shapes[1]}
		s[0].Ports = []Port{shapes[0].Ports[0]}
		e := []Edge{edges[0]}
		b := bounds
		change(s, e, &b)
		if routeKey(s, e, b) == key {
			t.Errorf("a drawing differing in its %s shares the key", name)
		}
	}
}

func TestSafeFallbackAllowsRoundedAttachments(t *testing.T) {
	shapes := []Shape{
		{ID: "a", Box: Box{X: 0, Y: 0, Width: 40.25, Height: 20}},
		{ID: "b", Box: Box{X: 80.75, Y: 0, Width: 40, Height: 20}},
	}
	edge := Edge{From: "a", To: "b"}
	raw := []Point{{40.25, 10}, {80.75, 10}}
	points := cleanRoute(raw, false)
	if !safeFallback(raw, edge, shapes) || !safeFallback(points, edge, shapes) {
		t.Errorf("valid fallback %v rejected after rounding to %v", raw, points)
	}
	deep := []Point{{39, 10}, {81, 10}}
	if safeFallback(deep, edge, shapes) {
		t.Errorf("fallback %v accepted despite starting deeper than rounding permits", deep)
	}
	inward := []Point{{40, 10}, {-10, 10}, {-10, -10}, {81, -10}, {81, 10}}
	if safeFallback(inward, edge, shapes) {
		t.Errorf("fallback %v accepted despite crossing its source", inward)
	}
	other := append(slices.Clone(shapes), Shape{ID: "other", Box: Box{X: 50, Y: 0, Width: 20, Height: 20}})
	if safeFallback(points, edge, other) {
		t.Errorf("fallback %v accepted despite crossing an unrelated node", points)
	}
}

// The memo holds no more drawings than its limit, and drops the oldest first.
func TestRouteMemoDropsTheOldestDrawingPastItsLimit(t *testing.T) {
	var memo routeMemo
	key := func(i int) string { return strconv.Itoa(i) }
	for i := range routeMemoLimit + 2 {
		memo.put(key(i), []Route{{Index: i}})
	}
	if len(memo.routes) != routeMemoLimit {
		t.Fatalf("memo holds %d drawings, want %d", len(memo.routes), routeMemoLimit)
	}
	if slices.Contains(memo.order[:], key(0)) || slices.Contains(memo.order[:], key(1)) {
		t.Error("the memo still refers to the key of a drawing it dropped")
	}
	for i := range routeMemoLimit + 2 {
		got, ok := memo.get(key(i))
		if want := i >= 2; ok != want {
			t.Errorf("drawing %d kept = %v, want %v", i, ok, want)
		} else if ok && got[0].Index != i {
			t.Errorf("drawing %d has the routes of drawing %d", i, got[0].Index)
		}
	}
}
