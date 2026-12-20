package model

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/edit"
)

// recordedBeside is a workspace over a warm cache holding base.sysml and
// user.sysml as their records, with the named one opened in an editor.
func recordedBeside(t *testing.T, open string, content []byte) *Workspace {
	t.Helper()
	cache, _ := recordCache(t)
	ws := NewWorkspace(WithRecordCache(cache))
	ws.OpenAll(hydrateInputs())
	ws.Open(open, content, 2)
	for _, in := range hydrateInputs() {
		if in.Name != open && !ws.Recorded(in.Name) {
			t.Fatalf("%s is not held as its record: the fixture is vacuous", in.Name)
		}
	}
	return ws
}

// An edit is judged in an index of every other workspace document, a recorded
// one included: its tree is read, so it is hydrated rather than indexed without one.
func TestApplyEditBesideARecordedDocument(t *testing.T) {
	ws := recordedBeside(t, "base.sysml", hydrateBase)
	result, version, ok, err := ws.ApplyEdit("base.sysml",
		[]edit.Operation{edit.AddMember("Hull", "part", "spare")}, nil)
	if err != nil || !ok {
		t.Fatalf("ApplyEdit beside a recorded document: ok %v, err %v", ok, err)
	}
	if version != 2 || len(result.Documents) != 1 {
		t.Fatalf("version %d, %d documents rewritten; want version 2 and base.sysml alone", version, len(result.Documents))
	}
	if got := string(result.Documents[0].Content); !strings.Contains(got, "part spare") {
		t.Fatalf("the edit wrote %q, with no part spare", got)
	}
}

// A rename follows the references a recorded document writes, which only its tree holds.
func TestApplyEditRenamesReferencesInARecordedDocument(t *testing.T) {
	ws := recordedBeside(t, "base.sysml", hydrateBase)
	result, _, ok, err := ws.ApplyEdit("base.sysml", []edit.Operation{edit.Rename("Hull::Panel", "Array")}, nil)
	if err != nil || !ok {
		t.Fatalf("rename beside a recorded document: ok %v, err %v", ok, err)
	}
	if len(result.Documents) != 2 || result.Documents[1].Name != "user.sysml" {
		t.Fatalf("the rename rewrote %d documents; want base.sysml and user.sysml", len(result.Documents))
	}
	if got := string(result.Documents[1].Content); !strings.Contains(got, "part p : Array;") {
		t.Fatalf("user.sysml reads %q after the rename, still naming Panel", got)
	}
}

// The edited document may itself be held as its record: one read from disk and never opened.
func TestApplyEditOfARecordedDocument(t *testing.T) {
	cache, _ := recordCache(t)
	ws := NewWorkspace(WithRecordCache(cache))
	ws.OpenAll(hydrateInputs())
	if !ws.Recorded("base.sysml") {
		t.Fatal("base.sysml is not held as its record: the fixture is vacuous")
	}
	result, version, ok, err := ws.ApplyEdit("base.sysml", []edit.Operation{edit.AddMember("Hull", "part", "spare")}, nil)
	if err != nil || !ok {
		t.Fatalf("ApplyEdit of a recorded document: ok %v, err %v", ok, err)
	}
	if got := string(result.Documents[0].Content); version != 1 || !strings.Contains(got, "part spare") {
		t.Fatalf("version %d, content %q; want version 1 and a part spare", version, got)
	}
}
