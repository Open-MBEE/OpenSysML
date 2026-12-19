package grpc

import (
	"context"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

const elementIDOwners = `package Owners {
	private import ScalarValues::*;

	part def Plant;
	action def Settle;
	constraint def Bounded;
	constraint bounded : Bounded;
	constraint tight : Bounded;

	action def Monitor {
		attribute count : Integer = 0;
		first start;
		action named;
		action wait while count < 10 {
			action poll;
		}
		action again while count < 20 {
			action poll; // again
		}
		action sweep for i in 1..3 {
			action step;
		}
		action choose if count > 5 {
			action raise;
		} else {
			action lower;
		}
		succession first start then named;
		succession first named then wait;
		succession first wait then again;
		succession first again then sweep;
		succession first sweep then choose;
	}
	action def Acquire {
		action position;
		succession 'start to position' first start then position;
	}
	state def Burner {
		state running {
			entry action ignite;
			do action : Settle; // do
			exit action : Settle; // exit
		}
		state idle {
			entry action ignite; // idle
		}
	}
	requirement def LevelReq {
		subject plant : Plant;
		require bounded;
		assume tight;
	}
	part plant : Plant {
		perform Monitor::named;
	}
	requirement def Safe;
	requirement safe : Safe;
	satisfy requirement kept : Safe by plant;
	satisfy safe by plant; // unnamed
}`

// TestRenderedElementIDsUnderEveryOwnerKind pins the element id of a node under each kind of owner
// to the id the API element form writes, which GetElementProperties reads the element back by: an
// owner with a name, the unnamed body of a loop or a conditional, a state's entry, do and exit
// actions, and the usages `require x;`, `assume x;` and `perform x;` declare under the name of x. Members of
// one name under two unnamed owners have ids of their own, an element its owner's declaration
// implies (a satisfied subject) has the id minted under its owner's, and the start a succession
// leaves is the library action every action inherits.
func TestRenderedElementIDsUnderEveryOwnerKind(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 4)
	closeAtEnd(t, srv)
	parsed, _ := parseContent(t, srv, elementIDOwners)
	ids := map[string]string{}
	relationships := map[string]bool{}
	for _, kind := range []view.EdgeKind{view.EdgeTyping, view.EdgeSpecialization, view.EdgeSubsetting, view.EdgeRedefinition, view.EdgeReferenceSubsetting, view.EdgeImport, view.EdgeExpose} {
		relationships[kind.String()] = kind.DrawsRelationship()
	}
	for _, kind := range view.Kinds() {
		if !kind.Supported() {
			continue
		}
		rendered, err := srv.RenderView(context.Background(), &pb.RenderViewRequest{ModelHash: parsed.ModelHash, View: "#" + string(kind) + ":Owners"})
		if err != nil {
			continue
		}
		record := func(origin *pb.Span, id string) {
			if origin == nil || id == "" {
				return
			}
			// A declaration is told by the text from where it starts to the end of its line.
			at := strings.Split(elementIDOwners, "\n")[origin.StartLine-1][origin.StartCol-1:]
			if other, ok := ids[at]; ok && other != id {
				t.Errorf("%q has the element ids %q and %q", at, other, id)
			}
			ids[at] = id
		}
		for _, node := range rendered.Nodes {
			record(node.Origin, node.ElementId)
		}
		for _, edge := range rendered.Edges {
			// A relationship's edge is drawn at the declaration stating it, an element of its own.
			if !relationships[edge.Kind] {
				record(edge.Origin, edge.ElementId)
			}
		}
	}
	for _, c := range []struct{ owner, declaration, want string }{
		{"a named owner", "action named;", "Owners__Monitor__named"},
		{"a named owner, by a statement", "first start;", "Owners__Monitor___401"},
		{"a while loop's body", "action poll;", "Owners__Monitor__wait___400__poll"},
		{"another loop's body, a member of the same name", "action poll; // again", "Owners__Monitor__again___400__poll"},
		{"a for loop's body", "action step;", "Owners__Monitor__sweep___400__step"},
		{"a conditional's then body", "action raise;", "Owners__Monitor__choose___400___400__raise"},
		{"a conditional's else body", "action lower;", "Owners__Monitor__choose___400___401__lower"},
		{"a state's entry", "action ignite;", "Owners__Burner__running___400__ignite"},
		{"another state's entry, an action of the same name", "action ignite; // idle", "Owners__Burner__idle___400__ignite"},
		{"a state's do", "action : Settle; // do", "Owners__Burner__running___401__doAction"},
		{"a state's exit", "action : Settle; // exit", "Owners__Burner__running___402__exitAction"},
		{"a required constraint", "require bounded;", "Owners__LevelReq___401"},
		{"an assumed constraint", "assume tight;", "Owners__LevelReq___402"},
		{"a performed action", "perform Monitor::named;", "Owners__plant__named"},
		{"a succession from start, the library's start action", "start then position;", "9a0d2905-0f9c-5bb4-af74-9780d6db1817"},
		{"a named satisfy usage, its subject", "plant;", "Owners__kept_subject"},
		{"an unnamed satisfy usage, its subject", "plant; // unnamed", "Owners___4014_subject"},
	} {
		got, ok := ids[c.declaration]
		if !ok {
			t.Errorf("%s: no rendering draws %q with an element id", c.owner, c.declaration)
			continue
		}
		if got != c.want {
			t.Errorf("%s: %q has element id %q, want %q", c.owner, c.declaration, got, c.want)
		}
		resp, err := srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
			ModelHash: parsed.ModelHash, ElementId: got, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID,
		})
		if err != nil || resp.Error != "" || resp.Element.GetId() != got {
			t.Errorf("%s: GetElementProperties(%q) = %q, %v %q; want that element", c.owner, got, resp.GetElement().GetId(), err, resp.GetError())
		}
	}
}
