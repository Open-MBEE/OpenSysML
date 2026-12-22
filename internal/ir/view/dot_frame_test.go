package view

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	framePinned = regexp.MustCompile(`^\s*"([^"]+)" \[.*pos="([-0-9.]+),([-0-9.]+)!"`)
	frameSize   = regexp.MustCompile(`width=([0-9.]+), height=([0-9.]+)`)
	frameBB     = regexp.MustCompile(`bb="([-0-9.]+),([-0-9.]+),([-0-9.]+),([-0-9.]+)"`)
)

// dotFrameDrawing is a positioned DOT drawing as Graphviz reads it, in points:
// the frame's `bb`, the pinned nodes' boxes and the sizeless pins.
type dotFrameDrawing struct {
	frame nodeBox
	boxes map[string]nodeBox
	pins  map[string]Point
}

func readDOTFrame(t *testing.T, dot string) dotFrameDrawing {
	t.Helper()
	number := func(text string) float64 {
		value, err := strconv.ParseFloat(text, 64)
		if err != nil {
			t.Fatalf("%q is no number: %v", text, err)
		}
		return value
	}
	_, framed, found := strings.Cut(dot, `subgraph "cluster_frame" {`)
	if !found {
		t.Fatalf("the drawing has no frame:\n%s", dot)
	}
	bb := frameBB.FindStringSubmatch(framed)
	if bb == nil {
		t.Fatalf("the frame states no bb:\n%s", dot)
	}
	drawing := dotFrameDrawing{boxes: map[string]nodeBox{}, pins: map[string]Point{},
		frame: nodeBox{low: Point{X: number(bb[1]), Y: number(bb[2])}, high: Point{X: number(bb[3]), Y: number(bb[4])}}}
	for _, line := range strings.Split(framed, "\n") {
		pinned := framePinned.FindStringSubmatch(line)
		if pinned == nil {
			continue
		}
		at := Point{X: number(pinned[2]), Y: number(pinned[3])}
		size := frameSize.FindStringSubmatch(line)
		if size == nil || number(size[1]) == 0 && number(size[2]) == 0 {
			drawing.pins[pinned[1]] = at
			continue
		}
		w, h := number(size[1])*36, number(size[2])*36
		drawing.boxes[pinned[1]] = nodeBox{low: Point{X: at.X - w, Y: at.Y - h}, high: Point{X: at.X + w, Y: at.Y + h}}
	}
	return drawing
}

// holds reports whether inner lies within outer, to the rounding of a coordinate.
func holds(outer, inner nodeBox) bool {
	const slack = 1e-6
	return inner.low.X >= outer.low.X-slack && inner.low.Y >= outer.low.Y-slack &&
		inner.high.X <= outer.high.X+slack && inner.high.Y <= outer.high.Y+slack
}

