//go:build review_repro

package perfrepros

import (
	"context"
	"fmt"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/sessiontools"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
)

// TestMCPManagerRetainsAbandonedSessions shows that each principal's session is
// kept in the manager map until explicit Close or process exit; there is no cap,
// idle timeout, or eviction tied to an MCP transport session ending.
func TestMCPManagerRetainsAbandonedSessions(t *testing.T) {
	m, err := sessiontools.NewManager(t.TempDir(), func() (*repl.Session, error) {
		return repl.NewSession(), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer m.CloseAll()
	const principals = 1000
	for i := 0; i < principals; i++ {
		owner := fmt.Sprintf("principal-%d", i)
		if err := m.Use(context.Background(), owner, "", func(*repl.Session) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(m.Keys()); got != principals {
		t.Fatalf("manager holds %d sessions, want %d", got, principals)
	}
	t.Logf("manager retains all %d abandoned default sessions", principals)
}
