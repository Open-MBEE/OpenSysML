package view

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// nestedPlacedRendering is an action flow whose containers are placed by corner alone, two deep
// under a container nothing places, beside a placed container of one action: issue #3183.
func nestedPlacedRendering() *Rendering {
	at := func(x, y float64) *Geometry { return &Geometry{X: x, Y: y} }
	return &Rendering{View: "V", Kind: KindAction, Roots: []*Node{
		{ID: "n0", Kind: "action", Name: "Action A", Children: []*Node{
			{ID: "n1", Kind: "performer", Name: "Subsystem A1", Geometry: at(100, 100), Children: []*Node{
				{ID: "n2", Kind: "action", Name: "Action A1", Geometry: at(108, 150), Children: []*Node{
					{ID: "n3", Kind: "action", Name: "Action A1b", Geometry: at(300, 400)},
					{ID: "n4", Kind: "action", Name: "Action A1c", Geometry: at(300, 550)},
				}},
				{ID: "n5", Kind: "action", Name: "Action A2", Geometry: at(700, 380)},
			}},
			{ID: "n6", Kind: "performer", Name: "Actor A1", Geometry: at(920, 620), Children: []*Node{
				{ID: "n7", Kind: "action", Name: "Action A3", Geometry: at(960, 690)},
			}},
		}},
	}, Edges: []Edge{
		{From: "n3", To: "n4", Kind: EdgeSuccession},
		{From: "n2", To: "n5", Kind: EdgeSuccession},
		{From: "n5", To: "n7", Kind: EdgeSuccession},
	}}
}

var (
	nestedCluster = regexp.MustCompile(`^(\s*)subgraph "cluster_([^"]+)" \{$`)
	nestedBB      = regexp.MustCompile(`^\s*bb="([-0-9.]+),([-0-9.]+),([-0-9.]+),([-0-9.]+)";$`)
	nestedCorner  = regexp.MustCompile(`^\s*"([^":]+):corner([01])" \[shape=point, style=invis, .*pos="([-0-9.]+),([-0-9.]+)!", pin=true\];$`)
)

// graphvizBox is a box in Graphviz's points, y upward: low is its bottom left corner.
func graphvizBox(t *testing.T, fields []string) nodeBox {
	t.Helper()
	var v [4]float64
	for i, field := range fields {
		f, err := strconv.ParseFloat(field, 64)
		if err != nil {
			t.Fatalf("bb field %q: %v", field, err)
		}
		v[i] = f
	}
	return nodeBox{low: Point{X: v[0], Y: v[1]}, high: Point{X: v[2], Y: v[3]}}
}

// The clusters of a positioned drawing are written side by side, each held to its box by two
// pinned corners, with its title clear above the clusters it holds: plain neato nests none.
func TestDOTNestedPlacedClustersKeepTheirBoxes(t *testing.T) {
	dot, err := nestedPlacedRendering().DOT()
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	checkDOTSyntax(t, dot)
	boxes, corners := map[string]nodeBox{}, map[string][2]Point{}
	current := ""
	for _, line := range strings.Split(dot, "\n") {
		if m := nestedCluster.FindStringSubmatch(line); m != nil {
			if current = m[2]; m[1] != "  " {
				t.Errorf("the cluster of %s is written inside another:\n%s", current, dot)
			}
		}
		if m := nestedBB.FindStringSubmatch(line); m != nil {
			boxes[current] = graphvizBox(t, m[1:])
		}
		if m := nestedCorner.FindStringSubmatch(line); m != nil {
			index, _ := strconv.Atoi(m[2])
			pinned := corners[m[1]]
			pinned[index].X, _ = strconv.ParseFloat(m[3], 64)
			pinned[index].Y, _ = strconv.ParseFloat(m[4], 64)
			corners[m[1]] = pinned
		}
	}
	for _, id := range []string{"n0", "n1", "n2", "n6"} {
		box, ok := boxes[id]
		if !ok {
			t.Fatalf("the cluster of %s has no bb:\n%s", id, dot)
		}
		pinned, ok := corners[id]
		if !ok {
			t.Fatalf("the cluster of %s has no pinned corners:\n%s", id, dot)
		}
		if span := (nodeBox{low: Point{X: pinned[0].X, Y: pinned[1].Y}, high: Point{X: pinned[1].X, Y: pinned[0].Y}}); span != box {
			t.Errorf("the corners of %s span %v, not its bb %v", id, span, box)
		}
	}
	// A title of a keyword line over a name line: 10 and 14 points of text.
	const title = 24.0
	for _, pair := range [][2]string{{"n0", "n1"}, {"n0", "n6"}, {"n1", "n2"}} {
		outer, inner := boxes[pair[0]], boxes[pair[1]]
		if !outer.encloses(inner) {
			t.Errorf("the cluster of %s, %v, does not hold that of %s, %v", pair[0], outer, pair[1], inner)
		}
		if room := outer.high.Y - inner.high.Y; room < title {
			t.Errorf("the cluster of %s leaves %v points above that of %s, less than its title's %v", pair[0], room, pair[1], title)
		}
	}
	// The stated corners stand.
	if box := boxes["n1"]; box.low.X != 100 || box.high.Y != -100 {
		t.Errorf("the cluster of n1 is drawn at %v, not from its stated corner (100, 100)", box)
	}
	if box := boxes["n6"]; box.low.X != 920 || box.high.Y != -620 {
		t.Errorf("the cluster of n6 is drawn at %v, not from its stated corner (920, 620)", box)
	}
}

