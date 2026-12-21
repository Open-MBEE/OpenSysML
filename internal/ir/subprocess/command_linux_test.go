package subprocess

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRunCleansUpDescendantsBeforeReapingLeader(t *testing.T) {
	cmd := exec.Command("sh", "-c", `sleep 30 & printf '%s\n' "$!"`)
	var output bytes.Buffer
	cmd.Stdout = &output
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := Run(ctx, cmd)
	pid, parseErr := strconv.Atoi(strings.TrimSpace(output.String()))
	if parseErr != nil || pid <= 0 {
		t.Fatalf("tool did not report a child PID: %q, run error %v", output.String(), err)
	}
	if err != nil {
		t.Errorf("tool did not exit cleanly: %v", err)
	}
	path := filepath.Join("/proc", strconv.Itoa(pid), "stat")
	for deadline := time.Now().Add(time.Second); ; time.Sleep(10 * time.Millisecond) {
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) || errors.Is(err, syscall.ESRCH) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, state, ok := strings.Cut(string(data), ") "); ok && strings.HasPrefix(state, "Z ") {
			return
		}
		if time.Now().After(deadline) {
			if proc, err := os.FindProcess(pid); err == nil {
				_ = proc.Kill()
			}
			t.Fatalf("child %d survived its leader", pid)
		}
	}
}
