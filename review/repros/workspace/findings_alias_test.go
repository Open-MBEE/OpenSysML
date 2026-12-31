//go:build review_repro

package workspace_repro

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// WorkspaceFindings caches its result and returns the cached slice directly, so
// a caller that edits the slice changes every later answer for the same
// generation. It should return a copy (as LookupQualified and the other cache
// readers do).
func TestWorkspaceFindingsDoesNotExposeItsCache(t *testing.T) {
	idx := symbols.NewIndex()
	for _, name := range []string{"vendor/a/Shapes.sysml", "vendor/b/Shapes.sysml"} {
		text := "library package Shapes { part def Box; }\n"
		root := parser.New(source.New(name, []byte(text))).ParseFile()
		idx.AddDocument(name, root)
		idx.MarkLibraryDocument(name, symbols.LibraryDocument{Tier: symbols.TierLibrary, Digest: symbols.TextDigest([]byte(text))})
	}
	idx.ExpandWildcardImports()
	ws := model.NewWorkspaceWithIndex(idx)
	first := ws.WorkspaceFindings()
	if len(first) == 0 {
		t.Fatal("no duplicate-library finding; fixture proves nothing")
	}
	want := first[0].Diagnostic.Message
	first[0].Diagnostic.Message = "tampered"
	second := ws.WorkspaceFindings()
	if len(second) == 0 {
		t.Fatal("finding disappeared")
	}
	if second[0].Diagnostic.Message != want {
		t.Fatalf("WorkspaceFindings returned its cached slice: after mutating the first result, second call reports %q, want %q", second[0].Diagnostic.Message, want)
	}
}
