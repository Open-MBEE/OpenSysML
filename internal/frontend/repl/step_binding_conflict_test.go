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
    action def Last { attribute a : Integer := 0; attribute b : Integer := 0; bind a = b;
        first start; then action w { assign b := 9; } }
    action def Only { attribute a : Integer := 0; attribute b : Integer := 0; bind a = b;
        assign b := 9; }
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
		// The conflicting move is the run's last: the action has ended, and still failed.
		"Last": "binding conflict: a = 0, b = 9",
		"Only": "binding conflict: a = 0, b = 9",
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

// TestStepStaysFailedAfterLastMoveViolation checks an asserted constraint the run's
// last move breaks fails every later %step and %continue, as a binding conflict does.
func TestStepStaysFailedAfterLastMoveViolation(t *testing.T) {
	const model = `package Asserted {
    private import ScalarValues::*;
    action def Dip { attribute b : Integer := 0; assert constraint { b < 5 }
        first start; then action w { assign b := 9; } }
}`
	const violation = "assertion evaluated to false: b < 5"
	s := NewSession()
	if errs := errorDiagnostics(s.Submit(model).Diagnostics); len(errs) > 0 {
		t.Fatalf("model has errors: %v", errs)
	}
	wants(t, run(t, s, "%action Asserted::Dip"), "✓ Started action executor")
	failed := false
	for range 6 {
		got := run(t, s, "%step")
		if strings.Contains(got, violation) {
			failed = true
		} else if failed {
			t.Fatalf("a step after the violation printed %q, want %s again", got, violation)
		}
		rejects(t, got, "Action completed", "Action already completed")
	}
	if !failed {
		t.Fatalf("no %%step reported %s", violation)
	}
	wants(t, run(t, s, "%continue"), violation)
}
