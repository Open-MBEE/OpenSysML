package repl

import (
	"strings"
	"testing"
)

const bindingConflictModel = `package Conflicts {
    private import ScalarValues::*;
    action def DFalse2 { attribute n : Integer := 0; attribute a : Integer = n * 2; attribute b : Integer := 0; bind a = b;
        first start; then action w { assign n := 3; } then action v { assign n := 0; } then done; }
    action def QFalse { attribute a : Integer := 0; attribute b : Integer := 0; bind a = QFalse::b;
        first start; then action w { assign b := 9; } then done; }
    action def Forked {
        attribute n : Integer := 0;
        attribute m : Integer := 1;
        attribute a : Integer = n * m;
        attribute b : Integer := 0;
        bind a = b;
        first start;
        then fork f;
        then x;
        then y;
        action x { assign m := 0; }
        action y { assign n := 1; }
    }
}
`

// TestStepStaysFailedAfterBindingConflict checks a run a binding conflict failed
// answers every later %step and %continue with that conflict, never as completed.
func TestStepStaysFailedAfterBindingConflict(t *testing.T) {
	for action, conflict := range map[string]string{
		"DFalse2": "binding conflict: a = 6, b = 0",
		"QFalse":  "binding conflict: a = 0, b = 9",
		"Forked":  "binding conflict: a = 1, b = 0",
	} {
		t.Run(action, func(t *testing.T) {
			s := NewSession()
			if errs := errorDiagnostics(s.Submit(bindingConflictModel).Diagnostics); len(errs) > 0 {
				t.Fatalf("model has errors: %v", errs)
			}
			wants(t, run(t, s, "%action Conflicts::"+action), "✓ Started action executor")
			failed := false
			for range 8 {
				got := run(t, s, "%step")
				if strings.Contains(got, conflict) {
					failed = true
				} else if failed {
					t.Fatalf("a step after the conflict printed %q, want %s again", got, conflict)
				}
				rejects(t, got, "Action completed", "Action already completed")
			}
			if !failed {
				t.Fatalf("no %%step reported %s", conflict)
			}
			wants(t, run(t, s, "%continue"), conflict)
		})
	}
}
