package edit

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

const twoFlowsModel = `package F {
	action runA { action load; then action weld; }
	action runC { action audit; then action file; }
	part robot { perform runA.load; }
	view control : StandardViewDefinitions::ActionFlowView {
		expose runA; expose runC;
	}
}
`

const twoTreesModel = `package T {
	part def Tank { attribute level; }
	part def Plant { part tank : Tank; part spare : Tank; }
	part def Pump { part rotor; }
	view parts {
		expose Plant; expose Tank; expose Pump;
	}
}
`

const nestedViewModel = `package V {
	part def Engine { part piston; }
	part def Car { part engine : Engine; part wheel; }
	part def Pump { part rotor; }
	view whole { expose Car; expose Pump; view sub { expose Engine; } }
}
`

// A node moved in a view placing nothing keeps every root the file shows drawn where the file
// shows it; a member drawn under an inheritor too has one Layout, so that drawing follows it.
func TestDrawioMovedNodeKeepsTheOtherRootsOfAViewPlacingNothing(t *testing.T) {
	for name, c := range map[string]struct{ model, view, moved string }{
		"flows":  {twoFlowsModel, "F::control", "F::runA::load"},
		"trees":  {twoTreesModel, "T::parts", "T::Pump::rotor"},
		"nested": {nestedViewModel, "V::whole", "V::Pump::rotor"},
	} {
		t.Run(name, func(t *testing.T) {
			edited, imp, re := swimlaneRoundTripOf(t, c.model, c.view, cellNamed(c.moved), shifted(t, 40, 30))
			wantV, wantE := drawioCounts(edited)
			if v, e := drawioCounts(re); v != wantV || e != wantE {
				t.Fatalf("the view draws %d vertices and %d edges after the import, the file showed %d and %d (notices %q)", v, e, wantV, wantE, imp.Notices)
			}
			for i := range edited.Cells {
				was := &edited.Cells[i]
				if !was.Vertex || was.Relative || was.FQN == "" {
					continue
				}
				again := re.Cell(was.ID)
				if again == nil || again.FQN != was.FQN {
					t.Errorf("the re-export has no cell %s for %s", was.ID, was.FQN)
				} else if want := drawioLayoutCell(edited, was).Geometry; !drawioSameBox(want, again.Geometry) {
					t.Errorf("%s %s: the file's Layout of it is at %+v, re-exported at %+v", was.ID, was.FQN, want, again.Geometry)
				}
			}
		})
	}
}

// drawioLayoutCell is the cell of file whose box the one Layout of cell's member in its view
// states, a view nested drawing its own: the member's node under its declaring owner, else the first under an inheritor.
func drawioLayoutCell(file *view.DrawioFile, cell *view.DrawioCell) *view.DrawioCell {
	owner := strings.TrimSuffix(cell.FQN, "::"+symbols.LastSegment(cell.FQN))
	under := func(c *view.DrawioCell) bool {
		parent := file.Cell(c.Parent)
		return parent != nil && parent.FQN == owner
	}
	if under(cell) {
		return cell
	}
	drew := func(c *view.DrawioCell) string {
		for c = file.Cell(c.Parent); c != nil && c.Kind != "view"; c = file.Cell(c.Parent) {
		}
		if c == nil {
			return ""
		}
		return c.FQN
	}
	same := func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == cell.FQN && drew(c) == drew(cell) }
	if own := drawioFirst(file, func(c *view.DrawioCell) bool { return same(c) && under(c) }); own != nil {
		return own
	}
	return drawioFirst(file, same)
}

// An inline import states one Layout of a member an owner inherits, in its declaration, and
// writes the move the file made beside it.
func TestDrawioInlineImportStatesOneLayoutOfAnInheritedMember(t *testing.T) {
	m, rendering, options := drawioModel(t, twoTreesModel, "T::parts")
	document, exported := drawioExport(t, rendering, options)
	cell := cellNamed("T::Pump::rotor")(exported)
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, shifted(t, 40, 30)(document, cell.ID))
	res, err := ImportDrawio(imp, true, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatalf("inline import: %v", err)
	}
	content := string(res.Content)
	if strings.Contains(content, " about ") || !strings.Contains(content, "attribute level {\n\t\t@DiagramLayout::Layout { x = 426; y = 142;") ||
		!strings.Contains(content, "part rotor {\n\t\t@DiagramLayout::Layout { x = 106; y = 475;") {
		t.Errorf("the edited model states a Layout in the view, or none inline on the member's declaration or on the moved part:\n%s", content)
	}
}

