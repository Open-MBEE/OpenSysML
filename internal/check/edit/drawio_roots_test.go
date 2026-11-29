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

// A node moved in a view placing nothing keeps every root the file shows drawn where the file
// shows it, a member drawn under its declaring owner and under each inheritor included.
func TestDrawioMovedNodeKeepsTheOtherRootsOfAViewPlacingNothing(t *testing.T) {
	for name, c := range map[string]struct{ model, view, moved string }{
		"flows": {twoFlowsModel, "F::control", "F::runA::load"},
		"trees": {twoTreesModel, "T::parts", "T::Pump::rotor"},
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
