// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

package jsonrpc

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"
)

// lockedBuffer is a buffer a returned Serve's call may still try to write.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Len()
}

func serveEnded(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Serve = %v, want context.Canceled", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Serve did not return after its context was cancelled with the input still open")
	}
}

// Serve returns its context's error when the context ends with the input still
// open, and a call that outlives it writes no answer.
func TestServeReturnsWhenContextEnds(t *testing.T) {
	t.Run("waiting for a frame", func(t *testing.T) {
		inR, inW := io.Pipe()
		defer inW.Close()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			done <- Serve(ctx, inR, io.Discard, func(context.Context, string, []byte) ([]byte, error) { return []byte("{}"), nil })
		}()
		cancel()
		serveEnded(t, done)
	})
	t.Run("waiting for a call", func(t *testing.T) {
		inR, inW := io.Pipe()
		defer inW.Close()
		ctx, cancel := context.WithCancel(context.Background())
		called, release, answered := make(chan context.Context, 1), make(chan struct{}), make(chan struct{})
		var out lockedBuffer
		done := make(chan error, 1)
		go func() {
			done <- Serve(ctx, inR, &out, func(ctx context.Context, _ string, _ []byte) ([]byte, error) {
				defer close(answered)
				called <- ctx
				<-release
				return []byte("{}"), nil
			})
		}()
		body := `{"jsonrpc":"2.0","id":1,"method":"M"}`
		go func() { _, _ = io.WriteString(inW, "Content-Length: 37\r\n\r\n"+body) }()
		callCtx := <-called
		cancel()
		serveEnded(t, done)
		if callCtx.Err() == nil {
			t.Error("the call in flight was not cancelled")
		}
		close(release)
		<-answered
		inW.Close()
		time.Sleep(50 * time.Millisecond)
		if out.Len() != 0 {
			t.Errorf("an answer was written after Serve returned: %d bytes", out.Len())
		}
	})
}
