//go:build unix

package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
)

// engineWithDescendants writes a manifest of one engine with a child and a grandchild that
// hold its standard error, and names the files their ids and the stand-in's events go to.
func engineWithDescendants(t *testing.T, mode, timeout string) (pids, record string) {
	t.Helper()
	dir := t.TempDir()
	pids, record = filepath.Join(dir, "pids"), filepath.Join(dir, "record")
	script := "#!/bin/sh\n" +
		"echo $$ >> " + pids + "\n" +
		"sh -c 'echo $$ >> " + pids + "; sleep 300 & echo $! >> " + pids + "; wait' &\n" +
		`ENGINE_STANDIN_DESCRIBE='{"name":"alpha","version":"1.0.0","protocol":1,"answers":["holds"],"subjects":["action"]}' ` +
		"ENGINE_STANDIN_RECORD=" + record + " ENGINE_STANDIN_MODE=" + mode + " ENGINE_STANDIN_DELAY=10m " +
		"exec " + engineStandin(t) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "alpha.sh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	entry := `{"kind":"engine","name":"alpha","version":"1.0.0","command":["alpha.sh"],"protocol":1,` +
		`"answers":["holds"],"subjects":["action"],"model":["sources"],"witness":"schedule","authority":"bounded"}`
	if err := os.WriteFile(filepath.Join(dir, "alpha.json"), []byte(entry), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(analysis.ToolsEnv, "")
	t.Setenv(analysis.EnginesEnv, dir)
	t.Setenv(analysis.ToolTimeoutEnv, timeout)
	return pids, record
}

// checkingWithTheEngine starts a check the engine is asked to run and waits until its run is
// open with its child and grandchild started; it returns the command and the three process ids.
func checkingWithTheEngine(t *testing.T, binary, pids, record string) (*exec.Cmd, []int) {
	t.Helper()
	model := filepath.Join(t.TempDir(), "model.sysml")
	if err := os.WriteFile(model, []byte(tankModel), 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	cmd := exec.Command(binary, "-engine", "all", "-instantiate", "Plant::tank",
		"-action", "Plant::Tank::fill Plant::tank", "-check-property", "Plant::Tank::low", model)
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var started []int
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		for _, pid := range started {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		started = started[:0]
		listed, _ := os.ReadFile(pids)
		for _, field := range strings.Fields(string(listed)) {
			if pid, err := strconv.Atoi(field); err == nil {
				started = append(started, pid)
			}
		}
		events, _ := os.ReadFile(record)
		if len(started) == 3 && strings.Contains(string(events), "open 1") {
			return cmd, started
		}
		if time.Now().After(deadline) {
			t.Fatalf("the engine's run never opened with its child and grandchild: pids %v, record %q\n%s", started, events, output.String())
		}
	}
}

// running reports whether the process is still running: one that exited and was not
// collected yet is not.
func running(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return true
	}
	after := strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:]))
	return len(after) == 0 || after[0] != "Z"
}

// exitStatus waits for the command and returns the status it exited with, -1 with the test
// failed when a signal ended it; a command that does not exit in time stops the test.
func exitStatus(t *testing.T, cmd *exec.Cmd, within time.Duration) int {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		if !cmd.ProcessState.Exited() {
			t.Errorf("sysml did not exit by itself: %v", cmd.ProcessState)
		}
		return cmd.ProcessState.ExitCode()
	case <-time.After(within):
		t.Fatalf("sysml was still running %s after the signal", within)
		return 0
	}
}

// A sysml signalled while its engine is mid-run leaves no engine, child or grandchild
// behind and exits with 128 plus the signal's number.
func TestASignalEndsTheEngineAndItsDescendants(t *testing.T) {
	binary := buildCLI(t)
	for _, c := range []struct {
		name   string
		signal syscall.Signal
		status int
	}{{"SIGINT", syscall.SIGINT, 130}, {"SIGTERM", syscall.SIGTERM, 143}} {
		t.Run(c.name, func(t *testing.T) {
			pids, record := engineWithDescendants(t, "", "2s")
			cmd, started := checkingWithTheEngine(t, binary, pids, record)
			if err := cmd.Process.Signal(c.signal); err != nil {
				t.Fatal(err)
			}
			if got := exitStatus(t, cmd, time.Minute); got != c.status {
				t.Errorf("exit status %d, want %d", got, c.status)
			}
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
				var left []int
				for _, pid := range started {
					if running(pid) {
						left = append(left, pid)
					}
				}
				if len(left) == 0 {
					return
				}
				if time.Now().After(deadline) {
					t.Fatalf("of the engine, its child and its grandchild %v, %v survived", started, left)
				}
			}
		})
	}
}

// TestASecondSignalExitsAtOnce checks that a signal sent while the first is still ending a
// command whose engine ignores its cancel ends the run without waiting for the engine.
func TestASecondSignalExitsAtOnce(t *testing.T) {
	binary := buildCLI(t)
	pids, record := engineWithDescendants(t, "cancel-ignored", "5m")
	cmd, _ := checkingWithTheEngine(t, binary, pids, record)
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		if events, _ := os.ReadFile(record); strings.Contains(string(events), "cancel ") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the first signal never cancelled the engine's run")
		}
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if got := exitStatus(t, cmd, 20*time.Second); got != 143 {
		t.Errorf("exit status %d, want 143", got)
	}
}

// TestAnInterruptAtAnIdlePromptQuits checks that SIGINT sent to a prompt with no command
// under way still ends it, with the status of a run SIGINT ended.
func TestAnInterruptAtAnIdlePromptQuits(t *testing.T) {
	binary := buildCLI(t)
	cmd := exec.Command(binary)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close() }()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	banner := make([]byte, len("SysML v2 REPL"))
	if _, err := io.ReadFull(stdout, banner); err != nil || string(banner) != "SysML v2 REPL" {
		t.Fatalf("the prompt did not open: %q, %v", banner, err)
	}
	go func() { _, _ = io.Copy(io.Discard, stdout) }()
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	if got := exitStatus(t, cmd, 20*time.Second); got != 130 {
		t.Errorf("exit status %d, want 130", got)
	}
}
