//go:build review_repro

package repro

import (
	"testing"
)

const debugSessionsModel = `
package Debug {
  private import ScalarValues::*;
  action def Act {
    first start;
    action work;
    done;
    succession first start then work;
    succession first work then done;
  }
}
package DebugViews {
  private import StandardViewDefinitions::*;
  view actView : ActionFlowView { expose Debug::Act; }
}
`

// Starts 16 debug sessions without stopping any and shows all remain live: the
// server neither caps live sessions nor expires idle ones.
func TestDebugSessionsAccumulateWithoutBound(t *testing.T) {
	c := startLSP(t)
	c.send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"capabilities": map[string]any{}}})
	c.waitID(1)
	const docURI = "file:///tmp/debug_sessions.sysml"
	c.send(map[string]any{"jsonrpc": "2.0", "method": "initialized", "params": map[string]any{}})
	c.send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{
		"textDocument": map[string]any{"uri": docURI, "languageId": "sysml", "version": 1, "text": debugSessionsModel},
	}})
	const sessions = 16
	var ids []string
	nextID := 2
	for i := 0; i < sessions; i++ {
		c.send(map[string]any{"jsonrpc": "2.0", "id": nextID, "method": "opensysml/debug/start", "params": map[string]any{
			"textDocument": map[string]any{"uri": docURI},
			"view":         "DebugViews::actView",
			"target":       "Debug::Act",
		}})
		reply := c.waitID(nextID)
		nextID++
		if e, ok := reply["error"]; ok {
			t.Fatalf("start %d refused after %d sessions: %v", i, len(ids), e)
		}
		result, _ := reply["result"].(map[string]any)
		session, _ := result["session"].(string)
		if session == "" {
			t.Fatalf("start %d reply has no session: %v", i, reply)
		}
		ids = append(ids, session)
	}
	// Any idle expiry shorter than a second would have ended early sessions;
	// none have been stopped, and every one still answers a step request.
	live := 0
	for _, id := range ids {
		c.send(map[string]any{"jsonrpc": "2.0", "id": nextID, "method": "opensysml/debug/step", "params": map[string]any{"session": id}})
		reply := c.waitID(nextID)
		nextID++
		if e, ok := reply["error"]; ok {
			t.Logf("session %s ended: %v", id, e)
			continue
		}
		live++
	}
	t.Logf("%d of %d started debug sessions are still live", live, sessions)
	if live == sessions {
		t.Errorf("server holds all %d debug sessions live simultaneously with no cap or idle expiry", live)
	}
}
