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

const inheritedPartsModel = `package T {
	part def Chassis { attribute mass; }
	part def Vehicle { part chassis : Chassis; }
	part fleetCar : Vehicle;
	part def Pump { part rotor; }
	view parts {
		expose Vehicle; expose Chassis; expose fleetCar; expose Pump;
	}
}
`

const specializedModel = `package T {
	part def Base { part driver; }
	part def Trip :> Base;
	part def Commute :> Base;
	view parts {
		expose Base; expose Trip; expose Commute;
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

// memberUnder picks the node drawn of the member fqn under the node of owner.
func memberUnder(fqn, owner string) func(*view.DrawioFile) *view.DrawioCell {
	return func(f *view.DrawioFile) *view.DrawioCell {
		return drawioFirst(f, func(c *view.DrawioCell) bool {
			under := f.Cell(c.Parent)
			return c.FQN == fqn && under != nil && under.FQN == owner
		})
	}
}

// A node moved in a view placing nothing keeps every root drawn where the file shows it, each
// node of a member under its declaring owner and its inheritors included, whichever one moved.
func TestDrawioMovedNodeKeepsTheOtherRootsOfAViewPlacingNothing(t *testing.T) {
	for name, c := range map[string]struct {
		model, view string
		moved       func(*view.DrawioFile) *view.DrawioCell
	}{
		"flows":                              {twoFlowsModel, "F::control", cellNamed("F::runA::load")},
		"trees":                              {twoTreesModel, "T::parts", cellNamed("T::Pump::rotor")},
		"member of an inheriting part moved": {twoTreesModel, "T::parts", memberUnder("T::Tank::level", "T::Plant::tank")},
		"part inheriting a part":             {inheritedPartsModel, "T::parts", cellNamed("T::Pump::rotor")},
		"member of a specialized definition moved":  {specializedModel, "T::parts", memberUnder("T::Base::driver", "T::Base")},
		"member of a specializing definition moved": {specializedModel, "T::parts", memberUnder("T::Base::driver", "T::Trip")},
		"nested": {nestedViewModel, "V::whole", cellNamed("V::Pump::rotor")},
	} {
		t.Run(name, func(t *testing.T) {
			edited, imp, re := swimlaneRoundTripOf(t, c.model, c.view, c.moved, shifted(t, 40, 30))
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

// An import stating a member's place under a part inheriting it and its place under its
// declaring owner writes a Layout about each, the second beside the first and not over it.
func TestDrawioImportStatesAMembersLayoutBesideItsInheritingParts(t *testing.T) {
	m, _, _ := drawioModel(t, twoTreesModel, "T::parts")
	copies := []view.DrawioCopy{{FQN: "T::Tank::level"}, {FQN: "T::Plant::spare::level", Declared: "T::Tank::level"}}
	res, err := Apply(m, DrawioOperations(&view.DrawioImport{View: "T::parts", Edits: []view.DrawioEdit{
		{Kind: view.DrawioEditLayout, FQN: "T::Plant::spare::level", Declared: "T::Tank::level", Copies: copies, Layout: at(10, 20)},
		{Kind: view.DrawioEditLayout, FQN: "T::Tank::level", Copies: copies, Layout: at(30, 40)},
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

// An inline import states the Layout of a member under each part inheriting it in the view's
// body, beside the one in the member's declaration, and writes the move the file made inline.
func TestDrawioInlineImportPlacesAMemberPerInheritingPart(t *testing.T) {
	m, rendering, options := drawioModel(t, twoTreesModel, "T::parts")
	document, exported := drawioExport(t, rendering, options)
	cell := cellNamed("T::Pump::rotor")(exported)
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, shifted(t, 40, 30)(document, cell.ID))
	res, err := ImportDrawio(imp, true, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	if err != nil {
		t.Fatalf("inline import: %v", err)
	}
	content := string(res.Content)
	for _, want := range []string{
		"attribute level {\n\t\t@DiagramLayout::Layout { x = 426; y = 142;",
		"about T::Plant::tank::level { x = 82; y = 234;",
		"about T::Plant::spare::level { x = 246; y = 234;",
		"part rotor {\n\t\t@DiagramLayout::Layout { x = 106; y = 475;",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("the edited model states no %q:\n%s", want, content)
		}
	}
}

// An inline import of a member dragged under a part inheriting it is refused whole, naming the
// nodes to state in a view's body, where the same file imports with every place kept.
func TestDrawioInlineImportOfAMemberDraggedUnderAnInheritingPartIsRefused(t *testing.T) {
	m, rendering, options := drawioModel(t, twoTreesModel, "T::parts")
	document, exported := drawioExport(t, rendering, options)
	cell := memberUnder("T::Tank::level", "T::Plant::tank")(exported)
	if cell == nil {
		t.Fatal("the export draws no level under Plant::tank")
	}
	_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, shifted(t, 40, 30)(document, cell.ID))
	res, err := ImportDrawio(imp, true, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
	const want = "T::Plant::spare::level and T::Plant::tank::level and T::Tank::level are a member their owners inherit, declared elsewhere; state a Layout about each in the body of a view"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("inline import: %v, result %v, want a refusal saying %q", err, res, want)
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

// An unnamed node of a view placing others is drawn between the steps round it, by its one side
// or under its siblings, over no other step and inside the frame of its flow.
func TestDrawioUnnamedNodesOfAPlacedViewAreDrawn(t *testing.T) {
	for name, body := range map[string]string{
		"between":          "action load; then action; then action weld;",
		"chain":            "action load; then action; then action; then action weld;",
		"first":            "first start; then action; then action load; then action weld;",
		"last":             "action load; then action weld; then action;",
		"alone":            "action load; then action weld; action;",
		"pair":             "action load; then action weld; action; then action;",
		"nested":           "action load; action group { first load; then action; }",
		"linked and alone": "action load; then action; action;",
		"alone and linked": "action; action load; then action weld; then action;",
		"two and a chain":  "action; action; action load; then action weld; then action; then action;",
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
