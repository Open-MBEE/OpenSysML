package edit

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

const undrawnTanks = "\tpart def Tank { part valve; }\n\tpart def Plant { part tank1 : Tank; part tank2 : Tank; }\n"

// valvesDrawn is where and how each valve node of view is drawn after src is edited to content.
func valvesDrawn(t *testing.T, content, view string) []string {
	t.Helper()
	_, rendering, options := drawioModel(t, content, view)
	_, exported := drawioExport(t, rendering, options)
	var out []string
	for i := range exported.Cells {
		if cell := &exported.Cells[i]; cell.Vertex && strings.HasSuffix(cell.FQN, "::valve") {
			out = append(out, fmt.Sprintf("%g%s%s", cell.Geometry.X, cell.Style["fillColor"], cell.Style["strokeColor"]))
		}
	}
	return out
}

// TestAStatementAboutTheUsagesAViewDrawsAsOneNodeIsEditedWhole pins that the names a view's statement
// gives the usages it draws as one node are edited together, by either name, the node moving with it.
func TestAStatementAboutTheUsagesAViewDrawsAsOneNodeIsEditedWhole(t *testing.T) {
	exposures := map[string]string{
		"one usage exposed":    "expose Plant::tank1::valve;",
		"both usages exposed":  "expose Plant::tank1::valve; expose Plant::tank2::valve;",
		"both, beside a motor": "expose Plant::tank1::valve; expose Plant::tank2::valve; expose motor;",
	}
	for name, expose := range exposures {
		about, kept := "Plant::tank1::valve, Plant::tank2::valve", ""
		if strings.Contains(expose, "motor") {
			about, kept = about+", motor", "metadata Layout about motor { x = 300; y = 200; }"
		}
		src := usageChainHead + undrawnTanks + "\tpart motor;\n\tview v : GeneralView { " + expose + "\n" +
			"\t\tmetadata Layout about " + about + " { x = 300; y = 200; }\n\t}\n}\n"
		if got := valvesDrawn(t, src, "P::v"); len(got) != 1 || got[0] != "300" {
			t.Fatalf("%s: valves drawn at %v, want one at 300", name, got)
		}
		// Either name alone places the one node: the measurement the rule rests on.
		alone := strings.Replace(src, about, "Plant::tank2::valve", 1)
		if got := valvesDrawn(t, alone, "P::v"); len(got) != 1 || got[0] != "300" {
			t.Fatalf("%s: with tank2's name alone valves drawn at %v, want one at 300", name, got)
		}
		for _, target := range []string{"P::Plant::tank1::valve", "P::Plant::tank2::valve", "P::Tank::valve"} {
			m := loadContent(t, "model.sysml", src)
			res, err := Apply(m, []Operation{SetLayout(target, "P::v", &semantics.Layout{X: 340, Y: 200})})
			if err != nil {
				t.Fatalf("%s: set by %s: %v", name, target, err)
			}
			got := string(res.Content)
			if at := valvesDrawn(t, got, "P::v"); len(at) != 1 || at[0] != "340" {
				t.Errorf("%s: set by %s: valves drawn at %v, want one at 340:\n%s", name, target, at, got)
			}
			if !strings.Contains(got, kept) || strings.Count(got, "metadata Layout") != 1+strings.Count(kept, "metadata") {
				t.Errorf("%s: set by %s wrote:\n%s", name, target, got)
			}
			res, err = Apply(m, []Operation{SetLayout(target, "P::v", nil)})
			if err != nil {
				t.Fatalf("%s: cleared by %s: %v", name, target, err)
			}
			if got := string(res.Content); !strings.Contains(got, kept) || strings.Count(got, "metadata Layout") != strings.Count(kept, "metadata") {
				t.Errorf("%s: cleared by %s left a Layout placing the node:\n%s", name, target, got)
			}
		}
	}
}

