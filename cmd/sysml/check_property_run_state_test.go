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

// The search evaluates a property over the action's own attribute against the value
// the run holds at each state, the completed one included, not its declared default.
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

// The solver starts the performing object's attribute at the value the object holds,
// so it finds the violation the search finds rather than one at the starting state.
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

// A solver proof asked with no property named reports what it covers, not an
// unqualified holds.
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

// Every engine evaluates the constraint an action asserts of itself at each state its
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

const assertedShapesModel = `package Shapes {
    private import ScalarValues::*;

    constraint def Small { in v : Integer; v < 3 }

    action def TypedKept {
        attribute n : Integer := 0;
        assert constraint s : Small { in v = n; }
        constraint pos { n >= 0 }
        first start;
        then action a { assign n := 1; }
        then done;
    }

    action def TypedBroken {
        attribute n : Integer := 0;
        assert constraint s : Small { in v = n; }
        first start;
        then action a { assign n := 6; }
        then done;
    }

    action def Nested {
        attribute n : Integer := 0;
        first start;
        then action a {
            attribute k : Integer := 0;
            assert constraint ksmall { k < 3 }
            first start;
            then action a1 { assign k := 7; }
            then action a2 { assign k := 0; }
            then done;
        }
        then done;
    }

    part def Der {
        attribute n : Integer := 0;
        attribute twice : Integer = n * 2;
        attribute m : Integer := 0;
        constraint low { twice < 3 }
        action move {
            first start;
            then action a { assign n := 6; }
            then action b { assign m := twice; }
            then done;
        }
    }
    part der : Der;

    state def Machine {
        attribute n : Integer := 0;
        assert constraint small { n < 3 }
        entry; then busy;
        state busy { entry action { assign n := 5; } }
    }

    state def Kept {
        attribute n : Integer := 0;
        assert constraint small { n < 3 }
        entry; then busy;
        state busy { entry action { assign n := 2; } }
    }
}
`

// An asserted constraint typed by a constraint definition is read through the
// arguments it binds, so the solver proves or refutes it as the search does.
func TestAssertedConstraintTypedByADefinitionIsDecided(t *testing.T) {
	binary := buildCLI(t)
	kept := check(t, binary, assertedShapesModel, "-engine", "check", "-action", "Shapes::TypedKept")
	wantReport(t, kept, 0, "no violation, exhaustive", "checking assert constraint s")
	broken := check(t, binary, assertedShapesModel, "-engine", "check", "-action", "Shapes::TypedBroken")
	wantReport(t, broken, 1, "assert constraint s is false after 2 moves")

	t.Run("smt", func(t *testing.T) {
		needsSolver(t)
		kept := check(t, binary, assertedShapesModel, "-engine", "smt", "-action", "Shapes::TypedKept", "-check-timeout", solverTimeout)
		wantReport(t, kept, 0, "Action Shapes::TypedKept: holds", "standing: holds (proved", "checking assert constraint s")
		named := check(t, binary, assertedShapesModel, "-engine", "smt", "-action", "Shapes::TypedKept",
			"-check-property", "Shapes::TypedKept::pos", "-check-timeout", solverTimeout)
		wantReport(t, named, 0, "Action Shapes::TypedKept: holds", "standing: holds (proved")
		broken := check(t, binary, assertedShapesModel, "-engine", "smt", "-action", "Shapes::TypedBroken", "-check-timeout", solverTimeout)
		wantReport(t, broken, 1, "at step 2: constraint s: assertion evaluated to false", "standing: violated")
	})
}

// An action declared in another's body asserts over its own performance: a run and
// the search both stop where its assertion turns false.
func TestAssertedConstraintOfANestedActionIsChecked(t *testing.T) {
	binary := buildCLI(t)
	const violation = "constraint ksmall: assertion evaluated to false: k < 3"
	wantReport(t, check(t, binary, assertedShapesModel, "-action", "Shapes::Nested"), 2, violation)
	wantReport(t, check(t, binary, assertedShapesModel, "-engine", "check", "-action", "Shapes::Nested"), 1, violation, "standing: violated")
}

// A derived attribute of the performing object follows the values it is computed
// from, so the solver finds the violation the search finds.
func TestEnginesAgreeOnADerivedAttributeOfThePerformingObject(t *testing.T) {
	binary := buildCLI(t)
	args := []string{"-instantiate", "Shapes::der", "-action", "Shapes::Der::move der", "-check-property", "Shapes::Der::low"}
	searched := check(t, binary, assertedShapesModel, append([]string{"-engine", "check"}, args...)...)
	wantReport(t, searched, 1, "Shapes::Der::low is false after 2 moves")

	t.Run("smt", func(t *testing.T) {
		needsSolver(t)
		solved := check(t, binary, assertedShapesModel, append([]string{"-engine", "smt", "-check-timeout", solverTimeout}, args...)...)
		wantReport(t, solved, 1, "at step 2: constraint low: assertion evaluated to false: twice < 3", "standing: violated")
	})
}

// A state definition is an action definition, so its asserted constraint holds at
// every state of the machine's performance too.
func TestAssertedConstraintOfAStateDefinitionHoldsThroughoutItsPerformance(t *testing.T) {
	binary := buildCLI(t)
	const violation = "constraint small: assertion evaluated to false: n < 3"
	wantReport(t, check(t, binary, assertedShapesModel, "-state", "Shapes::Machine"), 2, violation)
	wantReport(t, check(t, binary, assertedShapesModel, "-state", "Shapes::Kept"), 0)
	broken := check(t, binary, assertedShapesModel, "-engine", "check", "-state", "Shapes::Machine")
	wantReport(t, broken, 1, "assert constraint small is false after 0 moves", "standing: violated")
	kept := check(t, binary, assertedShapesModel, "-engine", "check", "-state", "Shapes::Kept")
	wantReport(t, kept, 0, "no violation, exhaustive", "checking assert constraint small")
}
