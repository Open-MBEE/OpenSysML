package sessiontools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

func TestManagerDefaultSessionExpiryDoesNotReset(t *testing.T) {
	root := t.TempDir()
	m, err := NewManager(root, func() (*repl.Session, error) {
		return repl.NewSession(), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.CloseAll)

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

	submit := func(text string) error {
		return m.Use(context.Background(), "alice", "", func(s *repl.Session) error {
			s.Submit(text)
			return nil
		})
	}
	save := func(path string) error {
		return m.Use(context.Background(), "alice", "", func(s *repl.Session) error {
			_, _, err := s.Save(path)
			return err
		})
	}
	if err := submit("package Original { part def A; }"); err != nil {
		t.Fatalf("initial submit: %v", err)
	}
	if err := save(filepath.Join(root, "model.sysml")); err != nil {
		t.Fatalf("initial save: %v", err)
	}

	advance(DefaultSessionIdleTimeout + time.Second)
	err = submit("package Delta { part def B; }")
	if !errors.Is(err, ErrSessionExpired) || !errors.Is(err, ErrNoSession) {
		t.Fatalf("post-expiry submit = %v, want ErrSessionExpired/ErrNoSession", err)
	}
	err = save(filepath.Join(root, "model.sysml"))
	if !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("post-expiry save = %v, want ErrSessionExpired", err)
	}

	// A failed Close on the already-expired default session must not clear expiry.
	if err := m.Close("alice", ""); !errors.Is(err, ErrNoSession) {
		t.Fatalf("Close after expiry = %v, want ErrNoSession", err)
	}
	if err := submit("package Delta2 { part def B2; }"); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("submit after failed Close = %v, want ErrSessionExpired", err)
	}

	saved, err := os.ReadFile(filepath.Join(root, "model.sysml"))
	if err != nil {
		t.Fatalf("read model.sysml: %v", err)
	}
	if !strings.Contains(string(saved), "Original") || strings.Contains(string(saved), "Delta") {
		t.Fatalf("model.sysml was overwritten after expiry: %q", string(saved))
	}

	// Explicitly reopening the default session clears expiry and starts fresh.
	if _, err := m.Open("alice", ""); err != nil {
		t.Fatalf("reopen default session: %v", err)
	}
	if err := submit("package Fresh { part def C; }"); err != nil {
		t.Fatalf("submit after reopen: %v", err)
	}
}

func TestManagerExpiredDefaultsBounded(t *testing.T) {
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
	m.SetLimits(1, 4, time.Minute)

	// Expire more ephemeral principals than maxExpiredDefaults and verify the map stays bounded.
	for i := range maxExpiredDefaults + 20 {
		owner := fmt.Sprintf("ephemeral-%d", i)
		if _, err := m.Open(owner, ""); err != nil {
			t.Fatalf("open %s: %v", owner, err)
		}
		advance(2 * time.Minute)
		m.reapIdle()
	}
	m.mu.Lock()
	got := len(m.expiredDefaults)
	m.mu.Unlock()
	if got > maxExpiredDefaults {
		t.Fatalf("expiredDefaults len = %d, want <= %d", got, maxExpiredDefaults)
	}

	// ForgetExpired drops an owner's expiry marker (called on workspace eviction).
	lastOwner := fmt.Sprintf("ephemeral-%d", maxExpiredDefaults+19)
	m.ForgetExpired(lastOwner)
	m.mu.Lock()
	_, stillPresent := m.expiredDefaults[lastOwner]
	m.mu.Unlock()
	if stillPresent {
		t.Fatalf("expiredDefaults still contains %s after ForgetExpired", lastOwner)
	}
}

// TestManagerDefaultPerOwnerLimit pins the bound a manager has before SetLimits:
// one owner opens DefaultMaxSessionsPerOwner sessions and the next is refused.
func TestManagerDefaultPerOwnerLimit(t *testing.T) {
	m := newTestManager(t)
	if DefaultMaxSessionsPerOwner != 16 {
		t.Errorf("DefaultMaxSessionsPerOwner = %d, want 16", DefaultMaxSessionsPerOwner)
	}
	for i := range DefaultMaxSessionsPerOwner {
		if _, err := m.Open("alice", fmt.Sprintf("s%d", i)); err != nil {
			t.Fatalf("open session %d of %d: %v", i+1, DefaultMaxSessionsPerOwner, err)
		}
	}
	if _, err := m.Open("alice", "one-more"); !errors.Is(err, ErrTooManySessions) {
		t.Fatalf("open past the default bound = %v, want ErrTooManySessions", err)
	}
	if _, err := m.Open("bob", "s0"); err != nil {
		t.Errorf("another owner under the default bound: %v", err)
	}
}
