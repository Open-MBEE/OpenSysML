package model

import (
	"reflect"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

var (
	layoutMachine = []byte(`package Machines {
	state def Controller {
		entry; then idle;
		state idle;
		state busy;
		transition idle then busy;
	}
}
`)
	layoutViews = []byte(`package MachineViews {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;
	state controller : Machines::Controller;
	part unrelated;
	view controllerView : StateTransitionView {
		expose controller;
		metadata Layout about Machines::Controller::busy { x = 15; y = 25; }
		metadata Layout about unrelated { x = 1; y = 2; }
	}
}
`)
)

// A view draws from the trees of what it exposes, so a document placing elements reports
// the same whether the definition drawn is loaded or held as its interface record.
func TestLayoutDiagnosticsAreTheSameOverARecordedDefinition(t *testing.T) {
	cache, err := libs.NewCacheIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cold := NewWorkspace(WithRecordCache(cache))
	cold.OpenAll([]Input{
		{Name: "machine.sysml", Content: layoutMachine, Version: 1},
		{Name: "views.sysml", Content: layoutViews, Version: 1},
	})
	want := messagesOf(cold.DiagnosticsAll([]string{"machine.sysml", "views.sysml"})[1])
	if len(want) != 1 {
		t.Fatalf("views.sysml reports %v over loaded documents, want the one unplaced Layout", want)
	}
	analyses := map[string]func(*Workspace) []string{
		"alone":   func(ws *Workspace) []string { return messagesOf(ws.Diagnostics("views.sysml")) },
		"batched": func(ws *Workspace) []string { return messagesOf(ws.DiagnosticsAll([]string{"views.sysml"})[0]) },
	}
	for name, analyze := range analyses {
		t.Run(name, func(t *testing.T) {
			warm := NewWorkspace(WithRecordCache(cache))
			warm.Open("views.sysml", layoutViews, 1)
			warm.SetOnDisk("machine.sysml", layoutMachine)
			if !warm.Recorded("machine.sysml") {
				t.Fatal("machine.sysml is not held as its record: the fixture is vacuous")
			}
			if got := analyze(warm); !reflect.DeepEqual(got, want) {
				t.Errorf("views.sysml reports %v over a recorded machine.sysml, want %v", got, want)
			}
		})
	}
}
