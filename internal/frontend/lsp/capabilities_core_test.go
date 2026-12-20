//go:build sysml_lsp_core

package lsp

import (
	"context"
	"testing"

	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// TestTheLeanServerAdvertisesNoRenderNodeShapeCapability holds the lean build to the vocabulary
// it serves: it renders nothing, so it must not advertise a rendering's node shape.
func TestTheLeanServerAdvertisesNoRenderNodeShapeCapability(t *testing.T) {
	t.Parallel()
	s := NewServer(model.NewWorkspace())
	res, err := s.Initialize(context.Background(), &protocol.InitializeParams{})
	if err != nil {
		t.Fatalf("Initialize err = %v", err)
	}
	// The constant is native-only, so the capability is named as it goes on the wire.
	const capability = "openSysmlRenderNodeShape"
	if value, ok := experimentalCaps(t, res)[capability]; ok {
		t.Errorf("%s = %#v, want it absent from the lean build", capability, value)
	}
}

// The lean build leaves out the model editor, so it neither advertises nor offers extracting or
// inlining a definition; the fix-all, which needs no editor, stays.
func TestTheLeanServerOffersNoRefactoringButTheFixAll(t *testing.T) {
	t.Parallel()
	if kinds := refactoringKinds(); len(kinds) != 0 {
		t.Errorf("refactoringKinds() = %v, want none in the lean build", kinds)
	}
	invoked := protocol.CodeActionContext{TriggerKind: protocol.CodeActionTriggerKindInvoked}
	for _, act := range refactorActions(t, "/tmp/lean_refactor.sysml", 2, 10, invoked) {
		if kind := actionKind(act); kind == protocol.CodeActionKindRefactorExtract || kind == protocol.CodeActionKindRefactorInline {
			t.Errorf("the lean build offers %q", act.Title)
		}
	}
	only := protocol.CodeActionContext{Only: []protocol.CodeActionKind{protocol.CodeActionKindSource}}
	ofKind(t, refactorActions(t, "/tmp/lean_fixall.sysml", 0, 0, only), protocol.CodeActionKindSourceFixAll)
}
