package lsp

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A statement about one case's role and a namesake case's, written by a shorter name that
// ends the first's, is about two: a drag through the first is refused.
func TestApplyModelEditThroughOneCaseOfAStatementAboutItsNamesake(t *testing.T) {
	const src = `package Trips {
	use case def Base {
		subject s;
		actor driver;
	}
	use case def Trip :> Base;
}
package Other {
	use case def Trip :> Trips::Base;
}
package Views {
	private import OpenSysMLRenderings::*;
	private import Other::Trip;
	view both : CaseView {
		expose Trips::Trip; expose Other::Trip;
		metadata DiagramLayout::Layout about Trips::Trip::driver, Trip::driver { x = 10; y = 5; }
	}
}
`
	s, docURI := renderServer(t, "trips.sysml", src)
	drawn := render(t, s, docURI, "Views::both")
	out := applyModelEdit(t, s, docURI, drawn.Version,
		ModelEditOperation{Kind: EditSetLayout, Target: "Trips::Trip::driver", View: "Views::both", Layout: &ModelEditLayout{X: float(50), Y: float(5)}})
	if out.Edit != nil || len(out.Refused) != 1 || out.Refused[0].Failure != "shared-annotation" {
		t.Fatalf("result = %+v, want the drag refused as shared-annotation", out)
	}
	if message := out.Refused[0].Message; !strings.Contains(message, "is about Trip::driver as well as ") {
		t.Errorf("refusal = %q, want it to name Trip::driver", message)
	}
}

// A note about two cases' roles reached by its own declaration is edited whole: the edit
// goes through no one case, so it is not refused as shared.
func TestApplyModelEditOfADeclaredNoteAboutTwoCasesRoles(t *testing.T) {
	const note = `metadata DiagramLayout::Note about Trip::driver, Commute::driver { text = "drives"; x = 10; y = 5; }`
	src := strings.Replace(caseRoleModel(), "\t}\n}\n", "\t\t"+note+"\n\t}\n}\n", 1)
	s, docURI := renderServer(t, "trips.sysml", src)
	drawn := render(t, s, docURI, "Trips::trips")
	noteRange := spanToRange([]byte(src), source.Span{Offset: strings.Index(src, note), Len: len(note)})
	out := applyModelEdit(t, s, docURI, drawn.Version,
		ModelEditOperation{Kind: EditSetNote, Declaration: &noteRange, Note: &ModelEditNote{Text: "drives", X: 130, Y: 50}})
	if len(out.Refused) != 0 || out.Edit == nil {
		t.Fatalf("result = %+v, want the note moved", out)
	}
}

// A statement naming one case's role twice is about that case alone: an edit through it
// is applied, rewriting the statement.
func TestApplyModelEditThroughACaseOfAStatementRepeatingIt(t *testing.T) {
	src := caseRoleModel("Trip::driver, Trip::driver 10")
	s, docURI := renderServer(t, "trips.sysml", src)
	drawn := render(t, s, docURI, "Trips::trips")
	out := applyModelEdit(t, s, docURI, drawn.Version, dragTo(caseRoles(drawn, "driver")["Trip"], "Trips::trips", 50))
	if len(out.Refused) != 0 || out.Edit == nil {
		t.Fatalf("result = %+v, want the drag applied", out)
	}
}
