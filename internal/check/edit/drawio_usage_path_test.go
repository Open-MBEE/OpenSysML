package edit

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// TestDrawioImportMovesTheInheritedNodeAViewAlreadyPlaces moves an inherited member the view already
// places, by each spelling of its Layout, alone or shared, nested or not: it alone moves, comments kept.
func TestDrawioImportMovesTheInheritedNodeAViewAlreadyPlaces(t *testing.T) {
	const comment = "/* the motor */"
	for _, nested := range []string{"", "GridView", "GeneralView"} {
		for _, spelling := range []string{"Plant::tank::valve", "P::Plant::tank::valve", "Tank::valve", "P::Tank::valve"} {
			for _, shared := range []bool{false, true} {
				for _, inline := range []bool{false, true} {
					t.Run(fmt.Sprintf("nested=%s/about=%s/shared=%v/inline=%v", nested, spelling, shared, inline), func(t *testing.T) {
						about := spelling
						if shared {
							about += ", " + comment + " Plant::motor"
						}
						body := "expose Plant::**;\n\t\tmetadata Layout about " + about + " { x = 300; y = 200; }"
						if nested != "" {
							body = "view n : " + nested + " {\n\t\t" + body + "\n\t\t}"
						}
						model := "package P {\n\tprivate import StandardViewDefinitions::*;\n\tprivate import DiagramLayout::*;\n" +
							"\tpart def Tank { part valve; }\n\tpart def Plant { part tank : Tank; part motor; }\n" +
							"\tview v : GeneralView {\n\t\t" + body + "\n\t}\n}\n"
						m, rendering, options := drawioModel(t, model, "P::v")
						document, exported := drawioExport(t, rendering, options)
						isValve := func(cell *view.DrawioCell) bool { return cell.FQN == "P::Tank::valve" }
						isMotor := func(cell *view.DrawioCell) bool { return cell.FQN == "P::Plant::motor" }
						valve := drawioFirst(exported, isValve)
						if valve == nil {
							t.Fatal("the export draws no node for the valve the tank inherits")
						}
						edited := drawioMutate(t, document, valve.ID, func(cell string) string { return drawioShift(cell, "x", 40) })
						_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
						res, err := Apply(m, DrawioOperations(imp, inline))
						if err != nil {
							t.Fatalf("apply: %v", err)
						}
						got := string(res.Content)
						_, redrawn, _ := drawioModel(t, got, "P::v")
						_, again := drawioExport(t, redrawn, options)
						if moved := drawioFirst(again, isValve); moved == nil || moved.Geometry.X != valve.Geometry.X+40 {
							t.Errorf("the redrawn valve is not where the import put it: %+v, exported at x=%v\n%s", moved, valve.Geometry.X, got)
						}
						if !shared {
							return
						}
						motor := drawioFirst(exported, isMotor)
						if kept := drawioFirst(again, isMotor); motor == nil || kept == nil || kept.Geometry != motor.Geometry {
							t.Errorf("moving the valve moved the motor sharing its Layout: %+v, exported as %+v\n%s", kept, motor, got)
						}
						if !strings.Contains(got, comment+" Plant::motor {") {
							t.Errorf("the Layout the valve left does not keep the motor and its comment:\n%s", got)
						}
					})
				}
			}
		}
	}
}

// TestDrawioInlineImportMovesTheInheritedNodeItsDeclarationPlaces moves, inline, an inherited member
// placed by the Layout in its own body and drawn off its usage: with no view Layout, that one is rewritten.
func TestDrawioInlineImportMovesTheInheritedNodeItsDeclarationPlaces(t *testing.T) {
	for _, nested := range []string{"", "GridView", "GeneralView"} {
		t.Run("nested="+nested, func(t *testing.T) {
			body := "expose Plant::**;"
			if nested != "" {
				body = "view n : " + nested + " { " + body + " }"
			}
			model := "package P {\n\tprivate import StandardViewDefinitions::*;\n\tprivate import DiagramLayout::*;\n" +
				"\tpart def Tank { part valve { metadata Layout { x = 300; y = 200; } } }\n\tpart def Plant { part tank : Tank; }\n" +
				"\tview v : GeneralView { " + body + " }\n}\n"
			m, rendering, options := drawioModel(t, model, "P::v")
			document, exported := drawioExport(t, rendering, options)
			isValve := func(cell *view.DrawioCell) bool { return cell.FQN == "P::Tank::valve" }
			valve := drawioFirst(exported, isValve)
			if valve == nil {
				t.Fatal("the export draws no node for the valve the tank inherits")
			}
			edited := drawioMutate(t, document, valve.ID, func(cell string) string {
				return strings.Replace(drawioShift(cell, "x", 40), `style="`, `style="fillColor=#FFCC00;`, 1)
			})
			_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
			res, err := Apply(m, DrawioOperations(imp, true))
			if err != nil {
				t.Fatalf("apply: %v", err)
			}
			got := string(res.Content)
			if !strings.Contains(got, "metadata Layout { x = 340; y = 200; }") || strings.Contains(got, "about") {
				t.Errorf("the Layout in the valve's body was not rewritten:\n%s", got)
			}
			_, redrawn, reoptions := drawioModel(t, got, "P::v")
			_, again := drawioExport(t, redrawn, reoptions)
			if moved := drawioFirst(again, isValve); moved == nil || moved.Geometry.X != valve.Geometry.X+40 {
				t.Errorf("the redrawn valve is not where the import put it: %+v, exported at x=%v\n%s", moved, valve.Geometry.X, got)
			} else if !strings.EqualFold(moved.Style["fillColor"], "#FFCC00") {
				t.Errorf("the redrawn valve is not filled as the import filled it: %v\n%s", moved.Style, got)
			}
		})
	}
}

