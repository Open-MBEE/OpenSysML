//go:build !sysml_lsp_core

package lsp

import (
	"testing"

	"go.lsp.dev/protocol"
)

// An import whose file is given twice, or not at all, or whose seed meets a
// document that holds text, is the client's mistake.
func TestImportDiagramInvalidParams(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "plant.sysml", plantModel)
	doc := protocol.TextDocumentIdentifier{URI: docURI}
	exported, err := s.Render(&RenderParams{TextDocument: doc, View: "PlantViews::loopView", Form: "drawio"})
	if err != nil {
		t.Fatal(err)
	}
	for what, params := range map[string]*ImportDiagramParams{
		"path and content": {TextDocument: doc, Path: "a.drawio", Content: "b"},
		"no file":          {TextDocument: doc},
		"seed over text":   {TextDocument: doc, Content: exported.Artifact, Seed: "Seeded"},
	} {
		_, err := s.ImportDiagram(params)
		wantInvalidParams(t, what, err)
	}
}
