package lsptools

import (
	"context"
	"path/filepath"
	"testing"
)

// The workspace outlives a tool call, so a refresh whose call is cancelled
// still indexes what is on disk rather than leaving it half reconciled.
func TestRefreshIndexesUnderACancelledCall(t *testing.T) {
	f := newFixture(t)
	write(t, f.root, "late.sysml", "package Late;\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f.host.Refresh(ctx)
	if f.host.Workspace.Document(filepath.Join(f.root, "late.sysml")) == nil {
		t.Error("a source written before a cancelled refresh is not indexed")
	}
}
