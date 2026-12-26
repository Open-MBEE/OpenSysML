package docpdf

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/doc/docrender"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

func TestEngineNamed(t *testing.T) {
	for _, name := range Engines() {
		c, err := EngineNamed(name)
		if err != nil || c.Name() != name {
			t.Fatalf("EngineNamed(%q): %v, %v", name, c, err)
		}
	}
	c, err := EngineNamed("")
	if err != nil || c.Name() != Engines()[0] {
		t.Fatalf("default engine: %v, %v", c, err)
	}
	_, err = EngineNamed("latex")
	var docErr *Error
	if !errors.As(err, &docErr) || docErr.Kind != ErrorUnknownEngine {
		t.Fatalf("unknown engine: got %v", err)
	}
	if !strings.Contains(err.Error(), "weasyprint, pandoc, prince") {
		t.Fatalf("unknown-engine message: %q", err.Error())
	}
}

func TestConverterCapabilities(t *testing.T) {
	want := map[string]Capabilities{
		"weasyprint": {Input: InputHTML, Tools: []string{"weasyprint"}},
		"pandoc":     {Input: InputMarkdown, Tools: []string{"pandoc", "weasyprint"}, NativeOptions: true},
		"prince":     {Input: InputHTML, Tools: []string{"prince"}},
	}
	for _, name := range Engines() {
		c, err := EngineNamed(name)
		if err != nil {
			t.Fatalf("EngineNamed(%q): %v", name, err)
		}
		got := c.Capabilities()
		if got.Input != want[name].Input || got.NativeOptions != want[name].NativeOptions ||
			strings.Join(got.Tools, ",") != strings.Join(want[name].Tools, ",") {
			t.Fatalf("%s capabilities: got %+v, want %+v", name, got, want[name])
		}
	}
}

func TestRenderToolMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, tool := range []string{PandocEnv, WeasyPrintEnv, PrinceEnv, MermaidEnv} {
		t.Setenv(tool, "")
	}
	document := plainDocument(t)
	for _, engine := range Engines() {
		_, err := Render(t.Context(), document, engine, Options{})
		var docErr *Error
		if !errors.As(err, &docErr) || docErr.Kind != ErrorToolMissing {
			t.Fatalf("engine %s: got %v, want ErrorToolMissing", engine, err)
		}
		if !strings.Contains(err.Error(), "the "+engine+" engine needs") {
			t.Fatalf("engine %s: message %q", engine, err.Error())
		}
		if !strings.Contains(err.Error(), "-pdf-engine") {
			t.Fatalf("engine %s: message misses the remedy: %q", engine, err.Error())
		}
	}
}

// TestRenderUnsupportedOptionBeforeTools checks an option pandoc cannot take
// is reported as such even when pandoc itself is not installed.
func TestRenderUnsupportedOptionBeforeTools(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv(PandocEnv, "")
	document := plainDocument(t)
	for option, opts := range map[string]Options{
		"-html-theme":          {Theme: "report"},
		"-html-no-default-css": {NoDefaultStylesheet: true},
	} {
		_, err := Render(t.Context(), document, "pandoc", opts)
		var docErr *Error
		if !errors.As(err, &docErr) || docErr.Kind != ErrorUnsupportedOption {
			t.Fatalf("%s: got %v, want ErrorUnsupportedOption", option, err)
		}
		if docErr.Option != option || !strings.Contains(err.Error(), option) {
			t.Fatalf("%s: error names %q: %v", option, docErr.Option, err)
		}
	}
}

// TestRenderMalformedStylesheetEveryEngine checks a reader stylesheet the HTML
// backend rejects is rejected ahead of every engine, tools present or not,
// while an empty inline sheet stays a stylesheet for the Markdown-reading one.
func TestRenderMalformedStylesheetEveryEngine(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for _, tool := range []string{PandocEnv, WeasyPrintEnv, PrinceEnv} {
		t.Setenv(tool, "")
	}
	document := plainDocument(t)
	malformed := map[docrender.ErrorKind]docrender.Stylesheet{
		docrender.ErrorAmbiguousStylesheet: {Content: "body { color: red }", Href: "theme.css"},
		docrender.ErrorEmptyStylesheet:     {},
		docrender.ErrorUnsafeStylesheet:    docrender.InlineStylesheet("</style><script>"),
	}
	for _, engine := range Engines() {
		for kind, sheet := range malformed {
			_, err := Render(t.Context(), document, engine, Options{Stylesheets: []docrender.Stylesheet{sheet}})
			var renderErr *docrender.Error
			if !errors.As(err, &renderErr) || renderErr.Kind != kind {
				t.Fatalf("engine %s, %s: got %v, want %s", engine, kind, err, kind)
			}
		}
	}

	fakeTool(t, dir, "pandoc", PandocEnv,
		`echo "$@" > "`+dir+`/args"; out=""; while [ $# -gt 0 ]; do [ "$1" = "--output" ] && out="$2"; shift; done; printf '%%PDF-1.7 fake' > "$out"`+"\n")
	fakeTool(t, dir, "weasyprint", WeasyPrintEnv, "exit 0\n")
	if _, err := Render(t.Context(), document, "pandoc", Options{Stylesheets: []docrender.Stylesheet{docrender.InlineStylesheet("")}}); err != nil {
		t.Fatalf("empty inline stylesheet for pandoc: %v", err)
	}
	args, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "--include-in-header reader-stylesheets.html") {
		t.Fatalf("pandoc arguments lack the empty reader stylesheet: %s", args)
	}
}

