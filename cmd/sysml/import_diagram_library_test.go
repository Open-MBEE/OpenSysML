package main

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const libraryModel = "package Rover {\n\tview structure {\n\t\texpose Rover::**;\n\t\trender Views::asInterconnectionDiagram;\n\t}\n\tstate def Drive;\n}\n"

var libraryObject = regexp.MustCompile(`<object.*</object>`)

// libraryShapes are the shapes -drawio-library prints, by kind, as the cells draw.io drops on a page.
func libraryShapes(t *testing.T, binary string) map[string]string {
	t.Helper()
	got := runFiles(t, binary, nil, "-drawio-library")
	if got.status != 0 {
		t.Fatalf("-drawio-library: exit status %d\n%s", got.status, got.output())
	}
	var doc struct {
		XMLName xml.Name `xml:"mxlibrary"`
		Text    string   `xml:",chardata"`
	}
	if err := xml.Unmarshal([]byte(got.stdout), &doc); err != nil {
		t.Fatal(err)
	}
	var entries []struct{ XML, Title string }
	if err := json.Unmarshal([]byte(doc.Text), &entries); err != nil {
		t.Fatal(err)
	}
	shapes := map[string]string{}
	for _, entry := range entries {
		shapes[entry.Title] = libraryObject.FindString(entry.XML)
	}
	return shapes
}

// dropped is a library shape as a cell of a page: its own id, a new label when one is given, and its parent.
func dropped(t *testing.T, shape, id, label, parent string, ends ...string) string {
	t.Helper()
	if shape == "" {
		t.Fatalf("the library has no shape for cell %s", id)
	}
	cell := strings.Replace(shape, `id="2"`, `id="`+id+`"`, 1)
	if label != "" {
		cell = regexp.MustCompile(`label="[^"]*"`).ReplaceAllString(cell, `label="`+label+`"`)
	}
	cell = strings.Replace(cell, `parent="1"`, `parent="`+parent+`"`, 1)
	if len(ends) == 2 {
		cell = strings.Replace(cell, `edge="1"`, `edge="1" source="`+ends[0]+`" target="`+ends[1]+`"`, 1)
	}
	return cell
}

func libraryPage(cells ...string) string {
	return `<mxfile><diagram id="d" name="Page-1"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/>` +
		strings.Join(cells, "") + `</root></mxGraphModel></diagram></mxfile>`
}

