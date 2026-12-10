package edit

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

const specializedCasesModel = `package T {
	private import OpenSysMLRenderings::*;
	use case def Base { subject s; actor driver; }
	use case def Trip :> Base;
	view parts : CaseView {
		expose Base; expose Trip;
	}
}
`

// apartEdits are the edits of a definition's member and of a specialization's node of it, of
// kind, each as set leaves it.
func apartEdits(kind view.DrawioEditKind, general, special func(*view.DrawioEdit)) []view.DrawioEdit {
	copies := []view.DrawioCopy{{FQN: "T::Base::driver"}, {FQN: "T::Trip::driver", Declared: "T::Base::driver"}}
	edits := []view.DrawioEdit{
		{Kind: kind, FQN: "T::Base::driver", Copies: copies},
		{Kind: kind, FQN: "T::Trip::driver", Declared: "T::Base::driver", Copies: copies},
	}
	general(&edits[0])
	special(&edits[1])
	return edits
}

// placedAt sets the Layout of an edit.
func placedAt(x, y float64) func(*view.DrawioEdit) {
	return func(e *view.DrawioEdit) { e.Layout = at(x, y) }
}

// One import stating a Layout for a definition's member and another for a specialization's node
// of it writes a Layout about each, in either order.
func TestDrawioImportStatesADefinitionsMemberAndASpecializationsApart(t *testing.T) {
	for name, reversed := range map[string]bool{"the definition's first": false, "the specialization's first": true} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := drawioModel(t, specializedModel, "T::parts")
			edits := apartEdits(view.DrawioEditLayout, placedAt(410, 220), placedAt(630, 240))
			if reversed {
				edits[0], edits[1] = edits[1], edits[0]
			}
			res, err := Apply(m, DrawioOperations(&view.DrawioImport{View: "T::parts", Edits: edits}, false))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"about T::Base::driver { x = 410; y = 220; }", "about T::Trip::driver { x = 630; y = 240; }"} {
				if strings.Count(string(res.Content), want) != 1 {
					t.Errorf("want %q once in:\n%s", want, res.Content)
				}
			}
		})
	}
}

// A file moving a specialization's node of a member in a view placing nothing imports with the
// places of both nodes, and the view then exports a file that imports with no change.
func TestDrawioMovedSpecializationsNodeRoundTrips(t *testing.T) {
	m, rendering, options := drawioModel(t, specializedModel, "T::parts")
	document, exported := drawioExport(t, rendering, options)
	cell := memberUnder("T::Base::driver", "T::Trip")(exported)
	if cell == nil {
		t.Fatal("the export draws no driver under Trip")
	}
	edited, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, shifted(t, 40, 30)(document, cell.ID))
	res, err := Apply(m, DrawioOperations(imp, false))
	if err != nil {
		t.Fatalf("apply %+v: %v", imp.Edits, err)
	}
	content := string(res.Content)
	if !strings.Contains(content, "about T::Base::driver {") || !strings.Contains(content, "about T::Trip::driver {") {
		t.Fatalf("want a Layout about each of T::Base::driver and T::Trip::driver in:\n%s", content)
	}
	_, redrawn, reoptions := drawioModel(t, content, "T::parts")
	again, re := drawioExport(t, redrawn, reoptions)
	for i := range edited.Cells {
		was := &edited.Cells[i]
		if !was.Vertex || was.Relative || was.FQN == "" {
			continue
		}
		if now := re.Cell(was.ID); now == nil || now.FQN != was.FQN || !drawioSameBox(was.Geometry, now.Geometry) {
			t.Errorf("%s %s: the file shows it at %+v, re-exported as %+v", was.ID, was.FQN, was.Geometry, now)
		}
	}
	if _, imp := drawioImport(t, drawioImporter(t, redrawn, reoptions), redrawn.View, again); len(imp.Edits)+len(imp.Unmatched)+len(imp.Deleted)+len(imp.Unknown)+len(imp.Notices) != 0 {
		t.Errorf("the export imports again as %+v, want no change", imp)
	}
}

