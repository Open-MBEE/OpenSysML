//go:build !sysml_lsp_core && (sysml_re || sysml_norewrite)

package lsp

import (
	"testing"

	"go.lsp.dev/protocol"
)

// A server whose model editor is built without extracting and inlining a definition neither
// advertises the two refactorings nor offers them.
func TestRefactoringsAreNotOfferedWithoutRewrite(t *testing.T) {
	t.Parallel()
	if kinds := refactoringKinds(); len(kinds) != 0 {
		t.Errorf("refactoringKinds() = %v, want none", kinds)
	}
	invoked := protocol.CodeActionContext{TriggerKind: protocol.CodeActionTriggerKindInvoked}
	for _, act := range refactorActions(t, "/tmp/act_unlinked.sysml", 2, 10, invoked) {
		if act.Kind != nil && (*act.Kind == protocol.CodeActionKindRefactorExtract || *act.Kind == protocol.CodeActionKindRefactorInline) {
			t.Errorf("offered %q, which this build cannot plan", act.Title)
		}
	}
}
