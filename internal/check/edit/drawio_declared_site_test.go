package edit

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// drawioCells names the cells an export draws of leaf that pick admits by their index.
type drawioCells struct {
	leaf string
	pick func(int) bool
}

// drawioChange edits, in the export of the rendering, each of the cells, and applies the import of
// the file.
func drawioChange(t *testing.T, m Model, rendering *view.Rendering, options view.Options, cells drawioCells, inline bool, change func(cell string) string) (*Result, error) {
	t.Helper()
	document, exported := drawioExport(t, rendering, options)
	n := 0
	for i := range exported.Cells {
		if cell := &exported.Cells[i]; cell.FQN == cells.leaf {
			if cells.pick(n) {
				document = drawioMutate(t, document, cell.ID, change)
			}
			n++
		}
	}
	if n == 0 {
		t.Fatalf("the export draws no cell of %s", cells.leaf)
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
	res, err := drawioChange(t, m, rendering, options, drawioCells{"P::Tank::valve::seat", func(i int) bool { return i == 1 }}, true, recolour)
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
			res, err := drawioChange(t, m, rendering, options, drawioCells{"P::Tank::valve", func(int) bool { return true }}, true, c.change)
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

// auditCell runs one edit of the audit on one shape and returns where the node is drawn before and
// after, what was written, and the refusal.
func auditCell(t *testing.T, shape, edit, through string, usages int) (before, after []string, wrote string, err error) {
	t.Helper()
	si := slices.IndexFunc(auditShapes(), func(s auditShape) bool { return s.name == shape })
	ei := slices.IndexFunc(auditEdits(), func(e auditEdit) bool { return e.name == edit })
	if si < 0 || ei < 0 {
		t.Fatalf("no shape %q or edit %q in the audit", shape, edit)
	}
	start := newAuditStart(t, auditShapes()[si], through, usages)
	after, wrote, err = auditRun(t, start, auditEdits()[ei])
	return start.before, after, wrote, err
}

// TestLayoutAboutAnInheritedMemberThroughANamespaceNotItsOwner places and edits an inherited valve by
// annotations naming it through a re-exporting package and through a definition specializing its own.
func TestLayoutAboutAnInheritedMemberThroughANamespaceNotItsOwner(t *testing.T) {
	for _, c := range []struct {
		shape, edit string
		usages      int
		drawn       string
		want        string
	}{
		{"re-export", "drawio move inline, all", 2, "300#00FF00 300#00FF00", "+metadata Layout about B::valve { x = 340; y = 200; }"},
		{"re-export", "drawio uncolour inline, all", 2, "300#00FF00 300#00FF00", "-metadata Style about B::valve { fill = \"#00FF00\"; }"},
		{"definition branch", "drawio move inline, one", 2, "300#00FF00", "+metadata Layout about A::valve { x = 340; y = 200; }"},
		{"definition branch", "setLayout declared inline", 2, "300#00FF00", "+@DiagramLayout::Layout { x = 340; y = 200; }"},
	} {
		t.Run(c.shape+", "+c.edit, func(t *testing.T) {
			before, after, wrote, err := auditCell(t, c.shape, c.edit, "valve", c.usages)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(before, " "); got != c.drawn {
				t.Fatalf("the valves are drawn %s, want %s", got, c.drawn)
			}
			if !strings.Contains(wrote, c.want) {
				t.Errorf("wrote %s, want %s", wrote, c.want)
			}
			// A Layout in the valve's body does not move the one a Layout about its definition's places.
			if c.edit == "setLayout declared inline" && !slices.Contains(after, "300#00FF00") {
				t.Errorf("the valve of the usage typed A is drawn %v, want it left where the Layout about A's places it", after)
			}
		})
	}
}

// TestInlineEditsOfADeclaredAnnotationReachIt uncolours every node drawn of a member whose body
// states the Style, and sets a Layout another document states, by the member's declared name.
func TestInlineEditsOfADeclaredAnnotationReachIt(t *testing.T) {
	_, after, wrote, err := auditCell(t, "inherited, body", "drawio uncolour inline, all", "valve", 2)
	if err != nil || strings.Join(after, " ") != "300 300" {
		t.Errorf("uncolouring both valves got %v, drawn %v after writing %s; want the Style in the body cleared", err, after, wrote)
	}
	_, after, wrote, err = auditCell(t, "other document", "setLayout declared inline", "valve", 2)
	if err != nil || strings.Join(after, " ") != "340#00FF00 340#00FF00" || !strings.Contains(wrote, "[l.sysml] +metadata Layout about P::Tank::valve { x = 340; y = 200; }") {
		t.Errorf("setLayout got %v, drawn %v after writing %s; want the Layout the other document states rewritten", err, after, wrote)
	}
	_, _, _, err = auditCell(t, "inherited, none", "setLayout usage inline", "valve::seat", 1)
	if err == nil || !strings.Contains(err.Error(), "is a member P::Plant::tank1 inherits") {
		t.Errorf("got %v, want the refusal to name the usage that inherits the valve", err)
	}
}

// TestDrawioImportClearsTheStyleTheViewStatesAboutEveryUsage removes the fill of the nodes drawn of
// an inherited valve whose Style the view states about the valve as declared: all of them, or none.
func TestDrawioImportClearsTheStyleTheViewStatesAboutEveryUsage(t *testing.T) {
	for _, edit := range []string{"drawio uncolour inline, all", "drawio uncolour view-body, all"} {
		for _, through := range []string{"valve", "valve::seat"} {
			_, after, wrote, err := auditCell(t, "in the view", edit, through, 2)
			if err != nil || strings.Join(after, " ") != "300 300" || !strings.HasPrefix(wrote, "-metadata Style about Tank::"+through) {
				t.Errorf("%s of %s got %v, drawn %v after writing %s; want the view's Style removed", edit, through, err, after, wrote)
			}
		}
	}
	_, _, _, err := auditCell(t, "in the view", "drawio uncolour view-body, one", "valve", 2)
	var refusal *Error
	if !errors.As(err, &refusal) || refusal.Failure != FailureOverlappingEdits || !strings.Contains(refusal.Message, "P::Plant::tank1::valve and P::Plant::tank2::valve") {
		t.Errorf("got %v, want one of two refused naming both usages", err)
	}
}

// TestDrawioImportClearsOneElementOfTheStyleAViewShares removes the fill of an inherited valve whose
// Style, stated in the view about it as declared, is also about another part: that part keeps it.
func TestDrawioImportClearsOneElementOfTheStyleAViewShares(t *testing.T) {
	src := usageChainHead + "\tpart def Tank { part valve; }\n\tpart def Plant { part tank1 : Tank; part pump; }\n" +
		"\tview v : GeneralView { expose Plant::**;\n\t\tmetadata Style about Tank::valve, Plant::pump { fill = \"#00FF00\"; }\n\t}\n}\n"
	m, rendering, options := drawioModel(t, src, "P::v")
	res, err := drawioChange(t, m, rendering, options, drawioCells{"P::Tank::valve", func(int) bool { return true }}, false,
		func(cell string) string { return drawioFill.ReplaceAllString(cell, "") })
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Content); !strings.Contains(got, "metadata Style about Plant::pump { fill = \"#00FF00\"; }") || strings.Contains(got, "Tank::valve,") {
		t.Errorf("the pump did not keep the Style alone:\n%s", got)
	}
}

// TestSetLayoutLeavesTheLayoutASpecializationStatesInItsBody places a member by its declared name where
// another document's definition, specializing its owner, states a Layout about the member it inherits.
func TestSetLayoutLeavesTheLayoutASpecializationStatesInItsBody(t *testing.T) {
	src := usageChainHead + "\tpart def Tank { part valve; }\n\tpart def Plant { part tank1 : Tank; }\n\tview v : GeneralView { expose Plant::**; }\n}\n"
	other := "package L {\n\tprivate import DiagramLayout::*;\n\tpart def A :> P::Tank { metadata Layout about valve { x = 300; y = 200; } }\n}\n"
	m := loadEditableWorkspace(t, "p.sysml", strings.Repeat("// padding\n", 40)+src, map[string]string{"l.sysml": other})
	res, err := Apply(m, []Operation{SetLayout("P::Tank::valve", "", &semantics.Layout{X: 340, Y: 200})})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Content); len(res.Others) != 0 || !strings.Contains(got, "part valve {\n\t\t@DiagramLayout::Layout { x = 340; y = 200; }") {
		t.Errorf("the Layout was not written in the valve's body alone: %+v\n%s", res.Others, got)
	}
}

