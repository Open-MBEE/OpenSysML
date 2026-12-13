package model

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/edit"
)

const readingModel = `package Machines {
	state def Ops {
		entry; then idle;
		state idle; // the machine's rest
		state busy; /* a comment, not a note */
		transition first idle then busy;
	}
}
package MachineViews {
	private import StandardViewDefinitions::*;
	view opsView : StateTransitionView { expose Machines::Ops; }
}
`

// A reading answers for one generation of the documents: the rendering, the
// detached model and the declarations it hands out are of the same documents,
// and an edit moves the workspace to a generation the reading's model is not of.
func TestReadingIsOfOneGeneration(t *testing.T) {
	ws := openDoc(t, "m.sysml", readingModel)
	before := ws.Generation()
	var rt *Detached
	err := ws.Read(func(r *Reading) error {
		if r.Generation() != before {
			t.Errorf("reading is of generation %d, want %d", r.Generation(), before)
		}
		rendering, snapshot, err := r.RenderView("m.sysml", "MachineViews::opsView")
		if err != nil {
			return err
		}
		if snapshot.Rendered.Version != 1 || rendering == nil {
			t.Errorf("rendering of version %d, want 1", snapshot.Rendered.Version)
		}
		if rt, err = r.Detach(); err != nil {
			return err
		}
		if rt.Generation() != r.Generation() {
			t.Errorf("detached model of generation %d, reading of %d", rt.Generation(), r.Generation())
		}
		target := r.Declared("m.sysml", "Machines::Ops")
		if target == nil {
			t.Fatal("Machines::Ops not declared")
		}
		if got, want := r.Dependencies(target), rt.Dependencies(rt.Declared("m.sysml", "Machines::Ops")); !reflect.DeepEqual(got, want) {
			t.Errorf("reading and runtime disagree on what Machines::Ops reads:\n%v\n%v", got, want)
		}
		if deps := r.Dependencies(target); len(deps) == 0 || deps[0].Text != r.DeclarationText(target) || !strings.HasSuffix(deps[0].Text, "}") {
			t.Errorf("the target's dependency text = %q, want its declaration less the trivia after it", deps)
		}
		if got := r.DeclarationText(r.Declared("m.sysml", "Machines::Ops::idle")); got != "state idle;" {
			t.Errorf("idle's declaration text = %q, want it cut before the note after it", got)
		}
		if got := r.DeclarationText(r.Declared("m.sysml", "Machines::Ops::busy")); got != "state busy;" {
			t.Errorf("busy's declaration text = %q, want it cut before the comment after it", got)
		}
		if r.DeclaredView("m.sysml", "MachineViews::opsView") == nil {
			t.Error("MachineViews::opsView not declared as a view")
		}
		if r.DeclaredView("m.sysml", "#state") != nil {
			t.Error("a pseudo-view is declared")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if ws.Generation() != before {
		t.Errorf("reading moved the workspace from generation %d to %d", before, ws.Generation())
	}

	// An edit of the same length leaves every span where it was; the generation
	// still tells the documents apart.
	ws.Update("m.sysml", []byte(strings.Replace(readingModel, "state busy;", "state lazy;", 1)), 2)
	if ws.Generation() == rt.Generation() {
		t.Errorf("the workspace is still at the detached model's generation %d after an edit", rt.Generation())
	}
	if v, _ := rt.Version("m.sysml"); v != 1 {
		t.Errorf("detached model is of version %d after the edit, want 1", v)
	}
}

// A supposed text is read and edited as the document's own, by that reading alone: afterwards the
// workspace holds the snapshot it held, and what the text declared is gone from it.
func TestSupposingReadsATextTheWorkspaceDoesNotKeep(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("a.sysml", []byte(" \n"), 3)
	ws.Open("b.sysml", []byte("part def Engine;\n"), 1)
	held := ws.Document("a.sysml")

	var edited *EditResult
	err := ws.Supposing(held, []byte("package P {\n}\n"), func(r *Reading) error {
		if got := r.Declared("a.sysml", "P"); got == nil {
			t.Error("the supposed package is not declared in the reading")
		}
		op := edit.AddMember("P", "part", "engine")
		op.Type = "Engine"
		result, version, ok, err := r.ApplyEdit("a.sysml", []edit.Operation{op}, nil)
		if !ok || version != 3 {
			t.Errorf("ApplyEdit: ok %v at version %d, want the held version 3", ok, version)
		}
		edited = result
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(edited.Documents[0].Content); !strings.Contains(got, "part engine : Engine;") || string(edited.Documents[0].Original) != "package P {\n}\n" {
		t.Errorf("edit of the supposed text = %q from %q", got, edited.Documents[0].Original)
	}
	if ws.Document("a.sysml") != held {
		t.Error("the workspace holds another snapshot of the document than before")
	}
	if err := ws.Read(func(r *Reading) error {
		if got := r.Declared("a.sysml", "P"); got != nil {
			t.Errorf("the supposed package is still declared: %v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ws.ApplyEdit("a.sysml", []edit.Operation{edit.AddMember("P", "part", "engine")}, []*Document{held}); err == nil {
		t.Error("an edit of the supposed package is applied to the workspace")
	} else if stale := (*StaleError)(nil); errors.As(err, &stale) {
		t.Errorf("the held snapshot reads as replaced: %v", err)
	}
	ws.Update("a.sysml", []byte("part def Typed;\n"), 4)
	stale := (*StaleError)(nil)
	if err := ws.Supposing(held, nil, func(*Reading) error { t.Error("fn ran"); return nil }); !errors.As(err, &stale) {
		t.Errorf("a document replaced since is supposed: %v", err)
	}
}
