package markup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan/markup/markuptest"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/testgate"
)

const (
	asciiDocBodyFixture = "testdata/asciidoc_body.adoc"
	asciiDocJSONFixture = "testdata/asciidoc_body.json"
)

// toolchainRequiredEnv is set in CI after scripts/download-doc-pdf-toolchain.sh
// has run, so an absent converter fails the installed-tool test instead of
// skipping it; the converter is provisioned by that script beside the PDF tools.
const toolchainRequiredEnv = "OPENSYSML_REQUIRE_PDF_TOOLCHAIN"

func readFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// decodeFixture maps the recorded converter answer onto blocks of the body,
// so the mapping is tested without node.
func decodeFixture(t *testing.T) (string, []Block) {
	t.Helper()
	body := readFixture(t, asciiDocBodyFixture)
	blocks, err := decodeAsciiDoc(body, []byte(readFixture(t, asciiDocJSONFixture)))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return body, blocks
}

func runSummary(runs []Run) []string {
	out := make([]string, len(runs))
	for i, run := range runs {
		switch run.Kind {
		case RunText:
			out[i] = string(run.Style) + ":" + run.Text
		case RunLink, RunRef, RunValue:
			out[i] = string(run.Kind) + ":" + run.Destination + ":" + run.Text
		default:
			out[i] = string(run.Kind) + ":" + run.Text
		}
	}
	return out
}

// Every supported construct maps onto the block and run the manual documents.
func TestAsciiDocFixtureBlocks(t *testing.T) {
	body, blocks := decodeFixture(t)
	kinds := make([]BlockKind, len(blocks))
	for i, block := range blocks {
		kinds[i] = block.Kind
	}
	want := []BlockKind{BlockParagraph, BlockList, BlockParagraph, BlockList, BlockTable, BlockFormula, BlockImage}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("block kinds = %v, want %v", kinds, want)
	}

	paragraph := runSummary(blocks[0].Runs)
	wantRuns := []string{
		"plain:Plain ", "emphasis:em", "plain: ", "strong:strong", "plain: ", "code:co\\de", "plain: ",
		"link:https://x.io/a:lbl", "plain: ", "link:https://y.io:https://y.io", "plain:\n",
		"ref:Optics::mirror:", "plain: ", "ref:Optics::mount:the mount", "plain: ", "ref:summary:the summary", "plain: ", "ref:notes:",
		"plain: ", "math:m \\propto D^2", "plain: \u00a9 end.",
	}
	if !reflect.DeepEqual(paragraph, wantRuns) {
		t.Errorf("paragraph runs = %q\nwant %q", paragraph, wantRuns)
	}
	if em := blocks[0].Runs[1]; body[em.Span.Start:em.Span.Stop] != "em" {
		t.Errorf("emphasis run spans %q", body[em.Span.Start:em.Span.Stop])
	}
	if ref := blocks[0].Runs[13]; body[ref.Span.Start:ref.Span.Stop] != "Optics::mount" || lineOf(body, ref.Span.Start) != 2 {
		t.Errorf("ref run spans %q on line %d", body[ref.Span.Start:ref.Span.Stop], lineOf(body, ref.Span.Start))
	}

	if list := blocks[1]; list.Ordered || len(list.Items) != 2 ||
		!reflect.DeepEqual(runSummary(list.Items[1].Runs), []string{"plain:two ", "emphasis:soft"}) ||
		lineOf(body, list.Items[1].Span.Start) != 5 {
		t.Errorf("bullet list = %+v", list)
	}
	if note := runSummary(blocks[2].Runs); !reflect.DeepEqual(note, []string{"strong:Note:", "plain: Mind the ", "strong:gap", "plain:."}) {
		t.Errorf("admonition runs = %q", note)
	}
	if list := blocks[3]; !list.Ordered || len(list.Items) != 2 || list.Items[0].Runs[0].Text != "first" {
		t.Errorf("numbered list = %+v", list)
	}

	table := blocks[4]
	if table.Caption != "Masses" || !reflect.DeepEqual(table.ColumnLabels, []string{"Part", "Mass"}) ||
		!reflect.DeepEqual(table.ColumnWidths, []int{3, 1}) {
		t.Errorf("table header = %+v", table)
	}
	if len(table.Rows) != 2 || !reflect.DeepEqual(table.Rows[0].Cells, []string{"Mirror", "12 kg"}) ||
		!reflect.DeepEqual(table.Rows[1].Cells, []string{"Mount", "4 kg"}) {
		t.Errorf("table rows = %+v", table.Rows)
	}
	if !strings.HasPrefix(body[table.Span.Start:], ".Masses\n[cols") || !strings.HasSuffix(body[:table.Span.Stop], "|===") {
		t.Errorf("table spans %q", body[table.Span.Start:table.Span.Stop])
	}
	for i, want := range []string{"|Mirror |12 kg", "|Mount |4 kg"} {
		if got := body[table.Rows[i].Span.Start:table.Rows[i].Span.Stop]; got != want {
			t.Errorf("row %d spans %q, want %q", i, got, want)
		}
	}
	if formula := blocks[5]; formula.Source != `m \propto D^2` || formula.Caption != "Scaling" {
		t.Errorf("formula = %+v", formula)
	}
	if image := blocks[6]; image.Location != "https://example.test/figures/optics.png" || image.Alt != "The optics" || image.Caption != "Optics" {
		t.Errorf("image = %+v", image)
	}
	for i := 1; i < len(blocks); i++ {
		if blocks[i-1].Span.Stop > blocks[i].Span.Start {
			t.Errorf("block %d ends at %d, after block %d starts at %d", i-1, blocks[i-1].Span.Stop, i, blocks[i].Span.Start)
		}
	}
}