// TestDrawioInlineImportRewritesTheLayoutTheNodeIsDrawnBy moves an inherited valve two Layouts name:
// the usage's own, which draws it, is rewritten, not the earlier one about its definition's.
func TestDrawioInlineImportRewritesTheLayoutTheNodeIsDrawnBy(t *testing.T) {
	body := "\tpart def Tank { part valve; }\n\tpart def A :> Tank;\n\tpart def Plant { part tank2 : A; }\n" +
		"\tmetadata Layout about A::valve { x = 300; y = 200; }\n\tmetadata Layout about Plant::tank2::valve { x = 100; y = 200; }\n" + auditView
	at, got, err := drawioDrag(t, body, "P::Tank::valve", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(at, []float64{100}) || !strings.Contains(got, "about A::valve { x = 300; y = 200; }") || !strings.Contains(got, "about Plant::tank2::valve { x = 140; y = 200; }") {
		t.Errorf("drawn at %v; the usage's own Layout was not the one rewritten:\n%s", at, got)
	}
}

// TestDrawioInlineImportMovesAMemberTheViewPlacesThroughAReExport moves an inherited valve the view
// places by a Layout naming it through a re-exporting package: the view is given the usage's own.
func TestDrawioInlineImportMovesAMemberTheViewPlacesThroughAReExport(t *testing.T) {
	body := "\tpart def Tank { part valve; }\n\tpart def Plant { part tank1 : Tank; }\n\tpackage B { public import Tank::*; }\n" +
		"\tview v : GeneralView { expose Plant::**;\n\t\tmetadata Layout about B::valve { x = 300; y = 200; }\n\t}\n"
	at, got, err := drawioDrag(t, body, "P::Tank::valve", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(at, []float64{300}) || !strings.Contains(got, "about P::Plant::tank1::valve { x = 340; y = 200; }") {
		t.Errorf("drawn at %v; the view was not given a Layout about the usage's valve:\n%s", at, got)
	}
}

// Clearing a declared seat's Style where one statement is about it and one tank's valve's seat
// keeps that usage in a view, and removes the statement whole with no view to split it for.
func TestClearingADeclaredStyleLeavesTheUsageNamedBesideIt(t *testing.T) {
	const kept = "metadata Style about Plant::tank2::valve::seat { fill = \"#00FF00\"; }"
	for _, c := range []struct{ name, declared, view string }{
		{"through a re-export", "B::valve::seat", ""},
		{"by its declared name", "Tank::valve::seat", ""},
		{"in the view", "Tank::valve::seat", "P::v"},
	} {
		t.Run(c.name, func(t *testing.T) {
			shared := "\tmetadata Style about " + c.declared + ", Plant::tank2::valve::seat { fill = \"#00FF00\"; }\n"
			src := usageChainHead + "\tpart def Tank { part valve { part seat; } }\n" + twoTanks + "\tpackage B { public import Tank::*; }\n"
			if c.view == "" {
				src += shared + auditView + "}\n"
			} else {
				src += "\tview v : GeneralView { expose Plant::**;\n\t" + shared + "\t}\n}\n"
			}
			res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetStyle("P::Tank::valve::seat", c.view, nil)})
			if err != nil {
				t.Fatal(err)
			}
			if got := string(res.Content); strings.Contains(got, kept) != (c.view != "") || strings.Contains(got, c.declared+",") {
				t.Errorf("the statement was not split in a view alone:\n%s", got)
			}
		})
	}
}

