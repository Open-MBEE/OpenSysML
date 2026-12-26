//go:build !sysml_lsp_core

package lsp

import (
	"errors"
	"strings"
	"testing"
)

const debugBoundModel = `package Debug {
	action def Act { first start; action work; done;
		succession first start then work; succession first work then done; }
}
package DebugViews {
	private import StandardViewDefinitions::*;
	view actView : ActionFlowView { expose Debug::Act; }
}
`

// Starting past the cap ends the session longest without a request, tells the client which, and
// releases it; one in use stays, however early it was started.
func TestDebugStartEndsTheIdlestSessionAtTheCap(t *testing.T) {
	s, name, rec := debugServer(t, "bound.sysml", debugBoundModel)
	start := func() string {
		params := &debugStartParams{View: "DebugViews::actView", Target: "Debug::Act"}
		params.TextDocument.URI = name
		return mustDebug(t, s, MethodDebugStart, params).Session
	}
	step := func(id string) error {
		_, err := debugCall(t, s, MethodDebugStep, &debugSessionParams{Session: id})
		return err
	}

	var started []string
	for range maxDebugSessions {
		started = append(started, start())
	}
	if changed := rec.debugChanged(); len(changed) != 0 {
		t.Fatalf("debugChanged below the cap = %v, want none", changed)
	}
	if err := step(started[0]); err != nil {
		t.Fatalf("step the first session: %v", err)
	}
	s.debug.mu.Lock()
	idlest := s.debug.sessions[started[1]]
	s.debug.mu.Unlock()

	newest := start()
	changed := rec.debugChanged()
	if len(changed) != 1 || changed[0].Session != started[1] || changed[0].State != debugEnded || !strings.Contains(changed[0].Reason, "idle longest") {
		t.Fatalf("debugChanged = %+v, want the end of %s", changed, started[1])
	}
	if idlest.ended == "" {
		t.Error("the evicted session is not marked ended")
	}
	if err := step(started[1]); !errors.Is(err, ErrDebugSession) {
		t.Errorf("step the evicted session: %v, want %v", err, ErrDebugSession)
	}
	for _, id := range []string{started[0], started[2], newest} {
		if err := step(id); err != nil {
			t.Errorf("step %s, which was not idlest: %v", id, err)
		}
	}
	for range 2 * maxDebugSessions {
		start()
	}
	s.debug.mu.Lock()
	defer s.debug.mu.Unlock()
	if live := len(s.debug.sessions); live != maxDebugSessions {
		t.Errorf("%d sessions live after many starts, want %d", live, maxDebugSessions)
	}
}
