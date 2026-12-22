package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/translate/filename"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// renderModel declares a view stating no rendering, one exposing nothing, and a
// part def to ask for by mistake.
const renderModel = `package Demo {
    private import OpenSysMLRenderings::*;
    part def Vehicle { part wheel : Wheel; }
    part def Wheel;
    part def Person;
    use case def Mission { subject vehicle : Vehicle; actor pilot : Person; }
    view overview { expose Demo::Vehicle; }
    view cases { expose Demo::Mission; render asCaseDiagram; }
    view mixed { expose Demo; render asMixedDiagram; }
    view parts { expose Demo::Vehicle; render Views::asElementTable; }
    view empty;
}
`

// The rendering is the run's result on stdout, and everything about the run —
// what was loaded, what the rendering could not show — is on stderr.
func TestRenderWritesTheArtifactOnStdout(t *testing.T) {
	binary := buildCLI(t)

	got := runStreams(t, binary, renderModel, "-render", "Demo::overview", "-render-show", "keywords,typings")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	for _, want := range []string{"flowchart TD", "*«part def»*\n**Vehicle**"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, got.stdout)
		}
	}
	if strings.Contains(got.stdout, "✓ package Demo") {
		t.Errorf("the load report landed in the artifact:\n%s", got.stdout)
	}
	if !strings.Contains(got.stderr, "package Demo") {
		t.Errorf("stderr does not say what the load declared:\n%s", got.stderr)
	}
}

func TestRenderCaseAndMixedViewsAndPseudoViews(t *testing.T) {
	binary := buildCLI(t)
	cases := []struct {
		view string
		flow string
	}{
		{"Demo::cases", "flowchart LR"},
		{"#case", "flowchart LR"},
		{"#case:Demo::Mission", "flowchart LR"},
		{"#mixed", "flowchart TD"},
		{"#mixed:Demo::Mission", "flowchart TD"},
	}
	for _, tc := range cases {
		got := runStreams(t, binary, renderModel, "-render", tc.view)
		if got.status != exitHolds {
			t.Fatalf("-render %s: exit status = %d\n%s", tc.view, got.status, got.output())
		}
		if !strings.Contains(got.stdout, tc.flow) {
			t.Errorf("-render %s lacks %q:\n%s", tc.view, tc.flow, got.stdout)
		}
	}
}

func TestRenderTextFormAndOutputFile(t *testing.T) {
	binary := buildCLI(t)

	out := filepath.Join(t.TempDir(), "view.txt")
	got := runStreams(t, binary, renderModel, "-render", "Demo::overview", "-render-form", "text", "-o", out)
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	if !strings.Contains(got.stderr, "wrote "+out) {
		t.Errorf("stderr should name the file written, got:\n%s", got.stderr)
	}
	written, err := os.ReadFile(out) // #nosec G304 -- the test wrote this path.
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(written), "Demo::overview - tree rendering") {
		t.Errorf("the rendering is missing from the file:\n%s", written)
	}
	if strings.Contains(string(written), "wrote ") {
		t.Errorf("the file carries a line about the run:\n%s", written)
	}
}

// A tabular view writes a Markdown table by default and aligned columns as text,
// since a table is no Mermaid diagram.
func TestRenderOfATabularView(t *testing.T) {
	binary := buildCLI(t)

	got := runStreams(t, binary, renderModel, "-render", "Demo::parts")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	for _, want := range []string{"| Element | Kind | Type | Declared in |", "| Demo::Vehicle | part def |"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, got.stdout)
		}
	}
	text := runStreams(t, binary, renderModel, "-render", "Demo::parts", "-render-form", "text")
	if !strings.Contains(text.stdout, "Declared in") || !strings.Contains(text.stdout, "\n-----") {
		t.Errorf("the text form is no aligned table:\n%s", text.stdout)
	}
	mermaid := runStreams(t, binary, renderModel, "-render", "Demo::parts", "-render-form", "mermaid")
	if mermaid.status != exitUnevaluable || !strings.Contains(mermaid.stderr, "ask for text, markdown, csv or tsv") {
		t.Errorf("Mermaid of a table = %d\n%s", mermaid.status, mermaid.output())
	}
}

const matrixModel = `package Example {
    private import StandardViewDefinitions::*;
    requirement def Requirement;
    requirement r : Requirement;
    part def Vehicle;
    part vehicle : Vehicle {
        satisfy r;
    }
    view def RelationshipMatrixView :> GridView {
        filter @SysML::SatisfyRequirementUsage;
    }
    view relationshipMatrix : RelationshipMatrixView {
        expose vehicle::**;
    }
}
`

func TestRenderOfAGridViewRelationshipMatrix(t *testing.T) {
	binary := buildCLI(t)

	for _, tc := range []struct {
		form string
		want string
	}{
		{"text", "Example::relationshipMatrix - matrix rendering"},
		{"markdown", "| Source / Target | Example::r |"},
		{"csv", "Source / Target,Example::r\nExample::vehicle,satisfy\n"},
		{"tsv", "Source / Target\tExample::r\nExample::vehicle\tsatisfy\n"},
	} {
		t.Run(tc.form, func(t *testing.T) {
			got := runStreams(t, binary, matrixModel, "-render", "Example::relationshipMatrix", "-render-form", tc.form)
			if got.status != exitHolds {
				t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
			}
			if !strings.Contains(got.stdout, tc.want) {
				t.Errorf("stdout is missing %q:\n%s", tc.want, got.stdout)
			}
		})
	}

	for _, form := range []string{"mermaid", "dot", "plantuml", "d2"} {
		got := runStreams(t, binary, matrixModel, "-render", "Example::relationshipMatrix", "-render-form", form)
		if got.status != exitUnevaluable || !strings.Contains(got.stderr, "matrix rendering is not written as "+form) {
			t.Errorf("matrix as %s = %d\n%s", form, got.status, got.output())
		}
	}

	dir := filepath.Join(t.TempDir(), "matrix")
	all := runStreams(t, binary, matrixModel, "-render-all", dir)
	if all.status != exitHolds {
		t.Fatalf("-render-all exit status = %d, want %d\n%s", all.status, exitHolds, all.output())
	}
	written, err := os.ReadFile(filepath.Join(dir, "Example.relationshipMatrix.md")) // #nosec G304 -- the test wrote this path.
	if err != nil {
		t.Fatalf("read -render-all matrix: %v", err)
	}
	if !strings.Contains(string(written), "| Source / Target | Example::r |") {
		t.Errorf("-render-all matrix is missing its table:\n%s", written)
	}
}