// A `sysml:value` macro is a value run labelled by its second positional
// attribute, placed where it occurs in the body.
func TestAsciiDocValueRuns(t *testing.T) {
	body := "see sysml:value[a.mass] and sysml:value[a.b, Mass:] end\n"
	answer := `{"blocks":[{"kind":"paragraph","line":1,"runs":[{"kind":"text","style":"plain","text":"see "},{"kind":"value","target":"a.mass","text":""},{"kind":"text","style":"plain","text":" and "},{"kind":"value","target":"a.b","text":"Mass:"},{"kind":"text","style":"plain","text":" end"}]}]}`
	blocks, err := decodeAsciiDoc(body, []byte(answer))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(blocks) != 1 {
		t.Fatalf("got %d blocks, want one paragraph", len(blocks))
	}
	want := []string{"plain:see ", "value:a.mass:", "plain: and ", "value:a.b:Mass:", "plain: end"}
	if got := runSummary(blocks[0].Runs); !reflect.DeepEqual(got, want) {
		t.Errorf("runs = %q, want %q", got, want)
	}
	for i, at := range []string{"a.mass", "a.b"} {
		run := blocks[0].Runs[1+2*i]
		if got := body[run.Span.Start:run.Span.Stop]; got != at {
			t.Errorf("value run %d spans %q, want %q", i, got, at)
		}
	}
}

// Each construct no content block carries is refused by name, with the body
// line it starts on.
func TestAsciiDocRefusals(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		json      string
		construct string
		line      int
	}{
		{"document header", "= Title\n\npara\n", `{"blocks":[{"kind":"header","line":1},{"kind":"paragraph","line":3,"runs":[]}]}`, "document header", 1},
		{"level 0 section", "para\n\n= Heading\n", `{"blocks":[{"kind":"paragraph","line":1,"runs":[]},{"kind":"section","line":3,"level":0,"runs":[{"kind":"text","style":"plain","text":"Heading"}],"blocks":[]}]}`, "level 0 section", 3},
		{"xref in a heading", "para\n\n== See <<x>>\n", `{"blocks":[{"kind":"paragraph","line":1,"runs":[]},{"kind":"section","line":3,"level":1,"runs":[{"kind":"text","style":"plain","text":"See "},{"kind":"ref","target":"x","text":""}],"blocks":[]}]}`, "reference in a heading", 3},
		{"listing", "----\ncode\n----\n", `{"blocks":[{"kind":"listing","line":1}]}`, "listing block", 1},
		{"nested list", "* a\n** b\n", `{"blocks":[{"kind":"list","line":1,"items":[{"line":1,"runs":[],"blocks":[{"kind":"list","line":2,"items":[]}]}]}]}`, "nested list", 2},
		{"attached paragraph", "* a\n+\npara\n", `{"blocks":[{"kind":"list","line":1,"items":[{"line":1,"runs":[],"blocks":[{"kind":"paragraph","line":3,"runs":[]}]}]}]}`, "paragraph attached to a list item", 3},
		{"headerless table", "|===\n|a\n|===\n", `{"blocks":[{"kind":"table","line":1,"cols":[],"header":[],"rows":[[{"runs":[]}]],"footer":[]}]}`, "table without a header row", 1},
		{"table footer", "|===\n|h\n\n|a\n|f\n|===\n", `{"blocks":[{"kind":"table","line":1,"cols":[],"header":[[{"runs":[]}]],"rows":[],"footer":[[{"runs":[]}]]}]}`, "table footer", 1},
		{"styled cell", "|===\n|h\n\n|*a*\n|===\n", `{"blocks":[{"kind":"table","line":1,"cols":[],"header":[[{"runs":[]}]],"rows":[[{"runs":[{"kind":"text","style":"strong","text":"a"}]}]],"footer":[]}]}`, "strong text in a table cell", 1},
		{"ref in cell", "|===\n|h\n\n|sysml:ref[x]\n|===\n", `{"blocks":[{"kind":"table","line":1,"cols":[],"header":[[{"runs":[]}]],"rows":[[{"runs":[{"kind":"ref","target":"x","text":""}]}]],"footer":[]}]}`, "sysml:ref macro in a table cell", 1},
		{"value in cell", "|===\n|h\n\n|sysml:value[x]\n|===\n", `{"blocks":[{"kind":"table","line":1,"cols":[],"header":[[{"runs":[]}]],"rows":[[{"runs":[{"kind":"value","target":"x","text":""}]}]],"footer":[]}]}`, "sysml:value macro in a table cell", 1},
		{"value without target", "sysml:value[]\n", `{"blocks":[{"kind":"paragraph","line":1,"runs":[{"kind":"value","target":"","text":""}]}]}`, "sysml:value macro without a target", 1},
		{"inline image", "an image:x.png[] here\n", `{"blocks":[{"kind":"paragraph","line":1,"runs":[{"kind":"image","target":"x.png"}]}]}`, "inline image", 1},
		{"footnote", "a\n\nb footnote:[n]\n", `{"blocks":[{"kind":"paragraph","line":1,"runs":[]},{"kind":"paragraph","line":3,"runs":[{"kind":"unsupported","construct":"footnote"}]}]}`, "footnote", 3},
		{"nested quoted text", "*a _b_*\n", `{"blocks":[{"kind":"paragraph","line":1,"runs":[{"kind":"unsupported","construct":"nested quoted text"}]}]}`, "nested quoted text", 1},
		{"asciimath", "[asciimath]\n++++\nx\n++++\n", `{"blocks":[{"kind":"stem","line":2,"style":"asciimath","source":"x"}]}`, "asciimath stem block", 1},
		{"titled paragraph", ".T\npara\n", `{"blocks":[{"kind":"paragraph","line":2,"title":"T","runs":[]}]}`, "title on a paragraph", 1},
		{"styled title", ".*T*\n|===\n|h\n\n|a\n|===\n", `{"blocks":[{"kind":"table","line":2,"title":"","styledTitle":true,"cols":[],"header":[[{"runs":[]}]],"rows":[],"footer":[]}]}`, "styled block title", 1},
		{"xref without target", "<<>>\n", `{"blocks":[{"kind":"paragraph","line":1,"runs":[{"kind":"xref","target":"","text":""}]}]}`, "cross reference without a target", 1},
		{"list start zero", "[start=0]\n. zero\n", `{"blocks":[{"kind":"list","line":2,"ordered":true,"start":0,"items":[{"line":2,"runs":[]}]}]}`, "ordered list starting at 0", 1},
		{"empty admonition", "[NOTE]\n====\n====\n", `{"blocks":[{"kind":"admonition","line":2,"style":"NOTE","label":"Note","blocks":[]}]}`, "empty admonition", 1},
		{"list start", "[start=3]\n. third\n. fourth\n", `{"blocks":[{"kind":"list","line":2,"ordered":true,"start":3,"items":[{"line":2,"runs":[]},{"line":3,"runs":[]}]}]}`, "ordered list starting at 3", 1},
		{"list in an admonition", "[NOTE]\n====\n* a\n====\n", `{"blocks":[{"kind":"admonition","line":2,"style":"NOTE","label":"Note","blocks":[{"kind":"list","line":3,"items":[{"line":3,"runs":[]}]}]}]}`, "list in an admonition", 3},
		{"admonition of several blocks", "[NOTE]\n====\na\n\nb\n====\n", `{"blocks":[{"kind":"admonition","line":2,"style":"NOTE","label":"Note","blocks":[{"kind":"paragraph","line":3,"runs":[]},{"kind":"paragraph","line":5,"runs":[]}]}]}`, "admonition of several blocks", 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := decodeAsciiDoc(test.body, []byte(test.json))
			var unsupported *UnsupportedConstructError
			if !errors.As(err, &unsupported) {
				t.Fatalf("error = %v, want an unsupported construct", err)
			}
			if unsupported.Construct != test.construct || unsupported.Line != test.line {
				t.Errorf("refused %q at line %d, want %q at line %d", unsupported.Construct, unsupported.Line, test.construct, test.line)
			}
		})
	}
}

