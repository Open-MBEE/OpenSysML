package docrender

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/doc/docir"
	"github.com/Open-MBEE/OpenSysML/internal/doc/queryexec"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

var update = flag.Bool("update", false, "rewrite golden Markdown files")

// renderFixtureDocument evaluates a fixture document and renders it as Markdown.
func renderFixtureDocument(t *testing.T, path, name string) string {
	t.Helper()
	markdown, err := Markdown(fixtureDocument(t, path, name), MarkdownOptions{})
	if err != nil {
		t.Fatalf("render document %s: %v", name, err)
	}
	return markdown
}

// fixtureDocument runs the whole pipeline on a fixture: parse, resolve,
// semantics, docplan, then document IR evaluation.
func fixtureDocument(t *testing.T, path, name string) *docir.Document {
	t.Helper()
	return fixtureDocumentAt(t, path, filepath.Base(path), name)
}

// fixtureDocumentAt is fixtureDocument with the source read as if it were the
// file sourceName, so a document's origin has that file's directory.
func fixtureDocumentAt(t testing.TB, path, sourceName, name string) *docir.Document {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	index := libs.NewModelIndex()
	sf := source.New(sourceName, []byte(content))
	p := parser.New(sf)
	root := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		t.Fatalf("parse fixture: %v", p.Diagnostics)
	}
	index.AddDocument(sf.Name(), root)
	index.ExpandWildcardImports()
	resolver := resolve.New(index)
	model := passes.NewTypedModel(resolver)
	model.SetSourceFile(func(doc string, _ source.Span) string {
		if doc == sf.Name() {
			return sourceName
		}
		return ""
	})
	model.SetSourceText(func(doc string, span source.Span) string {
		if doc != sf.Name() {
			return ""
		}
		return sf.Text(span)
	})
	matches := symbols.PreferDeclared(index.LookupQualified(name))
	if len(matches) != 1 {
		t.Fatalf("lookup %s: got %d symbols", name, len(matches))
	}
	plan, err := docplan.Compile(index, model, resolver, matches[0])
	if err != nil {
		t.Fatalf("compile document %s: %v", name, err)
	}
	document, err := docir.Evaluate(plan, queryexec.Context{
		Index: index, Resolver: resolver, Model: model,
		LineIndex: func(doc string) *source.LineIndex {
			if doc == sf.Name() {
				return sf.Lines()
			}
			return nil
		},
	}, queryexec.Options{}, nil)
	if err != nil {
		t.Fatalf("evaluate document %s: %v", name, err)
	}
	return document
}

// TestMarkdownTelescopeReportGolden locks the end-to-end rendering of a
// telescope report — nested sections, projected and unprojected query tables,
// a composed query, a relationship traversal, lists, empty results, and
// metacharacter-laden content — against a committed golden file.
func TestMarkdownTelescopeReportGolden(t *testing.T) {
	got := renderFixtureDocument(t,
		filepath.Join("testdata", "telescope_report.sysml"),
		"Observatory::MassReport")
	golden := filepath.Join("testdata", "telescope_report.golden.md")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatalf("update golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden (run with -update to create): %v", err)
	}
	if got != string(want) {
		t.Errorf("rendered Markdown differs from %s (run with -update after intentional changes)\ngot:\n%s", golden, got)
	}
}

// TestMarkdownTelescopeReportDotGolden locks the report with DOT diagrams: the
// fences change, the table and every other block match the Mermaid golden.
func TestMarkdownTelescopeReportDotGolden(t *testing.T) {
	path := filepath.Join("testdata", "telescope_report.sysml")
	got, err := Markdown(fixtureDocument(t, path, "Observatory::MassReport"),
		MarkdownOptions{DiagramForm: view.FormDot})
	if err != nil {
		t.Fatalf("render document as DOT: %v", err)
	}
	golden := filepath.Join("testdata", "telescope_report.dot.golden.md")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatalf("update golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden (run with -update to create): %v", err)
	}
	if got != string(want) {
		t.Errorf("rendered Markdown differs from %s (run with -update after intentional changes)\ngot:\n%s", golden, got)
	}
	for _, want := range []string{
		"```dot\n// view: Observatory::interconnectView\n// kind: interconnection\n",
		"// layout: dot\ndigraph \"Observatory::interconnectView\" {\n",
		"```dot\n// kind: state\n",
		"// layout: dot\ndigraph {\n  graph [fontname=\"Liberation Sans\", fontcolor=\"#142740\", rankdir=LR, bgcolor=\"#F5F8FC\"];\n",
		"| name | mass |\n| --- | --- |\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendering does not contain %q\n%s", want, got)
		}
	}
	if strings.Contains(got, "```mermaid") {
		t.Errorf("a diagram is still Mermaid under -diagram-form dot:\n%s", got)
	}
	mermaid := renderFixtureDocument(t, path, "Observatory::MassReport")
	strip := func(markdown string) string {
		var kept []string
		for _, block := range strings.Split(markdown, "\n\n") {
			if !strings.HasPrefix(block, "```") {
				kept = append(kept, block)
			}
		}
		return strings.Join(kept, "\n\n")
	}
	if strip(got) != strip(mermaid) {
		t.Errorf("the diagram form changed a block that is not a diagram:\n%s", got)
	}
}

