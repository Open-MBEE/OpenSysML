//go:build !sysml_lsp_core

package lsp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

// Editing the performer, removing the view or closing the document ends a
// session, each saying why; shutting the server down ends them all.
func TestDebugSessionEnds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	start := func(t *testing.T, s *Server, docURI uri.URI) string {
		t.Helper()
		snap := mustDebug(t, s, MethodDebugStart, &debugStartParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
			View:         "MachineViews::opsView", Target: "Machines::Ops", Object: "Machines::Robot",
		})
		return snap.Session
	}
	lastEnd := func(t *testing.T, rec *debugRecorder, session string) *debugSnapshot {
		t.Helper()
		changed := rec.debugChanged()
		if len(changed) == 0 {
			t.Fatal("no debugChanged was sent")
		}
		last := changed[len(changed)-1]
		if last.Session != session || last.State != debugEnded {
			t.Fatalf("last debugChanged = %s, want %s ended", describe(last), session)
		}
		return last
	}

	t.Run("performer edited", func(t *testing.T) {
		s, docURI, rec := debugServer(t, "m.sysml", debugMachine)
		session := start(t, s, docURI)
		applyFullChange(ctx, s, uriToName(docURI), strings.Replace(debugMachine, "exhibit state ops : Ops;", "exhibit state ops : Ops;\n\t\tattribute id : Integer;", 1), 2)
		if reason := lastEnd(t, rec, session).Reason; !strings.Contains(reason, "Machines::Robot was edited") {
			t.Errorf("reason = %q", reason)
		}
	})
	t.Run("view removed", func(t *testing.T) {
		s, docURI, rec := debugServer(t, "m.sysml", debugMachine)
		session := start(t, s, docURI)
		applyFullChange(ctx, s, uriToName(docURI), strings.Replace(debugMachine, "view opsView : StateTransitionView { expose Machines::Ops; }", "", 1), 2)
		if reason := lastEnd(t, rec, session).Reason; !strings.Contains(reason, "MachineViews::opsView") {
			t.Errorf("reason = %q", reason)
		}
	})
	t.Run("view rewritten but still drawing the target", func(t *testing.T) {
		s, docURI, rec := debugServer(t, "m.sysml", debugMachine)
		session := start(t, s, docURI)
		applyFullChange(ctx, s, uriToName(docURI), strings.Replace(debugMachine, "{ expose Machines::Ops; }", "{ expose Machines::Ops; expose Machines::Robot; }", 1), 2)
		if reason := lastEnd(t, rec, session).Reason; !strings.Contains(reason, "MachineViews::opsView was edited") {
			t.Errorf("reason = %q", reason)
		}
	})
	t.Run("pseudo-view outlives edits around the target", func(t *testing.T) {
		s, docURI, rec := debugServer(t, "m.sysml", debugMachine)
		snap := mustDebug(t, s, MethodDebugStart, &debugStartParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "#state:Machines::Ops", Target: "Machines::Ops",
		})
		applyFullChange(ctx, s, uriToName(docURI), strings.Replace(debugMachine, "attribute def Halt;", "attribute def Halt;\n\tattribute def Resume;", 1), 2)
		changed := rec.debugChanged()
		if len(changed) != 1 || changed[0].Session != snap.Session || changed[0].State == debugEnded || changed[0].Version != 2 {
			t.Fatalf("debugChanged after an edit around a pseudo-view's target = %v", changed)
		}
		applyFullChange(ctx, s, uriToName(docURI), strings.Replace(debugMachine, "state elapsed;", "state elapsed;\n\t\t\tstate late;", 1), 3)
		if reason := lastEnd(t, rec, snap.Session).Reason; !strings.Contains(reason, "Machines::Ops was edited") {
			t.Errorf("reason = %q", reason)
		}
	})
	t.Run("document closed", func(t *testing.T) {
		s, docURI, rec := debugServer(t, "m.sysml", debugMachine)
		session := start(t, s, docURI)
		if err := s.DidClose(ctx, &protocol.DidCloseTextDocumentParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}}); err != nil {
			t.Fatal(err)
		}
		if reason := lastEnd(t, rec, session).Reason; !strings.Contains(reason, "closed") {
			t.Errorf("reason = %q", reason)
		}
	})
	t.Run("document closed with its text still on disk", func(t *testing.T) {
		name := filepath.Join(t.TempDir(), "m.sysml")
		if err := os.WriteFile(name, []byte(debugMachine), 0o600); err != nil {
			t.Fatal(err)
		}
		s, docURI, rec := debugServer(t, name, debugMachine)
		session := start(t, s, docURI)
		if err := s.DidClose(ctx, &protocol.DidCloseTextDocumentParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}}); err != nil {
			t.Fatal(err)
		}
		if s.ws.Document(name) == nil {
			t.Fatal("closing dropped the document the workspace folder holds")
		}
		changed := rec.debugChanged()
		if len(changed) != 1 {
			t.Fatalf("debugChanged = %d notifications, want the one ending the session", len(changed))
		}
		if reason := lastEnd(t, rec, session).Reason; !strings.Contains(reason, "closed") {
			t.Errorf("reason = %q", reason)
		}
	})
	t.Run("server shut down", func(t *testing.T) {
		s, docURI, rec := debugServer(t, "m.sysml", debugMachine)
		first, second := start(t, s, docURI), start(t, s, docURI)
		if err := s.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		changed := rec.debugChanged()
		if len(changed) != 2 || changed[0].Session != first || changed[1].Session != second {
			t.Fatalf("debugChanged on shutdown = %v, want %s then %s", changed, first, second)
		}
		for _, snap := range changed {
			wantState(t, snap, debugEnded)
		}
		if _, err := s.DebugStep(&debugSessionParams{Session: first}); !errors.Is(err, ErrDebugSession) {
			t.Errorf("step after shutdown: err = %v", err)
		}
	})
}

