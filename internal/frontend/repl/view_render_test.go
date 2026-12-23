package repl

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// A view stating no rendering renders as a containment tree, of what it exposes.
func TestRenderDefaultsToATree(t *testing.T) {
	out, _, err := viewSession(t).RunMeta("%render Demo::summary text show=typings,qualifiers")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(out, "\n")
	for _, want := range []string{
		"Demo::summary - tree rendering",
		"the view states no rendering",
		"part def Demo::Vehicle",
		"part Demo::v : Vehicle",
		"view Demo::summary::detail",
		"part def Demo::Wheel",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%%render output is missing %q:\n%s", want, text)
		}
	}
}

// The Mermaid form is asked for by name, and is the same rendering.
func TestRenderWritesMermaidWhenAskedFor(t *testing.T) {
	out, _, err := viewSession(t).RunMeta("%render Demo::summary mermaid")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(out, "\n")
	if !strings.HasPrefix(text, "---\nconfig:\n  fontFamily: \"Helvetica, Arial, sans-serif\"\n  theme: base\n") ||
		!strings.Contains(text, "%% Demo::summary") || !strings.Contains(text, "flowchart TD") {
		t.Errorf("%%render mermaid = %q, want a Mermaid flowchart", text)
	}
}

func TestRenderLinksUseLoadedSourcePositions(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, filepath.Join(dir, "linked.sysml"), `package Linked {
    part def Cog;
    view overview { expose Linked::Cog; }
}
`)
	s := NewSession()
	if _, err := s.LoadFilesSummary([]string{path}); err != nil {
		t.Fatal(err)
	}
	template := "https://example.test/src/{file}#L{line}:{col}"
	got := run(t, s, "%render Linked::overview mermaid link="+template)
	want := `click n0 href "https://example.test/src/` + filepath.ToSlash(path) + `#L2:`
	if !strings.Contains(got, want) {
		t.Errorf("REPL rendering lacks source link %q:\n%s", want, got)
	}
	wants(t, run(t, s, "%render Linked::overview mermaid link=https://example.test/{unknown}"),
		"unknown link template placeholder {unknown}")
	wants(t, run(t, s, "%render Linked::overview mermaid link=https://example.test/{file} link=https://example.test/{line}"),
		renderUsage)
}

// The DOT form is asked for by name, is the same rendering as a digraph, and is
// offered by the usage and help text.
func TestRenderWritesDotWhenAskedFor(t *testing.T) {
	s := viewSession(t)
	out, _, err := s.RunMeta("%render Demo::summary dot show=keywords,qualifiers")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(out, "\n")
	for _, want := range []string{
		"// view: Demo::summary\n// kind: tree\n",
		"// layout: dot\n",
		`digraph "Demo::summary" {`,
		`<td align="center" border="2" sides="L" color="#0072B2" bgcolor="#D1E6F1"><font point-size="10"><i>«part def»</i></font><br/><b>Vehicle</b></td>`,
		`label=<<font point-size="10"><i>«view»</i></font><br/><b>summary::detail</b>>`,
		`"n2" -> "n3" [arrowhead=none];`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%%render dot is missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "flowchart") || strings.Contains(text, `fillcolor="#`) {
		t.Errorf("%%render dot wrote Mermaid or a palette:\n%s", text)
	}
	wants(t, run(t, s, "%render"), renderUsage)
	wants(t, run(t, s, "%render Demo::summary png"), `unknown form "png"`, renderUsage)
	wants(t, run(t, s, "%render Demo::summary svg"), "a tree rendering is not written as svg", "text, mermaid, dot, plantuml, d2 or drawio")
	wants(t, run(t, s, "%help"), "%render <name> [form [palette] [style] [ports] [lines] [verdicts]", "[compartments=<folding>] [roles=<drawing>] [show=<elements>]", "[depth=<levels>] [link=<template>]]", "Graphviz DOT", "PlantUML")
}

func TestDiagramHelpListsStylesAndPalettes(t *testing.T) {
	help := strings.Join(strings.Fields(run(t, viewSession(t), "%help")), " ")
	_, commands, _ := strings.Cut(help, "%render <name>")
	render, commands, _ := strings.Cut(commands, "%viz [--view")
	viz, _, _ := strings.Cut(commands, "%instantiate")
	for _, entry := range []string{render, viz} {
		wants(t, entry, "Drawing styles: blueprint (DOT default), editorial (DOT), pilot (Mermaid default and legacy DOT), or cameo (DOT and Mermaid).",
			"Palettes: okabe-ito, carbon, tableau,", "none disables palette colour.")
	}
}

