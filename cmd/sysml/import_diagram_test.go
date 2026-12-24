package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const importDiagramModel = `package Plant {
	private import Views::*;
	private import OpenSysMLRenderings::*;
	part def Pump;
	part def Loop {
		part pump : Pump;
		part spare : Pump;
	}
	view loopView {
		expose Loop;
		render asInterconnectionDiagram;
	}
}
`

// exportDrawio renders the model's view as a draw.io file beside the model and
// moves the pump down in it, as a user dragging the cell would.
func exportDrawio(t *testing.T, binary, dir, modelPath string) string {
	t.Helper()
	out := filepath.Join(dir, "loop.drawio")
	got := runFiles(t, binary, []string{modelPath}, "-render", "Plant::loopView", "-render-form", "drawio", "-o", out)
	if got.status != exitHolds {
		t.Fatalf("export: exit status = %d\n%s", got.status, got.output())
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	cell := regexp.MustCompile(`(?s)(<object id="[^"]*" [^>]*fqn="Plant::Loop::pump"[^>]*>.*?<mxGeometry x="[^"]*" y=")([^"]*)(")`)
	m := cell.FindStringSubmatch(string(data))
	if m == nil {
		t.Fatalf("no pump cell with a geometry in the export:\n%s", data)
	}
	y, _ := strconv.ParseFloat(m[2], 64)
	moved := cell.ReplaceAllString(string(data), "${1}"+strconv.FormatFloat(y+70, 'f', -1, 64)+"${3}")
	if err := os.WriteFile(out, []byte(moved), 0o600); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestImportDiagramDryRunPrintsTheDiffAndWritesNothing(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	modelPath := filepath.Join(dir, "plant.sysml")
	if err := os.WriteFile(modelPath, []byte(importDiagramModel), 0o600); err != nil {
		t.Fatal(err)
	}
	file := exportDrawio(t, binary, dir, modelPath)

	got := runFiles(t, binary, []string{modelPath}, "-import-diagram", file, "-dry-run")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	for _, want := range []string{"Layout about Plant::Loop::pump", "--- a/" + modelPath, "@@", "+\t\tmetadata DiagramLayout::Layout about"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, got.stdout)
		}
	}
	if !strings.Contains(got.stderr, "edits planned, nothing written") {
		t.Errorf("stderr does not say it was a dry run:\n%s", got.stderr)
	}
	if after, _ := os.ReadFile(modelPath); string(after) != importDiagramModel {
		t.Errorf("the dry run changed the model:\n%s", after)
	}
}