// TestDrawioInlineImportEditsOneMemberOfAStyleStatedOutsideAView recolours and uncolours, inline, an
// inherited valve whose Style, stated outside every view, is also about another part.
func TestDrawioInlineImportEditsOneMemberOfAStyleStatedOutsideAView(t *testing.T) {
	src := usageChainHead + "\tpart def Tank { part valve; }\n\tpart def Plant { part tank1 : Tank; part pump; }\n" +
		"\tmetadata Style about Tank::valve, Plant::pump { fill = \"#00FF00\"; }\n" + auditView + "}\n"
	for name, change := range map[string]func(string) string{
		"recolour": auditRecolour,
		"uncolour": func(cell string) string { return drawioFill.ReplaceAllString(cell, "") },
	} {
		t.Run(name, func(t *testing.T) {
			m, rendering, options := drawioModel(t, src, "P::v")
			res, err := drawioChange(t, m, rendering, options, drawioCells{"P::Tank::valve", func(int) bool { return true }}, true, change)
			if err != nil {
				t.Fatal(err)
			}
			got := string(res.Content)
			if !strings.Contains(got, "metadata Style about Plant::pump { fill = \"#00FF00\"; }") || strings.Contains(got, "Tank::valve,") {
				t.Errorf("the pump did not keep the Style alone:\n%s", got)
			}
			if strings.Contains(got, "metadata Style about Tank::valve { fill = \"#FFCC00\"; }") != (name == "recolour") {
				t.Errorf("the valve's own Style is not as the file shows it:\n%s", got)
			}
		})
	}
}

