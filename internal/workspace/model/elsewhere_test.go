package model

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// journaled is how many tables and drops the workspace's resolver keeps for its documents.
func journaled(ws *Workspace) int {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	resolver, _ := ws.semanticsLocked()
	n := resolver.Journaled("")
	for name := range ws.docs {
		n += resolver.Journaled(name)
	}
	return n
}

// A rename check types the arguments of the calls it would move, reading their names
// elsewhere: repeating it without an edit keeps no table more for the document.
func TestRepeatingARenameCheckKeepsNoTableMore(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("a.sysml", []byte(`package P {
		private import ScalarValues::*;
		calc def f { in a : Integer; return : Integer = a; }
	}
	package Caller {
		private import ScalarValues::*;
		private import P::*;
		calc def g { in a : String; return : Integer = 1; }
		attribute x : Integer = 1;
		attribute y : Integer = f(x);
	}`), 1)
	defer ws.Close("a.sysml")
	f := ws.LookupQualified("P::f")
	if len(f) != 1 {
		t.Fatalf("P::f is %d declarations, want 1", len(f))
	}
	check := func() int {
		t.Helper()
		if _, err := ws.RenameConflict(f[0], "f", "g"); err != nil {
			t.Fatal(err)
		}
		return journaled(ws)
	}
	first := check()
	for range 20 {
		check()
	}
	if again := journaled(ws); again != first {
		t.Fatalf("the resolver keeps %d tables after one rename check and %d after twenty more", first, again)
	}
}

// A call selected before the check has compiled an import's filter compiles it while its
// argument is read elsewhere, and the filter's own calls are selected inside that read.
func TestACallSelectedWhileItsArgumentsImportFilterCompiles(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("a.sysml", []byte(`package A {
		private import ScalarValues::*;
		private import NumericalFunctions::*;
		attribute k : Integer = abs(1);
		attribute x : Integer = 42;
	}
	package B {
		private import ScalarValues::*;
		public import A::*[A::k == 1];
	}
	package Caller {
		private import ScalarValues::*;
		calc def g { in v : Integer; return : Integer = v; }
		attribute y : Integer = g(B::x);
	}`), 1)
	defer ws.Close("a.sysml")
	y, g := ws.LookupQualified("Caller::y"), ws.LookupQualified("Caller::g")
	if len(y) != 1 || len(g) != 1 {
		t.Fatalf("Caller::y is %d declarations and Caller::g %d, want 1 each", len(y), len(g))
	}
	call, ok := y[0].Decl.(*ast.Usage).Value.(*ast.InvocationExpr)
	if !ok {
		t.Fatalf("the value of Caller::y is %T, want a call", y[0].Decl.(*ast.Usage).Value)
	}
	var sel *semantics.InvocationSelection
	func() {
		ws.mu.Lock()
		defer ws.mu.Unlock()
		ws.queryLocked("a.sysml", func(_ *resolve.Resolver, sem *semantics.Model) {
			sel = sem.SelectCall(y[0].OwnerScope, call, semantics.PerformsBehavior)
		})
	}()
	if sel == nil || sel.Selected != g[0] {
		t.Fatalf("g(B::x) selects %+v, want Caller::g", sel)
	}
}