// A positioned drawing's frame compartments overlap no node and no other compartment,
// and the frame, pinned at the corners of its `bb`, holds them all and its header.
func TestDOTFrameCompartmentsClearOfNodes(t *testing.T) {
	cases := []struct {
		view         string
		unplaced     Unplaced
		nodes        int
		compartments []string
		onCanvas     bool
	}{
		{view: "onePlaced", nodes: 1, compartments: []string{"frame_tr", "frame_bl"}},
		{view: "onePlaced", unplaced: UnplacedStrip, nodes: 4, compartments: []string{"frame_tr", "frame_bl"}},
		{view: "allPlaced", nodes: 4, compartments: []string{"frame_tr", "frame_bl", "frame_br"}},
		{view: "documented", nodes: 4, compartments: []string{"frame_tr", "frame_bl", "frame_br"}},
		{view: "canvasCorners", nodes: 2, compartments: []string{"frame_tr", "frame_bl"}},
		{view: "canvasCorners", unplaced: UnplacedStrip, nodes: 4, compartments: []string{"frame_tr", "frame_bl"}},
		{view: "canvasLow", nodes: 2, compartments: []string{"frame_tr", "frame_br"}},
		{view: "canvasClear", nodes: 4, compartments: []string{"frame_tr", "frame_bl"}, onCanvas: true},
	}
	for _, tc := range cases {
		name := tc.view
		if tc.unplaced == UnplacedStrip {
			name += "/strip"
		}
		t.Run(name, func(t *testing.T) {
			rendering := render(t, "frame-bands.sysml", "FrameBands::"+tc.view)
			dot, err := rendering.DOTWith(Options{Unplaced: tc.unplaced})
			if err != nil {
				t.Fatalf("DOT: %v", err)
			}
			drawing := readDOTFrame(t, dot)
			cells, nodes := map[string]nodeBox{}, map[string]nodeBox{}
			for id, box := range drawing.boxes {
				if strings.HasPrefix(id, "frame_") {
					cells[id] = box
				} else {
					nodes[id] = box
				}
			}
			if len(nodes) != tc.nodes {
				t.Fatalf("%d nodes are drawn, want %d:\n%s", len(nodes), tc.nodes, dot)
			}
			for _, id := range tc.compartments {
				if _, ok := cells[id]; !ok {
					t.Fatalf("the compartment %s is not pinned:\n%s", id, dot)
				}
			}
			if len(cells) != len(tc.compartments) {
				t.Fatalf("%d compartments are drawn, want %v:\n%s", len(cells), tc.compartments, dot)
			}
			for id, cell := range cells {
				if !holds(drawing.frame, cell) {
					t.Errorf("the frame %v does not hold the compartment %s, %v", drawing.frame, id, cell)
				}
				for node, box := range nodes {
					if cell.overlap(box) > 0 {
						t.Errorf("the compartment %s, %v, is drawn over the node %s, %v", id, cell, node, box)
					}
				}
				for other, box := range cells {
					if other != id && cell.overlap(box) > 0 {
						t.Errorf("the compartments %s, %v, and %s, %v, overlap", id, cell, other, box)
					}
				}
			}
			for _, line := range strings.Split(dot, "\n") {
				pinned := framePinned.FindStringSubmatch(line)
				if pinned == nil {
					continue
				}
				cell, drawn := cells[pinned[1]]
				rows := float64(strings.Count(line, "<br/>") + 1)
				if _, height := cell.size(); drawn && height < rows*dotKeywordPointSize*dotLineEm {
					t.Errorf("the compartment %s is %v high, too low for its %v lines", pinned[1], height, rows)
				}
			}
			for node, box := range nodes {
				if !holds(drawing.frame, box) {
					t.Errorf("the frame %v does not hold the node %s, %v", drawing.frame, node, box)
				}
			}
			if width, _ := drawing.frame.size(); width < dotTextWidth(rendering.Frame.NameLine(), dotKeywordPointSize, false) {
				t.Errorf("the frame is %v wide, narrower than its header %q", width, rendering.Frame.NameLine())
			}
			low, high := drawing.pins[dotFrameCorner+"0"], drawing.pins[dotFrameCorner+"1"]
			if pinned := (nodeBox{low: Point{X: low.X, Y: high.Y}, high: Point{X: high.X, Y: low.Y}}); pinned != drawing.frame {
				t.Errorf("the frame is pinned at %v, not at its bb %v:\n%s", pinned, drawing.frame, dot)
			}
			if tc.onCanvas {
				if canvas := (nodeBox{high: Point{X: rendering.Canvas.Width, Y: rendering.Canvas.Height}}); drawing.frame != canvas {
					t.Errorf("the frame is %v, not the canvas %v, though nothing is drawn at its corners", drawing.frame, canvas)
				}
			}
		})
	}
}

func TestDOTOrthoFrameCompartmentClearsPortLabel(t *testing.T) {
	rendering := &Rendering{
		Kind:   KindInterconnection,
		Canvas: &Canvas{Width: 400, Height: 300, HasSize: true},
		Frame:  &Frame{Name: "V", Exposes: []string{"expose Station::sensor"}},
		Roots: []*Node{{
			ID: "sensor", Name: "sensor", Kind: "part",
			Geometry: &Geometry{X: 325, Y: 44, Width: 65, Height: 40, HasSize: true},
			Ports:    []Port{{ID: "sensor.0", Name: "reading", Direction: PortIn, Exposed: true}},
		}},
	}
	dot, err := rendering.DOTWith(orthoOptions)
	if err != nil {
		t.Fatal(err)
	}
	drawing := readDOTFrame(t, dot)
	at, found := drawing.pins["sensor.0:label"]
	cell, drawn := drawing.boxes["frame_tr"]
	if !found || !drawn {
		t.Fatalf("missing pinned port label or compartment:\n%s", dot)
	}
	width, height := dotTextExtent([]string{"reading"}, dotPinPts)
	if cell.overlap(labelBox(at, width, height)) > 0 {
		t.Errorf("compartment %v covers the port label centred at %v", cell, at)
	}
}
