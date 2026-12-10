//go:build !wasm

package main

import (
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
)

// stopper ends the run on SIGINT or SIGTERM: the sessions it holds are halted, so the
// engines their commands started end with their children, before the process exits.
type stopper struct {
	mu       sync.Mutex
	sessions []*repl.Session
	// begun is closed at the first signal.
	begun chan struct{}
}

// stopping is the run's stopper.
var stopping = stopper{begun: make(chan struct{})}

// hold has s halted when the run is stopped; once it is, no session is held and none is used.
func (st *stopper) hold(s *repl.Session) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.sessions = append(st.sessions, s)
}

// onSignal stops the run at the first SIGINT or SIGTERM and exits at once at a second,
// which leaves running whatever the command under way had not ended yet.
func (st *stopper) onSignal() {
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		first := <-signals
		close(st.begun)
		go func() { os.Exit(signalStatus(<-signals)) }()
		st.mu.Lock() // kept: a session made from here on is never used
		for _, s := range st.sessions {
			s.Halt()
		}
		os.Exit(signalStatus(first))
	}()
}

// settle returns the status the run ends with, unless a signal is ending it: the status is
// then the signal's, so settle waits for the exit under way.
func (st *stopper) settle(status int) int {
	select {
	case <-st.begun:
		select {}
	default:
		return status
	}
}

// signalStatus is the exit status of a run a signal ended: 128 plus the signal's number.
func signalStatus(sig os.Signal) int {
	if n, ok := sig.(syscall.Signal); ok {
		return 128 + int(n)
	}
	return exitFailed
}
