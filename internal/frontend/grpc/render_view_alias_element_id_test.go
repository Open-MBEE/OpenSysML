package grpc

import (
	"context"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// An alias named like a positional address ('@0') is drawn under the id of its membership, which
// keeps the name apart from the address `@0` and is what GetSymbol reads the alias back by.
func TestRenderedAliasNamedLikeAPositionKeepsItsOwnElementID(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 4)
	closeAtEnd(t, srv)
	parsed, cached := parseContent(t, srv, `package Aliases {
	package Lib {
		part def Valve;
	}
	package Uses {
		alias '@0' for Lib;
		alias plain for Lib;
	}
	package Diagrams {
		private import Views::*;
		private import StandardViewDefinitions::*;
		view packages : GeneralView {
			filter @SysML::Package;
			expose Aliases;
			expose Lib;
			expose Uses;
		}
	}
}`)
	reader := cached.elementReader()
	want := map[string]string{}
	for _, name := range []string{"@0", "plain"} {
		syms := cached.Index.LookupQualified("Aliases::Uses::" + name)
		if len(syms) != 1 {
			t.Fatalf("alias %q: %d symbols, want one", name, len(syms))
		}
		id, ok := reader.ids.Of(syms[0])
		if !ok {
			t.Fatalf("the element form writes no id for the alias %q", name)
		}
		want[name] = id
	}
	if want["@0"] == "Aliases__Uses___400" {
		t.Fatalf("the element form writes the alias '@0' as the address @0: %q", want["@0"])
	}
	rendered, err := srv.RenderView(context.Background(), &pb.RenderViewRequest{ModelHash: parsed.ModelHash, View: "Aliases::Diagrams::packages"})
	if err != nil {
		t.Fatalf("RenderView: %v", err)
	}
	got := map[string]string{}
	for _, edge := range rendered.Edges {
		if edge.Kind == "unowned membership" {
			got[edge.Label] = edge.ElementId
		}
	}
	for name, id := range want {
		if got[name] != id {
			t.Errorf("the alias %q is drawn with element id %q, want the element form's %q (edges %v)", name, got[name], id, got)
		}
	}
}
