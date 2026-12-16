package view

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

// drawioUnplaced is a view no Layout places, with nested parts and connections.
const drawioUnplacedFile, drawioUnplacedView = "interconnection-ports.sysml", "ToasterViews::toasterView"

// The view frame is the container of the view's root nodes and info compartments, so
// a draw.io layout arranges the nodes inside the frame instead of beside it.
func TestDrawioFrameHoldsRootNodes(t *testing.T) {
	t.Setenv(layout.EnvVar, "no-such-dot")
	rendering, options := renderWithSites(t, drawioUnplacedFile, drawioUnplacedView)
	got, err := rendering.DrawioWith(options)
	if err != nil {
		t.Fatal(err)
	}
	cells := map[string]drawioCell{}
	for _, cell := range parseDrawio(t, got) {
		cells[cell.id] = cell
	}
	frame, ok := cells["frame"]
	if !ok || frame.parent != "1" || !strings.Contains(frame.style, "container=1;") {
		t.Fatalf("frame = %+v, want a container cell on the layer", frame)
	}
	for _, root := range rendering.Roots {
		if cell := cells[root.ID]; cell.parent != "frame" {
			t.Errorf("root %s has parent %q, want frame", root.ID, cell.parent)
		}
	}
	title := drawioBox{Width: styleNumber(t, frame.style, "width"), Height: styleNumber(t, frame.style, "height")}
	compartments := 0
	for id, cell := range cells {
		if !strings.HasPrefix(id, "frame_") {
			continue
		}
		compartments++
		if cell.parent != "frame" {
			t.Errorf("%s has parent %q, want frame", id, cell.parent)
		}
		if !cell.relative {
			t.Errorf("%s is placed on the page, not relative to its corner of the frame", id)
		}
		box := drawioAbsolute(cells, id)
		if box.overlaps(title) {
			t.Errorf("%s at %+v lies over the frame title %+v", id, box, title)
		}
		for _, root := range rendering.Roots {
			if at := drawioAbsolute(cells, root.ID); box.overlaps(at) {
				t.Errorf("%s at %+v lies over root %s at %+v", id, box, root.ID, at)
			}
		}
	}
	if compartments == 0 {
		t.Fatal("the view writes no info compartment to check")
	}
	file, err := ReadDrawio([]byte(got), drawioUnplacedView)
	if err != nil {
		t.Fatal(err)
	}
	imp, err := rendering.ImportDrawio(file, options)
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.Edits)+len(imp.Unmatched)+len(imp.Unknown)+len(imp.Deleted)+len(imp.Notices) != 0 {
		t.Errorf("the framed file imports with edits %+v unmatched %v unknown %d deleted %v notices %v, want none", imp.Edits, imp.Unmatched, len(imp.Unknown), imp.Deleted, imp.Notices)
	}
}

// A file written before the frame held the nodes, its roots on the layer, still imports as no edit.
func TestDrawioImportReadsRootsOnTheLayer(t *testing.T) {
	t.Setenv(layout.EnvVar, "no-such-dot")
	rendering, options := renderWithSites(t, drawioUnplacedFile, drawioUnplacedView)
	got, err := rendering.DrawioWith(options)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, ` parent="frame"`) {
		t.Fatal("no cell is held by the frame")
	}
	file, err := ReadDrawio([]byte(strings.ReplaceAll(got, ` parent="frame"`, ` parent="1"`)), drawioUnplacedView)
	if err != nil {
		t.Fatal(err)
	}
	imp, err := rendering.ImportDrawio(file, options)
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.Edits)+len(imp.Unmatched)+len(imp.Unknown)+len(imp.Deleted) != 0 {
		t.Errorf("edits %+v unmatched %v unknown %d deleted %v, want none", imp.Edits, imp.Unmatched, len(imp.Unknown), imp.Deleted)
	}
}

// Without a Graphviz dot an unplaced view sits on the grid, and the file says why and
// names a draw.io command line that draw.io accepts.
func TestDrawioGridNoticeWithoutDot(t *testing.T) {
	t.Setenv(layout.EnvVar, "no-such-dot")
	rendering, options := renderWithSites(t, drawioUnplacedFile, drawioUnplacedView)
	got, err := rendering.DrawioWith(options)
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(got, "<mxfile")
	for _, want := range []string{
		"sit on a grid",
		"notice: laid out on a grid, not layered: no Graphviz dot at OPENSYSML_DOT=no-such-dot",
		`layout [{"layout":"elkLayered"}]`,
	} {
		if !strings.Contains(head, want) {
			t.Errorf("head lacks %q:\n%s", want, head)
		}
	}
	if strings.Contains(head, "layout elkLayered") {
		t.Errorf("head names elkLayered as a bare layout, which draw.io refuses:\n%s", head)
	}
}

