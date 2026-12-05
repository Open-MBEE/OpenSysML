package repl

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const diagramPlant = `package Plant {
	part def Pump;
	part def Tank;
	part def Loop {
		part pump : Pump;
		part tank : Tank;
		connection supply connect pump to tank;
	}
}`

const diagramPlantViews = `package PlantViews {
	private import Views::*;
	private import StandardViewDefinitions::*;

	view loopView : InterconnectionView {
		expose Plant::Loop;
	}
}`

const diagramView = "PlantViews::loopView"

// diagramSession declares the plant and its view as two submissions, so an
// import that renames and places rewrites two snippets.
func diagramSession(t *testing.T) (*Session, string) {
	t.Helper()
	s := NewSession()
	for _, src := range []string{diagramPlant, diagramPlantViews} {
		if errs := errorDiagnostics(s.Submit(src).Diagnostics); len(errs) > 0 {
			t.Fatalf("model has errors: %v", errs)
		}
	}
	drawn := run(t, s, "%render "+diagramView+" drawio")
	if !strings.Contains(drawn, "<mxfile") {
		t.Fatalf("no draw.io export:\n%s", drawn)
	}
	return s, drawn
}

func moveDiagramCell(t *testing.T, document, fqn string) string {
	t.Helper()
	cell := regexp.MustCompile(`(?s)(<object id="[^"]*" [^>]*fqn="` + regexp.QuoteMeta(fqn) + `"[^>]*>.*?<mxGeometry x="[^"]*" y=")([^"]*)(")`)
	m := cell.FindStringSubmatch(document)
	if m == nil {
		t.Fatalf("no cell of %s in the export:\n%s", fqn, document)
	}
	y, _ := strconv.ParseFloat(m[2], 64)
	return cell.ReplaceAllString(document, "${1}"+strconv.FormatFloat(y+70, 'f', -1, 64)+"${3}")
}

func relabelDiagramCell(t *testing.T, document, fqn, from, to string) string {
	t.Helper()
	cell := regexp.MustCompile(`<object id="[^"]*" [^>]*fqn="` + regexp.QuoteMeta(fqn) + `"[^>]*>`)
	tag := cell.FindString(document)
	if tag == "" || !strings.Contains(tag, from) {
		t.Fatalf("no cell of %s labelled %q in the export:\n%s", fqn, from, document)
	}
	return strings.Replace(document, tag, strings.Replace(tag, from, to, 1), 1)
}

func TestImportDiagramUntouchedExportImportsNothing(t *testing.T) {
	s, drawn := diagramSession(t)
	before := s.text()
	got := run(t, s, "%import-diagram "+writeData(t, "loop.drawio", drawn))
	wants(t, got, "nothing differs from the rendering of "+diagramView, "nothing to import")
	if s.text() != before {
		t.Errorf("an untouched export changed the session:\n%s", s.text())
	}
}

func TestImportDiagramWritesMovesAndRenamesAcrossSnippets(t *testing.T) {
	s, drawn := diagramSession(t)
	edited := relabelDiagramCell(t, moveDiagramCell(t, drawn, "Plant::Loop::tank"), "Plant::Loop::pump", "pump", "feedPump")
	path := writeData(t, "loop.drawio", edited)

	before := s.text()
	planned := run(t, s, "%import-diagram "+path+" dry-run")
	wants(t, planned, "dry run: would import 4 edits into "+diagramView, "the model is unchanged",
		"Rename Plant::Loop::pump to feedPump", "Layout about Plant::Loop::tank")
	if s.text() != before {
		t.Fatalf("a dry run changed the session:\n%s", s.text())
	}

	got := run(t, s, "%import-diagram "+path)
	wants(t, got, "✓ imported 4 edits into "+diagramView, "Rename Plant::Loop::pump to feedPump")
	text := s.text()
	for _, want := range []string{"part feedPump : Pump;", "connect feedPump to tank;", "DiagramLayout"} {
		if !strings.Contains(text, want) {
			t.Errorf("the session lacks %q after the import:\n%s", want, text)
		}
	}
	if len(s.snippets) != 2 || !strings.HasPrefix(s.snippets[0].src, "package Plant {") || !strings.HasPrefix(s.snippets[1].src, "package PlantViews {") {
		t.Errorf("the import moved text between the submissions: %q", s.text())
	}
	if strings.Contains(s.snippets[0].src, "DiagramLayout") || strings.Contains(s.snippets[1].src, "feedPump : Pump") {
		t.Errorf("an edit landed in the wrong submission:\n%s", text)
	}
	// The edited file is the new rendering's own: importing it again finds nothing left.
	wants(t, run(t, s, "%import-diagram "+writeData(t, "again.drawio", run(t, s, "%render "+diagramView+" drawio"))), "nothing to import")
}

func TestImportDiagramInlinePlacesOnTheElement(t *testing.T) {
	s, drawn := diagramSession(t)
	path := writeData(t, "loop.drawio", moveDiagramCell(t, drawn, "Plant::Loop::tank"))
	wants(t, run(t, s, "%import-diagram "+path+" inline"), "✓ imported 3 edits into "+diagramView)
	if !strings.Contains(s.snippets[0].src, "DiagramLayout") {
		t.Errorf("inline did not place the layout on the element:\n%s", s.text())
	}
}

