package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRenderUnplaced checks -render-unplaced on every path that draws a DOT
// figure: a positioned drawing leaves the nodes no Layout places undrawn by
// default and sets them in a strip below it under `strip`, the same on
// -render, -render-all, -render-document and -render-documents; an unknown
// placement and a placement with nothing to render are refused.
func TestRenderUnplaced(t *testing.T) {
	binary := buildCLI(t)
	fixture := filepath.Join("..", "..", "internal", "doc", "docrender", "testdata", "placed_report.sysml")
	const (
		omitted = "// not represented: 1 node(s) without a position, left undrawn\n"
		striped = "// not represented: 1 node(s) without a position, drawn in a strip below the drawing\n"
		spare   = "<b>spare : Recorder</b>"
	)
	check := func(t *testing.T, path, got string, strip bool) {
		t.Helper()
		notice := omitted
		if strip {
			notice = striped
		}
		if !strings.Contains(got, notice) {
			t.Errorf("%s: notice %q missing:\n%s", path, notice, got)
		}
		if strings.Contains(got, spare) != strip {
			t.Errorf("%s: spare drawn = %v, want %v:\n%s", path, !strip, strip, got)
		}
		if strings.Contains(got, "neato -n\n") && strings.Contains(got, `pos="82,-42.5!"`) != strip {
			t.Errorf("%s: the strip pins spare below the canvas only when asked:\n%s", path, got)
		}
	}
	readFile := func(t *testing.T, path string) string {
		t.Helper()
		content, err := os.ReadFile(path) // #nosec G304 -- the test chose this path.
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}

	for _, strip := range []bool{false, true} {
		var placement []string
		if strip {
			placement = []string{"-render-unplaced", "strip"}
		}
		one := runFiles(t, binary, []string{fixture}, append([]string{"-render", "Placed::placedView", "-render-form", "dot", "-render-show", "keywords,typings"}, placement...)...)
		if one.status != exitHolds {
			t.Fatalf("-render exit status = %d, want %d\n%s", one.status, exitHolds, one.output())
		}
		check(t, "-render", one.stdout, strip)

		dir := filepath.Join(t.TempDir(), "rendered")
		all := runFiles(t, binary, []string{fixture}, append([]string{"-render-all", dir, "-render-form", "dot", "-render-show", "keywords,typings"}, placement...)...)
		if all.status != exitHolds {
			t.Fatalf("-render-all exit status = %d, want %d\n%s", all.status, exitHolds, all.output())
		}
		check(t, "-render-all", readFile(t, filepath.Join(dir, "Placed.placedView.dot")), strip)

		doc := runFiles(t, binary, []string{fixture}, append([]string{"-render-document", "Placed::PlacedReport", "-diagram-form", "dot", "-render-show", "keywords,typings"}, placement...)...)
		if doc.status != exitHolds {
			t.Fatalf("-render-document exit status = %d, want %d\n%s", doc.status, exitHolds, doc.output())
		}
		check(t, "-render-document", doc.stdout, strip)

		site := filepath.Join(t.TempDir(), "docs")
		docs := runFiles(t, binary, []string{fixture}, append([]string{"-render-documents", site, "-diagram-form", "dot", "-render-show", "keywords,typings"}, placement...)...)
		if docs.status != exitHolds {
			t.Fatalf("-render-documents exit status = %d, want %d\n%s", docs.status, exitHolds, docs.output())
		}
		pages, err := filepath.Glob(filepath.Join(site, "*.md"))
		if err != nil || len(pages) != 1 {
			t.Fatalf("-render-documents wrote %v, want one page: %v", pages, err)
		}
		check(t, "-render-documents", readFile(t, pages[0]), strip)
	}

	mermaid := runFiles(t, binary, []string{fixture}, "-render", "Placed::placedView", "-render-form", "mermaid", "-render-unplaced", "strip")
	if mermaid.status != exitHolds || strings.Contains(mermaid.stdout, "pos=") {
		t.Errorf("Mermaid under -render-unplaced = %d\n%s", mermaid.status, mermaid.output())
	}

	unknown := runFiles(t, binary, []string{fixture}, "-render", "Placed::placedView", "-render-form", "dot", "-render-unplaced", "below")
	if unknown.status != exitUnevaluable || !strings.Contains(unknown.stderr, `-render-unplaced: unknown placement "below" of unplaced nodes; the placements are omit, strip`) {
		t.Errorf("an unknown placement = %d\n%s", unknown.status, unknown.output())
	}
	if unknown.stdout != "" {
		t.Errorf("an unknown placement wrote an artifact:\n%s", unknown.stdout)
	}

	alone := runFiles(t, binary, []string{fixture}, "-render-unplaced", "strip")
	if alone.status != 2 || !strings.Contains(alone.stderr, "-render-unplaced places the unplaced nodes of a positioned DOT drawing") {
		t.Errorf("a placement without a view = %d\n%s", alone.status, alone.output())
	}
}

