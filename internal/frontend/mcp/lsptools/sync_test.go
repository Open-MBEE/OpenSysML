package lsptools

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestCheckTextAnalyzesProposedTextAndLeavesTheWorkspaceAsItWas(t *testing.T) {
	f := newFixture(t)
	before := f.snapshot()
	var all DiagnosticsResult
	f.ok("workspace_diagnostics", map[string]any{}, &all)

	var res CheckTextResult
	f.ok("check_text", map[string]any{"path": "b.sysml", "text": fleet}, &res)
	if res.Path != "b.sysml" || len(res.Diagnostics) != 0 || len(res.Elsewhere) != 0 || res.Errors != 0 {
		t.Errorf("unchanged text = %+v", res)
	}
	f.ok("check_text", map[string]any{"path": "b.sysml", "text": strings.Replace(fleet, "Wheel;", "Wheel2;", 1)}, &res)
	if len(res.Diagnostics) != 1 || !strings.Contains(res.Diagnostics[0].Message, "Wheel2") || res.Errors != 1 || len(res.Elsewhere) != 0 {
		t.Errorf("text with an unresolved name = %+v", res)
	}

	// A new document resolves against the workspace and is forgotten after.
	f.ok("check_text", map[string]any{"path": "new.sysml", "text": "package New { part w : Vehicles::Wheel; part x : Vehicles::Nope; }\n"}, &res)
	if len(res.Diagnostics) != 1 || !strings.Contains(res.Diagnostics[0].Message, "Nope") {
		t.Errorf("new document = %+v", res)
	}
	f.fails("document_symbols", map[string]any{"path": "new.sysml"})

	var info WorkspaceInfo
	f.ok("workspace_info", map[string]any{}, &info)
	if len(info.Open) != 0 || len(info.Documents) != 4 {
		t.Errorf("workspace after the checks = %+v", info)
	}
	var after DiagnosticsResult
	f.ok("workspace_diagnostics", map[string]any{}, &after)
	if len(after.Diagnostics) != len(all.Diagnostics) || after.Errors != all.Errors {
		t.Errorf("diagnostics after the checks = %+v, want %+v", after, all)
	}
	f.unchanged(before)
}

func TestCheckTextReportsWhatTheTextBreaksElsewhere(t *testing.T) {
	f := newFixture(t)
	var res CheckTextResult
	f.ok("check_text", map[string]any{"path": "a.sysml", "text": "package Vehicles { part def Car; }\n"}, &res)
	if len(res.Diagnostics) != 0 || len(res.Elsewhere) == 0 || res.Errors != len(res.Elsewhere) {
		t.Fatalf("removing Wheel = %+v", res)
	}
	for _, d := range res.Elsewhere {
		if d.Path != "b.sysml" || !strings.Contains(d.Message, "Wheel") {
			t.Errorf("elsewhere = %+v, want only the references to Wheel in b.sysml", d)
		}
	}
	var diags DiagnosticsResult
	f.ok("workspace_diagnostics", map[string]any{"path": "b.sysml"}, &diags)
	if diags.Errors != 0 {
		t.Errorf("b.sysml after the check = %+v", diags)
	}
}

func TestCheckTextKeepsAnOpenBuffer(t *testing.T) {
	f := newFixture(t)
	held := fleet + "package Extra { part broken : Missing; }\n"
	var state DocumentState
	f.ok("open_document", map[string]any{"path": "b.sysml", "text": held}, &state)

	var res CheckTextResult
	f.ok("check_text", map[string]any{"path": "b.sysml", "text": fleet}, &res)
	if len(res.Diagnostics) != 0 {
		t.Errorf("check over an open buffer = %+v", res)
	}
	var info WorkspaceInfo
	f.ok("workspace_info", map[string]any{}, &info)
	if len(info.Open) != 1 {
		t.Errorf("open documents = %v", info.Open)
	}
	var diags DiagnosticsResult
	f.ok("workspace_diagnostics", map[string]any{"path": "b.sysml"}, &diags)
	if diags.Errors != 1 || !strings.Contains(diags.Diagnostics[0].Message, "Missing") {
		t.Errorf("the buffer after the check = %+v", diags)
	}
	f.ok("close_document", map[string]any{"path": "b.sysml"}, &state)
	if len(state.Diagnostics) != 0 {
		t.Errorf("close = %+v", state)
	}
}