// TestAStatementAboutTheUsageAViewDrawsAloneIsEditedByThePackageNames pins that a package statement
// naming the member as declared and as one usage's moves the one node a view draws of it, whole.
func TestAStatementAboutTheUsageAViewDrawsAloneIsEditedByThePackageNames(t *testing.T) {
	src := usageChainHead + undrawnTanks +
		"\tmetadata Layout about Tank::valve, Plant::tank2::valve { x = 300; y = 200; }\n" +
		"\tview v : GeneralView { expose Plant::tank2::valve; }\n}\n"
	_, wrote, err := drawioDrag(t, strings.TrimSuffix(strings.TrimPrefix(src, usageChainHead), "}\n"), "P::Tank::valve", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := valvesDrawn(t, wrote, "P::v"); len(got) != 1 || got[0] != "340" ||
		!strings.Contains(wrote, "metadata Layout about Tank::valve, Plant::tank2::valve { x = 340; y = 200; }") {
		t.Errorf("valves drawn at %v after:\n%s", got, wrote)
	}
}

// TestDrawioInlineImportRemovesEveryStyleOutliningTheNode pins that an outline removed from the one
// usage a view draws removes the Style about every usage too: another view's node loses it as well.
func TestDrawioInlineImportRemovesEveryStyleOutliningTheNode(t *testing.T) {
	src := usageChainHead + undrawnTanks +
		"\tmetadata Style about Tank::valve { line = \"#0000FF\"; }\n" +
		"\tmetadata Style about Plant::tank2::valve { line = \"#FF0000\"; }\n" +
		"\tview v : GeneralView { expose Plant::tank2::valve; }\n" +
		"\tview w : GeneralView { expose Plant::tank1::valve; }\n}\n"
	plain := valvesDrawn(t, strings.ReplaceAll(strings.ReplaceAll(src, "line = \"#0000FF\";", ""), "line = \"#FF0000\";", ""), "P::w")
	m, rendering, options := drawioModel(t, src, "P::v")
	document, exported := drawioExport(t, rendering, options)
	n := 0
	for i := range exported.Cells {
		if cell := &exported.Cells[i]; cell.Vertex && strings.Contains(cell.FQN, "valve") {
			document = drawioMutate(t, document, cell.ID, func(c string) string { return styleRekey(c, "strokeColor", "") })
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d valve nodes drawn, want 1", n)
	}
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, document)
	res, err := Apply(m, DrawioOperations(imp, true))
	if err != nil {
		t.Fatal(err)
	}
	got := string(res.Content)
	if strings.Contains(got, "metadata Style") {
		t.Errorf("a Style still outlines the node:\n%s", got)
	}
	for _, view := range []string{"P::v", "P::w"} {
		if drawn := valvesDrawn(t, got, view); len(drawn) != 1 || drawn[0] != plain[0] {
			t.Errorf("%s draws the valve as %v, want the plain %v", view, drawn, plain)
		}
	}
}

// TestClearingTheStyleOfTheOneNodeAViewDrawsLeavesNoneDrawingIt pins that a Style cleared by name
// goes with every other the view states of the node, an empty one drawing it first included.
func TestClearingTheStyleOfTheOneNodeAViewDrawsLeavesNoneDrawingIt(t *testing.T) {
	for _, first := range []string{"{ }", "{ bold = true; }"} {
		src := usageChainHead + undrawnTanks + "\tview v : GeneralView { expose Plant::tank2::valve;\n" +
			"\t\tmetadata Style about Plant::tank1::valve " + first + "\n" +
			"\t\tmetadata Style about Plant::tank2::valve { fill = \"#00FF00\"; }\n\t}\n}\n"
		plain := valvesDrawn(t, strings.ReplaceAll(src, "fill = \"#00FF00\";", ""), "P::v")
		res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetStyle("P::Plant::tank2::valve", "P::v", nil)})
		if err != nil {
			t.Fatalf("%s: %v", first, err)
		}
		got := string(res.Content)
		if drawn := valvesDrawn(t, got, "P::v"); strings.Contains(got, "metadata Style") || len(drawn) != 1 || strings.Contains(drawn[0], "#") || first == "{ }" && drawn[0] != plain[0] {
			t.Errorf("%s: the valve is drawn %v after:\n%s", first, drawn, got)
		}
	}
}