// The PlantUML form is asked for by name, is the same rendering in PlantUML
// grammar, takes a palette as the dot form does, and completes with it.
func TestRenderWritesPlantUMLWhenAskedFor(t *testing.T) {
	s := viewSession(t)
	out, _, err := s.RunMeta("%render Demo::summary plantuml show=keywords")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(out, "\n")
	for _, want := range []string{
		"@startuml\n' Demo::summary — tree rendering",
		"<style>\n",
		"hide circle\n",
		`class "<size:10>//«part def»//</size>\n**Vehicle**" as n0 <<part def>>`,
		"n2 -- n3\n",
		"@enduml",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%%render plantuml is missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "flowchart") || strings.Contains(text, "digraph") || strings.Contains(text, ">> #") {
		t.Errorf("%%render plantuml wrote another form or a palette:\n%s", text)
	}
	out, _, err = s.RunMeta("%render Demo::summary plantuml okabe-ito")
	if err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(out, "\n"); !strings.Contains(text, ` as n0 <<part def>> #E69F00`) {
		t.Errorf("%%render plantuml okabe-ito did not fill the definition:\n%s", text)
	}
	wants(t, run(t, s, "%render Demo::summary plantuml rainbow"), `unknown palette "rainbow"`, "usage: %render")
	if got := s.Complete("%render Demo::summary plantuml ", len("%render Demo::summary plantuml ")); !slices.Contains(got.Candidates, "okabe-ito") {
		t.Errorf("completing the palette after plantuml offered %v", got.Candidates)
	}
	if got := s.Complete("%render Demo::summary d", len("%render Demo::summary d")); !slices.Equal(got.Candidates, []string{"d2", "dot", "drawio"}) {
		t.Errorf("completing d offered %v, want d2, dot and drawio", got.Candidates)
	}
	if got := s.Complete("%render Demo::summary pl", len("%render Demo::summary pl")); !slices.Equal(got.Candidates, []string{"plantuml"}) {
		t.Errorf("completing the form offered %v", got.Candidates)
	}
}

// The DOT form takes a palette as a third argument and fills the nodes from it;
// an unknown palette names the known ones, and no other form takes one.
func TestRenderDotTakesAPalette(t *testing.T) {
	s := viewSession(t)
	out, _, err := s.RunMeta("%render Demo::summary dot pilot okabe-ito show=keywords")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(out, "\n")
	for _, want := range []string{
		`digraph "Demo::summary" {`,
		`"n0" [fillcolor="#E69F00", color="#E69F00", penwidth=1, label=<<font point-size="10"><i>«part def»</i></font><br/><b>Vehicle</b>>];`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%%render dot okabe-ito is missing %q:\n%s", want, text)
		}
	}
	wants(t, run(t, s, "%render Demo::summary dot rainbow"),
		`unknown palette "rainbow"; the palettes are okabe-ito, carbon, tableau, tol-bright, tol-muted, tol-light, brewer-set2, brewer-dark2, viridis, cividis, none`,
		renderUsage)
	wants(t, run(t, s, "%render Demo::summary mermaid okabe-ito"), "classDef palette0 fill:#")
	wants(t, run(t, s, "%render Demo::summary text okabe-ito"), "a palette fills the mermaid, dot, plantuml, d2 and drawio forms only, not text")
	wants(t, run(t, s, "%render Demo::summary dot okabe-ito cameo extra"), renderUsage)
	if got := s.Complete("%render Demo::summary dot ", len("%render Demo::summary dot ")); !slices.Contains(got.Candidates, "okabe-ito") || !slices.Contains(got.Candidates, "viridis") || !slices.Contains(got.Candidates, "none") {
		t.Errorf("completing the palette offered %v", got.Candidates)
	}
	if got := s.Complete("%render Demo::summary dot tol-", len("%render Demo::summary dot tol-")); !slices.Equal(got.Candidates, []string{"tol-bright", "tol-light", "tol-muted"}) {
		t.Errorf("completing tol- offered %v", got.Candidates)
	}
	if got := s.Complete("%render Demo::summary mermaid ", len("%render Demo::summary mermaid ")); !slices.Contains(got.Candidates, "okabe-ito") {
		t.Errorf("completing after the mermaid form offered no palette: %v", got.Candidates)
	}
	if got := s.Complete("%render Demo::summary text ", len("%render Demo::summary text ")); slices.Contains(got.Candidates, "okabe-ito") {
		t.Errorf("completing after the text form offered a palette: %v", got.Candidates)
	}
}

// A view exposing nothing renders an empty artifact and says so.
func TestRenderOfAViewExposingNothingSaysSo(t *testing.T) {
	out, _, err := viewSession(t).RunMeta("%render Demo::empty")
	if err != nil {
		t.Fatalf("a view exposing nothing failed the command: %v", err)
	}
	if text := strings.Join(out, "\n"); !strings.Contains(text, "the rendering is empty") {
		t.Errorf("out = %v, want it to say the rendering is empty", out)
	}
}

// A name that is no view is the typed error %view returns, and a line at the
// prompt rather than a failed command.
func TestRenderOfANonViewIsTyped(t *testing.T) {
	s := viewSession(t)
	if _, err := s.ViewRendering("Demo::Vehicle"); !errors.Is(err, semantics.ErrNotAView) {
		t.Errorf("err = %v, want semantics.ErrNotAView", err)
	}
	out, _, err := s.RunMeta("%render Demo::Vehicle")
	if err != nil {
		t.Fatalf("a non-view should not fail the command: %v", err)
	}
	if text := strings.Join(out, "\n"); !strings.HasPrefix(text, "error: ") {
		t.Errorf("out = %v, want an error line", out)
	}
}

// A rendering kind this build does not produce names the kind and the view,
// rather than rendering something else.
func TestRenderOfAnUnsupportedKindNamesIt(t *testing.T) {
	s := viewSession(t)
	res := s.Submit(`package Shaped {
    private import StandardViewDefinitions::*;
    view shapes : GeometryView {
        expose Demo::Vehicle;
    }
}`)
	for _, d := range res.Diagnostics {
		if d.Severity == diag.SeverityError {
			t.Fatalf("the view did not load: %v", res.Diagnostics)
		}
	}
	_, err := s.ViewRendering("Shaped::shapes")
	if !errors.Is(err, view.ErrUnsupportedKind) {
		t.Fatalf("err = %v, want view.ErrUnsupportedKind", err)
	}
	for _, want := range []string{"Shaped::shapes", "geometry"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %q, want it to name %q", err, want)
		}
	}
}