// TestRenderBaseDirEveryEngine checks each engine is handed BaseDir as the
// base URL for the document's relative references, so a reader sheet's
// url() and @import resolve beside the PDF as they do beside an HTML page,
// while the working directory's own files are referenced by absolute file URL.
func TestRenderBaseDirEveryEngine(t *testing.T) {
	dir := t.TempDir()
	fakeMermaid(t, dir)
	out := filepath.Join(dir, "out")
	if err := os.Mkdir(out, 0o750); err != nil {
		t.Fatal(err)
	}
	base := "file://" + filepath.ToSlash(out) + "/"
	sheets := []docrender.Stylesheet{
		docrender.InlineStylesheet("@import url(\"beside.css\");\n.sysml-title::before { content: url(mark.png) }\n"),
		docrender.LinkedStylesheet("https://example.test/site.css"),
	}
	document := telescopeDocument(t)
	capture := filepath.Join(dir, "capture")
	record := `echo "$@" > "` + capture + `.args"; pwd > "` + capture + `.dir"; cp "$1" "` + capture + `.in"; `
	writePDF := `out="$2"; while [ $# -gt 0 ]; do case "$1" in --output|-o) out="$2";; esac; shift; done; printf '%%PDF-1.7 fake' > "$out"` + "\n"
	fakeTool(t, dir, "weasyprint", WeasyPrintEnv, record+writePDF)
	fakeTool(t, dir, "prince", PrinceEnv, record+writePDF)
	fakeTool(t, dir, "pandoc", PandocEnv, record+`cp "$(pwd)/reader-stylesheets.html" "`+capture+`.head"; `+writePDF)

	for _, engine := range []string{"weasyprint", "prince"} {
		if _, err := Render(t.Context(), document, engine, Options{Stylesheets: sheets, BaseDir: out}); err != nil {
			t.Fatalf("%s: Render: %v", engine, err)
		}
		args, err := os.ReadFile(capture + ".args")
		if err != nil {
			t.Fatal(err)
		}
		want := "document.html document.pdf --base-url " + base
		if engine == "prince" {
			want = "document.html -o document.pdf --baseurl=" + base
		}
		if strings.TrimSpace(string(args)) != want {
			t.Errorf("%s arguments: got %q, want %q", engine, strings.TrimSpace(string(args)), want)
		}
		page, err := os.ReadFile(capture + ".in")
		if err != nil {
			t.Fatal(err)
		}
		images := fileRefs(captureDir(t, capture), []string{"diagram-1.svg", "diagram-2.svg"})
		for _, want := range []string{
			docrender.StylesheetMarkup(sheets),
			`<img src="` + images[0] + `" alt="Imaging chain interconnection">`,
			`<img src="` + images[1] + `" alt="Observatory states, left to right">`,
		} {
			if !strings.Contains(string(page), want) {
				t.Errorf("%s page lacks %q:\n%s", engine, want, page)
			}
		}
		if strings.Contains(string(page), filepath.ToSlash(out)) {
			t.Errorf("%s page references the output directory:\n%s", engine, page)
		}
	}

	if _, err := Render(t.Context(), document, "pandoc", Options{Stylesheets: sheets, BaseDir: out}); err != nil {
		t.Fatalf("pandoc: Render: %v", err)
	}
	args, err := os.ReadFile(capture + ".args")
	if err != nil {
		t.Fatal(err)
	}
	work := captureDir(t, capture)
	for _, want := range []string{
		"--css " + fileURL(filepath.Join(work, "pandoc.css")),
		"--resource-path . --resource-path " + out + " ",
		"--pdf-engine-opt=--base-url=" + base,
		"--include-in-header reader-stylesheets.html",
	} {
		if !strings.Contains(string(args), want) {
			t.Errorf("pandoc arguments lack %q: %s", want, args)
		}
	}
	if strings.Contains(string(args), "--css reader") {
		t.Errorf("pandoc links a reader sheet as a file, whose url() would resolve beside it: %s", args)
	}
	head, err := os.ReadFile(capture + ".head")
	if err != nil {
		t.Fatal(err)
	}
	if string(head) != docrender.StylesheetMarkup(sheets) {
		t.Errorf("pandoc header include is not the reader's sheets as the HTML backend attaches them:\n%s", head)
	}

	if _, err := Render(t.Context(), document, "weasyprint", Options{}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if args, err = os.ReadFile(capture + ".args"); err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if want := "--base-url file://" + filepath.ToSlash(cwd) + "/"; !strings.HasSuffix(strings.TrimSpace(string(args)), want) {
		t.Errorf("BaseDir unset: got %q, want the current directory %q", args, want)
	}
}

// fakeTool writes an executable shell script into dir and points envVar at it.
func fakeTool(t *testing.T, dir, name, envVar, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake tool scripts need a POSIX shell")
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o700); err != nil { // #nosec G306 -- the fake tool must be executable
		t.Fatal(err)
	}
	t.Setenv(envVar, path)
}

// fakeMermaid installs an mmdc stand-in that writes an empty SVG.
func fakeMermaid(t *testing.T, dir string) {
	t.Helper()
	fakeTool(t, dir, "mmdc", MermaidEnv, `out=""
while [ $# -gt 0 ]; do [ "$1" = "--output" ] && out="$2"; shift; done
printf '<svg xmlns="http://www.w3.org/2000/svg"/>' > "$out"
`)
}

// captureWeasyPrint installs a weasyprint stand-in that keeps the page it is
// handed and a listing of the working directory beside capture, and writes a
// fake PDF; the page and listing are returned by readCapture.
func captureWeasyPrint(t *testing.T, dir string) string {
	t.Helper()
	capture := filepath.Join(dir, "capture")
	fakeTool(t, dir, "weasyprint", WeasyPrintEnv,
		`cp "$1" "`+capture+`.html"; ls -R "$(dirname "$1")" > "`+capture+`.ls"; pwd > "`+capture+`.dir"; echo "$@" > "`+capture+`.args"; printf '%%PDF-1.7 fake' > "$2"`+"\n")
	return capture
}

// captureDir is the working directory a capturing fake tool ran in.
func captureDir(t *testing.T, capture string) string {
	t.Helper()
	dir, err := os.ReadFile(capture + ".dir")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(dir))
}