// A table is written as CSV or TSV when asked, on stdout or into a file, and a
// graph-shaped view is refused either form.
func TestRenderOfATableAsDelimitedValues(t *testing.T) {
	binary := buildCLI(t)

	csvOut := runStreams(t, binary, renderModel, "-render", "Demo::parts", "-render-form", "csv")
	if csvOut.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", csvOut.status, exitHolds, csvOut.output())
	}
	if !strings.HasPrefix(csvOut.stdout, "Element,Kind,Type,Declared in\nDemo::Vehicle,part def,,\n") {
		t.Errorf("stdout is no CSV table:\n%s", csvOut.stdout)
	}
	out := filepath.Join(t.TempDir(), "parts.tsv")
	tsvOut := runStreams(t, binary, renderModel, "-render", "Demo::parts", "-render-form", "tsv", "-o", out)
	if tsvOut.status != exitHolds || tsvOut.stdout != "" || !strings.Contains(tsvOut.stderr, "(tsv, ") {
		t.Fatalf("exit status = %d, want %d\n%s", tsvOut.status, exitHolds, tsvOut.output())
	}
	written, err := os.ReadFile(out) // #nosec G304 -- the test wrote this path.
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(written), "Element\tKind\tType\tDeclared in\nDemo::Vehicle\tpart def\t\t\n") {
		t.Errorf("the file is no TSV table:\n%s", written)
	}
	tree := runStreams(t, binary, renderModel, "-render", "Demo::overview", "-render-form", "csv")
	if tree.status != exitUnevaluable || !strings.Contains(tree.stderr, "is not written as csv") {
		t.Errorf("CSV of a tree = %d\n%s", tree.status, tree.output())
	}
}

// -render-all with a forced csv or tsv form writes each table under that
// extension and skips every view that is no table.
func TestRenderAllForcedDelimitedFormWritesTablesOnly(t *testing.T) {
	binary := buildCLI(t)
	for _, form := range []string{"csv", "tsv"} {
		dir := filepath.Join(t.TempDir(), form)
		got := runStreams(t, binary, renderModel, "-render-all", dir, "-render-form", form)
		if got.status != exitHolds {
			t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != 1 || files[0].Name() != "Demo.parts."+form {
			t.Errorf("-render-form %s wrote %v, want only Demo.parts.%s", form, files, form)
		}
		if !strings.Contains(got.stderr, "Demo::overview") {
			t.Errorf("-render-form %s did not report the skipped tree:\n%s", form, got.stderr)
		}
	}
}

// The DOT form is asked for by name, writes a digraph of the same rendering
// into a .dot file, and is refused for a table with the forms a table has.
func TestRenderDotForm(t *testing.T) {
	binary := buildCLI(t)

	got := runStreams(t, binary, renderModel, "-render", "Demo::overview", "-render-form", "dot", "-render-show", "keywords,typings")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	for _, want := range []string{"// view: Demo::overview", "// layout: dot", `digraph "Demo::overview" {`, `<td align="center" border="2" sides="L" color="#0072B2" bgcolor="#D1E6F1"><font point-size="10"><i>«part def»</i></font><br/><b>Vehicle</b></td>`, `"n0" -> "n1" [dir=back, arrowtail=diamond];`} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, got.stdout)
		}
	}
	if strings.Contains(got.stdout, "flowchart") {
		t.Errorf("the DOT form is Mermaid:\n%s", got.stdout)
	}

	dir := filepath.Join(t.TempDir(), "rendered")
	got = runStreams(t, binary, renderAllModel, "-render-all", dir, "-render-form", "dot")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	for _, want := range []string{
		"wrote " + filepath.Join(dir, "Demo.treeView.dot") + " (dot, ",
		"wrote " + filepath.Join(dir, "Demo.stateView.dot") + " (dot, ",
		"Demo::tableView: skipped:",
		"not written as dot; ask for text, markdown, csv or tsv",
	} {
		if !strings.Contains(got.stderr, want) {
			t.Errorf("stderr is missing %q:\n%s", want, got.stderr)
		}
	}
	state, err := os.ReadFile(filepath.Join(dir, "Demo.stateView.dot"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`digraph "Demo::stateView" {`, "shape=point", "style=filled;"} {
		if !strings.Contains(string(state), want) {
			t.Errorf("state artifact is missing %q:\n%s", want, state)
		}
	}
	if strings.Contains(string(state), `style="rounded,filled"`) {
		t.Errorf("the default DOT state boxes should be square:\n%s", state)
	}

	table := runStreams(t, binary, renderModel, "-render", "Demo::parts", "-render-form", "dot")
	if table.status != exitUnevaluable || !strings.Contains(table.stderr, "table rendering is not written as dot; ask for text, markdown, csv or tsv") {
		t.Errorf("DOT of a table = %d\n%s", table.status, table.output())
	}
}