func TestCheckTextRefusesWhatItCannotCheck(t *testing.T) {
	f := newFixture(t)
	before := f.snapshot()
	big := "package Big { /*" + strings.Repeat("x", MaxCheckTextBytes) + "*/ }"
	if msg := f.fails("check_text", map[string]any{"path": "big.sysml", "text": big}); !strings.Contains(msg, "at most 1048576") {
		t.Errorf("error for an oversized text = %q", msg)
	}
	atLimit := "package Big { /*" + strings.Repeat("x", MaxCheckTextBytes-20) + "*/ }"
	var res CheckTextResult
	f.ok("check_text", map[string]any{"path": "big.sysml", "text": atLimit}, &res)
	if msg := f.fails("check_text", map[string]any{"path": "../outside.sysml", "text": "package X;"}); !strings.Contains(msg, "outside the workspace root") {
		t.Errorf("error for a path outside the root = %q", msg)
	}
	f.fails("check_text", map[string]any{"path": "sysml://stdlib/ScalarValues.kerml", "text": "package X;"})
	var info WorkspaceInfo
	f.ok("workspace_info", map[string]any{}, &info)
	if len(info.Open) != 0 || len(info.Documents) != 4 {
		t.Errorf("workspace after the refusals = %+v", info)
	}
	f.unchanged(before)
}

// A proposal ending in a bare carriage return has no last line for a range to
// end on: the buffer put back must not keep that byte.
func TestCheckTextRestoresAnOpenBufferByteForByte(t *testing.T) {
	f := newFixture(t)
	held := fleet + "package Extra;\r"
	var state DocumentState
	f.ok("open_document", map[string]any{"path": "b.sysml", "text": held}, &state)
	name := f.host.Workspace.OpenNames()[0]
	for _, proposed := range []string{fleet + "\r", fleet, "", "\r\n\r"} {
		var res CheckTextResult
		f.ok("check_text", map[string]any{"path": "b.sysml", "text": proposed}, &res)
		if got := string(f.host.Workspace.Document(name).Content); got != held {
			t.Fatalf("after checking %q the buffer is %q, not %q", proposed, got, held)
		}
	}
	f.ok("update_document", map[string]any{"path": "b.sysml", "text": fleet}, &state)
	if got := string(f.host.Workspace.Document(name).Content); got != fleet {
		t.Errorf("update_document over a buffer ending in a carriage return left %q", got)
	}
}

// goneOnceHeld is a caller that goes away as soon as a document is held open.
type goneOnceHeld struct {
	context.Context
	h *Host
}

func (c goneOnceHeld) Err() error {
	if len(c.h.Workspace.OpenNames()) > 0 {
		return context.Canceled
	}
	return nil
}

func TestCheckTextStopsForACallerThatHasGoneAndPutsTheWorkspaceBack(t *testing.T) {
	f := newFixture(t)
	before := f.snapshot()
	var was DiagnosticsResult
	f.ok("workspace_diagnostics", map[string]any{}, &was)
	in := CheckTextInput{Path: "b.sysml", Text: "package Fleet;\n"}

	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := f.host.checkText(gone, nil, in); !errors.Is(err, context.Canceled) {
		t.Errorf("check for a caller already gone = %v", err)
	}
	if _, _, err := f.host.checkText(goneOnceHeld{context.Background(), f.host}, nil, in); !errors.Is(err, context.Canceled) {
		t.Errorf("check for a caller gone mid-way = %v", err)
	}
	if open := f.host.Workspace.OpenNames(); len(open) != 0 {
		t.Errorf("left open: %v", open)
	}
	var all DiagnosticsResult
	f.ok("workspace_diagnostics", map[string]any{}, &all)
	if !reflect.DeepEqual(all, was) {
		t.Errorf("workspace after the abandoned checks = %+v, was %+v", all, was)
	}
	f.unchanged(before)
}