// A view stating the tabular rendering renders rows: aligned columns as text, a
// Markdown table as the machine-readable form, and a typed error for Mermaid.
func TestRenderOfATabularView(t *testing.T) {
	s := viewSession(t)
	res := s.Submit(`package Tabular {
    private import Views::*;
    view parts {
        expose Demo::Vehicle;
        render asElementTable;
    }
}`)
	for _, d := range res.Diagnostics {
		if d.Severity == diag.SeverityError {
			t.Fatalf("the view did not load: %v", res.Diagnostics)
		}
	}
	text := run(t, s, "%render Tabular::parts")
	for _, want := range []string{"Tabular::parts", "table rendering", "Element", "Declared in", "Demo::Vehicle"} {
		if !strings.Contains(text, want) {
			t.Errorf("the table is missing %q:\n%s", want, text)
		}
	}
	if markdown := run(t, s, "%render Tabular::parts markdown"); !strings.Contains(markdown, "| Element | Kind | Type | Declared in |") {
		t.Errorf("the Markdown form is no table:\n%s", markdown)
	}
	if out := run(t, s, "%render Tabular::parts mermaid"); !strings.Contains(out, "error: ") {
		t.Errorf("Mermaid of a table = %v, want an error line naming the form", out)
	}
}

func TestRenderGridViewRelationshipMatrixAndPseudoView(t *testing.T) {
	s := NewSession()
	res := s.Submit(`package Matrix {
    private import StandardViewDefinitions::*;
    requirement def Requirement;
    requirement r : Requirement;
    part def Vehicle;
    part vehicle : Vehicle {
        satisfy r;
    }
    view def RelationshipMatrix :> GridView {
        filter @SysML::SatisfyRequirementUsage;
    }
    view relationshipMatrix : RelationshipMatrix {
        expose vehicle::**;
    }
}`)
	for _, d := range res.Diagnostics {
		if d.Severity == diag.SeverityError {
			t.Fatalf("model did not load: %v", res.Diagnostics)
		}
	}
	for _, name := range []string{"Matrix::relationshipMatrix", "#matrix:Matrix::vehicle"} {
		out, _, err := s.RunMeta("%render " + name + " markdown")
		if err != nil {
			t.Fatalf("%%render %s: %v", name, err)
		}
		text := strings.Join(out, "\n")
		for _, want := range []string{"matrix rendering", "| Source / Target | Matrix::r |", "| Matrix::vehicle | satisfy |"} {
			if !strings.Contains(text, want) {
				t.Errorf("%%render %s is missing %q:\n%s", name, want, text)
			}
		}
	}
	for _, form := range []string{"mermaid", "dot", "plantuml", "d2"} {
		out := run(t, s, "%render Matrix::relationshipMatrix "+form)
		if !strings.Contains(out, "matrix rendering is not written as "+form) {
			t.Errorf("matrix as %s = %s", form, out)
		}
	}
}

// A delimited form carries no notice, so %render lists a table's after its records.
func TestRenderOfADelimitedTableListsItsNotices(t *testing.T) {
	rendering := &view.Rendering{
		Kind:    view.KindTable,
		View:    "Demo::odd",
		Columns: []string{"Element", "Kind"},
		Rows:    [][]string{{"Demo::odd", "view"}},
		Notices: []string{"nested view Demo::odd is nested in itself; listed once"},
	}
	for form, sep := range map[view.Form]string{view.FormCSV: ",", view.FormTSV: "\t"} {
		lines, err := artifactLines(t.Context(), rendering, form, view.Options{})
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"Element" + sep + "Kind", "Demo::odd" + sep + "view", "", "not represented:",
			"  - nested view Demo::odd is nested in itself; listed once"}
		if !slices.Equal(lines, want) {
			t.Errorf("%s = %q, want %q", form, lines, want)
		}
	}
	rendering.Notices = nil
	if lines, err := artifactLines(t.Context(), rendering, view.FormCSV, view.Options{}); err != nil || len(lines) != 2 {
		t.Errorf("csv without a notice = %q, %v, want the two records alone", lines, err)
	}
}

func TestRenderOfAnUnknownNameReports(t *testing.T) {
	out, _, err := viewSession(t).RunMeta("%render Demo::Nope")
	if err != nil {
		t.Fatalf("an unknown name should not fail the command: %v", err)
	}
	if text := strings.Join(out, "\n"); !strings.HasPrefix(text, "error: ") {
		t.Errorf("out = %v, want an error line", out)
	}
}

