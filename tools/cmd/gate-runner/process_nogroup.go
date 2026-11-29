//go:build !unix

package main

import (
	"os"
	"os/exec"
	"time"
)

func interruptSignals() []os.Signal { return []os.Signal{os.Interrupt} }

func setProcessGroup(cmd *exec.Cmd) {}

func terminateShard(cmd *exec.Cmd) ([]int, error) {
	if cmd.Process == nil {
		return nil, nil
	}
	return nil, cmd.Process.Kill()
}

func killShardSurvivors(int, []int, time.Time) error { return nil }