func TestImportDiagramKeepsResizedActionFrame(t *testing.T) {
	binary := buildCLI(t)
	source, err := os.ReadFile("../../internal/ir/view/testdata/action-swimlane-layout.sysml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	model := filepath.Join(dir, "lanes.sysml")
	if err := os.WriteFile(model, source, 0o600); err != nil {
		t.Fatal(err)
	}
	export := func() string {
		t.Helper()
		got := runFiles(t, binary, []string{model}, "-render", "PlacedLane::subflowLaneView", "-render-form", "drawio")
		if got.status != exitHolds {
			t.Fatalf("export: exit status = %d\n%s", got.status, got.output())
		}
		return got.stdout
	}
	frame := regexp.MustCompile(`(<object [^>]*fqn="PlacedLane::forge::strike"[^>]*>\s*<mxCell[^>]*>\s*<mxGeometry[^>]*?)width="([^"]*)" height="([^"]*)"`)
	base := export()
	if !frame.MatchString(base) {
		t.Fatal("missing strike frame")
	}
	diagram := filepath.Join(dir, "lanes.drawio")
	if err := os.WriteFile(diagram, []byte(frame.ReplaceAllString(base, `${1}width="120" height="100"`)), 0o600); err != nil {
		t.Fatal(err)
	}
	got := runFiles(t, binary, []string{model}, "-import-diagram", diagram)
	if got.status != exitHolds {
		t.Fatalf("import: exit status = %d\n%s", got.status, got.output())
	}
	box := frame.FindStringSubmatch(export())
	if box == nil {
		t.Fatal("missing strike frame after import")
	}
	if box[2] != "120" || box[3] != "100" {
		t.Errorf("strike frame re-exported as %s × %s, want 120 × 100", box[2], box[3])
	}
}

func TestImportDiagramKeepsResizedPerformedFrame(t *testing.T) {
	binary := buildCLI(t)
	source, err := os.ReadFile("../../internal/ir/view/testdata/action-swimlanes.sysml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	model := filepath.Join(dir, "lanes.sysml")
	if err := os.WriteFile(model, source, 0o600); err != nil {
		t.Fatal(err)
	}
	export := func() string {
		t.Helper()
		got := runFiles(t, binary, []string{model}, "-render", "SwimLanes::performedView", "-render-form", "drawio")
		if got.status != exitHolds {
			t.Fatalf("export: %s", got.output())
		}
		return got.stdout
	}
	frame := regexp.MustCompile(`(<object id="n0" [^>]*>\s*<mxCell[^>]*>\s*<mxGeometry[^>]*?)width="([^"]*)" height="([^"]*)"`)
	base := export()
	if box := frame.FindStringSubmatch(base); box == nil || box[2] != "556" || box[3] != "350" {
		t.Fatalf("initial action frame = %v, want 556 × 350", box)
	}
	diagram := filepath.Join(dir, "lanes.drawio")
	if err := os.WriteFile(diagram, []byte(frame.ReplaceAllString(base, `${1}width="456" height="270"`)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := runFiles(t, binary, []string{model}, "-import-diagram", diagram); got.status != exitHolds {
		t.Fatalf("import: %s", got.output())
	}
	box := frame.FindStringSubmatch(export())
	if box == nil || box[2] != "456" || box[3] != "270" {
		t.Errorf("re-exported action frame = %v, want 456 × 270", box)
	}
}

func TestImportDiagramWritesTheLayoutIntoTheModel(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	modelPath := filepath.Join(dir, "plant.sysml")
	if err := os.WriteFile(modelPath, []byte(importDiagramModel), 0o600); err != nil {
		t.Fatal(err)
	}
	file := exportDrawio(t, binary, dir, modelPath)

	got := runFiles(t, binary, []string{modelPath}, "-import-diagram", file)
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	if !strings.Contains(got.stderr, modelPath+": written") {
		t.Errorf("stderr does not say the model was written:\n%s", got.stderr)
	}
	after, err := os.ReadFile(modelPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(after), "metadata DiagramLayout::Layout about") || !strings.Contains(string(after), "pump") {
		t.Errorf("the model has no Layout about the pump:\n%s", after)
	}
	// The written model reproduces the edited file: importing it again plans nothing.
	again := runFiles(t, binary, []string{modelPath}, "-import-diagram", file, "-dry-run")
	if again.status != exitHolds || !strings.Contains(again.stderr, "nothing to import") {
		t.Errorf("second import: status %d\n%s", again.status, again.output())
	}
}

func TestImportDiagramFlagsNeedTheFile(t *testing.T) {
	binary := buildCLI(t)
	for _, args := range [][]string{{"-dry-run"}, {"-view", "Plant::loopView"}, {"-import-diagram", ""}} {
		got := runStreams(t, binary, importDiagramModel, args...)
		if got.status != 2 || !strings.Contains(got.stderr, "-import-diagram") {
			t.Errorf("%v: status %d\n%s", args, got.status, got.output())
		}
	}
}

// A model reached through a symlink is edited where the link points, the link
// kept; a document the import leaves as it was is not rewritten.
func TestImportDiagramWritesThroughSymlinksAndLeavesUnchangedFilesAlone(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	realPath := filepath.Join(dir, "src", "plant.sysml")
	if err := os.MkdirAll(filepath.Dir(realPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(realPath, []byte(importDiagramModel), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "plant.sysml")
	if err := os.Symlink(realPath, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	other := filepath.Join(dir, "other.sysml")
	if err := os.WriteFile(other, []byte("package Other;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(other)
	if err != nil {
		t.Fatal(err)
	}
	file := exportDrawio(t, binary, dir, link)
	got := runFiles(t, binary, []string{link, other}, "-import-diagram", file)
	if got.status != exitHolds || !strings.Contains(got.stderr, link+": written") || strings.Contains(got.stderr, other+": written") {
		t.Fatalf("import: status %d\n%s", got.status, got.output())
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("plant.sysml is no longer a symlink: %v %v", info, err)
	}
	if text, _ := os.ReadFile(realPath); !strings.Contains(string(text), "Layout about Plant::Loop::pump") {
		t.Errorf("linked model not edited:\n%s", text)
	}
	if after, err := os.Stat(other); err != nil || !os.SameFile(before, after) || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("other.sysml rewritten though unchanged: %v %v", after, err)
	}
}

const importDiagramPortsModel = `package PumpStation {
	private import Views::*;
	private import OpenSysMLRenderings::*;
	part def Tank { port outlet; }
	part def Pump { port inlet; }
	part station {
		part tank : Tank;
		part pump : Pump;
		connect tank.outlet to pump.inlet;
	}
	view stationView {
		expose station;
		render asInterconnectionDiagram;
	}
}
`

// An untouched export of a view with ports imports and reports nothing; a port
// dragged along its owner is a notice, a resized owner a Layout, a re-route a Route.
func TestImportDiagramPortsRoundTripSilently(t *testing.T) {
	// The draw.io export is the grid's on every host.
	t.Setenv("OPENSYSML_DOT", "no-such-dot")
	binary := buildCLI(t)
	dir := t.TempDir()
	modelPath := filepath.Join(dir, "pumps.sysml")
	if err := os.WriteFile(modelPath, []byte(importDiagramPortsModel), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "station.drawio")
	got := runFiles(t, binary, []string{modelPath}, "-render", "PumpStation::stationView", "-render-form", "drawio", "-o", out)
	if got.status != exitHolds {
		t.Fatalf("export: exit status = %d\n%s", got.status, got.output())
	}
	exported, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(exported), `fqn="PumpStation::Tank::outlet"`) {
		t.Errorf("the export does not name the port by its declaration:\n%s", exported)
	}
	untouched := runFiles(t, binary, []string{modelPath}, "-import-diagram", out, "-dry-run")
	if untouched.status != exitHolds || !strings.Contains(untouched.stderr, "nothing to import") ||
		strings.Contains(untouched.stderr, "not in the rendering") || strings.Contains(untouched.stderr, "deleted from the file") {
		t.Fatalf("untouched export: status %d\n%s", untouched.status, untouched.output())
	}

	port := regexp.MustCompile(`(?s)(<object id="[^"]*" [^>]*fqn="PumpStation::Tank::outlet"[^>]*>.*?<mxGeometry x=")([^"]*)(")`)
	if port.FindStringSubmatch(string(exported)) == nil {
		t.Fatalf("no outlet port cell with a geometry:\n%s", exported)
	}
	movedPort := filepath.Join(dir, "moved-port.drawio")
	if err := os.WriteFile(movedPort, []byte(port.ReplaceAllString(string(exported), "${1}0.9${3}")), 0o600); err != nil {
		t.Fatal(err)
	}
	moved := runFiles(t, binary, []string{modelPath}, "-import-diagram", movedPort, "-dry-run")
	if moved.status != exitHolds || !strings.Contains(moved.stderr, "drawn on its owner's border") {
		t.Errorf("moved port: status %d\n%s", moved.status, moved.output())
	}

	tank := regexp.MustCompile(`(?s)(<object id="[^"]*" [^>]*fqn="PumpStation::station::tank"[^>]*>.*?<mxGeometry [^>]*width=")([^"]*)(")`)
	tm := tank.FindStringSubmatch(string(exported))
	if tm == nil {
		t.Fatalf("no tank cell with a width:\n%s", exported)
	}
	width, _ := strconv.ParseFloat(tm[2], 64)
	resizedTank := filepath.Join(dir, "resized.drawio")
	if err := os.WriteFile(resizedTank, []byte(tank.ReplaceAllString(string(exported), "${1}"+strconv.FormatFloat(width+60, 'f', -1, 64)+"${3}")), 0o600); err != nil {
		t.Fatal(err)
	}
	resized := runFiles(t, binary, []string{modelPath}, "-import-diagram", resizedTank, "-dry-run")
	if resized.status != exitHolds || !strings.Contains(resized.stdout, "Layout about PumpStation::station::tank") || strings.Contains(resized.stderr, "owner's border") {
		t.Errorf("resized owner: status %d\n%s", resized.status, resized.output())
	}

	bends := regexp.MustCompile(`(?s)(kind="connection".*?<mxPoint x=")([^"]*)(" y=")([^"]*)(".*?<mxPoint x=")([^"]*)(" y=")([^"]*)(")`)
	bm := bends.FindStringSubmatch(string(exported))
	if bm == nil {
		t.Fatalf("no connection with two waypoints:\n%s", exported)
	}
	rerouted := filepath.Join(dir, "rerouted.drawio")
	if err := os.WriteFile(rerouted, []byte(bends.ReplaceAllString(string(exported), "${1}${2}${3}300${5}${6}${7}${8}${9}")), 0o600); err != nil {
		t.Fatal(err)
	}
	wantRoute := fmt.Sprintf("DiagramLayout::Route { points = (%s, 300, %s, %s); }", bm[2], bm[6], bm[8])
	routed := runFiles(t, binary, []string{modelPath}, "-import-diagram", rerouted, "-dry-run")
	if routed.status != exitHolds || !strings.Contains(routed.stdout, "Route about connection") || !strings.Contains(routed.stdout, wantRoute) {
		t.Errorf("re-routed connection: status %d\n%s", routed.status, routed.output())
	}
}

// drawShapes adds a part and a line from the pump to it to the exported file, and deletes the spare.
func drawShapes(t *testing.T, file string) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	id := func(fqn string) string {
		m := regexp.MustCompile(`<object id="([^"]*)" [^>]*fqn="` + fqn + `"`).FindStringSubmatch(string(data))
		if m == nil {
			t.Fatalf("no %s cell in the export:\n%s", fqn, data)
		}
		return m[1]
	}
	loop, pump, spare := id("Plant::Loop"), id("Plant::Loop::pump"), id("Plant::Loop::spare")
	edited := regexp.MustCompile(`(?s)\s*<object id="`+spare+`".*?</object>`).ReplaceAllString(string(data), "")
	edited = regexp.MustCompile(`(?s)\s*<object id="[^"]*"[^>]*>\s*<mxCell [^>]*(source|target)="`+spare+`".*?</object>`).ReplaceAllString(edited, "")
	edited = strings.Replace(edited, "</root>", `<mxCell id="u1" value="«part» tank" style="rounded=1;html=1;" vertex="1" parent="`+loop+`"><mxGeometry x="300" y="90" width="80" height="40" as="geometry"/></mxCell>
<mxCell id="u2" value="feed" style="html=1;" edge="1" parent="1" source="`+pump+`" target="u1"><mxGeometry relative="1" as="geometry"/></mxCell>
</root>`, 1)
	if err := os.WriteFile(file, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestImportDiagramAuthorsTheModelOnlyWhenAsked(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	modelPath := filepath.Join(dir, "plant.sysml")
	if err := os.WriteFile(modelPath, []byte(importDiagramModel), 0o600); err != nil {
		t.Fatal(err)
	}
	file := exportDrawio(t, binary, dir, modelPath)
	drawShapes(t, file)

	// By default the drawn and deleted cells are reported and only the layout is planned.
	plain := runFiles(t, binary, []string{modelPath}, "-import-diagram", file, "-dry-run")
	if plain.status != exitHolds {
		t.Fatalf("exit status = %d\n%s", plain.status, plain.output())
	}
	for _, want := range []string{"cell u1 names no element", "cell u2 names no element", "Plant::Loop::spare was deleted from the file; the element stays in the model"} {
		if !strings.Contains(plain.stderr, want) {
			t.Errorf("stderr is missing %q:\n%s", want, plain.stderr)
		}
	}
	for _, unwanted := range []string{"part tank", "connection feed", "-\t\tpart spare : Pump;"} {
		if strings.Contains(plain.stdout, unwanted) {
			t.Errorf("a layout-only import plans %q:\n%s", unwanted, plain.stdout)
		}
	}

	got := runFiles(t, binary, []string{modelPath}, "-import-diagram", file, "-import-structure", "-dry-run")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d\n%s", got.status, got.output())
	}
	for _, want := range []string{
		"delete Plant::Loop::spare", "add part tank to Plant::Loop", "add connection feed from pump to tank in Plant::Loop",
		"--- a/" + modelPath, "-\t\tpart spare : Pump;", "+\t\tpart tank;", "+\t\tconnection feed connect pump to tank;",
	} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, got.stdout)
		}
	}
	if after, _ := os.ReadFile(modelPath); string(after) != importDiagramModel {
		t.Errorf("the dry run changed the model:\n%s", after)
	}

	written := runFiles(t, binary, []string{modelPath}, "-import-diagram", file, "-import-structure")
	if written.status != exitHolds || !strings.Contains(written.stderr, modelPath+": written") {
		t.Fatalf("import: status %d\n%s", written.status, written.output())
	}
	after, _ := os.ReadFile(modelPath)
	if !strings.Contains(string(after), "part tank;") || !strings.Contains(string(after), "connection feed connect pump to tank;") || strings.Contains(string(after), "spare") {
		t.Errorf("the written model:\n%s", after)
	}

	lone := runFiles(t, binary, []string{modelPath}, "-import-structure")
	if lone.status != 2 || !strings.Contains(lone.stderr, "-import-structure lets -import-diagram author the model") {
		t.Errorf("-import-structure alone: status %d\n%s", lone.status, lone.output())
	}
}

func TestImportDiagramDeletesNothingADepthCutExportLeftOut(t *testing.T) {
	// The draw.io export is the grid's on every host.
	t.Setenv("OPENSYSML_DOT", "no-such-dot")
	binary := buildCLI(t)
	dir := t.TempDir()
	modelPath := filepath.Join(dir, "plant.sysml")
	if err := os.WriteFile(modelPath, []byte(importDiagramModel), 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "loop.drawio")
	if got := runFiles(t, binary, []string{modelPath}, "-render", "Plant::loopView", "-render-form", "drawio", "-render-depth", "1", "-o", file); got.status != exitHolds {
		t.Fatalf("export: exit status = %d\n%s", got.status, got.output())
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `render="depth=1"`) {
		t.Fatalf("the export does not record its depth:\n%s", data)
	}
	// The spare is deleted from a file that was not exported the way the import renders the view.
	spare := regexp.MustCompile(`<object id="([^"]*)" [^>]*fqn="Plant::Loop::spare"`).FindStringSubmatch(string(data))
	if spare == nil {
		t.Fatalf("no spare cell in the export:\n%s", data)
	}
	edited := regexp.MustCompile(`(?s)\s*<object id="`+spare[1]+`".*?</object>`).ReplaceAllString(string(data), "")
	edited = regexp.MustCompile(`(?s)\s*<object id="[^"]*"[^>]*>\s*<mxCell [^>]*(source|target)="`+spare[1]+`".*?</object>`).ReplaceAllString(edited, "")
	if err := os.WriteFile(file, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	got := runFiles(t, binary, []string{modelPath}, "-import-diagram", file, "-import-structure", "-dry-run")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d\n%s", got.status, got.output())
	}
	if strings.Contains(got.stdout, "delete ") || strings.Contains(got.stdout, "-\t\tpart spare : Pump;") {
		t.Errorf("a depth-cut export deletes:\n%s", got.stdout)
	}
	for _, want := range []string{`the file was exported with "depth=1"`, "nothing is deleted", "Plant::Loop::spare was deleted from the file; the element stays in the model"} {
		if !strings.Contains(got.stderr, want) {
			t.Errorf("stderr is missing %q:\n%s", want, got.stderr)
		}
	}
}

func TestImportDiagramAuthorsInTheFileThatDeclaresTheOwner(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	const parts = "package Parts {\n\tpart def Pump;\n\tpart def Loop {\n\t\tpart pump : Pump;\n\t}\n}\n"
	const views = "package Plant {\n\tprivate import Views::*;\n\tprivate import OpenSysMLRenderings::*;\n\tview loopView {\n\t\texpose Parts::Loop;\n\t\trender asInterconnectionDiagram;\n\t}\n}\n"
	partsPath, viewsPath := filepath.Join(dir, "parts.sysml"), filepath.Join(dir, "views.sysml")
	for path, text := range map[string]string{partsPath: parts, viewsPath: views} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files := []string{partsPath, viewsPath}
	file := filepath.Join(dir, "loop.drawio")
	if got := runFiles(t, binary, files, "-render", "Plant::loopView", "-render-form", "drawio", "-o", file); got.status != exitHolds {
		t.Fatalf("export: exit status = %d\n%s", got.status, got.output())
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	loop := regexp.MustCompile(`<object id="([^"]*)" [^>]*fqn="Parts::Loop"`).FindStringSubmatch(string(data))
	if loop == nil {
		t.Fatalf("no Parts::Loop cell in the export:\n%s", data)
	}
	edited := strings.Replace(string(data), "</root>", `<mxCell id="u1" value="«part» tank" style="rounded=1;html=1;" vertex="1" parent="`+loop[1]+`"><mxGeometry x="300" y="90" width="80" height="40" as="geometry"/></mxCell>
</root>`, 1)
	if err := os.WriteFile(file, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}

	dry := runFiles(t, binary, files, "-import-diagram", file, "-import-structure", "-dry-run")
	if dry.status != exitHolds {
		t.Fatalf("dry run: exit status = %d\n%s", dry.status, dry.output())
	}
	for _, want := range []string{"add part tank to Parts::Loop", "--- a/" + partsPath, "+\t\tpart tank;"} {
		if !strings.Contains(dry.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, dry.output())
		}
	}
	written := runFiles(t, binary, files, "-import-diagram", file, "-import-structure")
	if written.status != exitHolds || !strings.Contains(written.stderr, partsPath+": written") {
		t.Fatalf("import: status %d\n%s", written.status, written.output())
	}
	if after, _ := os.ReadFile(partsPath); !strings.Contains(string(after), "\t\tpart tank;\n") {
		t.Errorf("parts.sysml does not declare the tank:\n%s", after)
	}
	if after, _ := os.ReadFile(viewsPath); strings.Contains(string(after), "part tank") {
		t.Errorf("the tank is declared beside the view:\n%s", after)
	}
}

func TestImportDiagramReadsARenamedEmptyPageByItsNameUnlessAuthoring(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	modelPath := filepath.Join(dir, "plant.sysml")
	model := strings.Replace(importDiagramModel, "\tview loopView {", "\tview otherView {\n\t\texpose Loop;\n\t}\n\tview loopView {", 1)
	if err := os.WriteFile(modelPath, []byte(model), 0o600); err != nil {
		t.Fatal(err)
	}
	file := exportDrawio(t, binary, dir, modelPath)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	emptied := regexp.MustCompile(`(?s)\s*<object id=.*?</object>`).ReplaceAllString(string(data), "")
	renamed := strings.Replace(emptied, `name="Plant::loopView"`, `name="Plant::otherView"`, 1)
	if renamed == emptied || strings.Contains(renamed, "fqn=") || !strings.Contains(renamed, "Plant::loopView") {
		t.Fatalf("the page is not emptied and renamed with its root cell still recording the view:\n%s", renamed)
	}
	if err := os.WriteFile(file, []byte(renamed), 0o600); err != nil {
		t.Fatal(err)
	}

	// A layout-only import reads the page as the view its name states: develop's output on this file, byte for byte.
	want := "✓ package Plant\n"
	for _, gone := range []string{"Plant::Loop", "Plant::Loop::pump", "Plant::Loop::spare", "composition Plant::Loop → Plant::Loop::pump", "composition Plant::Loop → Plant::Loop::spare"} {
		want += file + ": " + gone + " was deleted from the file; the element stays in the model\n"
	}
	want += file + ": nothing differs from the rendering of Plant::otherView; nothing to import\n"
	for _, args := range [][]string{{"-view", "Plant::otherView"}, {"-view", "Plant::otherView", "-dry-run"}, nil, {"-dry-run"}} {
		got := runFiles(t, binary, []string{modelPath}, append([]string{"-import-diagram", file}, args...)...)
		if got.status != exitHolds || got.stdout != "" || got.stderr != want {
			t.Errorf("%v: exit status = %d, stdout %q, stderr:\n%s\nwant exit 0, no stdout and stderr:\n%s", args, got.status, got.stdout, got.stderr, want)
		}
		if written, err := os.ReadFile(modelPath); err != nil || string(written) != model {
			t.Errorf("%v: the model is rewritten (error %v):\n%s", args, err, written)
		}
	}
	// An authoring import deletes what a page lacks, so it reads the page as the view it was exported from.
	got := runFiles(t, binary, []string{modelPath}, "-import-diagram", file, "-import-structure", "-dry-run", "-view", "Plant::otherView")
	if got.status != 2 || !strings.Contains(got.stderr, "no page of the file was rendered from Plant::otherView") {
		t.Errorf("authoring: exit status = %d\n%s", got.status, got.output())
	}
}

// drawnFromScratch is a file as draw.io saves a new diagram: one page named by draw.io, no cell the drawio form wrote.
const drawnFromScratch = `<mxfile host="app.diagrams.net"><diagram id="d1" name="Page-1"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/>
<mxCell id="a" value="«part» engine" style="rounded=0;html=1;" vertex="1" parent="1"><mxGeometry x="20" y="40" width="120" height="80" as="geometry"/></mxCell>
<mxCell id="b" value="part pump" style="rounded=0;html=1;" vertex="1" parent="1"><mxGeometry x="320" y="40" width="120" height="80" as="geometry"/></mxCell>
<mxCell id="c" value="«port» outlet" style="html=1;" vertex="1" parent="a"><mxGeometry x="110" y="30" width="10" height="10" as="geometry"/></mxCell>
<mxCell id="d" value="«port» inlet" style="html=1;" vertex="1" parent="b"><mxGeometry y="30" width="10" height="10" as="geometry"/></mxCell>
<mxCell id="e" value="«interface» fuel" style="html=1;" edge="1" parent="1" source="c" target="d"><mxGeometry relative="1" as="geometry"/></mxCell>
</root></mxGraphModel></diagram></mxfile>
`

func TestImportDiagramAuthorsAModelFromAFileDrawnFromScratch(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	const model = "package Rover {\n\tview structure {\n\t\texpose Rover::**;\n\t\trender Views::asInterconnectionDiagram;\n\t}\n\tview other {\n\t\texpose Rover::**;\n\t}\n}\n"
	modelPath := filepath.Join(dir, "rover.sysml")
	if err := os.WriteFile(modelPath, []byte(model), 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "sketch.drawio")
	if err := os.WriteFile(file, []byte(drawnFromScratch), 0o600); err != nil {
		t.Fatal(err)
	}

	// The page records no view, so the import is told which one it draws.
	got := runFiles(t, binary, []string{modelPath}, "-import-diagram", file, "-import-structure", "-view", "Rover::structure", "-dry-run")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d\n%s", got.status, got.output())
	}
	for _, want := range []string{
		"add part engine to Rover", "add port outlet to Rover::engine", "add interface fuel from engine.outlet to pump.inlet in Rover",
		"+\tpart engine {", "+\t\tport outlet;", "+\tinterface fuel connect engine.outlet to pump.inlet;",
	} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, got.stdout)
		}
	}
	if strings.Contains(got.stdout, "delete ") {
		t.Errorf("a page drawn from scratch deletes from the model:\n%s", got.stdout)
	}
	if after, _ := os.ReadFile(modelPath); string(after) != model {
		t.Errorf("the dry run changed the model:\n%s", after)
	}

	// Without the view the page is read by its name, and a layout-only import never takes it for the named view.
	for _, args := range [][]string{{"-import-structure"}, {"-view", "Rover::structure"}} {
		refused := runFiles(t, binary, []string{modelPath}, append([]string{"-import-diagram", file, "-dry-run"}, args...)...)
		if refused.status == exitHolds || refused.stdout != "" {
			t.Errorf("%v: exit status = %d, want the import refused\n%s", args, refused.status, refused.output())
		}
	}
}