// The PlantUML form is asked for by name, writes a class diagram of the same
// rendering into a .puml file, takes a palette with the DOT form's fills, and
// is refused for a table with the forms a table has.
func TestRenderPlantUMLForm(t *testing.T) {
	binary := buildCLI(t)

	got := runStreams(t, binary, renderModel, "-render", "Demo::overview", "-render-form", "plantuml", "-render-show", "keywords,typings")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	for _, want := range []string{"@startuml\n' Demo::overview — tree rendering\nmainframe <size:10>//«view»//</size> **Demo::overview**\\n<size:10>expose Demo::Vehicle</size>\n<style>", "skinparam wrapWidth 300", "hide circle", `class "<size:10>//«part def»//</size>\n**Vehicle**" as n0 <<part def>>`, `as n1 <<part>> <<usage>>`, "n0 *-- n1\n@enduml\n"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, got.stdout)
		}
	}
	if strings.Contains(got.stdout, "flowchart") || strings.Contains(got.stdout, "digraph") {
		t.Errorf("the PlantUML form is another form:\n%s", got.stdout)
	}

	dir := filepath.Join(t.TempDir(), "rendered")
	got = runStreams(t, binary, renderAllModel, "-render-all", dir, "-render-form", "plantuml", "-render-palette", "okabe-ito")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	for _, want := range []string{
		"wrote " + filepath.Join(dir, "Demo.treeView.puml") + " (plantuml, ",
		"wrote " + filepath.Join(dir, "Demo.stateView.puml") + " (plantuml, ",
		"Demo::tableView: skipped:",
		"not written as plantuml; ask for text, markdown, csv or tsv",
	} {
		if !strings.Contains(got.stderr, want) {
			t.Errorf("stderr is missing %q:\n%s", want, got.stderr)
		}
	}
	state, err := os.ReadFile(filepath.Join(dir, "Demo.stateView.puml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"' Demo::stateView — state rendering", `as n0 <<state def>> {`, "  [*] --> n1\n}"} {
		if !strings.Contains(string(state), want) {
			t.Errorf("state artifact is missing %q:\n%s", want, state)
		}
	}
	tree, err := os.ReadFile(filepath.Join(dir, "Demo.treeView.puml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tree), "#E69F00;line:E69F00") {
		t.Errorf("-render-all did not fill from the palette:\n%s", tree)
	}

	table := runStreams(t, binary, renderModel, "-render", "Demo::parts", "-render-form", "plantuml")
	if table.status != exitUnevaluable || !strings.Contains(table.stderr, "table rendering is not written as plantuml; ask for text, markdown, csv or tsv") {
		t.Errorf("PlantUML of a table = %d\n%s", table.status, table.output())
	}

	unknown := runStreams(t, binary, renderModel, "-render", "Demo::overview", "-render-form", "plantuml", "-render-palette", "rainbow")
	if unknown.status != exitUnevaluable || !strings.Contains(unknown.stderr, `-render-palette: unknown palette "rainbow"`) || unknown.stdout != "" {
		t.Errorf("an unknown palette = %d\n%s", unknown.status, unknown.output())
	}
}

// The D2 form is asked for by name, writes the same rendering into a .d2
// file, takes a palette with the DOT form's fills, and is refused for a table
// with the forms a table has.
func TestRenderD2Form(t *testing.T) {
	binary := buildCLI(t)

	got := runStreams(t, binary, renderModel, "-render", "Demo::overview", "-render-form", "d2", "-render-show", "keywords,typings")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	for _, want := range []string{"# Demo::overview — tree rendering\nclasses: {\n", `n0: "«part def»\nVehicle" { class: definition }`, "{ class: usage }\n", "\nn0 <- n1: { class: composition }\n"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, got.stdout)
		}
	}
	if strings.Contains(got.stdout, "flowchart") || strings.Contains(got.stdout, "digraph") || strings.Contains(got.stdout, "@startuml") {
		t.Errorf("the D2 form is another form:\n%s", got.stdout)
	}

	dir := filepath.Join(t.TempDir(), "rendered")
	got = runStreams(t, binary, renderAllModel, "-render-all", dir, "-render-form", "d2", "-render-palette", "okabe-ito", "-render-show", "keywords")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	for _, want := range []string{
		"wrote " + filepath.Join(dir, "Demo.treeView.d2") + " (d2, ",
		"wrote " + filepath.Join(dir, "Demo.stateView.d2") + " (d2, ",
		"Demo::tableView: skipped:",
		"not written as d2; ask for text, markdown, csv or tsv",
	} {
		if !strings.Contains(got.stderr, want) {
			t.Errorf("stderr is missing %q:\n%s", want, got.stderr)
		}
	}
	state, err := os.ReadFile(filepath.Join(dir, "Demo.stateView.d2"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Demo::stateView — state rendering", "n0: \"«state def»", "{ class: initial }\n", "\nn0.n2 -> n0.n1: { class: edge }\n"} {
		if !strings.Contains(string(state), want) {
			t.Errorf("state artifact is missing %q:\n%s", want, state)
		}
	}
	tree, err := os.ReadFile(filepath.Join(dir, "Demo.treeView.d2"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tree), `style: { fill: "#E69F00"; stroke: "#`) {
		t.Errorf("-render-all did not fill from the palette:\n%s", tree)
	}

	table := runStreams(t, binary, renderModel, "-render", "Demo::parts", "-render-form", "d2")
	if table.status != exitUnevaluable || !strings.Contains(table.stderr, "table rendering is not written as d2; ask for text, markdown, csv or tsv") {
		t.Errorf("D2 of a table = %d\n%s", table.status, table.output())
	}
	for _, tc := range []struct {
		name, message string
	}{
		{"Demo::cases", "case rendering is not written as d2; ask for text, mermaid, dot, plantuml or drawio"},
		{"Demo::mixed", "mixed rendering is not written as d2; ask for text, mermaid, dot, plantuml or drawio"},
	} {
		got := runStreams(t, binary, renderModel, "-render", tc.name, "-render-form", "d2")
		if got.status != exitUnevaluable || got.stdout != "" || !strings.Contains(got.stderr, tc.message) {
			t.Errorf("D2 of %s = %d\n%s", tc.name, got.status, got.output())
		}
	}

	dir = filepath.Join(t.TempDir(), "case-mixed")
	got = runStreams(t, binary, renderModel, "-render-all", dir, "-render-form", "d2")
	if got.status != exitHolds {
		t.Fatalf("-render-all as d2: exit status = %d\n%s", got.status, got.output())
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	wantFiles := []string{"Demo.empty.d2", "Demo.overview.d2"}
	if len(files) != len(wantFiles) {
		t.Errorf("-render-all as d2 wrote %v, want %v", files, wantFiles)
	} else {
		for i, name := range wantFiles {
			if files[i].Name() != name {
				t.Errorf("-render-all as d2 wrote %v, want %v", files, wantFiles)
				break
			}
		}
	}
	for _, name := range []string{"Demo::cases", "Demo::mixed"} {
		if !strings.Contains(got.stderr, name+": skipped:") || !strings.Contains(got.stderr, "not written as d2") {
			t.Errorf("-render-all did not refuse %s as d2:\n%s", name, got.stderr)
		}
	}
}

// -render-palette fills the DOT and Mermaid forms' nodes from a named palette,
// and is refused with the palettes there are when it names none of them.
func TestRenderPalette(t *testing.T) {
	binary := buildCLI(t)

	got := runStreams(t, binary, renderModel, "-render", "Demo::overview", "-render-form", "dot", "-render-style", "pilot", "-render-palette", "okabe-ito", "-render-show", "keywords,typings")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	for _, want := range []string{`digraph "Demo::overview" {`, `fillcolor="#E69F00", color="#E69F00", penwidth=1, label=<<font point-size="10"><i>«part def»</i></font><br/><b>Vehicle</b>`} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, got.stdout)
		}
	}

	mermaid := runStreams(t, binary, renderModel, "-render", "Demo::overview", "-render-form", "mermaid", "-render-palette", "viridis")
	if mermaid.status != exitHolds || !strings.Contains(mermaid.stdout, "classDef palette0 fill:#") {
		t.Errorf("Mermaid with a palette = %d\n%s", mermaid.status, mermaid.output())
	}
	if strings.Contains(mermaid.stdout, "not represented: palette") {
		t.Errorf("Mermaid did not apply the palette:\n%s", mermaid.stdout)
	}

	unknown := runStreams(t, binary, renderModel, "-render", "Demo::overview", "-render-form", "dot", "-render-palette", "rainbow")
	if unknown.status != exitUnevaluable || !strings.Contains(unknown.stderr, `-render-palette: unknown palette "rainbow"; the palettes are okabe-ito, carbon, tableau, tol-bright, tol-muted, tol-light, brewer-set2, brewer-dark2, viridis, cividis, none`) {
		t.Errorf("an unknown palette = %d\n%s", unknown.status, unknown.output())
	}
	if unknown.stdout != "" {
		t.Errorf("an unknown palette wrote an artifact:\n%s", unknown.stdout)
	}

	alone := runStreams(t, binary, renderModel, "-render-palette", "okabe-ito")
	if alone.status != 2 || !strings.Contains(alone.stderr, "-render-palette is the palette -render or -render-all fills DOT, Mermaid, PlantUML, D2 or drawio with") {
		t.Errorf("a palette without a view = %d\n%s", alone.status, alone.output())
	}

	dir := filepath.Join(t.TempDir(), "rendered")
	all := runStreams(t, binary, renderAllModel, "-render-all", dir, "-render-form", "dot", "-render-palette", "tol-bright")
	if all.status != exitHolds {
		t.Fatalf("-render-all exit status = %d, want %d\n%s", all.status, exitHolds, all.output())
	}
	tree, err := os.ReadFile(filepath.Join(dir, "Demo.treeView.dot"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tree), `color="#4477AA" bgcolor="#DDE7F0"`) {
		t.Errorf("-render-all did not accent the structure title from Tol Bright:\n%s", tree)
	}
}

