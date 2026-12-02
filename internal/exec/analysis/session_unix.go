//go:build unix

package analysis

import (
	"os/exec"
	"syscall"
)

// processTree is the engine in a process group of its own.
type processTree struct{}

// own starts the engine in a process group of its own, so ending it ends its children with it.
func (*processTree) own(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// adopt has nothing to do: the group is the started process's own.
func (*processTree) adopt(*exec.Cmd) error { return nil }

// kill ends the engine and every process in its group.
func (*processTree) kill(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		_ = cmd.Process.Kill()
	}
}

// release has nothing to give back.
func (*processTree) release() {
	// Intentionally empty: a process group holds no handle.
}
