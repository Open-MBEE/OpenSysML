//go:build unix

package subprocess

import (
	"os/exec"
	"syscall"
)

// Tree owns a Unix process group.
type Tree struct{}

// own starts the engine in a process group of its own, so ending it ends its children with it.
func (*Tree) Prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// adopt has nothing to do: the group is the started process's own.
func (*Tree) Adopt(*exec.Cmd) error { return nil }

// kill ends the engine and every process in its group.
func (*Tree) Kill(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		_ = cmd.Process.Kill()
	}
}

// release has nothing to give back.
func (*Tree) Release() {
	// Intentionally empty: a process group holds no handle.
}
