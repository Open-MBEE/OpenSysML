//go:build review_repro

package repro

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

	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

// TestToolTimeoutLeavesBackgroundChildAlive: analysis.toolEngine.invoke uses
// exec.CommandContext without a process group, so killing a timed-out tool kills
// only the direct process; a background child it spawned keeps running.
func TestToolTimeoutLeavesBackgroundChildAlive(t *testing.T) {
	t.Setenv(analysis.ToolTimeoutEnv, "200ms")
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "child.pid")
	t.Setenv("REPRO_CHILD_PIDFILE", pidfile)
	script := filepath.Join(dir, "slow-tool")
	body := "#!/bin/sh\nsleep 30 &\necho $! > \"$REPRO_CHILD_PIDFILE\"\nwait\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	tool := analysis.NewTool(analysis.ToolEntry{
		ToolName:   "slow",
		Version:    "1",
		Executable: script,
		Variables:  []string{"x"},
	})
	call := &runtime.ToolCall{ToolName: "slow"}
	q := analysis.Question{Kind: analysis.Compute, Compute: &analysis.ComputeAsk{Call: call}}
	_, err := tool.Run(context.Background(), nil, q, analysis.Budget{})
	var fault *runtime.ToolError
	if !errors.As(err, &fault) || fault.Kind != runtime.ToolTimeout {
		t.Fatalf("Run = %v, want a ToolTimeout", err)
	}
	raw, err := os.ReadFile(pidfile)
	if err != nil {
		t.Fatalf("reading child pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("bad pid %q: %v", raw, err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	// Give the kernel a moment to settle the child.
	time.Sleep(100 * time.Millisecond)
	if err := syscall.Kill(pid, 0); err == nil {
		t.Errorf("tool timeout killed only the shell: background child pid %d is still alive", pid)
	}
}
