package grpc

import (
	"context"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// libraryRendering draws everything under the library package pkg and returns a reader of ids.
func libraryRendering(t *testing.T, pkg string) (*pb.RenderViewResponse, func(id string) *pb.GetElementPropertiesResponse) {
	t.Helper()
	srv := mustNewService(t, 4)
	closeAtEnd(t, srv)
	parsed, _ := parseContent(t, srv, "package P {\n\tview v { expose "+pkg+"::**; }\n}\n")
	rendered, err := srv.RenderView(context.Background(), &pb.RenderViewRequest{ModelHash: parsed.ModelHash, View: "P::v", Ports: "full"})
	if err != nil {
		t.Fatalf("RenderView: %v", err)
	}
	return rendered, func(id string) *pb.GetElementPropertiesResponse {
		t.Helper()
		resp, err := srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
			ModelHash: parsed.ModelHash, ElementId: id, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID,
		})
		if err != nil {
			t.Fatalf("GetElementProperties(%q): %v", id, err)
		}
		return resp
	}
}

// The subject a library `satisfy ... by` clause declares is drawn with the id its document's form
// mints for it under the satisfy usage, which reads back as that ReferenceUsage.
func TestRenderedLibrarySatisfySubjectReadsBack(t *testing.T) {
	t.Parallel()
	rendered, read := libraryRendering(t, "Views")
	var checked int
	for _, node := range rendered.Nodes {
		if node.Kind != "reference usage" || !strings.HasSuffix(node.Origin.GetFile(), "Views.sysml") || node.Origin.GetStartLine() != 37 {
			continue
		}
		checked++
		if resp := read(node.ElementId); resp.Error != "" || resp.Element.GetId() != node.ElementId || resp.Element.GetMetaclass() != "ReferenceUsage" {
			t.Errorf("the satisfy subject at Views.sysml:37 is drawn as %q, which reads back as %+v %q", node.ElementId, resp.GetElement(), resp.GetError())
		}
	}
	if checked == 0 {
		t.Fatal("no satisfy subject drawn at Views.sysml:37")
	}
}

// A feature a library annotation's body binds is drawn with its own id, one per annotation, not
// the id of the metadata definition's feature it redefines.
func TestRenderedLibraryAnnotationBodyFeaturesAreTheirOwn(t *testing.T) {
	t.Parallel()
	rendered, read := libraryRendering(t, "NPR7123")
	kinds := map[string]string{}
	for _, node := range rendered.Nodes {
		kinds[node.Id] = node.Kind
	}
	drawn := map[string]string{}
	for _, node := range rendered.Nodes {
		if node.Name != "review" || kinds[node.Parent] != "metadata usage" {
			continue
		}
		if other, ok := drawn[node.ElementId]; ok && other != node.Parent {
			t.Fatalf("the `review` of the annotations %s and %s are both drawn as %q", other, node.Parent, node.ElementId)
		}
		drawn[node.ElementId] = node.Parent
		resp := read(node.ElementId)
		if resp.Error != "" || resp.Element.GetId() != node.ElementId || resp.Element.GetQualifiedName() == "NPR7123::MaturityExpectation::review" {
			t.Fatalf("the `review` an annotation binds at line %d is drawn as %q, which reads back as %+v %q",
				node.Origin.GetStartLine(), node.ElementId, resp.GetElement(), resp.GetError())
		}
	}
	if len(drawn) < 2 {
		t.Fatalf("%d `review` bindings drawn, want one per annotation", len(drawn))
	}
}

// The import a library package declares has the id its document's form writes for it.
func TestLibraryImportIDReadsBack(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 4)
	closeAtEnd(t, srv)
	parsed, cached := parseContent(t, srv, "package P;\n")
	found := cached.Index.LookupQualified("ScalarValues")
	if len(found) != 1 || found[0].Scope == nil || len(found[0].Scope.Imports()) == 0 {
		t.Fatalf("ScalarValues declares no import: %v", found)
	}
	id := cached.renderElementIDs().ImportID(found[0], found[0].Scope.Imports()[0])
	resp, err := srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
		ModelHash: parsed.ModelHash, ElementId: id, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID,
	})
	if err != nil || id == "" || resp.Error != "" || resp.Element.GetId() != id || resp.Element.GetMetaclass() != "MembershipImport" {
		t.Fatalf("the import of ScalarValues is drawn as %q, which reads back as %+v, %v %q", id, resp.GetElement(), err, resp.GetError())
	}
}
