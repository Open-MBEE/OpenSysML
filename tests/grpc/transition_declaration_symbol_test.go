package grpc_test

import (
	"context"
	"fmt"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
)

// A transition that declares itself before `first` (SysML v2 8.2.2.18.3 TransitionUsage) answers
// its multiplicity part as the same declaration with no ends does, and as the element form writes it.
func TestGRPCTransitionDeclarationAnswersItsMultiplicityPart(t *testing.T) {
	srv, err := grpc.NewService(4, "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	parsed, err := srv.ParseFile(ctx, &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: `package P {
	action def T;
	state def S {
		state a;
		state b;
		transition t : T [2] ordered first a then b;
		transition u : T [2] ordered;
		transition v nonunique first a then b;
		transition w first a then b;
	}
}`}, Language: "sysml"})
	if err != nil || parsed.GetError() != "" {
		t.Fatalf("ParseFile: %v %s", err, parsed.GetError())
	}
	for _, tc := range []struct{ id, bounds, ordered, unique string }{
		{"P::S::t", "2..2", "true", "true"},
		{"P::S::u", "2..2", "true", "true"},
		{"P::S::v", "", "false", "false"},
		{"P::S::w", "", "false", "true"},
	} {
		resp, err := srv.GetSymbol(ctx, &pb.GetSymbolRequest{ModelHash: parsed.GetModelHash(), SymbolId: tc.id})
		if err != nil || resp.GetError() != "" {
			t.Fatalf("GetSymbol(%s): %v %s", tc.id, err, resp.GetError())
		}
		bounds := ""
		if m := resp.GetSymbol().GetMultiplicity(); m != nil {
			bounds = m.GetLower() + ".." + m.GetUpper()
		}
		if bounds != tc.bounds {
			t.Errorf("GetSymbol(%s) multiplicity = %q, want %q", tc.id, bounds, tc.bounds)
		}
		props, err := srv.GetElementProperties(ctx, &pb.GetElementPropertiesRequest{
			ModelHash: parsed.GetModelHash(), ElementId: tc.id, Properties: []string{"isOrdered", "isUnique", "multiplicity"},
		})
		if err != nil || props.GetError() != "" {
			t.Fatalf("GetElementProperties(%s): %v %s", tc.id, err, props.GetError())
		}
		got := map[string]string{}
		for _, p := range props.GetProperties() {
			got[p.GetName()] = fmt.Sprint(len(p.GetValues()))
			if len(p.GetValues()) == 1 && p.GetName() != "multiplicity" {
				got[p.GetName()] = fmt.Sprint(p.GetValues()[0].GetBoolValue())
			}
		}
		states := "0"
		if tc.bounds != "" {
			states = "1"
		}
		if got["isOrdered"] != tc.ordered || got["isUnique"] != tc.unique || got["multiplicity"] != states {
			t.Errorf("GetElementProperties(%s) = %v, want isOrdered %s, isUnique %s, %s multiplicity", tc.id, got, tc.ordered, tc.unique, states)
		}
	}
}
