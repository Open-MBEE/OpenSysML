package edit

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// A node moved in a view nesting another keeps every node the file shows where the file's
// Layout of it is, stated in a view's body or inline: a nested table's rows refuse no placement, the copy a
// nested view draws of a moved node does not take its place, and a step with no name stays drawn.
func TestDrawioMovedNodeKeepsTheNodesOfANestedView(t *testing.T) {
	const parts = "\tpart def Engine { part piston; }\n\tpart def Car { part engine : Engine; part wheel; }\n\tpart def Pump { part rotor; }\n"
	const flows = "\taction runA { action load; then action; then action weld; }\n\taction runB { action pack; then action ship; }\n"
	nth := func(fqn string, n int) func(*view.DrawioFile) *view.DrawioCell {
		return func(f *view.DrawioFile) *view.DrawioCell {
			left := n
			return drawioFirst(f, func(c *view.DrawioCell) bool {
				if c.FQN == fqn && c.Vertex {
					left--
				}
				return left < 0
			})
		}
	}
	for _, c := range []struct {
		name, body, viewName string
		pick                 func(*view.DrawioFile) *view.DrawioCell
	}{
		{"nested table", parts + "\tview whole { expose Car; expose Pump; view rows { expose Engine; render Views::asElementTable; } }\n", "N::whole", nth("N::Pump::rotor", 0)},
		{"copy of the tree moved", parts + "\tview whole { expose Car; expose Engine; view sub { expose Engine; } }\n", "N::whole", nth("N::Engine", 0)},
		{"copy of the nested view moved", parts + "\tview whole { expose Car; expose Engine; view sub { expose Engine; } }\n", "N::whole", nth("N::Engine", 1)},
		{"member of the copy moved", parts + "\tview whole { expose Car; expose Engine; view sub { expose Engine; } }\n", "N::whole", nth("N::Engine::piston", 1)},
		{"nested view stating its own", parts + "\tview whole { expose Pump; view sub { expose Engine;\n\t\tmetadata DiagramLayout::Layout about Engine { x = 20; y = 60; } } }\n", "N::whole", nth("N::Engine", 0)},
		{"step with no name beside a nested view", flows + parts + "\tview both : StandardViewDefinitions::ActionFlowView { expose runA; expose runB; view sub { expose Pump; } }\n", "N::both", nth("N::runB::pack", 0)},
	} {
		for _, inline := range []bool{false, true} {
			name := c.name + ", in the view"
			if inline {
				name = c.name + ", inline"
			}
			t.Run(name, func(t *testing.T) {
				m, rendering, options := drawioModel(t, "package N {\n"+c.body+"}\n", c.viewName)
				document, exported := drawioExport(t, rendering, options)
				cell := c.pick(exported)
				if cell == nil {
					t.Fatalf("the export of %s has no cell to move", c.viewName)
				}
				edited, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, shifted(t, 40, 30)(document, cell.ID))
				res, err := ImportDrawio(imp, inline, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
				if err != nil || res == nil {
					t.Fatalf("import of %+v: %v, result %v", imp.Edits, err, res)
				}
				_, redrawn, reoptions := drawioModel(t, string(res.Content), c.viewName)
				_, re := drawioExport(t, redrawn, reoptions)
				wantV, wantE := drawioCounts(edited)
				if v, e := drawioCounts(re); v != wantV || e != wantE {
					t.Fatalf("%s draws %d vertices and %d edges after the import, the file had %d and %d (notices %q):\n%s", c.viewName, v, e, wantV, wantE, imp.Notices, res.Content)
				}
				for i := range edited.Cells {
					was := &edited.Cells[i]
					if !was.Vertex || was.Relative || was.FQN == "" {
						continue
					}
					if again := re.Cell(was.ID); again == nil || again.FQN != was.FQN || !drawioSameBox(drawioLayoutCell(edited, was).Geometry, again.Geometry) {
						t.Errorf("%s (%s) has its Layout at %+v, re-exported as %+v:\n%s", was.FQN, was.ID, drawioLayoutCell(edited, was).Geometry, again, res.Content)
					}
				}
			})
		}
	}
}
