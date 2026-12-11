package view

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const committedDrawioLibrary = "../../../editors/drawio/OpenSysML.xml"

// libraryEntries reads a library file the way draw.io does: a JSON list as the text of <mxlibrary>.
func libraryEntries(t *testing.T, library string) []struct {
	XML, Title string
	W, H       int
} {
	t.Helper()
	var doc struct {
		XMLName xml.Name `xml:"mxlibrary"`
		Text    string   `xml:",chardata"`
	}
	if err := xml.Unmarshal([]byte(library), &doc); err != nil {
		t.Fatalf("the library is no XML document: %v", err)
	}
	var entries []struct {
		XML, Title string
		W, H       int
	}
	if err := json.Unmarshal([]byte(doc.Text), &entries); err != nil {
		t.Fatalf("the library's text is no JSON list: %v", err)
	}
	return entries
}

var libraryObject = regexp.MustCompile(`<object.*</object>`)

func TestDrawioLibraryCommittedFileIsCurrent(t *testing.T) {
	got := DrawioLibrary()
	if *update {
		if err := os.MkdirAll(filepath.Dir(committedDrawioLibrary), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(committedDrawioLibrary, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(committedDrawioLibrary)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Errorf("%s is not what DrawioLibrary writes; regenerate it with -update", committedDrawioLibrary)
	}
}

// Every shape dropped on a page is read as a stamp: no exported cell, no view, and the kind kept for the import.
func TestDrawioLibraryShapesAreReadAsStamps(t *testing.T) {
	shapes := DrawioLibraryShapes()
	entries := libraryEntries(t, DrawioLibrary())
	if len(entries) != len(shapes) || len(entries) == 0 {
		t.Fatalf("%d entries for %d shapes", len(entries), len(shapes))
	}
	var page strings.Builder
	page.WriteString(`<mxfile><diagram id="p" name="Page-1"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/>`)
	for i, entry := range entries {
		if entry.Title != shapes[i].Kind || entry.W <= 0 {
			t.Errorf("entry %d is titled %q, %d wide; want %q", i, entry.Title, entry.W, shapes[i].Kind)
		}
		// A box takes what is dropped inside it as its child, which is how the import reads an owner.
		box := !shapes[i].Line && !isPortKind(shapes[i].Kind)
		if strings.Contains(entry.XML, "container=1;collapsible=0;") != box {
			t.Errorf("%s: container = %v, want %v", shapes[i].Kind, !box, box)
		}
		page.WriteString(strings.Replace(libraryObject.FindString(entry.XML), `id="2"`, `id="s`+shapes[i].Kind+`"`, 1))
	}
	page.WriteString(`</root></mxGraphModel></diagram></mxfile>`)
	file, err := ReadDrawioAuthoring([]byte(page.String()), "Rover::structure")
	if err != nil {
		t.Fatalf("a page of the library's shapes: %v", err)
	}
	if file.View != "Rover::structure" || file.Render != "" {
		t.Errorf("read as view %q rendered with %q, want a page drawn from scratch", file.View, file.Render)
	}
	for _, shape := range shapes {
		cell := file.Cell("s" + shape.Kind)
		if cell == nil || cell.Stamp != shape.Kind || cell.Kind != "" || cell.Edge != shape.Line || cell.Vertex == shape.Line {
			t.Errorf("%s: read as %+v", shape.Kind, cell)
			continue
		}
		kind, name, ok := drawioDeclaration(drawioText(cell.Label, cell.Style))
		if !ok || (name == "") != shape.Line || (kind != "" && kind != shape.Kind) {
			t.Errorf("%s: its label %q declares %q %q (%v)", shape.Kind, cell.Label, kind, name, ok)
		}
	}
}

// An exported cell keeps its kind: only an object with neither element nor view is a stamp.
func TestDrawioStampIsNotReadOnAnExportedCell(t *testing.T) {
	cell := func(attrs string) string {
		return `<object id="a" label="x" kind="part" ` + attrs + `><mxCell style="html=0;" vertex="1" parent="1"><mxGeometry width="80" height="40" as="geometry"/></mxCell></object>`
	}
	for attrs, stamp := range map[string]string{``: "part", `fqn="P::x" view="P::v"`: "", `view="P::v"`: ""} {
		data := `<mxfile><diagram id="p" name="P::v"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/>` + cell(attrs) + `</root></mxGraphModel></diagram></mxfile>`
		file, err := ReadDrawioAuthoring([]byte(data), "P::v")
		if err != nil {
			t.Fatalf("%q: %v", attrs, err)
		}
		if got := file.Cell("a"); got.Stamp != stamp || (got.Kind == "") != (stamp != "") {
			t.Errorf("%q: stamp %q kind %q, want stamp %q", attrs, got.Stamp, got.Kind, stamp)
		}
	}
}

// A stamped label is a name whatever its words, after any keywords that state a kind of their own.
func TestDrawioStampedLabelIsTheName(t *testing.T) {
	for label, want := range map[string][2]string{
		"Wheel":                       {"part def", "Wheel"},
		"Front Wheel":                 {"part def", "'Front Wheel'"},
		"'Front Wheel'":               {"part def", "'Front Wheel'"},
		"item spare tyre":             {"item", "'spare tyre'"},
		"ref part cargo":              {"ref part", "cargo"},
		"part":                        {"part def", "'part'"},
		"4x4":                         {"part def", "'4x4'"},
		"«item def» Cargo":            {"item def", "Cargo"},
		"«item def»":                  {"item def", ""},
		"":                            {"part def", ""},
		"engine redefines baseEngine": {},
		"Front part":                  {"part def", "'Front part'"},
		"engine typed by Engine":      {},
		"stand by":                    {"part def", "'stand by'"},
		"class Wheel":                 {"class", "Wheel"},
		"inverse kinematics":          {"part def", "'inverse kinematics'"},
		"private key":                 {"part def", "'private key'"},
		"two disjoint regions":        {"part def", "'two disjoint regions'"},
		"a disjoint from b":           {},
		"end stop":                    {"part def", "'end stop'"},
		"in tray":                     {"part def", "'in tray'"},
		"first stage":                 {"part def", "'first stage'"},
		"redefines engine":            {},
		"connect engine to pump":      {},
		"from engine to pump":         {},
		"first start then stop":       {},
		"allocate load to motor":      {},
		"then stop":                   {},
		"then":                        {"part def", "'then'"},
		"connect four":                {"part def", "'connect four'"},
		"pump to engine":              {"part def", "'pump to engine'"},
		"disjoint from x":             {},
		"redefines":                   {"part def", "'redefines'"},
		"abstract part def Base":      {"abstract part def", "Base"},
		"use case":                    {"part def", "'use case'"},
		"engine : Engine":             {},
		"wheels[4]":                   {},
		"«item» two words":            {"item", "'two words'"},
		"«item two words":             {},
		"it's":                        {},
	} {
		kind, name, ok := drawioStamped(label, "part def")
		if ok != (want != [2]string{}) || kind != want[0] || name != want[1] {
			t.Errorf("%q declares %q %q (%v), want %q %q", label, kind, name, ok, want[0], want[1])
		}
	}
}