func TestRenderLinkFlag(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	path := writeModel(t, dir, "linked.sysml", `package Demo {
    part def Vehicle;
    view overview { expose Demo::Vehicle; }
}
`)
	template := "https://example.test/src/{file}#L{line}:{col}"
	got := runFiles(t, binary, []string{path}, "-render", "Demo::overview", "-render-form", "mermaid", "-render-link", template)
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	want := `click n0 href "https://example.test/src/` + filepath.ToSlash(path) + `#L2:`
	if !strings.Contains(got.stdout, want) {
		t.Errorf("rendered artifact lacks the source link %q:\n%s", want, got.stdout)
	}

	allDir := filepath.Join(t.TempDir(), "all")
	all := runFiles(t, binary, []string{path}, "-render-all", allDir, "-render-form", "mermaid", "-render-link", template)
	if all.status != exitHolds {
		t.Fatalf("-render-all status = %d, want %d\n%s", all.status, exitHolds, all.output())
	}
	artifact, err := os.ReadFile(filepath.Join(allDir, "Demo.overview.mmd"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(artifact), want) {
		t.Errorf("-render-all artifact lacks source links:\n%s", artifact)
	}

	invalid := runFiles(t, binary, []string{path}, "-render", "Demo::overview", "-render-link", "https://example.test/{unknown}")
	if invalid.status != exitUnevaluable || !strings.Contains(invalid.stderr, "-render-link: unknown link template placeholder {unknown}") || invalid.stdout != "" {
		t.Errorf("invalid link template = %d\n%s", invalid.status, invalid.output())
	}
	alone := runStreams(t, binary, renderModel, "-render-link", template)
	if alone.status != 2 || !strings.Contains(alone.stderr, "-render-link links rendered elements to their source") {
		t.Errorf("link template without a render target = %d\n%s", alone.status, alone.output())
	}
}

// TestRenderSeveralFiles checks that a view declared in one file renders the
// elements its sibling files declare, loaded as one model, on stdout and into
// -o in the form -render-form names.
func TestRenderSeveralFiles(t *testing.T) {
	binary := buildCLI(t)
	dir := t.TempDir()
	types := writeModel(t, dir, "types.sysml", `package Types {
    part def Wheel;
    part def Vehicle { part wheel : Wheel; }
}
`)
	diagrams := writeModel(t, dir, "diagrams.sysml", `package Diagrams {
    private import Types::*;
    view overview { expose Types::Vehicle; }
    view parts { expose Types::*; render Views::asElementTable; }
}
`)

	got := runFiles(t, binary, []string{types, diagrams}, "-render", "Diagrams::overview", "-render-show", "keywords")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	for _, want := range []string{"flowchart TD", "*«part def»*\n**Vehicle**", "wheel"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, got.stdout)
		}
	}
	for _, want := range []string{"package Types", "package Diagrams"} {
		if !strings.Contains(got.stderr, want) {
			t.Errorf("stderr does not say the load declared %q:\n%s", want, got.stderr)
		}
	}

	out := filepath.Join(dir, "parts.md")
	got = runFiles(t, binary, []string{diagrams, types}, "-render", "Diagrams::parts", "-render-form", "markdown", "-o", out)
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	if got.stdout != "" {
		t.Errorf("stdout is not empty with -o:\n%s", got.stdout)
	}
	if !strings.Contains(got.stderr, "wrote "+out) {
		t.Errorf("stderr should name the file written, got:\n%s", got.stderr)
	}
	written, err := os.ReadFile(out) // #nosec G304 -- the test wrote this path.
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"| Element | Kind | Type | Declared in |", "| Types::Vehicle | part def |", "| Types::Wheel | part def |"} {
		if !strings.Contains(string(written), want) {
			t.Errorf("the table is missing %q:\n%s", want, written)
		}
	}

	got = runFiles(t, binary, []string{types, diagrams}, "-render", "#tree", "-render-form", "text", "-render-show", "qualifiers")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	for _, want := range []string{"Types", "Diagrams"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("#tree over two files is missing %q:\n%s", want, got.stdout)
		}
	}
}

func TestRenderReportsWhatItCouldNotDo(t *testing.T) {
	binary := buildCLI(t)

	cases := []struct {
		name   string
		args   []string
		status int
		stderr []string
	}{{
		name:   "a view exposing nothing renders empty and says so",
		args:   []string{"-render", "Demo::empty"},
		status: exitHolds,
		stderr: []string{"note: Demo::empty renders empty"},
	}, {
		name:   "a name that is no view is reported under the command's prefix",
		args:   []string{"-render", "Demo::Vehicle"},
		status: exitUnevaluable,
		stderr: []string{"sysml: ", "not a view"},
	}, {
		name:   "an unknown name is reported",
		args:   []string{"-render", "Demo::Nope"},
		status: exitUnevaluable,
		stderr: []string{"sysml: "},
	}, {
		name:   "a form that is not a form is reported",
		args:   []string{"-render", "Demo::overview", "-render-form", "png"},
		status: exitUnevaluable,
		stderr: []string{"unknown rendering form \"png\"", "text, mermaid, markdown, dot"},
	}, {
		name:   "the run-only svg form is refused for a model view with its own forms",
		args:   []string{"-render", "Demo::overview", "-render-form", "svg"},
		status: exitUnevaluable,
		stderr: []string{"a tree rendering is not written as svg", "text, mermaid, dot, plantuml, d2 or drawio"},
	}, {
		name:   "a form without a view to render is reported",
		args:   []string{"-render-form", "text"},
		status: exitUnevaluable,
		stderr: []string{"name the view to render with -render"},
	}, {
		name:   "a form without a view to render is reported even while converting",
		args:   []string{"-convert", "ttl", "-render-form", "mermaid"},
		status: exitUnevaluable,
		stderr: []string{"name the view to render with -render"},
	}, {
		name:   "rendering and converting in one run is refused",
		args:   []string{"-render", "Demo::overview", "-convert", "ttl"},
		status: exitUnevaluable,
		stderr: []string{"ask for one per run"},
	}, {
		name:   "rendering decides nothing, so a check may not be asked for with it",
		args:   []string{"-render", "Demo::overview", "-validate"},
		status: exitUnevaluable,
		stderr: []string{"check it in its own run"},
	}}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runStreams(t, binary, renderModel, tc.args...)
			if got.status != tc.status {
				t.Errorf("exit status = %d, want %d\n%s", got.status, tc.status, got.output())
			}
			for _, want := range tc.stderr {
				if !strings.Contains(got.stderr, want) {
					t.Errorf("stderr is missing %q:\n%s", want, got.stderr)
				}
			}
		})
	}
}

