package view

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

// placeLayered lays a client's drawing out with the Graphviz at path.
func placeLayered(g LayeredGraph, path string) (map[string]layout.Box, error) {
	laid, err := g.Graph()
	if err != nil {
		return nil, err
	}
	return layout.PlaceContext(context.Background(), path, laid)
}

// A client's drawing becomes the graph Graphviz lays out: nodes nested under their parents in the order
// given, an unknown parent a root, and the edges ranked as a rendering's are, with the unseen rank links.
func TestLayeredGraphNestsAndRanksLikeARendering(t *testing.T) {
	g := LayeredGraph{
		Direction: DirectionLeftRight,
		Gap:       40,
		Pad:       16,
		Nodes: []LayeredNode{
			{ID: "box", Width: 120, Height: 30},
			{ID: "first", Parent: "box", Width: 80, Height: 40, Rank: 1},
			{ID: "second", Parent: "box", Width: 80, Height: 40, Rank: 2},
			{ID: "loose", Parent: "box", Width: 80, Height: 40},
			{ID: "stray", Parent: "nowhere", Width: 60, Height: 20},
		},
		Edges: []LayeredEdge{{From: "second", To: "first"}, {From: "stray", To: "box"}, {From: "stray", To: "gone"}},
	}
	got, err := g.Graph()
	if err != nil {
		t.Fatal(err)
	}
	want := layout.Graph{
		Direction: "LR",
		Gap:       40,
		Pad:       16,
		// A container keeps the gap from a sibling beside it too.
		Room: 40,
		Nodes: []layout.Node{
			{ID: "box", Width: 120, Height: 30, Children: []layout.Node{
				{ID: "first", Width: 80, Height: 40},
				{ID: "second", Width: 80, Height: 40},
				{ID: "loose", Width: 80, Height: 40},
			}},
			{ID: "stray", Width: 60, Height: 20},
		},
		Edges: []layout.Edge{
			// Drawn second to first, laid out with the ranks it runs against.
			{From: "first", To: "second"},
			{From: "stray", To: "box"},
			{From: "stray", To: "gone"},
			{From: "first", To: "second"},
			{From: "second", To: "loose"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("graph =\n%+v\nwant\n%+v", got, want)
	}
}

// Siblings no edge reaches are wrapped into rows by unseen links rather than
// ranked in one line; a sibling an edge reaches, itself or inside it, is not.
func TestLayeredGraphWrapsUnwiredSiblings(t *testing.T) {
	g := LayeredGraph{Nodes: []LayeredNode{
		{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}, {ID: "e"},
		{ID: "wired"}, {ID: "holder"}, {ID: "held", Parent: "holder"},
		{ID: "p", Parent: "e"}, {ID: "q", Parent: "e"},
	}, Edges: []LayeredEdge{{From: "wired", To: "held"}}}
	got, err := g.Graph()
	if err != nil {
		t.Fatal(err)
	}
	want := []layout.Edge{
		{From: "wired", To: "held"},
		// Five loose roots in rows of three; the two members of e stay side by side.
		{From: "a", To: "d"},
		{From: "b", To: "e"},
	}
	if !reflect.DeepEqual(got.Edges, want) {
		t.Errorf("edges = %+v, want %+v", got.Edges, want)
	}
	path, err := locateHostDot(t)
	if err != nil {
		t.Skipf("%v; the placement is unchecked", err)
	}
	g = LayeredGraph{Gap: 40, Pad: 16}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"} {
		g.Nodes = append(g.Nodes, LayeredNode{ID: id, Width: 80, Height: 40})
	}
	boxes, err := placeLayered(g, path)
	if err != nil {
		t.Fatal(err)
	}
	rows, columns := map[float64]bool{}, map[float64]bool{}
	for _, box := range boxes {
		rows[box.Y], columns[box.X] = true, true
	}
	if len(rows) != 3 || len(columns) != 3 {
		t.Errorf("nine loose nodes sit in %d rows and %d columns, not three by three: %+v", len(rows), len(columns), boxes)
	}
}

// A drawing no layout can be made of is refused before Graphviz is started.
func TestLayeredGraphRefusesWhatCannotBeLaidOut(t *testing.T) {
	leaf := LayeredNode{ID: "a", Width: 10, Height: 10}
	many := make([]LayeredNode, LayeredGraphMaxNodes+1)
	// Two ranks of 150 siblings ask for 22,500 unseen links, each node of the first to each of the second.
	var ranked []LayeredNode
	for i := range 300 {
		ranked = append(ranked, LayeredNode{ID: fmt.Sprint("r", i), Width: 10, Height: 10, Rank: 1 + i/150})
	}
	for name, c := range map[string]struct {
		graph LayeredGraph
		want  string
	}{
		"no id":         {LayeredGraph{Nodes: []LayeredNode{{Width: 1, Height: 1}}}, "without an id"},
		"twice":         {LayeredGraph{Nodes: []LayeredNode{leaf, leaf}}, `"a" is given twice`},
		"negative side": {LayeredGraph{Nodes: []LayeredNode{{ID: "a", Width: -1, Height: 1}}}, `"a" is -1 by 1`},
		"huge side":     {LayeredGraph{Nodes: []LayeredNode{{ID: "a", Width: 1, Height: 1e9}}}, `"a" is 1 by 1e+09`},
		"negative room": {LayeredGraph{Nodes: []LayeredNode{{ID: "a", Width: 1, Height: 1, Beside: -3}}}, `"a" keeps -3 beside it`},
		"negative rank": {LayeredGraph{Nodes: []LayeredNode{{ID: "a", Rank: -2}}}, "rank -2"},
		"own parent":    {LayeredGraph{Nodes: []LayeredNode{{ID: "a", Parent: "a"}}}, `"a" is nested in itself`},
		"cycle": {LayeredGraph{Nodes: []LayeredNode{
			{ID: "a", Parent: "b"}, {ID: "b", Parent: "a"}, {ID: "c", Parent: "a"},
		}}, "is nested in itself"},
		"direction":  {LayeredGraph{Direction: "UP", Nodes: []LayeredNode{leaf}}, `direction "UP"`},
		"gap":        {LayeredGraph{Gap: -4, Nodes: []LayeredNode{leaf}}, "gap -4"},
		"rank gap":   {LayeredGraph{RankGap: math.NaN(), Nodes: []LayeredNode{leaf}}, "rank gap NaN"},
		"too many":   {LayeredGraph{Nodes: many}, "at most 5000"},
		"many edges": {LayeredGraph{Nodes: []LayeredNode{leaf}, Edges: make([]LayeredEdge, LayeredGraphMaxEdges+1)}, "at most 20000"},
		"many ranks": {LayeredGraph{Nodes: ranked}, "links between ranks: at most 20000"},
	} {
		if _, err := c.graph.Graph(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want one naming %q", name, err, c.want)
		}
	}
}

// With a Graphviz on the host the boxes come back at the sizes given, a
// container round its members under its header, ranks along the direction.
func TestLayeredGraphPlacesWithGraphviz(t *testing.T) {
	path, err := locateHostDot(t)
	if err != nil {
		t.Skipf("%v; the placement is unchecked", err)
	}
	g := LayeredGraph{
		Direction: DirectionLeftRight,
		Gap:       40,
		Pad:       16,
		Nodes: []LayeredNode{
			{ID: "box", Width: 120, Height: 30},
			{ID: "in", Parent: "box", Width: 80, Height: 40},
			{ID: "out", Parent: "box", Width: 90, Height: 50},
			{ID: "far", Width: 60, Height: 20},
		},
		Edges: []LayeredEdge{{From: "in", To: "out"}, {From: "out", To: "far"}},
	}
	boxes, err := placeLayered(g, path)
	if err != nil {
		t.Fatal(err)
	}
	in, out, far, box := boxes["in"], boxes["out"], boxes["far"], boxes["box"]
	if in.Width != 80 || in.Height != 40 || out.Width != 90 || out.Height != 50 || far.Width != 60 || far.Height != 20 {
		t.Errorf("leaves are %+v, %+v and %+v, not the sizes given", in, out, far)
	}
	if !(in.X+in.Width+40 <= out.X && out.X+out.Width+40 <= far.X) {
		t.Errorf("in %+v, out %+v and far %+v do not run left to right a gap apart", in, out, far)
	}
	g.RankGap = 150
	apart, err := placeLayered(g, path)
	if err != nil {
		t.Fatal(err)
	}
	if in, out := apart["in"], apart["out"]; in.X+in.Width+150 > out.X {
		t.Errorf("in %+v and out %+v are not a rank gap apart", in, out)
	}
	for name, member := range map[string]layout.Box{"in": in, "out": out} {
		if member.X < box.X+16 || member.Y < box.Y+30 || member.X+member.Width > box.X+box.Width-16 || member.Y+member.Height > box.Y+box.Height-16 {
			t.Errorf("%s %+v is not inside %+v under its header, a pad from its border", name, member, box)
		}
	}
	if far.X < box.X+box.Width {
		t.Errorf("far %+v overlaps the container %+v", far, box)
	}
}

// A box ranked beside a container is a gap from its border, as from any sibling: dot alone
// leaves a pad there, too little for a drawing to route an edge between the two.
func TestLayeredGraphKeepsAGapBetweenAContainerAndTheBoxBesideIt(t *testing.T) {
	g := LayeredGraph{
		Direction: DirectionLeftRight,
		Gap:       48,
		Pad:       16,
		Nodes: []LayeredNode{
			{ID: "all", Width: 100, Height: 50},
			{ID: "box", Parent: "all", Width: 100, Height: 50},
			{ID: "in", Parent: "box", Width: 100, Height: 50},
			{ID: "out", Parent: "box", Width: 100, Height: 50},
			{ID: "above", Parent: "all", Width: 100, Height: 50},
			{ID: "below", Parent: "all", Width: 100, Height: 50},
		},
		Edges: []LayeredEdge{{From: "in", To: "out"}, {From: "box", To: "above"}, {From: "box", To: "below"}},
	}
	laid, err := g.Graph()
	if err != nil {
		t.Fatal(err)
	}
	path, err := locateHostDot(t)
	if err != nil {
		t.Skipf("%v; the placement is unchecked", err)
	}
	boxes, err := layout.PlaceContext(context.Background(), path, laid)
	if err != nil {
		t.Fatal(err)
	}
	box := boxes["box"]
	beside := 0
	for _, id := range []string{"above", "below"} {
		other := boxes[id]
		if other.X+other.Width <= box.X || other.X >= box.X+box.Width {
			continue
		}
		beside++
		if other.Y+other.Height+g.Gap > box.Y && box.Y+box.Height+g.Gap > other.Y {
			t.Errorf("%s %+v is less than a gap of %v from the container %+v", id, other, g.Gap, box)
		}
	}
	if beside == 0 {
		t.Errorf("neither box is ranked beside the container %+v: %+v", box, boxes)
	}
}

// The room round a nested container is not taken out of the rank gap: the container holding it
// is as far from the box its member is wired to, in the next rank, as it is without that room.
func TestLayeredGraphKeepsTheRankGapOutsideANestedContainer(t *testing.T) {
	path, err := locateHostDot(t)
	if err != nil {
		t.Skipf("%v; the placement is unchecked", err)
	}
	g := LayeredGraph{
		Direction: DirectionLeftRight,
		Gap:       48,
		RankGap:   112,
		Pad:       16,
		Nodes: []LayeredNode{
			{ID: "outer", Width: 100, Height: 40},
			{ID: "inner", Parent: "outer", Width: 100, Height: 40},
			{ID: "in", Parent: "inner", Width: 100, Height: 40},
			{ID: "beside", Parent: "outer", Width: 100, Height: 40},
			{ID: "next", Width: 100, Height: 40},
		},
		Edges: []LayeredEdge{{From: "in", To: "next"}},
	}
	laid, err := g.Graph()
	if err != nil {
		t.Fatal(err)
	}
	apart := func(graph layout.Graph) float64 {
		boxes, err := layout.PlaceContext(context.Background(), path, graph)
		if err != nil {
			t.Fatal(err)
		}
		return boxes["next"].X - (boxes["outer"].X + boxes["outer"].Width)
	}
	with := apart(laid)
	laid.Room = 0
	if without := apart(laid); with < without {
		t.Errorf("the container is %v from the next rank with room round its member, %v without", with, without)
	}
}
