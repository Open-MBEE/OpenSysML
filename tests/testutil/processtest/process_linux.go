//go:build linux

package processtest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const NoisyFailure = "head -c 2097152 /dev/zero | tr '\\000' x >&2; printf ' final diagnostic\\n' >&2; exit 1\n"
const Hanging = "sleep 30 &\nprintf '%s\\n' \"$!\" > \"$0.pid\"\nwait\n"

type testContext interface {
	Helper()
	TempDir() string
	Fatal(...any)
	Fatalf(string, ...any)
}

func Script(t testContext, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil { // #nosec G306 -- the test tool must be executable
		t.Fatal(err)
	}
	return path
}

func CheckCancellation(t testContext, path string, run func(context.Context) error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()
	var pid int
	start := time.After(20 * time.Second)
	for pid <= 0 {
		select {
		case err := <-done:
			t.Fatalf("tool returned before cancellation: %v", err)
		case <-start:
			t.Fatal("tool did not record a child PID")
		case <-time.After(10 * time.Millisecond):
			raw, err := os.ReadFile(filepath.Clean(path + ".pid"))
			if err == nil {
				pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
			} else if !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("tool returned %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		kill(pid)
		t.Fatal("tool did not return after cancellation")
	}
	deadline := time.Now().Add(time.Second)
	for {
		raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
		if os.IsNotExist(err) || errors.Is(err, syscall.ESRCH) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, state, ok := strings.Cut(string(raw), ") "); ok && strings.HasPrefix(state, "Z ") {
			return
		}
		if time.Now().After(deadline) {
			kill(pid)
			t.Fatalf("child %d survived cancellation", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func kill(pid int) {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}