// With a Graphviz dot an unplaced view is laid out in layers by default: no node sits
// on the grid, the direction is applied, and the edges are still routed by the writer.
func TestDrawioLayeredByDefaultWithDot(t *testing.T) {
	dot, err := locateHostDot(t)
	if err != nil {
		t.Skipf("%v; the layered draw.io layout is unchecked", err)
	}
	t.Setenv(layout.EnvVar, dot)
	rendering, options := renderWithSites(t, drawioUnplacedFile, drawioUnplacedView)
	options.Direction = DirectionLeftRight
	layered, err := rendering.DrawioWith(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(layout.EnvVar, "no-such-dot")
	grid, err := rendering.DrawioWith(options)
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(layered, "<mxfile")
	for _, unwanted := range []string{"sit on a grid", "not layered", "not applied"} {
		if strings.Contains(head, unwanted) {
			t.Errorf("layered head says %q:\n%s", unwanted, head)
		}
	}
	if gridHead, _, _ := strings.Cut(grid, "<mxfile"); !strings.Contains(gridHead, "direction LR not applied") {
		t.Errorf("grid head does not say the direction is not applied:\n%s", gridHead)
	}
	if layered == grid {
		t.Error("the layered file is the grid's")
	}
	checkDrawioDocument(t, layered)
	routed := 0
	for _, cell := range parseDrawio(t, layered) {
		if cell.edge && len(cell.points) > 0 {
			routed++
		}
	}
	if routed == 0 {
		t.Error("no edge of the layered file carries a route")
	}
	file, err := ReadDrawio([]byte(layered), drawioUnplacedView)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(layout.EnvVar, dot)
	imp, err := rendering.ImportDrawio(file, options)
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.Edits)+len(imp.Unmatched)+len(imp.Unknown)+len(imp.Deleted)+len(imp.Notices) != 0 {
		t.Errorf("the layered file imports with edits %+v unmatched %v unknown %d deleted %v notices %v, want none", imp.Edits, imp.Unmatched, len(imp.Unknown), imp.Deleted, imp.Notices)
	}
}

