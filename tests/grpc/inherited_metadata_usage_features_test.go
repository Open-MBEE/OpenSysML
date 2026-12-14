package grpc_test

import (
	"context"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
)

// A metadata usage in a library type's body is owned through an OwningMembership, so a type
// inheriting from it gains a membership but no feature (KerML 8.3.3.1.10 Type::inheritedFeature).
func TestGRPCElementPropertiesInheritNoFeatureFromALibraryAnnotation(t *testing.T) {
	srv, err := grpc.NewService(4, "test")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: `package Probe {
	private import NPR7123::*;
	item plain : WorkProduct;
	item typed : StakeholderIdentificationAndExpectationsDefinition;
	item def Plain :> WorkProduct;
	item def Sub :> StakeholderIdentificationAndExpectationsDefinition;
}`}, Language: "sysml"})
	if err != nil || parsed.GetError() != "" {
		t.Fatalf("ParseFile: %v %s", err, parsed.GetError())
	}
	annotations := func(ids []string) []string {
		var kept []string
		for _, id := range ids {
			if strings.Contains(id, "/MetadataUsage[") {
				kept = append(kept, id)
			}
		}
		return kept
	}
	for _, pair := range [][2]string{{"Probe::typed", "Probe::plain"}, {"Probe::Sub", "Probe::Plain"}} {
		for _, property := range []string{"inheritedFeature", "feature", "featureMembership"} {
			got := elementPropertyIDs(t, srv, parsed.ModelHash, pair[0], property)
			plain := elementPropertyIDs(t, srv, parsed.ModelHash, pair[1], property)
			if len(got) != len(plain) {
				t.Errorf("%s.%s has %d entries, want the %d of %s: annotations %v", pair[0], property, len(got), len(plain), pair[1], annotations(got))
			}
		}
		inherited := elementPropertyIDs(t, srv, parsed.ModelHash, pair[0], "inheritedMembership")
		plain := elementPropertyIDs(t, srv, parsed.ModelHash, pair[1], "inheritedMembership")
		if len(inherited) != len(plain)+6 {
			t.Errorf("%s.inheritedMembership has %d entries, want the documentation and five annotations more than the %d of %s", pair[0], len(inherited), len(plain), pair[1])
		}
	}
}
