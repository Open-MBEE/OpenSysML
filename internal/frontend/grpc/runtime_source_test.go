package grpc

import (
	"context"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis/modelform"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

func TestUserLibraryRuntimeExportsBothSources(t *testing.T) {
	const library = "package Shared { part def Vehicle; }"
	const project = "package Project { part car : Shared::Vehicle; }"
	srv := userLibraryService(t, "library.sysml", library)
	hash := mustParsedSources(t, srv, "project.sysml", project)
	cached, ok := srv.cache.Get(hash)
	if !ok {
		t.Fatal("parsed model not cached")
	}
	model, err := cached.Semantics()
	if err != nil {
		t.Fatal(err)
	}
	form, err := modelform.SourcesOf(model)
	if err != nil {
		t.Fatal(err)
	}
	if got := form.Documents; len(got) != 2 ||
		got[0] != (modelform.Document{Path: "library.sysml", Text: library}) ||
		got[1] != (modelform.Document{Path: "project.sysml", Text: project}) {
		t.Fatalf("engine sources = %+v, want both library and project sources", got)
	}
}

// Every worker's semantic model reads documentation through the cached model's own
// source lookup, so a request's runtime answers the same as the next request's.
func TestRuntimeWorkersReadTheCachedSourceLookup(t *testing.T) {
	t.Parallel()
	const model = `
package Demo {
	requirement def <'R1'> Safe {
		doc /* The crew shall return safely. */
	}
}
`
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: model},
	})
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	cached, ok := srv.cache.Get(parsed.ModelHash)
	if !ok {
		t.Fatal("parsed model not cached")
	}
	syms := cached.Index.LookupQualified("Demo::Safe")
	if len(syms) != 1 {
		t.Fatalf("Demo::Safe resolved to %d symbols, want 1", len(syms))
	}

	var last *runtime.Context
	for i := 0; i < 3; i++ {
		ctx, _ := srv.newRuntime(context.Background(), cached)
		if last != nil && (ctx.Semantics() == last.Semantics() || ctx.Resolver() == last.Resolver()) {
			t.Fatalf("runtime %d: shares its resolver or semantic model with the one before", i)
		}
		if ctx.Semantics().SourceText() == nil {
			t.Fatalf("runtime %d: worker's model has no source lookup", i)
		}
		if got := ctx.Semantics().DocumentationOf(syms[0]); len(got) != 1 || got[0] != "The crew shall return safely." {
			t.Fatalf("runtime %d: DocumentationOf = %q, want the doc body", i, got)
		}
		last = ctx
	}
}
