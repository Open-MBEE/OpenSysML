//go:build !sysml_lsp_core && !sysml_re && !sysml_norewrite

package lsp

import (
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

// applied is refactorSrc with the action's versioned edit of file applied.
func applied(t *testing.T, act protocol.CodeAction, file string) string {
	t.Helper()
	if act.Edit == nil {
		t.Fatalf("action %q has no edit (disabled: %q)", act.Title, act.Disabled.Reason)
	}
	change := documentChangeFor(t, act.Edit, uri.File(file))
	if change.TextDocument.Version == nil || *change.TextDocument.Version != 7 {
		t.Errorf("edit version = %v, want the open document's 7", change.TextDocument.Version)
	}
	edits := textEditsOf(t, change)
	out := refactorSrc
	for i := len(edits) - 1; i >= 0; i-- {
		out = apply(t, out, edits[i])
	}
	return out
}

func TestCodeActionExtractsADefinition(t *testing.T) {
	t.Parallel()
	const file = "/tmp/act_extract.sysml"
	invoked := protocol.CodeActionContext{TriggerKind: protocol.CodeActionTriggerKindInvoked}
	act := ofKind(t, refactorActions(t, file, 2, 10, invoked), protocol.CodeActionKindRefactorExtract)
	if act.Title != "Extract 'engine' into a definition" {
		t.Errorf("title = %q", act.Title)
	}
	want := strings.Replace(refactorSrc,
		"    part engine : A {\n        attribute mass;\n    }\n",
		"    part def Engine :> A {\n        attribute mass;\n    }\n    part engine : Engine;\n", 1)
	if got := applied(t, act, file); got != want {
		t.Errorf("applied =\n%s\nwant\n%s", got, want)
	}
	// A filter naming the kind, or one it is under, asks for it as well.
	for _, only := range []protocol.CodeActionKind{protocol.CodeActionKindRefactor, protocol.CodeActionKindRefactorExtract} {
		ofKind(t, refactorActions(t, file, 2, 10, protocol.CodeActionContext{Only: []protocol.CodeActionKind{only}}), protocol.CodeActionKindRefactorExtract)
	}
}

func TestCodeActionInlinesADefinition(t *testing.T) {
	t.Parallel()
	const file = "/tmp/act_inline.sysml"
	invoked := protocol.CodeActionContext{TriggerKind: protocol.CodeActionTriggerKindInvoked}
	act := ofKind(t, refactorActions(t, file, 5, 15, invoked), protocol.CodeActionKindRefactorInline)
	want := strings.Replace(refactorSrc, "    part def Wheel;\n    part w : Wheel;\n", "    part w;\n", 1)
	if got := applied(t, act, file); got != want {
		t.Errorf("applied =\n%s\nwant\n%s", got, want)
	}
}

// A refactoring the model editor refuses is offered disabled, with the refusal as the reason.
func TestCodeActionDisablesARefusedRefactoring(t *testing.T) {
	t.Parallel()
	invoked := protocol.CodeActionContext{TriggerKind: protocol.CodeActionTriggerKindInvoked}
	act := ofKind(t, refactorActions(t, "/tmp/act_refused.sysml", 1, 13, invoked), protocol.CodeActionKindRefactorInline)
	if act.Edit != nil || !strings.Contains(act.Disabled.Reason, "P::A defines a usage with a body of its own") {
		t.Errorf("action = %+v, want it disabled for the body of P::engine", act)
	}
}

func TestApplyModelEditExtractsAndInlinesADefinition(t *testing.T) {
	t.Parallel()
	const src = "package P {\n    part def A;\n    part engine : A {\n        attribute mass;\n    }\n}\n"
	s, docURI := renderServer(t, "extract.sysml", src)
	out := applyModelEdit(t, s, docURI, 1, ModelEditOperation{Kind: EditExtractDefinition, Target: "P::engine", NewName: "Motor"})
	if out.Edit == nil {
		t.Fatalf("result = %+v, want an edit", out)
	}
	const extracted = "package P {\n    part def A;\n    part def Motor :> A {\n        attribute mass;\n    }\n    part engine : Motor;\n}\n"
	if got := applyWorkspaceEdit(t, src, out.Edit, docURI); got != extracted {
		t.Fatalf("extracted:\n%s\nwant:\n%s", got, extracted)
	}
	refused := applyModelEdit(t, s, docURI, 1, ModelEditOperation{Kind: EditInlineDefinition, Target: "P::A"})
	if refused.Edit != nil || len(refused.Refused) != 1 || refused.Refused[0].Failure != "illegal-kind" {
		t.Fatalf("inlining a definition with a usage that has a body = %+v, want it refused", refused)
	}
	s, docURI = renderServer(t, "inline.sysml", extracted)
	out = applyModelEdit(t, s, docURI, 1, ModelEditOperation{Kind: EditInlineDefinition, Target: "P::Motor"})
	if out.Edit == nil {
		t.Fatalf("result = %+v, want an edit", out)
	}
	if got := applyWorkspaceEdit(t, extracted, out.Edit, docURI); got != src {
		t.Errorf("inlined:\n%s\nwant:\n%s", got, src)
	}
}
