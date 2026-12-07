package repl

import (
	"regexp"
	"strings"
	"testing"
)

// drawDiagramShape draws a shape in the cell of the element owner, as draw.io saves one added there.
func drawDiagramShape(t *testing.T, document, owner, id, label string) string {
	t.Helper()
	cell := regexp.MustCompile(`<object id="([^"]*)" [^>]*fqn="` + regexp.QuoteMeta(owner) + `"`).FindStringSubmatch(document)
	if cell == nil {
		t.Fatalf("no cell of %s in the export:\n%s", owner, document)
	}
	return strings.Replace(document, "</root>", `<mxCell id="`+id+`" value="`+label+`" style="rounded=1;html=1;" vertex="1" parent="`+cell[1]+
		`"><mxGeometry x="300" y="90" width="80" height="40" as="geometry"/></mxCell></root>`, 1)
}

func TestImportDiagramAuthorsTheSessionOnlyWithStructure(t *testing.T) {
	s, drawn := diagramSession(t)
	path := writeData(t, "loop.drawio", drawDiagramShape(t, drawn, "Plant::Loop", "u1", "«part» valve"))
	before := s.text()
	wants(t, run(t, s, "%import-diagram "+path), "nothing to import", "cell u1 names no element; it is not imported")
	planned := run(t, s, "%import-diagram "+path+" structure dry-run")
	wants(t, planned, "dry run: would import", "add part valve to Plant::Loop", "Layout about Plant::Loop::valve", "the model is unchanged")
	if s.text() != before {
		t.Fatalf("a layout-only import or a dry run changed the session:\n%s", s.text())
	}
	wants(t, run(t, s, "%import-diagram "+path+" structure"), "✓ imported", "add part valve to Plant::Loop")
	if !strings.Contains(s.snippets[0].src, "part valve;") || strings.Contains(s.snippets[1].src, "part valve;") {
		t.Errorf("the valve is not declared in the plant's submission:\n%s", s.text())
	}
	if again := run(t, s, "%render "+diagramView+" drawio"); !strings.Contains(again, `fqn="Plant::Loop::valve"`) {
		t.Errorf("the view draws no valve after the import:\n%s", again)
	}
}

func TestImportDiagramWithStructureDeletesFromLoadedFiles(t *testing.T) {
	s := NewSession()
	plant, views := writeData(t, "plant.sysml", diagramPlant+"\n"), writeData(t, "views.sysml", diagramPlantViews+"\n")
	if got := run(t, s, "%load "+plant+" "+views); strings.Contains(got, errPrefix) {
		t.Fatalf("load: %s", got)
	}
	drawn := run(t, s, "%render "+diagramView+" drawio")
	line := regexp.MustCompile(`(?s)<object id="[^"]*" [^>]*kind="connection"[^>]*>.*?</object>`)
	if !line.MatchString(drawn) {
		t.Fatalf("no connection in the export:\n%s", drawn)
	}
	path := writeData(t, "loop.drawio", line.ReplaceAllString(drawn, ""))
	wants(t, run(t, s, "%import-diagram "+path), "nothing to import", "the element stays in the model")
	wants(t, run(t, s, "%import-diagram "+path+" structure"), "✓ imported 1 edit into "+diagramView, "delete Plant::Loop::supply")
	if text := s.text(); strings.Contains(text, "connection supply") || !strings.Contains(text, "part pump : Pump;") {
		t.Errorf("the session keeps the connection or lost a part:\n%s", text)
	}
}

// What was typed at the prompt has no file, and a cell deleted from its view still deletes it.
func TestImportDiagramWithStructureDeletesWhatWasTyped(t *testing.T) {
	s, drawn := diagramSession(t)
	line := regexp.MustCompile(`(?s)<object id="[^"]*" [^>]*kind="connection"[^>]*>.*?</object>`)
	if !line.MatchString(drawn) {
		t.Fatalf("no connection in the export:\n%s", drawn)
	}
	path := writeData(t, "loop.drawio", line.ReplaceAllString(drawn, ""))
	wants(t, run(t, s, "%import-diagram "+path+" structure"), "✓ imported 1 edit into "+diagramView, "delete Plant::Loop::supply")
	if text := s.text(); strings.Contains(text, "connection supply") || !strings.Contains(text, "part pump : Pump;") {
		t.Errorf("the session keeps the connection or lost a part:\n%s", text)
	}
}

// An inherited member is exported under the name the import reads it by, so moving it places it.
func TestImportDiagramPlacesAnInheritedMemberThatWasTyped(t *testing.T) {
	s := NewSession()
	for _, src := range []string{
		"package Plant {\n\tpart def Pump;\n\tpart def Base { part pump : Pump; }\n\tpart def Loop :> Base { part tank; }\n}",
		"package PlantViews {\n\tprivate import Views::*;\n\tprivate import StandardViewDefinitions::*;\n\tview loopView : InterconnectionView { expose Plant::Loop; }\n}",
	} {
		if errs := errorDiagnostics(s.Submit(src).Diagnostics); len(errs) > 0 {
			t.Fatalf("model has errors: %v", errs)
		}
	}
	path := writeData(t, "loop.drawio", moveDiagramCell(t, run(t, s, "%render "+diagramView+" drawio"), "Plant::Base::pump"))
	for _, mode := range []string{"", " structure"} {
		got := run(t, s, "%import-diagram "+path+mode+" dry-run")
		wants(t, got, "dry run: would import", "Layout about Plant::Loop::pump")
		if strings.Contains(got, "not imported") || strings.Contains(got, "was deleted") {
			t.Errorf("%q left the moved pump alone:\n%s", mode, got)
		}
	}
}

// What was typed is one document of every submission, so a cell links the line counted from the first.
func TestRenderDrawioLinksTheSessionLineOfALaterSubmission(t *testing.T) {
	s := NewSession()
	for _, src := range []string{"package Spare {\n\tpart def Valve;\n}", diagramPlant, diagramPlantViews} {
		if errs := errorDiagnostics(s.Submit(src).Diagnostics); len(errs) > 0 {
			t.Fatalf("model has errors: %v", errs)
		}
	}
	drawn := run(t, s, "%render "+diagramView+" drawio")
	if !strings.Contains(drawn, `fqn="Plant::Loop" kind="part def" view="PlantViews::loopView" render="depth=0" link="&lt;repl&gt;:7"`) {
		t.Errorf("the loop is declared on line 7 of the session, which its cell does not link:\n%s", drawn)
	}
}