// A delimited admonition holding one paragraph reads as the one-line form does,
// its runs placed within that paragraph.
func TestAsciiDocDelimitedAdmonition(t *testing.T) {
	body := "[WARNING]\n====\nKeep the *guard* installed.\n====\n"
	answer := `{"blocks":[{"kind":"admonition","line":2,"style":"WARNING","label":"Warning","blocks":[{"kind":"paragraph","line":3,"runs":[` +
		`{"kind":"text","style":"plain","text":"Keep the "},{"kind":"text","style":"strong","text":"guard"},{"kind":"text","style":"plain","text":" installed."}]}]}]}`
	blocks, err := decodeAsciiDoc(body, []byte(answer))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(blocks) != 1 || blocks[0].Kind != BlockParagraph {
		t.Fatalf("blocks = %+v", blocks)
	}
	if got := runSummary(blocks[0].Runs); !reflect.DeepEqual(got, []string{"strong:Warning:", "plain: Keep the ", "strong:guard", "plain: installed."}) {
		t.Errorf("runs = %q", got)
	}
	if guard := blocks[0].Runs[2]; body[guard.Span.Start:guard.Span.Stop] != "guard" || lineOf(body, guard.Span.Start) != 3 {
		t.Errorf("strong run spans %q on line %d", body[guard.Span.Start:guard.Span.Stop], lineOf(body, guard.Span.Start))
	}
	if blocks[0].Span.Start != 0 || !strings.HasSuffix(body[:blocks[0].Span.Stop], "installed.\n====") {
		t.Errorf("admonition spans %q", body[blocks[0].Span.Start:blocks[0].Span.Stop])
	}
}

