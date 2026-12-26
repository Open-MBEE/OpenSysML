package view

import (
	"bytes"
	"encoding/json"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/testgate"
)

// The orthogonal DOT form's goldens: every drawing a port ends an edge in,
// the issue's nested parts, a ported toaster and the pinned actions of a flow.
var orthoFixtures = []struct {
	name, file, view string
	pins             bool // an edge ends at a pin
}{
	{"ortho-site", "ortho-site.sysml", "Ctx::v", true},
	{"interconnection-ports", "interconnection-ports.sysml", "ToasterViews::toasterView", true},
	{"action", "action.sysml", "FlowViews::driveView", true},
	// Declared ports, pins of parts nested in a part, under a Layout that folds engine without placing it.
	{"layout-collapsed-links", "layout-collapsed.sysml", "FoldedViews::foldOnlyLinks", true},
}

// orthoOptions ask for the orthogonal routing with every edge label shown.
var orthoOptions = Options{Style: StylePilot, Lines: LinesOrtho, Show: Shown{ElementEdgeLabels: true}}

// pinnedGraphviz is the Graphviz version the layered goldens are recorded with.
const pinnedGraphviz = "16.1.0"

func TestModernDOTOrthoContainsWideTitles(t *testing.T) {
	dot := graphvizPath(t)
	t.Setenv(layout.EnvVar, dot)
	titles := []string{strings.Repeat("WM", 30), strings.Repeat("MW", 30)}
	drawing := renderSource(t, "Wide::flow", `package Wide {
		private import StandardViewDefinitions::*;
		action run {
			action `+titles[0]+`;
			action `+titles[1]+`;
			first `+titles[0]+` then `+titles[1]+`;
		}
		view flow : ActionFlowView { expose run; }
	}`)
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			checkDOTOrthoWideTitles(t, dot, drawing, style, titles)
		})
	}
}

func checkDOTOrthoWideTitles(t *testing.T, dot string, drawing *Rendering, style DrawingStyle, titles []string) {
	t.Helper()
	source, err := drawing.DOTWith(Options{Style: style, Lines: LinesOrtho, Direction: DirectionLeftRight})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(dot, "-Kneato", "-n2", "-Tjson")
	cmd.Stdin = strings.NewReader(source)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("dot: %v: %s", err, &stderr)
	}
	if strings.Contains(stderr.String(), "size too small for label") {
		t.Error(stderr.String())
	}
	var graph struct {
		Objects []struct {
			Name, Width string
			Label       []struct {
				Text  string
				Width float64
				Align string
				Pt    [2]float64
			} `json:"_ldraw_"`
		}
	}
	if err := json.Unmarshal(out, &graph); err != nil {
		t.Fatal(err)
	}
	spans := map[string][2]float64{}
	for _, node := range graph.Objects {
		for _, op := range node.Label {
			for _, title := range titles {
				if op.Text != title {
					continue
				}
				width, err := strconv.ParseFloat(node.Width, 64)
				if err != nil {
					t.Fatal(err)
				}
				if op.Width > width*72+1 {
					t.Errorf("title is %.1f pt wide, outside its %.1f pt node", op.Width, width*72)
				}
				left := op.Pt[0]
				switch op.Align {
				case "c":
					left -= op.Width / 2
				case "r":
					left -= op.Width
				}
				spans[title] = [2]float64{left, left + op.Width}
			}
		}
	}
	if len(spans) != len(titles) {
		t.Fatal("Graphviz did not draw both complete titles")
	}
	if overlap := spans[titles[0]][1] - spans[titles[1]][0]; overlap > 0 {
		t.Errorf("titles overlap by %.1f pt", overlap)
	}
}

func TestModernDOTOrthoFitsStatedSwimlaneTitle(t *testing.T) {
	dot := graphvizPath(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "action-swimlane-layout-alone.sysml", "LaneAlone::sizedView")
	lane := laneOf(t, drawing, "load")
	lane.Name = strings.TrimSpace(strings.Repeat("MMMMMMMM WWWWWWWW ", 6))
	lane.Member = ""
	lane.Geometry.Width = 100
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			source, err := drawing.DOTWith(Options{Style: style, Lines: LinesOrtho, Direction: DirectionLeftRight})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(source, "// layout: nop2\n") {
				t.Fatal("view was not automatically arranged")
			}
			cmd := exec.Command(dot, "-Tjson")
			cmd.Stdin = strings.NewReader(source)
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			var graph struct {
				Objects []struct {
					Name  string
					Width string `json:"lwidth"`
					BB    string
					Label []struct{ Text string } `json:"_ldraw_"`
				}
			}
			if err := json.Unmarshal(out, &graph); err != nil {
				t.Fatal(err)
			}
			for _, cluster := range graph.Objects {
				if cluster.Name != dotClusterName(lane.ID) {
					continue
				}
				width, err := strconv.ParseFloat(cluster.Width, 64)
				if err != nil {
					t.Fatal(err)
				}
				box := graphvizBox(t, strings.Split(cluster.BB, ","))
				if actual, _ := box.size(); actual != lane.Geometry.Width {
					t.Errorf("lane width = %g pt, want %g", actual, lane.Geometry.Width)
				}
				if width*72 > lane.Geometry.Width+1 {
					t.Errorf("title is %.1f pt wide, outside its %.1f pt lane", width*72, lane.Geometry.Width)
				}
				if !slices.ContainsFunc(cluster.Label, func(op struct{ Text string }) bool { return op.Text == "«performer»" }) {
					t.Errorf("no performer keyword in %+v", cluster.Label)
				}
				return
			}
			t.Fatal("Graphviz did not draw the swimlane")
		})
	}
}