// debugDerived draws behaviors whose content comes from the definitions they
// specialize, declared apart from them.
const debugDerived = `package Inherited {
	private import ScalarValues::*;
	attribute def Go;
	state def Base {
		entry; then idle;
		state idle;
		accept Go then done;
		state done;
	}
	action def BaseFlow {
		action a;
		action b;
	}
	package Sub {
		state def Derived :> Base;
		state def Typing {
			entry; then run;
			state run : Base;
		}
		action def DerivedFlow :> BaseFlow {
			first start;
			then a;
			succession first a then b;
			then done;
		}
	}
}
package InheritedViews {
	private import StandardViewDefinitions::*;
	view derivedView : StateTransitionView { expose Inherited::Sub::Derived; }
	view typingView : StateTransitionView { expose Inherited::Sub::Typing; }
	view flowView : ActionFlowView { expose Inherited::Sub::DerivedFlow; }
}
`

// An edit to a declaration the target takes its content from — not the target's
// own text — ends the session: the runtime no longer stands for what is drawn.
func TestDebugSessionEndsWhenInheritedContentChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	lastEnd := func(t *testing.T, rec *debugRecorder, session string) *debugSnapshot {
		t.Helper()
		changed := rec.debugChanged()
		if len(changed) == 0 {
			t.Fatal("no debugChanged was sent")
		}
		last := changed[len(changed)-1]
		if last.Session != session || last.State != debugEnded {
			t.Fatalf("last debugChanged = %s, want %s ended", describe(last), session)
		}
		return last
	}
	cases := []struct {
		name, view, target, old, new, reason string
	}{
		{"state definition specialized", "InheritedViews::derivedView", "Inherited::Sub::Derived",
			"state done;", "state done;\n\t\tstate cooling;", "Inherited::Base was edited"},
		{"state definition specialized is removed", "InheritedViews::derivedView", "Inherited::Sub::Derived",
			"state def Base {", "state def Root {", "Inherited::Base is no longer declared"},
		{"state definition specialized is shadowed", "InheritedViews::derivedView", "Inherited::Sub::Derived",
			"state def Derived :> Base;", "state def Base { entry; then off; state off; }\n\t\tstate def Derived :> Base;",
			"Inherited::Sub::Derived now reads Inherited::Sub::Base"},
		{"state definition typing a nested state", "InheritedViews::typingView", "Inherited::Sub::Typing",
			"state done;", "state done;\n\t\tstate cooling;", "Inherited::Base was edited"},
		{"action definition specialized", "InheritedViews::flowView", "Inherited::Sub::DerivedFlow",
			"action b;", "action b { attribute n : Integer; }", "Inherited::BaseFlow was edited"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, docURI, rec := debugServer(t, "i.sysml", debugDerived)
			snap := mustDebug(t, s, MethodDebugStart, &debugStartParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: tc.view, Target: tc.target,
			})
			if strings.Count(debugDerived, tc.old) != 1 {
				t.Fatalf("fixture writes %q %d times", tc.old, strings.Count(debugDerived, tc.old))
			}
			applyFullChange(ctx, s, uriToName(docURI), strings.Replace(debugDerived, tc.old, tc.new, 1), 2)
			if reason := lastEnd(t, rec, snap.Session).Reason; !strings.Contains(reason, tc.reason) {
				t.Errorf("reason = %q, want it to name %q", reason, tc.reason)
			}
		})
	}

	// An edit elsewhere in the definition's package leaves the session running.
	s, docURI, rec := debugServer(t, "i.sysml", debugDerived)
	snap := mustDebug(t, s, MethodDebugStart, &debugStartParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "InheritedViews::derivedView", Target: "Inherited::Sub::Derived",
	})
	applyFullChange(ctx, s, uriToName(docURI), strings.Replace(debugDerived, "attribute def Go;", "attribute def Go;\n\tattribute def Stop;", 1), 2)
	changed := rec.debugChanged()
	if len(changed) != 1 || changed[0].Session != snap.Session || changed[0].State == debugEnded {
		t.Fatalf("debugChanged after an unrelated edit = %v", changed)
	}
}

