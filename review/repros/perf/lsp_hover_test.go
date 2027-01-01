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

func hoverModel(n int) []byte {
	var sb strings.Builder
	sb.WriteString("package P { private import ScalarValues::*; part def Target;\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&sb, "part p%d : Target;\n", i)
	}
	sb.WriteString("}\n")
	return []byte(sb.String())
}

func offsetToPosition(content []byte, offset int) protocol.Position {
	line, col := 0, 0
	for i := 0; i < offset && i < len(content); i++ {
		if content[i] == '\n' {
			line++
			col = 0
		} else {
			col++
		}
	}
	return protocol.Position{Line: uint32(line), Character: uint32(col)}
}

// BenchmarkLSPHoverLargeDoc times a hover in an unchanged workspace document;
// each request walks the whole AST to collect its references.
func BenchmarkLSPHoverLargeDoc(b *testing.B) {
	for _, n := range []int{500, 2000} {
		b.Run(fmt.Sprintf("parts=%d", n), func(b *testing.B) {
			content := hoverModel(n)
			ws := model.NewWorkspace()
			name := "/tmp/perf-hover.sysml"
			ws.Open(name, content, 1)
			_ = ws.Diagnostics(name)
			srv := lsp.NewServer(ws)
			offset := strings.LastIndex(string(content), "Target;")
			params := &protocol.HoverParams{
				TextDocumentPositionParams: protocol.TextDocumentPositionParams{
					TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
					Position:     offsetToPosition(content, offset+1),
				},
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := srv.Hover(context.Background(), params); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