// Text a substitution rewrote still moves the cursor past the words it kept,
// so a later macro's target is found in the macro, not in the prose before it.
func TestAsciiDocLocatesRunsAfterSubstitutions(t *testing.T) {
	body := "(C) missing -- see <<missing>> and missing again\n"
	answer := `{"blocks":[{"kind":"paragraph","line":1,"runs":[` +
		`{"kind":"text","style":"plain","text":"\u00a9 missing\u2009\u2014\u2009see "},{"kind":"xref","target":"missing","text":""},` +
		`{"kind":"text","style":"plain","text":" and missing again"}]}]}`
	blocks, err := decodeAsciiDoc(body, []byte(answer))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	runs := blocks[0].Runs
	if len(runs) != 3 {
		t.Fatalf("runs = %q", runSummary(runs))
	}
	if want := strings.Index(body, "<<missing>>") + 2; runs[1].Span.Start != want || body[runs[1].Span.Start:runs[1].Span.Stop] != "missing" {
		t.Errorf("xref spans %d..%d (%q), want the target inside the macro at %d", runs[1].Span.Start, runs[1].Span.Stop, body[runs[1].Span.Start:runs[1].Span.Stop], want)
	}
	if got := body[runs[0].Span.Start:runs[0].Span.Stop]; got != "missing -- see" {
		t.Errorf("leading text spans %q", got)
	}
	if got := body[runs[2].Span.Start:runs[2].Span.Stop]; got != "and missing again" {
		t.Errorf("trailing text spans %q", got)
	}
}

// Rows written on one line share one span covering that line; whitespace
// between two macros spans the whitespace, not the paragraph.
func TestAsciiDocSharedLineSpans(t *testing.T) {
	body := "|===\n|h1 |h2\n\n|a |b |c |d\n|e |f\n|===\n\nsysml:ref[a] sysml:ref[b]\n"
	answer := `{"blocks":[{"kind":"table","line":1,"cols":[],"header":[[{"line":2,"runs":[{"kind":"text","style":"plain","text":"h1"}]},{"line":2,"runs":[{"kind":"text","style":"plain","text":"h2"}]}]],` +
		`"rows":[[{"line":4,"runs":[{"kind":"text","style":"plain","text":"a"}]},{"line":4,"runs":[{"kind":"text","style":"plain","text":"b"}]}],` +
		`[{"line":4,"runs":[{"kind":"text","style":"plain","text":"c"}]},{"line":4,"runs":[{"kind":"text","style":"plain","text":"d"}]}],` +
		`[{"line":5,"runs":[{"kind":"text","style":"plain","text":"e"}]},{"line":5,"runs":[{"kind":"text","style":"plain","text":"f"}]}]],"footer":[]},` +
		`{"kind":"paragraph","line":8,"runs":[{"kind":"ref","target":"a","text":""},{"kind":"text","style":"plain","text":" "},{"kind":"ref","target":"b","text":""}]}]}`
	blocks, err := decodeAsciiDoc(body, []byte(answer))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	rows := blocks[0].Rows
	for i, want := range []string{"|a |b |c |d", "|a |b |c |d", "|e |f"} {
		if got := body[rows[i].Span.Start:rows[i].Span.Stop]; got != want {
			t.Errorf("row %d spans %q, want %q", i, got, want)
		}
	}
	space := blocks[1].Runs[1]
	if want := strings.Index(body, "] sysml") + 1; space.Span.Start != want || space.Span.Stop != want+1 {
		t.Errorf("whitespace run spans %d..%d, want %d..%d", space.Span.Start, space.Span.Stop, want, want+1)
	}
	if b := blocks[1].Runs[2]; body[b.Span.Start:b.Span.Stop] != "b" || b.Span.Start < space.Span.Stop {
		t.Errorf("second ref spans %q at %d", body[b.Span.Start:b.Span.Stop], b.Span.Start)
	}
}

// An answer that is not the converter's tree is the tool failing, not a body error.
func TestAsciiDocUnreadableAnswer(t *testing.T) {
	_, err := decodeAsciiDoc("a\n", []byte("not json"))
	var tool *ToolError
	if !errors.As(err, &tool) || tool.Missing || !strings.Contains(tool.Error(), "unreadable answer") {
		t.Fatalf("error = %v, want the converter failing with an unreadable answer", err)
	}
}

// Without the converter, parsing fails naming the provisioning script and the
// variable; the language is still served, so the planner reports the tool, not
// an unsupported language.
func TestAsciiDocMissingConverter(t *testing.T) {
	t.Setenv(AsciiDocEnv, filepath.Join(t.TempDir(), "no-such-converter"))
	_, err := AsciiDoc{}.Parse(context.Background(), "a\n")
	var tool *ToolError
	if !errors.As(err, &tool) || !tool.Missing {
		t.Fatalf("error = %v, want the converter missing", err)
	}
	msg := tool.Error()
	for _, want := range []string{"download-doc-pdf-toolchain.sh", "no-such-converter", "(" + AsciiDocEnv + " names it)"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q lacks %q", msg, want)
		}
	}
	if strings.Contains(msg, "PATH") {
		t.Errorf("message %q blames PATH for a converter the variable named", msg)
	}
}

