package edit

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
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
// shows it, a member drawn under its declaring owner and under each inheritor included.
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
				} else if !drawioSameBox(was.Geometry, again.Geometry) {
					t.Errorf("%s %s: the file shows it at %+v, re-exported at %+v", was.ID, was.FQN, was.Geometry, again.Geometry)
				}
			}
		})
	}
}

// A Layout stated about an element itself is written beside, not over, the one naming it as an
// inheriting owner's member.
func TestSetLayoutOfAMemberLeavesItsInheritorsLayout(t *testing.T) {
	m, _, _ := drawioModel(t, twoTreesModel, "T::parts")
	res, err := Apply(m, DrawioOperations(&view.DrawioImport{View: "T::parts", Edits: []view.DrawioEdit{
		{Kind: view.DrawioEditLayout, FQN: "T::Plant::spare::level", Layout: at(10, 20)},
		{Kind: view.DrawioEditLayout, FQN: "T::Tank::level", Layout: at(30, 40)},
	}}, false))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"about T::Plant::spare::level { x = 10; y = 20; }", "about T::Tank::level { x = 30; y = 40; }"} {
		if !strings.Contains(string(res.Content), want) {
			t.Errorf("the edited model states no Layout %q:\n%s", want, res.Content)
		}
	}
}

// An inline import states the Layout of a member its owner inherits, which no declaration of
// its own holds, in the view's body, and so writes the move the file made beside it.
func TestDrawioInlineImportStatesAnInheritedMembersLayoutInTheView(t *testing.T) {
	m, rendering, options := drawioModel(t, twoTreesModel, "T::parts")
	document, exported := drawioExport(t, rendering, options)
	cell := cellNamed("T::Pump::rotor")(exported)
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, shifted(t, 40, 30)(document, cell.ID))
	res, err := ImportDrawio(imp, true, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatalf("inline import: %v", err)
	}
	content := string(res.Content)
	if !strings.Contains(content, "about T::Plant::spare::level {") || !strings.Contains(content, "part rotor {\n\t\t@DiagramLayout::Layout { x = 106; y = 475;") {
		t.Errorf("the edited model states no Layout about the inherited member in the view, or none inline on the moved part:\n%s", content)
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