// TestClearingADeclaredStyleKeepsTheOtherElementAViewStatesItWith clears a valve's Style as declared where
// the view states one about one tank's valve and a pump: the valve's name leaves it, as the statement alone would go.
func TestClearingADeclaredStyleKeepsTheOtherElementAViewStatesItWith(t *testing.T) {
	src := usageChainHead + "\tpart def Tank { part valve; }\n\tpart def Plant { part tank1 : Tank; part tank2 : Tank; part pump; }\n" +
		"\tview v : GeneralView { expose Plant::**;\n\t\tmetadata Style about Plant::tank2::valve, Plant::pump { fill = \"#00FF00\"; }\n\t}\n}\n"
	res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetStyle("P::Tank::valve", "P::v", nil)})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Content); strings.Count(got, "metadata") != 1 || !strings.Contains(got, "metadata Style about Plant::pump { fill = \"#00FF00\"; }") {
		t.Errorf("the pump did not keep the Style alone:\n%s", got)
	}
}

// TestDrawioInlineImportRemovesAFillNoOtherStyleRestores removes the fill of one tank's valve where the
// Style about every tank's states no fill: the node is left uncoloured, so the removal is taken.
func TestDrawioInlineImportRemovesAFillNoOtherStyleRestores(t *testing.T) {
	const every = "\tmetadata Style about Tank::valve { bold = true; }\n"
	src := usageChainHead + "\tpart def Tank { part valve; }\n" + twoTanks + every +
		"\tmetadata Style about Plant::tank2::valve { fill = \"#00FF00\"; }\n" + auditView + "}\n"
	m, rendering, options := drawioModel(t, src, "P::v")
	uncolour := func(cell string) string {
		if !strings.Contains(cell, "#00FF00") {
			t.Fatalf("the second valve is not the coloured one: %s", cell)
		}
		return drawioFill.ReplaceAllString(cell, "")
	}
	res, err := drawioChange(t, m, rendering, options, drawioCells{"P::Tank::valve", func(n int) bool { return n == 1 }}, true, uncolour)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Content); !strings.Contains(got, every) || strings.Contains(got, "#00FF00") {
		t.Errorf("the fill of tank2's valve was not removed alone:\n%s", got)
	}
}

// TestDrawioInlineImportUncoloursTheUsageDrawnByTheDeclaredName removes the fill of tank1's seat where one
// Style names the seat as declared beside tank2's: the declared name goes and tank2's seat keeps the Style.
func TestDrawioInlineImportUncoloursTheUsageDrawnByTheDeclaredName(t *testing.T) {
	src := usageChainHead + "\tpart def Tank { part valve { part seat; } }\n" + twoTanks + "\tpackage B { public import Tank::*; }\n" +
		auditStyle("B::valve::seat, Plant::tank2::valve::seat") + auditView + "}\n"
	m, rendering, options := drawioModel(t, src, "P::v")
	uncolour := func(cell string) string { return drawioFill.ReplaceAllString(cell, "") }
	res, err := drawioChange(t, m, rendering, options, drawioCells{"P::Tank::valve::seat", func(n int) bool { return n == 0 }}, true, uncolour)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Content); !strings.Contains(got, auditStyle("Plant::tank2::valve::seat")) || strings.Contains(got, "B::valve::seat") {
		t.Errorf("tank2's seat did not keep the Style alone:\n%s", got)
	}
}