func readCapture(t *testing.T, capture string) (page, listing string) {
	t.Helper()
	html, err := os.ReadFile(capture + ".html")
	if err != nil {
		t.Fatal(err)
	}
	ls, err := os.ReadFile(capture + ".ls")
	if err != nil {
		t.Fatal(err)
	}
	return string(html), string(ls)
}

func TestRenderWithFakeConverter(t *testing.T) {
	dir := t.TempDir()
	capture := captureWeasyPrint(t, dir)
	pdf, err := Render(t.Context(), plainDocument(t), "weasyprint", Options{TOC: true, TitlePage: true, NumberSections: true})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.HasPrefix(string(pdf), "%PDF-") {
		t.Fatalf("output is no PDF: %q", pdf)
	}
	page, _ := readCapture(t, capture)
	for _, want := range []string{
		"<!DOCTYPE html>",
		`<article class="sysml-document"`,
		`<header class="sysml-title-page">`,
		`<p class="sysml-paragraph" data-content="paragraph" data-name="intro">One paragraph.</p>`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("page missing %q:\n%s", want, page)
		}
	}
}

// TestRenderHTMLIsTheBackendsPage checks that an HTML-reading engine is
// handed the HTML backend's markup — its vocabulary, its default sheet — and
// the print stylesheet over it, with no markup of the PDF backend's own.
func TestRenderHTMLIsTheBackendsPage(t *testing.T) {
	dir := t.TempDir()
	fakeMermaid(t, dir)
	capture := captureWeasyPrint(t, dir)
	document := telescopeDocument(t)
	if _, err := Render(t.Context(), document, "weasyprint", Options{TitlePage: true, TOC: true, NumberSections: true}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	page, listing := readCapture(t, capture)
	images := fileRefs(captureDir(t, capture), []string{"diagram-1.svg", "diagram-2.svg"})
	want, err := docrender.HTML(document, docrender.HTMLOptions{
		TitlePage: true, TOC: true, NumberSections: true,
		Stylesheets:   []docrender.Stylesheet{docrender.InlineStylesheet(PrintStylesheet)},
		DiagramImages: images,
	})
	if err != nil {
		t.Fatal(err)
	}
	if page != want {
		t.Fatalf("page differs from the HTML backend's with the print stylesheet:\n%s", page)
	}
	for _, want := range []string{
		`<img src="` + images[0] + `" alt="Imaging chain interconnection">`,
		`<img src="` + images[1] + `" alt="Observatory states, left to right">`,
		`<dt class="sysml-term">M3|*</dt>`,
		`<caption class="sysml-caption">All subsystems by mass</caption>`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("page missing %q:\n%s", want, page)
		}
	}
	for _, stray := range []string{`<pre class="mermaid">`, "flowchart", `class="caption"`, " style=\""} {
		if strings.Contains(page, stray) {
			t.Fatalf("page carries %q:\n%s", stray, page)
		}
	}
	for _, want := range []string{"diagram-1.mmd", "diagram-1.json", "diagram-1.svg", "diagram-2.svg", "diagram-2.json"} {
		if !strings.Contains(listing, want) {
			t.Fatalf("working directory lacks %s:\n%s", want, listing)
		}
	}
	if strings.Contains(listing, "diagram-3") {
		t.Fatalf("more diagrams drawn than the document has:\n%s", listing)
	}
}

// TestPrintStylesheetContract holds the print stylesheet to the HTML
// backend's override contract: a later cascade layer, declared before use
// ahead of the theme companions' layer, every value a --sysml-* token, and
// the reader's sheets after it unlayered.
func TestPrintStylesheetContract(t *testing.T) {
	sheet := PrintStylesheet
	layer := "@layer opensysml-print"
	if !strings.HasPrefix(strings.TrimSpace(stripCSSComments(sheet)), layer+", opensysml-print-theme;") {
		t.Fatalf("print stylesheet does not declare its layer first, ahead of the theme companions' layer:\n%.200s", sheet)
	}
	if strings.Contains(sheet, "@layer opensysml-print-theme {") {
		t.Fatal("print stylesheet writes into the theme companions' layer")
	}
	if !strings.Contains(sheet, layer+" {") {
		t.Fatal("print stylesheet has no layered block")
	}
	if !strings.Contains(sheet, "@page {") {
		t.Fatal("print stylesheet sets no page")
	}
	if strings.Contains(sheet, "!important") {
		t.Fatal("print stylesheet uses !important")
	}
	tokenless := regexp.MustCompile(`(?m)^\s{4,}([a-z-]+):\s*([^;]+);`)
	for _, m := range tokenless.FindAllStringSubmatch(sheet, -1) {
		property, value := m[1], m[2]
		if strings.HasPrefix(property, "--") || strings.Contains(value, "var(--sysml-") {
			continue
		}
		switch property {
		case "content", "display", "flex-direction", "justify-content", "text-align", "box-sizing",
			"break-after", "break-before", "break-inside", "page-break-after", "page-break-before", "page-break-inside",
			"white-space", "overflow-wrap", "word-break", "orphans", "widows", "max-width", "height", "margin", "padding",
			"border-collapse", "size", "overflow-x", "line-height", "text-decoration", "page":
			continue
		}
		t.Errorf("declaration %s: %s resolves through no --sysml-* token", property, value)
	}
	page, err := docrender.HTML(plainDocument(t), pageOptions(t, Options{
		Stylesheets: []docrender.Stylesheet{docrender.InlineStylesheet(".sysml-document { color: red }")},
	}, t.TempDir(), nil, formulas{}))
	if err != nil {
		t.Fatal(err)
	}
	def := strings.Index(page, "@layer opensysml {")
	printLayer := strings.Index(page, "@layer opensysml-print {")
	reader := strings.Index(page, ".sysml-document { color: red }")
	if def < 0 || printLayer < def || reader < printLayer {
		t.Fatalf("stylesheet order default=%d printLayer=%d reader=%d:\n%s", def, printLayer, reader, page)
	}
	if strings.Count(page, "@layer opensysml-print {") != 1 {
		t.Fatal("print stylesheet inlined more than once")
	}
	if strings.Contains(page[reader:], "@layer") {
		t.Fatal("the reader's stylesheet is layered")
	}
}

