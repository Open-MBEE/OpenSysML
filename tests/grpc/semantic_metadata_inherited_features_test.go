package grpc_test

import (
	"context"
	"fmt"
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
	metadata def Narrowed :> SemanticMetadata {
		:>> annotatedElement : SysML::Systems::PartDefinition, SysML::Systems::PartUsage;
		:>> baseType = if annotatedElement istype SysML::Systems::PartDefinition ?
			Base meta SysML::Systems::PartDefinition else baseUsage meta SysML::Systems::PartUsage;
	}
	metadata def Renamed :> SemanticMetadata {
		ref marked :>> annotatedElement : SysML::Systems::PartDefinition, SysML::Systems::PartUsage;
		:>> baseType = if marked istype SysML::Systems::PartDefinition ?
			Base meta SysML::Systems::PartDefinition else baseUsage meta SysML::Systems::PartUsage;
	}
	metadata def Looped :> SemanticMetadata {
		@LoopedSub;
		:>> baseType = Base meta SysML::Systems::PartDefinition;
	}
	metadata def LoopedSub :> Looped;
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
	part def NarrowedDefinition { @Narrowed; }
	part narrowedUsage { @Narrowed; }
	part def RenamedDefinition { @Renamed; }
	part renamedUsage { @Renamed; }
	part def ByLooped { @Looped; }
	part def ByLoopedSub { @LoopedSub; }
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
		{"Probe::NarrowedDefinition", []string{child}},
		{"Probe::narrowedUsage", []string{viaUsage, other}},
		{"Probe::RenamedDefinition", []string{child}},
		{"Probe::renamedUsage", []string{viaUsage, other}},
		{"Probe::ByLooped", []string{child}},
		{"Probe::ByLoopedSub", []string{child}},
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
	// A metadata definition annotated by its own subtype is not what the baseType types.
	const binding = "Probe::Looped::baseType"
	for _, tc := range []struct {
		id                 string
		inherited, feature []string
	}{
		{"Probe::Looped", nil, []string{binding}},
		{"Probe::LoopedSub", []string{binding}, []string{binding}},
	} {
		if got := named(elementPropertyIDs(t, srv, parsed.ModelHash, tc.id, "inheritedFeature")); !slices.Equal(got, tc.inherited) {
			t.Errorf("%s.inheritedFeature = %v, want %v", tc.id, got, tc.inherited)
		}
		if got := named(elementPropertyIDs(t, srv, parsed.ModelHash, tc.id, "feature")); !slices.Equal(got, tc.feature) {
			t.Errorf("%s.feature = %v, want %v", tc.id, got, tc.feature)
		}
		if got := named(memberIDs(t, srv, parsed.ModelHash, tc.id)); !slices.Equal(got, tc.feature) {
			t.Errorf("%s symbol members = %v, want %v", tc.id, got, tc.feature)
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

// Semantic metadata that annotates its own definition, alone or through a second one,
// ends: GetElementProperties answers what the symbol's inherited members do.
func TestGRPCElementPropertiesEndOnSemanticMetadataAnnotatingItself(t *testing.T) {
	srv, err := grpc.NewService(4, "test")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: `package Cycle {
	private import Metaobjects::SemanticMetadata;
	#Self metadata def Self :> SemanticMetadata {
		:>> baseType = Self meta SysML::Systems::MetadataDefinition;
	}
	#Second metadata def First :> SemanticMetadata {
		:>> baseType = Second meta SysML::Systems::MetadataDefinition;
	}
	#First metadata def Second :> SemanticMetadata {
		:>> baseType = First meta SysML::Systems::MetadataDefinition;
	}
	part def ByFirst { @First; }
	part def BySelf { @Self; }
	#First part usage;
}`}, Language: "sysml"})
	if err != nil || parsed.GetError() != "" {
		t.Fatalf("ParseFile: %v %s", err, parsed.GetError())
	}
	named := func(ids []string) []string {
		var kept []string
		for _, id := range ids {
			if strings.HasPrefix(id, "Cycle::") && !strings.Contains(id, "@") {
				kept = append(kept, id)
			}
		}
		return kept
	}
	for _, tc := range []struct {
		id               string
		owned, inherited []string
	}{
		{"Cycle::Self", []string{"Cycle::Self::baseType"}, nil},
		{"Cycle::First", []string{"Cycle::First::baseType"}, nil},
		{"Cycle::Second", []string{"Cycle::Second::baseType"}, nil},
		{"Cycle::usage", nil, nil},
		{"Cycle::ByFirst", nil, []string{"Cycle::Second::baseType"}},
		{"Cycle::BySelf", nil, []string{"Cycle::Self::baseType"}},
	} {
		for property, want := range map[string][]string{"inheritedFeature": tc.inherited, "feature": slices.Concat(tc.owned, tc.inherited)} {
			got := named(elementPropertyIDs(t, srv, parsed.ModelHash, tc.id, property))
			if again := named(elementPropertyIDs(t, srv, parsed.ModelHash, tc.id, property)); !slices.Equal(got, again) {
				t.Errorf("%s.%s = %v, then %v", tc.id, property, got, again)
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s.%s = %v, want %v", tc.id, property, got, want)
			}
		}
		if got, want := named(memberIDs(t, srv, parsed.ModelHash, tc.id)), slices.Concat(tc.owned, tc.inherited); !slices.Equal(got, want) {
			t.Errorf("%s symbol members = %v, want %v", tc.id, got, want)
		}
	}
}

// A chain of semantic metadata definitions, each annotated by the one before, is derived
// once a definition: the forty here would not end if every path to one derived it again.
func TestGRPCElementPropertiesDeriveASemanticMetadataChainOnce(t *testing.T) {
	srv, err := grpc.NewService(4, "test")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: semanticMetadataChainModel(40)}, Language: "sysml",
	})
	if err != nil || parsed.GetError() != "" {
		t.Fatalf("ParseFile: %v %s", err, parsed.GetError())
	}
	for id, want := range map[string][]string{
		"Chain::Annotated": nil, "Chain::M39": nil, "Chain::ByFirst": {"Chain::Base::child"},
	} {
		var got, members []string
		for _, inherited := range elementPropertyIDs(t, srv, parsed.ModelHash, id, "inheritedFeature") {
			if strings.HasPrefix(inherited, "Chain::") {
				got = append(got, inherited)
			}
		}
		for _, member := range memberIDs(t, srv, parsed.ModelHash, id) {
			if strings.HasPrefix(member, "Chain::") && !strings.Contains(member, "@") {
				members = append(members, member)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s.inheritedFeature = %v of the model's features, want %v", id, got, want)
		}
		if !slices.Equal(members, want) {
			t.Errorf("%s symbol members = %v, want %v", id, members, want)
		}
	}
}

// semanticMetadataChainModel is M0 binding baseType and length-1 further semantic
// metadata definitions, each annotated by the one before it.
func semanticMetadataChainModel(length int) string {
	var model strings.Builder
	model.WriteString(`package Chain {
	private import Metaobjects::SemanticMetadata;
	part def Base { part child; }
	metadata def M0 :> SemanticMetadata { :>> baseType = Base meta SysML::Systems::PartDefinition; }
`)
	for link := 1; link < length; link++ {
		fmt.Fprintf(&model, "\t#M%d metadata def M%d :> SemanticMetadata;\n", link-1, link)
	}
	fmt.Fprintf(&model, "\tpart def Annotated { @M%d; }\n\tpart def ByFirst { @M0; }\n}", length-1)
	return model.String()
}
