//go:build !unix && !windows

package analysis

import "os/exec"

// processTree is the engine process alone: Plan 9 and the WebAssembly hosts have no means
// here to end a process's descendants with it.
type processTree struct{}

// own has nothing to mark.
func (*processTree) own(*exec.Cmd) {
	// Intentionally empty: there is no process group to mark.
}

// adopt has nothing to do.
func (*processTree) adopt(*exec.Cmd) error { return nil }

// kill ends the engine process.
func (*processTree) kill(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

// release has nothing to give back.
func (*processTree) release() {
	// Intentionally empty: no handle is held.
}
