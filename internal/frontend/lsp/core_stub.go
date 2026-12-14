//go:build sysml_lsp_core

package lsp

import (
	"context"

	"go.lsp.dev/jsonrpc2"
)

// The lean language server keeps the standard LSP surface and the related-elements method;
// the diagram, document, debug, model-edit and import-diagram extensions are native-only.
type debugService struct{}

func newDebugService() *debugService { return &debugService{} }

func (s *Server) debugHandler(inner jsonrpc2.Handler) jsonrpc2.Handler         { return inner }
func (s *Server) renderHandler(inner jsonrpc2.Handler) jsonrpc2.Handler        { return inner }
func (s *Server) importDiagramHandler(inner jsonrpc2.Handler) jsonrpc2.Handler { return inner }
func (s *Server) modelEditHandler(inner jsonrpc2.Handler) jsonrpc2.Handler     { return inner }

func (s *Server) debugEdit(ctx context.Context, closed string, edit func()) { edit() }

func (s *Server) debugSessionsEnded(ctx context.Context, reason string) {
	// The lean build runs no debug sessions to end.
}

func (s *Server) queueRenderChanged(ctx context.Context, name string) {
	// The lean build draws no diagrams to notify of a change.
}

// customCapabilities is the custom-method vocabulary this build serves.
func customCapabilities() map[string]any {
	return map[string]any{
		"openSysmlStdlibContent":  true,
		RelatedElementsCapability: relatedKindNames(),
	}
}
