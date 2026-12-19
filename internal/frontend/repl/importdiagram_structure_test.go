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
	// The draw.io export is the grid's on every host.
	t.Setenv("OPENSYSML_DOT", "no-such-dot")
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

// A submission typed on one line is rewritten on that line: the shape goes to the plant's, its placement to the views'.
func TestImportDiagramEditsSubmissionsTypedOnOneLine(t *testing.T) {
	session := func() (*Session, string) {
		s := NewSession()
		for _, src := range []string{
			"package Plant { part def Pump; part def Tank; part def Loop { part pump : Pump; part tank : Tank; connection supply connect pump to tank; } }",
			"package PlantViews { private import Views::*; private import StandardViewDefinitions::*; view loopView : InterconnectionView { expose Plant::Loop; } }",
		} {
			if errs := errorDiagnostics(s.Submit(src).Diagnostics); len(errs) > 0 {
				t.Fatalf("model has errors: %v", errs)
			}
		}
		return s, run(t, s, "%render "+diagramView+" drawio")
	}
	submissions := func(s *Session, plant string) {
		t.Helper()
		if !strings.Contains(s.snippets[0].src, plant) || strings.Contains(s.snippets[0].src, "PlantViews") ||
			!strings.HasPrefix(s.snippets[1].src, "package PlantViews") || strings.Contains(s.snippets[1].src, "package Plant ") {
			t.Errorf("the submissions do not each keep their own package, the first with %q:\n%s", plant, s.text())
		}
	}
	t.Run("structure", func(t *testing.T) {
		s, drawn := session()
		path := writeData(t, "add.drawio", drawDiagramShape(t, drawn, "Plant::Loop", "u1", "«part» valve"))
		before := s.text()
		wants(t, run(t, s, "%import-diagram "+path+" structure dry-run"), "dry run: would import", "add part valve to Plant::Loop")
		if s.text() != before {
			t.Fatalf("a dry run changed the session:\n%s", s.text())
		}
		wants(t, run(t, s, "%import-diagram "+path+" structure"), "✓ imported", "add part valve to Plant::Loop")
		submissions(s, "part valve;")
		if again := run(t, s, "%render "+diagramView+" drawio"); !strings.Contains(again, `fqn="Plant::Loop::valve"`) {
			t.Errorf("the view draws no valve after the import:\n%s", again)
		}
	})
	t.Run("rename and move", func(t *testing.T) {
		s, drawn := session()
		edited := relabelDiagramCell(t, moveDiagramCell(t, drawn, "Plant::Loop::tank"), "Plant::Loop::pump", "pump", "motor")
		wants(t, run(t, s, "%import-diagram "+writeData(t, "renamed.drawio", edited)), "✓ imported 4 edits into "+diagramView, "Rename Plant::Loop::pump to motor")
		submissions(s, "part motor : Pump;")
	})
}

// TestImportDiagramInlineKeepsSubmissionsWhole covers placements written inside two adjacent one-line
// submissions: each submission keeps its own closing braces, though the first grows by several lines.
func TestImportDiagramInlineKeepsSubmissionsWhole(t *testing.T) {
	for _, mode := range []string{"inline", "structure inline"} {
		t.Run(mode, func(t *testing.T) {
			s := NewSession()
			sources := []string{
				"package A { part def Pump; part def Loop { part pump : Pump; } }",
				"package B { part def Rig { part tank : A::Pump; } }",
				"package PlantViews { private import Views::*; private import StandardViewDefinitions::*; view loopView : InterconnectionView { expose A::Loop; expose B::Rig; } }",
			}
			for _, src := range sources {
				if errs := errorDiagnostics(s.Submit(src).Diagnostics); len(errs) > 0 {
					t.Fatalf("model has errors: %v", errs)
				}
			}
			drawn := run(t, s, "%render "+diagramView+" drawio")
			path := writeData(t, "moved.drawio", moveDiagramCell(t, moveDiagramCell(t, drawn, "B::Rig::tank"), "A::Loop::pump"))
			before := s.text()
			wants(t, run(t, s, "%import-diagram "+path+" "+mode+" dry-run"), "dry run: would import 4 edits")
			if s.text() != before {
				t.Fatalf("a dry run changed the session:\n%s", s.text())
			}
			wants(t, run(t, s, "%import-diagram "+path+" "+mode), "✓ imported 4 edits into "+diagramView)
			for i, name := range []string{"package A ", "package B ", "package PlantViews "} {
				src := s.snippets[i].src
				if !strings.HasPrefix(src, name) || !strings.HasSuffix(src, "}") || strings.Count(src, "{") != strings.Count(src, "}") {
					t.Errorf("submission %d is not the whole of %s:\n%s", i+1, name, src)
				}
			}
			if !strings.Contains(s.snippets[0].src, "@DiagramLayout::Layout") || !strings.Contains(s.snippets[1].src, "@DiagramLayout::Layout") ||
				s.snippets[2].src != sources[2] {
				t.Errorf("the placements are not each in the submission of the part they place:\n%s", s.text())
			}
		})
	}
}
