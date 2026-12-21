package grpc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
	"google.golang.org/protobuf/proto"
)

func TestCachedExportKeepsStandardLibrarySnapshot(t *testing.T) {
	const scalar = "Kernel Libraries/Kernel Data Type Library/ScalarValues.kerml"
	const project = "package Project { part def Vehicle { attribute count : ScalarValues::Integer; } }"
	for _, variant := range []string{"single", "multi", "user-library"} {
		t.Run(variant, func(t *testing.T) {
			open := func() (*Service, string) {
				var srv *Service
				docs := []string{"project.sysml", project}
				if variant == "user-library" {
					srv = userLibraryService(t, "shared.sysml", strings.Replace(project, "package Project", "package Shared", 1))
					docs[1] = "package Project { part car : Shared::Vehicle; }"
				} else {
					srv = mustNewService(t, 10)
					t.Cleanup(srv.Close)
					if variant == "multi" {
						docs = append(docs, "extra.sysml", "package Extra;")
					}
				}
				return srv, mustParsedSources(t, srv, docs...)
			}
			convert := func(srv *Service, hash, format string, compact bool) *pb.ConvertResponse {
				t.Helper()
				resp, err := srv.Convert(context.Background(), &pb.ConvertRequest{
					Source: &pb.ConvertRequest_ModelHash{ModelHash: hash}, ToFormat: format,
					Compact: compact, IncludeLibraryStubs: format == "api-json" && !compact,
				})
				if err != nil || resp.GetError() != "" {
					t.Fatalf("Convert(%s, compact=%t): %v / %s", format, compact, err, resp.GetError())
				}
				return resp
			}
			t.Setenv(libs.LibraryPathEnvVar, "")
			control, controlHash := open()
			dir := t.TempDir()
			src := libs.BundledSource()
			for _, doc := range src.List() {
				data, err := src.Read(doc)
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(dir, doc)
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv(libs.LibraryPathEnvVar, dir)
			srv, hash := open()
			path := filepath.Join(dir, scalar)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			renamed := strings.Replace(string(data), "datatype Integer specializes Rational", "datatype Renamed specializes Rational", 1)
			if renamed == string(data) {
				t.Fatal("standard library fixture no longer declares Integer as expected")
			}
			if err := os.WriteFile(path, []byte(renamed), 0600); err != nil {
				t.Fatal(err)
			}
			for _, output := range []struct {
				format  string
				compact bool
			}{{"ttl", false}, {"api-json", false}, {"api-json", true}} {
				t.Setenv(libs.LibraryPathEnvVar, "")
				want := convert(control, controlHash, output.format, output.compact)
				t.Setenv(libs.LibraryPathEnvVar, dir)
				got := convert(srv, hash, output.format, output.compact)
				if !proto.Equal(got, want) {
					t.Errorf("%s (compact=%t) differs after standard library rename", output.format, output.compact)
				}
				if output.format == "ttl" && (!strings.Contains(got.Content, `sysml:qualifiedName "ScalarValues::Integer"`) ||
					strings.Contains(got.Content, `sysml:type "ScalarValues::Integer"`)) {
					t.Error("Turtle does not link to the startup Integer declaration")
				}
			}
			resp, err := srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
				ModelHash: hash, ElementId: "ScalarValues::Integer",
				Lookup: pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME, Properties: []string{"declaredName"},
			})
			if err != nil || resp.GetError() != "" || resp.GetElement().GetQualifiedName() != "ScalarValues::Integer" {
				t.Errorf("startup Integer is not readable: %v / %v", err, resp)
			}
		})
	}
}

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
