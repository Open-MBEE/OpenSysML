package edit

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// drawioChange edits, in the export of the rendering, each cell drawn of leaf that pick admits by its
// index, and applies the import of the file.
func drawioChange(t *testing.T, m Model, rendering *view.Rendering, options view.Options, leaf string, inline bool, pick func(int) bool, change func(cell string) string) (*Result, error) {
	t.Helper()
	document, exported := drawioExport(t, rendering, options)
	n := 0
	for i := range exported.Cells {
		if cell := &exported.Cells[i]; cell.FQN == leaf {
			if pick(n) {
				document = drawioMutate(t, document, cell.ID, change)
			}
			n++
		}
	}
	if n == 0 {
		t.Fatalf("the export draws no cell of %s", leaf)
	}
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, document)
	return Apply(m, DrawioOperations(imp, inline))
}

var drawioFill = regexp.MustCompile(`fillColor=[^;"]*;?`)

// TestStyleAboutOneUsageIsNotTheDeclarations recolours a seat its valve declares where a Style names only
// the seat of one tank's valve: that Style is neither the other tank's nor the declaration's to rewrite.
func TestStyleAboutOneUsageIsNotTheDeclarations(t *testing.T) {
	const tank1 = "\tmetadata Style about Plant::tank1::valve::seat { fill = \"#00FF00\"; }\n"
	src := usageChainHead + "\tpart def Tank { part valve { part seat; } }\n" + twoTanks + tank1 + "\tview v : GeneralView { expose Plant::**; }\n}\n"
	m, rendering, options := drawioModel(t, src, "P::v")
	recolour := func(cell string) string {
		if drawioFill.MatchString(cell) {
			return drawioFill.ReplaceAllString(cell, "fillColor=#FFCC00;")
		}
		return strings.Replace(cell, `style="`, `style="fillColor=#FFCC00;`, 1)
	}
	res, err := drawioChange(t, m, rendering, options, "P::Tank::valve::seat", true, func(i int) bool { return i == 1 }, recolour)
	var refusal *Error
	if !errors.As(err, &refusal) || refusal.Failure != FailureReferencedElsewhere {
		t.Fatalf("got %v, want the inline recolouring of tank2's seat refused; result %+v", err, res)
	}
	res, err = Apply(loadContent(t, "model.sysml", src), []Operation{SetStyle("P::Tank::valve::seat", "", &semantics.Style{Fill: "#FFCC00"})})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Content); !strings.Contains(got, tank1) || !strings.Contains(got, "#FFCC00") {
		t.Errorf("the Style about tank1's seat was not left beside one on the seat as declared:\n%s", got)
	}
}

// TestDrawioInlineImportRewritesTheDeclaredAnnotationsAnotherDocumentStates moves and uncolours, inline,
// an inherited valve whose Layout and Style about it as declared another document states.
func TestDrawioInlineImportRewritesTheDeclaredAnnotationsAnotherDocumentStates(t *testing.T) {
	src := "package P {\n\tprivate import StandardViewDefinitions::*;\n\tpart def Tank { part valve; }\n" +
		"\tpart def Plant { part tank : Tank; }\n\tview v : GeneralView { expose Plant::**; }\n}\n"
	const layout, style = "\tmetadata Layout about P::Tank::valve { x = 300; y = 200; }\n", "\tmetadata Style about P::Tank::valve { fill = \"#00FF00\"; }\n"
	other := "package L {\n\tprivate import DiagramLayout::*;\n" + layout + style + "}\n"
	for _, c := range []struct {
		name   string
		change func(cell string) string
		want   string
	}{
		{"move", func(cell string) string { return drawioShift(cell, "x", 40) }, strings.Replace(other, "x = 300", "x = 340", 1)},
		{"uncolour", func(cell string) string { return drawioFill.ReplaceAllString(cell, "") }, strings.Replace(other, style, "", 1)},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, rendering, options := drawioModelOf(t, loadEditableWorkspace(t, "p.sysml", src, map[string]string{"l.sysml": other}), "P::v")
			res, err := drawioChange(t, m, rendering, options, "P::Tank::valve", true, func(int) bool { return true }, c.change)
			if err != nil {
				t.Fatal(err)
			}
			if string(res.Content) != src {
				t.Errorf("the document declaring the valve was rewritten:\n%s", res.Content)
			}
			if len(res.Others) != 1 || res.Others[0].Name != "l.sysml" || string(res.Others[0].Content) != c.want {
				t.Errorf("the annotation was not rewritten where it is stated: %+v", res.Others)
			}
		})
	}
}

// TestDrawioImportRenamesAValveAndTheSeatItDeclares renames a valve, drawn first in its definition, and
// the seat it declares, drawn only under a usage with a shorter path: both renames are imported.
func TestDrawioImportRenamesAValveAndTheSeatItDeclares(t *testing.T) {
	src := usageChainHead + "\tpackage Deep { package Lib { part def Tank { part valve { part seat; } } } }\n\tpart t : Deep::Lib::Tank;\n" +
		"\tview v : GeneralView { expose Deep::Lib::Tank::*; expose t::**; }\n}\n"
	m, rendering, options := drawioModel(t, src, "P::v")
	document, exported := drawioExport(t, rendering, options)
	for i := range exported.Cells {
		switch cell := &exported.Cells[i]; cell.FQN {
		case "P::Deep::Lib::Tank::valve":
			document = drawioRelabel(t, document, cell.ID, func(label string) string { return strings.Replace(label, "valve", "gate", 1) })
		case "P::Deep::Lib::Tank::valve::seat":
			document = drawioRelabel(t, document, cell.ID, func(label string) string { return strings.Replace(label, "seat", "gasket", 1) })
		}
	}
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, document)
	res, err := Apply(m, DrawioOperations(imp, false))
	if err != nil {
		t.Fatalf("apply %+v, notices %q: %v", imp.Edits, imp.Notices, err)
	}
	if !strings.Contains(string(res.Content), "part gate { part gasket; }") {
		t.Errorf("the valve and its seat were not both renamed:\n%s", res.Content)
	}
}
