package view

import (
	"context"
	"encoding/json"
	"math"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

type laneParityObject struct {
	dotOrthoHeadingObject
	BB    string
	Style string
	ID    int `json:"_gvid"`
	Nodes []int
}

type laneParityGraph struct {
	Objects []laneParityObject
	Edges   []struct {
		Tail, Head int
		Pos        string
	}
}

func TestDOTSwimlaneSnapshotRetainsHeaderPins(t *testing.T) {
	t.Setenv(layout.EnvVar, installedDot(t))
	drawing := render(t, "interconnection-constraints.sysml", "ParametricViews::mixedView")
	drawing.Roots = append(drawing.Roots, &Node{ID: "lane", Kind: swimlaneKind, Name: "Performer"})
	options := Options{Style: StylePilot, Lines: LinesOrtho, Direction: DirectionLeftRight}
	pilot, err := drawing.DOTWith(options)
	if err != nil {
		t.Fatal(err)
	}
	headerEdge := regexp.MustCompile(`(?m)^  "header-pin:[^"]+" -> "[^"]+"`)
	pins := headerEdge.FindAllString(pilot, -1)
	if len(pins) == 0 {
		t.Fatal("Pilot has no header-pin routes")
	}
	options.Style = StyleBlueprint
	modern, err := drawing.DOTWith(options)
	if err != nil {
		t.Fatal(err)
	}
	if got := headerEdge.FindAllString(modern, -1); !slices.Equal(got, pins) {
		t.Fatalf("Blueprint header-pin edges = %v, want %v", got, pins)
	}
}

func TestDOTSwimlaneExportDrawsClustersWithoutFlags(t *testing.T) {
	dot := installedDot(t)
	for _, name := range []string{"SwimLanes::actionView", "SwimLanes::performedView"} {
		drawing := render(t, "action-swimlanes.sysml", name)
		for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
			for _, lines := range []Lines{LinesOrtho, LinesSplines} {
				t.Run(name+"/"+string(style)+"/"+string(lines), func(t *testing.T) {
					source, err := drawing.DOTWith(Options{Style: style, Lines: lines})
					if err != nil {
						t.Fatal(err)
					}
					if engine, flags := DOTLayout(source); engine != "nop2" || len(flags) != 0 {
						t.Errorf("layout = %s %v, want nop2 with no flags", engine, flags)
					}
					ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
					defer cancel()
					cmd := exec.CommandContext(ctx, dot, "-Tsvg")
					cmd.Stdin = strings.NewReader(source)
					out, err := cmd.Output()
					if err != nil {
						t.Fatal(err)
					}
					if count := strings.Count(string(out), `class="cluster"`); count != 4 {
						t.Errorf("plain dot drew %d clusters, want 4", count)
					}
					for id, node := range drawing.nodeTree().nodes {
						if node.Kind == swimlaneKind && !strings.Contains(string(out), "<title>"+dotClusterName(id)+"</title>") {
							t.Errorf("plain dot did not draw %s", node.Name)
						}
					}
				})
			}
		}
	}
}

func TestDOTSwimlaneStylesPreservePilotLayout(t *testing.T) {
	dot := installedDot(t)
	t.Setenv(layout.EnvVar, dot)
	for _, fixture := range []struct {
		file, pkg string
		views     []string
	}{
		{"action-swimlanes.sysml", "SwimLanes", []string{"performedView", "actionView"}},
		{"action-swimlanes.sysml", "LaneShapes", []string{"assembleView"}},
		{"action-forms.sysml", "ActionFormViews", []string{"monitorView"}},
		{"action-swimlanes-placed.sysml", "PlacedLanes", []string{"placedView", "performedView"}},
		{"action-swimlane-layout.sysml", "PlacedLane", []string{"laneView", "heldView", "nestedView", "subflowView", "subflowLaneView", "laneSubflowView", "sharedView", "pinnedView", "pinnedFirstFoldedView", "pinnedSecondFoldedView", "foldedFlowView", "foldedLaneView"}},
		{"action-swimlane-layout-alone.sysml", "LaneAlone", []string{"cornerView", "sizedView"}},
		{"action-swimlane-layout-stacked.sysml", "LaneStacked", []string{"stackedView", "closeView", "oneFlowView"}},
		{"action-swimlane-headings.sysml", "LaneGrowthReview", []string{"growthView"}},
		{"action-swimlane-headings.sysml", "SpacedLanes", []string{"sizedView"}},
		{"action-swimlane-heading-clearance.sysml", "OrthogonalReview", []string{"laneView"}},
		{"action-swimlane-heading-clearance.sysml", "TightReview", []string{"lowView"}},
	} {
		for _, name := range fixture.views {
			view := fixture.pkg + "::" + name
			t.Run(view, func(t *testing.T) {
				drawing := render(t, fixture.file, view)
				for _, lines := range LinesChoices() {
					for _, direction := range []Direction{DirectionTopBottom, DirectionBottomTop, DirectionLeftRight, DirectionRightLeft} {
						t.Run(string(lines)+"/"+string(direction), func(t *testing.T) {
							opts := Options{Style: StylePilot, Lines: lines, Direction: direction}
							pilot := renderLaneParity(t, dot, drawing, opts)
							checkLaneFrames(t, drawing, pilot)
							for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial, StyleCameo} {
								t.Run(string(style), func(t *testing.T) {
									opts.Style = style
									styled := renderLaneParity(t, dot, drawing, opts)
									checkLaneFrames(t, drawing, styled)
									if style != StyleCameo && lines != LinesPolyline {
										checkLaneParity(t, drawing, pilot, styled)
									}
								})
							}
						})
					}
				}
			})
		}
	}
}