// TestDrawioInlineImportRefusesAnOutlineRemovalAnotherStyleRestores removes the outline colour of one tank's
// valve where the Style about every tank's states one too: the node would be outlined by that one after.
func TestDrawioInlineImportRefusesAnOutlineRemovalAnotherStyleRestores(t *testing.T) {
	src := usageChainHead + "\tpart def Tank { part valve; }\n" + twoTanks + "\tmetadata Style about Tank::valve { line = \"#0000FF\"; }\n" +
		"\tmetadata Style about Plant::tank2::valve { line = \"#FF0000\"; }\n" + auditView + "}\n"
	m, rendering, options := drawioModel(t, src, "P::v")
	reset := func(cell string) string {
		if !strings.Contains(cell, "strokeColor=#FF0000;") {
			t.Fatalf("the second valve is not the one outlined red: %s", cell)
		}
		return strings.ReplaceAll(cell, "strokeColor=#FF0000;", "")
	}
	res, err := drawioChange(t, m, rendering, options, drawioCells{"P::Tank::valve", func(n int) bool { return n == 1 }}, true, reset)
	if err == nil {
		t.Fatalf("the outline was removed for the Style about every tank's valve to restore:\n%s", res.Content)
	}
	if !strings.Contains(err.Error(), "edit them alike") {
		t.Errorf("refused with %v", err)
	}
}

// TestDrawioInlineImportRemovesAnOutlineWithTheStyleThatRestoresIt removes the outline colour of the only
// valve drawn where the Style about every tank's states one too: both Styles go, so the node is left plain.
func TestDrawioInlineImportRemovesAnOutlineWithTheStyleThatRestoresIt(t *testing.T) {
	src := usageChainHead + "\tpart def Tank { part valve; }\n\tpart def Plant { part tank1 : Tank; part pump; }\n" +
		"\tmetadata Style about Tank::valve, Plant::pump { line = \"#0000FF\"; }\n" +
		"\tmetadata Style about Plant::tank1::valve { line = \"#FF0000\"; }\n" + auditView + "}\n"
	m, rendering, options := drawioModel(t, src, "P::v")
	reset := func(cell string) string { return strings.ReplaceAll(cell, "strokeColor=#FF0000;", "") }
	res, err := drawioChange(t, m, rendering, options, drawioCells{"P::Tank::valve", func(n int) bool { return n == 0 }}, true, reset)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Content); strings.Contains(got, "valve {") || strings.Contains(got, "valve,") ||
		!strings.Contains(got, "metadata Style about Plant::pump { line = \"#0000FF\"; }") {
		t.Errorf("the valve keeps a Style, or the pump lost its own:\n%s", got)
	}
}

// TestDrawioInlineImportRemovesAnOutlineWithTheStyleNamingTheMemberTwice removes the outline colour of the
// only valve drawn where the Style about every tank's names the valve twice: that Style is removed once.
func TestDrawioInlineImportRemovesAnOutlineWithTheStyleNamingTheMemberTwice(t *testing.T) {
	src := usageChainHead + "\tpart def Tank { part valve; }\n\tpart def Plant { part tank1 : Tank; }\n\tpackage B { public import Tank::*; }\n" +
		"\tmetadata Style about Tank::valve, B::valve { line = \"#0000FF\"; }\n" +
		"\tmetadata Style about Plant::tank1::valve { line = \"#FF0000\"; }\n" + auditView + "}\n"
	m, rendering, options := drawioModel(t, src, "P::v")
	reset := func(cell string) string { return strings.ReplaceAll(cell, "strokeColor=#FF0000;", "") }
	res, err := drawioChange(t, m, rendering, options, drawioCells{"P::Tank::valve", func(int) bool { return true }}, true, reset)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(res.Content), "metadata Style") {
		t.Errorf("a Style still outlines the valve:\n%s", res.Content)
	}
}

