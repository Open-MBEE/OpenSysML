package main

import (
	"strings"
	"testing"
)

// proofModel has properties over an action's own attribute and over the performing
// object's, each false only at a state the run reaches after its start.
const proofModel = `package Proof {
    private import ScalarValues::*;

    action def Unasserted {
        attribute n : Integer := 0;
        first start;
        then action a { assign n := 1; }
        then done;
    }

    action def Overshoot {
        attribute n : Integer := 0;
        assert constraint small { n < 3 }
        first start;
        then action a { assign n := 1; }
        then action b { assign n := n + 5; }
        then done;
    }

    action def Dip {
        attribute n : Integer := 0;
        constraint zeroAfterFirst { n == 0 }
        first start;
        then action a { assign n := 6; }
        then action b { assign n := 0; }
        then done;
    }

    action def Finish {
        attribute n : Integer := 0;
        constraint stillZero { n == 0 }
        first start;
        then action a { assign n := 6; }
        then done;
    }

    part def Counter {
        attribute n : Integer := 0;
        constraint stillZero { n == 0 }
        action move {
            first start;
            then action a { assign n := 6; }
            then done;
        }
    }
    part counter : Counter;

    action def Kept {
        attribute n : Integer := 0;
        assert constraint small { n < 3 }
        first start;
        then action a { assign n := 1; }
        then done;
    }

    action def Safe {
        attribute n : Integer := 0;
        constraint small { n < 3 }
        first start;
        then action a { assign n := 1; }
        then done;
    }
}
`

// TestCheckPropertyReadsTheRunsOwnAttributes checks that the search evaluates a
// property over the action's own attribute against the value the run holds at each
// state, the completed one included, not against the attribute's declared default.
func TestCheckPropertyReadsTheRunsOwnAttributes(t *testing.T) {
	binary := buildCLI(t)

	for _, tc := range []struct {
		action, property string
		status           int
		want             []string
	}{
		{"Proof::Dip", "Proof::Dip::zeroAfterFirst", 1, []string{"Proof::Dip::zeroAfterFirst is false after", "standing: violated"}},
		{"Proof::Finish", "Proof::Finish::stillZero", 1, []string{"Proof::Finish::stillZero is false after", "standing: violated"}},
		{"Proof::Safe", "Proof::Safe::small", 0, []string{"no violation, exhaustive", "standing: holds"}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			got := check(t, binary, proofModel, "-engine", "check", "-action", tc.action, "-check-property", tc.property)
			wantReport(t, got, tc.status, tc.want...)
		})
	}
}

// TestEnginesAgreeOnAPropertyOfThePerformingObject checks that the solver starts the
// performing object's attribute at the value the object holds, so it finds the
// violation the search finds rather than one at the starting state.
func TestEnginesAgreeOnAPropertyOfThePerformingObject(t *testing.T) {
	needsSolver(t)
	binary := buildCLI(t)
	args := []string{"-instantiate", "Proof::counter", "-action", "Proof::Counter::move counter",
		"-check-property", "Proof::Counter::stillZero", "-check-timeout", solverTimeout}

	searched := check(t, binary, proofModel, append([]string{"-engine", "check"}, args...)...)
	wantReport(t, searched, 1, "Proof::Counter::stillZero is false after 2 moves", "standing: violated")

	solved := check(t, binary, proofModel, append([]string{"-engine", "smt"}, args...)...)
	wantReport(t, solved, 1, "at step 2: constraint stillZero", "standing: violated")
	if strings.Contains(solved.output(), "move 0") {
		t.Errorf("the solver claims a violation at the starting state:\n%s", solved.output())
	}

	both := check(t, binary, proofModel, append([]string{"-engine", "all"}, args...)...)
	wantReport(t, both, 1, "standing: violated")
	if strings.Contains(both.output(), "not covered") {
		t.Errorf("the engines disagree:\n%s", both.output())
	}
}

// TestProofWithoutAPropertySaysWhatItProved checks that a solver proof asked with no
// property named reports what it covers, not an unqualified holds.
func TestProofWithoutAPropertySaysWhatItProved(t *testing.T) {
	needsSolver(t)
	binary := buildCLI(t)

	got := check(t, binary, proofModel, "-engine", "smt", "-action", "Proof::Unasserted", "-check-timeout", solverTimeout)
	wantReport(t, got, 0, "no property named", "standing: no deadlock or failure (proved")
	if strings.Contains(got.output(), "holds") {
		t.Errorf("a proof with no property named reports holds:\n%s", got.output())
	}

	named := check(t, binary, proofModel, "-engine", "smt", "-action", "Proof::Safe", "-check-property", "Proof::Safe::small", "-check-timeout", solverTimeout)
	wantReport(t, named, 0, "Action Proof::Safe: holds", "standing: holds (proved")
}

// TestAssertedConstraintOfAnActionHoldsThroughoutItsPerformance checks that every
// engine evaluates the constraint an action asserts of itself at each state its
// performance reaches, against the values it holds there, with no property named.
func TestAssertedConstraintOfAnActionHoldsThroughoutItsPerformance(t *testing.T) {
	binary := buildCLI(t)
	const violation = "constraint small: assertion evaluated to false: n < 3"

	t.Run("run", func(t *testing.T) {
		wantReport(t, check(t, binary, proofModel, "-action", "Proof::Overshoot"), 2, violation)
		wantReport(t, check(t, binary, proofModel, "-action", "Proof::Kept"), 0, "Action completed")
	})
	t.Run("check", func(t *testing.T) {
		broken := check(t, binary, proofModel, "-engine", "check", "-action", "Proof::Overshoot")
		wantReport(t, broken, 1, "assert constraint small is false after 3 moves", "standing: violated")
		kept := check(t, binary, proofModel, "-engine", "check", "-action", "Proof::Kept")
		wantReport(t, kept, 0, "no violation, exhaustive", "checking assert constraint small")
	})
	t.Run("smt", func(t *testing.T) {
		needsSolver(t)
		broken := check(t, binary, proofModel, "-engine", "smt", "-action", "Proof::Overshoot", "-check-timeout", solverTimeout)
		wantReport(t, broken, 1, "at step 3: "+violation, "standing: violated")
		kept := check(t, binary, proofModel, "-engine", "smt", "-action", "Proof::Kept", "-check-timeout", solverTimeout)
		wantReport(t, kept, 0, "Action Proof::Kept: holds", "standing: holds (proved", "checking assert constraint small")
	})
}
