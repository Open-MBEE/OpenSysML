package lsp

import (
	"fmt"

	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// asksFor reports whether a request wants the actions of kind, which read the workspace to
// plan: its filter names the kind, or, when invoked counts, the user asked for the menu.
func asksFor(c protocol.CodeActionContext, kind protocol.CodeActionKind, invoked bool) bool {
	if len(c.Only) > 0 {
		return wantsKind(c.Only, kind)
	}
	return invoked && c.TriggerKind == protocol.CodeActionTriggerKindInvoked
}

// fixAll offers the fixes of the document's diagnostics that apply unprompted
// and together as one action, for a client that asks for source actions.
func (s *Server) fixAll(name string, c protocol.CodeActionContext) []protocol.CodeAction {
	if !asksFor(c, protocol.CodeActionKindSourceFixAll, false) {
		return nil
	}
	fixed, resolved, ok := s.ws.Fixes(name)
	if !ok || len(resolved) == 0 {
		return nil
	}
	var edits []diag.Edit
	for _, r := range resolved {
		edits = append(edits, r.Fix.Edits...)
	}
	return []protocol.CodeAction{{
		Title: fmt.Sprintf("Fix all auto-fixable problems (%d)", len(resolved)),
		Kind:  new(protocol.CodeActionKindSourceFixAll),
		Edit:  workspaceEdit(nameToURI(name), positionsFor(fixed.Original), edits),
	}}
}
