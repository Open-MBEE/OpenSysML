//go:build unix

package subprocess

import (
	"os/exec"
	"sync"
	"syscall"
)

// Tree owns a Unix process group.
type Tree struct {
	mu      sync.Mutex
	reaping bool
}

// own starts the engine in a process group of its own, so ending it ends its children with it.
func (*Tree) Prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// adopt has nothing to do: the group is the started process's own.
func (*Tree) Adopt(*exec.Cmd) error { return nil }

// kill ends the engine and every process in its group.
func (t *Tree) Kill(cmd *exec.Cmd) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.reaping {
		killGroup(cmd)
	} else if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func killGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		_ = cmd.Process.Kill()
	}
}

// Wait cleans up the group before releasing the leader PID.
func (t *Tree) Wait(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return cmd.Wait()
	}
	exited := waitWithoutReaping(cmd.Process.Pid)
	t.mu.Lock()
	if exited {
		killGroup(cmd)
	}
	// If exit observation failed, only the process handle is safe to signal.
	t.reaping = true
	t.mu.Unlock()
	return cmd.Wait()
}

// release has nothing to give back.
func (*Tree) Release() {
	// Intentionally empty: a process group holds no handle.
}