func TestPilotDOTActionFrameKeepsLaneBelowHeading(t *testing.T) {
	dot := installedDot(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "action-swimlane-frame-heading.sysml", "LaneHeading::laneView")
	graph := renderLaneParity(t, dot, drawing, Options{Style: StylePilot, Lines: LinesOrtho, Direction: DirectionLeftRight})
	checkLaneFrames(t, drawing, graph)
	byName := map[string]laneParityObject{}
	for _, object := range graph.Objects {
		byName[object.Name] = object
	}
	frame := byName[dotClusterName(findNode(t, drawing.Roots, "LaneHeading::cycle").ID)]
	lane := byName[dotClusterName(laneOf(t, drawing, "finish").ID)]
	frameLabel, laneLabel := frame.labelBounds(t), lane.labelBounds(t)
	if frameLabel.low.Y < laneLabel.high.Y {
		t.Errorf("action heading %v overlaps the lane heading's vertical band %v", frameLabel, laneLabel)
	}
}

func TestDOTActionFrameClearsLaneInsideHeadingStrip(t *testing.T) {
	dot := installedDot(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "action-swimlane-frame-heading.sysml", "LaneHeading::laneView")
	frame := findNode(t, drawing.Roots, "LaneHeading::cycle")
	lane := laneOf(t, drawing, "finish")
	for _, direction := range []Direction{DirectionTopBottom, DirectionBottomTop, DirectionLeftRight, DirectionRightLeft} {
		for _, style := range []DrawingStyle{StylePilot, StyleCameo, StyleBlueprint, StyleEditorial} {
			t.Run(string(direction)+"/"+string(style), func(t *testing.T) {
				opts := Options{Style: style, Lines: LinesOrtho, Direction: direction}
				a, _ := drawing.orthoLayout(t.Context(), opts, direction, nil)
				at, ok := a.aroundLanes(frame)
				if !ok {
					t.Fatal("the frame has no lane-defined corner")
				}
				// Pin the layered lane's corner just inside the frame's heading strip.
				laneAt, ok := a.positions[lane.ID]
				if !ok || a.headroom(frame) <= 1 {
					t.Fatal("the layout has no layered lane or no frame heading")
				}
				laneAt.X, laneAt.Y = at.X, at.Y+1
				a.positions[lane.ID] = laneAt
				a = *a.probe()
				a.layout(drawing)
				frameBox, laneBox := a.boxes[frame.ID], a.boxes[lane.ID]
				if laneBox.Y < frameBox.Y+a.headroom(frame)+drawioNestedGap {
					t.Errorf("lane starts at %g inside action heading clearance ending at %g",
						laneBox.Y, frameBox.Y+a.headroom(frame)+drawioNestedGap)
				}
				graph := renderLaneParity(t, dot, a.positionedRendering(drawing, drawing.Edges), opts)
				checkLaneFrames(t, drawing, graph)
				objects := map[string]laneParityObject{}
				for _, object := range graph.Objects {
					objects[object.Name] = object
				}
				frameObject, laneObject := objects[dotClusterName(frame.ID)], objects[dotClusterName(lane.ID)]
				if style == StyleCameo && frameObject.LP == "" {
					// Cameo puts the root action's title in the diagram banner.
					frameObject = objects[dotFrameCluster]
				}
				frameLabel, laneLabel := frameObject.labelBounds(t), laneObject.labelBounds(t)
				if frameLabel.low.Y < laneLabel.high.Y {
					t.Errorf("action heading %v overlaps lane heading's vertical band %v", frameLabel, laneLabel)
				}
			})
		}
	}
}