func importLibraryPage(t *testing.T, binary, page string) runOutcome {
	t.Helper()
	dir := t.TempDir()
	modelPath := filepath.Join(dir, "rover.sysml")
	if err := os.WriteFile(modelPath, []byte(libraryModel), 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "sketch.drawio")
	if err := os.WriteFile(file, []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	return runFiles(t, binary, []string{modelPath}, "-import-diagram", file, "-import-structure", "-view", "Rover::structure", "-dry-run")
}

// Every shape of the library, dropped as it is, declares an element of its kind: the library offers nothing
// the model editor refuses.
func TestImportDiagramDeclaresEveryShapeOfTheLibrary(t *testing.T) {
	binary := buildCLI(t)
	shapes := libraryShapes(t, binary)
	var cells, want []string
	for kind, shape := range shapes {
		if strings.Contains(shape, `edge="1"`) {
			continue
		}
		parent := "1"
		if kind == "port" {
			parent = "spart"
		}
		cells = append(cells, dropped(t, shape, "s"+kind, "", parent))
		want = append(want, "add "+kind+" ")
	}
	// A second of each end, so that every line has two elements to join.
	cells = append(cells,
		dropped(t, shapes["part"], "part2", "part2", "1"), dropped(t, shapes["port"], "port2", "port2", "part2"),
		dropped(t, shapes["action"], "action2", "action2", "1"),
		dropped(t, shapes["state"], "on", "on", "sstate def"), dropped(t, shapes["state"], "off", "off", "sstate def"))
	for kind, shape := range shapes {
		if !strings.Contains(shape, `edge="1"`) {
			continue
		}
		ends := []string{"sport", "port2"}
		switch kind {
		case "succession":
			ends = []string{"saction", "action2"}
		case "transition":
			ends = []string{"on", "off"}
		}
		cells = append(cells, dropped(t, shape, "l"+kind, "", "1", ends...))
		want = append(want, "add "+kind+" from ")
	}
	if len(want) < 20 {
		t.Fatalf("the library has %d shapes", len(want))
	}
	got := importLibraryPage(t, binary, libraryPage(cells...))
	if got.status != exitHolds {
		t.Fatalf("exit status = %d\n%s", got.status, got.output())
	}
	for _, line := range want {
		if !strings.Contains(got.stdout, line) {
			t.Errorf("stdout is missing %q:\n%s", line, got.stdout)
		}
	}
	if strings.Contains(got.output(), "not imported") {
		t.Errorf("a shape of the library is not imported:\n%s", got.output())
	}
}

// The stamp is the kind however the label is retyped; a label that states a kind of its own is taken at its
// word, and a shape left without a name is reported, not guessed.
func TestImportDiagramReadsTheKindFromTheStamp(t *testing.T) {
	binary := buildCLI(t)
	shapes := libraryShapes(t, binary)
	got := importLibraryPage(t, binary, libraryPage(
		dropped(t, shapes["part def"], "a", "Wheel", "1"),
		dropped(t, shapes["part"], "b", "«item» cargo", "1"),
		dropped(t, shapes["part"], "c", "front", "1"), dropped(t, shapes["port"], "d", "hub", "c"),
		dropped(t, shapes["part"], "e", "rear", "1"), dropped(t, shapes["port"], "f", "hub", "e"),
		dropped(t, shapes["interface"], "g", "axle", "1", "d", "f"),
		`<object id="h" label="" kind="part"><mxCell style="html=0;" vertex="1" parent="1"><mxGeometry width="80" height="40" as="geometry"/></mxCell></object>`,
		`<mxCell id="i" value="Chassis" style="html=0;" vertex="1" parent="1"><mxGeometry width="80" height="40" as="geometry"/></mxCell>`,
	))
	if got.status != exitHolds {
		t.Fatalf("exit status = %d\n%s", got.status, got.output())
	}
	for _, want := range []string{
		"add part def Wheel to Rover", "add item cargo to Rover", "add port hub to Rover::front",
		"add interface axle from front.hub to rear.hub in Rover", "+\tpart def Wheel;", "+\tinterface axle connect front.hub to rear.hub;",
	} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, got.stdout)
		}
	}
	for _, want := range []string{
		"cell h: a part shape of the library is imported once its label names the element",
		`cell i ("Chassis"): a shape is imported as an element when it is one of the OpenSysML shape library`,
	} {
		if !strings.Contains(got.output(), want) {
			t.Errorf("output is missing %q:\n%s", want, got.output())
		}
	}
}

// A library shape's label is its element's name, so one of several words is one name, written in quotes;
// leading keywords still state a kind, and a label that writes more than a name is reported as such.
func TestImportDiagramNamesALibraryShapeByItsWholeLabel(t *testing.T) {
	binary := buildCLI(t)
	shapes := libraryShapes(t, binary)
	got := importLibraryPage(t, binary, libraryPage(
		dropped(t, shapes["part def"], "a", "Wheel", "1"),
		dropped(t, shapes["part def"], "b", "Front Wheel", "1"),
		dropped(t, shapes["part"], "c", "item spare tyre", "1"),
		dropped(t, shapes["part"], "d", "4x4 drive-train", "1"),
		dropped(t, shapes["part"], "e", "engine : Engine", "1"),
		dropped(t, shapes["part"], "l", "piston", "e"),
		dropped(t, shapes["part"], "m", "engine redefines baseEngine", "1"),
		dropped(t, shapes["part"], "f", "front", "1"), dropped(t, shapes["port"], "g", "hub", "f"),
		dropped(t, shapes["part"], "h", "rear", "1"), dropped(t, shapes["port"], "i", "hub", "h"),
		dropped(t, shapes["connection"], "j", "main bus", "1", "g", "i"),
		`<object id="k" label="" kind="item"><mxCell style="html=0;" vertex="1" parent="1"><mxGeometry width="80" height="40" as="geometry"/></mxCell></object>`,
	))
	if got.status != exitHolds {
		t.Fatalf("exit status = %d\n%s", got.status, got.output())
	}
	for _, want := range []string{
		"add part def Wheel to Rover", "add part def 'Front Wheel' to Rover", "add item 'spare tyre' to Rover",
		"add part '4x4 drive-train' to Rover", "add connection 'main bus' from front.hub to rear.hub in Rover",
		"+\tpart def 'Front Wheel';", "+\tconnection 'main bus' connect front.hub to rear.hub;",
		`cell e ("engine : Engine"): the label of a part shape of the library is the element's name, of letters, digits, "_" and "-"; a type, multiplicity, relationship or value is written in the model, so the shape is not imported`,
		`cell m ("engine redefines baseEngine"): the label of a part shape`,
		"cell l (part piston): it is drawn inside cell e, which is not imported, so neither is this shape",
		"cell k: an item shape of the library is imported once its label names the element; this one is not imported",
	} {
		if !strings.Contains(got.output(), want) {
			t.Errorf("output is missing %q:\n%s", want, got.output())
		}
	}
	for _, unwanted := range []string{"is not legal", "adds nothing", "cell k names no element", "cell e names no element", "cell l names no element", "piston to", "redefines baseEngine'"} {
		if strings.Contains(got.output(), unwanted) {
			t.Errorf("output holds %q:\n%s", unwanted, got.output())
		}
	}
}

