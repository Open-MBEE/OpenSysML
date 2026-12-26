package sessiontools

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
)

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	m, err := NewManager(t.TempDir(), func() (*repl.Session, error) {
		return repl.NewSession(), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.CloseAll)
	return m
}

func TestManagerPerOwnerLimit(t *testing.T) {
	m := newTestManager(t)
	m.SetLimits(2, 10, time.Hour)

	if _, err := m.Open("alice", "s1"); err != nil {
		t.Fatalf("open s1: %v", err)
	}
	if _, err := m.Open("alice", "s2"); err != nil {
		t.Fatalf("open s2: %v", err)
	}
	if _, err := m.Open("alice", "s3"); !errors.Is(err, ErrTooManySessions) {
		t.Fatalf("open s3 = %v, want ErrTooManySessions", err)
	}
	// Another owner is unaffected by alice's per-owner bound.
	if _, err := m.Open("bob", "s1"); err != nil {
		t.Fatalf("bob open s1: %v", err)
	}
	// Closing one session frees the slot.
	if err := m.Close("alice", "s1"); err != nil {
		t.Fatalf("close s1: %v", err)
	}
	if _, err := m.Open("alice", "s3"); err != nil {
		t.Fatalf("open s3 after close: %v", err)
	}
}

func TestManagerGlobalLimit(t *testing.T) {
	m := newTestManager(t)
	m.SetLimits(10, 3, time.Hour)

	for i := range 3 {
		if _, err := m.Open(fmt.Sprintf("user-%d", i), "s1"); err != nil {
			t.Fatalf("open user-%d: %v", i, err)
		}
	}
	if _, err := m.Open("user-3", "s1"); !errors.Is(err, ErrTooManySessions) {
		t.Fatalf("open past global limit = %v, want ErrTooManySessions", err)
	}
	// Implicit default session creation via Get/Use also respects the bound.
	if _, err := m.Get("user-3", ""); !errors.Is(err, ErrTooManySessions) {
		t.Fatalf("default session past global limit = %v, want ErrTooManySessions", err)
	}
}

func TestManagerIdleReaping(t *testing.T) {
	m := newTestManager(t)
	var mu sync.Mutex
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	}
	advance := func(d time.Duration) {
		mu.Lock()
		clock = clock.Add(d)
		mu.Unlock()
	}
	m.SetLimits(2, 2, 10*time.Minute)

	if _, err := m.Open("alice", "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Open("alice", "s2"); err != nil {
		t.Fatal(err)
	}

	// Keep s2 busy inside Use while the clock advances past idleTimeout.
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- m.Use(context.Background(), "alice", "s2", func(_ *repl.Session) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered

	advance(11 * time.Minute)
	// s1 is idle and gets reaped, freeing a slot; active s2 stays open.
	if names := m.Names("alice"); len(names) != 1 || names[0] != "s2" {
		t.Fatalf("Names after idle reap = %v, want [s2]", names)
	}
	if _, err := m.Open("alice", "s3"); err != nil {
		t.Fatalf("open s3 after idle reap: %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("active Use returned %v", err)
	}
}