// The form -render writes where none was named is the text form at a terminal,
// read by a person, and the kind's machine-readable form into a file or a pipe.
func TestDefaultRenderFormFollowsTheDestination(t *testing.T) {
	cases := []struct {
		name     string
		kind     view.Kind
		output   string
		terminal bool
		want     view.Form
	}{
		{"a table at a terminal", view.KindTable, "", true, view.FormText},
		{"a table into a pipe", view.KindTable, "", false, view.FormMarkdown},
		{"a table into a file", view.KindTable, "table.md", true, view.FormMarkdown},
		{"a matrix into a pipe", view.KindMatrix, "", false, view.FormMarkdown},
		{"a matrix into a file", view.KindMatrix, "matrix.md", true, view.FormMarkdown},
		{"a tree at a terminal", view.KindTree, "", true, view.FormText},
		{"a tree into a pipe", view.KindTree, "", false, view.FormMermaid},
	}
	for _, c := range cases {
		if got := defaultRenderForm(c.kind, c.output, c.terminal); got != c.want {
			t.Errorf("%s: default form = %q, want %q", c.name, got, c.want)
		}
	}
}

// The text form is written to fit the terminal, and to no width at all into a
// file, so a saved artifact does not depend on the window it was written from.
func TestArtifactWidthIsUnboundedIntoAFile(t *testing.T) {
	if got := artifactWidth("", 100); got != 100 {
		t.Errorf("width on stdout = %d, want the terminal's 100", got)
	}
	if got := artifactWidth("table.txt", 100); got != view.WidthUnbounded {
		t.Errorf("width into a file = %d, want %d", got, view.WidthUnbounded)
	}
}

const renderAllModel = `package Demo {
    part def Vehicle;
    state def Machine {
        entry; then idle;
        state idle;
    }
    view treeView { expose Demo::Vehicle; }
    view tableView {
        expose Demo::Vehicle;
        render Views::asElementTable;
    }
    view stateView : StandardViewDefinitions::StateTransitionView {
        expose Demo::Machine;
    }
}
`

