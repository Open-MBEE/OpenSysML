//go:build !wasm

package main

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
)

// stopper ends the run on SIGINT or SIGTERM: the sessions it holds are halted, so the
// engines their commands started end with their children, before the process exits.
type stopper struct {
	mu       sync.Mutex
	sessions []*repl.Session
	toolMu   sync.Mutex
	tools    sync.WaitGroup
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

// stopGrace is how long a first SIGINT or SIGTERM waits for the command under way to end.
const stopGrace = 5 * time.Second

func (st *stopper) toolContext() (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	st.toolMu.Lock()
	select {
	case <-st.begun:
		st.toolMu.Unlock()
		cancel()
		return ctx, cancel
	default:
		st.tools.Add(1)
	}
	st.toolMu.Unlock()
	go func() {
		select {
		case <-st.begun:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, func() {
		cancel()
		st.tools.Done()
	}
}

// onSignal stops the run at the first SIGINT or SIGTERM and exits once the command under way
// has ended or the signal's grace has passed, with every engine still running ended either way.
func (st *stopper) onSignal() {
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		first := <-signals
		st.toolMu.Lock()
		close(st.begun)
		st.toolMu.Unlock()
		// A second signal exits at once and leaves running what has not ended yet.
		go func() { os.Exit(signalStatus(<-signals)) }()
		exit := func() {
			analysis.EndEngines()
			os.Exit(signalStatus(first))
		}
		time.AfterFunc(graceFor(first), exit)
		st.mu.Lock() // kept: a session made from here on is never used
		for _, s := range st.sessions {
			s.Halt()
		}
		st.tools.Wait()
		exit()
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
