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
	"github.com/Open-MBEE/OpenSysML/tests/testutil/privatedir"
)

// engineWithDescendants writes a manifest of one engine with a child and a grandchild that
// hold its standard error, and names the files their ids and the stand-in's events go to.
func engineWithDescendants(t *testing.T, mode, timeout string) (pids, record string) {
	t.Helper()
	dir := privatedir.New(t)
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

// startCheck starts a check of model that every engine is asked about, and ends the command
// when the test does.
func startCheck(t *testing.T, binary, model string) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "model.sysml")
	if err := os.WriteFile(path, []byte(model), 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	cmd := exec.Command(binary, "-engine", "all", "-instantiate", "Plant::tank",
		"-action", "Plant::Tank::fill Plant::tank", "-check-property", "Plant::Tank::low", path)
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return cmd, &output
}

// awaitEvent waits until the stand-in has recorded the event.
func awaitEvent(t *testing.T, record, event string) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		events, _ := os.ReadFile(record)
		if strings.Contains(string(events), event) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the engine never recorded %q: %q", event, events)
		}
	}
}

// processIDs reads the process ids the engine's script has written so far.
func processIDs(pids string) []int {
	var started []int
	listed, _ := os.ReadFile(pids)
	for _, field := range strings.Fields(string(listed)) {
		if pid, err := strconv.Atoi(field); err == nil {
			started = append(started, pid)
		}
	}
	return started
}

// engineTree waits for the engine, its child and its grandchild to have started, and ends
// those the test leaves running.
func engineTree(t *testing.T, pids string) []int {
	t.Helper()
	var started []int
	t.Cleanup(func() {
		for _, pid := range started {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	for deadline := time.Now().Add(time.Minute); len(started) != 3; time.Sleep(10 * time.Millisecond) {
		if started = processIDs(pids); time.Now().After(deadline) {
			t.Fatalf("the engine started %v, want itself, a child and a grandchild", started)
		}
	}
	return started
}

// checkingWithTheEngine starts a check the engine is asked to run and waits until its run is
// open with its child and grandchild started; it returns the command and the three process ids.
func checkingWithTheEngine(t *testing.T, binary, pids, record string) (*exec.Cmd, []int) {
	t.Helper()
	cmd, output := startCheck(t, binary, tankModel)
	var started []int
	t.Cleanup(func() {
		for _, pid := range started {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		started = processIDs(pids)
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

// survivors waits for the processes to end and fails the test for those that do not.
func survivors(t *testing.T, started []int) {
	t.Helper()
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
}

// A sysml signalled while its engine is mid-run leaves no engine, child or grandchild
// behind and exits with 128 plus the signal's number.
func TestASignalEndsTheEngineAndItsDescendants(t *testing.T) {
	binary := buildCLI(t)
	// At the default timeout the close outlasts the stopper's grace, which then ends them.
	for _, c := range []struct {
		name    string
		signal  syscall.Signal
		timeout string
		status  int
	}{{"SIGINT at the default timeout", syscall.SIGINT, "", 130}, {"SIGTERM", syscall.SIGTERM, "2s", 143}} {
		t.Run(c.name, func(t *testing.T) {
			pids, record := engineWithDescendants(t, "", c.timeout)
			cmd, started := checkingWithTheEngine(t, binary, pids, record)
			if err := cmd.Process.Signal(c.signal); err != nil {
				t.Fatal(err)
			}
			if got := exitStatus(t, cmd, stopWithin); got != c.status {
				t.Errorf("exit status %d, want %d", got, c.status)
			}
			survivors(t, started)
		})
	}
}

// TestASignalEndsAProbedEngine checks that a signal during -engines -probe, whose engine no
// session holds, ends the engine being probed with its child and grandchild.
func TestASignalEndsAProbedEngine(t *testing.T) {
	binary := buildCLI(t)
	pids, record := engineWithDescendants(t, "silent-describe", "5m")
	cmd := exec.Command(binary, "-engines", "-probe")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	awaitEvent(t, record, "describe ")
	started := engineTree(t, pids)
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	if got := exitStatus(t, cmd, stopWithin); got != 130 {
		t.Errorf("exit status %d, want 130", got)
	}
	survivors(t, started)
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

// stopWithin is how long a run whose command cannot be stopped is given to exit: the
// stopper's grace and the time a loaded machine takes to deliver the signal.
const stopWithin = stopGrace + 10*time.Second

// TestOneSignalEndsARunReadingItsInput checks that a run reading a model from a standard
// input that stays open, a read nothing cancels, exits at the stopper's grace.
func TestOneSignalEndsARunReadingItsInput(t *testing.T) {
	binary := buildCLI(t)
	cmd := exec.Command(binary, "-validate", "-")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close() }()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	// More than a pipe holds, so the write returns only once the run is reading.
	if _, err := stdin.Write(bytes.Repeat([]byte("// held open\n"), 1<<14)); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if got := exitStatus(t, cmd, stopWithin); got != 143 {
		t.Errorf("exit status %d, want 143", got)
	}
}

// TestOneSignalEndsARunItsEngineHolds checks that a run exits at the stopper's grace when
// its engine never answers covers and when it stops reading the requests it is sent.
func TestOneSignalEndsARunItsEngineHolds(t *testing.T) {
	binary := buildCLI(t)
	// A model larger than a pipe holds, so a request for it blocks unread.
	large := tankModel + strings.Repeat("// more than a pipe holds\n", 1<<13)
	for _, c := range []struct{ name, mode, event, model string }{
		{"covers never answered", "silent-covers", "covers ", tankModel},
		{"requests never read", "stops-reading", "stopped reading", large},
	} {
		t.Run(c.name, func(t *testing.T) {
			pids, record := engineWithDescendants(t, c.mode, "5m")
			cmd, _ := startCheck(t, binary, c.model)
			awaitEvent(t, record, c.event)
			started := engineTree(t, pids)
			time.Sleep(time.Second) // the request the engine leaves unread is being written
			if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
				t.Fatal(err)
			}
			if got := exitStatus(t, cmd, stopWithin); got != 130 {
				t.Errorf("exit status %d, want 130", got)
			}
			survivors(t, started)
		})
	}
}

// TestARefusedEngineLeavesNoProcess checks that a check refused because its engine did not
// take or answer covers in time exits with the engine, its child and its grandchild ended.
func TestARefusedEngineLeavesNoProcess(t *testing.T) {
	binary := buildCLI(t)
	large := tankModel + strings.Repeat("// more than a pipe holds\n", 1<<13)
	for _, c := range []struct{ name, mode, model string }{
		{"covers never answered", "silent-covers", tankModel},
		{"covers never read", "stops-reading", large},
		{"covers answered unread", "answers-unread", large},
	} {
		t.Run(c.name, func(t *testing.T) {
			// The exit races the end of the tree, so one clean run proves little.
			for range 6 {
				pids, _ := engineWithDescendants(t, c.mode, "500ms")
				cmd, output := startCheck(t, binary, c.model)
				started := engineTree(t, pids)
				if got := exitStatus(t, cmd, time.Minute); got != 1 {
					t.Errorf("exit status %d, want 1", got)
				}
				if want := "did not answer covers within 500ms"; !strings.Contains(output.String(), want) {
					t.Errorf("output %q, want %q in it", output.String(), want)
				}
				// The host collects the engine's exit before its own; the child and the
				// grandchild are not its to collect, and end as the signal reaches them.
				if running(started[0]) {
					t.Fatalf("of the engine, its child and its grandchild %v, the engine %d outlived sysml", started, started[0])
				}
				survivors(t, started[1:])
			}
		})
	}
}