// drawioTwoTanks is a view of two usages inheriting one valve, each drawn off its usage, and the valves' cells.
func drawioTwoTanks(t *testing.T, valve, layouts string) (Model, *view.Rendering, view.Options, string, []*view.DrawioCell) {
	t.Helper()
	model := "package P {\n\tprivate import StandardViewDefinitions::*;\n\tprivate import DiagramLayout::*;\n" +
		"\tpart def Tank { " + valve + " }\n\tpart def Plant { part tank1 : Tank; part tank2 : Tank; }\n" + layouts +
		"\tview v : GeneralView { expose Plant::**; }\n}\n"
	m, rendering, options := drawioModel(t, model, "P::v")
	document, exported := drawioExport(t, rendering, options)
	var valves []*view.DrawioCell
	drawioFirst(exported, func(cell *view.DrawioCell) bool {
		if cell.FQN == "P::Tank::valve" {
			valves = append(valves, cell)
		}
		return false
	})
	if len(valves) != 2 {
		t.Fatalf("the export draws %d nodes for the valve two tanks inherit, want 2", len(valves))
	}
	return m, rendering, options, document, valves
}

// TestDrawioInlineImportRewritesTheLayoutAboutTheMovedUsage moves, inline, the second of two inherited
// valves each placed by a Layout outside every view: that usage's Layout is rewritten, not the first's.
func TestDrawioInlineImportRewritesTheLayoutAboutTheMovedUsage(t *testing.T) {
	m, rendering, options, document, valves := drawioTwoTanks(t, "part valve;",
		"\tmetadata Layout about Plant::tank1::valve { x = 100; y = 100; }\n\tmetadata Layout about Plant::tank2::valve { x = 300; y = 200; }\n")
	edited := drawioMutate(t, document, valves[1].ID, func(cell string) string { return drawioShift(cell, "x", 40) })
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := Apply(m, DrawioOperations(imp, true))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	got := string(res.Content)
	for _, want := range []string{"about Plant::tank1::valve { x = 100; y = 100; }", "about Plant::tank2::valve { x = 340; y = 200; }"} {
		if !strings.Contains(got, want) {
			t.Errorf("the edited model lacks %q:\n%s", want, got)
		}
	}
}

// TestDrawioInlineImportRefusesToMoveApartTheValvesOneLayoutPlaces moves, inline, two inherited valves
// only the Layout in the valve's body places to different spots: one Layout cannot state both.
func TestDrawioInlineImportRefusesToMoveApartTheValvesOneLayoutPlaces(t *testing.T) {
	for _, second := range []float64{80, 0, 40} {
		apart := second != 40
		t.Run(fmt.Sprintf("second=%v", second), func(t *testing.T) {
			m, rendering, options, document, valves := drawioTwoTanks(t, "part valve { metadata Layout { x = 300; y = 200; } }", "")
			edited := drawioMutate(t, document, valves[0].ID, func(cell string) string { return drawioShift(cell, "x", 40) })
			if second != 0 {
				edited = drawioMutate(t, edited, valves[1].ID, func(cell string) string { return drawioShift(cell, "x", second) })
			}
			_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
			res, err := Apply(m, DrawioOperations(imp, true))
			var refusal *Error
			switch {
			case apart && (!errors.As(err, &refusal) || refusal.Failure != FailureOverlappingEdits || !strings.Contains(refusal.Message, "P::Plant::tank1::valve and P::Plant::tank2::valve")):
				t.Errorf("moving the valves apart: %v, want a refusal naming both", err)
			case !apart && err != nil:
				t.Errorf("moving the valves together: %v", err)
			case !apart && !strings.Contains(string(res.Content), "metadata Layout { x = 340; y = 200; }"):
				t.Errorf("the Layout in the valve's body was not rewritten:\n%s", res.Content)
			}
		})
	}
}