// TestPrintStylesheetKeepsTablesWithinThePage checks the page handed to the
// engines sizes a table to the text width, wraps a cell at word boundaries and
// breaks only a token that fits no line, so a list of qualified names cannot
// push columns off the page while the columns keep their word widths, repeats
// the header on every page, and keeps each row, but not a whole table, on one
// page.
func TestPrintStylesheetKeepsTablesWithinThePage(t *testing.T) {
	page, err := docrender.HTML(plainDocument(t), pageOptions(t, Options{}, t.TempDir(), nil, formulas{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--sysml-table-width: 100%;",
		"width: var(--sysml-table-width);",
		".sysml-document .sysml-table th,\n  .sysml-document .sysml-table td {\n    overflow-wrap: break-word;",
		".sysml-document .sysml-table thead {\n    display: table-header-group;",
		".sysml-document .sysml-table tr,",
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("page lacks %q: a wide cell would run off the page or a row split across pages", want)
		}
	}
	rows := strings.Index(page, ".sysml-document .sysml-table tr,")
	if avoid := strings.Index(page[rows:], "break-inside: avoid;"); avoid < 0 || avoid > 200 {
		t.Fatalf("table rows are not kept on one page:\n%s", page[rows:rows+300])
	}
	for _, rule := range strings.Split(stripCSSComments(PrintStylesheet), "}") {
		if strings.Contains(rule, "break-inside: avoid") && regexp.MustCompile(`\.sysml-table\s*[,{]`).MatchString(rule) {
			t.Fatalf("a table is kept whole, so a long one cannot split between rows:%s}", rule)
		}
	}
}

// TestPrintStylesheetSetsWideTablesLandscape checks the page handed to the
// engines sets a table of seven or more columns on a landscape page with the
// heading and lead-in paragraph ahead of it, at a fixed layout whose first
// column keeps a readable width, steps down at eleven, and selects by class.
func TestPrintStylesheetSetsWideTablesLandscape(t *testing.T) {
	page, err := docrender.HTML(plainDocument(t), pageOptions(t, Options{}, t.TempDir(), nil, formulas{}))
	if err != nil {
		t.Fatal(err)
	}
	wide := ".sysml-table:is(.sysml-table-wide, .sysml-table-landscape)"
	dense := ".sysml-table:is(.sysml-table-wide, .sysml-table-dense)"
	for _, want := range []string{
		"@page wide {\n    size: var(--sysml-page-size) landscape;",
		"page: main;",
		"--sysml-wide-table-font-size: 9pt;",
		"--sysml-dense-table-font-size: 8pt;",
		"--sysml-wide-table-layout: fixed;",
		".sysml-document " + wide + " {\n    page: wide;\n    table-layout: var(--sysml-wide-table-layout);\n    width: var(--sysml-table-width);",
		".sysml-document " + wide + ",\n  .sysml-document " + wide + " :is(th, td) {\n    font-size: var(--sysml-wide-table-font-size);",
		".sysml-document " + wide + " thead > tr > th:first-child {\n    width: var(--sysml-first-column-width);",
		".sysml-document " + dense + ",\n  .sysml-document " + dense + " :is(th, td) {\n    font-size: var(--sysml-dense-table-font-size);",
		".sysml-document p:has(+ " + wide + "),\n" +
			"  .sysml-document :is(h1, h2, h3, h4, h5, h6):has(+ " + wide + "),\n" +
			"  .sysml-document :is(h1, h2, h3, h4, h5, h6):has(+ p:has(+ " + wide + ")) {\n    page: wide;",
		".sysml-document h6 {\n    font-family: var(--sysml-font-heading);\n    line-height: 1.2;\n    break-after: avoid;",
		".sysml-document p:has(+ .sysml-table) {\n    break-after: avoid;",
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("page lacks %q", want)
		}
	}
	if strings.Contains(stripCSSComments(PrintStylesheet), "+ p + ") {
		t.Fatal("print stylesheet chains sibling combinators inside :has(), which cssselect2 evaluates against the first sibling alone")
	}
}

// TestPandocStylesheetSetsWideTablesLandscape checks pandoc's stylesheet holds
// the same wide-table contract over pandoc's HTML: a landscape page for a
// seven-column table with the heading, caption and group key ahead of it, and
// keep-with-next for headings and captions apart from table-class selection.
func TestPandocStylesheetSetsWideTablesLandscape(t *testing.T) {
	css := stripCSSComments(pandocStylesheet)
	wide := "table.sysml-table-landscape"
	for _, want := range []string{
		"@page wide { size: A4 landscape; }",
		"body {\n  font-family: \"Times New Roman\", Times, \"Liberation Serif\", \"Nimbus Roman\", serif;\n  font-size: 11pt;\n  line-height: 1.45;\n  page: main;\n}",
		wide + " { page: wide; font-size: 9pt; table-layout: fixed; }",
		wide + " thead > tr > th:first-child { width: 22%; }",
		"table.sysml-table-dense { font-size: 8pt; }",
		"p:has(+ " + wide + "),",
		"p:has(.caption):has(+ p:has(+ " + wide + ")),",
		":is(h1, h2, h3, h4, h5, h6):has(+ p:has(.caption):has(+ p:has(+ " + wide + "))) { page: wide; }",
		"th {\n  background: #eeeeee;\n  overflow-wrap: normal;\n}",
		"h1, h2, h3, h4, h5, h6 {\n  font-family: Arial, Helvetica, \"Liberation Sans\", \"Nimbus Sans\", sans-serif;\n  line-height: 1.2;\n  break-after: avoid;",
		"pre, code { font-family: \"Courier New\", Courier, \"Liberation Mono\", \"Nimbus Mono PS\", monospace; }",
		"p:has(.caption) { break-after: avoid; page-break-after: avoid; }\np:has(+ table) { break-after: avoid; page-break-after: avoid; }",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("pandoc stylesheet lacks %q", want)
		}
	}
	if strings.Contains(css, "+ p + ") {
		t.Fatal("pandoc stylesheet chains sibling combinators inside :has(), which cssselect2 evaluates against the first sibling alone")
	}
}

