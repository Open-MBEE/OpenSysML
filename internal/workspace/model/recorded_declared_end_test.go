package model

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// A connection definition loaded from an interface record hides the library ends its declared
// ends redefine by position, as the parsed one does.
func TestRecordedDeclaredEndHidesTheLibraryEndAsTheParsedOneDoes(t *testing.T) {
	src := []byte(`package Wires {
	part def W;
	connection def C { end a : W; end b : W; }
	interface def I { end p; end q; }
}
`)
	loaded := NewWorkspace()
	loaded.OpenAll([]Input{{Name: "wires.sysml", Content: src, Version: 1}})
	loaded.DiagnosticsAll([]string{"wires.sysml"})
	rec, err := loaded.InterfaceRecord("wires.sysml")
	if err != nil {
		t.Fatal(err)
	}
	recorded := NewWorkspace()
	if err := recorded.OpenRecorded(rec, src); err != nil {
		t.Fatal(err)
	}
	members := func(ws *Workspace, fqn string, wantRecorded bool) []string {
		matches := ws.index.LookupQualified(fqn)
		if len(matches) != 1 || matches[0].Recorded() != wantRecorded {
			t.Fatalf("%s: %d matching symbols recorded %t, want 1", fqn, len(matches), wantRecorded)
		}
		var names []string
		for _, member := range ws.model.MembersOf(matches[0]) {
			names = append(names, symbols.MemberName(member))
		}
		return names
	}
	for _, tc := range []struct {
		fqn  string
		ends bool
	}{{"Wires::C", false}, {"Wires::I", true}} {
		parsed, rec := members(loaded, tc.fqn, false), members(recorded, tc.fqn, true)
		for _, name := range []string{"source", "target"} {
			if got := slices.Contains(parsed, name); got != tc.ends {
				t.Errorf("parsed %s has %s = %t, want %t", tc.fqn, name, got, tc.ends)
			}
			if got := slices.Contains(rec, name); got != tc.ends {
				t.Errorf("recorded %s has %s = %t, want %t", tc.fqn, name, got, tc.ends)
			}
		}
	}
}
