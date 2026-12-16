package grpc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"google.golang.org/protobuf/proto"
)

func userLibraryService(t *testing.T, name, content string) *Service {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	srv, err := NewService(10, "test", WithUserLibraryPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	return srv
}

func TestUserLibraryService(t *testing.T) {
	ctx := context.Background()
	srv := userLibraryService(t, "lib.sysml", sourcesLibrary)
	info, err := srv.GetServerInfo(ctx, &pb.ServerInfoRequest{})
	if err != nil || !info.UserLibraryConfigured || !srv.Supports(CapabilityUserLibrary) {
		t.Fatalf("info: %v %v", info, err)
	}
	plain := mustNewService(t, 10)
	defer plain.Close()
	for _, content := range []string{sourcesTop, sourcesTop + "\n// edit", sourcesTop + "\n// another edit"} {
		ref, err := plain.ParseSources(ctx, &pb.ParseSourcesRequest{Documents: inlineDocuments("lib.sysml", sourcesLibrary, "top.sysml", content)})
		if err != nil {
			t.Fatal(err)
		}
		got, err := srv.ParseSources(ctx, &pb.ParseSourcesRequest{Documents: inlineDocuments("top.sysml", content)})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Diagnostics) != 0 || len(got.Roots) != 1 || !proto.Equal(got.Roots[0], ref.Roots[1]) {
			t.Fatalf("project differs: %v vs %v", got, ref)
		}
		if got.ModelHash == ref.ModelHash {
			t.Fatal("shared and explicit inputs collide")
		}
	}
	_, err = srv.ParseSources(ctx, &pb.ParseSourcesRequest{Documents: inlineDocuments("lib.sysml", sourcesTop)})
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("collision: %v", err)
	}
	_, err = srv.GetDiagnostics(ctx, &pb.DiagnosticsRequest{UserLibrary: true, ModelHash: "model"})
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("two targets: %v", err)
	}
}

func TestUserLibraryInvalid(t *testing.T) {
	ctx := context.Background()
	srv := userLibraryService(t, "lib.sysml", "package Lib { part p : UnknownType; }")
	for _, strict := range []bool{false, true} {
		resp, err := srv.GetDiagnostics(ctx, &pb.DiagnosticsRequest{UserLibrary: true, StrictConformance: strict})
		if err != nil || len(resp.Diagnostics) == 0 || resp.Diagnostics[0].GetSpan().GetFile() != "lib.sysml" || resp.Diagnostics[0].GetSpan().GetStartLine() != 1 || resp.Diagnostics[0].GetSpan().GetStartCol() < 1 {
			t.Fatalf("library diagnostics: %v %v", resp, err)
		}
		_, err = srv.ParseSources(ctx, &pb.ParseSourcesRequest{Documents: inlineDocuments("project.sysml", sourcesTop), StrictConformance: strict})
		if connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Fatalf("invalid library: %v", err)
		}
	}
}

func TestUserLibraryHash(t *testing.T) {
	hash := func(name, content string) string {
		srv := userLibraryService(t, name, content)
		response, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments("project.sysml", sourcesTop)})
		if err != nil {
			t.Fatal(err)
		}
		return response.ModelHash
	}
	first := hash("lib.sysml", sourcesLibrary)
	if first != hash("lib.sysml", sourcesLibrary) || first == hash("other.sysml", sourcesLibrary) || first == hash("lib.sysml", sourcesLibrary+"// new") {
		t.Fatal("user library identity does not track names and bytes")
	}
}

