package grpc

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// TestRenderedElementIDsAreTheElementFormIDs renders every view of every view fixture, and each
// fixture's top-level elements in every kind, and holds the element id of each node and edge drawn
// for a declaration to the id the API element form writes for it, which GetElementProperties reads
// back by that id: a named or positional declaration's, and those minted under the declaration
// that implies the element (a satisfied subject, a connector's end).
func TestRenderedElementIDsAreTheElementFormIDs(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "ir", "view", "testdata", "*.sysml"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no view fixtures: %v", err)
	}
	srv := mustNewService(t, 4)
	t.Cleanup(srv.Close)
	var checked int
	counts, failures, examples := map[string]int{}, map[string]int{}, map[string]string{}
	fail := func(what, example string) {
		if failures[what]++; failures[what] == 1 {
			examples[what] = example
		}
	}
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
		reader := cached.elementReader()
		if reader.ids == nil || reader.idsRefusal != nil {
			continue
		}
		var views []string
		for _, doc := range cached.Documents {
			root := cached.Index.DocumentRoot(doc.Source.Name())
			views = append(views, declaredViews(cached.Index, root)...)
			for _, top := range root.AllMembers() {
				if !top.Named() {
					continue
				}
				for _, kind := range view.Kinds() {
					if kind.Supported() {
						views = append(views, "#"+string(kind)+":"+cached.Index.GetFQN(top))
					}
				}
			}
		}
		checkRendering := func(v string, rendered *pb.RenderViewResponse) {
			check := func(what, id string) {
				checked++
				counts[what]++
				if id == "" {
					fail(what+": no element id", name+" "+v)
					return
				}
				resp, err := srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
					ModelHash: parsed.ModelHash, ElementId: id, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID,
				})
				if err != nil || resp.Error != "" || resp.Element.GetId() != id {
					fail(what+": id does not read back", fmt.Sprintf("%s %s: GetElementProperties(%q) = %q, %v %q", name, v, id, resp.GetElement().GetId(), err, resp.GetError()))
				}
			}
			for _, node := range rendered.Nodes {
				check("node "+node.Kind, node.ElementId)
				for _, port := range node.Ports {
					check("port of node "+node.Kind, port.ElementId)
				}
			}
			for _, edge := range rendered.Edges {
				check("edge "+edge.Kind, edge.ElementId)
			}
		}
		for _, v := range views {
			requests := []*pb.RenderViewRequest{
				{ModelHash: parsed.ModelHash, View: v, Ports: "full"},
				{ModelHash: parsed.ModelHash, View: v, Ports: "full", Show: []string{"all"}, Compartments: "most"},
				{ModelHash: parsed.ModelHash, View: v, Compartments: "ports"},
			}
			for _, request := range requests {
				rendered, err := srv.RenderView(context.Background(), request)
				if err != nil {
					continue
				}
				checkRendering(v, rendered)
			}
		}
	}
	for _, what := range slices.Sorted(maps.Keys(failures)) {
		t.Errorf("%d x %s, e.g. %s", failures[what], what, examples[what])
	}
	for _, what := range slices.Sorted(maps.Keys(counts)) {
		t.Logf("%d x %s", counts[what], what)
	}
	if checked == 0 {
		t.Fatal("no rendered element was checked")
	}
}

// declaredViews are the qualified names of the views declared under scope.
func declaredViews(index *symbols.Index, scope *symbols.Scope) []string {
	var views []string
	for _, sym := range scope.AllMembers() {
		if semantics.IsView(sym) && sym.Named() {
			views = append(views, index.GetFQN(sym))
		}
		if sym.Scope != nil {
			views = append(views, declaredViews(index, sym.Scope)...)
		}
	}
	return views
}
