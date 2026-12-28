package docpdf

import (
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/doc/docir"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// rasterPages rasterizes a PDF's pages with pdftoppm at 72 dpi; an absent
// pdftoppm is handled as in pdfText.
func rasterPages(t *testing.T, pdf []byte) []image.Image {
	t.Helper()
	pdftoppm, err := exec.LookPath("pdftoppm")
	if err != nil {
		skipWithout(t, "pdftoppm", err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "doc.pdf"), pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pdftoppm, "-r", "72", "-png", filepath.Join(dir, "doc.pdf"), filepath.Join(dir, "page")).CombinedOutput(); err != nil { // #nosec G204 -- pdftoppm from PATH, fixed arguments
		t.Fatalf("pdftoppm: %v\n%s", err, out)
	}
	files, err := filepath.Glob(filepath.Join(dir, "page*.png"))
	if err != nil || len(files) == 0 {
		t.Fatalf("pdftoppm wrote no page: %v", err)
	}
	var pages []image.Image
	for _, file := range files {
		f, err := os.Open(file) // #nosec G304 -- a page this test just wrote
		if err != nil {
			t.Fatal(err)
		}
		page, err := png.Decode(f)
		_ = f.Close()
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		pages = append(pages, page)
	}
	return pages
}

// horizontalRules counts the page's horizontal lines at least length pixels
// long whose every pixel satisfies is; rows that touch count as one line.
func horizontalRules(page image.Image, length int, is func(r, g, b uint32) bool) int {
	bounds := page.Bounds()
	rules, above := 0, false
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		run, ruled := 0, false
		for x := bounds.Min.X; x < bounds.Max.X && !ruled; x++ {
			r, g, b, _ := page.At(x, y).RGBA()
			if is(r>>8, g>>8, b>>8) {
				run++
				ruled = run >= length
			} else {
				run = 0
			}
		}
		if ruled && !above {
			rules++
		}
		above = ruled
	}
	return rules
}

// outlineDocument holds three Mermaid figures of two elements in a third: an
// interconnection view, a tree and a state machine.
func outlineDocument(t *testing.T) *docir.Document {
	t.Helper()
	return sourceDocument(t, "outlines.sysml", `package Outlines {
	private import DocumentQueries::*;
	private import Views::*;

	port def DataPort;
	part def Camera { port output : DataPort; }
	part def Recorder { port input : DataPort; }
	part imagingChain {
		part camera : Camera;
		part recorder : Recorder;
		connection link connect camera.output to recorder.input;
	}
	state def ObservatoryStates {
		entry; then idle;
		state idle;
		state observing;
		transition first idle then observing;
	}
	state operatingStates : ObservatoryStates;
	view interconnectView {
		expose imagingChain;
		render asInterconnectionDiagram;
	}
	view treeView {
		expose imagingChain::**;
		render asTreeDiagram;
	}
	part def Figures :> Document {
		attribute redefines title = "Figures";
		part imaging : Diagram { ref redefines source = interconnectView; }
		part tree : Diagram { ref redefines source = treeView; }
		part states : Diagram {
			attribute redefines kind = "state";
			ref redefines source = operatingStates;
		}
	}
}`, "Outlines::Figures")
}

// TestInstalledMermaidDrawsBoxOutlines counts the dark horizontal lines the
// figures' boxes draw; a gradient outline reaches the PDF missing or pure blue.
func TestInstalledMermaidDrawsBoxOutlines(t *testing.T) {
	if _, err := mermaidTool.locate(""); err != nil {
		skipWithout(t, "mmdc", err)
	}
	dark := func(r, g, b uint32) bool { return r < 110 && g < 110 && b < 110 }
	blue := func(r, g, b uint32) bool { return b > 180 && r < 90 && g < 90 }
	document := outlineDocument(t)
	for _, engine := range []string{"", pandocTool.name} {
		t.Run(engine, func(t *testing.T) {
			pdf, _ := renderInstalled(t, document, engine, Options{})
			edges, tinted := 0, 0
			for _, page := range rasterPages(t, pdf) {
				edges += horizontalRules(page, 40, dark)
				tinted += horizontalRules(page, 40, blue)
			}
			if edges < 20 {
				t.Errorf("the figures draw %d dark box edges; their fourteen boxes draw 20 rows of them", edges)
			}
			if tinted != 0 {
				t.Errorf("%d box edges are drawn pure blue, not in the theme's border colour", tinted)
			}
		})
	}
}

// TestInstalledMermaidKeepsBoxSizes renders the numbered report, which Mermaid
// 12's own wrap and least box width push onto a second page.
func TestInstalledMermaidKeepsBoxSizes(t *testing.T) {
	if _, err := mermaidTool.locate(""); err != nil {
		skipWithout(t, "mmdc", err)
	}
	base := t.TempDir()
	writeMark(t, filepath.Join(base, "images", "mark.png"))
	content, err := os.ReadFile(filepath.Join("..", "docrender", "testdata", "numbered_report.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	document := sourceDocument(t, filepath.Join(base, "numbered_report.sysml"), string(content), "Numbered::NumberedReport")
	pdf, _ := renderInstalled(t, document, "", Options{BaseDir: t.TempDir(), DiagramForm: view.FormMermaid})
	if pages := len(pageBoxes(t, pdf)); pages != 1 {
		t.Errorf("the numbered report runs to %d pages; with its figure at Mermaid 11's size it fits one", pages)
	}
}