func TestUserLibraryInheritedIdentities(t *testing.T) {
	const library = "library package Lib { part def Base :> Parts::Part { doc /* text */ attribute count; } }"
	const project = "package Project { private import Lib::*; part instance : Base; }"
	ctx := context.Background()
	plain := mustNewService(t, 10)
	defer plain.Close()
	shared := userLibraryService(t, "lib.sysml", library)
	get := func(s *Service, docs []*pb.SourceDocument, all bool) *pb.SymbolInfo {
		t.Helper()
		parsed, err := s.ParseSources(ctx, &pb.ParseSourcesRequest{Documents: docs})
		if err != nil || len(parsed.Diagnostics) != 0 {
			t.Fatalf("parse: %v %v", parsed, err)
		}
		response, err := s.GetSymbol(ctx, &pb.GetSymbolRequest{ModelHash: parsed.ModelHash, SymbolId: "Project::instance", IncludeLibraryMembers: all})
		if err != nil || response.Symbol == nil {
			t.Fatalf("symbol: %v %v", response, err)
		}
		for _, member := range response.Symbol.Members {
			if strings.HasPrefix(member.Id, "Lib::") {
				child, err := s.GetSymbol(ctx, &pb.GetSymbolRequest{ModelHash: parsed.ModelHash, SymbolId: member.Id})
				if err != nil || child.Symbol == nil {
					t.Fatalf("member %s: %v %v", member.Id, child, err)
				}
			}
		}
		return response.Symbol
	}
	for _, all := range []bool{false, true} {
		want := get(plain, inlineDocuments("lib.sysml", library, "project.sysml", project), all)
		got := get(shared, inlineDocuments("project.sysml", project), all)
		if !proto.Equal(want, got) {
			t.Errorf("member mismatch (library=%v): got %v, want %v", all, got.Members, want.Members)
		}
	}
}

func TestUserLibraryPersistentRecordsAndConcurrentProjects(t *testing.T) {
	cache, _ := recordCacheIn(t)
	dir := t.TempDir()
	start := func(library string) *Service {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "lib.sysml"), []byte(library), 0600); err != nil {
			t.Fatal(err)
		}
		s, err := NewService(10, "test", WithUserLibraryPath(dir), WithRecordCache(cache))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	parse := func(s *Service, name string) (*pb.ParseSourcesResponse, error) {
		return s.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments(name, sourcesTop)})
	}
	writer := start(sourcesLibrary)
	original, err := parse(writer, "top.sysml")
	if err != nil || len(original.Diagnostics) != 0 {
		t.Fatalf("first: %v %v", original, err)
	}
	restored := start(sourcesLibrary)
	again, err := parse(restored, "top.sysml")
	if err != nil || !proto.Equal(original, again) {
		t.Fatalf("restored: %v %v", again, err)
	}
	edited, err := restored.ParseSources(context.Background(), &pb.ParseSourcesRequest{
		Documents: inlineDocuments("top.sysml", sourcesTop+"\n// edit"), BaseModelHash: again.ModelHash,
	})
	if err != nil || len(edited.Diagnostics) != 0 || len(edited.Affected) != 1 || edited.Affected[0] != "top.sysml" {
		t.Fatalf("first edit after restore: %v %v", edited, err)
	}
	changed := start("package Lib { part def Other; }")
	missing, err := parse(changed, "top.sysml")
	if err != nil || missing.ModelHash == original.ModelHash || len(missing.Diagnostics) == 0 {
		t.Fatalf("stale library answer: %v %v", missing, err)
	}
	for _, name := range []string{"a.sysml", "b.sysml", "c.sysml"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			response, err := parse(restored, name)
			if err != nil || len(response.Diagnostics) != 0 {
				t.Fatalf("project %q: %v %v", name, response, err)
			}
		})
	}
}

func TestUserLibraryRejectsRestoredBindingConflict(t *testing.T) {
	cache, _ := recordCacheIn(t)
	dir := t.TempDir()
	const library = "package Shared { part def Base; } package Devices { public import Shared::*; }"
	if err := os.WriteFile(filepath.Join(dir, "library.sysml"), []byte(library), 0600); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"fresh", "restored"} {
		t.Run(phase, func(t *testing.T) {
			srv, err := NewService(10, "test", WithUserLibraryPath(dir), WithRecordCache(cache))
			if err != nil {
				t.Fatal(err)
			}
			defer srv.Close()
			_, err = srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments("project.sysml", "package Shared { part def Other; }")})
			if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "changes the user library") {
				t.Fatalf("expected a binding conflict, got %v", err)
			}
		})
	}
}