func TestAsciiDocMissingDefaultConverterNamesPath(t *testing.T) {
	t.Setenv(AsciiDocEnv, "")
	t.Setenv("PATH", t.TempDir())
	_, err := AsciiDoc{}.Parse(context.Background(), "a\n")
	var tool *ToolError
	if !errors.As(err, &tool) || !tool.Missing || tool.Named || tool.Tool != asciiDocTool {
		t.Fatalf("error = %v, want the default converter %s missing", err, asciiDocTool)
	}
	msg := tool.Error()
	for _, want := range []string{"the AsciiDoc converter asciidoctor-json was not found on PATH (" + AsciiDocEnv + " is unset)", "; run ./scripts/download-doc-pdf-toolchain.sh and point " + AsciiDocEnv + " at build/doc-pdf/asciidoctor/asciidoctor-json.js"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q lacks %q", msg, want)
		}
	}
}

func TestToolErrorMessages(t *testing.T) {
	cases := map[string]struct {
		err  ToolError
		want string
	}{
		"missing with detail": {
			ToolError{Tool: "x", EnvVar: AsciiDocEnv, Named: true, Missing: true, Detail: "this host starts no process"},
			"the AsciiDoc converter x was not found (this host starts no process); run ./scripts/download-doc-pdf-toolchain.sh and point " + AsciiDocEnv + " at build/doc-pdf/asciidoctor/asciidoctor-json.js",
		},
		"failed": {
			ToolError{Tool: "x", EnvVar: AsciiDocEnv, Detail: "exit status 1"},
			"the AsciiDoc converter x failed: exit status 1",
		},
	}
	for name, c := range cases {
		if got := c.err.Error(); got != c.want {
			t.Errorf("%s: message %q, want %q", name, got, c.want)
		}
	}
}

// fakeConverter writes an executable that answers stdout and stderr and exits
// with code, standing in for the node converter.
func fakeConverter(t *testing.T, stdout, stderr string, code int) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake converter is a shell script")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh to run the fake converter")
	}
	script := "cat >/dev/null\n"
	if stderr != "" {
		script += "printf '%s\\n' " + shellQuote(stderr) + " >&2\n"
	}
	if stdout != "" {
		script += "printf '%s' " + shellQuote(stdout) + "\n"
	}
	script += "exit " + string(rune('0'+code)) + "\n"
	return scriptConverter(t, script)
}

// scriptConverter is a converter that runs the shell script given.
func scriptConverter(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "asciidoctor-json")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o700); err != nil { // #nosec G306 -- an executable test double
		t.Fatal(err)
	}
	return path
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// A converter that exits non-zero fails the parse with its message.
func TestAsciiDocConverterFailure(t *testing.T) {
	t.Setenv(AsciiDocEnv, fakeConverter(t, "", "asciidoctor: FAILED: unterminated block", 1))
	_, err := AsciiDoc{}.Parse(context.Background(), "a\n")
	var tool *ToolError
	if !errors.As(err, &tool) || tool.Missing || !strings.Contains(tool.Error(), "unterminated block") {
		t.Fatalf("error = %v, want the converter failing with its message", err)
	}
}

// Through the registry, the converter's answer is mapped exactly as the recorded fixture is.
func TestAsciiDocParsesThroughTheConverter(t *testing.T) {
	converter, err := markuptest.RecordedConverter(t.TempDir(), markuptest.RecordingsDir)
	if err != nil {
		t.Skip(err)
	}
	t.Setenv(AsciiDocEnv, converter)
	body, want := decodeFixture(t)
	p, ok := For("ASCIIDOC")
	if !ok {
		t.Fatal("no AsciiDoc parser")
	}
	got, err := p.Parse(context.Background(), body)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("blocks through the converter differ from the recorded fixture's:\n%+v\n%+v", got, want)
	}
}

// TestAsciiDocInstalledConverterMatchesTheFixture proves the recorded answer
// is what the pinned Asciidoctor.js converter writes today; it skips without
// the converter unless the toolchain is declared mandatory.
func TestAsciiDocInstalledConverterMatchesTheFixture(t *testing.T) {
	bodies, err := filepath.Glob(filepath.Join(markuptest.RecordingsDir, "*.adoc"))
	if err != nil || len(bodies) == 0 {
		t.Fatalf("no recorded bodies: %v", err)
	}
	for _, name := range bodies {
		output, err := runAsciiDoc(context.Background(), readFixture(t, name))
		var tool *ToolError
		if errors.As(err, &tool) && tool.Missing {
			if required := testgate.Value(toolchainRequiredEnv); required != "" {
				t.Fatalf("%s=%s but %v", toolchainRequiredEnv, required, err)
			}
			t.Skipf("AsciiDoc converter not installed: %v", err)
		}
		if err != nil {
			t.Fatal(err)
		}
		recorded := strings.TrimSuffix(name, ".adoc") + ".json"
		if want := readFixture(t, recorded); !bytes.Equal(bytes.TrimSpace(output), bytes.TrimSpace([]byte(want))) {
			t.Errorf("the installed converter answers\n%s\nwhere %s records\n%s", output, recorded, want)
		}
	}
	if _, err := (AsciiDoc{}).Parse(context.Background(), "= Title\n\nbody\n"); err == nil || !strings.Contains(err.Error(), "document header") {
		t.Errorf("a document header parsed: %v", err)
	}
}

