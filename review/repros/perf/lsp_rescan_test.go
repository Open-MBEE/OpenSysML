//go:build review_repro

package perfrepros

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/lsp"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// BenchmarkLSPRescanUnchanged rescans an unchanged workspace. Rescan reads each
// file from disk and also gets a full copy of the held bytes from Workspace.OnDisk
// (bytes.Clone) just to compare them, so it allocates roughly twice the total
// model text on every rescan.
func BenchmarkLSPRescanUnchanged(b *testing.B) {
	const (
		files     = 4
		perFile   = 64 << 10
		totalText = files * perFile
	)
	dir := b.TempDir()
	body := []byte("/*" + strings.Repeat("a", perFile-4) + "*/")
	for i := 0; i < files; i++ {
		path := filepath.Join(dir, fmt.Sprintf("m%d.sysml", i))
		if err := os.WriteFile(path, body, 0o600); err != nil {
			b.Fatal(err)
		}
	}
	srv := lsp.NewServer(model.NewWorkspace())
	ctx := context.Background()
	folders := []protocol.WorkspaceFolder{{URI: uri.File(dir), Name: "rescan"}}
	if _, err := srv.Initialize(ctx, &protocol.InitializeParams{
		WorkspaceFoldersInitializeParams: protocol.WorkspaceFoldersInitializeParams{
			WorkspaceFolders: protocol.NewNullable(folders),
		},
	}); err != nil {
		b.Fatal(err)
	}
	if err := srv.Initialized(ctx, &protocol.InitializedParams{}); err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(totalText), "model-bytes")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		srv.Rescan(ctx)
	}
}
