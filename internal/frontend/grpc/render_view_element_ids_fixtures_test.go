package grpc

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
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
		for _, v := range views {
			rendered, err := srv.RenderView(context.Background(), &pb.RenderViewRequest{ModelHash: parsed.ModelHash, View: v, Ports: "full"})
			if err != nil {
				continue
			}
			check := func(what string, origin *pb.Span, id string) {
				t.Helper()
				if origin == nil || origin.File == "" {
					return
				}
				sf := cached.document(origin.File)
				root := cached.Index.DocumentRoot(origin.File)
				if sf == nil || root == nil {
					return
				}
				start := sf.Lines().OffsetAt(source.Pos{Line: int(origin.StartLine), Col: int(origin.StartCol)})
				end := sf.Lines().OffsetAt(source.Pos{Line: int(origin.EndLine), Col: int(origin.EndCol)})
				sym := root.DeclaredAt(source.Span{Offset: start, Len: end - start})
				if sym == nil {
					return
				}
				want, ok := reader.ids.Of(sym)
				if !ok {
					return
				}
				checked++
				if id != want {
					t.Errorf("%s %s: %s at %d:%d has element id %q, want the element form's %q", name, v, what, origin.StartLine, origin.StartCol, id, want)
					return
				}
				resp, err := srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
					ModelHash: parsed.ModelHash, ElementId: id, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID,
				})
				if err != nil || resp.Error != "" || resp.Element.GetId() != id {
					t.Errorf("%s %s: GetElementProperties(%q) of %s = %q, %v %q; want that element", name, v, id, what, resp.GetElement().GetId(), err, resp.GetError())
				}
			}
			for _, node := range rendered.Nodes {
				check("node "+node.Name, node.Origin, node.ElementId)
			}
			for _, edge := range rendered.Edges {
				check("edge "+edge.Kind, edge.Origin, edge.ElementId)
			}
		}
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