// A file the grid laid out imports as no edit on a host that lays the view out with Graphviz, and a
// file another Graphviz laid out says so: an import's baseline is the layout the file records.
func TestDrawioImportReadsAFileAgainstItsOwnLayout(t *testing.T) {
	dot, err := locateHostDot(t)
	if err != nil {
		t.Skipf("%v; the layered draw.io layout is unchecked", err)
	}
	rendering, options := renderWithSites(t, drawioUnplacedFile, drawioUnplacedView)
	t.Setenv(layout.EnvVar, "no-such-dot")
	grid, err := rendering.DrawioWith(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(layout.EnvVar, dot)
	layered, err := rendering.DrawioWith(options)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(layered, ` layout=graphviz:`) || strings.Contains(grid, ` layout=`) {
		t.Fatalf("the layered file alone records its layout:\n%s", layered)
	}
	importer, err := rendering.DrawioImporter(options)
	if err != nil {
		t.Fatal(err)
	}
	read := func(document string) *DrawioImport {
		t.Helper()
		file, err := ReadDrawio([]byte(document), drawioUnplacedView)
		if err != nil {
			t.Fatal(err)
		}
		imp, err := importer.Import(file)
		if err != nil {
			t.Fatal(err)
		}
		return imp
	}
	if imp := read(grid); len(imp.Edits)+len(imp.Notices) != 0 {
		t.Errorf("the grid's file imports with edits %+v notices %v, want none", imp.Edits, imp.Notices)
	}
	other := regexp.MustCompile(`layout=graphviz:[^ "]+`).ReplaceAllString(layered, "layout=graphviz:0.0.1")
	imp := read(other)
	want := "the file was laid out by Graphviz 0.0.1, which this import does not lay the view out with"
	if len(imp.Notices) != 1 || !strings.HasPrefix(imp.Notices[0], want) {
		t.Errorf("notices = %v, want one starting %q", imp.Notices, want)
	}
	if len(imp.Deleted)+len(imp.Unmatched) != 0 {
		t.Errorf("deleted %v unmatched %v, want none", imp.Deleted, imp.Unmatched)
	}
}

// A view drawing swimlanes keeps the grid that sets them side by side, with a dot too, and says so.
func TestDrawioSwimlanesKeepTheGrid(t *testing.T) {
	dot, err := locateHostDot(t)
	if err != nil {
		t.Skipf("%v; the layered draw.io layout is unchecked", err)
	}
	t.Setenv(layout.EnvVar, dot)
	rendering, options := renderWithSites(t, "action-swimlanes.sysml", "SwimLanes::performedView")
	with, err := rendering.DrawioWith(options)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(with, "notice: laid out on a grid, not layered: the layered layout sets no swimlanes side by side") {
		head, _, _ := strings.Cut(with, "<mxfile")
		t.Errorf("head does not say why the swimlanes sit on a grid:\n%s", head)
	}
	t.Setenv(layout.EnvVar, "no-such-dot")
	without, err := rendering.DrawioWith(options)
	if err != nil {
		t.Fatal(err)
	}
	if with != without {
		t.Error("a view drawing swimlanes is written differently with a dot")
	}
}

// A dot that does not answer is given up on at the timeout: the view falls back to the grid and says so.
func TestDrawioLayeredTimesOut(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh to stand in for a dot that hangs")
	}
	slow := filepath.Join(t.TempDir(), "dot")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\n[ \"$1\" = -V ] && { echo 'dot - graphviz version 16.1.0 (0)' >&2; exit 0; }\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(layout.EnvVar, slow)
	defer func(d time.Duration) { layeredTimeout = d }(layeredTimeout)
	layeredTimeout = 200 * time.Millisecond
	rendering, options := renderWithSites(t, drawioUnplacedFile, drawioUnplacedView)
	start := time.Now()
	got, err := rendering.DrawioWith(options)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 20*time.Second {
		t.Errorf("the render took %v with a dot that hangs", elapsed)
	}
	head, _, _ := strings.Cut(got, "<mxfile")
	if !strings.Contains(head, "sit on a grid") || !strings.Contains(head, "notice: laid out on a grid, not layered:") || !strings.Contains(head, "deadline exceeded") {
		t.Errorf("head does not say the layout timed out:\n%s", head)
	}
}

// A view a Layout places in part keeps its placement: the layered layout is for views nothing places.
func TestDrawioPlacedViewIsNotLayered(t *testing.T) {
	dot, err := locateHostDot(t)
	if err != nil {
		t.Skipf("%v; the layered draw.io layout is unchecked", err)
	}
	for _, c := range plantumlGoldenCases {
		if !c.kind.SupportsForm(FormDrawio) {
			continue
		}
		rendering, options := renderWithSites(t, c.file, c.view)
		if p := placeRendering(rendering); !p.positioned() {
			continue
		}
		t.Setenv(layout.EnvVar, dot)
		with, err := rendering.DrawioWith(options)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(layout.EnvVar, "no-such-dot")
		without, err := rendering.DrawioWith(options)
		if err != nil {
			t.Fatal(err)
		}
		if with != without {
			t.Errorf("%s: a placed view is written differently with a dot", c.name)
		}
	}
}

// styleNumber is the number a draw.io style gives a key.
func styleNumber(t *testing.T, style, key string) float64 {
	t.Helper()
	for _, part := range strings.Split(style, ";") {
		if value, ok := strings.CutPrefix(part, key+"="); ok {
			return xmlNumber(t, value)
		}
	}
	t.Fatalf("style %q has no %s", style, key)
	return 0
}

// A file whose frame was dragged, a shape drawn in it and one beside it, reads on the page's layer where the
// frame put its cells: the frame is no element, so it holds no shape, and its nodes and their waypoints moved with it.
func TestDrawioImportReadsTheFrameAsTheLayer(t *testing.T) {
	t.Setenv(layout.EnvVar, "no-such-dot")
	rendering, options := renderWithSites(t, drawioUnplacedFile, drawioUnplacedView)
	got, err := rendering.DrawioWith(options)
	if err != nil {
		t.Fatal(err)
	}
	frame := regexp.MustCompile(`(<mxCell id="frame"[^>]*>\s*<mxGeometry) `)
	if !frame.MatchString(got) {
		t.Fatalf("no frame geometry to move:\n%s", got)
	}
	moved := frame.ReplaceAllString(got, `$1 x="300" y="200" `)
	added := `        <mxCell id="inside" value="extra" style="rounded=0;" vertex="1" parent="frame">
          <mxGeometry x="40" y="40" width="120" height="60" as="geometry"/>
        </mxCell>
        <mxCell id="beside" value="extra" style="rounded=0;" vertex="1" parent="1">
          <mxGeometry x="340" y="240" width="120" height="60" as="geometry"/>
        </mxCell>
      </root>`
	moved = strings.Replace(moved, "      </root>", added, 1)
	was, err := ReadDrawio([]byte(got), drawioUnplacedView)
	if err != nil {
		t.Fatal(err)
	}
	file, err := ReadDrawio([]byte(moved), drawioUnplacedView)
	if err != nil {
		t.Fatal(err)
	}
	inside, beside := file.Cell("inside"), file.Cell("beside")
	if inside == nil || beside == nil || inside.Parent != "1" || inside.Geometry != beside.Geometry {
		t.Errorf("the shape in the frame reads as %+v and the one beside it as %+v, want both on the layer at one box", inside, beside)
	}
	nodes, bends := 0, 0
	for i := range was.Cells {
		before := &was.Cells[i]
		after := file.Cell(before.ID)
		if after == nil || before.ID == drawioFrameID || before.Parent != "1" {
			continue
		}
		if before.Vertex && !before.Relative {
			nodes++
			if after.Geometry.X != before.Geometry.X+300 || after.Geometry.Y != before.Geometry.Y+200 {
				t.Errorf("cell %s reads at %+v, want %+v moved by the frame's 300,200", before.ID, after.Geometry, before.Geometry)
			}
		}
		for p := range before.Points {
			bends++
			if after.Points[p].X != before.Points[p].X+300 || after.Points[p].Y != before.Points[p].Y+200 {
				t.Errorf("edge %s bends at %+v, want %+v moved by the frame's 300,200", before.ID, after.Points[p], before.Points[p])
			}
		}
	}
	if nodes == 0 {
		t.Fatal("the frame held no node to move")
	}
	t.Logf("%d nodes and %d bends moved with the frame", nodes, bends)
	if bends == 0 {
		t.Fatal("the frame held no bend to move")
	}
	imp, err := rendering.ImportDrawio(file, options)
	if err != nil {
		t.Fatal(err)
	}
	// The bends are the router's own: moved with the frame, they state no Route.
	for _, edit := range imp.Edits {
		if edit.Kind == DrawioEditRoute {
			t.Errorf("edit %+v states a Route for an edge the router bends", edit)
		}
	}
}

// A layered file asked to flow in a direction the view does not state imports against that direction's layers.
func TestDrawioImportReadsALayeredFileInItsDirection(t *testing.T) {
	if _, err := locateHostDot(t); err != nil {
		t.Skipf("%v; the layered draw.io layout is unchecked", err)
	}
	rendering, options := renderWithSites(t, drawioUnplacedFile, drawioUnplacedView)
	stated := options
	options.Direction = DirectionLeftRight
	got, err := rendering.DrawioWith(options)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, ` direction=LR`) {
		t.Fatalf("the file does not record its direction:\n%s", got)
	}
	file, err := ReadDrawio([]byte(got), drawioUnplacedView)
	if err != nil {
		t.Fatal(err)
	}
	imp, err := rendering.ImportDrawio(file, stated)
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.Edits)+len(imp.Notices)+len(imp.Deleted) != 0 {
		t.Errorf("edits %+v notices %v deleted %v, want none", imp.Edits, imp.Notices, imp.Deleted)
	}
}

