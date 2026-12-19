//go:build !wasm && !windows

package main

import (
	"os"
	"time"
)

// graceFor is how long the first signal waits for the command under way to end.
func graceFor(os.Signal) time.Duration { return stopGrace }
