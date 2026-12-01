package edit

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

const usageChainHead = "package P {\n\tprivate import StandardViewDefinitions::*;\n\tprivate import DiagramLayout::*;\n"

// drawioDrag exports P::v of the model, moves the nth cell drawn of leaf 40 right, and imports it.
// It returns where the cells of leaf were drawn, the edited source, and the import's refusal.
func drawioDrag(t *testing.T, body, leaf string, nth int, inline bool) ([]float64, string, error) {
	t.Helper()
	m, rendering, options := drawioModel(t, usageChainHead+body+"}\n", "P::v")
	document, exported := drawioExport(t, rendering, options)
	var cells []*view.DrawioCell
	var at []float64
	for i := range exported.Cells {
		if cell := &exported.Cells[i]; cell.FQN == leaf {
			cells, at = append(cells, cell), append(at, cell.Geometry.X)
		}
	}
	if nth >= len(cells) {
		t.Fatalf("the export draws %d cells of %s at x=%v", len(cells), leaf, at)
	}
	edited := drawioMutate(t, document, cells[nth].ID, func(cell string) string { return drawioShift(cell, "x", 40) })
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := Apply(m, DrawioOperations(imp, inline))
	if err != nil {
		return at, "", err
	}
	return at, string(res.Content), nil
}

const twoTanks = "\tpart def Plant { part tank1 : Tank; part tank2 : Tank; }\n"

func perUsage(through string) string {
	return "\tmetadata Layout about Plant::tank1::" + through + " { x = 100; y = 100; }\n\tmetadata Layout about Plant::tank2::" + through + " { x = 300; y = 200; }\n"
}

// TestDrawioImportMovesAMemberUnderAnInheritedContainersOwnPart names by its whole chain a node drawn
// in a part an inherited container declares itself, so the usage dragged is the one rewritten.
func TestDrawioImportMovesAMemberUnderAnInheritedContainersOwnPart(t *testing.T) {
	for _, c := range []struct{ name, defs, through, leaf string }{
		{"inherited by the part", "\tpart def Seat { part ring; }\n\tpart def Tank { part valve { part seat : Seat; } }\n", "valve::seat::ring", "P::Seat::ring"},
		{"the part itself", "\tpart def Tank { part valve { part seat; } }\n", "valve::seat", "P::Tank::valve::seat"},
	} {
		for _, inline := range []bool{true, false} {
			t.Run(c.name, func(t *testing.T) {
				at, got, err := drawioDrag(t, c.defs+twoTanks+perUsage(c.through)+"\tview v : GeneralView { expose Plant::**; }\n", c.leaf, 1, inline)
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(at, []float64{100, 300}) {
					t.Fatalf("the nodes are drawn at x=%v, want each where its usage's Layout places it", at)
				}
				moved := "about Plant::tank2::" + c.through + " { x = 340; y = 200; }"
				if !inline {
					moved = "about P::Plant::tank2::" + c.through + " { x = 340; y = 200; }"
				}
				if !strings.Contains(got, "about Plant::tank1::"+c.through+" { x = 100; y = 100; }") || !strings.Contains(got, moved) {
					t.Errorf("the Layout about tank2's was not the one written:\n%s", got)
				}
			})
		}
	}
}

// TestSetLayoutLeavesTheLayoutSeveralUsagesShare sets and clears the Layout of one usage's nested member
// that only a Layout about every usage's places: inline it is refused, and a view is given the usage's own.
func TestSetLayoutLeavesTheLayoutSeveralUsagesShare(t *testing.T) {
	shared := "\tmetadata Layout about Tank::valve::seat { x = 300; y = 200; }\n"
	src := usageChainHead + "\tpart def Valve { part seat; }\n\tpart def Tank { part valve : Valve; }\n" + twoTanks + shared +
		"\tview v : GeneralView { expose Plant::**; }\n}\n"
	target := "P::Plant::tank2::valve::seat"
	for _, layout := range []*semantics.Layout{nil, {X: 340, Y: 200}} {
		var refusal *Error
		if _, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout(target, "", layout)}); !errors.As(err, &refusal) || refusal.Failure != FailureReferencedElsewhere {
			t.Errorf("an inline operation with %v got %v, want it refused: the Layout is about tank1's seat too", layout, err)
		}
	}
	res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout(target, "P::v", &semantics.Layout{X: 340, Y: 200})})
	if err != nil {
		t.Fatalf("set in the view: %v", err)
	}
	if got := string(res.Content); !strings.Contains(got, shared) || !strings.Contains(got, "about "+target+" { x = 340; y = 200; }") {
		t.Errorf("the shared Layout was not left beside one about tank2's seat in the view:\n%s", got)
	}
}

// TestDrawioImportMovesAMemberOfTheUsageNotCollapsed collapses one usage's seat by a Layout about it:
// the ring drawn in the other usage's seat is still one a view-body import places.
func TestDrawioImportMovesAMemberOfTheUsageNotCollapsed(t *testing.T) {
	at, got, err := drawioDrag(t, "\tpart def Seat { part ring; }\n\tpart def Valve { part seat : Seat; }\n\tpart def Tank { part valve : Valve; }\n"+twoTanks+
		"\tmetadata Layout about Plant { x = 0; y = 0; }\n\tmetadata Layout about Plant::tank1 { x = 20; y = 100; }\n\tmetadata Layout about Plant::tank2 { x = 300; y = 100; }\n"+
		"\tmetadata Layout about Plant::tank1::valve { x = 20; y = 200; }\n\tmetadata Layout about Plant::tank2::valve { x = 300; y = 200; }\n"+
		"\tmetadata Layout about Plant::tank1::valve::seat { x = 20; y = 300; collapsed = true; }\n\tmetadata Layout about Plant::tank2::valve::seat { x = 300; y = 300; }\n"+
		"\tmetadata Layout about Plant::tank2::valve::seat::ring { x = 300; y = 400; }\n\tview v : GeneralView { expose Plant::**; }\n", "P::Seat::ring", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(at) != 1 || !strings.Contains(got, "about P::Plant::tank2::valve::seat::ring { x = 340; y = 400; }") {
		t.Errorf("drawn at x=%v, the view was not given a Layout about tank2's ring:\n%s", at, got)
	}
}

// TestLayoutNamingANestedMemberThroughAReExport places the seat of every usage's valve by a Layout
// naming the valve through a package re-exporting it, which is no usage the seat is drawn under.
func TestLayoutNamingANestedMemberThroughAReExport(t *testing.T) {
	at, _, err := drawioDrag(t, "\tpart def Valve { part seat; }\n\tpart def Tank { part valve : Valve; }\n"+twoTanks+
		"\tpackage B { public import Tank::valve; }\n\tmetadata Layout about B::valve::seat { x = 300; y = 200; }\n"+
		"\tview v : GeneralView { expose Plant::**; }\n", "P::Valve::seat", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(at, []float64{300, 300}) {
		t.Errorf("the seats are drawn at x=%v, want both where the Layout places them", at)
	}
}