func TestPseudoViewsRenderThroughTheSession(t *testing.T) {
	s := NewSession()
	res := s.Submit(`package Direct {
    private import OpenSysMLRenderings::*;
    port def Port;
    part def Person;
    part def Network {
        port left : Port;
        port right : Port;
        connection link connect left to right;
    }
    state def Machine {
        entry; then idle;
        state idle;
    }
    action def Flow {
        first start;
        action finish;
        succession first start then finish;
    }
    use case def Mission {
        subject network : Network;
        actor operator : Person;
    }
    view missionView {
        expose Direct::Mission;
        render asCaseDiagram;
    }
}`)
	for _, d := range res.Diagnostics {
		if d.Severity == diag.SeverityError {
			t.Fatalf("model did not load: %v", res.Diagnostics)
		}
	}
	cases := []struct {
		spec string
		kind view.Kind
		form view.Form
		want string
	}{
		{"#tree", view.KindTree, view.FormText, "part def Network"},
		{"#state:Direct::Machine", view.KindState, view.FormMermaid, "stateDiagram-v2"},
		{"#action:Flow", view.KindAction, view.FormMermaid, "flowchart TD"},
		{"#interconnection:Direct::Network", view.KindInterconnection, view.FormMermaid, "flowchart LR"},
		{"#case", view.KindCase, view.FormMermaid, "flowchart LR"},
		{"#case:Direct::Mission", view.KindCase, view.FormMermaid, "flowchart LR"},
		{"#mixed", view.KindMixed, view.FormMermaid, "flowchart TD"},
		{"#mixed:Direct::Machine", view.KindMixed, view.FormMermaid, "flowchart TD"},
		{"#table:Direct::Network", view.KindTable, view.FormMarkdown, "| Element | Kind | Type | Declared in |"},
	}
	for _, tc := range cases {
		t.Run(tc.spec, func(t *testing.T) {
			rendering, err := s.ViewRendering(tc.spec)
			if err != nil {
				t.Fatalf("ViewRendering(%q): %v", tc.spec, err)
			}
			if rendering.Kind != tc.kind || rendering.View != "" {
				t.Errorf("rendering = kind %q, view %q", rendering.Kind, rendering.View)
			}
			artifact, err := rendering.Write(tc.form)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(artifact, tc.want) {
				t.Errorf("%s is missing %q:\n%s", tc.spec, tc.want, artifact)
			}
			if strings.Contains(strings.SplitN(artifact, "\n", 2)[0], " — ") ||
				strings.HasPrefix(artifact, " - ") {
				t.Errorf("%s has an unnamed-view header:\n%s", tc.spec, artifact)
			}
		})
	}
	if text := run(t, s, "%render #tree"); !strings.HasPrefix(text, "tree rendering") {
		t.Errorf("%%render did not accept #tree:\n%s", text)
	}
	if text := run(t, s, "%render #case"); !strings.HasPrefix(text, "case rendering") {
		t.Errorf("%%render did not accept #case:\n%s", text)
	}
	if text := run(t, s, "%render #mixed:Direct::Machine"); !strings.HasPrefix(text, "mixed rendering") {
		t.Errorf("%%render did not accept a targeted #mixed pseudo-view:\n%s", text)
	}
	for _, spec := range []struct{ view, kind string }{
		{"#case", "case"},
		{"#mixed:Direct::Machine", "mixed"},
	} {
		got := run(t, s, "%render "+spec.view+" d2")
		if !strings.Contains(got, spec.kind+" rendering is not written as d2; ask for text, mermaid, dot, plantuml or drawio") {
			t.Errorf("%%render %s d2 = %q, want the form refused", spec.view, got)
		}
	}
	declared, err := s.ViewRendering("Direct::missionView")
	if err != nil || declared.Kind != view.KindCase {
		t.Errorf("declared case rendering = %+v, %v", declared, err)
	}
}

func TestPseudoViewErrorsUseTheSessionLookupAndListAlternatives(t *testing.T) {
	s := viewSession(t)
	_, err := s.ViewRendering("#not-a-rendering")
	if err == nil {
		t.Fatal("an unsupported pseudo-view succeeded")
	}
	for _, spec := range view.PseudoViewSpecs() {
		if !strings.Contains(err.Error(), spec) {
			t.Errorf("error %q does not list %q", err, spec)
		}
	}

	_, _, lookupErr := s.lookupSymbol("Demo::Missing")
	_, err = s.ViewRendering("#state:Demo::Missing")
	if err == nil || lookupErr == nil || err.Error() != lookupErr.Error() {
		t.Errorf("pseudo-view error = %v, lookup error = %v", err, lookupErr)
	}
}

func TestTargetlessPseudoViewSpansLoadedDocuments(t *testing.T) {
	s := NewSession()
	res := s.SubmitFiles([]SourceFile{
		{Name: "second.kerml", Text: `package Second {
    class TwoA;
    class TwoB;
}`},
		{Name: "first.sysml", Text: `package First {
    part def OneA;
    part def OneB;
}`},
	})
	for _, d := range res.Diagnostics {
		if d.Severity == diag.SeverityError {
			t.Fatalf("model did not load: %v", res.Diagnostics)
		}
	}
	rendering, err := s.ViewRendering("#tree")
	if err != nil {
		t.Fatal(err)
	}
	text, err := rendering.WriteWith(view.FormText, view.Options{Show: view.Shown{view.ElementQualifiers: true}})
	if err != nil {
		t.Fatal(err)
	}
	at := -1
	for _, want := range []string{"Second::TwoA", "Second::TwoB", "First::OneA", "First::OneB"} {
		next := strings.Index(text, want)
		if next < 0 {
			t.Fatalf("rendering does not span both documents; missing %s:\n%s", want, text)
		}
		if next <= at {
			t.Errorf("document order was not preserved at %s:\n%s", want, text)
		}
		at = next
	}
}