// TestPandocStylesheetKeepsTablesWithinThePage checks pandoc's stylesheet
// holds the same table contract as the print stylesheet: full text width,
// wrapped long tokens, and rows kept on one page rather than a whole table.
func TestPandocStylesheetKeepsTablesWithinThePage(t *testing.T) {
	css := stripCSSComments(pandocStylesheet)
	for _, want := range []string{
		"table {\n  border-collapse: collapse;\n  margin: 0.8em 0;\n  width: 100%;\n}",
		"tr {\n  break-inside: avoid;\n  page-break-inside: avoid;\n}",
		"th, td {\n  border: 0.5pt solid #666666;\n  padding: 0.3em 0.6em;\n  text-align: left;\n  overflow-wrap: break-word;\n}",
		"thead { display: table-header-group; }",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("pandoc stylesheet lacks %q: a wide cell would run off the page or a row split across pages", want)
		}
	}
}

// TestStylesheetsKeepFiguresWithinThePage checks both print stylesheets bound
// a drawn figure by the page's height as well as its width and keep it whole,
// so a tall graph is scaled onto one page with its caption rather than cut.
func TestStylesheetsKeepFiguresWithinThePage(t *testing.T) {
	opts, err := htmlOptions(Options{}, false, t.TempDir(), "", nil, formulas{})
	if err != nil {
		t.Fatal(err)
	}
	page, err := docrender.HTML(plainDocument(t), opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--sysml-image-height: 85vh;",
		".sysml-document .sysml-diagram img {\n    max-width: var(--sysml-image-width);\n    max-height: var(--sysml-image-height);",
		".sysml-document .sysml-diagram,\n",
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("page lacks %q: a tall figure would run past the page's foot", want)
		}
	}
	css := stripCSSComments(pandocStylesheet)
	for _, want := range []string{
		"figure { margin: 0.8em 0; break-inside: avoid; page-break-inside: avoid; }",
		"figure img, p img { max-width: 100%; max-height: 85vh; }",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("pandoc stylesheet lacks %q: a tall figure would run past the page's foot", want)
		}
	}
}

func stripCSSComments(css string) string {
	return regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(css, "")
}

// pageOptions is htmlOptions for options a test knows to be well-formed.
func pageOptions(t *testing.T, opts Options, dir string, images []string, math formulas) docrender.HTMLOptions {
	t.Helper()
	htmlOpts, err := htmlOptions(opts, false, dir, "", images, math)
	if err != nil {
		t.Fatalf("htmlOptions: %v", err)
	}
	return htmlOpts
}

// TestRenderReaderStylesheets checks -html-css reaches the PDF page as it
// reaches the HTML form: inline sheets inlined, linked sheets linked, in
// order, after the bundled sheets; and that those follow in cascade order,
// theme under print stylesheet under the theme's print companion under the
// formula stylesheet, with -html-no-default-css leaving every one of them out.
func TestRenderReaderStylesheets(t *testing.T) {
	dir := t.TempDir()
	fakeKatex(t, dir)
	capture := captureWeasyPrint(t, dir)
	if _, err := Render(t.Context(), mathDocument(t), "weasyprint", Options{
		Theme: "report",
		Stylesheets: []docrender.Stylesheet{
			docrender.InlineStylesheet(".sysml-document { --sysml-accent: teal }"),
			docrender.LinkedStylesheet("https://example.com/house.css"),
		},
	}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	page, _ := readCapture(t, capture)
	order := []string{
		"@layer opensysml {", "/* report:", "@layer opensysml-print {", "@layer opensysml-print-theme {",
		"katex/katex.min.css", ".sysml-document { --sysml-accent: teal }", `<link rel="stylesheet" href="https://example.com/house.css">`,
	}
	last := -1
	for _, want := range order {
		at := strings.Index(page, want)
		if at <= last {
			t.Fatalf("%q out of order (at %d, after %d):\n%s", want, at, last, page)
		}
		last = at
	}
	for _, once := range order[2:5] {
		if strings.Count(page, once) != 1 {
			t.Errorf("%q on the page %d times, want once", once, strings.Count(page, once))
		}
	}
	theme, err := docrender.ThemeStylesheet("report")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page, theme) {
		t.Fatal("theme not laid under the print stylesheet")
	}
	companion, err := docrender.ThemePrintStylesheet("report")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page, "<style>\n"+strings.TrimRight(companion, "\n")+"\n</style>") {
		t.Fatalf("theme's print companion not inlined whole after the print stylesheet:\n%s", page)
	}
	if strings.Count(page, "@layer opensysml-print, opensysml-print-theme;") != 1 {
		t.Fatalf("print stylesheet does not declare the companion's layer after its own:\n%s", page)
	}

	if _, err := Render(t.Context(), plainDocument(t), "weasyprint", Options{Theme: "modern"}); err != nil {
		t.Fatalf("Render with a theme without a companion: %v", err)
	}
	page, _ = readCapture(t, capture)
	if strings.Contains(page, "@layer opensysml-print-theme {") || !strings.Contains(page, "/* modern:") {
		t.Fatalf("a theme without a print companion gets none:\n%s", page)
	}

	if _, err := Render(t.Context(), plainDocument(t), "weasyprint", Options{
		Theme:               "report",
		NoDefaultStylesheet: true,
		Stylesheets:         []docrender.Stylesheet{docrender.InlineStylesheet("@page { size: letter }")},
	}); err != nil {
		t.Fatalf("Render without default stylesheet: %v", err)
	}
	page, _ = readCapture(t, capture)
	if strings.Contains(page, "@layer") || strings.Contains(page, "/* report:") || !strings.Contains(page, "@page { size: letter }") {
		t.Fatalf("page without the default stylesheet:\n%s", page)
	}
}

