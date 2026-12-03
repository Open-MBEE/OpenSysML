package edit

import (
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