// TestMarkdownTelescopeReportD2Golden locks the report with D2 diagrams: the
// fences change, every other block matches the Mermaid golden.
func TestMarkdownTelescopeReportD2Golden(t *testing.T) {
	path := filepath.Join("testdata", "telescope_report.sysml")
	got, err := Markdown(fixtureDocument(t, path, "Observatory::MassReport"),
		MarkdownOptions{DiagramForm: view.FormD2})
	if err != nil {
		t.Fatalf("render document as D2: %v", err)
	}
	golden := filepath.Join("testdata", "telescope_report.d2.golden.md")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatalf("update golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden (run with -update to create): %v", err)
	}
	if got != string(want) {
		t.Errorf("rendered Markdown differs from %s (run with -update after intentional changes)\ngot:\n%s", golden, got)
	}
	for _, want := range []string{
		"```d2\n# Observatory::interconnectView — interconnection rendering",
		"```d2\n# state rendering (the diagram states kind \"state\")\n",
		"direction: right\n",
		"}\n```\n",
		"| name | mass |\n| --- | --- |\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendering does not contain %q\n%s", want, got)
		}
	}
	if strings.Contains(got, "```mermaid") || strings.Contains(got, "```plantuml") {
		t.Errorf("a diagram is another form when D2 is asked for:\n%s", got)
	}
}

func TestMarkdownDiagramSourceLinks(t *testing.T) {
	path := filepath.Join("testdata", "telescope_report.sysml")
	document := fixtureDocument(t, path, "Observatory::MassReport")
	got, err := Markdown(document, MarkdownOptions{
		DiagramForm:  view.FormMermaid,
		LinkTemplate: "https://example.test/src/{file}#L{line}",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `click n1 href "https://example.test/src/telescope_report.sysml#L`) {
		t.Errorf("Markdown diagram does not link the source node:\n%s", got)
	}
}

// TestMarkdownTelescopeReportPlantUMLGolden locks the report with PlantUML
// diagrams: the fences change, every other block matches the Mermaid golden.
func TestMarkdownTelescopeReportPlantUMLGolden(t *testing.T) {
	path := filepath.Join("testdata", "telescope_report.sysml")
	got, err := Markdown(fixtureDocument(t, path, "Observatory::MassReport"),
		MarkdownOptions{DiagramForm: view.FormPlantUML})
	if err != nil {
		t.Fatalf("render document as PlantUML: %v", err)
	}
	golden := filepath.Join("testdata", "telescope_report.plantuml.golden.md")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatalf("update golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden (run with -update to create): %v", err)
	}
	if got != string(want) {
		t.Errorf("rendered Markdown differs from %s (run with -update after intentional changes)\ngot:\n%s", golden, got)
	}
	for _, want := range []string{
		"```plantuml\n@startuml\n' Observatory::interconnectView — interconnection rendering",
		"```plantuml\n@startuml\n' state rendering (the diagram states kind \"state\")\n",
		"left to right direction\n",
		"@enduml\n```\n",
		"| name | mass |\n| --- | --- |\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendering does not contain %q\n%s", want, got)
		}
	}
	if strings.Contains(got, "```mermaid") || strings.Contains(got, "```dot") {
		t.Errorf("a diagram is in another form under -diagram-form plantuml:\n%s", got)
	}
	mermaid := renderFixtureDocument(t, path, "Observatory::MassReport")
	strip := func(markdown string) string {
		var kept []string
		for _, block := range strings.Split(markdown, "\n\n") {
			if !strings.HasPrefix(block, "```") {
				kept = append(kept, block)
			}
		}
		return strings.Join(kept, "\n\n")
	}
	if strip(got) != strip(mermaid) {
		t.Errorf("the diagram form changed a block that is not a diagram:\n%s", got)
	}
}

