//go:build !sysml_lsp_core

package lsp

import (
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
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

// An edit whose operation the server cannot read, an unknown kind or a
// declaredIn naming no held document, is the client's mistake.
func TestApplyModelEditInvalidParams(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "vehicle.sysml", editModel)
	for what, op := range map[string]ModelEditOperation{
		"unknown kind":       {Kind: "explode", Target: "Vehicle"},
		"unheld declaredIn":  {Kind: EditSetLayout, Target: "Vehicle", DeclaredIn: uri.URI(uri.File("elsewhere.sysml")), Digest: "d", Layout: &ModelEditLayout{X: float(1), Y: float(2)}},
		"misplaced declared": {Kind: EditRename, Target: "Vehicle", DeclaredIn: uri.URI(docURI), Digest: "d", NewName: "Car"},
	} {
		t.Run(what, func(t *testing.T) {
			_, err := s.ApplyModelEdit(&ApplyModelEditParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
				Version:      1,
				Operations:   []ModelEditOperation{op},
			})
			wantInvalidParams(t, what, err)
		})
	}
}
