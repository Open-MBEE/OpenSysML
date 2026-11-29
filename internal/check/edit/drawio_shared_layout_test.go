package edit

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// TestDrawioImportMovesOnlyTheMovedElementOfASharedLayout moves the pump of a Layout stated
// about the pump and the tank together: the pump takes a Layout of its own, the tank stays put.
func TestDrawioImportMovesOnlyTheMovedElementOfASharedLayout(t *testing.T) {
	const model = `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def Plant {
		part tank { part valve; }
		part pump { part rotor; }
	}
	OUTSIDE
	view v : GeneralView {
		expose Plant::**;
		INSIDE
	}
}
`
	for _, c := range []struct {
		name, about, shared string
		inline, inView      bool
	}{
		{"view body", "Plant::pump, Plant::tank", "Plant::tank", false, true},
		{"view body, pump named last", "Plant::tank, Plant::pump", "Plant::tank", false, true},
		{"inline, stated in the view", "Plant::pump, Plant::tank", "Plant::tank", true, true},
		{"inline, stated outside the view", "Plant::tank, Plant::pump", "Plant::tank", true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			layout := "metadata Layout about " + c.about + " { x = 400; y = 300; }"
			inside, outside := layout, ""
			if !c.inView {
				inside, outside = "", layout
			}
			src := strings.Replace(strings.Replace(model, "INSIDE", inside, 1), "OUTSIDE", outside, 1)
			m, rendering, options := drawioModel(t, src, "P::v")
			document, exported := drawioExport(t, rendering, options)
			pump := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Plant::pump" })
			tank := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Plant::tank" })
			if pump == nil || tank == nil {
				t.Fatal("the export draws no pump or no tank")
			}
			edited := drawioMutate(t, document, pump.ID, func(cell string) string { return drawioShift(cell, "x", 40) })
			_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
			if len(imp.Edits) != 1 {
				t.Fatalf("edits %+v, want the pump's move alone", imp.Edits)
			}
			res, err := Apply(m, DrawioOperations(imp, c.inline))
			if err != nil {
				t.Fatalf("apply %+v: %v", imp.Edits, err)
			}
			content := string(res.Content)
			for _, want := range []string{
				"metadata Layout about " + c.shared + " { x = 400; y = 300; }",
				"metadata DiagramLayout::Layout about Plant::pump { x = 440; y = 300; }",
			} {
				if !strings.Contains(content, want) {
					t.Errorf("%q is not written:\n%s", want, content)
				}
			}
			if strings.Contains(content, "part pump { part rotor;\n") {
				t.Errorf("an inline Layout the shared one outranks was written on the pump:\n%s", content)
			}
			_, redrawn, reoptions := drawioModel(t, content, "P::v")
			_, re := drawioExport(t, redrawn, reoptions)
			for _, want := range []struct {
				cell *view.DrawioCell
				x    float64
			}{{pump, pump.Geometry.X + 40}, {tank, tank.Geometry.X}} {
				again := drawioFirst(re, func(cell *view.DrawioCell) bool { return cell.FQN == want.cell.FQN })
				if again == nil {
					t.Errorf("%s is left undrawn", want.cell.FQN)
				} else if again.Geometry.X != want.x || again.Geometry.Y != want.cell.Geometry.Y {
					t.Errorf("%s re-exported at %+v, want x %v y %v", want.cell.FQN, again.Geometry, want.x, want.cell.Geometry.Y)
				}
			}
		})
	}
}
