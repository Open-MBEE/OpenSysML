package sessiontools

import (
	"context"
	"errors"
	"sync/atomic"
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

// endsAfterFirstLook is a context that is live the first time it is asked and
// ended from then on, without ever signalling Done: the turn is won first.
type endsAfterFirstLook struct {
	context.Context
	looks atomic.Int32
}

func (c *endsAfterFirstLook) Done() <-chan struct{} { return nil }

func (c *endsAfterFirstLook) Err() error {
	if c.looks.Add(1) == 1 {
		return nil
	}
	return context.Canceled
}

// A call whose context ended as it won the session's turn does not run, and
// gives the turn back.
func TestUseDoesNotRunWhenContextEndsAsItWinsTheTurn(t *testing.T) {
	m := mustManager(t, t.TempDir(), func() (*repl.Session, error) { return repl.NewSession(), nil })
	t.Cleanup(m.CloseAll)
	ctx := &endsAfterFirstLook{Context: context.Background()}
	err := m.Use(ctx, "owner", "", func(*repl.Session) error {
		t.Error("the call ran on the session after its context ended")
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Use = %v, want context.Canceled", err)
	}
	later, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.Use(later, "owner", "", func(*repl.Session) error { return nil }); err != nil {
		t.Errorf("Use after the ended call = %v: the turn was not given back", err)
	}
}