func TestViewsListsSessionViewsInDeclarationOrder(t *testing.T) {
	s := NewSession()
	res := s.SubmitFiles([]SourceFile{
		{Name: "first.sysml", Text: "package First { view k; }"},
		{Name: "second.sysml", Text: `package ViewsA {
    view z;
    view a;
}`},
	})
	for _, d := range res.Diagnostics {
		if d.Severity == diag.SeverityError {
			t.Fatalf("model did not load: %v", res.Diagnostics)
		}
	}
	views, err := s.Views()
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 3 || views[0].Name != "First::k" ||
		views[1].Name != "ViewsA::z" || views[2].Name != "ViewsA::a" {
		t.Errorf("views = %+v, want declaration order", views)
	}
}

func TestRenderMisuseShowsUsage(t *testing.T) {
	s := viewSession(t)
	for _, line := range []string{"%render", "%render Demo::summary png"} {
		out, _, err := s.RunMeta(line)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != 1 || !strings.Contains(out[0], "%render <name>") {
			t.Errorf("%q = %v, want guidance naming the usage", line, out)
		}
	}
}

func TestRenderIsInHelpAndCompletion(t *testing.T) {
	if !strings.Contains(strings.Join(helpText(), "\n"), "%render") {
		t.Error("the render command is dispatched but not in help")
	}
	if !slices.Contains(metaCommands(), "%render") {
		t.Error("the render command is not in the command table")
	}
	s := viewSession(t)
	if got := s.Complete("%ren", len("%ren")); !slices.Contains(got.Candidates, "%render") {
		t.Errorf("completing %%ren offered %v, want %%render", got.Candidates)
	}
	// The view name completes as any name does, and the form after it does not.
	if got := s.Complete("%render Demo::sum", len("%render Demo::sum")); !slices.Contains(got.Candidates, "Demo::summary") {
		t.Errorf("completing a view name offered %v", got.Candidates)
	}
	for _, form := range []string{"text", "mermaid", "markdown", "csv", "tsv"} {
		if got := s.Complete("%render Demo::summary ", len("%render Demo::summary ")); !slices.Contains(got.Candidates, form) {
			t.Errorf("completing the form offered %v, want %s", got.Candidates, form)
		}
	}
	// A form has been typed already, and a third argument is no command, so no
	// further form is offered.
	for _, head := range []string{"%render Demo::summary text ", "%render Demo::summary text mer"} {
		for _, form := range renderForms() {
			if got := s.Complete(head, len(head)); slices.Contains(got.Candidates, form) {
				t.Errorf("completing past the form offered %s: %v", form, got.Candidates)
			}
		}
	}
}

// A view whose name is unrestricted is rendered, named and completed with its
// quotes: the name holding a space stays one argument, and the form is offered
// only once that name is closed.
func TestRenderOfAViewWithAnUnrestrictedName(t *testing.T) {
	s := viewSession(t)
	res := s.Submit(`package Quoted {
    view 'My Summary' {
        expose Demo::Vehicle;
    }
    view 'frame' {
        expose Demo::Wheel;
    }
}`)
	for _, d := range res.Diagnostics {
		if d.Severity == diag.SeverityError {
			t.Fatalf("the views did not load: %v", res.Diagnostics)
		}
	}
	if text := run(t, s, "%render Quoted::'My Summary'"); !strings.Contains(text, "Quoted::'My Summary' - tree rendering") {
		t.Errorf("a quoted view name is not rendered under its written name:\n%s", text)
	}
	// A name spelling a keyword is written with its quotes, so it can be typed back.
	if text := run(t, s, "%render Quoted::'frame'"); !strings.Contains(text, "Quoted::'frame' - tree rendering") {
		t.Errorf("a keyword view name is not written with its quotes:\n%s", text)
	}
	// A quoted name still being typed is not yet the form position, so the
	// space inside it offers no form.
	head := "%render Quoted::'My Sum"
	for _, form := range renderForms() {
		if got := s.Complete(head, len(head)); slices.Contains(got.Candidates, form) {
			t.Errorf("completing inside an unfinished quoted name offered the form %s: %v", form, got.Candidates)
		}
	}
	// A closed quoted name holding a space is one argument, so the form follows it.
	head = "%render Quoted::'My Summary' "
	if got := s.Complete(head, len(head)); !slices.Contains(got.Candidates, "mermaid") {
		t.Errorf("completing the form after a quoted name offered %v", got.Candidates)
	}
	// The notation's own escape closes no name, so a name holding a quote is
	// finished and the form follows it too.
	head = `%render Quoted::'it\'s' `
	if got := s.Complete(head, len(head)); !slices.Contains(got.Candidates, "mermaid") {
		t.Errorf("completing the form after an escaped quote offered %v", got.Candidates)
	}
}