// TestRenderDiagramFormKeepsSourceForOtherForms checks that a document whose
// diagrams are asked for as DOT, PlantUML or D2 renders without Graphviz, the
// PlantUML jar or d2, showing each diagram as source, and looks for no Mermaid CLI.
func TestRenderDiagramFormKeepsSourceForOtherForms(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	capture := captureWeasyPrint(t, dir)
	for _, form := range []view.Form{view.FormDot, view.FormPlantUML, view.FormD2} {
		if _, err := Render(t.Context(), telescopeDocument(t), "weasyprint", Options{DiagramForm: form}); err != nil {
			t.Fatalf("Render %s: %v", form, err)
		}
		page, listing := readCapture(t, capture)
		if strings.Count(page, `<pre class="`+string(form)+`">`) != 2 || strings.Contains(page, "<img") {
			t.Fatalf("%s page:\n%s", form, page)
		}
		if strings.Contains(listing, "diagram-") {
			t.Fatalf("%s drew a diagram:\n%s", form, listing)
		}
	}
}

func TestRenderRejectsCaseAndMixedD2AndReportsMissingConverter(t *testing.T) {
	for _, test := range []struct {
		kind   view.Kind
		render string
	}{
		{kind: view.KindCase, render: "asCaseDiagram"},
		{kind: view.KindMixed, render: "asMixedDiagram"},
	} {
		t.Run(string(test.kind), func(t *testing.T) {
			t.Setenv(WeasyPrintEnv, filepath.Join(t.TempDir(), "missing-weasyprint"))
			document := sourceDocument(t, "unsupported.sysml", `package Unsupported {
				private import Views::*;
				private import OpenSysMLRenderings::*;
				private import DocumentQueries::*;
				use case def Inspection;
				view DiagramView {
					expose Inspection;
					render `+test.render+`;
				}
				part def Report :> Document {
					attribute redefines title = "Unsupported diagrams";
					part diagram : Diagram {
						ref redefines source = DiagramView;
					}
				}
			}`, "Unsupported::Report")
			_, err := Render(t.Context(), document, "weasyprint", Options{DiagramForm: view.FormD2})
			var renderErr *docrender.Error
			if !errors.As(err, &renderErr) || renderErr.Kind != docrender.ErrorUnrenderableForm ||
				renderErr.Actual != string(test.kind) || renderErr.DiagramForm != view.FormD2 {
				t.Fatalf("Render: got %v, want typed refusal for %s as d2", err, test.kind)
			}
			var docErr *Error
			if !errors.As(err, &docErr) || docErr.Kind != ErrorToolMissing {
				t.Fatalf("Render: got %v, want the missing converter reported beside the refusal", err)
			}
		})
	}
}

func TestRenderDiagramToolMissing(t *testing.T) {
	dir := t.TempDir()
	fakeTool(t, dir, "weasyprint", WeasyPrintEnv, `printf '%%PDF-1.7 fake' > "$2"`+"\n")
	t.Setenv(MermaidEnv, filepath.Join(dir, "no-mmdc-here"))
	_, err := Render(t.Context(), telescopeDocument(t), "weasyprint", Options{})
	var docErr *Error
	if !errors.As(err, &docErr) || docErr.Kind != ErrorToolMissing {
		t.Fatalf("got %v, want ErrorToolMissing", err)
	}
	if !strings.Contains(err.Error(), "diagrams") || !strings.Contains(err.Error(), "mmdc") {
		t.Fatalf("diagram-tool message: %q", err.Error())
	}
}

func TestRenderDiagramToolWritesNothing(t *testing.T) {
	dir := t.TempDir()
	fakeTool(t, dir, "mmdc", MermaidEnv, "exit 0\n")
	fakeTool(t, dir, "weasyprint", WeasyPrintEnv, `printf '%%PDF-1.7 fake' > "$2"`+"\n")
	_, err := Render(t.Context(), telescopeDocument(t), "weasyprint", Options{})
	var docErr *Error
	if !errors.As(err, &docErr) || docErr.Kind != ErrorToolFailed || docErr.Tool != "mmdc" {
		t.Fatalf("got %v, want ErrorToolFailed for mmdc", err)
	}
	if !strings.Contains(docErr.Detail, "wrote no SVG") || !strings.Contains(docErr.Detail, "diagram 1") {
		t.Fatalf("detail %q", docErr.Detail)
	}
}

func TestRenderToolFailed(t *testing.T) {
	dir := t.TempDir()
	fakeTool(t, dir, "weasyprint", WeasyPrintEnv, `echo "boom: bad input" >&2
exit 3
`)
	_, err := Render(t.Context(), plainDocument(t), "weasyprint", Options{})
	var docErr *Error
	if !errors.As(err, &docErr) || docErr.Kind != ErrorToolFailed {
		t.Fatalf("got %v, want ErrorToolFailed", err)
	}
	if !strings.Contains(docErr.Detail, "boom: bad input") {
		t.Fatalf("stderr not carried: %q", docErr.Detail)
	}
}

func TestRenderNoPDF(t *testing.T) {
	dir := t.TempDir()
	fakeTool(t, dir, "weasyprint", WeasyPrintEnv, "exit 0\n")
	_, err := Render(t.Context(), plainDocument(t), "weasyprint", Options{})
	var docErr *Error
	if !errors.As(err, &docErr) || docErr.Kind != ErrorNoPDF {
		t.Fatalf("got %v, want ErrorNoPDF", err)
	}
}