// A macro's label repeating the next macro's target is not where that target
// is written: each reference run spans its own target.
func TestAsciiDocTargetIsNotFoundInAnEarlierLabel(t *testing.T) {
	body := "sysml:ref[Optics::mirror, Optics::mount] sysml:ref[Optics::mount]\n"
	answer := `{"blocks":[{"kind":"paragraph","line":1,"runs":[` +
		`{"kind":"ref","target":"Optics::mirror","text":"Optics::mount"},` +
		`{"kind":"text","style":"plain","text":" "},` +
		`{"kind":"ref","target":"Optics::mount","text":""}]}]}`
	blocks, err := decodeAsciiDoc(body, []byte(answer))
	if err != nil || len(blocks) != 1 {
		t.Fatalf("decodeAsciiDoc = %v, %v", blocks, err)
	}
	var starts []int
	for _, run := range blocks[0].Runs {
		if run.Kind == RunRef {
			starts = append(starts, run.Span.Start)
		}
	}
	want := []int{strings.Index(body, "Optics::mirror"), strings.LastIndex(body, "Optics::mount")}
	if !slices.Equal(starts, want) {
		t.Errorf("the targets are placed at %v, want %v", starts, want)
	}
}

// A bare URL after an opening bracket does not take the bracket closing a later
// macro for its own: each macro's target is found where it is written.
func TestAsciiDocTargetIsFoundAfterABracketedURL(t *testing.T) {
	body := "See [https://example.org and sysml:ref[Optics::mount] or sysml:ref[Optics::mount]\n"
	answer := `{"blocks":[{"kind":"paragraph","line":1,"runs":[` +
		`{"kind":"text","style":"plain","text":"See ["},` +
		`{"kind":"link","target":"https://example.org","text":"https://example.org"},` +
		`{"kind":"text","style":"plain","text":" and "},` +
		`{"kind":"ref","target":"Optics::mount","text":""},` +
		`{"kind":"text","style":"plain","text":" or "},` +
		`{"kind":"ref","target":"Optics::mount","text":""}]}]}`
	blocks, err := decodeAsciiDoc(body, []byte(answer))
	if err != nil || len(blocks) != 1 {
		t.Fatalf("decodeAsciiDoc = %v, %v", blocks, err)
	}
	var starts []int
	for _, run := range blocks[0].Runs {
		if run.Kind == RunRef {
			starts = append(starts, run.Written.Start)
		}
	}
	want := []int{strings.Index(body, "Optics::mount"), strings.LastIndex(body, "Optics::mount")}
	if !slices.Equal(starts, want) {
		t.Errorf("the targets are placed at %v, want %v", starts, want)
	}
}

// TestAsciiDocTargetIsReadAsWritten pins that a model link's target is the body's spelling:
// the converter answers `&gt;` both for a `>` and for a reference the body writes itself.
func TestAsciiDocTargetIsReadAsWritten(t *testing.T) {
	for _, written := range []string{"Demo::'a>b&c'", "Demo::'a&gt;b&amp;c'", "Demo::'a&gt;b&c'", "Demo::'a>b&amp;c'"} {
		body := "See <<" + written + ",m>> now\n"
		answer := `{"blocks":[{"kind":"paragraph","line":1,"runs":[` +
			`{"kind":"text","style":"plain","text":"See "},` +
			`{"kind":"xref","target":"Demo::'a&gt;b&amp;c'","text":"m"},` +
			`{"kind":"text","style":"plain","text":" now"}]}]}`
		blocks, err := decodeAsciiDoc(body, []byte(answer))
		if err != nil || len(blocks) != 1 {
			t.Fatalf("decodeAsciiDoc = %v, %v", blocks, err)
		}
		for _, run := range blocks[0].Runs {
			if run.Kind == RunText {
				continue
			}
			if run.Destination != written || body[run.Written.Start:run.Written.Stop] != written {
				t.Errorf("target %q written at %v, want %q where the body writes it", run.Destination, run.Written, written)
			}
		}
	}
}

// TestAsciiDocTargetIsFoundAtItsLinkAfterTheSameNameInText pins that a target is placed
// at its link, not at text before it the converter's substitution kept locate from passing.
func TestAsciiDocTargetIsFoundAtItsLinkAfterTheSameNameInText(t *testing.T) {
	for _, link := range []string{"<<pkg::'a&gt;b'>>", "<<pkg::'a&gt;b',m>>", "xref:pkg::'a&gt;b'[m]", "sysml:ref[pkg::'a&gt;b']", `sysml:ref["pkg::'a&gt;b'"]`} {
		kind := "xref"
		if strings.HasPrefix(link, "sysml:") {
			kind = "ref"
		}
		body := "See pkg::'a>b' " + link + " now\n"
		answer := `{"blocks":[{"kind":"paragraph","line":1,"runs":[` +
			`{"kind":"text","style":"plain","text":"See pkg::'a&gt;b' "},` +
			`{"kind":"` + kind + `","target":"pkg::'a&gt;b'","text":"m"},` +
			`{"kind":"text","style":"plain","text":" now"}]}]}`
		blocks, err := decodeAsciiDoc(body, []byte(answer))
		if err != nil || len(blocks) != 1 {
			t.Fatalf("decodeAsciiDoc = %v, %v", blocks, err)
		}
		for _, run := range blocks[0].Runs {
			if run.Kind != RunRef {
				continue
			}
			if want := "pkg::'a&gt;b'"; run.Destination != want || run.Written.Start < strings.Index(body, link) || body[run.Written.Start:run.Written.Stop] != want {
				t.Errorf("%s: target %q written at %v, want %q in the link", link, run.Destination, run.Written, want)
			}
		}
	}
}