func TestModernDOTOrthoKeepsDistinctSwimlaneNames(t *testing.T) {
	dot := graphvizPath(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "action-swimlane-headings.sysml", "SpacedLanes::sizedView")
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			objects := dotOrthoHeadingObjects(t, dot, drawing, style)
			for action, title := range map[string]string{"load": "line.'assembly arm'", "weld": "line.'assembly  arm'"} {
				lane := laneOf(t, drawing, action)
				if text := objects[dotClusterName(lane.ID)].text(); !slices.Contains(text, title) {
					t.Errorf("lane for %s has %q, want title %q", action, text, title)
				}
			}
		})
	}
}

func TestModernDOTOrthoMatchesPilotCompactSwimlane(t *testing.T) {
	dot := graphvizPath(t)
	t.Setenv(layout.EnvVar, dot)
	drawing := render(t, "action-swimlane-headings.sysml", "LaneGrowthReview::growthView")
	robot, bench := laneOf(t, drawing, "load"), laneOf(t, drawing, "inspect")
	inspect := findNode(t, drawing.Roots, "inspect")
	for _, style := range []DrawingStyle{StylePilot, StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			objects := dotOrthoHeadingObjects(t, dot, drawing, style)
			small, large := objects[dotClusterName(robot.ID)], objects[dotClusterName(bench.ID)]
			if title := strings.Join(small.text(), ""); title != "«performer»robot" {
				t.Errorf("compact lane heading = %q, want keyword and title without details", title)
			}
			if style != StylePilot && !slices.Equal(small.text(), []string{"«performer»", "robot"}) {
				t.Errorf("compact lane keyword and title did not fit in two lines: %q", small.text())
			}
			if text := large.text(); !slices.Contains(text, "perform actions") {
				t.Errorf("roomy lane lost its details: %q", text)
			}
			if small.labelBounds(t).overlap(objects[inspect.ID].bounds(t)) > 0 {
				t.Error("compact heading overlaps inspect")
			}
			if style != StylePilot && large.labelBounds(t).overlap(objects[inspect.ID].bounds(t)) > 0 {
				t.Error("roomy heading overlaps inspect")
			}
		})
	}
}

type dotOrthoHeadingObject struct {
	Name, Pos, Width, Height string
	LP                       string `json:"lp"`
	LWidth                   string `json:"lwidth"`
	LHeight                  string `json:"lheight"`
	Label                    []struct {
		Text, Op, Align string
		Size, Width     float64
		Pt              [2]float64
	} `json:"_ldraw_"`
}

func (o dotOrthoHeadingObject) text() []string {
	var lines []string
	for _, op := range o.Label {
		if op.Text != "" {
			lines = append(lines, op.Text)
		}
	}
	return lines
}

func (o dotOrthoHeadingObject) bounds(t *testing.T) nodeBox {
	t.Helper()
	return dotOrthoHeadingBox(t, o.Pos, o.Width, o.Height)
}

func (o dotOrthoHeadingObject) labelBounds(t *testing.T) nodeBox {
	t.Helper()
	return dotOrthoHeadingBox(t, o.LP, o.LWidth, o.LHeight)
}

