//go:build unix

package lsp

import (
	"bufio"
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// loadingSession is a served session held in initialized's workspace load: the
// folder's last source is a named pipe, unread until release writes to it.
type loadingSession struct {
	server  *Server
	client  net.Conn
	done    chan error
	first   string
	release func()
}

func startLoadingSession(t *testing.T) *loadingSession {
	t.Helper()
	dir := t.TempDir()
	first := filepath.Join(dir, "a.sysml")
	if err := os.WriteFile(first, []byte("package A { part def Wheel; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	held := filepath.Join(dir, "b.sysml")
	if err := syscall.Mkfifo(held, 0o600); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}

	client, server := net.Pipe()
	t.Cleanup(func() { _ = client.Close() })
	s := NewServer(model.NewWorkspace())
	done := make(chan error, 1)
	go func() { done <- s.Run(context.Background(), server) }()

	if err := client.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatalf("SetDeadline: %v", err)
	}
	folder := string(uri.File(dir))
	if err := writeMessage(client, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{
			"capabilities":     map[string]any{},
			"workspaceFolders": []any{map[string]any{"uri": folder, "name": "held"}},
		},
	}); err != nil {
		t.Fatalf("write initialize: %v", err)
	}
	if msg := readMessage(t, bufio.NewReader(client)); msg["error"] != nil {
		t.Fatalf("initialize answered %v, want a result", msg)
	}
	if err := writeMessage(client, map[string]any{"jsonrpc": "2.0", "method": "initialized", "params": map[string]any{}}); err != nil {
		t.Fatalf("write initialized: %v", err)
	}

	// Opening a pipe for writing returns once it is open for reading: the load
	// has reached the held source.
	opened := make(chan *os.File, 1)
	go func() {
		w, err := os.OpenFile(held, os.O_WRONLY, 0)
		if err != nil {
			close(opened)
			return
		}
		opened <- w
	}()
	var w *os.File
	select {
	case w = <-opened:
	case <-time.After(20 * time.Second):
		// Unblocks the opener, which nothing else would.
		if r, err := os.OpenFile(held, os.O_RDONLY|syscall.O_NONBLOCK, 0); err == nil {
			_ = r.Close()
		}
		t.Fatal("the workspace load never reached the held source")
	}
	if w == nil {
		t.Fatal("could not open the held source for writing")
	}
	released := false
	release := func() {
		if released {
			return
		}
		released = true
		_, _ = w.WriteString("package B { part def Axle; }\n")
		_ = w.Close()
	}
	t.Cleanup(release)
	return &loadingSession{server: s, client: client, done: done, first: first, release: release}
}

// returned waits for Run to return while the workspace load is still held.
func (l *loadingSession) returned(t *testing.T) error {
	t.Helper()
	select {
	case err := <-l.done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return while the workspace load was running")
		return nil
	}
}

// A client that closes the stream while initialized is loading the workspace
// has ended the session: Run returns at once, and the load stops unfinished.
func TestClosedStreamEndsRunDuringTheWorkspaceLoad(t *testing.T) {
	l := startLoadingSession(t)
	if err := l.client.Close(); err != nil {
		t.Fatalf("closing the stream: %v", err)
	}
	if err := l.returned(t); err != nil {
		t.Errorf("Run returned %v, want nil for a stream the client closed", err)
	}
	if code := l.server.ExitCode(); code != 0 {
		t.Errorf("ExitCode = %d, want 0", code)
	}

	l.release()
	deadline := time.Now().Add(20 * time.Second)
	for initializedRunning() {
		if time.Now().After(deadline) {
			t.Fatal("the initialized handler was still running after the session ended")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if doc := l.server.ws.Document(l.first); doc != nil {
		t.Errorf("%s was indexed by a load whose session had ended", l.first)
	}
}

// initializedRunning reports whether some goroutine is serving initialized.
func initializedRunning() bool {
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			return strings.Contains(string(buf[:n]), "lsp.(*Server).Initialized(")
		}
		buf = make([]byte, 2*len(buf))
	}
}

// What was read before the stream ended still counts, in order: an exit sent
// just before the client closes it decides the status, with any shutdown before.
func TestExitReadBeforeTheStreamEndsDecidesTheStatus(t *testing.T) {
	for _, tc := range []struct {
		name     string
		shutdown bool
		want     int
	}{
		{name: "exit after shutdown", shutdown: true, want: 0},
		{name: "exit without shutdown", shutdown: false, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := startLoadingSession(t)
			if tc.shutdown {
				if err := writeMessage(l.client, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "shutdown"}); err != nil {
					t.Fatalf("write shutdown: %v", err)
				}
			}
			if err := writeMessage(l.client, map[string]any{"jsonrpc": "2.0", "method": "exit"}); err != nil {
				t.Fatalf("write exit: %v", err)
			}
			if err := l.client.Close(); err != nil {
				t.Fatalf("closing the stream: %v", err)
			}
			if err := l.returned(t); err != nil {
				t.Errorf("Run returned %v, want nil for a session the client exited", err)
			}
			if code := l.server.ExitCode(); code != tc.want {
				t.Errorf("ExitCode = %d, want %d", code, tc.want)
			}
		})
	}
}
