//go:build !js && !wasip1

package markup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A converter still running when its caller's context is done is stopped, and
// the parse fails with the context's error rather than as a converter failure.
func TestAsciiDocStopsWithItsContext(t *testing.T) {
	started := filepath.Join(t.TempDir(), "started")
	fakeConverter(t, "", "", 0) // skips where no shell runs the double
	t.Setenv(AsciiDocEnv, scriptConverter(t, ": >"+shellQuote(started)+"\nexec sleep 60\n"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(started); err == nil {
				cancel()
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	begun := time.Now()
	_, err := AsciiDoc{}.Parse(ctx, "a\n")
	var tool *ToolError
	if !errors.Is(err, context.Canceled) || errors.As(err, &tool) {
		t.Fatalf("error = %v, want the context's", err)
	}
	if took := time.Since(begun); took > 30*time.Second {
		t.Errorf("the parse returned after %s, want it stopped with its context", took)
	}
}

// A parse past the limit of running converters waits its turn, starts none
// while it waits, and gives the wait up when its context is done.
func TestAsciiDocWaitsItsTurn(t *testing.T) {
	started := filepath.Join(t.TempDir(), "started")
	fakeConverter(t, "", "", 0)
	t.Setenv(AsciiDocEnv, scriptConverter(t, ": >"+shellQuote(started)+"\ncat >/dev/null\nprintf '{}'\n"))
	for range cap(asciiDocSlots) {
		asciiDocSlots <- struct{}{}
	}
	release := func() {
		for range cap(asciiDocSlots) {
			<-asciiDocSlots
		}
	}
	released := false
	defer func() {
		if !released {
			release()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := (AsciiDoc{}).Parse(ctx, "a\n"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want the context's deadline", err)
	}
	if _, err := os.Stat(started); err == nil {
		t.Fatal("a converter was started past the limit")
	}
	release()
	released = true
	if _, err := (AsciiDoc{}).Parse(context.Background(), "a\n"); err != nil {
		t.Fatalf("with a turn free: %v", err)
	}
	if _, err := os.Stat(started); err != nil {
		t.Fatalf("no converter ran with a turn free: %v", err)
	}
}

// A converter answering more than the limit is cut off and fails the parse.
func TestAsciiDocOutputLimit(t *testing.T) {
	fakeConverter(t, "", "", 0)
	t.Setenv(AsciiDocEnv, scriptConverter(t, fmt.Sprintf("cat >/dev/null\nhead -c %d /dev/zero\n", asciiDocOutputLimit+1)))
	_, err := AsciiDoc{}.Parse(context.Background(), "a\n")
	var tool *ToolError
	if !errors.As(err, &tool) || tool.Missing || !strings.Contains(tool.Error(), "answered more than 32 MiB") {
		t.Fatalf("error = %v, want the converter failing over its answer's size", err)
	}
}
