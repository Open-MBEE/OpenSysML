package docrender

import (
	"html"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// TestDocumentDiagramsSettleUnplacedNodes checks the unplaced-node placement
// reaches every document backend's DOT figures: the Markdown fence, the HTML
// figure and the artwork source a PDF draws leave a node no Layout places
// undrawn by default and set it in a strip below the drawing when asked.
func TestDocumentDiagramsSettleUnplacedNodes(t *testing.T) {
	document := fixtureDocument(t, filepath.Join("testdata", "placed_report.sysml"), "Placed::PlacedReport")
	const (
		omitted = "// not represented: 1 node(s) without a position, left undrawn\n"
		striped = "// not represented: 1 node(s) without a position, drawn in a strip below the drawing\n"
		spare   = "<b>spare</b>"
	)
	check := func(t *testing.T, backend, got string, unplaced view.Unplaced) {
		t.Helper()
		notice, drawn := omitted, false
		if unplaced == view.UnplacedStrip {
			notice, drawn = striped, true
		}
		if !strings.Contains(got, notice) {
			t.Errorf("%s (%q): notice %q missing:\n%s", backend, unplaced, notice, got)
		}
		if strings.Contains(got, spare) != drawn {
			t.Errorf("%s (%q): spare drawn = %v, want %v:\n%s", backend, unplaced, !drawn, drawn, got)
		}
		if !strings.Contains(got, "// layout: neato -n\n") {
			t.Errorf("%s (%q): every drawn node is pinned, so the header names neato -n:\n%s", backend, unplaced, got)
		}
	}
	for _, unplaced := range []view.Unplaced{"", view.UnplacedOmit, view.UnplacedStrip} {
		markdown, err := Markdown(document, MarkdownOptions{DiagramForm: view.FormDot, Unplaced: unplaced})
		if err != nil {
			t.Fatalf("Markdown(%q): %v", unplaced, err)
		}
		check(t, "markdown", markdown, unplaced)
		page, err := HTML(document, HTMLOptions{DiagramForm: view.FormDot, Unplaced: unplaced})
		if err != nil {
			t.Fatalf("HTML(%q): %v", unplaced, err)
		}
		check(t, "html", html.UnescapeString(page), unplaced)
		diagrams, err := Diagrams(document, DiagramOptions{Form: view.FormDot, Unplaced: unplaced})
		if err != nil {
			t.Fatalf("Diagrams(%q): %v", unplaced, err)
		}
		if len(diagrams) != 1 {
			t.Fatalf("Diagrams(%q) = %+v, want the one figure", unplaced, diagrams)
		}
		check(t, "artwork", diagrams[0].Source+"\n", unplaced)
	}
	for _, backend := range []string{"markdown", "html", "artwork"} {
		var err error
		switch backend {
		case "markdown":
			_, err = Markdown(document, MarkdownOptions{DiagramForm: view.FormDot, Unplaced: "below"})
		case "html":
			_, err = HTML(document, HTMLOptions{DiagramForm: view.FormDot, Unplaced: "below"})
		default:
			_, err = Diagrams(document, DiagramOptions{Form: view.FormDot, Unplaced: "below"})
		}
		if err == nil || !strings.Contains(err.Error(), `unknown placement "below"`) {
			t.Errorf("%s: an unknown placement is not refused: %v", backend, err)
		}
	}
}

func TestDrawnDocumentDiagramsRetainOmissionNotices(t *testing.T) {
	document := fixtureDocument(t, filepath.Join("testdata", "placed_report.sysml"), "Placed::PlacedReport")
	svg := []string{`<svg xmlns="http://www.w3.org/2000/svg"></svg>`}
	opts := MarkdownOptions{DiagramForm: view.FormDot, DiagramSVG: svg}
	for name, render := range map[string]func() (string, error){
		"Markdown": func() (string, error) { return Markdown(document, opts) },
		"AsciiDoc": func() (string, error) { return AsciiDoc(document, AsciiDocOptions(opts)) },
		"HTML SVG": func() (string, error) {
			return HTML(document, HTMLOptions{DiagramForm: view.FormDot, DiagramSVG: svg})
		},
		"HTML image": func() (string, error) {
			return HTML(document, HTMLOptions{DiagramForm: view.FormDot, DiagramImages: []string{"diagram.svg"}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := render()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, "Not represented: 1 node(s) without a position, left undrawn") || strings.Contains(got, "digraph") {
				t.Errorf("want a drawn diagram with its omission notice:\n%s", got)
			}
		})
	}
}