func TestRenderAllWritesOneMachineArtifactPerView(t *testing.T) {
	binary := buildCLI(t)
	dir := filepath.Join(t.TempDir(), "rendered")
	got := runStreams(t, binary, renderAllModel, "-render-all", dir)
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	if got.stdout != "" {
		t.Errorf("stdout is not empty:\n%s", got.stdout)
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, file := range files {
		names = append(names, file.Name())
	}
	want := []string{"Demo.stateView.mmd", "Demo.tableView.md", "Demo.treeView.mmd"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("files = %v, want %v", names, want)
	}
	for _, name := range want {
		if !strings.Contains(got.stderr, "wrote "+filepath.Join(dir, name)) {
			t.Errorf("stderr does not list %s:\n%s", name, got.stderr)
		}
	}
	state, err := os.ReadFile(filepath.Join(dir, "Demo.stateView.mmd"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(state), "stateDiagram-v2") {
		t.Errorf("state artifact is not Mermaid:\n%s", state)
	}
	table, err := os.ReadFile(filepath.Join(dir, "Demo.tableView.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(table), "| Element | Kind | Type | Declared in |") {
		t.Errorf("table artifact is not Markdown:\n%s", table)
	}
}

func TestRenderAllForcedTextUsesTxtAndUnboundedWidth(t *testing.T) {
	binary := buildCLI(t)
	dir := filepath.Join(t.TempDir(), "text")
	got := runStreams(t, binary, renderAllModel, "-render-all", dir, "-render-form", "text")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 {
		t.Fatalf("wrote %d files, want 3", len(files))
	}
	for _, file := range files {
		if filepath.Ext(file.Name()) != ".txt" {
			t.Errorf("forced text file = %s", file.Name())
		}
	}
}

func TestRenderAllSkipsUnsupportedKindsAndWrongForcedForms(t *testing.T) {
	binary := buildCLI(t)
	model := `package Demo {
    part def Vehicle;
    view treeView { expose Demo::Vehicle; }
    view textView {
        expose Demo::Vehicle;
        render Views::asTextualNotation;
    }
    view tableView {
        expose Demo::Vehicle;
        render Views::asElementTable;
    }
}`
	dir := filepath.Join(t.TempDir(), "rendered")
	got := runStreams(t, binary, model, "-render-all", dir, "-render-form", "mermaid")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	for _, want := range []string{
		"Demo::textView: skipped: textual rendering",
		"Demo::tableView: skipped:",
		"ask for text, markdown, csv or tsv",
		"wrote " + filepath.Join(dir, "Demo.treeView.mmd"),
	} {
		if !strings.Contains(got.stderr, want) {
			t.Errorf("stderr is missing %q:\n%s", want, got.stderr)
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name() != "Demo.treeView.mmd" {
		t.Errorf("files = %v, want only the tree rendering", files)
	}

	onlyUnsupported := `package Demo {
    part def Vehicle;
    view textView {
        expose Demo::Vehicle;
        render Views::asTextualNotation;
    }
}`
	emptyDir := filepath.Join(t.TempDir(), "unsupported")
	got = runStreams(t, binary, onlyUnsupported, "-render-all", emptyDir)
	if got.status != exitHolds {
		t.Fatalf("only unsupported view status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	files, err = os.ReadDir(emptyDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 || !strings.Contains(got.stderr, "Demo::textView: skipped:") {
		t.Errorf("only unsupported view wrote %v or was not reported:\n%s", files, got.stderr)
	}
}

func TestRenderAllWithoutViewsIsUnevaluable(t *testing.T) {
	binary := buildCLI(t)
	dir := filepath.Join(t.TempDir(), "rendered")
	got := runStreams(t, binary, "package Demo { part def Vehicle; }", "-render-all", dir)
	if got.status != exitUnevaluable {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitUnevaluable, got.output())
	}
	if !strings.Contains(got.stderr, "declares no views") {
		t.Errorf("stderr does not say the model has no views:\n%s", got.stderr)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("destination exists after no-view failure: %v", err)
	}
}

func TestRenderAllStopsWhenAnalysisFails(t *testing.T) {
	binary := buildCLI(t)
	dir := filepath.Join(t.TempDir(), "rendered")
	got := runStreams(t, binary, brokenModel, "-render-all", dir)
	if got.status != exitUnevaluable {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitUnevaluable, got.output())
	}
	if !strings.Contains(got.stderr, "did not analyse cleanly; nothing was rendered") {
		t.Errorf("stderr does not explain the rendering failure:\n%s", got.stderr)
	}
	if got.stdout != "" {
		t.Errorf("stdout is not empty:\n%s", got.stdout)
	}
}

func TestRenderAllPrefixesRenderingNoticesWithTheirView(t *testing.T) {
	binary := buildCLI(t)
	model := `package Demo {
    part def Vehicle;
    view actions : StandardViewDefinitions::ActionFlowView {
        expose Demo::Vehicle;
    }
}`
	dir := filepath.Join(t.TempDir(), "rendered")
	got := runStreams(t, binary, model, "-render-all", dir)
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	if !strings.Contains(got.stderr, "Demo::actions: note:") ||
		!strings.Contains(got.stderr, "Demo::Vehicle") {
		t.Errorf("stderr does not prefix the rendering notice:\n%s", got.stderr)
	}
	if strings.Contains(got.stderr, "\nnote:") {
		t.Errorf("stderr contains an unprefixed rendering notice:\n%s", got.stderr)
	}
}

func TestRenderAllMutualExclusions(t *testing.T) {
	binary := buildCLI(t)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"render", []string{"-render-all", "out", "-render", "Demo::treeView"}, "mutually exclusive"},
		{"output", []string{"-render-all", "out", "-o", "one.mmd"}, "cannot be combined with -output"},
		{"convert", []string{"-render-all", "out", "-convert", "ttl"}, "ask for one per run"},
		{"check", []string{"-render-all", "out", "-validate"}, "check it in its own run"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runStreams(t, binary, renderAllModel, tc.args...)
			if got.status != exitUnevaluable {
				t.Errorf("exit status = %d, want %d\n%s", got.status, exitUnevaluable, got.output())
			}
			if !strings.Contains(got.stderr, tc.want) {
				t.Errorf("stderr is missing %q:\n%s", tc.want, got.stderr)
			}
		})
	}
}

// A view name is a bare filename whatever it contains: `::` reads as `.`, and
// every byte a filesystem refuses or the encoding needs is `%XX`, so two names
// never share a file and the name reads back from it.
func TestRenderFilenameEncodesWhatAFilesystemRefuses(t *testing.T) {
	cases := []struct{ name, want string }{
		{"Demo::treeView", "Demo.treeView.mmd"},
		{"Package::../../outside", "Package.%2E%2E%2F%2E%2E%2Foutside.mmd"},
		{"Ops::'Acquire Telescope Pointing w/NSEN Logical Actual'", "Ops.'Acquire Telescope Pointing w%2FNSEN Logical Actual'.mmd"},
		{`Ops::'a\b:c'`, "Ops.'a%5Cb%3Ac'.mmd"},
		{"Ops::'100% done'", "Ops.'100%25 done'.mmd"},
		{"Ops::'v1.2'", "Ops.'v1%2E2'.mmd"},
		{"Ops::'<a>|b?*\"'", "Ops.'%3Ca%3E%7Cb%3F%2A%22'.mmd"},
		{"Ops::'tab\there'", "Ops.'tab%09here'.mmd"},
		{"Ops::'nul\x00'", "Ops.'nul%00'.mmd"},
		{".hidden", "%2Ehidden.mmd"},
		{"CON", "%43ON.mmd"},
		{"con::view", "%63on.view.mmd"},
		{"'CON '", "'CON '.mmd"},
		{"COM0", "%43OM0.mmd"},
		{"COM¹", "%43OM¹.mmd"},
		{"lpt³::view", "%6Cpt³.view.mmd"},
		{"Ops::CON", "Ops.CON.mmd"},
		{"Ops::Größe", "Ops.Größe.mmd"},
	}
	for _, tc := range cases {
		got := renderFilename(tc.name, view.FormMermaid, false)
		if got != tc.want {
			t.Errorf("renderFilename(%q) = %q, want %q", tc.name, got, tc.want)
		}
		if filepath.Base(got) != got || strings.HasPrefix(got, ".") {
			t.Errorf("renderFilename(%q) = %q is not a bare filename", tc.name, got)
		}
	}
}

// A name too long for one path component is cut to 255 bytes and tagged with a hash of
// the whole, at a boundary that splits neither a `%XX` escape nor a UTF-8 sequence.
func TestRenderFilenameFitsAPathComponent(t *testing.T) {
	long := "TMT::" + strings.Repeat("'Acquire Telescope Pointing w/NSEN'::", 8)
	got := renderFilename(long+"first", view.FormDot, false)
	if len(got) != filename.Max || !strings.HasSuffix(got, ".dot") {
		t.Errorf("renderFilename(long) = %q (%d bytes), want %d ending in .dot", got, len(got), filename.Max)
	}
	if i := strings.LastIndexByte(got, '~'); i < 0 || len(got)-i != 1+2*filename.TagBytes+len(".dot") {
		t.Errorf("renderFilename(long) = %q lacks a %d-byte hash tag before the extension", got, 2*filename.TagBytes)
	}
	if got != renderFilename(long+"first", view.FormDot, false) {
		t.Errorf("renderFilename(long) is not deterministic")
	}
	if renderFilename(long+"second", view.FormDot, false) == got {
		t.Errorf("two long names that differ only past the cut share %q", got)
	}
	a := strings.Repeat("a", 230)
	for _, tc := range []struct{ name, stem string }{
		{a + "aaaa::" + a, a + "aaaa"},
		{a + "aa/" + a, a + "aa"},
		{a + "aaa/" + a, a + "aaa"},
		{a + "a/" + a, a + "a%2F"},
		{a + "aaaö" + a, a + "aaa"},
		{a + "aaö" + a, a + "aaö"},
	} {
		got := renderFilename(tc.name, view.FormDot, false)
		if len(got) > filename.Max || !strings.HasPrefix(got, tc.stem+"~") {
			t.Errorf("renderFilename(%q) = %q (%d bytes), want the stem %q", tc.name, got, len(got), tc.stem)
		}
	}
}

// A view whose name holds a path separator is written beside the others under
// an encoded filename; the run goes on to the views after it.
func TestRenderAllEncodesUnsafeViewNames(t *testing.T) {
	binary := buildCLI(t)
	const model = `package Demo {
    part def Vehicle;
    view 'Acquire Telescope Pointing w/NSEN Logical Actual' {
        expose Demo::Vehicle;
        render Views::asTreeDiagram;
    }
    view after {
        expose Demo::Vehicle;
        render Views::asTreeDiagram;
    }
}
`
	dir := filepath.Join(t.TempDir(), "rendered")
	got := runStreams(t, binary, model, "-render-all", dir, "-render-form", "dot")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, file := range files {
		names = append(names, file.Name())
	}
	want := []string{"Demo.Acquire Telescope Pointing w%2FNSEN Logical Actual.dot", "Demo.after.dot"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("files = %v, want %v", names, want)
	}
}

// The files -render-all plans are distinct letter case aside, and only views the
// written form is written for take part: a view whose plain name is another's
// tagged name is tagged in turn, a view the forced form skips leaves its peer's
// plain name alone, and two names still meeting tagged are refused.
func TestRenderFilenamesMeetOnlyOnce(t *testing.T) {
	tree := func(name string) model.ViewInfo {
		return model.ViewInfo{Name: name, Kind: view.KindTree, Supported: true}
	}
	tagged := renderFilename("Demo::Report", view.FormDot, true)
	tagName := "Demo::" + strings.TrimSuffix(strings.TrimPrefix(tagged, "Demo."), ".dot")
	got, err := renderFilenames([]model.ViewInfo{tree("Demo::Report"), tree("Demo::report"), tree(tagName), tree("Demo::other")}, view.FormDot)
	if err != nil {
		t.Fatal(err)
	}
	if got["Demo::Report"] != tagged || got["Demo::other"] != "Demo.other.dot" {
		t.Errorf("filenames = %v, want Demo::Report as %s and Demo::other plain", got, tagged)
	}
	if got[tagName] == tagged || !strings.Contains(got[tagName], "~") {
		t.Errorf("view %s named like the tag is written to %q, want a tagged name other than %s", tagName, got[tagName], tagged)
	}
	folded := map[string]string{}
	for name, file := range got {
		if other, met := folded[filename.CaseFolded(file)]; met {
			t.Errorf("views %s and %s are both written to %s", other, name, file)
		}
		folded[filename.CaseFolded(file)] = name
	}

	sequence := model.ViewInfo{Name: "Demo::report", Kind: view.KindSequence, Supported: true}
	got, err = renderFilenames([]model.ViewInfo{tree("Demo::Report"), sequence}, view.FormDot)
	if err != nil || len(got) != 1 || got["Demo::Report"] != "Demo.Report.dot" {
		t.Errorf("filenames beside a view DOT skips = %v, %v; want Demo::Report plain alone", got, err)
	}
	got, err = renderFilenames([]model.ViewInfo{tree("Demo::Report"), sequence}, "")
	if err != nil || len(got) != 2 || got["Demo::Report"] == got["Demo::report"] || !strings.Contains(got["Demo::report"], "~") {
		t.Errorf("filenames in machine forms = %v, %v; want both tagged", got, err)
	}

	if _, err := renderFilenames([]model.ViewInfo{tree("Demo::Report"), tree("Demo::Report")}, view.FormDot); err == nil || !strings.Contains(err.Error(), "same rendering path") {
		t.Errorf("one name twice err = %v, want the shared path refused", err)
	}
}

// Two views whose names differ in letter case alone would share one file on a
// filesystem that ignores case, so both are written under hash-tagged names on
// every platform, and a third view that meets neither keeps its plain name.
func TestRenderAllTagsPathsMeetingUnderCaseFolding(t *testing.T) {
	binary := buildCLI(t)
	for _, tc := range []struct{ first, second string }{
		{"Report", "report"},
		{"'Σύνοψις'", "'σύνοψισ'"},
	} {
		model := fmt.Sprintf(`package Demo {
    part def Vehicle;
    view %s {
        expose Demo::Vehicle;
        render Views::asTreeDiagram;
    }
    view %s {
        expose Demo::Vehicle;
        render Views::asTreeDiagram;
    }
    view other {
        expose Demo::Vehicle;
        render Views::asTreeDiagram;
    }
}
`, tc.first, tc.second)
		dir := filepath.Join(t.TempDir(), "rendered")
		got := runStreams(t, binary, model, "-render-all", dir, "-render-form", "dot")
		if got.status != exitHolds {
			t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, file := range files {
			names = append(names, file.Name())
		}
		if len(names) != 3 || !slices.Contains(names, "Demo.other.dot") {
			t.Fatalf("files = %v, want three including Demo.other.dot", names)
		}
		for _, name := range []string{tc.first, tc.second} {
			stem := "Demo." + strings.Trim(name, "'") + "~"
			i := slices.IndexFunc(names, func(f string) bool { return strings.HasPrefix(f, stem) && strings.HasSuffix(f, ".dot") })
			if i < 0 || len(names[i]) != len(stem)+2*filename.TagBytes+len(".dot") {
				t.Errorf("files = %v, want one hash-tagged %s*.dot", names, stem)
			}
		}
	}
}

// The OOSEM view definitions carry their filter and rendering; a usage only
// exposes, and the inherited filter keeps everything else out of the artifact.
func TestRenderAllOOSEMViews(t *testing.T) {
	binary := buildCLI(t)
	const model = `package Demo {
    private import OOSEM::*;
    package Needs {
        #stakeholderNeed requirement coverage;
        #systemRequirement requirement revisit;
        #logical part def Sensing;
        #logical part sensing : Sensing;
        part def Plain;
    }
    view requirements : RequirementsView { expose Needs::*; }
    view architecture : LogicalArchitectureView { expose Needs::*; }
}
`
	dir := filepath.Join(t.TempDir(), "rendered")
	got := runStreams(t, binary, model, "-render-all", dir)
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	table, err := os.ReadFile(filepath.Join(dir, "Demo.requirements.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"| Element | Kind |", "coverage", "revisit"} {
		if !strings.Contains(string(table), want) {
			t.Errorf("requirements table is missing %q:\n%s", want, table)
		}
	}
	for _, unwanted := range []string{"Plain", "sensing"} {
		if strings.Contains(string(table), unwanted) {
			t.Errorf("requirements table leaks %q past the view's filter:\n%s", unwanted, table)
		}
	}
	tree, err := os.ReadFile(filepath.Join(dir, "Demo.architecture.mmd"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"flowchart TD", "Sensing", "sensing"} {
		if !strings.Contains(string(tree), want) {
			t.Errorf("logical tree is missing %q:\n%s", want, tree)
		}
	}
	for _, unwanted := range []string{"Plain", "coverage"} {
		if strings.Contains(string(tree), unwanted) {
			t.Errorf("logical tree leaks %q past the view's filter:\n%s", unwanted, tree)
		}
	}
}

// portedModel connects two parts at the ports their definitions declare and
// leaves a third's port unconnected.
const portedModel = `package Demo {
    port def Signal;
    part def Sender { port out1 : Signal; }
    part def Receiver { port in1 : ~Signal; port spare : Signal; }
    part def Link {
        part sender : Sender;
        part receiver : Receiver;
        interface wire connect sender.out1 to receiver.in1;
    }
    view link { expose Demo::Link::*; render Views::asInterconnectionDiagram; }
}
`

// -render-ports chooses how much of a part's ports an interconnection or mixed rendering draws:
// minimal, the default, the ports a connector ends at, named alone; full, every
// port, typed. A name that is neither is refused with the two there are, and
// the flag without something to render likewise.
func TestRenderPorts(t *testing.T) {
	binary := buildCLI(t)

	minimal := runStreams(t, binary, portedModel, "-render", "Demo::link", "-render-form", "dot", "-render-show", "edge-labels")
	if minimal.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", minimal.status, exitHolds, minimal.output())
	}
	for _, want := range []string{`<font point-size="8">^out1</font>`, `<font point-size="8">^in1</font>`, `[label="wire", arrowhead=none, penwidth=3, color="#0C5855"];`} {
		if !strings.Contains(minimal.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, minimal.stdout)
		}
	}
	if strings.Contains(minimal.stdout, "spare") || strings.Contains(minimal.stdout, "Signal") {
		t.Errorf("the default drew an unconnected port or a type:\n%s", minimal.stdout)
	}

	full := runStreams(t, binary, portedModel, "-render", "Demo::link", "-render-form", "plantuml", "-render-ports", "full", "-render-show", "typings")
	if full.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", full.status, exitHolds, full.output())
	}
	for _, want := range []string{`port "^out1 : Signal" as `, `port "^in1 : <U+007E>Signal" as `, `port "^spare : Signal" as `} {
		if !strings.Contains(full.stdout, want) {
			t.Errorf("-render-ports full is missing %q:\n%s", want, full.stdout)
		}
	}

	unknown := runStreams(t, binary, portedModel, "-render", "Demo::link", "-render-form", "dot", "-render-ports", "all")
	if unknown.status != exitUnevaluable || !strings.Contains(unknown.stderr, `-render-ports: unknown port display "all"; the displays are minimal, full`) || unknown.stdout != "" {
		t.Errorf("an unknown port display = %d\n%s", unknown.status, unknown.output())
	}

	alone := runStreams(t, binary, portedModel, "-render-ports", "full")
	if alone.status != 2 || !strings.Contains(alone.stderr, "-render-ports is how much of a part's ports -render or -render-all draws") {
		t.Errorf("-render-ports alone = %d\n%s", alone.status, alone.output())
	}
}

// -render-show names the optional notation elements a rendering draws besides
// the port symbols, compartments and keywords it draws by default: an edge label is drawn
// when asked for and not otherwise, a name none has is refused with the names
// there are, and the option alone is refused.
func TestRenderShow(t *testing.T) {
	binary := buildCLI(t)

	plain := runStreams(t, binary, portedModel, "-render", "Demo::link", "-render-form", "dot")
	if plain.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", plain.status, exitHolds, plain.output())
	}
	if strings.Contains(plain.stdout, `label="wire"`) || !strings.Contains(plain.stdout, `<font point-size="8">^out1</font>`) {
		t.Errorf("the default drew an edge label or no port symbol:\n%s", plain.stdout)
	}

	shown := runStreams(t, binary, portedModel, "-render", "Demo::link", "-render-form", "dot", "-render-show", "edge-labels,typings")
	if shown.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", shown.status, exitHolds, shown.output())
	}
	for _, want := range []string{`label="wire"`, `<font point-size="8">^out1</font>`, "Sender"} {
		if !strings.Contains(shown.stdout, want) {
			t.Errorf("-render-show edge-labels,typings is missing %q:\n%s", want, shown.stdout)
		}
	}

	unknown := runStreams(t, binary, portedModel, "-render", "Demo::link", "-render-form", "dot", "-render-show", "edge-labels,boxes")
	if unknown.status != exitUnevaluable || !strings.Contains(unknown.stderr, `-render-show: unknown notation element "boxes"; the elements are parameter-symbols, port-symbols, compartments, edge-labels, keywords, multiplicities, typings, qualifiers, annotations, all`) || unknown.stdout != "" {
		t.Errorf("an unknown element = %d\n%s", unknown.status, unknown.output())
	}

	alone := runStreams(t, binary, portedModel, "-render-show", "all")
	if alone.status != 2 || !strings.Contains(alone.stderr, "-render-show is the optional notation elements a diagram draws") {
		t.Errorf("-render-show alone = %d\n%s", alone.status, alone.output())
	}
}

