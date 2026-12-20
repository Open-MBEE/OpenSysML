package lsp

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// A batch is served as its members are: a shutdown sent in one is honoured, so
// the exit after it ends the session with status 0.
func TestBatchIsServedOverTheSessionStream(t *testing.T) {
	client, server := net.Pipe()
	t.Cleanup(func() { _ = client.Close() })
	s := NewServer(model.NewWorkspace())
	done := make(chan error, 1)
	go func() { done <- s.Run(context.Background(), server) }()
	go func() { _, _ = io.Copy(io.Discard, client) }()

	if err := client.SetWriteDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatalf("SetWriteDeadline: %v", err)
	}
	for _, msg := range []any{
		map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"capabilities": map[string]any{}}},
		[]any{map[string]any{"jsonrpc": "2.0", "id": 2, "method": "shutdown"}},
		map[string]any{"jsonrpc": "2.0", "method": "exit"},
	} {
		if err := writeMessage(client, msg); err != nil {
			t.Fatalf("write %v: %v", msg, err)
		}
	}
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run returned %v, want nil", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Run did not return after exit")
	}
	if code := s.ExitCode(); code != 0 {
		t.Errorf("ExitCode = %d, want 0: the batched shutdown was not served", code)
	}
}
