package sessiontools

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
)

// A call already waiting for a session when it is closed never runs: once the
// session is off the list, the call that takes the turn next is refused.
func TestACallQueuedBeforeACloseIsRefused(t *testing.T) {
	for range 25 {
		m := mustManager(t, t.TempDir(), func() (*repl.Session, error) { return repl.NewSession(), nil })
		if _, err := m.Open(local, "raced"); err != nil {
			t.Fatal(err)
		}
		running, release := make(chan struct{}), make(chan struct{})
		first := make(chan error, 1)
		go func() {
			first <- m.Use(context.Background(), local, "raced", func(*repl.Session) error {
				close(running)
				<-release
				return nil
			})
		}()
		<-running
		m.mu.Lock()
		h := m.sessions[Key{Owner: local, Name: "raced"}]
		m.mu.Unlock()
		queued := make(chan error, 1)
		go func() {
			queued <- m.Use(context.Background(), local, "raced", func(*repl.Session) error {
				return errors.New("the queued call ran after the close")
			})
		}()
		// The running call and the queued one each count as active.
		for h.active.Load() < 2 {
			time.Sleep(100 * time.Microsecond)
		}
		closing := make(chan error, 1)
		go func() { closing <- m.Close(local, "raced") }()
		for slices.Contains(m.Names(local), "raced") {
			time.Sleep(100 * time.Microsecond)
		}
		close(release)
		if err := <-queued; !errors.Is(err, ErrNoSession) {
			t.Fatalf("queued call = %v, want ErrNoSession", err)
		}
		if err := <-first; err != nil {
			t.Fatalf("running call = %v", err)
		}
		if err := <-closing; err != nil {
			t.Fatal(err)
		}
	}
}
