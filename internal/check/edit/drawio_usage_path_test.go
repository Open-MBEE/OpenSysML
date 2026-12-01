package edit

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// TestDrawioImportMovesTheInheritedNodeAViewAlreadyPlaces moves a member a usage
// inherits (Plant::tank::valve, declared by Tank) that the view drawing it already
// places, over each spelling its Layout names it by, alone and sharing the Layout
// with another element, drawn by the view or by a view nested in it, imported into
// the view body and inline: the valve alone moves, and the Layout it shared keeps
// the other element and its comment.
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
