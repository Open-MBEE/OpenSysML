package sessiontools

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
)

// A call waiting for a busy session stops waiting when its context ends, and
// the call it waited behind is left running.
func TestUseStopsWaitingWhenContextEnds(t *testing.T) {
	m := mustManager(t, t.TempDir(), func() (*repl.Session, error) { return repl.NewSession(), nil })
	t.Cleanup(m.CloseAll)
	started, release, firstDone := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		firstDone <- m.Use(context.Background(), "owner", "", func(*repl.Session) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started

	ctx, cancel := context.WithCancel(context.Background())
	waiting := make(chan error, 1)
	go func() {
		waiting <- m.Use(ctx, "owner", "", func(*repl.Session) error {
			t.Error("the cancelled call ran on the session")
			return nil
		})
	}()
	cancel()
	select {
	case err := <-waiting:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("waiting Use = %v, want context.Canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Use kept waiting for the busy session after its context was cancelled")
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Errorf("the call the cancelled one waited behind = %v", err)
	}
	if err := m.Use(context.Background(), "owner", "", func(*repl.Session) error { return nil }); err != nil {
		t.Errorf("Use after the cancelled wait = %v", err)
	}
}