// TestRenderUnplacedNoticeOnStderr checks that -render and -render-all say on stderr, in every
// graph form, which nodes a positioned drawing left undrawn and the flag that draws them.
func TestRenderUnplacedNoticeOnStderr(t *testing.T) {
	binary := buildCLI(t)
	fixture := filepath.Join("..", "..", "internal", "doc", "docrender", "testdata", "placed_report.sysml")
	const notice = "note: 1 node(s) without a position, left undrawn; -render-unplaced strip draws them\n"
	for _, form := range []string{"dot", "mermaid", "plantuml", "d2", "drawio"} {
		omitted := runFiles(t, binary, []string{fixture}, "-render", "Placed::placedView", "-render-form", form)
		if omitted.status != exitHolds || !strings.Contains(omitted.stderr, notice) {
			t.Errorf("-render -render-form %s = %d, stderr lacks %q:\n%s", form, omitted.status, notice, omitted.stderr)
		}
		if strings.Contains(omitted.stdout, "-render-unplaced") {
			t.Errorf("-render -render-form %s names the flag in the artifact:\n%s", form, omitted.stdout)
		}
		for _, placement := range []string{"omit", "strip"} {
			named := runFiles(t, binary, []string{fixture}, "-render", "Placed::placedView", "-render-form", form, "-render-unplaced", placement)
			if named.status != exitHolds || strings.Contains(named.stderr, notice) != (placement == "omit") {
				t.Errorf("-render -render-form %s -render-unplaced %s = %d, stderr:\n%s", form, placement, named.status, named.stderr)
			}
		}
	}
	text := runFiles(t, binary, []string{fixture}, "-render", "Placed::placedView", "-render-form", "text")
	if text.status != exitHolds || strings.Contains(text.stderr, "left undrawn") {
		t.Errorf("the text form draws every node, yet -render = %d, stderr:\n%s", text.status, text.stderr)
	}

	all := runFiles(t, binary, []string{fixture}, "-render-all", filepath.Join(t.TempDir(), "rendered"), "-render-form", "dot")
	if all.status != exitHolds || !strings.Contains(all.stderr, "Placed::placedView: "+notice) {
		t.Errorf("-render-all = %d, stderr lacks the view's notice:\n%s", all.status, all.stderr)
	}
	stripped := runFiles(t, binary, []string{fixture}, "-render-all", filepath.Join(t.TempDir(), "rendered"), "-render-form", "dot", "-render-unplaced", "strip")
	if stripped.status != exitHolds || strings.Contains(stripped.stderr, "left undrawn") {
		t.Errorf("-render-all -render-unplaced strip = %d, stderr:\n%s", stripped.status, stripped.stderr)
	}

	rows := filepath.Join("..", "..", "internal", "ir", "view", "testdata", "tree-compartments.sysml")
	const under = "note: 10 node(s) without a position, drawn as compartment rows of the node above them, and 1 node(s) under them left undrawn; -render-unplaced strip draws them\n"
	for _, form := range []string{"dot", "mermaid", "plantuml", "d2", "drawio"} {
		folded := runFiles(t, binary, []string{rows}, "-render", "AmplifierViews::positioned", "-render-form", form)
		if folded.status != exitHolds || !strings.Contains(folded.stderr, under) {
			t.Errorf("-render -render-form %s of a row hiding a node = %d, stderr lacks %q:\n%s", form, folded.status, under, folded.stderr)
		}
		strip := runFiles(t, binary, []string{rows}, "-render", "AmplifierViews::positioned", "-render-form", form, "-render-unplaced", "strip")
		if strip.status != exitHolds || strings.Contains(strip.stderr, "-render-unplaced strip draws them") {
			t.Errorf("-render -render-form %s -render-unplaced strip = %d, stderr:\n%s", form, strip.status, strip.stderr)
		}
		most := runFiles(t, binary, []string{rows}, "-render", "AmplifierViews::positioned", "-render-form", form, "-render-compartments", "most")
		if most.status != exitHolds || strings.Contains(most.stderr, "compartment rows") {
			t.Errorf("-render -render-form %s -render-compartments most = %d, stderr names the flag for rows it does not undo:\n%s", form, most.status, most.stderr)
		}
	}
}