// A GeneralView filtered on a case metaclass renders as the case diagram, with
// the standard library alone, and takes no verdicts overlay.
func TestRenderGeneralViewCaseRoute(t *testing.T) {
	binary := buildCLI(t)
	src, err := os.ReadFile(filepath.Join("..", "..", "examples", "general-views-demo", "use-cases.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	got := runStreams(t, binary, string(src), "-render", "UseCaseViews::useCaseView", "-render-form", "plantuml")
	if got.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", got.status, exitHolds, got.output())
	}
	for _, want := range []string{"case rendering (view def GeneralView, filter @UseCaseUsage)", "usecase", "<U+00AB>include<U+00BB>"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, got.stdout)
		}
	}
	overlaid := runStreams(t, binary, string(src), "-render", "UseCaseViews::useCaseView", "-render-overlay", "verdicts")
	if overlaid.status == exitHolds || !strings.Contains(overlaid.stderr, "a case rendering draws no verdicts overlay") {
		t.Errorf("verdicts over a case rendering = %d\n%s", overlaid.status, overlaid.output())
	}
}

// -render-overlay verdicts runs the verification cases verifying each drawn
// requirement and labels it by their verdicts; it is refused on a rendering of
// another kind, by name when unknown, and without something to render.
func TestRenderOverlay(t *testing.T) {
	binary := buildCLI(t)
	src, err := os.ReadFile(filepath.Join("..", "..", "examples", "general-views-demo", "vehicle.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	model := string(src)

	plain := runStreams(t, binary, model, "-render", "GeneralViews::requirementView", "-render-form", "text")
	if plain.status != exitHolds || strings.Contains(plain.stdout, "verdict") {
		t.Errorf("the structural rendering = %d\n%s", plain.status, plain.output())
	}
	overlaid := runStreams(t, binary, model, "-render", "GeneralViews::requirementView", "-render-form", "mermaid", "-render-overlay", "verdicts")
	if overlaid.status != exitHolds {
		t.Fatalf("exit status = %d, want %d\n%s", overlaid.status, exitHolds, overlaid.output())
	}
	for _, want := range []string{"verdict pass by VehicleVerification::lightMassTest, fail by VehicleVerification::heavyMassTest", "verdict inconclusive by VehicleVerification::stopTest", "stroke:#D55E00", "stroke:#F0E442"} {
		if !strings.Contains(overlaid.stdout, want) {
			t.Errorf("stdout is missing %q:\n%s", want, overlaid.stdout)
		}
	}

	other := runStreams(t, binary, model, "-render", "GeneralViews::definitionView", "-render-overlay", "verdicts")
	if other.status == exitHolds || !strings.Contains(other.stderr, "a definition rendering draws no verdicts overlay") || other.stdout != "" {
		t.Errorf("verdicts over a definition rendering = %d\n%s", other.status, other.output())
	}
	unknown := runStreams(t, binary, model, "-render", "GeneralViews::requirementView", "-render-overlay", "colours")
	if unknown.status != exitUnevaluable || !strings.Contains(unknown.stderr, `-render-overlay: unknown overlay "colours"; -render-overlay takes verdicts`) {
		t.Errorf("an unknown overlay = %d\n%s", unknown.status, unknown.output())
	}
	alone := runStreams(t, binary, model, "-render-overlay", "verdicts")
	if alone.status != 2 || !strings.Contains(alone.stderr, "-render-overlay is what -render or -render-all draws") {
		t.Errorf("-render-overlay alone = %d\n%s", alone.status, alone.output())
	}
}