// TestSettingTheOneNodeAViewDrawsRewritesEveryStatementAboutIt pins that a node two statements
// name by two paths is set in both, by either name and in either order, keeping what one alone states.
func TestSettingTheOneNodeAViewDrawsRewritesEveryStatementAboutIt(t *testing.T) {
	for _, order := range [][2]string{{"tank1", "tank2"}, {"tank2", "tank1"}} {
		src := usageChainHead + undrawnTanks + "\tview v : GeneralView { expose Plant::tank1::valve; expose Plant::tank2::valve;\n" +
			"\t\tmetadata Layout about Plant::" + order[0] + "::valve { x = 300; y = 200; }\n" +
			"\t\tmetadata Layout about Plant::" + order[1] + "::valve { x = 500; y = 200; }\n" +
			"\t\tmetadata Style about Plant::" + order[0] + "::valve { fill = \"#00FF00\"; }\n" +
			"\t\tmetadata Style about Plant::" + order[1] + "::valve { fill = \"#0000FF\"; bold = true; }\n\t}\n}\n"
		for _, target := range []string{"P::Plant::tank1::valve", "P::Plant::tank2::valve", "P::Tank::valve"} {
			res, err := Apply(loadContent(t, "model.sysml", src), []Operation{
				SetLayout(target, "P::v", &semantics.Layout{X: 340, Y: 200}),
				SetStyle(target, "P::v", &semantics.Style{Fill: "#FFCC00"}),
			})
			if err != nil {
				t.Fatalf("%v, by %s: %v", order, target, err)
			}
			got := string(res.Content)
			if drawn := valvesDrawn(t, got, "P::v"); len(drawn) != 1 || drawn[0] != "340#FFCC00" ||
				strings.Count(got, "x = 340; y = 200;") != 2 || strings.Count(got, "fill = \"#FFCC00\";") != 2 || strings.Count(got, "bold = true;") != 1 {
				t.Errorf("%v, by %s: the valve is drawn %v after:\n%s", order, target, drawn, got)
			}
		}
	}
}

// TestAnEditNamingNoViewEditsTheStatementWhole pins that a statement outside a view is never split
// by an edit naming no view: by the declared name it is rewritten or removed whole, a clear taking
// the usages' statements and a set leaving them for the declaration's own, and by a usage path
// naming part of it the edit is refused.
func TestAnEditNamingNoViewEditsTheStatementWhole(t *testing.T) {
	views := "\tview v : GeneralView { expose Plant::tank2::valve; }\n\tview w : GeneralView { expose Plant::tank1::valve; }\n}\n"
	const placed = " { x = 300; y = 200; }\n"
	for _, c := range []struct {
		about, target string
		set, clear    string
		kept          bool
	}{
		{"Tank::valve, Plant::tank2::valve", "P::Tank::valve", "metadata Layout about Tank::valve, Plant::tank2::valve { x = 340; y = 200; }", "", false},
		{"Tank::valve, Plant::tank2::valve", "P::Plant::tank2::valve", "metadata Layout about Tank::valve, Plant::tank2::valve { x = 340; y = 200; }", "", false},
		{"Plant::tank1::valve, Plant::tank2::valve", "P::Tank::valve", "@DiagramLayout::Layout { x = 340; y = 200; }", "", false},
		{"Plant::tank1::valve, Plant::tank2::valve", "P::Plant::tank1::valve", "metadata Layout about Plant::tank1::valve, Plant::tank2::valve { x = 340; y = 200; }", "", false},
		{"Plant::tank1::valve, Plant::tank2::valve", "P::Plant::tank2::valve", "metadata Layout about Plant::tank1::valve, Plant::tank2::valve { x = 340; y = 200; }", "", false},
		{"Plant::tank1::valve" + placed + "\tmetadata Layout about Plant::tank2::valve", "P::Tank::valve", "@DiagramLayout::Layout { x = 340; y = 200; }", "", false},
		{"Tank::valve, motor", "P::Tank::valve", "metadata Layout about Tank::valve, motor { x = 340; y = 200; }", "", false},
		{"Plant::tank2::valve, motor", "P::Plant::tank2::valve", "metadata Layout about Plant::tank2::valve { x = 340; y = 200; }", "metadata Layout about motor { x = 300; y = 200; }", true},
		{"Tank::valve { x = 100; y = 200; }\n\tmetadata Layout about Plant::tank2::valve, motor", "P::Plant::tank2::valve", "REFUSED", "REFUSED", false},
	} {
		src := usageChainHead + undrawnTanks + "\tpart motor;\n\tmetadata Layout about " + c.about + placed + views
		for _, set := range []bool{true, false} {
			var layout *semantics.Layout
			want := c.clear
			if set {
				layout, want = &semantics.Layout{X: 340, Y: 200}, c.set
			}
			res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout(c.target, "", layout)})
			if err != nil {
				if want != "REFUSED" || !strings.Contains(err.Error(), "the one about Tank::valve draws it") {
					t.Errorf("about %s, %s set %v: %v", c.about, c.target, set, err)
				}
				continue
			}
			got := string(res.Content)
			was := fmt.Sprint(valvesDrawn(t, src, "P::v"), valvesDrawn(t, src, "P::w"))
			now := fmt.Sprint(valvesDrawn(t, got, "P::v"), valvesDrawn(t, got, "P::w"))
			if want == "REFUSED" || !strings.Contains(got, want) || strings.Contains(got, "x = 300") != (c.kept || set && strings.HasPrefix(want, "@")) || was == now {
				t.Errorf("about %s, %s set %v: the valves are drawn %s, were %s, after:\n%s", c.about, c.target, set, now, was, got)
			}
		}
	}
}