// What else one import states apart for a definition's member and a specialization's node of it
// is refused: a Style or a Route for each, and a Layout for one with a clear for the other.
func TestDrawioImportRefusesWhatElseIsStatedApartForASpecialization(t *testing.T) {
	filled := func(fill string) func(*view.DrawioEdit) {
		return func(e *view.DrawioEdit) { e.Style = &semantics.Style{Fill: fill} }
	}
	routed := func(x float64) func(*view.DrawioEdit) {
		return func(e *view.DrawioEdit) { e.Route = &semantics.Route{Points: []semantics.Waypoint{{X: x, Y: 5}}} }
	}
	for _, c := range []struct {
		name, model, what string
		edits             []view.DrawioEdit
	}{
		{"styles", specializedModel, "Style", apartEdits(view.DrawioEditStyle, filled("#FF0000"), filled("#0000FF"))},
		{"routes", specializedCasesModel, "Route", apartEdits(view.DrawioEditRoute, routed(1), routed(9))},
		{"a Layout and a clear", specializedModel, "Layout", apartEdits(view.DrawioEditLayout, placedAt(410, 220), func(*view.DrawioEdit) {})},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, _, _ := drawioModel(t, c.model, "T::parts")
			_, err := Apply(m, DrawioOperations(&view.DrawioImport{View: "T::parts", Edits: c.edits}, false))
			want := "one " + c.what + " in T::parts is about T::Base::driver and T::Trip::driver; edit them alike"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("got %v, want a refusal saying %q", err, want)
			}
		})
	}
}

// Two edits of one import giving one node different Layouts are not refused: the later stands, as
// it did before a definition's member and a specialization's node could be stated apart.
func TestDrawioImportOfTwoLayoutsForOneNodeKeepsTheLater(t *testing.T) {
	for _, fqn := range []string{"T::Base::driver", "T::Trip::driver"} {
		t.Run(fqn, func(t *testing.T) {
			m, _, _ := drawioModel(t, specializedModel, "T::parts")
			edits := []view.DrawioEdit{
				{Kind: view.DrawioEditLayout, FQN: fqn, Layout: at(410, 220)},
				{Kind: view.DrawioEditLayout, FQN: fqn, Layout: at(630, 240)},
			}
			res, err := Apply(m, DrawioOperations(&view.DrawioImport{View: "T::parts", Edits: edits}, false))
			if err != nil {
				t.Fatal(err)
			}
			content := string(res.Content)
			if strings.Count(content, "about "+fqn+" { x = 630; y = 240; }") != 1 || strings.Contains(content, "x = 410") {
				t.Errorf("want only the later Layout about %s in:\n%s", fqn, content)
			}
		})
	}
}

const chainedModel = `package T {
	part def Tank { attribute level; }
	part def Plant { part tank : Tank; }
	part def Site { part plant : Plant; }
	part site2 : Site;
	view parts { expose Tank; expose Plant; expose Site; expose site2; }
}
`

const specializedFlowsModel = `package F {
	part def Base { part driver; part seat; }
	part def Trip :> Base { part redefines driver; }
	part def Leaf :> Trip;
	action def Run { action load; then action weld; }
	action def Fast :> Run;
	state def M { entry; then off; state off; transition off then on; state on; }
	state def N :> M;
	view parts { expose Base; expose Trip; expose Leaf; }
	view control : StandardViewDefinitions::ActionFlowView { expose Run; expose Fast; }
	view modes : StandardViewDefinitions::StateTransitionView { expose M; expose N; }
}
`

// everyMoveKeepsEveryPlace moves each node of the view in turn, in a view placing nothing, and
// requires the model the import writes to draw every node where the file shows it.
func everyMoveKeepsEveryPlace(t *testing.T, model, viewName string, inline bool) {
	t.Helper()
	_, rendering, options := drawioModel(t, model, viewName)
	_, exported := drawioExport(t, rendering, options)
	for i := range exported.Cells {
		id := exported.Cells[i].ID
		if !exported.Cells[i].Vertex || exported.Cells[i].Relative || exported.Cells[i].FQN == "" {
			continue
		}
		t.Run(id+" "+exported.Cells[i].FQN, func(t *testing.T) {
			m, rendering, options := drawioModel(t, model, viewName)
			document, _ := drawioExport(t, rendering, options)
			edited, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, shifted(t, 40, 30)(document, id))
			res, err := Apply(m, DrawioOperations(imp, inline))
			if err != nil {
				t.Fatalf("apply %+v: %v", imp.Edits, err)
			}
			_, redrawn, reoptions := drawioModel(t, string(res.Content), viewName)
			_, re := drawioExport(t, redrawn, reoptions)
			for i := range edited.Cells {
				was := &edited.Cells[i]
				if !was.Vertex || was.Relative || was.FQN == "" {
					continue
				}
				if now := re.Cell(was.ID); now == nil || now.FQN != was.FQN || !drawioSameBox(was.Geometry, now.Geometry) {
					t.Errorf("%s %s: the file shows it at %+v, re-exported as %+v", was.ID, was.FQN, was.Geometry, now)
				}
			}
		})
	}
}

