package grpc

import (
	"context"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// Nothing a document the model is read without declares is drawn with an id, its relationships
// included: no lookup reads one back.
func TestRenderedElementsOfAnExcludedDocumentCarryNoID(t *testing.T) {
	t.Parallel()
	r := parseDocumentsForElementProperties(t,
		&pb.SourceDocument{Name: "v.sysml", Source: &pb.SourceDocument_Content{Content: "package V { part def Kept; view v { expose C::**; expose V::Kept; } }"}},
		&pb.SourceDocument{Name: "c.sysml", Source: &pb.SourceDocument_Content{Content: "package C { part def Base; part def Broken :> Base { part inner : Base; } part def Bad { ; }"}},
	)
	rendered, err := r.srv.RenderView(context.Background(), &pb.RenderViewRequest{ModelHash: r.hash, View: "V::v"})
	if err != nil {
		t.Fatalf("RenderView: %v", err)
	}
	kept, edges := false, 0
	for _, node := range rendered.Nodes {
		switch {
		case strings.HasSuffix(node.Origin.GetFile(), "c.sysml"):
			if node.ElementId != "" {
				t.Errorf("the %s %s of the excluded document is drawn as %q", node.Kind, node.Name, node.ElementId)
			}
		case strings.Contains(node.Name, "Kept"):
			kept = node.ElementId != ""
		}
	}
	for _, edge := range rendered.Edges {
		if relationshipEdgeKinds[edge.Kind] {
			edges++
			if edge.ElementId != "" {
				t.Errorf("the %s edge of the excluded document is drawn as %q", edge.Kind, edge.ElementId)
			}
		}
	}
	if !kept || edges < 2 {
		t.Fatalf("Kept carries an id: %v, and %d relationship edges of the excluded document are drawn, want 2 or more", kept, edges)
	}
}
