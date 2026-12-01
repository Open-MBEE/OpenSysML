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