// A renamed copy inside a library shape that is not imported is not imported either, and a line drawn to it
// joins nothing: it is not the element the copy was made from.
func TestImportDiagramJoinsNoLineToACopyThatIsNotImported(t *testing.T) {
	binary := buildCLI(t)
	shapes := libraryShapes(t, binary)
	dir := t.TempDir()
	modelPath := filepath.Join(dir, "rover.sysml")
	model := "package Rover {\n\tview structure {\n\t\texpose Rover::**;\n\t\trender Views::asInterconnectionDiagram;\n\t}\n\tpart engine;\n\tpart pump;\n}\n"
	if err := os.WriteFile(modelPath, []byte(model), 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "rover.drawio")
	if got := runFiles(t, binary, []string{modelPath}, "-render", "Rover::structure", "-render-form", "drawio", "-o", file); got.status != exitHolds {
		t.Fatalf("render: exit status %d\n%s", got.status, got.output())
	}
	exported, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	engine := regexp.MustCompile(`(?s)<object id="([^"]+)"[^>]*fqn="Rover::engine".*?</object>`).FindSubmatch(exported)
	pump := regexp.MustCompile(`<object id="([^"]+)"[^>]*fqn="Rover::pump"`).FindSubmatch(exported)
	if engine == nil || pump == nil {
		t.Fatalf("the export draws no engine or pump:\n%s", exported)
	}
	copied := strings.Replace(string(engine[0]), `id="`+string(engine[1])+`"`, `id="copy"`, 1)
	copied = regexp.MustCompile(`label="[^"]*"`).ReplaceAllString(copied, `label="motor"`)
	copied = regexp.MustCompile(`parent="[^"]*"`).ReplaceAllString(copied, `parent="held"`)
	page := strings.Replace(string(exported), "</root>",
		dropped(t, shapes["part"], "held", "tank : Tank", "1")+copied+dropped(t, shapes["connection"], "line", "feed", "1", string(pump[1]), "copy")+"</root>", 1)
	if err := os.WriteFile(file, []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	got := runFiles(t, binary, []string{modelPath}, "-import-diagram", file, "-import-structure", "-view", "Rover::structure", "-dry-run")
	for _, want := range []string{
		"cell copy (part motor): it is drawn inside cell held, which is not imported, so neither is this shape",
		"cell line: a line is imported when both its ends are attached to elements; this one is not imported",
	} {
		if !strings.Contains(got.output(), want) {
			t.Errorf("output is missing %q:\n%s", want, got.output())
		}
	}
	for _, unwanted := range []string{"add connection", "connect pump to engine", "add part motor"} {
		if strings.Contains(got.output(), unwanted) {
			t.Errorf("output holds %q:\n%s", unwanted, got.output())
		}
	}
}