const reexportedMemberModel = `package Q { part def A { part x; } }
package P {
	public import Q::A::x;
	view v { expose Q::A; @DiagramLayout::Layout about P::x { x = 300; y = 200; } }
}
`

// A Layout naming an element through a namespace importing it is the element's own: it places
// the element, and a Layout set about the element rewrites it.
func TestLayoutAboutAReexportedMemberIsTheElementsOwn(t *testing.T) {
	m, rendering, options := drawioModel(t, reexportedMemberModel, "P::v")
	_, exported := drawioExport(t, rendering, options)
	if c := cellNamed("Q::A::x")(exported); c == nil || c.Geometry.X != 300 || c.Geometry.Y != 200 {
		t.Fatalf("Q::A::x is drawn at %+v, its Layout states 300, 200", c)
	}
	res, err := Apply(m, []Operation{SetLayout("Q::A::x", "P::v", at(10, 20))})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(res.Content), "@DiagramLayout::Layout"); n != 1 || !strings.Contains(string(res.Content), "x = 10; y = 20;") {
		t.Errorf("the edited model states %d Layouts, want the one rewritten to 10, 20:\n%s", n, res.Content)
	}
}

const foldedInViewModel = `package T {
	part def Tank { attribute level; }
	part def Plant { part tank : Tank; part spare : Tank; }
	part def Pump { part rotor { part blade; } }
	view parts {
		expose Plant; expose Tank; expose Pump;
		@DiagramLayout::Layout about T::Pump::rotor { collapsed = true; }
	}
}
`

// An inline import of a node the view's own Layout folds rewrites that Layout, which the view
// reads before an inline one, so the node is drawn where the file moved it.
func TestDrawioInlineImportMovesANodeTheViewsLayoutFolds(t *testing.T) {
	m, rendering, options := drawioModel(t, foldedInViewModel, "T::parts")
	document, exported := drawioExport(t, rendering, options)
	cell := cellNamed("T::Pump::rotor")(exported)
	edited, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, shifted(t, 40, 30)(document, cell.ID))
	res, err := ImportDrawio(imp, true, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatalf("inline import: %v", err)
	}
	_, redrawn, reoptions := drawioModel(t, string(res.Content), "T::parts")
	_, re := drawioExport(t, redrawn, reoptions)
	was, again := edited.Cell(cell.ID), cellNamed("T::Pump::rotor")(re)
	if again == nil || !drawioSameBox(was.Geometry, again.Geometry) {
		t.Errorf("the file moved rotor to %+v, re-exported at %+v:\n%s", was.Geometry, again, res.Content)
	}
	if n := strings.Count(string(res.Content), "about T::Pump::rotor"); n != 1 || strings.Contains(string(res.Content), "part rotor {\n\t\t@DiagramLayout") {
		t.Errorf("the edited model states %d Layouts about rotor in the view, want the one rewritten and none inline:\n%s", n, res.Content)
	}
}

const unnamedStepOtherFlowModel = `package W {
	action runA { action load; then action; then action weld; }
	action runB { action pack; then action ship; }
	view both : StandardViewDefinitions::ActionFlowView {
		expose runA;
		expose runB;
	}
	view onlyA : StandardViewDefinitions::ActionFlowView {
		expose runA;
	}
}
`

// A move in one flow keeps the step with no name of a flow the file left alone drawn in the
// imported view, and writes nothing on its declaration, which would place it in every view.
func TestDrawioMovedNodeKeepsTheUnnamedStepOfAnUntouchedFlowDrawn(t *testing.T) {
	edited, imp, re := swimlaneRoundTripOf(t, unnamedStepOtherFlowModel, "W::both", cellNamed("W::runB::pack"), shifted(t, 40, 30))
	wantV, wantE := drawioCounts(edited)
	if v, e := drawioCounts(re); v != wantV || e != wantE {
		t.Errorf("W::both draws %d vertices and %d edges after the import, the file had %d and %d (notices %q)", v, e, wantV, wantE, imp.Notices)
	}
	for _, e := range imp.Edits {
		if e.Kind == view.DrawioEditLayout && e.FQN == "" {
			t.Errorf("a Layout is written on a declaration no name reaches: %+v", e)
		}
	}
}

