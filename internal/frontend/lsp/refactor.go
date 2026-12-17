package lsp

import (
	"errors"
	"fmt"

	"go.lsp.dev/protocol"

	modeledit "github.com/Open-MBEE/OpenSysML/internal/check/edit"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// asksFor reports whether a request wants the actions of kind that are planned
// only on request: named by its kind filter, or, for a refactoring, asked for by
// the user rather than sent as the cursor moves. Planning one reads the workspace.
func asksFor(c protocol.CodeActionContext, kind protocol.CodeActionKind, invoked bool) bool {
	if len(c.Only) > 0 {
		return wantsKind(c.Only, kind)
	}
	return invoked && c.TriggerKind == protocol.CodeActionTriggerKindInvoked
}

// refactorings offers, for the declaration whose header the range touches,
// extracting a usage into a definition or inlining a definition into its usage.
// One the model editor refuses is offered disabled, with the refusal as its reason.
func (s *Server) refactorings(name string, doc *model.Document, want source.Span, c protocol.CodeActionContext) ([]protocol.CodeAction, error) {
	sym := s.declarationAt(doc, want)
	if sym == nil || !sym.Named() {
		return nil, nil
	}
	target := source.QualifiedNameOf(symbols.NameChain(sym))
	var op modeledit.Operation
	action := protocol.CodeAction{}
	switch sym.Decl.(type) {
	case *ast.Usage:
		op = modeledit.ExtractDefinition(target, "")
		action.Title = fmt.Sprintf("Extract '%s' into a definition", sym.Name)
		action.Kind = new(protocol.CodeActionKindRefactorExtract)
	case *ast.Definition:
		op = modeledit.InlineDefinition(target)
		action.Title = fmt.Sprintf("Inline '%s' into the usage it defines", sym.Name)
		action.Kind = new(protocol.CodeActionKindRefactorInline)
	default:
		return nil, nil
	}
	if !asksFor(c, *action.Kind, true) {
		return nil, nil
	}
	result, _, ok, err := s.ws.ApplyEdit(name, []modeledit.Operation{op}, []*model.Document{doc})
	if !ok {
		return nil, nil
	}
	var stale *model.StaleError
	if errors.As(err, &stale) {
		return nil, nil
	}
	if err != nil {
		var refusal *modeledit.Error
		if !errors.As(err, &refusal) {
			return nil, err
		}
		action.Disabled = protocol.CodeActionDisabled{Reason: refusal.Message}
		return []protocol.CodeAction{action}, nil
	}
	changes := make([]protocol.DocumentChange, 0, len(result.Documents))
	for _, edited := range result.Documents {
		change, err := documentChange(edited)
		if err != nil {
			return nil, err
		}
		changes = append(changes, &change)
	}
	action.Edit = &protocol.WorkspaceEdit{DocumentChanges: changes}
	return []protocol.CodeAction{action}, nil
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
