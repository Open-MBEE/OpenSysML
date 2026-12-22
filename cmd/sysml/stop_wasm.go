//go:build wasm

package main

import (
	"context"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
)

// stopper has nothing to stop: a WebAssembly host delivers no signal.
type stopper struct{}

// stopping is the run's stopper.
var stopping stopper

func (stopper) toolContext() (context.Context, func()) {
	return context.WithCancel(context.Background())
}

// hold has nothing to keep.
func (stopper) hold(*repl.Session) {
	// No session outlives a run that no signal interrupts.
}

// onSignal has nothing to wait for.
func (stopper) onSignal() {
	// No signal arrives to wait for.
}

// settle is the status the run ends with.
func (stopper) settle(status int) int { return status }