// %render is read-only with respect to the session: rendering between two steps
// of an action debugging session creates no object, ends no session, and leaves
// the object identities and the submission buffer as they were.
func TestRenderBetweenStepsDisturbsNothing(t *testing.T) {
	s := loadFixture(t, "testdata/action_debug.sysml")
	res := s.Submit(`package DebugViews {
    private import Views::*;
    view tallyView : StandardViewDefinitions::ActionFlowView {
        expose Debug::tally;
    }
}`)
	for _, d := range res.Diagnostics {
		if d.Severity == diag.SeverityError {
			t.Fatalf("the view did not load: %v", res.Diagnostics)
		}
	}
	run(t, s, "%instantiate Debug::tally")
	if started := run(t, s, "%action Debug::tally"); !strings.Contains(started, "Started action executor") {
		t.Fatalf("%%action failed: %s", started)
	}
	wants(t, run(t, s, "%step"), "✓ Step complete")

	before := s.actionExec
	beforeExecutor := before.executor
	beforeRuntime := s.rtCtx
	beforeIdentities := map[string]int64{}
	for name, obj := range s.instances {
		beforeIdentities[name] = obj.ID
	}
	beforeSnippets, beforeVersion := len(s.snippets), s.version

	rendered := run(t, s, "%render DebugViews::tallyView")
	if !strings.Contains(rendered, "action rendering") {
		t.Fatalf("%%render did not render the action: %s", rendered)
	}

	if s.actionExec != before || s.actionExec.executor != beforeExecutor {
		t.Error("%render replaced the action debugging session")
	}
	if s.rtCtx != beforeRuntime {
		t.Error("%render rebuilt the runtime context")
	}
	if len(s.instances) != len(beforeIdentities) {
		t.Errorf("objects after %%render = %v, want the %d there were", s.instances, len(beforeIdentities))
	}
	for name, id := range beforeIdentities {
		if got, ok := s.instances[name]; !ok || got.ID != id {
			t.Errorf("the object %s is now %v, want identity %d", name, got, id)
		}
	}
	if len(s.snippets) != beforeSnippets || s.version != beforeVersion {
		t.Errorf("submissions after %%render = %d at version %d, want %d at %d",
			len(s.snippets), s.version, beforeSnippets, beforeVersion)
	}
	// The session it was rendered in the middle of still runs to completion.
	wants(t, run(t, s, "%continue"), "✓ Action completed", "total = 5")
}

// The DOT and Mermaid forms take a drawing style beside the palette, in either order; the
// Cameo style frames the diagram, an explicit pilot draws the default look, and
// the style completes with the palettes. PlantUML takes no drawing style.
func TestRenderDotTakesAStyle(t *testing.T) {
	s := viewSession(t)
	for _, line := range []string{"%render Demo::summary dot cameo", "%render Demo::summary dot okabe-ito cameo", "%render Demo::summary dot cameo okabe-ito"} {
		wants(t, run(t, s, line), `subgraph "cluster_frame"`, `fontname="Arial"`)
	}
	plain := run(t, s, "%render Demo::summary dot pilot")
	if strings.Contains(plain, `color="#5B5B59";`) || !strings.Contains(plain, `fontname="Helvetica"`) {
		t.Errorf("%%render dot pilot drew another style:\n%s", plain)
	}
	if got := run(t, s, "%render Demo::summary dot"); !strings.Contains(got, `fontname="Liberation Sans"`) {
		t.Errorf("the default is not Blueprint:\n%s", got)
	}
	mermaid := run(t, s, "%render Demo::summary mermaid cameo")
	if !strings.Contains(mermaid, `fontFamily: "Arial, Helvetica, sans-serif"`) || strings.Contains(mermaid, "not represented: style cameo") {
		t.Errorf("%%render mermaid cameo did not draw Cameo:\n%s", mermaid)
	}
	wants(t, run(t, s, "%render Demo::summary dot cameo pilot"), renderUsage)
	wants(t, run(t, s, "%render Demo::summary dot okabe-ito viridis"), renderUsage)
	if got := s.Complete("%render Demo::summary dot okabe-ito ca", len("%render Demo::summary dot okabe-ito ca")); !slices.Equal(got.Candidates, []string{"cameo", "carbon"}) {
		t.Errorf("completing the style after a palette offered %v", got.Candidates)
	}
	if got := s.Complete("%render Demo::summary dot ", len("%render Demo::summary dot ")); !slices.Contains(got.Candidates, "cameo") || !slices.Contains(got.Candidates, "pilot") {
		t.Errorf("completing after the dot form offered %v", got.Candidates)
	}
}

// A word show=<elements> after the form names the optional notation elements
// the rendering draws besides its own, once at most; a name none has is
// refused with the names there are.
func TestRenderTakesTheNotationElementsToShow(t *testing.T) {
	s := viewSession(t)
	for _, line := range []string{"%render Demo::summary dot show=all", "%render Demo::summary dot okabe-ito show=edge-labels,typings full", "%render Demo::summary text show=keywords"} {
		out, _, err := s.RunMeta(line)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if text := strings.Join(out, "\n"); !strings.Contains(text, "Vehicle") || strings.Contains(text, "usage: %render") {
			t.Errorf("%s did not render:\n%s", line, text)
		}
	}
	wants(t, run(t, s, "%render Demo::summary dot show=all show=typings"), renderUsage)
	wants(t, run(t, s, "%render Demo::summary dot show=boxes"), "show= names the optional notation elements to draw", "parameter-symbols", renderUsage)
}