func TestDOTActionFrameGrowthDoesNotOverlapNeighbour(t *testing.T) {
	dot := installedDot(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "action-swimlane-frame-neighbours.sysml", "LaneFrameNeighbours::flowView")
	graph := renderLaneParity(t, dot, drawing, Options{Style: StylePilot, Lines: LinesOrtho, Direction: DirectionTopBottom})
	first := dotClusterName(findNode(t, drawing.Roots, "LaneFrameNeighbours::flowA").ID)
	second := dotClusterName(findNode(t, drawing.Roots, "LaneFrameNeighbours::flowB").ID)
	boxes := map[string]nodeBox{}
	for _, object := range graph.Objects {
		if object.Name == first || object.Name == second {
			boxes[object.Name] = graphvizBox(t, strings.Split(object.BB, ","))
		}
	}
	if len(boxes) != 2 {
		t.Fatal("missing flow frames")
	}
	if area := boxes[first].overlap(boxes[second]); area > 0 {
		t.Errorf("action frames overlap by %g square points", area)
	}
}

func TestDOTActionFrameEnclosesAutomaticLaneBesideNeighbour(t *testing.T) {
	dot := installedDot(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "action-swimlane-frame-neighbours.sysml", "LaneFrameNeighbours::flowView")
	first := dotClusterName(findNode(t, drawing.Roots, "LaneFrameNeighbours::flowA").ID)
	second := dotClusterName(findNode(t, drawing.Roots, "LaneFrameNeighbours::flowB").ID)
	authored := dotClusterName(laneOf(t, drawing, "startB").ID)
	automatic := dotClusterName(laneOf(t, drawing, "finish").ID)
	for _, direction := range []Direction{DirectionTopBottom, DirectionBottomTop, DirectionLeftRight, DirectionRightLeft} {
		for _, style := range []DrawingStyle{StylePilot, StyleCameo, StyleBlueprint, StyleEditorial} {
			t.Run(string(direction)+"/"+string(style), func(t *testing.T) {
				graph := renderLaneParity(t, dot, drawing, Options{Style: style, Lines: LinesOrtho, Direction: direction})
				boxes := map[string]nodeBox{}
				for _, object := range graph.Objects {
					if object.BB != "" {
						boxes[object.Name] = graphvizBox(t, strings.Split(object.BB, ","))
					}
				}
				for _, id := range []string{first, second, authored, automatic} {
					if _, ok := boxes[id]; !ok {
						t.Fatalf("missing cluster %s", id)
					}
				}
				if !boxes[second].encloses(boxes[automatic]) {
					t.Errorf("automatic lane %v protrudes from flowB %v", boxes[automatic], boxes[second])
				}
				if boxes[first].overlap(boxes[second]) > 0 || boxes[first].overlap(boxes[automatic]) > 0 || boxes[authored].overlap(boxes[automatic]) > 0 {
					t.Error("action frames overlap, or the automatic lane overlaps flowA or its sibling lane")
				}
			})
		}
	}
}

func TestDOTActionFrameGrowthDoesNotOverlapFetch(t *testing.T) {
	dot := installedDot(t)
	t.Setenv(layout.EnvVar, dot)
	for _, fixture := range []struct{ file, view string }{
		{"action-swimlanes.sysml", "LaneShapes::assembleView"},
		{"action-swimlane-layout.sysml", "PlacedLane::nestedView"},
	} {
		drawing := render(t, fixture.file, fixture.view)
		build := dotClusterName(findNode(t, drawing.Roots, "build").ID)
		fetch := findNode(t, drawing.Roots, "fetch").ID
		for _, style := range []DrawingStyle{StylePilot, StyleCameo, StyleBlueprint, StyleEditorial} {
			t.Run(fixture.view+"/"+string(style), func(t *testing.T) {
				graph := renderLaneParity(t, dot, drawing, Options{Style: style, Lines: LinesOrtho, Direction: DirectionTopBottom})
				var frame, leaf *nodeBox
				for _, obj := range graph.Objects {
					switch obj.Name {
					case build:
						box := graphvizBox(t, strings.Split(obj.BB, ","))
						frame = &box
					case fetch:
						box := obj.bounds(t)
						leaf = &box
					}
				}
				if frame == nil || leaf == nil {
					t.Fatal("missing build frame or fetch action")
				}
				if area := frame.overlap(*leaf); area > 0 {
					t.Errorf("build overlaps fetch by %.2f square points", area)
				}
			})
		}
	}
}

