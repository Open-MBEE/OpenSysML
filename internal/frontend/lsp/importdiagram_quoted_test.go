//go:build !sysml_lsp_core

package lsp

import (
	"strings"
	"testing"

	"go.lsp.dev/protocol"
)

const quotedViewModel = `package 'my model' {
	view structure {
		expose 'my model'::**;
		render Views::asInterconnectionDiagram;
	}
	part engine;
}
`

const drawnFromScratch = `<mxfile><diagram name="Page-1"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/>
<mxCell id="a" value="«part» pump" style="rounded=1;" vertex="1" parent="1"><mxGeometry x="40" y="40" width="140" height="60" as="geometry"/></mxCell>
</root></mxGraphModel></diagram></mxfile>`

// A view is named to the import as the notation writes it, which is how an export stamps it,
// and as opensysml/views lists it; both name the view of a package whose name is quoted.
func TestImportDiagramReadsAViewNameAsTheNotationWritesIt(t *testing.T) {
	s, docURI := renderServer(t, "q.sysml", quotedViewModel)
	doc := protocol.TextDocumentIdentifier{URI: docURI}
	for _, named := range []string{"'my model'::structure", "my model::structure"} {
		out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Content: drawnFromScratch, View: named, Structure: true, DryRun: true})
		if err != nil {
			t.Fatalf("view %s: %v", named, err)
		}
		if out.View != "'my model'::structure" || out.Edit == nil || len(out.Refused) != 0 {
			t.Fatalf("view %s: result = %+v, want a planned edit into 'my model'::structure", named, out)
		}
		if applied := applyWorkspaceEdit(t, quotedViewModel, out.Edit, docURI); !strings.Contains(applied, "part pump;") {
			t.Errorf("view %s: the edit declares no pump:\n%s", named, applied)
		}
	}
	exported, err := s.Render(&RenderParams{TextDocument: doc, View: "my model::structure", Form: "drawio"})
	if err != nil {
		t.Fatal(err)
	}
	untouched, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Content: exported.Artifact})
	if err != nil {
		t.Fatalf("an untouched export: %v", err)
	}
	if untouched.View != "'my model'::structure" || len(untouched.Edits) != 0 {
		t.Errorf("an untouched export imports %+v, want nothing", untouched)
	}
}