// A cluster boxed round its members takes no room for its title where a node outside it is drawn.
func TestDOTClusterTitleRoomStopsAtANodeOutside(t *testing.T) {
	sized := func(x, y, height float64) *Geometry {
		return &Geometry{X: x, Y: y, Width: 80, Height: height, HasSize: true}
	}
	rendering := &Rendering{View: "V", Kind: KindInterconnection, Roots: []*Node{
		{ID: "above", Kind: "part", Name: "above", Geometry: sized(100, 62, 30)},
		{ID: "c", Kind: "part", Name: "c", Children: []*Node{{ID: "m", Kind: "part", Name: "m", Geometry: sized(100, 100, 40)}}},
		{ID: "early", Kind: "part", Name: "early", Children: []*Node{{ID: "e", Kind: "part", Name: "e", Geometry: sized(250, 100, 40)}}},
		{ID: "after", Kind: "part", Name: "after", Geometry: sized(250, 62, 30)},
		{ID: "free", Kind: "part", Name: "free", Children: []*Node{{ID: "f", Kind: "part", Name: "f", Geometry: sized(400, 100, 40)}}},
	}}
	dot, err := rendering.DOT()
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	tops, current := map[string]float64{}, ""
	for _, line := range strings.Split(dot, "\n") {
		if m := nestedCluster.FindStringSubmatch(line); m != nil {
			current = m[2]
		}
		if m := nestedBB.FindStringSubmatch(line); m != nil {
			tops[current] = -graphvizBox(t, m[1:]).high.Y
		}
	}
	// The member's top less the cluster margin is the bottom of the node above.
	for _, id := range []string{"c", "early"} {
		if top, ok := tops[id]; !ok || top != 92 {
			t.Errorf("the cluster of %s reaches up to %v, not to the node above it at 92:\n%s", id, top, dot)
		}
	}
	if top, ok := tops["free"]; !ok || top > 92-24 {
		t.Errorf("the cluster of free reaches up to %v, leaving its title less than 24 points:\n%s", top, dot)
	}
}

