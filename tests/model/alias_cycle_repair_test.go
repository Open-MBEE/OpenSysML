package model_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// An edit in another document that breaks a cycle of aliases lets the unchanged
// alias resolve: what missed while the cycle stood is not kept past the edit.
func TestAnAliasResolvesOnceAnEditElsewhereBreaksItsCycle(t *testing.T) {
	for _, tc := range []struct{ name, own, cycle, broken string }{
		{"through an import", "package P { private import Q::*; alias A for B; part def T; part x : A; }",
			"package Q { alias B for P::A; }", "package Q { alias B for P::T; }"},
		{"by a qualified name", "package P { alias A for Q::B; part def T; part x : A; }",
			"package Q { alias B for P::A; }", "package Q { alias B for P::T; }"},
		{"a longer cycle", "package P { alias A for Q::B; alias C for Q::D; part def T; part x : C; part y : A; }",
			"package Q { alias B for P::C; alias D for P::A; }", "package Q { alias B for P::T; alias D for P::A; }"},
		{"a longer cycle read from its middle", "package P { part x : C; alias A for Q::B; alias C for Q::D; part def T; }",
			"package Q { alias B for P::C; alias D for P::A; }", "package Q { alias B for P::C; alias D for P::T; }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := model.NewWorkspace()
			ws.Open("own.sysml", []byte(tc.own), 1)
			ws.Open("other.sysml", []byte(tc.cycle), 1)
			if len(ws.Diagnostics("own.sysml")) == 0 {
				t.Fatal("the cycle of aliases was not reported")
			}
			ws.Open("other.sysml", []byte(tc.broken), 2)
			for _, d := range ws.Diagnostics("own.sysml") {
				t.Errorf("after the cycle is broken: %s", d.Message)
			}
		})
	}
}
