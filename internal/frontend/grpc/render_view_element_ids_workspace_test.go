package grpc

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	_ "github.com/Open-MBEE/OpenSysML/internal/doc/queryexec/elementids" // a workspace's renderings read the ids the conversion writes
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// TestWorkspaceRenderingsCarryTheServiceElementIDs renders every view of every view fixture through
// a workspace, as the language server and the CLI do, and holds each node, port and edge to an
// element id the service's rendering of the same view carries: one id per element on every surface
// that links the converter.
func TestWorkspaceRenderingsCarryTheServiceElementIDs(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob(filepath.Join("..", "..", "ir", "view", "testdata", "*.sysml"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no view fixtures: %v", err)
	}
	srv := mustNewService(t, 4)
	closeAtEnd(t, srv)
	var checked int
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(path)
		if name == "notation.sysml" {
			// Written against the grammar on purpose (`behavior def`): the element form does not hold that declaration.
			continue
		}
		parsed, cached := parseContent(t, srv, string(content))
		if reader := cached.elementReader(); reader.ids == nil || reader.idsRefusal != nil {
			continue
		}
		doc := cached.Documents[0].Source.Name()
		workspace := model.NewWorkspace()
		workspace.Open(doc, content, 1)
		for _, v := range declaredViews(cached.Index, cached.Index.DocumentRoot(doc)) {
			served, err := srv.RenderView(context.Background(), &pb.RenderViewRequest{ModelHash: parsed.ModelHash, View: v})
			if err != nil {
				continue
			}
			var want []string
			for _, node := range served.Nodes {
				want = append(want, "node "+node.Id+" = "+node.ElementId)
				for _, port := range node.Ports {
					want = append(want, "port "+port.Id+" = "+port.ElementId)
				}
			}
			for _, edge := range served.Edges {
				want = append(want, "edge "+edge.From+" "+edge.Kind+" "+edge.To+" = "+edge.ElementId)
			}
			rendering, _, err := workspace.RenderView(doc, v)
			if err != nil {
				t.Errorf("%s %s: the workspace does not render what the service does: %v", name, v, err)
				continue
			}
			_, options, err := view.Request{}.Options()
			if err != nil {
				t.Fatal(err)
			}
			data := rendering.DataWith(options)
			var got []string
			for _, node := range data.Nodes {
				got = append(got, "node "+node.ID+" = "+node.ElementID)
				for _, port := range node.Ports {
					got = append(got, "port "+port.ID+" = "+port.ElementID)
				}
			}
			for _, edge := range data.Edges {
				got = append(got, "edge "+edge.From+" "+edge.Kind.String()+" "+edge.To+" = "+edge.ElementID)
			}
			checked += len(got)
			if !slices.Equal(got, want) {
				t.Errorf("%s %s: the workspace's rendering and the service's differ in element ids:\nworkspace %q\nservice   %q", name, v, got, want)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no rendered element was checked")
	}
}
