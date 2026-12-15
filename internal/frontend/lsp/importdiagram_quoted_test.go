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
	t.Parallel()
	s, docURI := renderServer(t, "q.sysml", quotedViewModel)
	doc := protocol.TextDocumentIdentifier{URI: docURI}
	for _, named := range []string{"'my model'::structure", "my model::structure"} {
		out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Content: drawnFromScratch, View: named, Structure: true, DryRun: true})
		if err != nil {
			t.Fatalf("view %s: %v", named, err)
		}
		if out.View != named || out.Edit == nil || len(out.Refused) != 0 {
			t.Fatalf("view %s: result = %+v, want a planned edit into the view as named", named, out)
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
	// The export stamps the notation's spelling; the view asked for unquoted is that page's.
	unquoted, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Content: exported.Artifact, View: "my model::structure"})
	if err != nil || unquoted.View != "'my model'::structure" || len(unquoted.Edits) != 0 {
		t.Errorf("an untouched export asked for unquoted imports %+v (error %v), want nothing from 'my model'::structure", unquoted, err)
	}
}

const apostropheNamedModel = `package '\'q\'' {
	view structure {
		expose '\'q\''::**;
		render Views::asInterconnectionDiagram;
	}
}
package q {
	view structure {
		expose q::**;
		render Views::asInterconnectionDiagram;
	}
}
`

// A name that is itself written between apostrophes is the view opensysml/views lists, not the notation
// for the name inside them: a drawing sent to it is not declared in the other package.
func TestImportDiagramPrefersTheViewNamedAsListed(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "a.sysml", apostropheNamedModel)
	doc := protocol.TextDocumentIdentifier{URI: docURI}
	var listed []string
	for _, info := range s.Views(&ViewsParams{TextDocument: doc}).Views {
		listed = append(listed, info.Name)
	}
	if len(listed) != 2 || listed[0] != "'q'::structure" || listed[1] != "q::structure" {
		t.Fatalf("views listed as %q, want 'q'::structure and q::structure", listed)
	}
	for named, declaredAfter := range map[string]string{"'q'::structure": "package '\\'q\\'' {", "q::structure": "package q {"} {
		out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Content: drawnFromScratch, View: named, Structure: true, DryRun: true})
		if err != nil || out.Edit == nil {
			t.Fatalf("view %s: result %+v, error %v", named, out, err)
		}
		applied := applyWorkspaceEdit(t, apostropheNamedModel, out.Edit, docURI)
		body := applied[strings.Index(applied, declaredAfter):]
		if end := strings.Index(body, "\n}\n"); !strings.Contains(body[:end], "part pump;") {
			t.Errorf("view %s: pump is not declared in %s\n%s", named, declaredAfter, applied)
		}
	}
}

const seedOfRover = "package Rover {\n\tview structure {\n\t\texpose Rover::**;\n\t\trender Views::asInterconnectionDiagram;\n\t}\n}\n"

// A document holding nothing is imported into as if it held the seed: the edit writes the seed and what
// the file draws over the blanks the document holds, and the document itself is left as it was.
func TestImportDiagramSeedsADocumentHoldingNothing(t *testing.T) {
	t.Parallel()
	const blanks = "  \n\t\n"
	s, docURI := renderServer(t, "rover.sysml", blanks)
	doc := protocol.TextDocumentIdentifier{URI: docURI}
	held := s.ws.Document(uriToName(docURI))
	out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Content: drawnFromScratch, View: "Rover::structure", Structure: true, DryRun: true, Seed: seedOfRover})
	if err != nil {
		t.Fatal(err)
	}
	if out.View != "Rover::structure" || len(out.Refused) != 0 {
		t.Fatalf("result = %+v, want a planned edit into Rover::structure", out)
	}
	applied := applyWorkspaceEdit(t, blanks, out.Edit, docURI)
	if !strings.HasPrefix(applied, "package Rover {") || !strings.Contains(applied, "part pump;") || !strings.Contains(applied, "view structure {") {
		t.Errorf("the edit of the blank document does not write the seed and the pump:\n%s", applied)
	}
	if now := s.ws.Document(uriToName(docURI)); now != held || string(now.Content) != blanks {
		t.Errorf("the document is no longer the one held: %q", now.Content)
	}
	if views := s.Views(&ViewsParams{TextDocument: doc}).Views; len(views) != 0 {
		t.Errorf("the seed's view is still declared: %+v", views)
	}
	if _, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Content: drawnFromScratch, View: "Rover::structure", Structure: true, DryRun: true}); err == nil {
		t.Error("the view of the seed is found without the seed")
	}
}

// A seed is not written over text: a document that holds any is refused.
func TestImportDiagramRefusesASeedOverText(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "q.sysml", quotedViewModel)
	_, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, Content: drawnFromScratch,
		View: "Rover::structure", Structure: true, DryRun: true, Seed: seedOfRover})
	if err == nil || !strings.Contains(err.Error(), "holds text") {
		t.Errorf("error = %v, want the seed refused over a document that holds text", err)
	}
}