// A word after the form names the port display an interconnection or mixed
// view's parts are drawn with — minimal, the default, or full — one of them at
// most; it completes beside the palettes and styles, and a name none has is refused
// with the two there are.
func TestRenderDotTakesAPortDisplay(t *testing.T) {
	s := viewSession(t)
	for _, line := range []string{"%render Demo::summary dot full", "%render Demo::summary dot okabe-ito cameo full", "%render Demo::summary dot minimal", "%render Demo::summary text full"} {
		out, _, err := s.RunMeta(line)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if text := strings.Join(out, "\n"); !strings.Contains(text, "Vehicle") || strings.Contains(text, "usage: %render") {
			t.Errorf("%s did not render:\n%s", line, text)
		}
	}
	wants(t, run(t, s, "%render Demo::summary dot full minimal"), renderUsage)
	wants(t, run(t, s, "%render Demo::summary dot all"), `unknown palette "all"`, renderUsage)
	if got := s.Complete("%render Demo::summary dot okabe-ito cameo fu", len("%render Demo::summary dot okabe-ito cameo fu")); !slices.Equal(got.Candidates, []string{"full"}) {
		t.Errorf("completing the port display offered %v", got.Candidates)
	}
	if got := s.Complete("%render Demo::summary dot ", len("%render Demo::summary dot ")); !slices.Contains(got.Candidates, "minimal") || !slices.Contains(got.Candidates, "full") {
		t.Errorf("completing after dot offered %v, want the port displays among them", got.Candidates)
	}
}

// generalViewsSession loads the GeneralView example, whose requirement view the
// verification cases decide one way each.
func generalViewsSession(t *testing.T) *Session {
	t.Helper()
	return exampleSession(t, "vehicle.sysml")
}

// exampleSession loads one model of the GeneralView example.
func exampleSession(t *testing.T, file string) *Session {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "general-views-demo", file))
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession()
	for _, d := range s.Submit(string(src)).Diagnostics {
		if d.Severity == diag.SeverityError {
			t.Fatalf("model did not load: %v", d)
		}
	}
	return s
}

// %render draws a GeneralView filtered on a case metaclass as a case rendering.
func TestRenderDrawsAGeneralViewCaseRoute(t *testing.T) {
	s := exampleSession(t, "use-cases.sysml")
	wants(t, run(t, s, "%render UseCaseViews::useCaseView mermaid"),
		"case rendering (view def GeneralView, filter @UseCaseUsage)", "flowchart LR", "«include»")
	wants(t, run(t, s, "%render UseCaseViews::caseDefinitionView text show=qualifiers"), "use case def VehicleUseCases::'Add Fuel'")
	wants(t, run(t, s, "%render UseCaseViews::useCaseView text verdicts"), "a case rendering draws no verdicts overlay")
}

// %render draws a requirement rendering's verdicts only when asked, by running
// the verification cases, and refuses them on a rendering of another kind.
func TestRenderDrawsVerdictsWhenAskedFor(t *testing.T) {
	s := generalViewsSession(t)
	plain := run(t, s, "%render GeneralViews::requirementView text")
	if !strings.Contains(plain, "requirement rendering") || strings.Contains(plain, "verdict") {
		t.Errorf("the structural rendering is not purely structural:\n%s", plain)
	}
	overlaid := run(t, s, "%render GeneralViews::requirementView text verdicts show=typings")
	wants(t, overlaid,
		"vehicleMass : MassRequirement (id R1.1, verdict pass by VehicleVerification::lightMassTest, fail by VehicleVerification::heavyMassTest)",
		"emergencyStop : EmergencyStopRequirement (id R3.1, verdict inconclusive by VehicleVerification::stopTest")
	dot := run(t, s, "%render GeneralViews::requirementView dot okabe-ito cameo verdicts show=typings")
	if !strings.Contains(dot, `color="#D55E00"`) {
		t.Errorf("the failed requirement is not drawn in the fail colour:\n%s", dot)
	}
	wants(t, run(t, s, "%render GeneralViews::definitionView text verdicts"), "a definition rendering draws no verdicts overlay")
	wants(t, run(t, s, "%render GeneralViews::requirementView text verdicts verdicts"), renderUsage)
	if got := s.Complete("%render GeneralViews::requirementView dot verd", len("%render GeneralViews::requirementView dot verd")); !slices.Equal(got.Candidates, []string{"verdicts"}) {
		t.Errorf("completing the overlay offered %v", got.Candidates)
	}
}

// %render takes an edge routing for the dot and plantuml forms — splines, the
// default, ortho or polyline — one of them at most, anywhere among the palette,
// style and port display; it completes beside them, and a form that routes no
// edge itself notes the routing.
func TestRenderTakesALineRouting(t *testing.T) {
	s := viewSession(t)
	for line, want := range map[string]string{
		"%render Demo::summary dot ortho":                                                       "splines=ortho",
		"%render Demo::summary dot okabe-ito polyline cameo":                                    "splines=polyline",
		"%render Demo::summary dot okabe-ito cameo full ortho link=https://example.test/{file}": "splines=ortho",
		"%render Demo::summary plantuml ortho":                                                  "skinparam linetype ortho",
		"%render Demo::summary mermaid polyline":                                                "%% not represented: lines polyline; mermaid routes no edge itself, the dot and plantuml forms do",
	} {
		wants(t, run(t, s, line), want)
	}
	if got := run(t, s, "%render Demo::summary dot splines"); strings.Contains(got, "splines=") {
		t.Errorf("the splines routing is the engine's default, stated nowhere:\n%s", got)
	}
	wants(t, run(t, s, "%render Demo::summary dot ortho polyline"), renderUsage)
	for _, head := range []string{"%render Demo::summary dot cameo ort", "%render Demo::summary dot okabe-ito cameo full ort"} {
		if got := s.Complete(head, len(head)); !slices.Equal(got.Candidates, []string{"ortho"}) {
			t.Errorf("Complete(%q) = %v, want ortho", head, got.Candidates)
		}
	}
	general := generalViewsSession(t)
	wants(t, run(t, general, "%render GeneralViews::requirementView dot okabe-ito cameo full ortho verdicts link=https://example.test/{file}"), "splines=ortho")
	head := "%render GeneralViews::requirementView dot okabe-ito cameo full verdicts link=https://example.test/{file} ort"
	if got := general.Complete(head, len(head)); !slices.Equal(got.Candidates, []string{"ortho"}) {
		t.Errorf("Complete(%q) = %v, want ortho", head, got.Candidates)
	}
}

