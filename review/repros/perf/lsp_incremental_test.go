//go:build review_repro

package perfrepros

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/lsp"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// BenchmarkLSPDidChangeManyChanges applies one versus one hundred incremental
// edits to the same 200 KiB document. Each edit copies the whole content again.
func BenchmarkLSPDidChangeManyChanges(b *testing.B) {
	for _, changes := range []int{1, 100} {
		b.Run(fmt.Sprintf("changes=%d", changes), func(b *testing.B) {
			content := []byte("/*" + strings.Repeat("a", 200_000) + "*/")
			ws := model.NewWorkspace()
			name := "/tmp/perf-didchange.sysml"
			ws.Open(name, content, 1)
			srv := lsp.NewServer(ws)
			rng := protocol.Range{
				Start: protocol.Position{Line: 0, Character: 2},
				End:   protocol.Position{Line: 0, Character: 2},
			}
			compiled := make([]protocol.TextDocumentContentChangeEvent, changes)
			for i := range compiled {
				compiled[i] = &protocol.TextDocumentContentChangePartial{Range: rng, Text: "x"}
			}
			base := protocol.DidChangeTextDocumentParams{
				TextDocument: protocol.VersionedTextDocumentIdentifier{
					TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.File(name)},
				},
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				params := base
				params.TextDocument.Version = int32(i + 2)
				params.ContentChanges = compiled
				if err := srv.DidChange(context.Background(), &params); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
