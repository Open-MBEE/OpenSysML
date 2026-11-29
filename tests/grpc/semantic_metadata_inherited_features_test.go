package grpc_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
)

// semanticMetadataBaseModel annotates definitions and usages with semantic metadata whose
// baseType is a definition or a usage, bound directly, by inheritance or by a conditional.
const semanticMetadataBaseModel = `package Probe {
	private import Metaobjects::SemanticMetadata;
	part def Leaf;
	part def Base { part child : Leaf [0..1]; }
	part def Other { part other : Leaf; }
	part baseUsage : Other { part viaUsage : Leaf; }
	metadata def Marker :> SemanticMetadata {
		:>> baseType = Base meta SysML::Systems::PartDefinition;
	}
	metadata def Sub :> Marker;
	metadata def UsageMarker :> SemanticMetadata {
		:>> baseType = baseUsage meta SysML::Systems::PartUsage;
	}
	metadata def Either :> SemanticMetadata {
		:>> baseType = if annotatedElement istype SysML::Systems::PartDefinition ?
			Base meta SysML::Systems::PartDefinition else baseUsage meta SysML::Systems::PartUsage;
	}
	metadata def Unrelated;
	alias MarkerAlias for Marker;
	part def Explicit :> Base;
	part def Marked { @Marker; }
	#Marker part def Prefixed;
	part def Inherited { @Sub; }
	part def Aliased { @MarkerAlias; }
	part def Declared :> Other { @Marker; }
	part def FromUsage { @UsageMarker; }
	part subsetting { @UsageMarker; }
	part def EitherDefinition { @Either; }
	part eitherUsage { @Either; }
	part def SubOfMarked :> Marked;
	part typedByMarked : Marked;
	part usageOfDefinition { @Marker; }
	part def Plain { @Unrelated; }
	part def About;
	metadata : Marker about About;
}`

// A type annotated with semantic metadata inherits through the baseType as through a
// declared specialization (SysML v2 7.27.3), agreeing with the symbol's inherited members.
func TestGRPCElementPropertiesInheritThroughSemanticMetadataBaseType(t *testing.T) {
	srv, err := grpc.NewService(4, "test")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: semanticMetadataBaseModel}, Language: "sysml"})
	if err != nil || parsed.GetError() != "" {
		t.Fatalf("ParseFile: %v %s", err, parsed.GetError())
	}
	const child, other, viaUsage = "Probe::Base::child", "Probe::Other::other", "Probe::baseUsage::viaUsage"
	// named keeps the model's own named features, leaving out the library's and the annotations.
	named := func(ids []string) []string {
		var kept []string
		for _, id := range ids {
			if strings.HasPrefix(id, "Probe::") && !strings.Contains(id, "@") {
				kept = append(kept, id)
			}
		}
		return kept
	}
	cases := []struct {
		id        string
		inherited []string
	}{
		{"Probe::Explicit", []string{child}},
		{"Probe::Marked", []string{child}},
		{"Probe::Prefixed", []string{child}},
		{"Probe::Inherited", []string{child}},
		{"Probe::Aliased", []string{child}},
		{"Probe::Declared", []string{other, child}},
		{"Probe::FromUsage", []string{other}},
		{"Probe::subsetting", []string{viaUsage, other}},
		{"Probe::EitherDefinition", []string{child}},
		{"Probe::eitherUsage", []string{viaUsage, other}},
		{"Probe::SubOfMarked", []string{child}},
		{"Probe::typedByMarked", []string{child}},
		{"Probe::usageOfDefinition", nil},
		{"Probe::Plain", nil},
		{"Probe::About", nil},
	}
	for _, tc := range cases {
		for _, property := range []string{"inheritedFeature", "feature"} {
			if got := named(elementPropertyIDs(t, srv, parsed.ModelHash, tc.id, property)); !slices.Equal(got, tc.inherited) {
				t.Errorf("%s.%s = %v, want %v", tc.id, property, got, tc.inherited)
			}
		}
		if got := named(memberIDs(t, srv, parsed.ModelHash, tc.id)); !slices.Equal(got, tc.inherited) {
			t.Errorf("%s symbol members = %v, want %v", tc.id, got, tc.inherited)
		}
	}
	marked := elementPropertyIDs(t, srv, parsed.ModelHash, "Probe::Marked", "inheritedFeature")
	explicit := elementPropertyIDs(t, srv, parsed.ModelHash, "Probe::Explicit", "inheritedFeature")
	if !slices.Equal(marked, explicit) {
		t.Errorf("Marked inherits %d features, want the %d Explicit inherits in the same order", len(marked), len(explicit))
	}
	if owned := elementPropertyIDs(t, srv, parsed.ModelHash, "Probe::Marked", "ownedSpecialization"); len(owned) != 0 {
		t.Errorf("Marked.ownedSpecialization = %v, want none for the implied general", owned)
	}
}