// TestClearingTheOneNodeBesideAPlacedOneLeavesItUndrawn pins that a merged node cleared from a
// statement placing another element keeps that element placed, and so is itself left undrawn:
// the renderer draws no node without a position in a view that places one.
func TestClearingTheOneNodeBesideAPlacedOneLeavesItUndrawn(t *testing.T) {
	head := usageChainHead + undrawnTanks + "\tpart motor;\n\tview v : GeneralView { expose Plant::tank1::valve; expose Plant::tank2::valve; expose motor;\n"
	src := head + "\t\tmetadata Layout about Plant::tank1::valve, Plant::tank2::valve, motor { x = 300; y = 200; }\n\t}\n}\n"
	for _, target := range []string{"P::Plant::tank1::valve", "P::Plant::tank2::valve", "P::Tank::valve"} {
		res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout(target, "P::v", nil)})
		if err != nil {
			t.Fatalf("by %s: %v", target, err)
		}
		got := string(res.Content)
		if drawn := valvesDrawn(t, got, "P::v"); !strings.Contains(got, "metadata Layout about motor { x = 300; y = 200; }") || strings.Contains(got, "::valve {") || len(drawn) != 0 {
			t.Errorf("by %s: the valve is drawn %v after:\n%s", target, drawn, got)
		}
	}
	if drawn := valvesDrawn(t, head+"\t}\n}\n", "P::v"); len(drawn) != 1 {
		t.Errorf("with no Layout stated the valve is drawn %v, want it placed automatically", drawn)
	}
}

// TestAnEditByUsagePathNamingNoViewEditsTheStatementAViewDrawsBy pins the two twins of an edit by
// a usage path naming no view: where some view draws the usage's node by its statement the edit
// is taken and that view changes, and where every view draws it by another it is refused.
func TestAnEditByUsagePathNamingNoViewEditsTheStatementAViewDrawsBy(t *testing.T) {
	stated := "\tmetadata Layout about Plant::tank1::valve { x = 100; y = 200; }\n\tmetadata Layout about Plant::tank2::valve { x = 300; y = 200; }\n"
	for _, c := range []struct{ name, view, drawn string }{
		{"each usage drawn", "expose Plant::**;", "[100 340]"},
		{"one node drawn by the other statement", "expose Plant::tank2::valve;", ""},
	} {
		src := usageChainHead + undrawnTanks + stated + "\tview v : GeneralView { " + c.view + " }\n}\n"
		for _, layout := range []*semantics.Layout{{X: 340, Y: 200}, nil} {
			res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout("P::Plant::tank2::valve", "", layout)})
			switch {
			case c.drawn == "" && (err == nil || !strings.Contains(err.Error(), "the one about Plant::tank1::valve draws it")):
				t.Errorf("%s, set %v: got %v, want the edit refused naming the statement that draws the node", c.name, layout != nil, err)
			case c.drawn == "":
			case err != nil:
				t.Errorf("%s, set %v: %v", c.name, layout != nil, err)
			default:
				was, now := fmt.Sprint(valvesDrawn(t, src, "P::v")), fmt.Sprint(valvesDrawn(t, string(res.Content), "P::v"))
				if was == now || layout != nil && now != c.drawn {
					t.Errorf("%s, set %v: the valves are drawn %s, were %s, after:\n%s", c.name, layout != nil, now, was, res.Content)
				}
			}
		}
	}
}

// TestAnEditByUsagePathOfASharedStatementMovesOnlyTheNodeNamed pins that where the views reading
// a statement about two usages draw a node for each, an edit naming no view by one usage's path
// splits it out: the other usage's node and the statement's other element stay as written.
func TestAnEditByUsagePathOfASharedStatementMovesOnlyTheNodeNamed(t *testing.T) {
	src := usageChainHead + undrawnTanks + "\tpart motor;\n\tmetadata Layout about Plant::tank1::valve, Plant::tank2::valve, motor { x = 300; y = 200; }\n" +
		"\tview v : GeneralView { expose Plant::**; }\n}\n"
	res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout("P::Plant::tank2::valve", "", &semantics.Layout{X: 340, Y: 200})})
	if err != nil {
		t.Fatal(err)
	}
	got := string(res.Content)
	if drawn := fmt.Sprint(valvesDrawn(t, got, "P::v")); drawn != "[300 340]" ||
		!strings.Contains(got, "metadata Layout about Plant::tank1::valve, motor { x = 300; y = 200; }") {
		t.Errorf("the valves are drawn %s, want only tank2's moved, after:\n%s", drawn, got)
	}
}