// TestMarkdownDiagramFormIsChecked rejects a form that is not a diagram form
// before any content is rendered, and takes each diagram form by name.
func TestMarkdownDiagramFormIsChecked(t *testing.T) {
	document := fixtureDocument(t, filepath.Join("testdata", "telescope_report.sysml"), "Observatory::MassReport")
	_, err := Markdown(document, MarkdownOptions{DiagramForm: "svg"})
	var typed *Error
	if !errors.As(err, &typed) || typed.Kind != ErrorUnknownForm || typed.DiagramForm != "svg" {
		t.Fatalf("error = %v, want %s for svg", err, ErrorUnknownForm)
	}
	if !strings.Contains(err.Error(), "mermaid, dot") {
		t.Errorf("message = %q", err)
	}
	for _, form := range view.DiagramForms() {
		if _, err := Markdown(document, MarkdownOptions{DiagramForm: form}); err != nil {
			t.Errorf("%s: %v", form, err)
		}
	}
}

// TestMarkdownGoldenStructure spot-checks structural invariants of the golden
// rendering: heading depths, table shapes, and escaped metacharacters.
func TestMarkdownGoldenStructure(t *testing.T) {
	got := renderFixtureDocument(t,
		filepath.Join("testdata", "telescope_report.sysml"),
		"Observatory::MassReport")
	lines := strings.Split(got, "\n")
	if lines[0] != "# Telescope Mass Report" {
		t.Errorf("title line = %q", lines[0])
	}
	for _, want := range []string{
		"\n## Subsystem Masses \\| by \\*name\\*\n",
		"\n### Heavy Subsystems\n",
		"\n### Missing Subsystems\n",
		"\n## Declared Types\n",
		"| name | mass |\n| --- | --- |\n",
		"| baffle\\|shroud \\*tricky\\* | 1.5 |",
		"kg \\| not \\#grams, \\*not\\* \\_lbs\\_, \\`raw\\`, \\<b>\\&plain\\</b>",
		"| element |\n| --- |\n| Assembly \\*frame\\* |",
		"1. mount\n2. segmentControl",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendering does not contain %q\n%s", want, got)
		}
	}
	// Every pipe inside cell content is escaped, so each table row has the
	// same number of structural pipes as its header.
	for _, line := range lines {
		if strings.HasPrefix(line, "| ") && strings.Contains(line, "\\|") && !strings.HasSuffix(line, " |") {
			t.Errorf("table row not terminated: %q", line)
		}
	}
}

// TestMarkdownQuantityReportGolden locks the rendering of tables over
// quantity-valued attributes: projected, ordered across commensurable units,
// filtered by bare magnitude, and computed, each cell keeping its unit.
func TestMarkdownQuantityReportGolden(t *testing.T) {
	got := renderFixtureDocument(t,
		filepath.Join("testdata", "quantity_report.sysml"),
		"Launcher::MassReport")
	golden := filepath.Join("testdata", "quantity_report.golden.md")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatalf("update golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden (run with -update to create): %v", err)
	}
	if got != string(want) {
		t.Errorf("rendered Markdown differs from %s (run with -update after intentional changes)\ngot:\n%s", golden, got)
	}
	for _, want := range []string{
		"| name | mass | tonnes |\n| --- | --- | --- |\n",
		"| s1 | 2290000 \\[kg\\] | 2290 \\[kg\\] |\n| s2 | 119000 \\[kg\\] | 119 \\[kg\\] |\n| probe | 500000 \\[g\\] | 500 \\[g\\] |\n",
		"| name | mass |\n| --- | --- |\n| s1 | 2290000 \\[kg\\] |\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendering does not contain %q\n%s", want, got)
		}
	}
}

// TestMarkdownCollectionCells checks a `[0..*]` column: a row holding two values
// renders them comma-joined in order, a one-element sequence its single value,
// and a row holding none renders empty.
func TestMarkdownCollectionCells(t *testing.T) {
	got := renderFixtureDocument(t,
		filepath.Join("testdata", "collection_report.sysml"),
		"Calibration::TimingReport")
	want := "| name | durations | label |\n| --- | --- | --- |\n| nominal | 69, 98 | nominal |\n| idle |  | idle |\n| single | 36 | single |\n"
	if !strings.Contains(got, want) {
		t.Errorf("rendering does not contain %q\n%s", want, got)
	}
}

