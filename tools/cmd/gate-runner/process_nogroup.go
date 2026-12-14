//go:build !unix

package main

import (
	"os"
	"os/exec"
	"time"
)

func interruptSignals() []os.Signal { return []os.Signal{os.Interrupt} }

func setProcessGroup(*exec.Cmd) {
	// Only Unix has the sessions a shard is isolated in; elsewhere it stays in the runner's group.
}

func terminateShard(cmd *exec.Cmd) ([]int, error) {
	if cmd.Process == nil {
		return nil, nil
	}
	return nil, cmd.Process.Kill()
}

func killShardSurvivors(int, []int, time.Time) error { return nil }