func checkLaneFrames(t *testing.T, drawing *Rendering, graph laneParityGraph) {
	t.Helper()
	boxes := map[string]nodeBox{}
	for _, object := range graph.Objects {
		if object.BB != "" {
			boxes[object.Name] = graphvizBox(t, strings.Split(object.BB, ","))
		}
	}
	tree := drawing.nodeTree()
	for id, node := range tree.nodes {
		if node.Kind != swimlaneKind {
			continue
		}
		if parent := tree.nodes[tree.parents[id]]; parent != nil && parent.Geometry != nil && parent.Geometry.HasSize {
			continue
		}
		lane, visible := boxes[dotClusterName(id)]
		frame, framed := boxes[dotClusterName(tree.parents[id])]
		if visible && framed && !frame.encloses(lane) {
			parent := tree.nodes[tree.parents[id]]
			t.Errorf("lane %q bounds %v extend beyond its action frame %q %v (placed=%t)", node.Name, lane, parent.Name, frame, parent.Geometry.placed())
		}
	}
}

func renderLaneParity(t *testing.T, dot string, drawing *Rendering, opts Options) laneParityGraph {
	t.Helper()
	source, err := drawing.DOTWith(opts)
	if err != nil {
		t.Fatal(err)
	}
	engine, flags := DOTLayout(source)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, dot, append([]string{"-K" + engine, "-Tjson"}, flags...)...)
	cmd.Stdin = strings.NewReader(source)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var graph laneParityGraph
	if err := json.Unmarshal(out, &graph); err != nil {
		t.Fatal(err)
	}
	return graph
}

func checkLaneParity(t *testing.T, drawing *Rendering, pilot, modern laneParityGraph) {
	t.Helper()
	index := func(graph laneParityGraph) (map[string]laneParityObject, map[int]string) {
		byName, byID := map[string]laneParityObject{}, map[int]string{}
		for _, o := range graph.Objects {
			byName[o.Name], byID[o.ID] = o, o.Name
		}
		return byName, byID
	}
	legacy, legacyIDs := index(pilot)
	styled, styledIDs := index(modern)
	offset := func(box nodeBox, origin Point) nodeBox {
		box.low.X, box.high.X = box.low.X-origin.X, box.high.X-origin.X
		box.low.Y, box.high.Y = box.low.Y-origin.Y, box.high.Y-origin.Y
		return box
	}
	bounds := func(o laneParityObject) nodeBox {
		if o.BB != "" {
			return graphvizBox(t, strings.Split(o.BB, ","))
		}
		return o.bounds(t)
	}
	members := func(o laneParityObject, names map[int]string) []string {
		out := make([]string, 0, len(o.Nodes))
		for _, id := range o.Nodes {
			out = append(out, names[id])
		}
		slices.Sort(out)
		return out
	}
	origin := func(objects map[string]laneParityObject) Point {
		if o, ok := objects[dotFrameCluster]; ok {
			return bounds(o).low
		}
		for _, node := range drawing.Roots {
			if o, ok := objects[dotClusterName(node.ID)]; ok {
				return bounds(o).low
			}
			if o, ok := objects[node.ID]; ok {
				return bounds(o).low
			}
		}
		return Point{}
	}
	aOrigin, bOrigin := origin(legacy), origin(styled)
	for name, a := range legacy {
		b, ok := styled[name]
		if !ok {
			t.Errorf("missing Pilot object %s", name)
			continue
		}
		if !slices.Equal(members(a, legacyIDs), members(b, styledIDs)) {
			t.Errorf("%s cluster membership differs from Pilot", name)
		}
		if (a.Pos == "" && a.BB == "") || (b.Pos == "" && b.BB == "") {
			continue
		}
		x, y := offset(bounds(a), aOrigin), offset(bounds(b), bOrigin)
		if math.Abs(x.low.X-y.low.X) > 0.11 || math.Abs(x.low.Y-y.low.Y) > 0.11 ||
			math.Abs(x.high.X-y.high.X) > 0.11 || math.Abs(x.high.Y-y.high.Y) > 0.11 {
			t.Errorf("%s bounds differ from Pilot: %v–%v, want %v–%v", name, y.low, y.high, x.low, x.high)
		}
	}
	for id, node := range drawing.nodeTree().nodes {
		if node.Kind != swimlaneKind {
			continue
		}
		name := dotClusterName(id)
		a, b := legacy[name], styled[name]
		detail := func(o laneParityObject) bool { return strings.Contains(strings.Join(o.text(), " "), "perform actions") }
		if detail(a) != detail(b) {
			t.Errorf("%s detail visibility differs from Pilot: %q vs %q", node.Name, b.text(), a.text())
		}
		if a.LP == "" || b.LP == "" {
			continue
		}
		aHead, bHead := a.labelBounds(t), b.labelBounds(t)
		for _, o := range legacy {
			if o.BB != "" || o.Pos == "" || o.Style == "invis" {
				continue
			}
			if m, ok := styled[o.Name]; ok && m.Pos != "" && bHead.overlap(bounds(m)) > 0.25 && aHead.overlap(bounds(o)) <= 0.25 {
				t.Errorf("%s heading %q %v newly overlaps %s %q %v (Pilot heading %v)", node.Name, b.text(), bHead, o.Name, m.text(), bounds(m), aHead)
			}
		}
		type edgeKey struct {
			from, to string
			index    int
		}
		seen := map[edgeKey]bool{}
		indices := map[[2]string]int{}
		for _, e := range pilot.Edges {
			key := [2]string{legacyIDs[e.Tail], legacyIDs[e.Head]}
			seen[edgeKey{key[0], key[1], indices[key]}] = laneHeadingMeetsRoute(aHead, e.Pos)
			indices[key]++
		}
		clear(indices)
		for _, e := range modern.Edges {
			key := [2]string{styledIDs[e.Tail], styledIDs[e.Head]}
			if !seen[edgeKey{key[0], key[1], indices[key]}] && laneHeadingMeetsRoute(bHead, e.Pos) {
				t.Errorf("%s heading %v newly intersects route %v (%s); Pilot heading %v", node.Name, bHead, key, e.Pos, aHead)
			}
			indices[key]++
		}
	}
}

