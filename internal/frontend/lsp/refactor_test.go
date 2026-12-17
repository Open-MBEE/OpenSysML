package lsp

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

const refactorSrc = "package P {\n" +
	"    part def A;\n" +
	"    part engine : A {\n" +
	"        attribute mass;\n" +
	"    }\n" +
	"    part def Wheel;\n" +
	"    part w : Wheel;\n" +
	"    part other : Wheeel;\n" +
	"    requirement def R {\n" +
	"        attribute x : ScalarValues::Real;\n" +
	"        require x > 0;\n" +
	"    }\n" +
	"}\n"

// refactorActions asks for the code actions at a cursor of refactorSrc under a request context.
func refactorActions(t *testing.T, file string, line, character uint32, c protocol.CodeActionContext) []protocol.CodeAction {
	t.Helper()
	ws := model.NewWorkspace()
	s := NewServer(ws)
	name := uri.File(file).FsPath()
	ws.Open(name, []byte(refactorSrc), 7)
	at := protocol.Position{Line: line, Character: character}
	acts, err := codeActions(t, s, context.Background(), &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
		Range:        protocol.Range{Start: at, End: at},
		Context:      c,
	})
	if err != nil {
		t.Fatalf("CodeAction err = %v", err)
	}
	return acts
}

// ofKind is the one action of kind among acts, or fails.
func ofKind(t *testing.T, acts []protocol.CodeAction, kind protocol.CodeActionKind) protocol.CodeAction {
	t.Helper()
	var found []protocol.CodeAction
	for _, act := range acts {
		if actionKind(act) == kind {
			found = append(found, act)
		}
	}
	if len(found) != 1 {
		t.Fatalf("actions = %+v, want one of kind %s", acts, kind)
	}
	return found[0]
}

// Planning a refactoring reads the workspace, so a request sent as the cursor moves plans none.
func TestCodeActionPlansNoRefactoringUnasked(t *testing.T) {
	t.Parallel()
	for _, c := range []protocol.CodeActionContext{
		{},
		{TriggerKind: protocol.CodeActionTriggerKindAutomatic},
		{Only: []protocol.CodeActionKind{protocol.CodeActionKindQuickFix}},
	} {
		for _, act := range refactorActions(t, "/tmp/act_unasked.sysml", 2, 10, c) {
			if kind := actionKind(act); kind == protocol.CodeActionKindRefactorExtract || kind == protocol.CodeActionKindSourceFixAll {
				t.Errorf("context %+v: unasked action %q", c, act.Title)
			}
		}
	}
}

// The fix-all is what one analysis found: the misspelt type is found, and fixed, once the document parses.
func TestCodeActionFixesAll(t *testing.T) {
	t.Parallel()
	const file = "/tmp/act_fixall.sysml"
	only := protocol.CodeActionContext{Only: []protocol.CodeActionKind{protocol.CodeActionKindSource}}
	acts := refactorActions(t, file, 0, 0, only)
	act := ofKind(t, acts, protocol.CodeActionKindSourceFixAll)
	if len(acts) != 1 || act.Title != "Fix all auto-fixable problems (1)" {
		t.Fatalf("actions = %+v, want the one fix-all of the syntax error", acts)
	}
	edits := act.Edit.Changes[uri.File(file)]
	got := refactorSrc
	for i := len(edits) - 1; i >= 0; i-- {
		got = apply(t, got, edits[i])
	}
	want := strings.Replace(refactorSrc, "require x > 0;", "require constraint { x > 0 }", 1)
	if got != want {
		t.Errorf("applied =\n%s\nwant\n%s", got, want)
	}
}

func TestCodeActionPlansNothingForACancelledRequest(t *testing.T) {
	t.Parallel()
	ws := model.NewWorkspace()
	s := NewServer(ws)
	name := uri.File("/tmp/act_cancelled.sysml").FsPath()
	ws.Open(name, []byte(refactorSrc), 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := s.CodeAction(ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
		Context:      protocol.CodeActionContext{TriggerKind: protocol.CodeActionTriggerKindInvoked},
	})
	if !errors.Is(err, protocol.ErrRequestCancelled) {
		t.Errorf("CodeAction on a cancelled request: err = %v, want the protocol's RequestCancelled", err)
	}
}

// The server advertises the refactorings its build plans, between the quick fixes and the fix-all.
func TestRefactoringKindsAreAdvertisedAsBuilt(t *testing.T) {
	t.Parallel()
	result, err := NewServer(model.NewWorkspace()).Initialize(context.Background(), &protocol.InitializeParams{})
	if err != nil {
		t.Fatal(err)
	}
	want := slices.Concat(
		[]protocol.CodeActionKind{protocol.CodeActionKindQuickFix, identityActionKind},
		refactoringKinds(),
		[]protocol.CodeActionKind{protocol.CodeActionKindSourceFixAll},
	)
	options, ok := result.Capabilities.CodeActionProvider.(*protocol.CodeActionOptions)
	if !ok || !slices.Equal(options.CodeActionKinds, want) {
		t.Errorf("codeActionProvider = %+v, want the kinds %v", result.Capabilities.CodeActionProvider, want)
	}
}
