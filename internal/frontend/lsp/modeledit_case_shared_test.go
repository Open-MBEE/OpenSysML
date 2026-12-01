package lsp

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A statement about one case's role and another case's of the same spelling is about two:
// a drag through the first is refused, however the second's name reads beside the first's.
func TestApplyModelEditThroughOneCaseOfAStatementAboutItsNamesake(t *testing.T) {
	const src = `package Trips {
	private import OpenSysMLRenderings::*;
	use case def Base {
		subject s;
		actor driver;
	}
	use case def Trip :> Base;
	package Other {
		private import OpenSysMLRenderings::*;
		use case def Trip :> Base;
		view both : CaseView {
			expose Trips::Trip; expose Trip;
			metadata DiagramLayout::Layout about Trips::Trip::driver, Trip::driver { x = 10; y = 5; }
		}
	}
}
`
	s, docURI := renderServer(t, "trips.sysml", src)
	drawn := render(t, s, docURI, "Trips::Other::both")
	out := applyModelEdit(t, s, docURI, drawn.Version,
		ModelEditOperation{Kind: EditSetLayout, Target: "Trips::Trip::driver", View: "Trips::Other::both", Layout: &ModelEditLayout{X: float(50), Y: float(5)}})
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