// TestAnEditByUsagePathOfAStatementViewsReadDifferentlyIsRefused pins that a statement about two
// usages one view draws as one node and another as a node each is not edited by a usage path
// naming no view: neither a rewrite nor a split is right for both, and the file is left as it is.
func TestAnEditByUsagePathOfAStatementViewsReadDifferentlyIsRefused(t *testing.T) {
	src := usageChainHead + undrawnTanks + "\tpart motor;\n\tmetadata Layout about Plant::tank1::valve, Plant::tank2::valve, motor { x = 300; y = 200; }\n" +
		"\tview v : GeneralView { expose Plant::tank2::valve; }\n\tview each : GeneralView { expose Plant::**; }\n}\n"
	for _, layout := range []*semantics.Layout{{X: 340, Y: 200}, nil} {
		res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout("P::Plant::tank2::valve", "", layout)})
		if err == nil {
			t.Fatalf("set %v: the edit is taken:\n%s", layout != nil, res.Content)
		}
		for _, want := range []string{"about Plant::tank1::valve, Plant::tank2::valve, motor", "view P::v", "view P::each", "in a view"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("set %v: the refusal %q does not say %q", layout != nil, err, want)
			}
		}
	}
}

// TestClearingOneUsagesLayoutBesideAnotherLeavesItsNodeUndrawn pins that clearing the Layout of
// one usage a view draws beside another placed one is taken and leaves that node undrawn, the
// rendering saying so: the renderer's rule for a node without a position, not the edit's.
func TestClearingOneUsagesLayoutBesideAnotherLeavesItsNodeUndrawn(t *testing.T) {
	src := usageChainHead + undrawnTanks + "\tview v : GeneralView { expose Plant::**;\n" +
		"\t\tmetadata Layout about Plant::tank1::valve { x = 100; y = 200; }\n\t\tmetadata Layout about Plant::tank2::valve { x = 300; y = 200; }\n\t}\n}\n"
	res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout("P::Plant::tank2::valve", "P::v", nil)})
	if err != nil {
		t.Fatal(err)
	}
	got := string(res.Content)
	_, rendering, options := drawioModel(t, got, "P::v")
	document, _ := drawioExport(t, rendering, options)
	const notice = "without a position, left undrawn"
	if was, now := valvesDrawn(t, src, "P::v"), valvesDrawn(t, got, "P::v"); len(was) != 2 || fmt.Sprint(now) != "[100]" ||
		strings.Contains(got, "tank2::valve {") || !strings.Contains(rendering.Mermaid(), notice) || !strings.Contains(document, "<!-- notice: ") || !strings.Contains(document, notice) {
		t.Errorf("the valves are drawn %v, were %v, after:\n%s\n%s\n%s", now, was, got, rendering.Mermaid(), document)
	}
}

// TestClearingAUsageFromAStatementAboutTheDeclarationTooIsRefused pins that a usage is not
// cleared by its path, naming no view, from a statement about the element as declared as well:
// what is left would draw the usage's node as before. Setting it splits it out and moves it.
func TestClearingAUsageFromAStatementAboutTheDeclarationTooIsRefused(t *testing.T) {
	src := usageChainHead + undrawnTanks + "\tmetadata Layout about Tank::valve, Plant::tank2::valve { x = 300; y = 200; }\n" +
		"\tview v : GeneralView { expose Plant::**; }\n}\n"
	_, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout("P::Plant::tank2::valve", "", nil)})
	if err == nil || !strings.Contains(err.Error(), "about Tank::valve, Plant::tank2::valve is about valve as declared too") {
		t.Errorf("clear: got %v, want it refused naming the statement", err)
	}
	res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout("P::Plant::tank2::valve", "", &semantics.Layout{X: 340, Y: 200})})
	if err != nil {
		t.Fatal(err)
	}
	if drawn := fmt.Sprint(valvesDrawn(t, string(res.Content), "P::v")); drawn != "[300 340]" {
		t.Errorf("set: the valves are drawn %s, want only tank2's moved, after:\n%s", drawn, res.Content)
	}
}
