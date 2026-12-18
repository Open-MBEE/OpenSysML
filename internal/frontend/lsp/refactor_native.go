//go:build !sysml_lsp_core

package lsp

import (
	"errors"
	"fmt"

	"go.lsp.dev/protocol"

	modeledit "github.com/Open-MBEE/OpenSysML/internal/check/edit"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// refactoringKinds is the refactorings this build plans, which run the model editor: none
// where the editor is built without them.
func refactoringKinds() []protocol.CodeActionKind {
	if !modeledit.RefactoringsLinked {
		return nil
	}
	return []protocol.CodeActionKind{protocol.CodeActionKindRefactorExtract, protocol.CodeActionKindRefactorInline}
}

// refactorings offers extracting the usage under the range into a definition, or inlining
// the definition under it; one the model editor refuses is disabled, with the refusal.
func (s *Server) refactorings(name string, doc *model.Document, want source.Span, c protocol.CodeActionContext) ([]protocol.CodeAction, error) {
	if !modeledit.RefactoringsLinked {
		return nil, nil
	}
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