func TestRenderNilDocument(t *testing.T) {
	dir := t.TempDir()
	fakeTool(t, dir, "weasyprint", WeasyPrintEnv, "exit 0\n")
	_, err := Render(t.Context(), nil, "weasyprint", Options{})
	var docErr *docrender.Error
	if !errors.As(err, &docErr) || docErr.Kind != docrender.ErrorNilDocument {
		t.Fatalf("got %v, want docrender.ErrorNilDocument", err)
	}
}

// TestRenderForPandoc checks the Markdown-reading path: the Markdown
// backend's text handed over as written, with pandoc's own stylesheet and a
// Lua filter that swaps the drawn diagrams in for their fences.
func TestRenderForPandoc(t *testing.T) {
	dir := t.TempDir()
	fakeMermaid(t, dir)
	capture := filepath.Join(dir, "capture")
	fakeTool(t, dir, "pandoc", PandocEnv,
		`echo "$@" > "`+capture+`.args"; pwd > "`+capture+`.dir"; cp "$1" "`+capture+`.md"; cp "$(dirname "$1")/artwork.lua" "`+capture+`.lua"; cp "$(dirname "$1")/pandoc.css" "`+capture+`.css"; out=""; while [ $# -gt 0 ]; do [ "$1" = "--output" ] && out="$2"; shift; done; printf '%%PDF-1.7 fake' > "$out"`+"\n")
	fakeTool(t, dir, "weasyprint", WeasyPrintEnv, "exit 0\n")
	document := telescopeDocument(t)
	if _, err := Render(t.Context(), document, "pandoc", Options{TitlePage: true, TOC: true, NumberSections: true}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	args, err := os.ReadFile(capture + ".args")
	if err != nil {
		t.Fatal(err)
	}
	work := captureDir(t, capture)
	for _, want := range []string{"--css " + fileURL(filepath.Join(work, "pandoc.css")), "--lua-filter artwork.lua", "--toc", "--number-sections", "--pdf-engine "} {
		if !strings.Contains(string(args), want) {
			t.Fatalf("pandoc arguments lack %q: %s", want, args)
		}
	}
	md, err := os.ReadFile(capture + ".md")
	if err != nil {
		t.Fatal(err)
	}
	want, err := docrender.Markdown(document, docrender.MarkdownOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if string(md) != want {
		t.Fatalf("pandoc is handed other than the Markdown backend's text:\n%s", md)
	}
	filter, err := os.ReadFile(capture + ".lua")
	if err != nil {
		t.Fatal(err)
	}
	images := fileRefs(work, []string{"diagram-1.svg", "diagram-2.svg"})
	for _, want := range []string{`local forms = {mermaid = true, dot = true, plantuml = true, d2 = true}`, `local images = {"` + images[0] + `", "` + images[1] + `"}`, "local math = {\n}"} {
		if !strings.Contains(string(filter), want) {
			t.Fatalf("filter lacks %q:\n%s", want, filter)
		}
	}
	css, err := os.ReadFile(capture + ".css")
	if err != nil {
		t.Fatal(err)
	}
	pandocCSS := stripCSSComments(string(css))
	pandocCSS = strings.ReplaceAll(pandocCSS, ".sysml-table-landscape", "")
	pandocCSS = strings.ReplaceAll(pandocCSS, ".sysml-table-dense", "")
	if !strings.Contains(string(css), "header#title-block-header { page-break-after: always;") || strings.Contains(pandocCSS, ".sysml-") {
		t.Fatalf("pandoc stylesheet:\n%s", css)
	}
}

// TestRenderForPandocLeavesDefaultStylesOff checks pandoc is given only its
// print stylesheet: a document-css variable, even "false", switches pandoc's
// screen layout back on beside it.
func TestRenderForPandocLeavesDefaultStylesOff(t *testing.T) {
	dir := t.TempDir()
	capture := filepath.Join(dir, "capture.args")
	fakeTool(t, dir, "pandoc", PandocEnv,
		`echo "$@" > "`+capture+`"; out=""; while [ $# -gt 0 ]; do [ "$1" = "--output" ] && out="$2"; shift; done; printf '%%PDF-1.7 fake' > "$out"`+"\n")
	fakeTool(t, dir, "weasyprint", WeasyPrintEnv, "exit 0\n")
	if _, err := Render(t.Context(), plainDocument(t), "pandoc", Options{}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	args, err := os.ReadFile(capture)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "--css ") || !strings.Contains(string(args), "/pandoc.css") {
		t.Fatalf("pandoc arguments lack the print stylesheet: %s", args)
	}
	if strings.Contains(string(args), "document-css") {
		t.Fatalf("pandoc arguments set document-css: %s", args)
	}
}

// TestRenderForPandocKeepsOtherFormsUnderNotice checks a document whose
// diagrams are asked for as DOT, PlantUML or D2, without Graphviz, the jar or d2, is
// handed to pandoc with a filter that draws nothing and sets the notice the
// print stylesheet sets over the HTML backend's page, so both inputs say the same.
func TestRenderForPandocKeepsOtherFormsUnderNotice(t *testing.T) {
	dir := t.TempDir()
	withoutDiagramTools(t)
	capture := filepath.Join(dir, "capture")
	fakeTool(t, dir, "pandoc", PandocEnv,
		`cp "$(dirname "$1")/artwork.lua" "`+capture+`.lua"; out=""; while [ $# -gt 0 ]; do [ "$1" = "--output" ] && out="$2"; shift; done; printf '%%PDF-1.7 fake' > "$out"`+"\n")
	fakeTool(t, dir, "weasyprint", WeasyPrintEnv, "exit 0\n")
	for form, notice := range map[view.Form]string{view.FormDot: dotNotice, view.FormPlantUML: plantumlNotice, view.FormD2: d2Notice} {
		if _, err := Render(t.Context(), telescopeDocument(t), "pandoc", Options{DiagramForm: form}); err != nil {
			t.Fatalf("Render %s: %v", form, err)
		}
		filter, err := os.ReadFile(capture + ".lua")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`local forms = {mermaid = true, dot = true, plantuml = true, d2 = true}`, `local images = {"", ""}`, luaString(notice)} {
			if !strings.Contains(string(filter), want) {
				t.Fatalf("%s filter lacks %q:\n%s", form, want, filter)
			}
		}
		if !strings.Contains(PrintStylesheet, `content: "`+notice+`";`) {
			t.Fatalf("print stylesheet does not set the %s notice %q", form, notice)
		}
	}
}

// TestRenderForPandocWithoutArtwork checks table tagging still reaches pandoc
// when a document has nothing to draw or typeset.
func TestRenderForPandocWithoutArtwork(t *testing.T) {
	dir := t.TempDir()
	capture := filepath.Join(dir, "capture")
	fakeTool(t, dir, "pandoc", PandocEnv,
		`echo "$@" > "`+capture+`.args"; ls "$(dirname "$1")" > "`+capture+`.ls"; out=""; while [ $# -gt 0 ]; do [ "$1" = "--output" ] && out="$2"; shift; done; printf '%%PDF-1.7 fake' > "$out"`+"\n")
	fakeTool(t, dir, "weasyprint", WeasyPrintEnv, "exit 0\n")
	if _, err := Render(t.Context(), plainDocument(t), "pandoc", Options{}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	args, err := os.ReadFile(capture + ".args")
	if err != nil {
		t.Fatal(err)
	}
	listing, err := os.ReadFile(capture + ".ls")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args), "--lua-filter artwork.lua") || !strings.Contains(string(listing), "artwork.lua") {
		t.Fatalf("table filter missing for a document without artwork:\n%s\n%s", args, listing)
	}
}

