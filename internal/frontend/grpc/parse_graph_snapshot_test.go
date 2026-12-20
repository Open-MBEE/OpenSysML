package grpc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

func TestParseGraphKeepsStartupLibrarySnapshot(t *testing.T) {
	const model = "package P { part def Vehicle :> Parts::Part { port :>> ownedPorts; } }"
	const member = "port redefines ownedPorts;"
	t.Setenv(libs.LibraryPathEnvVar, "")
	ctx := context.Background()
	turtle := graphOf(t, "p.sysml", model, convert.FormatTurtle)
	graph, err := rdf.ParseTurtle([]byte(turtle))
	if err != nil {
		t.Fatal(err)
	}
	graph.RewriteTriples(func(triple *rdf.Triple) bool {
		return triple.Predicate != rdf.OpenSysMLTerm("sourceText") && triple.Predicate != rdf.OpenSysMLTerm("sourceTail")
	})
	turtle = string(rdf.WriteTurtle(graph))
	apiJSON, err := convert.FromGraph(graph, convert.FormatAPIJSON)
	if err != nil {
		t.Fatal(err)
	}

	root := copySnapshotTestLibrary(t)
	t.Setenv(libs.LibraryPathEnvVar, root)
	srv := mustNewService(t, 16)
	defer srv.Close()
	mustParsedSources(t, srv, "startup.sysml", "package Startup;")
	path := filepath.Join(root, "Systems Library/Parts.sysml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "port ownedPorts:", "port renamedPorts:", 1)
	if edited == string(data) {
		t.Fatal("library fixture no longer declares ownedPorts")
	}
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, graph := range []struct{ format, ext, content string }{
		{"ttl", ".ttl", turtle},
		{"api-json", ".json", string(apiJSON)},
	} {
		t.Run(graph.format, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "p"+graph.ext)
			if err := os.WriteFile(path, []byte(graph.content), 0o600); err != nil {
				t.Fatal(err)
			}
			converted, err := srv.Convert(ctx, &pb.ConvertRequest{
				Source: &pb.ConvertRequest_FilePath{FilePath: path}, ToFormat: "sysml",
			})
			if err != nil || converted.GetError() != "" || !strings.Contains(converted.GetContent(), member) {
				t.Errorf("Convert did not recover the startup member: %v / %s / %s", err, converted.GetError(), converted.GetContent())
			}
			for _, inline := range []bool{false, true} {
				parseFile := &pb.ParseFileRequest{Source: &pb.ParseFileRequest_FilePath{FilePath: path}}
				doc := &pb.SourceDocument{Source: &pb.SourceDocument_FilePath{FilePath: path}}
				mode := "file"
				if inline {
					mode = "inline"
					parseFile.Source = &pb.ParseFileRequest_Content{Content: graph.content}
					parseFile.Language = graph.format
					doc.Source = &pb.SourceDocument_Content{Content: graph.content}
					doc.Language = graph.format
				}
				t.Run(mode, func(t *testing.T) {
					file, err := srv.ParseFile(ctx, parseFile)
					checkGraphStartupParse(t, srv, "ParseFile", file.GetModelHash(), converted.GetContent(), file.GetDiagnostics(), err)
					sources, err := srv.ParseSources(ctx, &pb.ParseSourcesRequest{Documents: []*pb.SourceDocument{doc}})
					checkGraphStartupParse(t, srv, "ParseSources", sources.GetModelHash(), converted.GetContent(), sources.GetDiagnostics(), err)
				})
			}
		})
	}
}

func checkGraphStartupParse(t *testing.T, srv *Service, rpc, hash, notation string, diagnostics []*pb.Diagnostic, err error) {
	t.Helper()
	if err != nil {
		t.Errorf("%s: %v", rpc, err)
		return
	}
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity == "error" {
			t.Errorf("%s: %s", rpc, diagnostic.Message)
		}
	}
	cached, ok := srv.cache.Get(hash)
	if !ok || len(cached.Documents) != 1 {
		t.Fatalf("%s did not cache one document", rpc)
	}
	got := string(cached.Documents[0].Source.Bytes())
	if got != notation {
		t.Errorf("%s recovered different notation than Convert:\n%s", rpc, got)
	}
}