func laneHeadingMeetsRoute(box nodeBox, pos string) bool {
	box.low.X += .5
	box.low.Y += .5
	box.high.X -= .5
	box.high.Y -= .5
	for _, spline := range strings.Split(pos, ";") {
		var points []Point
		var start, end []Point
		for _, field := range strings.Fields(spline) {
			parts := strings.Split(field, ",")
			if len(parts) < 2 {
				continue
			}
			x, ex := strconv.ParseFloat(parts[len(parts)-2], 64)
			y, ey := strconv.ParseFloat(parts[len(parts)-1], 64)
			if ex != nil || ey != nil {
				continue
			}
			p := Point{X: x, Y: y}
			switch parts[0] {
			case "s":
				start = append(start, p)
			case "e":
				end = append(end, p)
			default:
				points = append(points, p)
			}
		}
		if len(points) == 0 {
			continue
		}
		if len(start) > 0 && box.crossing(start[0], points[0]) > 0 ||
			len(end) > 0 && box.crossing(points[len(points)-1], end[0]) > 0 {
			return true
		}
		for i := 0; i+3 < len(points); i += 3 {
			if laneHeadingMeetsCubic(box, points[i], points[i+1], points[i+2], points[i+3]) {
				return true
			}
		}
	}
	return false
}

func laneHeadingMeetsCubic(box nodeBox, a, b, c, d Point) bool {
	lo := Point{X: min(a.X, b.X, c.X, d.X), Y: min(a.Y, b.Y, c.Y, d.Y)}
	hi := Point{X: max(a.X, b.X, c.X, d.X), Y: max(a.Y, b.Y, c.Y, d.Y)}
	if hi.X <= box.low.X || lo.X >= box.high.X || hi.Y <= box.low.Y || lo.Y >= box.high.Y {
		return false
	}
	if box.holds(a) || box.holds(d) {
		return true
	}
	if hi.X-lo.X <= .125 && hi.Y-lo.Y <= .125 {
		return box.crossing(a, d) > 0
	}
	half := func(p, q Point) Point { return Point{X: (p.X + q.X) / 2, Y: (p.Y + q.Y) / 2} }
	ab, bc, cd := half(a, b), half(b, c), half(c, d)
	left, right := half(ab, bc), half(bc, cd)
	mid := half(left, right)
	return laneHeadingMeetsCubic(box, a, ab, left, mid) || laneHeadingMeetsCubic(box, mid, right, cd, d)
}