// The form is optional before the options: an option word first reads as the text form.
func TestRenderReadsAnOptionWithoutAForm(t *testing.T) {
	s := viewSession(t)
	withForm, _, err := s.RunMeta("%render Demo::summary text show=typings")
	if err != nil {
		t.Fatal(err)
	}
	withoutForm, _, err := s.RunMeta("%render Demo::summary show=typings")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(withoutForm, "\n") != strings.Join(withForm, "\n") {
		t.Errorf("show= without a form rendered:\n%s\nwant, as with text:\n%s", strings.Join(withoutForm, "\n"), strings.Join(withForm, "\n"))
	}
	refused, _, err := s.RunMeta("%render Demo::summary show=bogus")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(refused, "\n")
	for _, want := range []string{"show= names the optional notation elements to draw", view.ElementNames()} {
		if !strings.Contains(text, want) {
			t.Errorf("show=bogus answered %q, want it to contain %q", text, want)
		}
	}
	unknown, _, err := s.RunMeta("%render Demo::summary png")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(unknown, "\n"), `unknown form "png"`) {
		t.Errorf("a word that is neither a form nor an option answered %q", unknown)
	}
}

// %render takes compartments=<folding> for a tree: positioned, the default,
// folds only the layout-less members of a positioned tree; most folds every
// owned usage and ports the port usages into compartment rows of their owner.
func TestRenderTakesACompartmentFolding(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, filepath.Join(dir, "folded.sysml"), `package Folded {
    part def Wheel;
    port def Hub { port bearing : Hub; }
    attribute def Speed;
    part def Car { attribute speed : Speed; part fl : Wheel; port hub : Hub; }
    view overview { expose Folded::Car; expose Folded::Wheel; }
}
`)
	s := NewSession()
	if _, err := s.LoadFilesSummary([]string{path}); err != nil {
		t.Fatal(err)
	}
	got := run(t, s, "%render Folded::overview dot compartments=most")
	wants(t, got, "speed : Speed", "fl : Wheel", "hub : Hub<br/>^hub.bearing : Hub", "drawn as compartment rows of their owner")
	if strings.Count(got, "[label=") != 2 {
		t.Errorf("most folds Car's members into its node, leaving Car and Wheel:\n%s", got)
	}
	got = run(t, s, "%render Folded::overview compartments=ports")
	wants(t, got, "  part fl", "  attribute speed", "port hub : Folded::Hub", "port ^hub.bearing : Folded::Hub")
	if got := run(t, s, "%render Folded::overview text"); strings.Contains(got, "hub.bearing") || !strings.Contains(got, "port hub") {
		t.Errorf("without a folding every member is a node:\n%s", got)
	}
	wants(t, run(t, s, "%render Folded::overview dot compartments=rows"), "compartments= names the folding of a tree's owned members into compartment rows, positioned, most, ports")
	wants(t, run(t, s, "%render Folded::overview dot compartments=most compartments=ports"), renderUsage)
}

// %render takes roles=<drawing> for the actors and subjects of cases: shared
// draws those the cases have alike once, separate, the default, each case's own.
func TestRenderTakesARoleDrawing(t *testing.T) {
	dir := t.TempDir()
	path := writeFile(t, filepath.Join(dir, "cases.sysml"), `package Cases {
    part def Machine; part def User;
    use case def Start { subject machine : Machine; actor user : User; }
    use case def Stop { subject machine : Machine; actor user : User; }
}
`)
	s := NewSession()
	if _, err := s.LoadFilesSummary([]string{path}); err != nil {
		t.Fatal(err)
	}
	plain := run(t, s, "%render #case:Cases text")
	if strings.Count(plain, "actor user") != 2 {
		t.Errorf("without a drawing each case draws its own actor:\n%s", plain)
	}
	if got := run(t, s, "%render #case:Cases text roles=separate"); got != plain {
		t.Errorf("roles=separate differs from the default:\n%s", got)
	}
	shared := run(t, s, "%render #case:Cases text roles=shared")
	wants(t, shared, "user -- Start", "user -- Stop", "Start -- machine: «subject»", "Stop -- machine: «subject»")
	if strings.Count(shared, "actor user") != 1 || strings.Count(shared, "subject machine") != 1 {
		t.Errorf("roles=shared draws the shared roles more than once:\n%s", shared)
	}
	wants(t, run(t, s, "%render #case:Cases roles=merged"), "roles= names how the actors and subjects of cases are drawn, separate, shared")
	wants(t, run(t, s, "%render #case:Cases roles=shared roles=separate"), renderUsage)
}
