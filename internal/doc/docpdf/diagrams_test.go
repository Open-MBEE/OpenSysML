package docpdf

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/doc/docrender"
	"github.com/Open-MBEE/OpenSysML/internal/ir/imagefile"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// withoutDiagramTools points every diagram tool's variable at a file that does
// not exist, so a test sees the tools absent whatever the machine has installed.
func withoutDiagramTools(t *testing.T) {
	t.Helper()
	missing := t.TempDir()
	for _, env := range []string{MermaidEnv, DotEnv, JavaEnv, PlantUMLJarEnv, D2Env} {
		t.Setenv(env, filepath.Join(missing, "no-"+strings.ToLower(env)+"-here"))
	}
}

// fakeSVGTool writes a fake diagram tool that writes an SVG to the file its
// `-o`/`--output` argument names, or to stdout when it has neither, and logs
// its arguments and stdin to <name>.log in dir.
func fakeSVGTool(t *testing.T, dir, name, envVar string) string {
	t.Helper()
	log := filepath.Join(dir, name+".log")
	fakeTool(t, dir, name, envVar, `printf 'args:%s\n' "$*" >> "`+log+`"
out=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o|--output) out="$2"; shift ;;
    -pipe) while IFS= read -r line; do printf '%s\n' "$line"; done >> "`+log+`" ;;
  esac
  shift
done
if [ -n "$out" ]; then
  printf '<svg xmlns="http://www.w3.org/2000/svg"><text>drawn by `+name+`</text></svg>' > "$out"
else
  printf '<svg xmlns="http://www.w3.org/2000/svg"><text>drawn by `+name+`</text></svg>'
fi
`)
	return log
}

// fakeD2 writes a fake d2 that writes an SVG to the file its last argument
// names, as d2 takes its output, logging its arguments to d2.log in dir and
// keeping a copy of each input there.
func fakeD2(t *testing.T, dir string) string {
	t.Helper()
	log := filepath.Join(dir, "d2.log")
	fakeTool(t, dir, "d2", D2Env, `printf 'args:%s\n' "$*" >> "`+log+`"
in=""; out=""; for arg; do in="$out"; out="$arg"; done
cp "$in" "`+dir+`/"
printf '<svg xmlns="http://www.w3.org/2000/svg"><text>drawn by d2</text></svg>' > "$out"
`)
	return log
}

