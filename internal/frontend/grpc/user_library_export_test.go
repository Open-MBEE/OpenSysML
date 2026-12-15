package grpc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"google.golang.org/protobuf/proto"
)

func TestUserLibraryDirectGraphConversion(t *testing.T) {
	srv := userLibraryService(t, "parts.sysml", "package PartsDemo { part def Motor; }")
	const project = "package Demo { part motor : PartsDemo::Motor; }"
	name := filepath.Join(t.TempDir(), "project.sysml")
	if err := os.WriteFile(name, []byte(project), 0600); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"api-json", "ttl"} {
		for _, inline := range []bool{false, true} {
			req := &pb.ConvertRequest{Source: &pb.ConvertRequest_FilePath{FilePath: name}, ToFormat: format, IncludeCheckDiagnostics: inline}
			doc := srv.namedFilePath(name)
			if inline {
				req.Source = &pb.ConvertRequest_Content{Content: project}
				req.FromFormat = "sysml"
				doc = "<content>"
			}
			before := len(srv.cache.items)
			direct := mustConvert(t, srv, req)
			if len(srv.cache.items) != before {
				t.Fatal("direct conversion inserted a model")
			}
			if len(direct.Diagnostics) != 0 || !strings.Contains(direct.Content, "PartsDemo::Motor") {
				t.Fatalf("%s %s: missing library definition or diagnostics %v", doc, format, direct.Diagnostics)
			}
			model, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments(doc, project)})
			if err != nil {
				t.Fatal(err)
			}
			req.Source = &pb.ConvertRequest_ModelHash{ModelHash: model.ModelHash}
			cached := mustConvert(t, srv, req)
			if !proto.Equal(direct, cached) {
				t.Fatalf("%s %s: direct and cached exports differ", doc, format)
			}
		}
	}
	if got := convertContent(t, srv, unresolvedTypeModel, true); severitiesByCode(got.Diagnostics)["unresolved"] != "error" {
		t.Fatalf("missing project check: %v", got.Diagnostics)
	}
	if got := convertContent(t, srv, "package Broken {", true); got.Error == "" || len(got.Diagnostics) == 0 || got.Content != "" {
		t.Fatalf("invalid graph conversion: %v", got)
	}
}

func TestUserLibraryKerMLConversionAfterInlineSysML(t *testing.T) {
	srv := userLibraryService(t, "shared.sysml", "package Shared;")
	path := filepath.Join(t.TempDir(), "project.kerml")
	const text = "package P { a : Integer; }"
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	initial, err := srv.ParseSources(ctx, &pb.ParseSourcesRequest{Documents: inlineDocuments(path, text)})
	if err != nil || len(initial.Diagnostics) == 0 {
		t.Fatalf("expected SysML diagnostics: %v %v", initial, err)
	}
	direct := mustConvert(t, srv, &pb.ConvertRequest{Source: &pb.ConvertRequest_FilePath{FilePath: path}, ToFormat: "api-json"})
	if !strings.Contains(direct.Content, "P::a") {
		t.Fatal("missing KerML feature in direct export")
	}
	file, err := srv.ParseSources(ctx, &pb.ParseSourcesRequest{Documents: []*pb.SourceDocument{{Source: &pb.SourceDocument_FilePath{FilePath: path}}}})
	if err != nil || file.ModelHash == initial.ModelHash {
		t.Fatalf("KerML file reused inline SysML: %v %v", file, err)
	}
	cached := mustConvert(t, srv, &pb.ConvertRequest{Source: &pb.ConvertRequest_ModelHash{ModelHash: file.ModelHash}, ToFormat: "api-json"})
	if !proto.Equal(direct, cached) {
		t.Fatal("direct and cached KerML conversions differ")
	}
}