func TestLuaString(t *testing.T) {
	cases := map[string]string{
		``:                       `""`,
		`plain`:                  `"plain"`,
		`a "quoted" \ backslash`: `"a \"quoted\" \\ backslash"`,
		"two\nlines\r":           `"two\nlines\r"`,
		"tab\tbell\x07":          `"tab\009bell\007"`,
		`\frac{a}{b}`:            `"\\frac{a}{b}"`,
	}
	for in, want := range cases {
		if got := luaString(in); got != want {
			t.Errorf("luaString(%q) = %s, want %s", in, got, want)
		}
	}
}

// TestRenderStateReportPage hands the engines the state-and-event report as the
// HTML backend's page: three captioned tables whose cells carry each state's
// machine and path or each event's kind and instant, and two lists of summaries.
func TestRenderStateReportPage(t *testing.T) {
	dir := t.TempDir()
	capture := captureWeasyPrint(t, dir)
	document := stateDocument(t)
	if _, err := Render(t.Context(), document, "weasyprint", Options{TOC: true}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	page, _ := readCapture(t, capture)
	want, err := docrender.HTML(document, pageOptions(t, Options{TOC: true}, dir, nil, formulas{}))
	if err != nil {
		t.Fatal(err)
	}
	if page != want {
		t.Fatalf("page differs from the HTML backend's with the print stylesheet:\n%s", page)
	}
	if got := strings.Count(page, `<caption class="sysml-caption">`); got != 3 {
		t.Errorf("page has %d captions, want 3:\n%s", got, page)
	}
	if got := strings.Count(page, `<ul class="sysml-list"`); got != 2 {
		t.Errorf("page has %d lists, want 2:\n%s", got, page)
	}
	for _, want := range []string{
		`<caption class="sysml-caption">Active states of every lamp</caption>`,
		`<tr class="sysml-row" data-object="#1" data-machine="lp" data-state="on.dim" data-region="light" data-element="Lamps::LampMachine::on::light::dim" data-element-kind="stateUsage">`,
		`<tr class="sysml-row" data-object="#1" data-event-kind="accept" data-time="1" data-element="Lamps::LampMachine" data-element-kind="stateDef">`,
		`<span class="sysml-value" data-value-kind="quantity" data-magnitude="1" data-unit="s">1 [s]</span>`,
		`<span class="sysml-value" data-value-kind="string">level = 3</span>`,
		`<li class="sysml-item" data-object="#1" data-event-kind="entry" data-time="0" data-element="Lamps::LampMachine" data-element-kind="stateDef">t=0 lamp1.lp: enter: on</li>`,
		`<li class="sysml-item" data-object="#1" data-machine="lp" data-state="on.fast" data-region="fan" data-element="Lamps::LampMachine::on::fan::fast" data-element-kind="stateUsage">lamp1.lp in on.fast</li>`,
		"@layer opensysml-print",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("state report markup missing from the page: %q\n%s", want, page)
		}
	}
	// Column groups carry their shares as style; nothing else on the page may.
	unsized := regexp.MustCompile(`<col [^>]*>`).ReplaceAllString(page, "")
	for _, stray := range []string{`\[`, "<!-- caption -->", `class="caption"`, " style=\""} {
		if strings.Contains(unsized, stray) {
			t.Errorf("page leaks %q:\n%s", stray, page)
		}
	}
}

// TestRenderTableColumnsOfOneRefused checks a table-column limit no
// continuation table keeps — one, or a negative number — is refused for every
// engine before any tool is looked for.
func TestRenderTableColumnsOfOneRefused(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	document := plainDocument(t)
	for _, columns := range []int{1, -3} {
		for _, engine := range Engines() {
			_, err := Render(t.Context(), document, engine, Options{TableColumns: columns})
			var docErr *Error
			if !errors.As(err, &docErr) || docErr.Kind != ErrorTableColumns || docErr.Columns != columns {
				t.Fatalf("engine %s, %d columns: got %v, want ErrorTableColumns", engine, columns, err)
			}
			if !strings.Contains(err.Error(), "at least 2") || !strings.Contains(err.Error(), "12, the default") {
				t.Fatalf("engine %s: message %q", engine, err.Error())
			}
		}
	}
}
