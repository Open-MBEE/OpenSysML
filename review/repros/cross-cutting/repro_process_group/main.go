//go:build review_repro

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

func main() {
	dir, err := os.MkdirTemp("", "process-group-repro-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	pidFile := filepath.Join(dir, "child.pid")
	script := filepath.Join(dir, "forker")
	// The tool starts a child and waits for it; it ignores the protocol and times out.
	body := "#!/bin/sh\nsleep 30 &\necho $! > \"$REPRO_PIDFILE\"\nwait\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		panic(err)
	}
	if err := os.Setenv("REPRO_PIDFILE", pidFile); err != nil {
		panic(err)
	}
	if err := os.Setenv(analysis.ToolTimeoutEnv, "500ms"); err != nil {
		panic(err)
	}
	engine := analysis.NewTool(analysis.ToolEntry{ToolName: "Forker", Executable: script, Variables: []string{}})
	q := analysis.Question{Kind: analysis.Compute, Compute: &analysis.ComputeAsk{Call: &runtime.ToolCall{ToolName: "Forker"}}}
	start := time.Now()
	_, err = engine.Run(context.Background(), nil, q, analysis.Budget{})
	fmt.Printf("Run returned after %s with error: %v\n", time.Since(start).Round(100*time.Millisecond), err)
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		var te *runtime.ToolError
		if !errors.As(err, &te) {
			fmt.Fprintf(os.Stderr, "expected timeout/tool error, got %v\n", err)
		}
	}
	raw, rerr := os.ReadFile(pidFile)
	if rerr != nil {
		// The shell may have been killed before writing the file; retry briefly.
		time.Sleep(300 * time.Millisecond)
		raw, rerr = os.ReadFile(pidFile)
	}
	if rerr != nil {
		fmt.Fprintf(os.Stderr, "no child pid recorded: %v\n", rerr)
		os.Exit(2)
	}
	pid, perr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if perr != nil {
		fmt.Fprintf(os.Stderr, "bad child pid %q: %v\n", raw, perr)
		os.Exit(2)
	}
	alive := syscall.Kill(pid, 0) == nil
	fmt.Printf("child pid %d still alive after tool timeout/cancel: %v\n", pid, alive)
	if alive {
		_ = syscall.Kill(pid, syscall.SIGKILL) // clean up the orphan the bug left behind
		time.Sleep(100 * time.Millisecond)
		fmt.Println("BUG: one-shot tool timeout killed only the direct child; grandchild survived in the shared process group")
		os.Exit(1)
	}
}