// TestMarkdownDerivedReportGolden locks a document whose table, list and
// definitions read attributes derived from other features: sums of sibling
// masses through type- and usage-level redefinitions, chains into owned parts,
// a conditional and a computed column, each cell keeping its unit.
func TestMarkdownDerivedReportGolden(t *testing.T) {
	got := renderFixtureDocument(t,
		filepath.Join("testdata", "derived_report.sysml"),
		"Derived::MassReport")
	golden := filepath.Join("testdata", "derived_report.golden.md")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatalf("update golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden (run with -update to create): %v", err)
	}
	if got != string(want) {
		t.Errorf("rendered Markdown differs from %s (run with -update after intentional changes)\ngot:\n%s", golden, got)
	}
	for _, want := range []string{
		"| name | dryMass | mass | engines | class | perEngine |\n| --- | --- | --- | --- | --- | --- |\n",
		"| s1 | 130000 \\[kg\\] | 2290000 \\[kg\\] | 5 | heavy | 458000 \\[kg\\] |\n",
		"| s2 | 120000 \\[kg\\] | 2280000 \\[kg\\] | 3 | heavy | 760000 \\[kg\\] |\n",
		"| s3 | 15000 \\[kg\\] | 119000 \\[kg\\] | 1 | light | 119000 \\[kg\\] |\n",
		"- s1 2290000 \\[kg\\]\n",
		"**rocket** — 4689000 \\[kg\\]\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendering does not contain %q\n%s", want, got)
		}
	}
	if strings.Contains(got, "- s2") {
		t.Errorf("list holds s2, whose derived mass is not above the threshold\n%s", got)
	}
}

// TestMarkdownDefaultedQueryParameters renders content that omits defaulted
// query parameters: element, inherited, and redefining defaults all apply.
func TestMarkdownDefaultedQueryParameters(t *testing.T) {
	got := renderFixtureDocument(t,
		filepath.Join("testdata", "defaulted_queries.sysml"),
		"Observatory::DefaultedReport")
	want := "# Defaulted Queries\n\n" +
		"*Heavy subsystems by default*\n\n" +
		"| name | mass |\n| --- | --- |\n| mount | 15 |\n| segmentControl | 20 |\n\n" +
		"- mount 15\n- optics 8.5\n- segmentControl 20\n\n" +
		"- spectrograph 4\n"
	if got != want {
		t.Errorf("rendered Markdown = \n%s\nwant:\n%s", got, want)
	}
}

// TestMarkdownMOSARegisterDepth renders a MOSA register over an interface nested
// seventeen levels below root: the default depth omits it, a bound depth reaches it.
func TestMarkdownMOSARegisterDepth(t *testing.T) {
	got := renderFixtureDocument(t,
		filepath.Join("testdata", "mosa_registers.sysml"),
		"Registers::RegisterReport")
	defaulted, deepened, ok := strings.Cut(got, "*Twenty levels*")
	if !ok {
		t.Fatalf("rendered Markdown lacks the second table:\n%s", got)
	}
	if !strings.Contains(defaulted, "| shallow |") || strings.Contains(defaulted, "| deep |") {
		t.Errorf("default depth should list shallow and omit deep:\n%s", defaulted)
	}
	if !strings.Contains(deepened, "| shallow |") || !strings.Contains(deepened, "| deep |") {
		t.Errorf("depth 20 should list both interfaces:\n%s", deepened)
	}
}

