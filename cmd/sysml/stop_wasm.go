//go:build wasm

package main

import "github.com/Open-MBEE/OpenSysML/internal/frontend/repl"

// stopper has nothing to stop: a WebAssembly host delivers no signal.
type stopper struct{}

// stopping is the run's stopper.
var stopping stopper

// hold has nothing to keep.
func (stopper) hold(*repl.Session) {}

// onSignal has nothing to wait for.
func (stopper) onSignal() {}

// settle is the status the run ends with.
func (stopper) settle(status int) int { return status }