// A node with no name nothing positions is drawn by the placed nodes round it in a view placing
// others: between the steps before and after it, by the one side it has, or under its siblings,
// over no other step and inside the frame of its flow.
func TestDrawioUnnamedNodesOfAPlacedViewAreDrawn(t *testing.T) {
	for name, body := range map[string]string{
		"between": "action load; then action; then action weld;",
		"chain":   "action load; then action; then action; then action weld;",
		"first":   "first start; then action; then action load; then action weld;",
		"last":    "action load; then action weld; then action;",
		"alone":   "action load; then action weld; action;",
		"pair":    "action load; then action weld; action; then action;",
		"nested":  "action load; action group { first load; then action; }",
	} {
		t.Run(name, func(t *testing.T) {
			model := "package W {\n\taction runA { " + body + " }\n\taction runB { action pack; then action ship; }\n" +
				"\tview both : StandardViewDefinitions::ActionFlowView { expose runA; expose runB; }\n}\n"
			edited, imp, re := swimlaneRoundTripOf(t, model, "W::both", cellNamed("W::runB::pack"), shifted(t, 40, 30))
			wantV, wantE := drawioCounts(edited)
			if v, e := drawioCounts(re); v != wantV || e != wantE {
				t.Errorf("W::both draws %d vertices and %d edges after the import, the file had %d and %d (notices %q)", v, e, wantV, wantE, imp.Notices)
			}
			var boxes []view.DrawioBox
			for i := range re.Cells {
				c := &re.Cells[i]
				if !c.Vertex || c.Relative || re.Cell(c.Parent) == nil || re.Cell(c.Parent).FQN != "W::runA" {
					continue
				}
				if flow := re.Cell(c.Parent).Geometry; c.Geometry.X < flow.X || c.Geometry.Y < flow.Y ||
					c.Geometry.X+c.Geometry.Width > flow.X+flow.Width || c.Geometry.Y+c.Geometry.Height > flow.Y+flow.Height {
					t.Errorf("%q at %+v is drawn outside its flow at %+v", c.Label, c.Geometry, flow)
				}
				for _, other := range boxes {
					if c.Geometry.X < other.X+other.Width && other.X < c.Geometry.X+c.Geometry.Width &&
						c.Geometry.Y < other.Y+other.Height && other.Y < c.Geometry.Y+c.Geometry.Height {
						t.Errorf("%q at %+v is drawn over a step at %+v", c.Label, c.Geometry, other)
					}
				}
				boxes = append(boxes, c.Geometry)
			}
			if name != "between" {
				return
			}
			load, weld := cellNamed("W::runA::load")(re).Geometry, cellNamed("W::runA::weld")(re).Geometry
			step := drawioFirst(re, func(c *view.DrawioCell) bool { return c.Vertex && c.FQN == "" && c.Label == "action" }).Geometry
			if mid := step.Y + step.Height/2; mid <= load.Y+load.Height/2 || mid >= weld.Y+weld.Height/2 {
				t.Errorf("the step with no name is drawn at %+v, not between load at %+v and weld at %+v", step, load, weld)
			}
		})
	}
}

// The import says of each node with no name it left unplaced what the view then does with it:
// a step its neighbours place stays drawn, and a body of a loop, with the steps in it, does not.
func TestDrawioImportSaysWhichUnnamedNodesTheViewLeavesUndrawn(t *testing.T) {
	const drawn, undrawn = "draws it by the placed nodes round it", "leaves it undrawn"
	for name, c := range map[string]struct {
		body string
		gone bool
	}{
		"step":          {"action load; then action; then action weld;", false},
		"loop body":     {"attribute n : ScalarValues::Integer = 0; action load; action wait while n < 3 { action poll; } succession first load then wait;", true},
		"step and body": {"attribute n : ScalarValues::Integer = 0; action load; then action; then action wait while n < 3 { action poll; }", true},
	} {
		t.Run(name, func(t *testing.T) {
			model := "package W {\n\taction def Monitor { " + c.body + " }\n\tpart def Plant { part sensor { perform Monitor::load; } }\n" +
				"\tview flow : StandardViewDefinitions::ActionFlowView { expose Monitor; render Views::asInterconnectionDiagram; }\n}\n"
			edited, imp, re := swimlaneRoundTripOf(t, model, "W::flow", cellNamed("W::Monitor"), shifted(t, 40, 30))
			gone, kept := 0, 0
			for i := range edited.Cells {
				was := &edited.Cells[i]
				switch {
				case !was.Vertex || was.Relative || was.FQN != "":
				case re.Cell(was.ID) == nil:
					gone++
				case was.Label == "action":
					kept++
				}
			}
			said := map[string]bool{}
			for _, notice := range imp.Notices {
				said[drawn] = said[drawn] || strings.Contains(notice, drawn)
				said[undrawn] = said[undrawn] || strings.Contains(notice, undrawn)
			}
			if (gone > 0) != c.gone || said[undrawn] != (gone > 0) || said[drawn] != (kept > 0) {
				t.Errorf("%d nodes with no name are gone and %d steps kept after the import, which says %q", gone, kept, imp.Notices)
			}
		})
	}
}
