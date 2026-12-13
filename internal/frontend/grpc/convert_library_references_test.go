package grpc

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

func TestConvertLibraryCapabilities(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	if !srv.Supports(CapabilityConvertLibraryReferences) || !srv.Supports(CapabilityConvertLibraryStubs) {
		t.Fatal("library compatibility capabilities not advertised")
	}
	for _, target := range []string{"sysml", "ttl"} {
		_, err := srv.Convert(context.Background(), &pb.ConvertRequest{
			Source: &pb.ConvertRequest_Content{Content: "package P {}"}, FromFormat: "sysml", ToFormat: target, IncludeLibraryStubs: true,
		})
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("target %s: %v", target, err)
		}
	}
}

// api-json carries owned structure; inherited_members adds the six inherited lists and
// nothing else, and is refused for a target that has none.
func TestConvertInheritedMembers(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	if !srv.Supports(CapabilityConvertInheritedMembers) {
		t.Fatal("convert_inherited_members not advertised")
	}
	ctx := context.Background()
	const source = "package P { part def A { attribute x; } part def B :> A; }"
	convert := func(target string, inherited bool) (*pb.ConvertResponse, error) {
		return srv.Convert(ctx, &pb.ConvertRequest{
			Source: &pb.ConvertRequest_Content{Content: source}, FromFormat: "sysml", ToFormat: target, InheritedMembers: inherited,
		})
	}
	for _, target := range []string{"sysml", "ttl"} {
		if _, err := convert(target, true); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("target %s: %v", target, err)
		}
	}
	owned, err := convert("api-json", false)
	if err != nil || owned.Error != "" {
		t.Fatalf("convert: %v %v", owned, err)
	}
	complete, err := convert("api-json", true)
	if err != nil || complete.Error != "" {
		t.Fatalf("convert with inherited members: %v %v", complete, err)
	}
	if strings.Contains(owned.Content, `"inheritedFeature"`) || !strings.Contains(owned.Content, `"ownedFeature"`) {
		t.Error("the default document is not the owned structure")
	}
	if !strings.Contains(complete.Content, `"inheritedFeature"`) {
		t.Error("inherited_members wrote no inheritedFeature")
	}
}

func TestConvertLibraryTableForContentAndCachedDocuments(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	ctx := context.Background()
	const source = `package P { private import SI::*; attribute time = 20 [s]; }`
	direct, err := srv.Convert(ctx, &pb.ConvertRequest{Source: &pb.ConvertRequest_Content{Content: source}, FromFormat: "sysml", ToFormat: "api-json"})
	if err != nil || direct.Error != "" {
		t.Fatalf("convert: %v %v", direct, err)
	}
	if len(direct.LibraryReferences) == 0 {
		t.Fatal("inline conversion has no table")
	}
	parsed, err := srv.ParseSources(ctx, &pb.ParseSourcesRequest{Documents: []*pb.SourceDocument{
		{Source: &pb.SourceDocument_Content{Content: source}, Name: "p.sysml"},
		{Source: &pb.SourceDocument_Content{Content: "package Other {}"}, Name: "other.sysml"},
	}})
	if err != nil || parsed.Error != "" {
		t.Fatalf("parse sources: %v %v", parsed, err)
	}
	for _, docs := range [][]string{nil, {"p.sysml"}, {"other.sysml"}} {
		response, err := srv.Convert(ctx, &pb.ConvertRequest{Source: &pb.ConvertRequest_ModelHash{ModelHash: parsed.ModelHash}, ToFormat: "api-json", Documents: docs})
		if err != nil || response.Error != "" {
			t.Fatalf("cached conversion: %v %v", response, err)
		}
		if len(docs) != 0 && docs[0] == "other.sysml" {
			if len(response.LibraryReferences) != 0 {
				t.Fatalf("unreferenced library names leaked: %v", response.LibraryReferences)
			}
		} else if len(response.LibraryReferences) != len(direct.LibraryReferences) {
			t.Fatalf("cached table: %v", response.LibraryReferences)
		}
	}
}

func TestConvertLibraryTableNamesUnnamedMembersByPath(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	response, err := srv.Convert(context.Background(), &pb.ConvertRequest{
		Source: &pb.ConvertRequest_Content{Content: "package P { part def V; part car : V; }"}, FromFormat: "sysml", ToFormat: "api-json", InheritedMembers: true,
	})
	if err != nil || response.Error != "" {
		t.Fatalf("convert: %v %v", response, err)
	}
	unnamed := 0
	for _, ref := range response.LibraryReferences {
		switch {
		case ref.QualifiedName == "" && ref.LibraryPath != "":
			unnamed++
		case ref.QualifiedName != "" && ref.LibraryPath == "":
		case ref.QualifiedName == "" && ref.LibraryPath == "" && strings.HasSuffix(ref.Type, "Membership"):
			// An owning membership is an unnamed relationship: neither name applies.
		default:
			t.Errorf("entry %q has qualifiedName %q and libraryPath %q, want exactly one", ref.Id, ref.QualifiedName, ref.LibraryPath)
		}
	}
	if unnamed == 0 {
		t.Fatalf("the inherited unnamed library members (Parts::Part's documentation, …) are not named by path: %v", response.LibraryReferences)
	}
}
