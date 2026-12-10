package view

import (
	"errors"
	"strings"
	"testing"
)

const drawnPage = `<diagram id="%" name="%"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/>` +
	`<mxCell id="a" value="«part» engine" style="html=1;" vertex="1" parent="1"><mxGeometry width="80" height="40" as="geometry"/></mxCell>` +
	`</root></mxGraphModel></diagram>`

func drawnFile(pages ...string) []byte {
	var b strings.Builder
	b.WriteString(`<mxfile host="app.diagrams.net">`)
	for _, name := range pages {
		b.WriteString(strings.ReplaceAll(drawnPage, "%", name))
	}
	b.WriteString(`</mxfile>`)
	return []byte(b.String())
}

func TestAuthoringReadsAPageDrawnFromScratchAsTheNamedView(t *testing.T) {
	file, err := ReadDrawioAuthoring(drawnFile("Page-1"), "Rover::structure")
	if err != nil || file.View != "Rover::structure" || file.Page != "Page-1" || file.Cell("a") == nil {
		t.Fatalf("read as %+v (error %v), want page Page-1 read as Rover::structure", file, err)
	}
	// Unnamed, the page is of the view its name states, as before.
	if file, err := ReadDrawioAuthoring(drawnFile("Page-1"), ""); err != nil || file.View != "Page-1" {
		t.Errorf("without a view: %+v (error %v), want the page read by its name", file, err)
	}
}

func TestOnlyAnAuthoringImportOfOnePageTakesADrawnPageForTheNamedView(t *testing.T) {
	var mismatch *DrawioViewError
	// A layout-only import compares a page with its view's export, so a page of no view is none to compare.
	if file, err := ReadDrawio(drawnFile("Page-1"), "Rover::structure"); !errors.As(err, &mismatch) {
		t.Errorf("layout-only: read as %+v (error %v), want no page of the view", file, err)
	}
	// With several pages the view selects among them and none states it.
	if file, err := ReadDrawioAuthoring(drawnFile("Page-1", "Page-2"), "Rover::structure"); !errors.As(err, &mismatch) {
		t.Errorf("two pages: read as %+v (error %v), want no page of the view", file, err)
	}
	// A page named after another view is still taken by the name it was asked for.
	if file, err := ReadDrawioAuthoring(drawnFile("Rover::structure"), "Rover::structure"); err != nil || file.View != "Rover::structure" {
		t.Errorf("a page named after the view: %+v (error %v)", file, err)
	}
}