// TestAsciiDocTargetIsFoundAtItsLinkAfterSubstitutedText pins that a target is placed at
// its link when text before it writes the same name in a word a substitution rewrote.
func TestAsciiDocTargetIsFoundAtItsLinkAfterSubstitutedText(t *testing.T) {
	for _, link := range []string{"<<pkg::mount>>", "<<pkg::mount,m>>", "xref:pkg::mount[m]", "sysml:ref[pkg::mount]", `sysml:ref["pkg::mount"]`} {
		kind := "xref"
		if strings.HasPrefix(link, "sysml:") {
			kind = "ref"
		}
		body := "See pkg::mount... " + link + " now\n"
		answer := `{"blocks":[{"kind":"paragraph","line":1,"runs":[` +
			`{"kind":"text","style":"plain","text":"See pkg::mount…\u200b "},` +
			`{"kind":"` + kind + `","target":"pkg::mount","text":"m"},` +
			`{"kind":"text","style":"plain","text":" now"}]}]}`
		blocks, err := decodeAsciiDoc(body, []byte(answer))
		if err != nil || len(blocks) != 1 {
			t.Fatalf("decodeAsciiDoc = %v, %v", blocks, err)
		}
		for _, run := range blocks[0].Runs {
			if run.Kind == RunRef && (run.Written.Start < strings.Index(body, link) || body[run.Written.Start:run.Written.Stop] != "pkg::mount") {
				t.Errorf("%s: target written at %v, want it in the link", link, run.Written)
			}
		}
	}
}

// TestAsciiDocInstalledConverterPlacesALinkBesideProse runs each link form beside prose the
// converter substitutes in or that spells the target: the link is placed at its own target.
func TestAsciiDocInstalledConverterPlacesALinkBesideProse(t *testing.T) {
	if _, err := runAsciiDoc(context.Background(), "body\n"); err != nil {
		if required := testgate.Value(toolchainRequiredEnv); required != "" {
			t.Fatalf("%s=%s but %v", toolchainRequiredEnv, required, err)
		}
		t.Skipf("AsciiDoc converter not installed: %v", err)
	}
	forms := []string{"sysml:ref[%s]", "sysml:ref[%s,the mount]", `sysml:ref["%s"]`, "sysml:ref[ %s]", "sysml:value[%s]", "<<%s>>", "<<%s,the mount>>", "xref:%s[the mount]",
		"sysml:ref[target=%s]", `sysml:ref[target="%s"]`, "sysml:ref[label=x,target=%s]", "sysml:ref[ target = %s ]", "sysml:ref[\t%s\t]",
		"sysml:value[target=%s]", "sysml:value[\t%s\t]", "xref:%s#[the mount]", "<<%s#>>", "<<%s#,the mount>>", "xref:#%s[the mount]", "<<#%s>>", "<<#%s,the mount>>",
		// Text that reads as the link and is none, before it: a comment line, a character reference, an escape.
		"this\n// sysml:ref[%[1]s]\nand sysml:ref[%[1]s]", "this\n// <<%[1]s>>\nand <<%[1]s>>", "&#115;ysml:ref[%[1]s] and sysml:ref[%[1]s]", "sysml:ref&#91;%[1]s] and sysml:ref[%[1]s]",
		"https://x.org/ref[target=%[1]s] and sysml:ref[target=%[1]s]", "https://x.org/value[%[1]s] and sysml:value[%[1]s]", "link:ref[%[1]s] and sysml:ref[%[1]s]",
		"https://x.org/xref:%[1]s[it] and xref:%[1]s[it]", "link:xref:%[1]s[it] and xref:%[1]s[it]", "mailto:xref:%[1]s[it] and xref:%[1]s[it]",
		"https://x.org/a[it]<<%[1]s>>", "link:x[it]xref:%[1]s[it]", "mailto:x@y.org[it]<<%[1]s,it>>", "https://x.org/a]<<%[1]s>>", "https://x.org/a[it]sysml:ref[%[1]s]",
		`pass:[sysml:ref[%[1]s\]] and sysml:ref[%[1]s]`, "++sysml:ref[%[1]s]++ and sysml:ref[%[1]s]", "$$sysml:ref[%[1]s]$$ and sysml:ref[%[1]s]",
		`\sysml:ref[%[1]s] and sysml:ref[%[1]s]`,
	}
	prose := []string{
		"(C)", "(R)", "(TM)", "a -- b", "wait...", "a -> b", "a => b", "a <- b", "a <= b", `"quoted"`, "'single'", "it's",
		"{nbsp}", "{empty}", "{sp}mount", "&copy;", "&#169;", "a &gt; b & c < d", "pkg::mount", "mount", "m", "©", "pkg::'a&gt;b'",
		"pkg::'a>b'", "'(C)'", "'...'", "*bold* _em_ `mono`", "+sysml:ref[pkg::mount]+", "+<<pkg::mount>>+", "sysml xref ref value",
	}
	// The converter reads the first names as written in every form; it may substitute in the rest.
	const written = 11
	names := []string{"mount", "m", "s", "x", "e", "lue", "sysml", "'©'", "'…'", "'a b'", "'a→b'", "'a>b'", "'a&gt;b'", "'a&b'", "'(C)'", "'...'", "'a--b'", "'a->b'", "'it''s'"}
	placed, unread := 0, 0
	for _, form := range forms {
		for _, words := range prose {
			// One paragraph a case, so that a conversion reads them all.
			var body strings.Builder
			var at []int
			var cases [][2]string
			var musts []bool
			for n, name := range names {
				// A blank ends a web link's target, and the reference in it is then one of its own.
				if strings.Contains(name, " ") && strings.Contains(form, "xref:%[1]s[it] and") {
					continue
				}
				target := "pkg::" + name
				link := fmt.Sprintf(form, target)
				for _, sides := range [][2]string{{words + " ", " now"}, {"See ", " " + words}, {words + " ", " " + words}} {
					at = append(at, body.Len()+len(sides[0])+strings.LastIndex(link, target))
					cases = append(cases, [2]string{sides[0] + link + sides[1], target})
					musts = append(musts, n < written)
					body.WriteString(sides[0] + link + sides[1] + "\n\n")
				}
			}
			blocks, err := AsciiDoc{}.Parse(context.Background(), body.String())
			if err != nil || len(blocks) != len(cases) {
				unread++
				t.Logf("%s beside %q is not read: %d blocks, %v", form, words, len(blocks), err)
				continue
			}
			for i, block := range blocks {
				must := musts[i]
				var links []Run
				for _, run := range block.Runs {
					if run.Kind == RunRef || run.Kind == RunValue {
						links = append(links, run)
					}
				}
				if len(links) != 1 {
					if must {
						t.Errorf("%q reads %d links", cases[i][0], len(links))
					}
					continue
				}
				switch run, target := links[0], cases[i][1]; {
				case run.Written == Span{} && !must:
				case run.Written.Start != at[i] || body.String()[run.Written.Start:run.Written.Stop] != target || run.Destination != target:
					t.Errorf("%q places %q at %v, want %q at %d", cases[i][0], run.Destination, run.Written, target, at[i])
				default:
					placed++
				}
			}
		}
	}
	t.Logf("%d links placed, %d tables not read", placed, unread)
}