// TestDrawioInlineImportRewritesTheLayoutAnotherDocumentStates moves, inline, an inherited valve a
// Layout in another document places: that Layout is rewritten, and the valve's own document is left.
func TestDrawioInlineImportRewritesTheLayoutAnotherDocumentStates(t *testing.T) {
	src := "package P {\n\tprivate import StandardViewDefinitions::*;\n\tpart def Tank { part valve; }\n" +
		"\tpart def Plant { part tank1 : Tank; part tank2 : Tank; }\n\tview v : GeneralView { expose Plant::**; }\n}\n"
	layouts := "package L {\n\tprivate import DiagramLayout::*;\n\tmetadata Layout about P::Plant::tank1::valve { x = 100; y = 100; }\n" +
		"\tmetadata Layout about P::Plant::tank2::valve { x = 300; y = 200; }\n}\n"
	m, rendering, options := drawioModelOf(t, loadEditableWorkspace(t, "p.sysml", src, map[string]string{"l.sysml": layouts}), "P::v")
	document, exported := drawioExport(t, rendering, options)
	valve := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Tank::valve" && cell.Geometry.X == 300 })
	if valve == nil {
		t.Fatal("the export draws no valve where the other document's Layout places the second tank's")
	}
	edited := drawioMutate(t, document, valve.ID, func(cell string) string { return drawioShift(cell, "x", 40) })
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := Apply(m, DrawioOperations(imp, true))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if string(res.Content) != src {
		t.Errorf("the document declaring the valve was rewritten:\n%s", res.Content)
	}
	want := strings.Replace(layouts, "x = 300", "x = 340", 1)
	if len(res.Others) != 1 || res.Others[0].Name != "l.sysml" || string(res.Others[0].Content) != want {
		t.Errorf("the Layout about the second tank's valve was not rewritten where it is stated: %+v", res.Others)
	}
}

// TestLayoutStatedThroughAReExport rewrites and clears, by the part's declared name, a Layout naming it
// through a package re-exporting it, which is no owner inheriting the part.
func TestLayoutStatedThroughAReExport(t *testing.T) {
	src := "package P {\n\tprivate import DiagramLayout::*;\n\tpackage A { part pump; }\n" +
		"\tpackage B { public import A::pump; }\n\tmetadata Layout about B::pump { x = 300; y = 200; }\n}\n"
	res, err := Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout("P::A::pump", "", &semantics.Layout{X: 340, Y: 200})})
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	if want := strings.Replace(src, "x = 300", "x = 340", 1); string(res.Content) != want {
		t.Errorf("the Layout naming the pump through the re-export was not the one rewritten:\n%s", res.Content)
	}
	res, err = Apply(loadContent(t, "model.sysml", src), []Operation{SetLayout("P::A::pump", "", nil)})
	if err != nil {
		t.Fatalf("clear: %v", err)
	}
	if strings.Contains(string(res.Content), "metadata Layout") {
		t.Errorf("the Layout naming the pump through the re-export was left:\n%s", res.Content)
	}
}

// TestDrawioImportRefusesToMoveApartTheSeatsOneLayoutPlaces is the refusal for a member two levels under
// the usages, whose two nodes carry one name: wherever the Layout is stated, they move alike or not at all.
func TestDrawioImportRefusesToMoveApartTheSeatsOneLayoutPlaces(t *testing.T) {
	for _, c := range []struct {
		name, seat, layouts string
		inline              bool
		want                string
	}{
		{"body", "part seat { metadata Layout { x = 300; y = 200; } }", "", true, "metadata Layout { x = 340; y = 200; }"},
		{"package", "part seat;", "\tmetadata Layout about Plant::tank1::valve::seat { x = 300; y = 200; }\n", true, "about Plant::tank1::valve::seat { x = 340; y = 200; }"},
		{"view", "part seat { metadata Layout { x = 300; y = 200; } }", "", false, "about P::Tank::valve::seat { x = 340; y = 200; }"},
	} {
		for _, second := range []float64{80, 0, 40} {
			t.Run(fmt.Sprintf("%s/second=%v", c.name, second), func(t *testing.T) {
				m, rendering, options := drawioModel(t, "package P {\n\tprivate import StandardViewDefinitions::*;\n\tprivate import DiagramLayout::*;\n"+
					"\tpart def Valve { "+c.seat+" }\n\tpart def Tank { part valve : Valve; }\n"+
					"\tpart def Plant { part tank1 : Tank; part tank2 : Tank; }\n"+c.layouts+"\tview v : GeneralView { expose Plant::**; }\n}\n", "P::v")
				document, exported := drawioExport(t, rendering, options)
				var seats []*view.DrawioCell
				drawioFirst(exported, func(cell *view.DrawioCell) bool {
					if cell.FQN == "P::Valve::seat" {
						seats = append(seats, cell)
					}
					return false
				})
				if len(seats) != 2 {
					t.Fatalf("the export draws %d nodes for the seat two tanks' valves inherit, want 2", len(seats))
				}
				edited := drawioMutate(t, document, seats[0].ID, func(cell string) string { return drawioShift(cell, "x", 40) })
				if second == 0 && c.name != "body" {
					t.Skip("one seat moved alone is refused where the Layout in its body places both")
				}
				if second != 0 {
					edited = drawioMutate(t, edited, seats[1].ID, func(cell string) string { return drawioShift(cell, "x", second) })
				}
				_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
				res, err := Apply(m, DrawioOperations(imp, c.inline))
				var refusal *Error
				switch {
				case second != 40 && (!errors.As(err, &refusal) || refusal.Failure != FailureOverlappingEdits || !strings.Contains(refusal.Message, "2 nodes drawn are each P::Tank::valve::seat")):
					t.Errorf("moving one seat from the other: %v, want a refusal naming them", err)
				case second == 40 && err != nil:
					t.Errorf("moving the seats together: %v", err)
				case second == 40 && strings.Count(string(res.Content), c.want) != 1:
					t.Errorf("want %q once in:\n%s", c.want, res.Content)
				}
			})
		}
	}
}