// TestDrawioImportRefusesAnOutlineRemovalAPackageStyleRestores removes the outline colour a view states for
// one tank's valve where a Style outside the view outlines every tank's: neither import leaves it outlined.
func TestDrawioImportRefusesAnOutlineRemovalAPackageStyleRestores(t *testing.T) {
	src := usageChainHead + "\tpart def Tank { part valve; }\n" + twoTanks + "\tmetadata Style about Tank::valve { line = \"#0000FF\"; }\n" +
		"\tview v : GeneralView { expose Plant::**;\n\t\tmetadata Style about Plant::tank2::valve { line = \"#FF0000\"; }\n\t}\n}\n"
	reset := func(cell string) string { return strings.ReplaceAll(cell, "strokeColor=#FF0000;", "") }
	for _, tc := range []struct {
		inline bool
		want   string
	}{{true, "edit them alike"}, {false, "stated outside P::v"}} {
		m, rendering, options := drawioModel(t, src, "P::v")
		res, err := drawioChange(t, m, rendering, options, drawioCells{"P::Tank::valve", func(n int) bool { return n == 1 }}, tc.inline, reset)
		if err == nil {
			t.Fatalf("inline %v: the outline was removed for the Style outside the view to restore:\n%s", tc.inline, res.Content)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("inline %v: refused with %v", tc.inline, err)
		}
	}
}

// TestDrawioImportRewritesTheLayoutAViewStatesForAnExposedUsage drags a valve a view exposes by its usage
// path and places by that path: either import rewrites the view's Layout and adds none beside it.
func TestDrawioImportRewritesTheLayoutAViewStatesForAnExposedUsage(t *testing.T) {
	src := usageChainHead + "\tpart def Tank { part valve; }\n\tpart def Plant { part tank : Tank; part motor; }\n" +
		"\tview v : GeneralView { expose Plant::tank::valve; expose Plant::motor;\n" +
		"\t\tmetadata Layout about Plant::tank::valve { x = 300; y = 200; }\n\t}\n}\n"
	for _, inline := range []bool{true, false} {
		m, rendering, options := drawioModel(t, src, "P::v")
		res, err := drawioChange(t, m, rendering, options, drawioCells{"P::Tank::valve", func(int) bool { return true }}, inline,
			func(c string) string { return drawioShift(c, "x", 40) })
		if err != nil {
			t.Fatalf("inline %v: %v", inline, err)
		}
		if got := string(res.Content); strings.Count(got, "metadata") != 1 || !strings.Contains(got, "about Plant::tank::valve { x = 340;") {
			t.Errorf("inline %v: the view's Layout is not the one rewritten:\n%s", inline, got)
		}
	}
}

// TestDrawioImportSplitsTheLayoutAViewStatesForAnExposedUsageAndAnother drags a valve a view exposes by
// its usage path and places with a motor in one statement: the valve's name alone leaves it, moved.
func TestDrawioImportSplitsTheLayoutAViewStatesForAnExposedUsageAndAnother(t *testing.T) {
	for _, about := range []string{"Plant::tank::valve, Plant::motor", "Plant::motor, Plant::tank::valve"} {
		src := usageChainHead + "\tpart def Tank { part valve; }\n\tpart def Plant { part tank : Tank; part motor; }\n" +
			"\tview v : GeneralView { expose Plant::tank::valve; expose Plant::motor;\n" +
			"\t\tmetadata Layout about " + about + " { x = 300; y = 200; }\n\t}\n}\n"
		for _, inline := range []bool{true, false} {
			m, rendering, options := drawioModel(t, src, "P::v")
			res, err := drawioChange(t, m, rendering, options, drawioCells{"P::Tank::valve", func(int) bool { return true }}, inline,
				func(c string) string { return drawioShift(c, "x", 40) })
			if err != nil {
				t.Fatalf("%s, inline %v: %v", about, inline, err)
			}
			got := string(res.Content)
			if strings.Count(got, "metadata") != 2 || !strings.Contains(got, "about Plant::motor { x = 300;") ||
				!strings.Contains(got, "about Plant::tank::valve { x = 340;") {
				t.Errorf("%s, inline %v: the valve's name alone was not moved:\n%s", about, inline, got)
			}
		}
	}
}