// fakeJar writes an empty stand-in jar in dir and points PlantUMLJarEnv at it.
func fakeJar(t *testing.T, dir string) string {
	t.Helper()
	jar := filepath.Join(dir, "plantuml.jar")
	if err := os.WriteFile(jar, []byte("PK"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(PlantUMLJarEnv, jar)
	return jar
}

// telescopeDiagrams lists the telescope report's two diagrams written in form.
func telescopeDiagrams(t *testing.T, form view.Form) []docrender.Diagram {
	t.Helper()
	diagrams, err := docrender.Diagrams(telescopeDocument(t), docrender.DiagramOptions{Form: form})
	if err != nil {
		t.Fatal(err)
	}
	if len(diagrams) != 2 {
		t.Fatalf("telescope report has %d diagrams, want 2", len(diagrams))
	}
	return diagrams
}

func TestMermaidDrawInlinesLocalPicturesBeforeSizing(t *testing.T) {
	dir := t.TempDir()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	imagePath := filepath.Join(dir, "picture.png")
	if err := os.WriteFile(imagePath, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	fakeSVGTool(t, dir, "mmdc", MermaidEnv)
	rendering := &view.Rendering{
		Kind:  view.KindTree,
		Roots: []*view.Node{{ID: "n", Kind: "part", Name: "pictured"}},
		Pictures: []view.Picture{{
			Location: imagePath,
			Width:    20,
			Height:   20,
		}},
	}
	source := rendering.Mermaid()
	rasterizer := &mermaidRasterizer{mmdc: filepath.Join(dir, "mmdc")}
	if err := rasterizer.draw(context.Background(), dir, &source, "diagram.svg"); err != nil {
		t.Fatalf("draw: %v", err)
	}
	inlined, err := os.ReadFile(filepath.Join(dir, "diagram.mmd"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(inlined, []byte("data:image/png;base64,")) ||
		bytes.Contains(inlined, []byte(imagePath)) {
		t.Errorf("local picture was not inlined:\n%s", inlined)
	}
	configData, err := os.ReadFile(filepath.Join(dir, "diagram.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got mermaidConfig
	if err := json.Unmarshal(configData, &got); err != nil {
		t.Fatal(err)
	}
	if want := configFor(strings.TrimSuffix(string(inlined), "\n")); got != want {
		t.Errorf("configuration sized the pre-inlined source: got %+v, want %+v", got, want)
	}
}

func TestRenderReportsMermaidPictureDroppedDuringInlining(t *testing.T) {
	dir := t.TempDir()
	picture := filepath.Join(dir, "large.svg")
	svg := `<svg xmlns="http://www.w3.org/2000/svg"><desc>` +
		strings.Repeat("x", view.MermaidTextCeiling) + "</desc></svg>"
	if err := os.WriteFile(picture, []byte(svg), 0o600); err != nil {
		t.Fatal(err)
	}
	document := sourceDocument(t, filepath.Join(dir, "report.sysml"), `package Site {
		private import DocumentQueries::*;
		private import StandardViewDefinitions::*;
		private import Views::*;
		private import DiagramLayout::*;
		part bench;
		view pictured {
			expose bench;
			render asInterconnectionDiagram;
			@Picture { location = "large.svg"; x = 0; y = 0; width = 20; height = 20; }
		}
		part def Report :> Document {
			:>> title = "Report";
			part diagram : Diagram { ref redefines source = pictured; }
		}
	}`, "Site::Report")
	opts := Options{DiagramForm: view.FormMermaid}
	diagrams, err := docrender.Diagrams(document, docrender.DiagramOptions{Form: opts.DiagramForm})
	if err != nil || len(diagrams) != 1 || !strings.Contains(diagrams[0].Source, "large.svg") || strings.Contains(diagrams[0].Source, "not drawn") {
		t.Fatalf("expected one Mermaid diagram with a picture and no warning before inlining: %+v, %v", diagrams, err)
	}

	fakeMermaid(t, dir)
	capture := captureWeasyPrint(t, dir)
	const reason = "inlining would exceed Mermaid's text ceiling"
	t.Run("HTML input", func(t *testing.T) {
		if _, err := Render(t.Context(), document, "weasyprint", opts); err != nil {
			t.Fatal(err)
		}
		page, _ := readCapture(t, capture)
		if !strings.Contains(html.UnescapeString(page), "large.svg not drawn; "+reason) || !strings.Contains(page, "diagram-1.svg") {
			t.Error("HTML input lacks the diagram image or its omission notice")
		}
	})
	t.Run("Markdown input", func(t *testing.T) {
		fakeTool(t, dir, "pandoc", PandocEnv,
			`cp "$(dirname "$1")/artwork.lua" "`+capture+`.lua"; out=""; while [ $# -gt 0 ]; do [ "$1" = "--output" ] && out="$2"; shift; done; printf '%%PDF-1.7 fake' > "$out"`+"\n")
		if _, err := Render(t.Context(), document, "pandoc", opts); err != nil {
			t.Fatal(err)
		}
		filter, err := os.ReadFile(capture + ".lua")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(filter), "large.svg not drawn; "+reason) {
			t.Error("Lua filter lacks the diagram's omission notice")
		}
	})
}

func TestMermaidDrawOmitsUnsafePicturesBeforeSizing(t *testing.T) {
	dir := t.TempDir()
	active := filepath.Join(dir, "script.svg")
	if err := os.WriteFile(active, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script/></svg>`), 0o600); err != nil {
		t.Fatal(err)
	}
	fakeSVGTool(t, dir, "mmdc", MermaidEnv)
	rendering := &view.Rendering{
		Kind:  view.KindInterconnection,
		Roots: []*view.Node{{ID: "n", Kind: "part", Name: "pictured"}},
		Pictures: []view.Picture{
			{Location: active, X: 1, Y: 2, Width: 20, Height: 30},
			{Location: "https://example.org/a.png", X: 3, Y: 4, Width: 40, Height: 50},
		},
	}
	rasterizer := &mermaidRasterizer{mmdc: filepath.Join(dir, "mmdc")}
	source := rendering.Mermaid()
	if err := rasterizer.draw(context.Background(), dir, &source, "diagram.svg"); err != nil {
		t.Fatalf("draw: %v", err)
	}
	inlined, err := os.ReadFile(filepath.Join(dir, "diagram.mmd"))
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"data:image/svg+xml", `img: "https://example.org/a.png"`} {
		if bytes.Contains(inlined, []byte(unwanted)) {
			t.Errorf("Mermaid source contains refused picture content %q:\n%s", unwanted, inlined)
		}
	}
	if count := bytes.Count(inlined, []byte("<script")); count != 1 {
		t.Errorf("Mermaid source has %d script construct(s), want only the notice:\n%s", count, inlined)
	}
	for _, want := range []string{
		"the SVG has active content (<script>)",
		"remote pictures are not drawn",
	} {
		if !bytes.Contains(inlined, []byte(want)) {
			t.Errorf("Mermaid source lacks picture notice %q:\n%s", want, inlined)
		}
	}
}

// TestSourceNoticesNameTheVariables checks the notice over a diagram kept as
// source names the tool that was not found and the variable that locates it.
func TestSourceNoticesNameTheVariables(t *testing.T) {
	if !strings.Contains(dotNotice, "Graphviz DOT") || !strings.Contains(dotNotice, "Graphviz was not found") || !strings.Contains(dotNotice, DotEnv) {
		t.Fatalf("DOT notice: %q", dotNotice)
	}
	if !strings.Contains(plantumlNotice, "PlantUML") || !strings.Contains(plantumlNotice, PlantUMLJarEnv) || !strings.Contains(plantumlNotice, JavaEnv) {
		t.Fatalf("PlantUML notice: %q", plantumlNotice)
	}
	for _, notice := range []string{dotNotice, plantumlNotice} {
		if !strings.Contains(PrintStylesheet, `content: "`+notice+`";`) {
			t.Fatalf("print stylesheet does not set the notice %q", notice)
		}
	}
}

// TestRenderDOTWithFakeGraphviz checks a document asked for as DOT is drawn
// through dot with -Tsvg on each diagram's source, and the page shows the
// images in document order in place of the source.
func TestRenderDOTWithFakeGraphviz(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	log := fakeSVGTool(t, dir, "dot", DotEnv)
	capture := captureWeasyPrint(t, dir)
	if _, err := Render(t.Context(), telescopeDocument(t), "weasyprint", Options{DiagramForm: view.FormDot}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	page, listing := readCapture(t, capture)
	work := captureDir(t, capture)
	images := fileRefs(work, []string{"diagram-1.svg", "diagram-2.svg"})
	first, second := strings.Index(page, `<img src="`+images[0]+`"`), strings.Index(page, `<img src="`+images[1]+`"`)
	if first < 0 || second < 0 || first > second || strings.Contains(page, `<pre class="dot">`) {
		t.Fatalf("page does not show the two drawn diagrams in order:\n%s", page)
	}
	for _, file := range []string{"diagram-1.dot", "diagram-1.svg", "diagram-2.dot", "diagram-2.svg"} {
		if !strings.Contains(listing, file) {
			t.Fatalf("render directory lacks %s:\n%s", file, listing)
		}
	}
	args, _ := os.ReadFile(log)
	for _, want := range []string{"args:-Kdot " + imagePathArg(t) + " -Tsvg -o diagram-1.svg diagram-1.dot\n", "args:-Kdot " + imagePathArg(t) + " -Tsvg -o diagram-2.svg diagram-2.dot\n"} {
		if !strings.Contains(string(args), want) {
			t.Fatalf("dot arguments lack %q: %s", want, args)
		}
	}
}

// TestDrawDOTWritesTheDiagramSource checks dot is handed each diagram's source
// as the DOT backend writes it, and the images are named in diagram order.
func TestDrawDOTWritesTheDiagramSource(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	fakeSVGTool(t, dir, "dot", DotEnv)
	diagrams := telescopeDiagrams(t, view.FormDot)
	images, err := drawDiagrams(context.Background(), dir, diagrams)
	if err != nil {
		t.Fatalf("drawDiagrams: %v", err)
	}
	if len(images) != 2 || images[0] != "diagram-1.svg" || images[1] != "diagram-2.svg" {
		t.Fatalf("images = %q", images)
	}
	for i, diagram := range diagrams {
		source, err := os.ReadFile(filepath.Join(dir, images[i][:len(images[i])-len(".svg")]+".dot"))
		if err != nil || string(source) != diagram.Source+"\n" {
			t.Fatalf("dot input %d: %q, %v; want the diagram's source", i+1, source, err)
		}
	}
}

// TestRenderD2WithFakeD2 checks the D2 form is drawn by the d2 the
// environment names: each block written to a .d2 file, d2 run on it with the
// layout engine pinned, and its SVG embedded in the page in diagram order.
func TestRenderD2WithFakeD2(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	log := fakeD2(t, dir)
	capture := captureWeasyPrint(t, dir)
	if _, err := Render(t.Context(), telescopeDocument(t), "weasyprint", Options{DiagramForm: view.FormD2}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	page, listing := readCapture(t, capture)
	images := fileRefs(captureDir(t, capture), []string{"diagram-1.svg", "diagram-2.svg"})
	first, second := strings.Index(page, `<img src="`+images[0]+`"`), strings.Index(page, `<img src="`+images[1]+`"`)
	if first < 0 || second < 0 || first > second || strings.Contains(page, `<pre class="d2">`) {
		t.Fatalf("page does not show the two drawn diagrams in order:\n%s", page)
	}
	for _, file := range []string{"diagram-1.d2", "diagram-1.svg", "diagram-2.d2", "diagram-2.svg"} {
		if !strings.Contains(listing, file) {
			t.Fatalf("render directory lacks %s:\n%s", file, listing)
		}
	}
	args, _ := os.ReadFile(log)
	for _, want := range []string{"args:--layout=dagre --pad=16 diagram-1.d2 diagram-1.svg\n", "args:--layout=dagre --pad=16 diagram-2.d2 diagram-2.svg\n"} {
		if !strings.Contains(string(args), want) {
			t.Fatalf("d2 arguments lack %q: %s", want, args)
		}
	}
	diagrams := telescopeDiagrams(t, view.FormD2)
	for i, diagram := range diagrams {
		source, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("diagram-%d.d2", i+1)))
		if err != nil || string(source) != diagram.Source+"\n" {
			t.Fatalf("d2 input %d: %q, %v; want the diagram's source", i+1, source, err)
		}
	}
}

// TestGraphvizLayoutArgs checks the `// layout:` header the DOT writer opens a
// block with picks the layout engine, and `-n` keeps the positions it states.
func TestGraphvizLayoutArgs(t *testing.T) {
	for source, want := range map[string]string{
		"digraph G {}":                                                "-Kdot",
		"// kind: action\ndigraph G {}":                               "-Kdot",
		"// layout: dot\ndigraph G {}":                                "-Kdot",
		"// layout: neato\ndigraph G {}":                              "-Kneato",
		"// layout: neato -n\ndigraph G {}":                           "-Kneato -n",
		"// layout: neato -n2\ndigraph G {}":                          "-Kneato -n2",
		"// kind: interconnection\n// layout: neato -n\n\ngraph G {}": "-Kneato -n",
		"// layout: fdp\ngraph G {}":                                  "-Kfdp",
		"// layout: neato -Gsplines=true\ndigraph G {}":               "-Kdot",
		"// layout: cat /etc/passwd\ndigraph G {}":                    "-Kdot",
		"digraph G {\n// layout: neato\n}":                            "-Kdot",
	} {
		if got := strings.Join(layoutArgs(source), " "); got != want {
			t.Errorf("%q: got %q, want %q", source, got, want)
		}
	}
}

// TestDrawDOTRunsTheHeaderEngine checks a positioned diagram runs the engine
// its header names.
func TestDrawDOTRunsTheHeaderEngine(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	log := fakeSVGTool(t, dir, "dot", DotEnv)
	positioned := docrender.Diagram{Name: "placed", Form: view.FormDot, Source: "// kind: interconnection\n// layout: neato -n\ngraph G {\n  a [pos=\"0,0\"];\n}"}
	if _, err := drawDiagrams(context.Background(), dir, []docrender.Diagram{positioned}); err != nil {
		t.Fatalf("drawDiagrams: %v", err)
	}
	args, _ := os.ReadFile(log)
	if !strings.Contains(string(args), "args:-Kneato -n "+imagePathArg(t)+" -Tsvg -o diagram-1.svg diagram-1.dot") {
		t.Fatalf("dot arguments: %s", args)
	}
}

// fakeDotDrawing installs a dot stand-in that writes svg where `-o` names.
func fakeDotDrawing(t *testing.T, dir, svg string) {
	t.Helper()
	fakeTool(t, dir, "dot", DotEnv, `out=""
while [ $# -gt 0 ]; do [ "$1" = "-o" ] && out="$2"; shift; done
cat > "$out" <<'SVG'
`+svg+`
SVG
`)
}

// TestDrawDOTDotsTheTypingEdges checks the drawing dot wrote takes the two dots of the definition
// glyph at a typing edge's triangle and at no other, and one that cannot be read fails the diagram.
func TestDrawDOTDotsTheTypingEdges(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	diagram := []docrender.Diagram{{Form: view.FormDot, Source: "digraph G { a -> b [arrowhead=empty, class=definition]; c -> b [arrowhead=empty]; }"}}
	const typing = `<g id="edge1" class="edge definition"><polygon fill="none" stroke="#181818" points="3.5,-10 0,0 -3.5,-10 3.5,-10"/>`
	const special = `<g id="edge2" class="edge"><polygon fill="none" stroke="#181818" points="23.5,-10 20,0 16.5,-10 23.5,-10"/></g>`
	fakeDotDrawing(t, dir, `<svg xmlns="http://www.w3.org/2000/svg">`+typing+`</g>`+special+`</svg>`)
	images, err := drawDiagrams(context.Background(), dir, diagram)
	if err != nil {
		t.Fatalf("drawDiagrams: %v", err)
	}
	drawn, err := os.ReadFile(filepath.Join(dir, images[0]))
	if err != nil {
		t.Fatal(err)
	}
	dots := "\n" + `<circle fill="#181818" stroke="none" cx="3.6" cy="-14.3" r="1.7"/>` + "\n" + `<circle fill="#181818" stroke="none" cx="-3.6" cy="-14.3" r="1.7"/>`
	if want := `<svg xmlns="http://www.w3.org/2000/svg">` + typing + dots + `</g>` + special + `</svg>` + "\n"; string(drawn) != want {
		t.Errorf("the drawing is\n%s\nwant\n%s", drawn, want)
	}
	fakeDotDrawing(t, dir, `<svg xmlns="http://www.w3.org/2000/svg">`+typing+`</svg>`)
	_, err = drawDiagrams(context.Background(), dir, diagram)
	var docErr *Error
	if !errors.As(err, &docErr) || docErr.Kind != ErrorToolFailed || docErr.Tool != "dot" {
		t.Fatalf("a drawing that is not well-formed: got %v, want ErrorToolFailed from dot", err)
	}
}

// imagePathArg is the picture search path dot is run with: the current
// directory, the one a view's picture paths are relative to.
func imagePathArg(t *testing.T) string {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return "-Gimagepath=" + cwd
}

// File references become data URIs, while refused images become comments and
// missing or unsupported files stay as written.
func TestEmbedImagesInlinesThePicturesAnSVGRefers(t *testing.T) {
	base := t.TempDir()
	var pngBuffer bytes.Buffer
	if err := png.Encode(&pngBuffer, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	pngData := pngBuffer.Bytes()
	if err := os.MkdirAll(filepath.Join(base, "images"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "images", "a&b.png"), pngData, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "notes.txt"), []byte("secret=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(base, "images", "a&b.png")
	active := filepath.Join(base, "images", "script-active.svg")
	script := `<svg xmlns="http://www.w3.org/2000/svg"><script/></svg>`
	if err := os.WriteFile(active, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	malformed := filepath.Join(base, "images", "malformed.svg")
	if err := os.WriteFile(malformed, []byte("<svg"), 0o600); err != nil {
		t.Fatal(err)
	}
	pngURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngData)
	mismatchedURI := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(pngData)
	scriptURI := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(script))
	svg := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">` +
		`<image xlink:href="images/a&amp;b.png" width="1px" height="1px"/>` +
		`<image width="1px" href="` + abs + `"/>` +
		`<image xlink:href="images/missing.png"/>` +
		`<image xlink:href="notes.txt"/>` +
		`<image xlink:href="https://example.org/a.png"/>` +
		`<image xlink:href="data:image/png;base64,AAAA"/>` +
		`<image xlink:href="` + pngURI + `"/>` +
		`<image xlink:href="` + mismatchedURI + `"/>` +
		`<image xlink:href="` + active + `"/>` +
		`<image xlink:href="` + malformed + `"/>` +
		`<image xlink:href="` + scriptURI + `"/>` +
		`</svg>`
	path := filepath.Join(t.TempDir(), "diagram-1.svg")
	if err := os.WriteFile(path, []byte(svg), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := embedImages(path, base); err != nil {
		t.Fatalf("embedImages: %v", err)
	}
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">` +
		`<image xlink:href="` + pngURI + `" width="1px" height="1px"/>` +
		`<image width="1px" href="` + pngURI + `"/>` +
		`<image xlink:href="images/missing.png"/>` +
		`<image xlink:href="notes.txt"/>` +
		`<!-- not represented: picture https&#58;//example.org/a.png not drawn; remote pictures are not drawn -->` +
		`<!-- not represented: picture data:image/png;base64,AAAA not drawn; the data: URL is not a supported image -->` +
		`<image xlink:href="` + pngURI + `"/>` +
		`<!-- not represented: picture ` + mismatchedURI + ` not drawn; the data: URL declares image/svg+xml but holds image/png -->` +
		`<!-- not represented: picture ` + strings.ReplaceAll(active, "-", "&#45;") + ` not drawn; the SVG has active content (<script>) -->` +
		`<!-- not represented: picture ` + strings.ReplaceAll(malformed, "-", "&#45;") + ` not drawn; the SVG is not well&#45;formed (XML syntax error on line 1: unexpected EOF) -->` +
		`<!-- not represented: picture ` + scriptURI + ` not drawn; the SVG has active content (<script>) -->` +
		`</svg>`
	if string(out) != want {
		t.Errorf("embedded SVG:\n%s\nwant:\n%s", out, want)
	}
	if bytes.Contains(out, []byte(`href="data:image/svg+xml`)) || bytes.Contains(out, []byte("<script/>")) {
		t.Errorf("embedded SVG contains active picture data:\n%s", out)
	}
}

func TestEmbedImagesMatchesImageElementsAndHrefSyntax(t *testing.T) {
	cases := []struct {
		name, element, location string
		unchanged               bool
	}{
		{"single quoted href", `<image href='https://example.org/a.png'/>`, "https://example.org/a.png", false},
		{"non-self-closing xlink href", `<image xlink:href = "https://example.org/b.png" width="1"></image>`, "https://example.org/b.png", false},
		{"spaces around equals", `<image href = "https://example.org/c.png"/>`, "https://example.org/c.png", false},
		{"href before other attributes", `<image href="https://example.org/d.png" width="1" height="1"/>`, "https://example.org/d.png", false},
		{"no href", `<image width="1"></image>`, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "diagram.svg")
			source := `<svg xmlns="http://www.w3.org/2000/svg">` + tc.element + `</svg>`
			if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := embedImages(path, t.TempDir()); err != nil {
				t.Fatalf("embedImages: %v", err)
			}
			out, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if tc.unchanged {
				if string(out) != source {
					t.Errorf("element without href changed: %s", out)
				}
				return
			}
			if strings.Contains(string(out), "<image") {
				t.Errorf("refused image element remains in output: %s", out)
			}
			comment := `<!-- not represented: picture ` + strings.ReplaceAll(tc.location, ":", "&#58;") + ` not drawn; remote pictures are not drawn -->`
			if !strings.Contains(string(out), comment) {
				t.Errorf("output lacks refusal comment %q: %s", comment, out)
			}
		})
	}
}

func TestEmbedImagesConsumesImageSubtrees(t *testing.T) {
	base := t.TempDir()
	var pngBuffer bytes.Buffer
	if err := png.Encode(&pngBuffer, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "clean.png"), pngBuffer.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	pngURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBuffer.Bytes())
	const remote = "https://example.org/a.png"
	cases := []struct {
		name, source string
		check        func(*testing.T, []byte)
	}{
		{
			name:   "refused image with children",
			source: `<svg xmlns="http://www.w3.org/2000/svg"><image href="` + remote + `"><title>Logo</title><desc>Remote image</desc></image></svg>`,
			check: func(t *testing.T, out []byte) {
				for _, unwanted := range []string{remote, `</image>`, `<title>Logo`, `<desc>Remote image`} {
					if bytes.Contains(out, []byte(unwanted)) {
						t.Errorf("refused image subtree still contains %q:\n%s", unwanted, out)
					}
				}
			},
		},
		{
			name:   "clean image with children",
			source: `<svg xmlns="http://www.w3.org/2000/svg"><image href="clean.png" width="1"><title>Clean</title><desc>Local image</desc></image></svg>`,
			check: func(t *testing.T, out []byte) {
				want := `<image href="` + pngURI + `" width="1"><title>Clean</title><desc>Local image</desc></image>`
				if !bytes.Contains(out, []byte(want)) {
					t.Errorf("clean image subtree was not preserved and inlined:\n%s", out)
				}
			},
		},
		{
			name: "consecutive images",
			source: `<svg xmlns="http://www.w3.org/2000/svg"><image href="` + remote + `"><title>Logo</title><desc>Remote image</desc></image>` +
				`<image href="clean.png"><title>Clean</title></image></svg>`,
			check: func(t *testing.T, out []byte) {
				if bytes.Contains(out, []byte(remote)) || bytes.Contains(out, []byte(`<title>Logo`)) ||
					bytes.Contains(out, []byte(`<desc>Remote image`)) {
					t.Errorf("refused image subtree remains:\n%s", out)
				}
				want := `<image href="` + pngURI + `"><title>Clean</title></image>`
				if !bytes.Contains(out, []byte(want)) || bytes.Count(out, []byte(`</image>`)) != 1 {
					t.Errorf("clean image subtree was not independently inlined and preserved:\n%s", out)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "diagram.svg")
			if err := os.WriteFile(path, []byte(tc.source), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := embedImages(path, base); err != nil {
				t.Fatalf("embedImages: %v", err)
			}
			out, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, out)
			if err := imagefile.CheckSVG(out); err != nil {
				t.Errorf("embedded SVG is not well formed: %v", err)
			}
		})
	}
}

func TestGraphvizDrawRefusesActivePictureFiles(t *testing.T) {
	dot, err := exec.LookPath("dot")
	if err != nil {
		t.Skip("dot is not installed")
	}
	t.Setenv(DotEnv, dot)
	dir := t.TempDir()
	clean := filepath.Join(dir, "clean.svg")
	cleanSVG := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="2" height="2" viewBox="0 0 2 2"><rect width="2" height="2"/></svg>`)
	if err := os.WriteFile(clean, cleanSVG, 0o600); err != nil {
		t.Fatal(err)
	}
	draw := func(image string) string {
		t.Helper()
		source := fmt.Sprintf("graph G { picture [shape=none, label=\"\", image=%q, imagescale=both, fixedsize=true, width=1, height=1]; }", image)
		svgs, err := DrawSVG([]docrender.Diagram{{Form: view.FormDot, Source: source}})
		if err != nil {
			t.Fatalf("DrawSVG: %v", err)
		}
		if len(svgs) != 1 {
			t.Fatalf("DrawSVG returned %d SVGs, want 1", len(svgs))
		}
		return svgs[0]
	}
	cleanOutput := draw(clean)
	if !strings.Contains(cleanOutput, "<image ") {
		t.Skip("Graphviz did not emit an SVG image reference")
	}
	if !strings.Contains(cleanOutput, "data:image/svg+xml;base64,") {
		t.Errorf("clean SVG was not embedded as a data URI:\n%s", cleanOutput)
	}
	active := filepath.Join(dir, "script-active.svg")
	activeSVG := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="2" height="2" viewBox="0 0 2 2"><rect width="2" height="2" onload="run()"/></svg>`)
	if err := os.WriteFile(active, activeSVG, 0o600); err != nil {
		t.Fatal(err)
	}
	output := draw(active)
	if strings.Contains(output, "data:image/svg+xml") || strings.Contains(output, `onload="run()"`) {
		t.Errorf("Graphviz output contains active picture content:\n%s", output)
	}
	want := `<!-- not represented: picture ` + strings.ReplaceAll(active, "-", "&#45;") +
		` not drawn; the SVG has active content (an onload attribute on <rect>) -->`
	if !strings.Contains(output, want) {
		t.Errorf("Graphviz output lacks refused-picture comment %q:\n%s", want, output)
	}
}

// TestRenderPlantUMLWithFakeJava checks a document asked for as PlantUML is
// drawn through the jar in pipe mode — the source on stdin, the SVG from
// stdout into the diagram file — and the page shows the images.
func TestRenderPlantUMLWithFakeJava(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	jar := fakeJar(t, dir)
	log := fakeSVGTool(t, dir, "java", JavaEnv)
	capture := captureWeasyPrint(t, dir)
	if _, err := Render(t.Context(), telescopeDocument(t), "weasyprint", Options{DiagramForm: view.FormPlantUML}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	page, listing := readCapture(t, capture)
	images := fileRefs(captureDir(t, capture), []string{"diagram-1.svg", "diagram-2.svg"})
	if !strings.Contains(page, `<img src="`+images[0]+`"`) || !strings.Contains(page, `<img src="`+images[1]+`"`) || strings.Contains(page, `<pre class="plantuml">`) {
		t.Fatalf("page does not show the two drawn diagrams:\n%s", page)
	}
	if !strings.Contains(listing, "diagram-1.svg") || !strings.Contains(listing, "diagram-2.svg") {
		t.Fatalf("render directory lacks the SVGs:\n%s", listing)
	}
	logged, _ := os.ReadFile(log)
	if strings.Count(string(logged), "args:-Djava.awt.headless=true -jar "+jar+" -tsvg -pipe\n") != 2 {
		t.Fatalf("java arguments: %s", logged)
	}
	if strings.Count(string(logged), "@startuml\n") != 2 || strings.Count(string(logged), "@enduml\n") != 2 {
		t.Fatalf("source not piped to the jar: %s", logged)
	}
}

// TestDrawPlantUMLKeepsStdoutAsTheImage checks the SVG the jar writes to
// stdout becomes the diagram file.
func TestDrawPlantUMLKeepsStdoutAsTheImage(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	fakeJar(t, dir)
	fakeSVGTool(t, dir, "java", JavaEnv)
	images, err := drawDiagrams(context.Background(), dir, telescopeDiagrams(t, view.FormPlantUML))
	if err != nil {
		t.Fatalf("drawDiagrams: %v", err)
	}
	svg, err := os.ReadFile(filepath.Join(dir, images[0]))
	if err != nil || !strings.Contains(string(svg), "drawn by java") {
		t.Fatalf("SVG from stdout: %q, %v", svg, err)
	}
}

// TestRenderPlantUMLWithRelativeJarAndJava checks the jar and the tools may
// be named by paths relative to the working directory, and are still found
// when the tools run in the render directory.
func TestRenderPlantUMLWithRelativeJarAndJava(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	if err := os.WriteFile(filepath.Join(dir, "plantuml.jar"), []byte("PK"), 0o600); err != nil {
		t.Fatal(err)
	}
	log := fakeSVGTool(t, dir, "java", JavaEnv)
	captureWeasyPrint(t, dir)
	document := telescopeDocument(t)
	t.Chdir(dir)
	t.Setenv(PlantUMLJarEnv, "plantuml.jar")
	t.Setenv(JavaEnv, "./java")
	if _, err := Render(t.Context(), document, "weasyprint", Options{DiagramForm: view.FormPlantUML}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	logged, _ := os.ReadFile(log)
	if !strings.Contains(string(logged), "-jar "+filepath.Join(dir, "plantuml.jar")+" -tsvg -pipe\n") {
		t.Fatalf("java was not given the jar's absolute path: %s", logged)
	}
}

// TestRenderPlantUMLWithoutJavaKeepsSource checks the jar alone, without a
// java to run it, keeps the diagrams as source under the notice.
func TestRenderPlantUMLWithoutJavaKeepsSource(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	fakeJar(t, dir)
	capture := captureWeasyPrint(t, dir)
	if _, err := Render(t.Context(), telescopeDocument(t), "weasyprint", Options{DiagramForm: view.FormPlantUML}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	page, listing := readCapture(t, capture)
	if strings.Count(page, `<pre class="plantuml">`) != 2 || strings.Contains(page, "<img") || strings.Contains(listing, "diagram-") {
		t.Fatalf("page without java:\n%s\n%s", page, listing)
	}
}

// TestRenderDiagramToolFailed checks a Graphviz or PlantUML that is installed
// but fails is the typed error a failing Mermaid CLI is, carrying its stderr.
func TestRenderDiagramToolFailed(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	captureWeasyPrint(t, dir)
	fakeTool(t, dir, "dot", DotEnv, `echo "syntax error in line 2 near '->'" >&2
exit 1
`)
	_, err := Render(t.Context(), telescopeDocument(t), "weasyprint", Options{DiagramForm: view.FormDot})
	var docErr *Error
	if !errors.As(err, &docErr) || docErr.Kind != ErrorToolFailed || docErr.Tool != "dot" {
		t.Fatalf("failing dot: got %v, want ErrorToolFailed from dot", err)
	}
	if !strings.Contains(docErr.Detail, "syntax error in line 2") {
		t.Fatalf("dot stderr not carried: %q", docErr.Detail)
	}

	fakeJar(t, dir)
	fakeTool(t, dir, "java", JavaEnv, `echo "INFO: Created user preferences directory." >&2
echo "ERROR" >&2
echo "2" >&2
echo "Syntax Error? (Assumed diagram type: class)" >&2
exit 200
`)
	_, err = Render(t.Context(), telescopeDocument(t), "weasyprint", Options{DiagramForm: view.FormPlantUML})
	if !errors.As(err, &docErr) || docErr.Kind != ErrorToolFailed || docErr.Tool != "java" {
		t.Fatalf("failing PlantUML: got %v, want ErrorToolFailed from java", err)
	}
	if !strings.Contains(docErr.Detail, "Syntax Error?") || strings.Contains(docErr.Detail, "INFO:") {
		t.Fatalf("PlantUML stderr not carried, or the JVM's notes kept: %q", docErr.Detail)
	}
}

// outputArg is the shell prologue of a fake dot that reads its `-o` argument into $out.
const outputArg = `out=""
while [ $# -gt 0 ]; do case "$1" in -o) out="$2"; shift ;; esac; shift; done
`

// TestDrawDiagramToolWroteNoSVG checks a tool that exits 0 without writing an
// SVG document — nothing, diagnostics, malformed XML, another document, text
// around the root — is a failure too.
func TestDrawDiagramToolWroteNoSVG(t *testing.T) {
	cases := map[string]string{
		"nothing":      "exit 0\n",
		"diagnostics":  `printf 'warning: renderer unavailable\n' > "$out"`,
		"malformedXML": `printf '<svg xmlns="http://www.w3.org/2000/svg"><text>unclosed' > "$out"`,
		"html":         `printf '<html><body>not a drawing</body></html>' > "$out"`,
		"noNamespace":  `printf '<svg><text>x</text></svg>' > "$out"`,
		"secondRoot":   `printf '<svg xmlns="http://www.w3.org/2000/svg"/><html/>' > "$out"`,
		"textBefore":   `printf 'warning: font missing\n<svg xmlns="http://www.w3.org/2000/svg"/>' > "$out"`,
		"textAfter":    `printf '<svg xmlns="http://www.w3.org/2000/svg"/>\nwarning: font missing\n' > "$out"`,
	}
	for name, script := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			withoutDiagramTools(t)
			fakeTool(t, dir, "dot", DotEnv, outputArg+script+"\n")
			_, err := drawDiagrams(context.Background(), dir, telescopeDiagrams(t, view.FormDot))
			var docErr *Error
			if !errors.As(err, &docErr) || docErr.Kind != ErrorToolFailed || docErr.Tool != "dot" || !strings.Contains(docErr.Detail, "wrote no SVG") || !strings.Contains(docErr.Detail, "diagram 1") {
				t.Fatalf("got %v, want ErrorToolFailed from dot naming diagram 1", err)
			}
		})
	}
}

// TestDrawDiagramD2WroteNoSVG checks a d2 that exits 0 without writing an SVG
// document fails as every tool does — a typed failure naming d2 and the
// diagram, not the error of the mask pass reading a file that is not there.
func TestDrawDiagramD2WroteNoSVG(t *testing.T) {
	cases := map[string]string{
		"nothing":      "exit 0\n",
		"diagnostics":  `printf 'err: layout failed\n' > "$out"`,
		"malformedXML": `printf '<svg xmlns="http://www.w3.org/2000/svg"><mask id="m">unclosed' > "$out"`,
	}
	for name, script := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			withoutDiagramTools(t)
			fakeTool(t, dir, "d2", D2Env, `out=""; for arg; do out="$arg"; done`+"\n"+script+"\n")
			_, err := drawDiagrams(context.Background(), dir, telescopeDiagrams(t, view.FormD2))
			var docErr *Error
			if !errors.As(err, &docErr) || docErr.Kind != ErrorToolFailed || docErr.Tool != d2Tool.name || !strings.Contains(docErr.Detail, "wrote no SVG") || !strings.Contains(docErr.Detail, "diagram 1") {
				t.Fatalf("got %v, want ErrorToolFailed from d2 naming diagram 1", err)
			}
		})
	}
}

// TestDrawDiagramToolWroteAPrefacedSVG checks a drawing opening on an XML
// declaration and a DOCTYPE, as Graphviz and PlantUML write it, is accepted.
func TestDrawDiagramToolWroteAPrefacedSVG(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	fakeTool(t, dir, "dot", DotEnv, outputArg+`printf '<?xml version="1.0" encoding="UTF-8" standalone="no"?>\n<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">\n<!-- Generated by graphviz -->\n<svg width="8pt" height="8pt" xmlns="http://www.w3.org/2000/svg"><g/></svg>\n' > "$out"`+"\n")
	images, err := drawDiagrams(context.Background(), dir, telescopeDiagrams(t, view.FormDot)[:1])
	if err != nil {
		t.Fatalf("drawDiagrams: %v", err)
	}
	if len(images) != 1 || images[0] != "diagram-1.svg" {
		t.Fatalf("got %q, want the one drawn image", images)
	}
}

// TestDrawDiagramsWithoutDiagrams checks a document with nothing to draw
// looks for no tool.
func TestDrawDiagramsWithoutDiagrams(t *testing.T) {
	withoutDiagramTools(t)
	for _, form := range []view.Form{"", view.FormMermaid, view.FormDot, view.FormPlantUML} {
		images, err := drawDiagrams(context.Background(), t.TempDir(), nil)
		if err != nil || len(images) != 0 {
			t.Fatalf("%q: got %q, %v", form, images, err)
		}
	}
}

// TestMermaidStaysRequiredBesideOptionalTools checks a missing Mermaid CLI
// stays an error: only Graphviz and PlantUML are optional.
func TestMermaidStaysRequiredBesideOptionalTools(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	fakeSVGTool(t, dir, "dot", DotEnv)
	_, err := drawDiagrams(context.Background(), dir, telescopeDiagrams(t, view.FormMermaid))
	var docErr *Error
	if !errors.As(err, &docErr) || docErr.Kind != ErrorToolMissing || docErr.EnvVar != MermaidEnv {
		t.Fatalf("got %v, want ErrorToolMissing for mmdc", err)
	}
}

// TestMermaidConfigFitsTheChart checks each Mermaid chart is drawn under a
// configuration of its own, with plain text labels and text and edge caps a
// chart larger than Mermaid's defaults (500 edges, 50 000 characters) fits under.
func TestMermaidConfigFitsTheChart(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	log := fakeSVGTool(t, dir, "mmdc", MermaidEnv)
	var b strings.Builder
	b.WriteString("flowchart TD\n")
	for i := 0; i < 600; i++ {
		fmt.Fprintf(&b, "  n%d[\"%s\"]\n  n0 --- n%d\n", i, strings.Repeat("x", 80), i)
	}
	large := docrender.Diagram{Name: "Large", Form: view.FormMermaid, Source: b.String()}
	small := docrender.Diagram{Name: "Small", Form: view.FormMermaid, Source: "flowchart TD\n  a --- b\n"}
	if _, err := drawDiagrams(context.Background(), dir, []docrender.Diagram{large, small}); err != nil {
		t.Fatalf("drawDiagrams: %v", err)
	}
	args, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for i, diagram := range []docrender.Diagram{large, small} {
		name := fmt.Sprintf("diagram-%d.json", i+1)
		if !strings.Contains(string(args), "--configFile "+name) {
			t.Fatalf("mmdc was not handed %s:\n%s", name, args)
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		var config mermaidConfig
		if err := json.Unmarshal(raw, &config); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		edges := strings.Count(diagram.Source, "---")
		if config.MaxEdges <= edges || config.MaxTextSize <= len(diagram.Source) {
			t.Errorf("%s caps %d edges and %d characters; the chart has %d and %d", name, config.MaxEdges, config.MaxTextSize, edges, len(diagram.Source))
		}
		if config.HTMLLabels || config.Flowchart.HTMLLabels || config.Class.HTMLLabels {
			t.Errorf("%s keeps HTML labels: %s", name, raw)
		}
		if config.Look != "classic" || config.Layout != "dagre" {
			t.Errorf("%s does not ask for the classic look over dagre, whose outlines are plain strokes: %s", name, raw)
		}
		for chart, sizing := range map[string]nodeSizing{"flowchart": config.Flowchart.nodeSizing, "state": config.State} {
			written := `"` + chart + `":{`
			if chart == "flowchart" {
				written += `"htmlLabels":false,`
			}
			if sizing != mermaid11Sizing || !strings.Contains(string(raw), written+`"wrappingWidth":200,"minNodeWidth":0}`) {
				t.Errorf("%s does not size %s boxes as Mermaid 11 did, wrapping at 200 with no least width: %s", name, chart, raw)
			}
		}
	}
	if config := configFor(small.Source); config.MaxEdges > 10 {
		t.Errorf("a two-line chart is capped at %d edges, not sized to the chart", config.MaxEdges)
	}
}

// TestRenderForPandocDrawsDOTAndPlantUML checks the Markdown-reading engine
// is handed a filter swapping each fence for the image its tool drew.
func TestRenderForPandocDrawsDOTAndPlantUML(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	fakeSVGTool(t, dir, "dot", DotEnv)
	fakeJar(t, dir)
	fakeSVGTool(t, dir, "java", JavaEnv)
	capture := filepath.Join(dir, "capture")
	fakeTool(t, dir, "pandoc", PandocEnv,
		`pwd > "`+capture+`.dir"; cp "$(dirname "$1")/artwork.lua" "`+capture+`.lua"; out=""; while [ $# -gt 0 ]; do [ "$1" = "--output" ] && out="$2"; shift; done; printf '%%PDF-1.7 fake' > "$out"`+"\n")
	fakeTool(t, dir, "weasyprint", WeasyPrintEnv, "exit 0\n")
	for _, form := range []view.Form{view.FormDot, view.FormPlantUML} {
		if _, err := Render(t.Context(), telescopeDocument(t), "pandoc", Options{DiagramForm: form}); err != nil {
			t.Fatalf("Render %s: %v", form, err)
		}
		filter, err := os.ReadFile(capture + ".lua")
		if err != nil {
			t.Fatal(err)
		}
		images := fileRefs(captureDir(t, capture), []string{"diagram-1.svg", "diagram-2.svg"})
		for _, want := range []string{`local forms = {mermaid = true, dot = true, plantuml = true, d2 = true}`, `local images = {"` + images[0] + `", "` + images[1] + `"}`} {
			if !strings.Contains(string(filter), want) {
				t.Fatalf("%s filter lacks %q:\n%s", form, want, filter)
			}
		}
	}
}

// TestRenderDOTStyleReachesGraphviz checks the drawing style reaches the DOT
// figures a PDF draws: the page states it on each figure and dot is run with
// the Cameo source under `cameo`, with the Pilot look by default; a style
// there is none of is refused before any tool runs.
func TestRenderDOTStyleReachesGraphviz(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	fakeSVGTool(t, dir, "dot", DotEnv)
	capture := captureWeasyPrint(t, dir)
	for _, style := range []view.DrawingStyle{"", view.StyleCameo} {
		if _, err := Render(t.Context(), telescopeDocument(t), "weasyprint", Options{DiagramForm: view.FormDot, Style: style}); err != nil {
			t.Fatalf("Render(%q): %v", style, err)
		}
		page, _ := readCapture(t, capture)
		if strings.Contains(page, `data-style="cameo"`) != (style == view.StyleCameo) || strings.Contains(page, `<pre class="dot">`) {
			t.Fatalf("style %q page:\n%s", style, page)
		}
	}
	diagrams, err := docrender.Diagrams(telescopeDocument(t), docrender.DiagramOptions{Form: view.FormDot, Style: view.StyleCameo})
	if err != nil {
		t.Fatal(err)
	}
	images, err := drawDiagrams(context.Background(), dir, diagrams)
	if err != nil {
		t.Fatalf("drawDiagrams: %v", err)
	}
	source, err := os.ReadFile(filepath.Join(dir, strings.TrimSuffix(images[0], ".svg")+".dot"))
	if err != nil || !strings.Contains(string(source), `subgraph "cluster_frame"`) || !strings.Contains(string(source), `fontname="Arial"`) {
		t.Fatalf("dot input under cameo: %v\n%s", err, source)
	}
	_, err = Render(t.Context(), telescopeDocument(t), "weasyprint", Options{DiagramForm: view.FormDot, Style: "magicdraw"})
	if err == nil || !strings.Contains(err.Error(), `unknown drawing style "magicdraw"`) {
		t.Fatalf("an unknown drawing style: %v", err)
	}
}

// TestDefineMasksMovesD2MasksIntoDefs wraps the masks d2 writes after the
// connections in <defs>, leaves a mask already defined there alone, and
// does not rewrite an SVG without one.
func TestDefineMasksMovesD2MasksIntoDefs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "d.svg")
	write := func(svg string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(svg), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func() string {
		t.Helper()
		svg, err := os.ReadFile(path) // #nosec G304 -- a test file
		if err != nil {
			t.Fatal(err)
		}
		return string(svg)
	}

	write(`<svg xmlns="http://www.w3.org/2000/svg"><svg class="d2-1 d2-svg">
<path d="M 0 0 L 1 1" mask="url(#d2-1)" />
<mask id="d2-1" maskUnits="userSpaceOnUse" x="-17" y="-17" width="90" height="287">
<rect x="-17" y="-17" width="90" height="287" fill="white"></rect>
<rect x="18" y="116" width="21" height="21" fill="black"></rect>
</mask><mask id="d2-2"><rect fill="white"/></mask></svg></svg>`)
	if err := defineMasks(path); err != nil {
		t.Fatal(err)
	}
	got := read()
	for _, want := range []string{
		`<path d="M 0 0 L 1 1" mask="url(#d2-1)" />` + "\n" + `<defs><mask id="d2-1" maskUnits="userSpaceOnUse" x="-17" y="-17" width="90" height="287">`,
		`</mask></defs><defs><mask id="d2-2"><rect fill="white"/></mask></defs></svg></svg>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rewritten SVG lacks %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "<defs>"); n != 2 || strings.Count(got, "</defs>") != 2 {
		t.Errorf("want each of the two masks under its own <defs>, got %d:\n%s", n, got)
	}
	if strings.Count(got, `fill="black"`) != 1 || strings.Count(got, "<mask") != 2 {
		t.Errorf("the masks' contents must be kept:\n%s", got)
	}

	write(`<svg xmlns="http://www.w3.org/2000/svg"><defs>
	<mask id="m"><rect/></mask></defs><rect mask="url(#m)"/></svg>`)
	if err := defineMasks(path); err != nil {
		t.Fatal(err)
	}
	if got := read(); strings.Count(got, "<defs>") != 1 {
		t.Errorf("a mask already under <defs> was wrapped again:\n%s", got)
	}

	plain := `<svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`
	write(plain)
	if err := defineMasks(path); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != plain {
		t.Errorf("an SVG without masks was rewritten:\n%s", got)
	}

	if err := defineMasks(filepath.Join(dir, "missing.svg")); err == nil {
		t.Error("a missing SVG must be an error")
	}
}

// A drawn view names each picture by the path of the model stating it, which need not be
// under the working directory the relative ones resolve against: that picture is drawn too.
func TestEmbedImagesDrawsAPictureBesideAModelElsewhere(t *testing.T) {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	picture := filepath.Join(t.TempDir(), "mark.png")
	if err := os.WriteFile(picture, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "diagram-1.svg")
	if err := os.WriteFile(path, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><image href="`+filepath.ToSlash(picture)+`"/></svg>`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := embedImages(path, t.TempDir()); err != nil {
		t.Fatalf("embedImages: %v", err)
	}
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<image href="data:image/png;base64,` + base64.StdEncoding.EncodeToString(data.Bytes()) + `"/>`; !strings.Contains(string(out), want) {
		t.Errorf("the picture is not drawn:\n%s", out)
	}
}
