package edit

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// TestDrawioInlineImportRewritesTheLayoutTheViewStates moves a node the view's body states
// a Layout about and imports inline: the view's own Layout is what it draws, so that one
// takes the place and the node is redrawn where the file has it; its neighbours go inline.
func TestDrawioInlineImportRewritesTheLayoutTheViewStates(t *testing.T) {
	const model = `package P {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	part def Plant {
		part tank { part valve; }
		part pump { part rotor; }
	}
	view v : GeneralView {
		expose Plant::**;
		metadata Layout about Plant::pump LAYOUT
	}
}
`
	// edits counts the pump with the neighbours the move pins in a view placing nothing yet.
	for _, c := range []struct {
		name, layout, want string
		edits              int
	}{
		{"folding only", `{ collapsed = true; }`, `about Plant::pump { collapsed = true; x = `, 4},
		{"placing", `{ x = 400; y = 300; }`, `about Plant::pump { x = 440; y = 300; }`, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, rendering, options := drawioModel(t, strings.Replace(model, "LAYOUT", c.layout, 1), "P::v")
			document, exported := drawioExport(t, rendering, options)
			pump := drawioFirst(exported, func(cell *view.DrawioCell) bool { return cell.FQN == "P::Plant::pump" })
			if pump == nil {
				t.Fatal("the export draws no pump")
			}
			edited := drawioMutate(t, document, pump.ID, func(cell string) string { return drawioShift(cell, "x", 40) })
			editedFile, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, edited)
			res, err := Apply(m, DrawioOperations(imp, true))
			if err != nil {
				t.Fatalf("apply %+v: %v", imp.Edits, err)
			}
			content := string(res.Content)
			if !strings.Contains(content, c.want) || strings.Count(content, "about Plant::pump") != 1 {
				t.Errorf("the view's Layout about the pump was not the one rewritten:\n%s", content)
			}
			if strings.Contains(content, "part pump { part rotor;\n") {
				t.Errorf("an inline Layout the view never draws was written on the pump:\n%s", content)
			}
			_, redrawn, reoptions := drawioModel(t, content, "P::v")
			_, re := drawioExport(t, redrawn, reoptions)
			for _, e := range imp.Edits {
				was := editedFile.Cell(e.Cell)
				again := drawioFirst(re, func(cell *view.DrawioCell) bool { return cell.FQN == was.FQN })
				if again == nil {
					t.Errorf("%s is left undrawn", was.FQN)
				} else if again.Geometry.X != was.Geometry.X || again.Geometry.Y != was.Geometry.Y {
					t.Errorf("%s was at %+v, re-exported at %+v", was.FQN, was.Geometry, again.Geometry)
				}
				if e.FQN != "P::Plant::pump" && strings.Contains(content, "about "+e.FQN) {
					t.Errorf("%s, which the view states nothing about, was not placed inline:\n%s", e.FQN, content)
				}
			}
			if len(imp.Edits) != c.edits {
				t.Errorf("edits %+v, want %d", imp.Edits, c.edits)
			}
		})
	}
}