// TestAsciiDocInstalledConverterPlacesALinkAgainstAWebLink writes two references to one name against
// the bracket closing a web link, one spelled with a character reference: each is placed where it is written.
func TestAsciiDocInstalledConverterPlacesALinkAgainstAWebLink(t *testing.T) {
	if _, err := runAsciiDoc(context.Background(), "body\n"); err != nil {
		if required := testgate.Value(toolchainRequiredEnv); required != "" {
			t.Fatalf("%s=%s but %v", toolchainRequiredEnv, required, err)
		}
		t.Skipf("AsciiDoc converter not installed: %v", err)
	}
	for body, targets := range map[string][]string{
		"See https://x.org/a[it]<<pkg::'a&gt;b'>> and <<pkg::'a>b'>> now.\n":                      {"pkg::'a&gt;b'", "pkg::'a>b'"},
		"See link:x[it]xref:pkg::'a&gt;b'[it] and xref:pkg::'a>b'[it] now.\n":                     {"pkg::'a&gt;b'", "pkg::'a>b'"},
		"See mailto:x@y.org[it]<<pkg::'a>b',it>> and https://x.org/a[it]<<pkg::'a&gt;b'>> now.\n": {"pkg::'a>b'", "pkg::'a&gt;b'"},
	} {
		blocks, err := AsciiDoc{}.Parse(context.Background(), body)
		if err != nil || len(blocks) != 1 {
			t.Fatalf("%q: %d blocks, %v", body, len(blocks), err)
		}
		var written, want []string
		for _, run := range blocks[0].Runs {
			if run.Kind == RunRef {
				written = append(written, fmt.Sprintf("%d:%s", run.Written.Start, body[run.Written.Start:run.Written.Stop]))
			}
		}
		for _, target := range targets {
			want = append(want, fmt.Sprintf("%d:%s", strings.Index(body, target), target))
		}
		if !slices.Equal(written, want) {
			t.Errorf("%q: links written at %v, want %v", body, written, want)
		}
	}
}

// TestAsciiDocInstalledConverterRefusesAMacroInsideATarget runs a cross reference a web
// link's target cuts short: the converter answers that it reads no such body, at once.
func TestAsciiDocInstalledConverterRefusesAMacroInsideATarget(t *testing.T) {
	if _, err := runAsciiDoc(context.Background(), "body\n"); err != nil {
		if required := testgate.Value(toolchainRequiredEnv); required != "" {
			t.Fatalf("%s=%s but %v", toolchainRequiredEnv, required, err)
		}
		t.Skipf("AsciiDoc converter not installed: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, err := runAsciiDoc(ctx, "See https://x.org/xref:a b[it] and xref:c[it] now.\n")
	if err == nil || !strings.Contains(err.Error(), "an inline macro inside the target of another is not supported") {
		t.Fatalf("runAsciiDoc = %v, want the converter's refusal of the nested macro", err)
	}
}
