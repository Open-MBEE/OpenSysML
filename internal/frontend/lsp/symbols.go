package lsp

import (
	"context"
	"strings"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// DocumentSymbol returns the hierarchical symbol tree for a document, a bundled
// library one included.
func (s *Server) DocumentSymbol(ctx context.Context, params *protocol.DocumentSymbolParams) (protocol.DocumentSymbolResult, error) {
	name := uriToName(params.TextDocument.URI)
	doc := s.document(name)
	if doc == nil || doc.Scope == nil {
		return nil, nil
	}
	syms := walkDocumentSymbols(positionsOf(doc), doc.Scope)
	if syms == nil {
		syms = []protocol.DocumentSymbol{}
	}
	return protocol.DocumentSymbolSlice(syms), nil
}

// walkDocumentSymbols converts a scope's members (and their child scopes) into
// a DocumentSymbol tree. The declarations of a metadata annotation's body, and of an unnamed
// assignment's or send's, live in an anonymous child scope no member owns, so those are walked too.
func walkDocumentSymbols(pos positions, scope *symbols.Scope) []protocol.DocumentSymbol {
	var out []protocol.DocumentSymbol
	for _, sym := range scope.Members() {
		if !sym.Named() {
			continue
		}
		ds := protocol.DocumentSymbol{
			Name:           sym.Name,
			Kind:           lspSymbolKind(sym.Kind),
			Range:          pos.rangeOf(sym.DeclSpan),
			SelectionRange: pos.rangeOf(sym.DeclSpan),
		}
		if sym.Scope != nil {
			ds.Children = walkDocumentSymbols(pos, sym.Scope)
		}
		out = append(out, ds)
	}
	for _, child := range scope.Children() {
		if isAnnotationBodyScope(child) || isStatementBodyScope(child) {
			out = append(out, walkDocumentSymbols(pos, child)...)
		}
	}
	return out
}

// isStatementBodyScope reports the scope of an assignment's or send's own body.
func isStatementBodyScope(scope *symbols.Scope) bool {
	switch scope.Node().(type) {
	case *ast.AssignmentActionNode, *ast.SendStatement:
		return scope.Owner() == nil || !scope.Owner().Named()
	}
	return false
}

// lspSymbolKind maps a core SymbolKind to the LSP SymbolKind.
func lspSymbolKind(k symbols.SymbolKind) protocol.SymbolKind {
	switch k {
	case symbols.SymbolPackage:
		return protocol.SymbolKindPackage
	case symbols.SymbolNamespace:
		return protocol.SymbolKindNamespace
	case symbols.SymbolAlias:
		return protocol.SymbolKindVariable
	case symbols.SymbolDependency, symbols.SymbolRelationship:
		return protocol.SymbolKindModule
	case symbols.SymbolComment, symbols.SymbolDocumentation, symbols.SymbolTextualRepresentation:
		return protocol.SymbolKindString
	default:
		return protocol.SymbolKindObject
	}
}

// Symbols implements workspace/symbol: a flat, query-filtered list of all
// symbols across every open document.
func (s *Server) Symbols(ctx context.Context, params *protocol.WorkspaceSymbolParams) (protocol.WorkspaceSymbolResult, error) {
	query := strings.ToLower(params.Query)

	var out []protocol.SymbolInformation
	for _, name := range s.ws.DocumentNames() {
		doc := s.ws.Document(name)
		if doc == nil || doc.Scope == nil {
			continue
		}
		uriStr := s.documentURI(name)
		collectWorkspaceSymbols(doc.Scope, "", query, positionsOf(doc), uriStr, &out)
	}
	if out == nil {
		return nil, nil
	}
	return protocol.SymbolInformationSlice(out), nil
}

// collectWorkspaceSymbols recursively appends matching symbols to out.
func collectWorkspaceSymbols(scope *symbols.Scope, container, query string, pos positions, docURI uri.URI, out *[]protocol.SymbolInformation) {
	for _, sym := range scope.Members() {
		if !sym.Named() {
			continue
		}
		if query == "" || strings.Contains(strings.ToLower(sym.Name), query) {
			info := protocol.SymbolInformation{
				BaseSymbolInformation: protocol.BaseSymbolInformation{Name: sym.Name, Kind: lspSymbolKind(sym.Kind)},
				Location: protocol.Location{
					URI:   docURI,
					Range: pos.rangeOf(sym.DeclSpan),
				},
			}
			if container != "" {
				info.ContainerName = new(container)
			}
			*out = append(*out, info)
		}
		if sym.Scope != nil {
			collectWorkspaceSymbols(sym.Scope, sym.Name, query, pos, docURI, out)
		}
	}
	for _, child := range scope.Children() {
		if isAnnotationBodyScope(child) || isStatementBodyScope(child) {
			collectWorkspaceSymbols(child, container, query, pos, docURI, out)
		}
	}
}