// TestSetByDeclaredNameSplitsTheStatementAViewShares sets and clears, by declared name in the view,
// a valve the view annotates with a pump in one statement: the valve's name alone leaves it.
func TestSetByDeclaredNameSplitsTheStatementAViewShares(t *testing.T) {
	for _, c := range []struct {
		name, about, block, moved string
		set, clear                Operation
	}{
		{"Layout", "Plant::tank::valve, Plant::pump", "x = 300; y = 200;", "about Plant::tank::valve { x = 340;",
			SetLayout("P::Tank::valve", "P::v", &semantics.Layout{X: 340, Y: 200}), SetLayout("P::Tank::valve", "P::v", nil)},
		{"Layout", "Plant::pump, Plant::tank::valve", "x = 300; y = 200;", "about Plant::tank::valve { x = 340;",
			SetLayout("P::Tank::valve", "P::v", &semantics.Layout{X: 340, Y: 200}), SetLayout("P::Tank::valve", "P::v", nil)},
		{"Style", "Plant::tank::valve, Plant::pump", "fill = \"#00FF00\";", "about Plant::tank::valve { fill = \"#FFCC00\";",
			SetStyle("P::Tank::valve", "P::v", &semantics.Style{Fill: "#FFCC00"}), SetStyle("P::Tank::valve", "P::v", nil)},
	} {
		src := usageChainHead + "\tpart def Tank { part valve; }\n\tpart def Plant { part tank : Tank; part pump; }\n" +
			"\tview v : GeneralView { expose Plant::tank::valve; expose Plant::pump;\n" +
			"\t\tmetadata " + c.name + " about " + c.about + " { " + c.block + " }\n\t}\n}\n"
		m, _, _ := drawioModel(t, src, "P::v")
		pump := "about Plant::pump { " + c.block
		res, err := Apply(m, []Operation{c.set})
		if err != nil {
			t.Fatalf("%s about %s, set: %v", c.name, c.about, err)
		}
		if got := string(res.Content); strings.Count(got, "metadata") != 2 || !strings.Contains(got, pump) || !strings.Contains(got, c.moved) {
			t.Errorf("%s about %s: the valve's name alone was not set:\n%s", c.name, c.about, got)
		}
		res, err = Apply(m, []Operation{c.clear})
		if err != nil {
			t.Fatalf("%s about %s, clear: %v", c.name, c.about, err)
		}
		if got := string(res.Content); strings.Count(got, "metadata") != 1 || !strings.Contains(got, pump) {
			t.Errorf("%s about %s: the valve's name alone was not cleared:\n%s", c.name, c.about, got)
		}
	}
}

// TestAStatementNamingOneNodeTwiceIsEditedWhole sets and clears a valve the view draws once and places by
// both its declared name and its usage path in one statement: by either name, the whole statement is edited.
func TestAStatementNamingOneNodeTwiceIsEditedWhole(t *testing.T) {
	for _, c := range []struct {
		kind, block, edited string
		set, clear          func(target string) Operation
	}{
		{"Layout", "x = 300; y = 200;", "x = 340;",
			func(target string) Operation { return SetLayout(target, "P::v", &semantics.Layout{X: 340, Y: 200}) },
			func(target string) Operation { return SetLayout(target, "P::v", nil) }},
		{"Style", "fill = \"#00FF00\";", "fill = \"#FFCC00\";",
			func(target string) Operation { return SetStyle(target, "P::v", &semantics.Style{Fill: "#FFCC00"}) },
			func(target string) Operation { return SetStyle(target, "P::v", nil) }},
	} {
		for _, about := range []string{"Tank::valve, Plant::tank::valve", "Plant::tank::valve, Tank::valve"} {
			for _, target := range []string{"P::Tank::valve", "P::Plant::tank::valve"} {
				src := usageChainHead + "\tpart def Tank { part valve; }\n\tpart def Plant { part tank : Tank; part pump; }\n" +
					"\tview v : GeneralView { expose Plant::tank::valve; expose Plant::pump;\n" +
					"\t\tmetadata " + c.kind + " about " + about + " { " + c.block + " }\n\t}\n}\n"
				m := loadContent(t, "model.sysml", src)
				res, err := Apply(m, []Operation{c.set(target)})
				if err != nil {
					t.Fatalf("%s %s set by %s: %v", c.kind, about, target, err)
				}
				if got := string(res.Content); strings.Count(got, "metadata") != 1 || !strings.Contains(got, "about "+about+" { "+c.edited) {
					t.Errorf("%s %s set by %s: the statement was not rewritten whole:\n%s", c.kind, about, target, got)
				}
				res, err = Apply(m, []Operation{c.clear(target)})
				if err != nil {
					t.Fatalf("%s %s cleared by %s: %v", c.kind, about, target, err)
				}
				if got := string(res.Content); strings.Contains(got, "metadata") {
					t.Errorf("%s %s cleared by %s: the statement was not removed whole:\n%s", c.kind, about, target, got)
				}
			}
		}
	}
}