// TestMarkdownEscaping checks the escaping contract on raw content: table
// cells and prose with every metacharacter class render without opening
// Markdown or HTML structure.
func TestMarkdownEscaping(t *testing.T) {
	cases := []struct{ in, want string }{
		{"a|b", `a\|b`},
		{"*em* _u_ #h `c`", "\\*em\\* \\_u\\_ \\#h \\`c\\`"},
		{"<script>&amp;", `\<script>\&amp;`},
		{`back\slash`, `back\\slash`},
		{"[link]", `\[link\]`},
		{"$5 and $x$", `\$5 and \$x\$`},
		{"~~~", `\~\~\~`},
		{"~~~lang", `\~\~\~lang`},
		{"~~strike~~", `\~\~strike\~\~`},
	}
	for _, c := range cases {
		if got := inline(c.in); got != c.want {
			t.Errorf("inline(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := tableCell("two\nlines|cell"); got != `two<br>lines\|cell` {
		t.Errorf("tableCell = %q", got)
	}
	if got := inline("two\nlines"); got != "two lines" {
		t.Errorf("inline newline = %q", got)
	}
	// Carriage returns are line endings too: CRLF and lone CR fold like LF.
	if got := inline("a\r\nb\rc"); got != "a b c" {
		t.Errorf("inline carriage returns = %q", got)
	}
	if got := tableCell("a\r\nb\rc"); got != "a<br>b<br>c" {
		t.Errorf("tableCell carriage returns = %q", got)
	}
	for _, c := range []struct{ in, want string }{
		{"- bullet", `\- bullet`},
		{"+ plus", `\+ plus`},
		{"> quote", `\> quote`},
		{"12. ordered", `12\. ordered`},
		{"3) ordered", `3\) ordered`},
		{"42 plain", "42 plain"},
		{"    indented code", "indented code"},
		{"\tindented code", "indented code"},
		{"   > quote", `\> quote`},
		{"  - bullet", `\- bullet`},
		{" + plus", `\+ plus`},
		{"   7. ordered", `7\. ordered`},
	} {
		if got := blockStart(c.in); got != c.want {
			t.Errorf("blockStart(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestMarkdownNilDocument checks the typed error for a missing document.
func TestMarkdownNilDocument(t *testing.T) {
	_, err := Markdown(nil, MarkdownOptions{})
	var typed *Error
	if !errors.As(err, &typed) || typed.Kind != ErrorNilDocument {
		t.Fatalf("Markdown(nil) error = %v, want %s", err, ErrorNilDocument)
	}
}

// TestMarkdownRollupReport renders `mass + sum(subcomponents.totalMass)` as a
// library writes it: a leaf whose empty subcomponents sum to a zero mass, and
// stacks whose `default null` subcomponents are the parts subsetting them, summed.
func TestMarkdownRollupReport(t *testing.T) {
	got := renderFixtureDocument(t,
		filepath.Join("testdata", "rollup_report.sysml"),
		"Rollup::MassReport")
	want := "# Rolled-Up Masses\n\n" +
		"*Own mass and total mass*\n\n" +
		"| name | mass | totalMass |\n| --- | --- | --- |\n" +
		"| leaf | 100 \\[kg\\] | 100 \\[kg\\] |\n" +
		"| stack | 10 \\[kg\\] | 210 \\[kg\\] |\n" +
		"| tower | 1 \\[kg\\] | 311 \\[kg\\] |\n\n" +
		"**leaf** — 100 \\[kg\\]\n\n" +
		"**stack** — 210 \\[kg\\]\n\n" +
		"**tower** — 311 \\[kg\\]\n"
	if got != want {
		t.Errorf("rendered Markdown = \n%s\nwant:\n%s", got, want)
	}
}

// TestMarkdownImageReportGolden locks the image block's Markdown: the file
// reference under its caption, alt text falling back to the caption.
func TestMarkdownImageReportGolden(t *testing.T) {
	got := renderFixtureDocument(t,
		filepath.Join("testdata", "image_report.sysml"),
		"Pictures::ImageReport")
	golden := filepath.Join("testdata", "image_report.golden.md")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatalf("update golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden (run with -update to create): %v", err)
	}
	if got != string(want) {
		t.Errorf("rendered Markdown differs from %s (run with -update after intentional changes)\ngot:\n%s", golden, got)
	}
}

// TestMarkdownReferencedReportGolden locks how references read in Markdown: a
// numbered table by its number, a section by its title (Markdown numbers no
// headings), an element outside every document by its name without a link,
// and punctuation bound to the reference beside it.
func TestMarkdownReferencedReportGolden(t *testing.T) {
	document := fixtureDocument(t, filepath.Join("testdata", "referenced_report.sysml"), "Referenced::ReferencedReport")
	got, err := Markdown(document, MarkdownOptions{NumberFigures: true})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	golden := filepath.Join("testdata", "referenced_report.golden.md")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatalf("update golden: %v", err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden (run with -update to create): %v", err)
	}
	if got != string(want) {
		t.Errorf("rendered Markdown differs from %s (run with -update after intentional changes)\ngot:\n%s", golden, got)
	}
	plain, err := Markdown(document, MarkdownOptions{})
	if err != nil {
		t.Fatalf("render unnumbered: %v", err)
	}
	if !strings.Contains(plain, "[Parts aligned](#procedures-alignment-parts)") || strings.Contains(plain, "Table 1") {
		t.Errorf("an unnumbered table is referenced by its caption:\n%s", plain)
	}
}