// TestDrawioInlineImportMovesTheValveALayoutNamesByQuotedNames places one of two inherited valves by a
// Layout naming it through quoted names: that tank's valve alone is drawn there, and moving it rewrites it.
func TestDrawioInlineImportMovesTheValveALayoutNamesByQuotedNames(t *testing.T) {
	m, rendering, options := drawioModel(t, "package P {\n\tprivate import StandardViewDefinitions::*;\n\tprivate import DiagramLayout::*;\n"+
		"\tpart def Tank { part 'my valve'; }\n\tpart def Plant { part 'big tank' : Tank; part tank2 : Tank; }\n"+
		"\tmetadata Layout about Plant::'big tank'::'my valve' { x = 300; y = 200; }\n\tview v : GeneralView { expose Plant::**; }\n}\n", "P::v")
	document, exported := drawioExport(t, rendering, options)
	var placed []*view.DrawioCell
	drawioFirst(exported, func(cell *view.DrawioCell) bool {
		if cell.FQN == "P::Tank::'my valve'" && cell.Geometry.X == 300 && cell.Geometry.Y == 200 {
			placed = append(placed, cell)
		}
		return false
	})
	if len(placed) != 1 {
		t.Fatalf("the Layout about the big tank's valve places %d valves, want that one alone", len(placed))
	}
	edited := drawioMutate(t, document, placed[0].ID, func(cell string) string { return drawioShift(cell, "x", 40) })
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := Apply(m, DrawioOperations(imp, true))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !strings.Contains(string(res.Content), "about Plant::'big tank'::'my valve' { x = 340; y = 200; }") {
		t.Errorf("the Layout about the big tank's valve was not rewritten:\n%s", res.Content)
	}
}

// TestDrawioInlineImportMovesTheNodeANestedViewPlacesApart moves, inline, an inherited valve whose
// other node a nested view draws by a Layout of its own: the two are placed apart, so the move is taken.
func TestDrawioInlineImportMovesTheNodeANestedViewPlacesApart(t *testing.T) {
	nested := "metadata Layout about Plant::tank::valve { x = 120; y = 90; }"
	model := "package P {\n\tprivate import StandardViewDefinitions::*;\n\tprivate import DiagramLayout::*;\n" +
		"\tpart def Tank { part valve { metadata Layout { x = 300; y = 200; } } }\n\tpart def Plant { part tank : Tank; }\n" +
		"\tview v : GeneralView { expose Plant::**; view n : GeneralView { expose Plant::**; " + nested + " } }\n}\n"
	m, rendering, options := drawioModel(t, model, "P::v")
	document, exported := drawioExport(t, rendering, options)
	var valves []*view.DrawioCell
	for i := range exported.Cells {
		if cell := &exported.Cells[i]; cell.FQN == "P::Tank::valve" {
			valves = append(valves, cell)
		}
	}
	outer := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Tank::valve" && cell.Geometry.X == 300 })
	if len(valves) != 2 || outer == nil {
		t.Fatalf("the export draws %d valves, want the view's at x=300 and the nested view's", len(valves))
	}
	edited := drawioMutate(t, document, outer.ID, func(cell string) string { return drawioShift(cell, "x", 40) })
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
	res, err := Apply(m, DrawioOperations(imp, true))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := string(res.Content); !strings.Contains(got, "part valve { metadata Layout { x = 340; y = 200; } }") || !strings.Contains(got, nested) {
		t.Errorf("the Layout in the valve's body was not the one rewritten:\n%s", got)
	}
}
