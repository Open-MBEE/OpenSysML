package lsp

import (
	"context"
	"slices"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// A bundled library file is not a document of the workspace, so a position in
// one completes as a position in no held document does: the library's names
// and the keywords, not the names in scope where the position stands.
func TestCompletionInABundledLibraryFileIsThatOfNoHeldDocument(t *testing.T) {
	t.Parallel()
	ws := model.NewWorkspace()
	s := NewServer(ws)
	labels := func(at protocol.TextDocumentPositionParams) []string {
		t.Helper()
		list, err := completions(t, s, context.Background(), &protocol.CompletionParams{TextDocumentPositionParams: at})
		if err != nil || list == nil {
			t.Fatalf("completion answers %+v, %v", list, err)
		}
		var out []string
		for _, item := range list.Items {
			out = append(out, item.Label)
		}
		return out
	}
	inLibrary := libraryPosition(t, ws, scalarValuesName, "ScalarValue;")
	unheld := protocol.TextDocumentPositionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/tmp/not-held.kerml")},
		Position:     inLibrary.Position,
	}
	got, want := labels(inLibrary), labels(unheld)
	if len(want) == 0 {
		t.Fatal("a position in no held document completes to nothing: the comparison is vacuous")
	}
	if !slices.Equal(got, want) {
		t.Fatalf("completion in a bundled library file offers %d items starting %v, want the %d starting %v",
			len(got), got[:min(3, len(got))], len(want), want[:min(3, len(want))])
	}
}
