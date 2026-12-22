//go:build !unix && !windows

package subprocess

import "os/exec"

// Tree controls only the direct process on this host.
type Tree struct{}

// own has nothing to mark.
func (*Tree) Prepare(*exec.Cmd) {
	// Intentionally empty: there is no process group to mark.
}

// adopt has nothing to do.
func (*Tree) Adopt(*exec.Cmd) error { return nil }

// kill ends the engine process.
func (*Tree) Kill(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (*Tree) Wait(cmd *exec.Cmd) error { return cmd.Wait() }

// release has nothing to give back.
func (*Tree) Release() {
	// Intentionally empty: no handle is held.
}