// Closing the target's or the object's document ends a session even when the
// file is on disk, so the workspace goes on holding the document it declares.
func TestDebugEndsWhenTargetOrObjectDocumentClosedOnDisk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	split := strings.Index(debugMachine, "package MachineViews")
	machines, views := debugMachine[:split], debugMachine[split:]
	robots := "package Robots { part def Rover { exhibit state ops : Machines::Ops; } }\n"
	for _, tc := range []struct{ closed, decl string }{
		{"machines.sysml", "Machines::Ops"},
		{"robots.sysml", "Robots::Rover"},
	} {
		t.Run(tc.closed+" closed", func(t *testing.T) {
			dir := t.TempDir()
			for name, src := range map[string]string{"views.sysml": views, "machines.sysml": machines, "robots.sysml": robots} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			s, viewsURI, rec := debugServer(t, filepath.Join(dir, "views.sysml"), views)
			for name, src := range map[string]string{"machines.sysml": machines, "robots.sysml": robots} {
				if err := s.DidOpen(ctx, &protocol.DidOpenTextDocumentParams{
					TextDocument: protocol.TextDocumentItem{URI: uri.File(filepath.Join(dir, name)), LanguageID: "sysml", Version: 1, Text: src},
				}); err != nil {
					t.Fatalf("DidOpen %s: %v", name, err)
				}
			}
			snap := mustDebug(t, s, MethodDebugStart, &debugStartParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: viewsURI},
				View:         "MachineViews::opsView", Target: "Machines::Ops", Object: "Robots::Rover",
			})
			closed := filepath.Join(dir, tc.closed)
			if err := s.DidClose(ctx, &protocol.DidCloseTextDocumentParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(closed)}}); err != nil {
				t.Fatalf("DidClose: %v", err)
			}
			if s.ws.Document(closed) == nil {
				t.Fatalf("closing dropped %s, which is on disk", tc.closed)
			}
			changed := rec.debugChanged()
			if len(changed) != 1 {
				t.Fatalf("debugChanged = %d notifications, want the one ending the session", len(changed))
			}
			last := changed[0]
			if last.Session != snap.Session || last.State != debugEnded || !strings.Contains(last.Reason, tc.closed+" was closed") {
				t.Fatalf("debugChanged after closing %s's document = %s", tc.decl, describe(last))
			}
			if _, err := s.DebugStep(&debugSessionParams{Session: snap.Session}); !errors.Is(err, ErrDebugSession) {
				t.Errorf("step after the close: err = %v, want %v", err, ErrDebugSession)
			}
		})
	}
}