func TestImportDiagramReportsARefusedRenameAndImportsTheRest(t *testing.T) {
	s, drawn := diagramSession(t)
	edited := relabelDiagramCell(t, moveDiagramCell(t, drawn, "Plant::Loop::tank"), "Plant::Loop::pump", "pump", "tank")
	got := run(t, s, "%import-diagram "+writeData(t, "loop.drawio", edited))
	wants(t, got, "✓ imported 3 edits into "+diagramView, `Plant::Loop::pump: not renamed to "tank"`)
	if !strings.Contains(s.text(), "part pump : Pump;") {
		t.Errorf("the refused rename was applied:\n%s", s.text())
	}
}

func TestImportDiagramRefusals(t *testing.T) {
	s, drawn := diagramSession(t)
	before := s.text()
	path := writeData(t, "loop.drawio", drawn)
	for line, want := range map[string]string{
		"%import-diagram":                                         importDiagramUsage,
		"%import-diagram " + path + " view":                       "view names the page's view",
		"%import-diagram " + path + " sideways":                   "unexpected sideways",
		"%import-diagram " + path + " view PlantViews::other":     "PlantViews::other",
		"%import-diagram " + writeData(t, "empty.drawio", ""):     "the model was left unchanged",
		"%import-diagram " + writeData(t, "not.drawio", "<html>"): "the model was left unchanged",
		"%import-diagram /nonexistent/loop.drawio":                "the model was left unchanged",
	} {
		wants(t, run(t, s, line), want)
	}
	if s.text() != before {
		t.Errorf("a refused import changed the session:\n%s", s.text())
	}
}

func TestImportDiagramRewritesLoadedFiles(t *testing.T) {
	s := NewSession()
	plant, views := writeData(t, "plant.sysml", diagramPlant+"\n"), writeData(t, "views.sysml", diagramPlantViews+"\n")
	if got := run(t, s, "%load "+plant+" "+views); strings.Contains(got, errPrefix) {
		t.Fatalf("load: %s", got)
	}
	drawn := run(t, s, "%render "+diagramView+" drawio")
	edited := relabelDiagramCell(t, moveDiagramCell(t, drawn, "Plant::Loop::tank"), "Plant::Loop::pump", "pump", "feedPump")
	wants(t, run(t, s, "%import-diagram "+writeData(t, "loop.drawio", edited)), "✓ imported 4 edits into "+diagramView)
	for _, sn := range s.snippets {
		switch sn.origin {
		case plant:
			if !strings.Contains(sn.src, "part feedPump : Pump;") || strings.Contains(sn.src, "DiagramLayout") {
				t.Errorf("%s after the import:\n%s", plant, sn.src)
			}
		case views:
			if !strings.Contains(sn.src, "DiagramLayout") {
				t.Errorf("%s after the import:\n%s", views, sn.src)
			}
		}
	}
	wants(t, run(t, s, "%import-diagram "+writeData(t, "again.drawio", run(t, s, "%render "+diagramView+" drawio"))), "nothing to import")
}

func TestImportDiagramResizesThePageOfALoadedView(t *testing.T) {
	s := NewSession()
	plant, views := writeData(t, "plant.sysml", diagramPlant+"\n"), writeData(t, "views.sysml", diagramPlantViews+"\n")
	if got := run(t, s, "%load "+plant+" "+views); strings.Contains(got, errPrefix) {
		t.Fatalf("load: %s", got)
	}
	drawn := run(t, s, "%render "+diagramView+" drawio")
	page := regexp.MustCompile(`pageWidth="[^"]*"`)
	if !page.MatchString(drawn) {
		t.Fatalf("the export states no page width:\n%s", drawn)
	}
	resized := page.ReplaceAllString(drawn, `pageWidth="1234"`)
	wants(t, run(t, s, "%import-diagram "+writeData(t, "page.drawio", resized)), "✓ imported 1 edit into "+diagramView, "Canvas about the page")
	if got := run(t, s, "%render "+diagramView+" drawio"); !strings.Contains(got, `pageWidth="1234"`) {
		t.Errorf("the page kept its width:\n%s", got)
	}
}

func TestImportDiagramRenamesAcrossAdjacentSubmissions(t *testing.T) {
	s := NewSession()
	for _, src := range []string{"part def Pump;\npart pump : Pump;", "part spare :> pump;", "package V {\n\tprivate import Views::*;\n\tview v { expose pump; }\n}"} {
		if errs := errorDiagnostics(s.Submit(src).Diagnostics); len(errs) > 0 {
			t.Fatalf("model has errors: %v", errs)
		}
	}
	edited := relabelDiagramCell(t, run(t, s, "%render V::v drawio"), "pump", "pump", "motor")
	wants(t, run(t, s, "%import-diagram "+writeData(t, "renamed.drawio", edited)), "✓ imported 1 edit into V::v")
	if got := s.text(); !strings.Contains(got, "part motor : Pump;") || !strings.Contains(got, "part spare :> motor;") {
		t.Errorf("the session after the rename:\n%s", got)
	}
}
