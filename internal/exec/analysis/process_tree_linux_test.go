//go:build linux

package analysis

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

func TestToolTimeoutEndsDescendants(t *testing.T) {
	dir := t.TempDir()
	runner := filepath.Join(dir, "runner")
	pidFile := runner + ".pid"
	if err := os.WriteFile(runner, []byte("#!/bin/sh\nsleep 30 &\nprintf '%s\\n' \"$!\" > \"$0.pid\"\nwait\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	e := toolEngine{entry: ToolEntry{ToolName: "forker"}}
	_, err := e.invoke(context.Background(), runner, &composed{}, 300*time.Millisecond, 4096)
	var timeout *runtime.ToolError
	if !errors.As(err, &timeout) || timeout.Kind != runtime.ToolTimeout {
		t.Fatalf("got %v, want a tool timeout", err)
	}
	raw, err := os.ReadFile(pidFile)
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
