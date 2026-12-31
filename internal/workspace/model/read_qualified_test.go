package model

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// One node read from several scopes answers for each, and a repeated request
// keeps nothing more in the resolver.
func TestReadQualifiedInDocAnswersPerScopeAndKeepsNothingPerRequest(t *testing.T) {
	const name = "file:///model.sysml"
	ws := NewWorkspace()
	ws.Open(name, []byte("package P { part def X; package Q { part def X; } package R; }"), 1)
	qn := ast.QualifiedNameOf("X")
	read := func() {
		for owner, want := range map[string]string{"P::Q": "P::Q::X", "P::R": "P::X"} {
			got, ok := ws.ReadQualifiedInDoc(name, ws.LookupQualified(owner)[0].Scope, qn)
			if !ok || got != ws.LookupQualified(want)[0] {
				t.Fatalf("X read in %s = %v, %t, want %s", owner, got, ok, want)
			}
		}
	}
	kept := func() int {
		ws.mu.Lock()
		defer ws.mu.Unlock()
		resolver, _ := ws.semanticsLocked()
		return resolver.MemoSize()
	}
	read()
	warm := kept()
	for range 20 {
		read()
	}
	if got := kept(); got != warm {
		t.Errorf("20 more requests keep %d more entries in the resolver, want none", got-warm)
	}
}