// A shape pasted from another export leaves the page laid out as it was: the page's own record names
// its layout, so the layered nodes nobody touched are no edits.
func TestDrawioImportReadsThePagesOwnLayout(t *testing.T) {
	if _, err := locateHostDot(t); err != nil {
		t.Skipf("%v; the layered draw.io layout is unchecked", err)
	}
	rendering, options := renderWithSites(t, drawioUnplacedFile, drawioUnplacedView)
	stated := options
	options.Direction = DirectionLeftRight
	got, err := rendering.DrawioWith(options)
	if err != nil {
		t.Fatal(err)
	}
	// One element's cell carries the record of an export that stated no direction.
	pasted := regexp.MustCompile(`(<object [^>]*fqn="[^"]+"[^>]*) direction=LR`)
	if !pasted.MatchString(got) {
		t.Fatalf("no element cell records the direction:\n%s", got)
	}
	first := true
	mixed := pasted.ReplaceAllStringFunc(got, func(cell string) string {
		if !first {
			return cell
		}
		first = false
		return strings.Replace(cell, " direction=LR", "", 1)
	})
	file, err := ReadDrawio([]byte(mixed), drawioUnplacedView)
	if err != nil {
		t.Fatal(err)
	}
	if file.Render != "" {
		t.Fatalf("the cells agree on %q, want a file whose cells disagree", file.Render)
	}
	imp, err := rendering.ImportDrawio(file, stated)
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.Edits) != 0 {
		t.Errorf("edits %+v, want none: no node moved", imp.Edits)
	}
}

// A direction the file records that is none of the four is read as none stated, not handed to Graphviz.
func TestDrawioDirectionOfReadsOnlyADirection(t *testing.T) {
	for record, want := range map[string]Direction{
		"layout=graphviz:2.43.0 direction=LR":                  DirectionLeftRight,
		"layout=graphviz:2.43.0 direction=LR];node[shape=star": "",
		"layout=graphviz:2.43.0":                               "",
	} {
		if got := drawioDirectionOf(record); got != want {
			t.Errorf("drawioDirectionOf(%q) = %q, want %q", record, got, want)
		}
	}
}
