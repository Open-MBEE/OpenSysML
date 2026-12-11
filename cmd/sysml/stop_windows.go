package main

import (
	"os"
	"syscall"
	"time"
)

// closeGrace is the wait after SIGTERM, which is a console close, a logoff or a shutdown:
// Windows ends the process 5 seconds after any of them, so the exit has to come sooner.
const closeGrace = 2 * time.Second

// graceFor is how long the first signal waits for the command under way to end.
func graceFor(first os.Signal) time.Duration {
	if first == syscall.SIGTERM {
		return closeGrace
	}
	return stopGrace
}