// debugReads is a machine and an action whose run reads beyond what they inherit: a performer's
// supertype and feature types, an invoked action, a signal's schema and another package's value.
const debugReads = `package Consts {
	private import ScalarValues::*;
	attribute threshold : Integer = 2;
	attribute boost : Integer = 7;
}
package Deps {
	private import ScalarValues::*;
	attribute def Speed { attribute level : Integer; }
	item def Cargo { attribute mass : Real = 1.0; }
	part def Base { attribute limit : Integer = 3; }
	action def Brake { action grip; }
	action def Drive {
		action brake : Brake;
		first start;
		then brake;
		then done;
	}
	state def Ops {
		entry; then idle;
		state idle;
		transition first idle accept s : Speed if s.level > Consts::threshold then run;
		state run;
	}
	package Bots {
		part def Robot :> Base {
			attribute load : Cargo;
			perform action drive : Drive;
			exhibit state ops : Ops;
		}
	}
}
package DepViews {
	private import StandardViewDefinitions::*;
	view opsView : StateTransitionView { expose Deps::Ops; }
	view driveView : ActionFlowView { expose Deps::Drive; }
}
`

// A session ends when a declaration its run reads is edited, and only then: the performer's supertype,
// a feature's type, an invoked action, a signal's schema, a value a guard or a send's argument names.
func TestDebugSessionEndsWhenWhatItReadsChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	lastEnd := func(t *testing.T, rec *debugRecorder, session string) *debugSnapshot {
		t.Helper()
		changed := rec.debugChanged()
		if len(changed) == 0 {
			t.Fatal("no debugChanged was sent")
		}
		last := changed[len(changed)-1]
		if last.Session != session || last.State != debugEnded {
			t.Fatalf("last debugChanged = %s, want %s ended", describe(last), session)
		}
		return last
	}
	cases := []struct {
		name, view, target, object, old, new, reason string
	}{
		{"performer supertype", "DepViews::opsView", "Deps::Ops", "Deps::Bots::Robot",
			"limit : Integer = 3", "limit : Integer = 4", "Deps::Base was edited"},
		{"performer feature type", "DepViews::opsView", "Deps::Ops", "Deps::Bots::Robot",
			"mass : Real = 1.0", "mass : Real = 2.0", "Deps::Cargo was edited"},
		{"invoked action", "DepViews::driveView", "Deps::Drive", "",
			"action grip;", "action grip; action release;", "Deps::Brake was edited"},
		{"signal schema", "DepViews::opsView", "Deps::Ops", "",
			"attribute level : Integer;", "attribute level : Real;", "Deps::Speed was edited"},
		{"value a guard names", "DepViews::opsView", "Deps::Ops", "",
			"threshold : Integer = 2", "threshold : Integer = 5", "Consts::threshold was edited"},
		{"value a guard names is removed", "DepViews::opsView", "Deps::Ops", "",
			"threshold : Integer = 2", "limit : Integer = 2", "Consts::threshold is no longer declared"},
		{"performer supertype resolves elsewhere", "DepViews::opsView", "Deps::Ops", "Deps::Bots::Robot",
			"package Bots {", "package Bots {\n\t\tpart def Base;", "Deps::Ops now reads Deps::Bots::Base"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, docURI, rec := debugServer(t, "d.sysml", debugReads)
			snap := mustDebug(t, s, MethodDebugStart, &debugStartParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: tc.view, Target: tc.target, Object: tc.object,
			})
			if strings.Count(debugReads, tc.old) != 1 {
				t.Fatalf("fixture writes %q %d times", tc.old, strings.Count(debugReads, tc.old))
			}
			applyFullChange(ctx, s, uriToName(docURI), strings.Replace(debugReads, tc.old, tc.new, 1), 2)
			if reason := lastEnd(t, rec, snap.Session).Reason; !strings.Contains(reason, tc.reason) {
				t.Errorf("reason = %q, want it to name %q", reason, tc.reason)
			}
		})
	}

	t.Run("signal a bare trigger names", func(t *testing.T) {
		s, docURI, rec := debugServer(t, "m.sysml", debugMachine)
		snap := mustDebug(t, s, MethodDebugStart, &debugStartParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "MachineViews::opsView", Target: "Machines::Ops",
		})
		edited := strings.Replace(debugMachine, "attribute def Halt;", "attribute def Halt { attribute why : Integer; }", 1)
		applyFullChange(ctx, s, uriToName(docURI), edited, 2)
		if reason := lastEnd(t, rec, snap.Session).Reason; !strings.Contains(reason, "Machines::Halt was edited") {
			t.Errorf("reason = %q, want it to name Machines::Halt", reason)
		}
	})

	t.Run("value a send named", func(t *testing.T) {
		s, docURI, rec := debugServer(t, "d.sysml", debugReads)
		snap := mustDebug(t, s, MethodDebugStart, &debugStartParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "DepViews::opsView", Target: "Deps::Ops",
		})
		edited := strings.Replace(debugReads, "boost : Integer = 7", "boost : Integer = 8", 1)
		applyFullChange(ctx, s, uriToName(docURI), edited, 2)
		if changed := rec.debugChanged(); len(changed) != 1 || changed[0].State == debugEnded {
			t.Fatalf("debugChanged after editing a value the run has not read = %v", changed)
		}
		sent := mustDebug(t, s, MethodDebugSend, &debugSendParams{
			Session: snap.Session, Signal: "Speed", Args: map[string]string{"level": "Consts::boost"},
		})
		if sent.State != debugEnded || !strings.Contains(sent.Reason, "Consts::boost was edited") {
			t.Fatalf("send naming an edited value = %s, want ended for Consts::boost", describe(sent))
		}
		if _, err := s.DebugStep(&debugSessionParams{Session: snap.Session}); !errors.Is(err, ErrDebugSession) {
			t.Errorf("step after the end: %v, want %v", err, ErrDebugSession)
		}

		s, docURI, rec = debugServer(t, "d.sysml", debugReads)
		snap = mustDebug(t, s, MethodDebugStart, &debugStartParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "DepViews::opsView", Target: "Deps::Ops",
		})
		sent = mustDebug(t, s, MethodDebugSend, &debugSendParams{
			Session: snap.Session, Signal: "Speed", Args: map[string]string{"level": "Consts::boost"},
		})
		if sent.State == debugEnded {
			t.Fatalf("send naming an unchanged value = %s", describe(sent))
		}
		applyFullChange(ctx, s, uriToName(docURI), edited, 2)
		if reason := lastEnd(t, rec, snap.Session).Reason; !strings.Contains(reason, "Consts::boost was edited") {
			t.Errorf("reason = %q, want it to name Consts::boost", reason)
		}
	})

	// An edit to a declaration the run never reads leaves the session running,
	// as does one to the notes and comments after declarations it does read.
	unread := []struct{ name, old, new string }{
		{"unrelated edit", "boost : Integer = 7", "boost : Integer = 8"},
		{"note after a read declaration", "attribute threshold : Integer = 2;", "attribute threshold : Integer = 2; // the limit"},
		{"comment after the target", "state run;\n\t}", "state run;\n\t} /* the machine */"},
		{"note after the view", "expose Deps::Ops; }", "expose Deps::Ops; } // drawn"},
		{"comment after the view", "expose Deps::Ops; }", "expose Deps::Ops; } /* drawn */"},
	}
	for _, tc := range unread {
		t.Run(tc.name, func(t *testing.T) {
			s, docURI, rec := debugServer(t, "d.sysml", debugReads)
			snap := mustDebug(t, s, MethodDebugStart, &debugStartParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "DepViews::opsView", Target: "Deps::Ops", Object: "Deps::Bots::Robot",
			})
			applyFullChange(ctx, s, uriToName(docURI), strings.Replace(debugReads, tc.old, tc.new, 1), 2)
			changed := rec.debugChanged()
			if len(changed) != 1 || changed[0].Session != snap.Session || changed[0].State == debugEnded {
				t.Fatalf("debugChanged after the edit = %v", changed)
			}
			stepped := mustDebug(t, s, MethodDebugStep, &debugSessionParams{Session: snap.Session})
			if stepped.State == debugEnded {
				t.Fatalf("step after the edit = %s", describe(stepped))
			}
		})
	}
}