func dotOrthoHeadingBox(t *testing.T, pos, width, height string) nodeBox {
	t.Helper()
	parse := func(s string) float64 {
		value, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	x, y, _ := strings.Cut(pos, ",")
	cx, cy, dx, dy := parse(x), parse(y), 36*parse(width), 36*parse(height)
	return nodeBox{low: Point{X: cx - dx, Y: cy - dy}, high: Point{X: cx + dx, Y: cy + dy}}
}

func dotOrthoHeadingObjects(t *testing.T, dot string, drawing *Rendering, style DrawingStyle) map[string]dotOrthoHeadingObject {
	t.Helper()
	source, err := drawing.DOTWith(Options{Style: style, Lines: LinesOrtho, Direction: DirectionLeftRight})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(dot, "-Kneato", "-n2", "-Tjson")
	cmd.Stdin = strings.NewReader(source)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var graph struct{ Objects []dotOrthoHeadingObject }
	if err := json.Unmarshal(out, &graph); err != nil {
		t.Fatal(err)
	}
	objects := make(map[string]dotOrthoHeadingObject, len(graph.Objects))
	for _, object := range graph.Objects {
		objects[object.Name] = object
	}
	return objects
}

func TestModernDOTOrthoLanderPortsWithInstalledDot(t *testing.T) {
	dot, err := locateHostDot(t)
	if err != nil {
		t.Skip(err)
	}
	t.Setenv(layout.EnvVar, dot)
	content, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "views-demo.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	r, idx := loadSources(t, []string{"views-demo.sysml"}, [][]byte{content})
	drawing, err := r.Render(lookup(t, idx, "LanderViews::interfaces"))
	if err != nil {
		t.Fatal(err)
	}
	for _, style := range []DrawingStyle{StyleBlueprint, StyleEditorial} {
		t.Run(string(style), func(t *testing.T) {
			got, err := drawing.DOTWith(Options{Style: style, Lines: LinesOrtho, Ports: PortsFull, Show: Shown{ElementTypings: true}})
			if err != nil {
				t.Fatal(err)
			}
			checkOrthoDOT(t, string(style), got, true)
			drawWithGraphviz(t, dot, string(style), "-n2", got)
		})
	}
}

func TestModernDOTOrthoPreservesPilotModelText(t *testing.T) {
	find := regexp.MustCompile(`<[^<>]+>`)
	for _, fixture := range []struct {
		file, view string
		text       []string
	}{
		{"action.sysml", "FlowViews::driveView", []string{"speed := speed + 1"}},
		{"general.sysml", "GeneralViews::requirementView", []string{"id R1,", "id R3", "The vehicle shall stop within the stated distance."}},
		{"state.sysml", "MachineViews::vehicleStates", []string{"initial"}},
	} {
		t.Run(fixture.view, func(t *testing.T) {
			drawing := render(t, fixture.file, fixture.view)
			for _, options := range []Options{
				{Style: StylePilot, Palette: PaletteNone},
				{Style: StyleBlueprint},
				{Style: StyleEditorial},
				{Style: StyleBlueprint, Palette: PaletteNone},
				{Style: StyleEditorial, Palette: PaletteNone},
			} {
				options.Lines = LinesOrtho
				got, err := drawing.DOTWith(options)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(got, "// layout: neato -n2\n") {
					t.Fatalf("%s/%s: view was not automatically arranged", options.Style, options.Palette)
				}
				text := html.UnescapeString(find.ReplaceAllString(strings.ReplaceAll(got, "<br/>", " "), ""))
				for _, want := range fixture.text {
					if !strings.Contains(text, want) {
						t.Errorf("%s/%s: missing model text %q", options.Style, options.Palette, want)
					}
				}
			}
		})
	}
}

func TestDOTOrthoVehicleStatesRemovesPixelJog(t *testing.T) {
	t.Setenv(layout.EnvVar, installedDot(t))
	got, err := render(t, "state.sysml", "MachineViews::vehicleStates").DOTWith(orthoOptions)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(got, "\n") {
		if !strings.Contains(line, `"n4" -> "n3"`) {
			continue
		}
		pos := orthoPosAttr.FindStringSubmatch(line)
		if pos == nil {
			t.Fatalf("return transition has no routed points: %s", line)
		}
		points, start, end := dotPosPoints(t, pos[1])
		if len(points) != 4 || start.X != end.X {
			t.Fatalf("return transition has a jog: %s", line)
		}
		return
	}
	t.Fatal("missing return transition")
}

func TestDOTArrowBaseKeepsFractionalLane(t *testing.T) {
	for _, tc := range []struct {
		from, tip, want Point
	}{
		{Point{3.25, 0}, Point{3.25, 50}, Point{3.25, 40}},
		{Point{0, 3.25}, Point{50, 3.25}, Point{40, 3.25}},
		{Point{0, 3.25}, Point{0.25, 3.25}, Point{0.125, 3.25}},
	} {
		if got := dotArrowBase([]Point{tc.from, tc.tip}); got != tc.want {
			t.Errorf("arrow on %v -> %v starts at %v, want %v", tc.from, tc.tip, got, tc.want)
		}
	}
}

func TestDOTOrthoToasterRoutesPortInTightSpace(t *testing.T) {
	t.Setenv(layout.EnvVar, installedDot(t))
	rendering := render(t, "interconnection-ports.sysml", "ToasterViews::toasterView")
	for _, direction := range []Direction{DirectionLeftRight, DirectionRightLeft} {
		t.Run(string(direction), func(t *testing.T) {
			options := orthoOptions
			options.Direction = direction
			got, err := rendering.DOTWith(options)
			if err != nil {
				t.Fatal(err)
			}
			line := regexp.MustCompile(`(?m)^\s*"n2\.0" -> "n4" \[.*\];$`).FindString(got)
			if pos := orthoPosAttr.FindStringSubmatch(line); pos == nil {
				t.Fatalf("durationOut has no explicit route: %q", line)
			}
			checkOrthoDOT(t, "ToasterViews::toasterView", got, true)
		})
	}
}

// Without a Graphviz dot the orthogonal form lays the drawing out on the
// grid, deterministically, and says so; it is still routed, so every edge
// ends on its port square along axis-parallel segments.
func TestDOTOrthoGridGoldens(t *testing.T) {
	t.Setenv(layout.EnvVar, "no-such-dot")
	for _, fixture := range orthoFixtures {
		got, err := render(t, fixture.file, fixture.view).DOTWith(orthoOptions)
		if err != nil {
			t.Fatalf("%s: %v", fixture.view, err)
		}
		checkGolden(t, filepath.Join("testdata", fixture.name+".ortho-grid.dot.golden"), got)
		want := "// not represented: lines ortho laid out on a grid, not layered: no Graphviz dot at OPENSYSML_DOT=no-such-dot\n"
		if !strings.Contains(got, want) {
			t.Errorf("%s does not notice the grid:\n%s", fixture.view, got)
		}
		checkOrthoDOT(t, fixture.view, got, fixture.pins)
	}
}

// With the pinned Graphviz the orthogonal form lays the drawing out layered,
// by dot, and routes it itself; the goldens are recorded against that one
// version, so another is refused where the toolchain is required.
func TestDOTOrthoLayeredWithInstalledDot(t *testing.T) {
	dot := installedDot(t)
	t.Setenv(layout.EnvVar, dot)
	for _, fixture := range orthoFixtures {
		got, err := render(t, fixture.file, fixture.view).DOTWith(orthoOptions)
		if err != nil {
			t.Fatalf("%s: %v", fixture.view, err)
		}
		checkGolden(t, filepath.Join("testdata", fixture.name+".ortho.dot.golden"), got)
		if strings.Contains(got, "not represented: lines ortho") {
			t.Errorf("%s is noticed, not laid out:\n%s", fixture.view, got)
		}
		checkOrthoDOT(t, fixture.view, got, fixture.pins)
		drawWithGraphviz(t, dot, fixture.name, "-n2", got)
	}
}

func TestDOTOrthoNestedLeftRightWithInstalledDot(t *testing.T) {
	dot := installedDot(t)
	t.Setenv(layout.EnvVar, dot)
	const view = "NestedFlow::structure"
	got, err := render(t, "ortho-nested-flow.sysml", view).DOTWith(Options{Direction: DirectionLeftRight, Lines: LinesOrtho})
	if err != nil {
		t.Fatal(err)
	}
	checkOrthoDOT(t, view, got, true)
	drawWithGraphviz(t, dot, "nested-left-right", "-n2", got)

	x := map[string]float64{}
	for _, line := range strings.Split(got, "\n") {
		id, pos := orthoNodeID.FindStringSubmatch(line), orthoPinned.FindStringSubmatch(line)
		if id != nil && pos != nil {
			x[id[1]], err = strconv.ParseFloat(pos[1], 64)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if !(x["n2"] < x["n2.1"] && x["n2.1"] < x["n3.0"] && x["n3.0"] < x["n3"]) {
		t.Fatalf("want primary, east output, west input, standby along x; got %v:\n%s", x, got)
	}
}

func TestDOTSidePinLabelAvoidsForegroundPicture(t *testing.T) {
	pin := pinAround(Point{X: 136, Y: 130})
	picture := Picture{X: 130, Y: 136, Width: 70, Height: 20}
	for _, tc := range []struct {
		name      string
		above     bool
		refusal   error
		wantAbove bool
	}{
		{name: "foreground", above: true, wantAbove: true},
		{name: "background"},
		{name: "refused", above: true, refusal: ErrRemotePicture},
	} {
		t.Run(tc.name, func(t *testing.T) {
			picture.Above = tc.above
			w := &dotWriter{pictures: []Picture{picture}, pictureRefusals: []error{tc.refusal}}
			at := w.placeSidePinLabel(pin, rightSide, "output", nil)
			if (at.Y < pin.low.Y) != tc.wantAbove {
				t.Errorf("label at %v, want above pin: %v", at, tc.wantAbove)
			}
		})
	}
}

func TestDOTSidePinLabelPrefersRoomInsideCanvas(t *testing.T) {
	canvas := Canvas{Width: 200, Height: 150, HasSize: true}
	for _, tc := range []struct {
		name             string
		y                float64
		sized, wantAbove bool
	}{
		{name: "bottom", y: 140, sized: true, wantAbove: true},
		{name: "top", y: 10, sized: true},
		{name: "room either side", y: 75, sized: true},
		{name: "unsized", y: 140},
	} {
		t.Run(tc.name, func(t *testing.T) {
			canvas.HasSize = tc.sized
			pin := pinAround(Point{X: 80, Y: tc.y})
			w := &dotWriter{canvas: &canvas}
			at := w.placeSidePinLabel(pin, rightSide, "output", nil)
			if (at.Y < pin.low.Y) != tc.wantAbove {
				t.Errorf("label at %v, want above pin: %v", at, tc.wantAbove)
			}
		})
	}
}

func TestDOTOrthoHorizontalPortLabelsClearNodes(t *testing.T) {
	dot := installedDot(t)
	t.Setenv(layout.EnvVar, dot)
	const view = "ToasterViews::toasterView"
	for _, direction := range []Direction{DirectionLeftRight, DirectionRightLeft} {
		t.Run(string(direction), func(t *testing.T) {
			got, err := render(t, "interconnection-ports.sysml", view).DOTWith(Options{Direction: direction, Lines: LinesOrtho})
			if err != nil {
				t.Fatal(err)
			}
			boxes := map[string]nodeBox{}
			labels := map[string]nodeBox{}
			number := func(s string) float64 {
				n, err := strconv.ParseFloat(s, 64)
				if err != nil {
					t.Fatal(err)
				}
				return n
			}
			for _, line := range strings.Split(got, "\n") {
				id, pos, size := orthoNodeID.FindStringSubmatch(line), orthoPinned.FindStringSubmatch(line), orthoSize.FindStringSubmatch(line)
				if id != nil && pos != nil && size != nil {
					boxes[id[1]] = labelBox(Point{X: number(pos[1]), Y: number(pos[2])}, number(size[1])*72, number(size[2])*72)
				}
				if id != nil && orthoPinLine.MatchString(line) {
					name, at, positioned := positionedPinLabel(t, got, id[1], line)
					if positioned && (name == "^durationIn" || name == "^durationOut") {
						width, height := dotTextExtent([]string{name}, dotPinPts)
						labels[name] = labelBox(Point{X: at.X, Y: -at.Y}, width, height)
					}
				}
			}
			if len(labels) != 2 || len(boxes) == 0 {
				t.Fatalf("expected positioned duration labels and node boxes:\n%s", got)
			}
			for label, bounds := range labels {
				for id, box := range boxes {
					if bounds.overlap(box) != 0 {
						t.Errorf("%s box %v overlaps %s box %v", label, bounds, id, box)
					}
				}
			}
			drawWithGraphviz(t, dot, "toaster-"+string(direction), "-n2", got)
		})
	}
}

// installedDot is the Graphviz dot the layered tests run: the one
// OPENSYSML_DOT names, else the one on PATH, at the pinned version. Without
// one the test skips, unless the toolchain is required, when it fails.
func installedDot(t *testing.T) string {
	t.Helper()
	required := testgate.Required("OPENSYSML_REQUIRE_PDF_TOOLCHAIN")
	path, err := locateHostDot(t)
	if err != nil {
		if required {
			t.Fatalf("OPENSYSML_REQUIRE_PDF_TOOLCHAIN is set but %v", err)
		}
		t.Skipf("%v; the layered goldens are unchecked", err)
	}
	version, err := layout.Version(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if version != pinnedGraphviz {
		if required {
			t.Fatalf("%s is Graphviz %s; the goldens are recorded with %s, which scripts/download-doc-pdf-toolchain.sh provisions", path, version, pinnedGraphviz)
		}
		t.Skipf("%s is Graphviz %s, not the pinned %s; the layered goldens are unchecked", path, version, pinnedGraphviz)
	}
	return path
}

// drawWithGraphviz draws the DOT as its header says, neato under the flag, and fails
// on anything Graphviz has to say about it: an edge it had to reroute, say.
func drawWithGraphviz(t *testing.T, dot, name, flag, source string) {
	t.Helper()
	engine, flags := DOTLayout(source)
	if engine != "neato" || len(flags) != 1 || flags[0] != flag {
		t.Fatalf("%s: layout header names %s %v, not neato %s", name, engine, flags, flag)
	}
	file := filepath.Join(t.TempDir(), name+".dot")
	if err := os.WriteFile(file, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd := exec.Command(dot, "-K"+engine, flags[0], "-Tsvg", file, "-o", file+".svg")
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s: %s %s -Tsvg: %v, stderr:\n%s", name, engine, flag, err, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("%s: %s %s -Tsvg warns:\n%s", name, engine, flag, stderr.String())
	}
}

var (
	orthoNodeLine = regexp.MustCompile(`^\s*"([^"]+)" \[.*width=([0-9.]+), height=([0-9.]+), fixedsize=true, .*?pos="([-0-9.]+),([-0-9.]+)!"`)
	orthoBBAttr   = regexp.MustCompile(`bb="([-0-9.]+),([-0-9.]+),([-0-9.]+),([-0-9.]+)"`)
	orthoPinLine  = regexp.MustCompile(`^\s*"([^"]+)" \[shape=box, (?:style="rounded,filled", )?label="[^"]*", (?:xlabel=.*?, )?fontsize=8, width=([0-9.]+), height=([0-9.]+), fixedsize=true, .*?pos="([-0-9.]+),([-0-9.]+)!"`)
	orthoEdgeLine = regexp.MustCompile(`^\s*"([^"]+)" -> "([^"]+)" \[(.*)\];$`)
	orthoPosAttr  = regexp.MustCompile(`pos="([^"]*)"`)
	orthoNodeID   = regexp.MustCompile(`^\s*"([^"]+)" \[`)
	orthoPinned   = regexp.MustCompile(`pos="([-0-9.]+),([-0-9.]+)!"`)
	orthoSize     = regexp.MustCompile(`width=([0-9.]+), height=([0-9.]+)`)
)

// checkAnchorsClear checks that no sizeless anchor is pinned on a sized node's box
// or on another anchor: Graphviz then routes no orthogonal edge of the drawing.
func checkAnchorsClear(t *testing.T, view, got string) {
	t.Helper()
	boxes, anchors := map[string]nodeBox{}, map[string]Point{}
	for _, line := range strings.Split(got, "\n") {
		id, pos, size := orthoNodeID.FindStringSubmatch(line), orthoPinned.FindStringSubmatch(line), orthoSize.FindStringSubmatch(line)
		if id == nil || pos == nil || size == nil {
			continue
		}
		x, _ := strconv.ParseFloat(pos[1], 64)
		y, _ := strconv.ParseFloat(pos[2], 64)
		w, _ := strconv.ParseFloat(size[1], 64)
		h, _ := strconv.ParseFloat(size[2], 64)
		if w == 0 && h == 0 {
			anchors[id[1]] = Point{X: x, Y: y}
			continue
		}
		boxes[id[1]] = nodeBox{low: Point{X: x - w*36, Y: y - h*36}, high: Point{X: x + w*36, Y: y + h*36}}
	}
	if len(anchors) == 0 {
		t.Errorf("%s pins no anchor:\n%s", view, got)
	}
	for id, anchor := range anchors {
		for other, point := range anchors {
			if id < other && anchor == point {
				t.Errorf("%s: the anchors %s and %s are both at %v", view, id, other, anchor)
			}
		}
		for node, box := range boxes {
			if anchor.X >= box.low.X && anchor.X <= box.high.X && anchor.Y >= box.low.Y && anchor.Y <= box.high.Y {
				t.Errorf("%s: the anchor %s at %v is on node %s, %v to %v", view, id, anchor, node, box.low, box.high)
			}
		}
	}
}

// A framed drawing as large as its canvas holds the frame clear of the canvas's own corners.
func TestDOTOrthoFrameAnchorsOffCanvasCorners(t *testing.T) {
	const view = "V"
	place := func(x, y float64) *Geometry { return &Geometry{X: x, Y: y, Width: 80, Height: 40, HasSize: true} }
	rendering := &Rendering{View: view, Kind: KindInterconnection,
		Canvas: &Canvas{Unit: "px", Width: 400, Height: 300, HasSize: true},
		Roots:  []*Node{{ID: "a", Name: "a", Geometry: place(60, 60)}, {ID: "b", Name: "b", Geometry: place(260, 180)}},
		Edges:  []Edge{{From: "a", To: "b"}}}
	options := orthoOptions
	options.Style = StyleCameo
	got, err := rendering.DOTWith(options)
	if err != nil {
		t.Fatal(err)
	}
	checkAnchorsClear(t, view, got)
	drawWithGraphviz(t, installedDot(t), "ortho-frame", "-n", got)
}

func TestDOTOrthoWidePortLabelClearsPin(t *testing.T) {
	rendering := &Rendering{
		Kind:   KindInterconnection,
		Canvas: &Canvas{Width: 400, Height: 300, HasSize: true},
		Roots: []*Node{{
			ID: "sensor", Name: "sensor", Kind: "part",
			Geometry: &Geometry{X: 200, Y: 90, Width: 80, Height: 40, HasSize: true},
			Ports:    []Port{{ID: "sensor.0", Name: "WWWWWWWWWWWW", Direction: PortIn, Exposed: true}},
		}},
	}
	dot, err := rendering.DOTWith(orthoOptions)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(installedDot(t), "-Kneato", "-n2", "-Tplain")
	cmd.Stdin = strings.NewReader(dot)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	boxes := map[string]nodeBox{}
	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 || fields[0] != "node" {
			continue
		}
		id := strings.Trim(fields[1], `"`)
		if id != "sensor.0" && id != "sensor.0:label" {
			continue
		}
		size := coords(t, strings.Join(fields[2:6], ","))
		boxes[id] = labelBox(Point{X: size[0], Y: size[1]}, size[2], size[3])
	}
	pin, pinned := boxes["sensor.0"]
	label, labelled := boxes["sensor.0:label"]
	if !pinned || !labelled {
		t.Fatalf("Graphviz did not draw the port and its label:\n%s", out)
	}
	if pin.overlap(label) > 0 {
		t.Errorf("Graphviz drew the port label %v over the pin %v", label, pin)
	}
	cmd = exec.Command(installedDot(t), "-Kneato", "-n2", "-Tsvg")
	cmd.Stdin = strings.NewReader(dot)
	svg, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	pinIndex := strings.Index(string(svg), "<title>sensor.0</title>")
	labelIndex := strings.Index(string(svg), "<title>sensor.0:label</title>")
	if pinIndex < 0 || labelIndex <= pinIndex {
		t.Fatalf("Graphviz must paint the label after its pin:\n%s", svg)
	}
}

func TestDOTOrthoWidePortLabelStaysInsideCluster(t *testing.T) {
	rendering := &Rendering{
		Kind:   KindInterconnection,
		Canvas: &Canvas{Width: 580, Height: 260, HasSize: true},
		Roots: []*Node{{
			ID: "sensors", Name: "Sensors", Kind: "part def",
			Children: []*Node{
				{
					ID: "west", Name: "west", Kind: "part",
					Geometry: &Geometry{X: 160, Y: 100, Width: 80, Height: 50, HasSize: true},
					Ports:    []Port{{ID: "west.0", Name: "WWWWWWWWWWWW", Direction: PortIn, Exposed: true}},
				},
				{
					ID: "east", Name: "east", Kind: "part",
					Geometry: &Geometry{X: 390, Y: 100, Width: 80, Height: 50, HasSize: true},
					Ports:    []Port{{ID: "east.0", Name: "MMMMMMMMMMMM", Direction: PortIn, Exposed: true}},
				},
			},
		}},
	}
	dot, err := rendering.DOTWith(orthoOptions)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(installedDot(t), "-Kneato", "-n2", "-Tplain")
	cmd.Stdin = strings.NewReader(dot)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	boxes := map[string]nodeBox{}
	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 || fields[0] != "node" {
			continue
		}
		size := coords(t, strings.Join(fields[2:6], ","))
		boxes[strings.Trim(fields[1], `"`)] = labelBox(Point{X: size[0], Y: size[1]}, size[2], size[3])
	}
	for _, id := range []string{"sensors:corner0", "sensors:corner1", "west.0:label", "east.0:label"} {
		if _, ok := boxes[id]; !ok {
			t.Fatalf("missing %s in Graphviz output:\n%s", id, out)
		}
	}
	border := boxes["sensors:corner0"].union(boxes["sensors:corner1"])
	for _, id := range []string{"west.0:label", "east.0:label"} {
		if !border.encloses(boxes[id]) {
			t.Errorf("%s at %v is not contained by the part-definition border %v", id, boxes[id], border)
		}
	}
}

// Graphviz routes a drawing the model places, and no right angle once two nodes
// touch: the anchor is pinned off the decision diamond at the cluster's centre.
func TestDOTOrthoPlacedAnchorClearOfNodes(t *testing.T) {
	const view = "ChargingViews::placed"
	got, err := render(t, "ortho-placed.sysml", view).DOTWith(orthoOptions)
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, filepath.Join("testdata", "ortho-placed.ortho.dot.golden"), got)
	checkAnchorsClear(t, view, got)
	drawWithGraphviz(t, installedDot(t), "ortho-placed", "-n", got)
}

// checkOrthoDOT checks a routed orthogonal drawing: Graphviz is told to draw
// where the writer put things, every node sits inside the clusters around it
// (a pin straddles its owner's border), every edge at a pin is routed with a
// plain label on its route, each route is axis-parallel and ends inside the
// pin squares it joins, and only an edge left unrouted keeps an external label.
func checkOrthoDOT(t *testing.T, view, got string, pins bool) {
	t.Helper()
	if !strings.Contains(got, "// layout: neato -n2\n") || !strings.Contains(got, "layout=neato, inputscale=72, dpi=72") {
		t.Errorf("%s is not drawn where it was laid out:\n%s", view, got)
	}
	pinBoxes := map[string]nodeBox{}
	var clusters []nodeBox
	routed, pinned := 0, 0
	for _, line := range strings.Split(got, "\n") {
		switch {
		case strings.HasPrefix(strings.TrimSpace(line), "subgraph "):
			clusters = append(clusters, nodeBox{})
		case strings.TrimSpace(line) == "}" && len(clusters) > 0:
			clusters = clusters[:len(clusters)-1]
		case len(clusters) > 0 && orthoBBAttr.MatchString(line):
			m := orthoBBAttr.FindStringSubmatch(line)
			x1, _ := strconv.ParseFloat(m[1], 64)
			y1, _ := strconv.ParseFloat(m[2], 64)
			x2, _ := strconv.ParseFloat(m[3], 64)
			y2, _ := strconv.ParseFloat(m[4], 64)
			clusters[len(clusters)-1] = nodeBox{low: Point{X: x1, Y: y1}, high: Point{X: x2, Y: y2}}
		}
		m := orthoNodeLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		w, _ := strconv.ParseFloat(m[2], 64)
		h, _ := strconv.ParseFloat(m[3], 64)
		x, _ := strconv.ParseFloat(m[4], 64)
		y, _ := strconv.ParseFloat(m[5], 64)
		w, h = w*72, h*72
		box := nodeBox{low: Point{X: x - w/2, Y: y - h/2}, high: Point{X: x + w/2, Y: y + h/2}}
		if orthoPinLine.MatchString(line) {
			pinBoxes[m[1]] = box
			continue
		}
		for _, cluster := range clusters {
			if cluster.low == cluster.high {
				continue
			}
			if !cluster.holds(box.low) || !cluster.holds(box.high) {
				t.Errorf("%s: %s %v lies outside its cluster %v: %s", view, m[1], box, cluster, line)
			}
		}
	}
	checkAnchorsClear(t, view, got)
	for _, line := range strings.Split(got, "\n") {
		m := orthoEdgeLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		from, to, attrs := m[1], m[2], m[3]
		pos := orthoPosAttr.FindStringSubmatch(attrs)
		if strings.Contains(attrs, "xlabel=") {
			if pos != nil {
				t.Errorf("%s: a routed edge carries an external label: %s", view, line)
			}
			continue
		}
		if strings.Contains(attrs, "label=") && pos != nil && !strings.Contains(attrs, "lp=") {
			t.Errorf("%s: a routed edge's label is not placed: %s", view, line)
		}
		_, fromPin := pinBoxes[from]
		_, toPin := pinBoxes[to]
		if fromPin || toPin {
			pinned++
			if pos == nil {
				t.Errorf("%s: an edge at a pin is left for Graphviz to route: %s", view, line)
				continue
			}
		}
		if pos == nil {
			continue
		}
		routed++
		points, start, end := dotPosPoints(t, pos[1])
		for i := 1; i < len(points); i++ {
			if points[i].X != points[i-1].X && points[i].Y != points[i-1].Y {
				t.Errorf("%s: route segment %v -> %v is not axis-parallel: %s", view, points[i-1], points[i], line)
			}
		}
		if box, ok := pinBoxes[from]; ok && !box.holds(start) {
			t.Errorf("%s: route starts at %v, outside pin %s %v: %s", view, start, from, box, line)
		}
		if box, ok := pinBoxes[to]; ok && !box.holds(end) {
			t.Errorf("%s: route ends at %v, outside pin %s %v: %s", view, end, to, box, line)
		}
	}
	if routed == 0 || pins && pinned == 0 || !pins && pinned > 0 {
		t.Errorf("%s: %d edge(s) at a pin, %d routed; the fixture proves nothing:\n%s", view, pinned, routed, got)
	}
}

// dotPosPoints reads an edge's pos spline back: its control points, and where
// it starts and ends, the arrow tips (`s,x,y` and `e,x,y`) when it has them.
func dotPosPoints(t *testing.T, pos string) (points []Point, start, end Point) {
	t.Helper()
	var arrowStart, arrowEnd *Point
	for _, field := range strings.Fields(pos) {
		marker := ""
		if len(field) > 2 && field[1] == ',' && (field[0] == 's' || field[0] == 'e') {
			marker, field = field[:1], field[2:]
		}
		xy := strings.Split(field, ",")
		if len(xy) != 2 {
			t.Fatalf("pos point %q", field)
		}
		x, errX := strconv.ParseFloat(xy[0], 64)
		y, errY := strconv.ParseFloat(xy[1], 64)
		if errX != nil || errY != nil {
			t.Fatalf("pos point %q", field)
		}
		p := Point{X: x, Y: y}
		switch marker {
		case "s":
			arrowStart = &p
		case "e":
			arrowEnd = &p
		default:
			points = append(points, p)
		}
	}
	start, end = points[0], points[len(points)-1]
	if arrowStart != nil {
		start = *arrowStart
	}
	if arrowEnd != nil {
		end = *arrowEnd
	}
	return points, start, end
}

// The orthogonal form keeps the node names of an unpositioned drawing: the
// layout is the writer's own, not a Layout's, so names are not shortened. A
// notation symbol a positioned drawing draws as its glyph carries its name
// as an external label. A Layout that only folds a node still folds it.
func TestDOTOrthoKeepsNodeLabels(t *testing.T) {
	t.Setenv(layout.EnvVar, "no-such-dot")
	for _, fixture := range orthoFixtures {
		rendering := render(t, fixture.file, fixture.view)
		splines, err := rendering.DOTWith(Options{Style: orthoOptions.Style, Lines: LinesSplines, Show: orthoOptions.Show})
		if err != nil {
			t.Fatal(err)
		}
		ortho, err := rendering.DOTWith(orthoOptions)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range dotBoldNames(splines) {
			plain := html.UnescapeString(strings.TrimSuffix(strings.TrimPrefix(name, "<b>"), "</b>"))
			if !strings.Contains(ortho, name) && !strings.Contains(ortho, "xlabel="+dotQuote(plain)) {
				t.Errorf("%s: ortho drops the name %s the default routing writes:\n%s", fixture.view, name, ortho)
			}
		}
		if folded := strings.Count(splines, `comment="collapsed"`); strings.Count(ortho, `comment="collapsed"`) != folded || fixture.name == "layout-collapsed-links" && folded == 0 {
			t.Errorf("%s: the default routing folds %d node(s), ortho %d:\n%s", fixture.view, folded, strings.Count(ortho, `comment="collapsed"`), ortho)
		}
	}
}

var dotBoldName = regexp.MustCompile(`<b>[^<]*</b>`)

func dotBoldNames(dot string) []string { return dotBoldName.FindAllString(dot, -1) }

// A drawing the model positions, a tree and a drawing with no edge are left
// as they were: Graphviz lays them out and routes them, as for every routing.
func TestDOTOrthoLeavesGraphvizItsOwn(t *testing.T) {
	t.Setenv(layout.EnvVar, "no-such-dot")
	for _, fixture := range []struct{ file, view string }{
		{"tree.sysml", "VehicleViews::vehicleView"},
		{"positioned-views.sysml", "PositionedViews::outerView"},
	} {
		rendering := render(t, fixture.file, fixture.view)
		arranged, notices, err := rendering.arranged(t.Context(), orthoOptions, "")
		if err != nil {
			t.Fatal(err)
		}
		if arranged != rendering || notices != nil {
			t.Errorf("%s is arranged (notices %q); the writer should leave it to Graphviz", fixture.view, notices)
		}
		got, err := rendering.DOTWith(orthoOptions)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got, "splines=ortho") || strings.Contains(got, "not represented: lines ortho") {
			t.Errorf("%s with lines ortho:\n%s", fixture.view, got)
		}
	}
}

