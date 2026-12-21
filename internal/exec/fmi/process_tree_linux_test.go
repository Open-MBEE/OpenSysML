//go:build linux

package fmi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

func TestRunnerTimeoutEndsDescendants(t *testing.T) {
	runner := forkingRunner(t)
	e := engine{limit: func() int { return 4096 }}
	_, err := e.invoke(context.Background(), runner, nil, 300*time.Millisecond)
	var timeout *runtime.ToolError
	if !errors.As(err, &timeout) || timeout.Kind != runtime.ToolTimeout {
		t.Fatalf("got %v, want a tool timeout", err)
	}
	assertRunnerChildStopped(t, runner)
}

func TestSessionRunnerCancellationEndsDescendants(t *testing.T) {
	runner := forkingRunner(t)
	p, err := startSessionProcess(context.Background(), runner, 4096, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.close() })
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := p.command(ctx, sessionCommand{Action: actionInit}, 4096); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want the session command deadline", err)
	}
	<-p.dead
	assertRunnerChildStopped(t, runner)
}

func forkingRunner(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runner := filepath.Join(dir, "runner")
	if err := os.WriteFile(runner, []byte("#!/bin/sh\nsleep 30 &\nprintf '%s\\n' \"$!\" > \"$0.pid\"\nwait\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return runner
}

func assertRunnerChildStopped(t *testing.T, runner string) {
	t.Helper()
	raw, err := os.ReadFile(runner + ".pid")
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		t.Fatalf("invalid child pid: %q", raw)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		state, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
		if os.IsNotExist(err) || errors.Is(err, syscall.ESRCH) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		if i := strings.LastIndex(string(state), ") "); i >= 0 && state[i+2] == 'Z' {
			return
		}
		if time.Now().After(deadline) {
			if proc, err := os.FindProcess(pid); err == nil {
				_ = proc.Kill()
			}
			t.Fatalf("child %d survived the tool timeout", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