// Graphviz draws every cluster of the nested drawing in its stated box, its title clear of what
// is inside it, both under neato -n and as `dot -Tpng` runs it: layout=neato with no -n.
func TestDOTNestedPlacedClustersWithInstalledDot(t *testing.T) {
	dot := graphvizPath(t)
	source, err := nestedPlacedRendering().DOT()
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	type object struct {
		Name    string `json:"name"`
		BB      string `json:"bb"`
		Pos     string `json:"pos"`
		Width   string `json:"width"`
		Height  string `json:"height"`
		LP      string `json:"lp"`
		LWidth  string `json:"lwidth"`
		LHeight string `json:"lheight"`
	}
	number := func(s string) float64 {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatalf("number %q: %v", s, err)
		}
		return f
	}
	centred := func(pos string, width, height float64) nodeBox {
		x, y, _ := strings.Cut(pos, ",")
		cx, cy := number(x), number(y)
		return nodeBox{low: Point{X: cx - width/2, Y: cy - height/2}, high: Point{X: cx + width/2, Y: cy + height/2}}
	}
	const tolerance = 1.0
	for _, args := range [][]string{{"-Tjson"}, {"-Kneato", "-n", "-Tjson"}} {
		cmd := exec.Command(dot, args...)
		cmd.Stdin = strings.NewReader(source)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("dot %v: %v\n%s", args, err, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("dot %v warned: %s", args, stderr.String())
		}
		var graph struct {
			Objects []object `json:"objects"`
		}
		if err := json.Unmarshal(out, &graph); err != nil {
			t.Fatalf("dot %v: %v", args, err)
		}
		clusters, titles, nodes := map[string]nodeBox{}, map[string]nodeBox{}, map[string]nodeBox{}
		for _, o := range graph.Objects {
			switch id, cluster := strings.CutPrefix(o.Name, "cluster_"); {
			case cluster:
				clusters[id] = graphvizBox(t, strings.Split(o.BB, ","))
				titles[id] = centred(o.LP, number(o.LWidth)*72, number(o.LHeight)*72)
			case o.Width != "" && number(o.Width) > 0:
				nodes[o.Name] = centred(o.Pos, number(o.Width)*72, number(o.Height)*72)
			}
		}
		// Without -n Graphviz moves the drawing to its own origin, so the boxes are compared from n0's.
		origin := clusters["n0"].low
		stated := map[string]Point{"n1": {X: 100, Y: 100}, "n2": {X: 108, Y: 150}, "n6": {X: 920, Y: 620}}
		top := clusters["n0"].high.Y - origin.Y
		var first *Point
		for _, id := range []string{"n1", "n2", "n6"} {
			box, ok := clusters[id]
			if !ok {
				t.Fatalf("dot %v draws no cluster for %s", args, id)
			}
			if !clusters["n0"].encloses(box) {
				t.Errorf("dot %v: the cluster of n0, %v, does not hold that of %s, %v", args, clusters["n0"], id, box)
			}
			// The corner a cluster is stated at is its top left: x from the left, y down from the top.
			offset := Point{X: box.low.X - origin.X - stated[id].X, Y: top - (box.high.Y - origin.Y) - stated[id].Y}
			if first == nil {
				first = &offset
			} else if dx, dy := offset.X-first.X, offset.Y-first.Y; dx < -tolerance || dx > tolerance || dy < -tolerance || dy > tolerance {
				t.Errorf("dot %v: the cluster of %s is drawn %v off its stated corner, the first %v", args, id, offset, *first)
			}
		}
		inside := map[string][]string{"n0": {"n1", "n6"}, "n1": {"n2"}}
		members := map[string][]string{"n0": {"n3", "n4", "n5", "n7"}, "n1": {"n3", "n4", "n5"}, "n2": {"n3", "n4"}, "n6": {"n7"}}
		for id, title := range titles {
			if !clusters[id].holds(title.low) || !clusters[id].holds(title.high) {
				t.Errorf("dot %v: the title of %s, %v, is not inside its cluster, %v", args, id, title, clusters[id])
			}
			for _, inner := range inside[id] {
				if title.overlap(clusters[inner]) > 0 {
					t.Errorf("dot %v: the title of %s, %v, is drawn over the cluster of %s, %v", args, id, title, inner, clusters[inner])
				}
				if title.overlap(titles[inner]) > 0 {
					t.Errorf("dot %v: the titles of %s, %v, and %s, %v, overlap", args, id, title, inner, titles[inner])
				}
			}
			for _, member := range members[id] {
				box, ok := nodes[member]
				if !ok {
					t.Fatalf("dot %v draws no node %s", args, member)
				}
				if title.overlap(box) > 0 {
					t.Errorf("dot %v: the title of %s, %v, is drawn over the node %s, %v", args, id, title, member, box)
				}
				if !clusters[id].holds(box.low) || !clusters[id].holds(box.high) {
					t.Errorf("dot %v: the cluster of %s, %v, does not hold the node %s, %v", args, id, clusters[id], member, box)
				}
			}
		}
		if len(titles) != 4 {
			t.Errorf("dot %v draws %d clusters, not 4", args, len(titles))
		}
	}
}