// A note placed beside the node at a cluster's centre is a Graphviz node too:
// the anchor is pinned clear of both.
func TestDOTOrthoPlacedAnchorClearOfNotes(t *testing.T) {
	const view = "V"
	place := func(x, y float64) *Geometry { return &Geometry{X: x, Y: y, Width: 80, Height: 40, HasSize: true} }
	rendering := &Rendering{View: view, Kind: KindInterconnection,
		Roots: []*Node{{ID: "c", Name: "c", Children: []*Node{
			{ID: "a", Name: "a", Geometry: place(0, 0)},
			{ID: "b", Name: "b", Geometry: place(200, 100)},
			{ID: "d", Name: "d", Geometry: place(400, 200)},
		}}},
		Edges: []Edge{{From: "a", To: "b"}, {From: "b", To: "d"}},
		Notes: []Note{{Text: "n", X: 180, Y: 30, Width: 120, Height: 66, HasSize: true}}}
	got, err := rendering.DOTWith(orthoOptions)
	if err != nil {
		t.Fatal(err)
	}
	checkAnchorsClear(t, view, got)
	drawWithGraphviz(t, installedDot(t), "ortho-note", "-n", got)
}

// Notes closer to a cluster's one node than twice the clearance leave no point
// that far from all of them: the anchor is pinned in the gap, not on the node.
func TestDOTOrthoPlacedAnchorInNarrowGap(t *testing.T) {
	const view = "V"
	place := func(x, y float64) *Geometry { return &Geometry{X: x, Y: y, Width: 80, Height: 40, HasSize: true} }
	note := func(x, y, width, height float64) Note {
		return Note{Text: "n", X: x, Y: y, Width: width, Height: height, HasSize: true}
	}
	rendering := &Rendering{View: view, Kind: KindInterconnection,
		Roots: []*Node{
			{ID: "c", Name: "c", Children: []*Node{{ID: "b", Name: "b", Geometry: place(200, 100)}}},
			{ID: "e", Name: "e", Geometry: place(500, 100)},
		},
		Edges: []Edge{{From: "b", To: "e"}},
		Notes: []Note{note(134, 90, 60, 60), note(286, 90, 60, 60), note(200, 64, 80, 30), note(200, 146, 80, 30)}}
	got, err := rendering.DOTWith(orthoOptions)
	if err != nil {
		t.Fatal(err)
	}
	checkAnchorsClear(t, view, got)
	drawWithGraphviz(t, installedDot(t), "ortho-gap", "-n", got)
}