// A part inherited through two owners keeps its member's place apart from the nearer owner's.
func TestDrawioMoveKeepsAMembersPlaceUnderEachDepthOfInheritingParts(t *testing.T) {
	everyMoveKeepsEveryPlace(t, chainedModel, "T::parts", false)
}

// A specializing definition's nodes keep their places beside the general's, inline too.
func TestDrawioMoveKeepsASpecializingDefinitionsPlaces(t *testing.T) {
	for _, viewName := range []string{"F::parts", "F::control", "F::modes"} {
		for _, inline := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/inline=%v", viewName, inline), func(t *testing.T) {
				everyMoveKeepsEveryPlace(t, specializedFlowsModel, viewName, inline)
			})
		}
	}
}

const subsettingModel = `package T {
	part def Tank { attribute level; }
	part def Plant { part tank : Tank; part spare : Tank; part 'my tank' :> tank; }
	view parts { expose Plant; expose Tank; }
}
`

// A member drawn under a part subsetting the one that inherits it keeps its place with the rest.
func TestDrawioMoveKeepsAMembersPlaceUnderASubsettingPart(t *testing.T) {
	everyMoveKeepsEveryPlace(t, subsettingModel, "T::parts", false)
}

// Unchanged: an inline import that must state a member under several parts inheriting it is refused
// whole, at any depth of inherited parts and under a subsetting part.
func TestDrawioInlineImportOfInheritedMembersStaysRefused(t *testing.T) {
	for _, c := range []struct{ name, model, moved, want string }{
		{"a part inherited through an inherited part", chainedModel, "T::site2", "T::Site::plant and T::site2::plant are a member their owners inherit, declared elsewhere; state a Layout about each in the body of a view"},
		{"a part two parts inherit", chainedModel, "T::Site", "T::Plant::tank and T::Site::plant::tank and T::site2::plant::tank are a member their owners inherit"},
		{"a subsetting part", subsettingModel, "T::Plant", "T::Plant::'my tank'::level and T::Plant::spare::level and T::Plant::tank::level and T::Tank::level are a member their owners inherit"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, rendering, options := drawioModel(t, c.model, "T::parts")
			document, exported := drawioExport(t, rendering, options)
			cell := cellNamed(c.moved)(exported)
			if cell == nil {
				t.Fatalf("the export draws no %s", c.moved)
			}
			_, imp := drawioImport(t, drawioImporter(t, rendering, options), rendering.View, shifted(t, 40, 30)(document, cell.ID))
			res, err := ImportDrawio(imp, true, func(ops []Operation) (*Result, error) { return Apply(m, ops) })
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("inline import: %v, result %v, want a refusal saying %q", err, res, c.want)
			}
		})
	}
}

// A fold the view states about one inheriting part's node of a member is that node's alone: the
// member's other nodes keep the places the file shows and the fold stays.
func TestDrawioMoveKeepsEveryPlaceBesideAFoldOfAnInheritedMember(t *testing.T) {
	for _, about := range []string{"Plant::tank::level", "Plant::spare::level", "Tank::level", "Plant::tank"} {
		t.Run(about, func(t *testing.T) {
			model := strings.Replace(twoTreesModel, "expose Pump;", "expose Pump; metadata DiagramLayout::Layout about "+about+" { collapsed = true; }", 1)
			everyMoveKeepsEveryPlace(t, model, "T::parts", false)
		})
	}
}
