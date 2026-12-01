package main

import (
	"strings"
	"testing"
)

// heldModel has assertions owned by an entry action, by an enclosing state and by a
// machine an object exhibits, and solver shapes whose answer once differed from the search's.
const heldModel = `package Held {
    private import ScalarValues::*;

    state def EntryAsserts {
        attribute n : Integer := 0;
        entry; then s1;
        state s1 {
            entry action e {
                attribute k : Integer := 0;
                assert constraint ks { k < 3 }
                first start;
                then action x { assign k := 9; }
                then action y { assign n := 1; }
                then done;
            }
        }
    }

    state def EntryOverMachine {
        attribute n : Integer := 0;
        entry; then s1;
        state s1 {
            entry action e {
                assert constraint ns { n < 3 }
                first start;
                then action x { assign n := 9; }
                then action y { assign n := 1; }
                then done;
            }
        }
    }

    state def EntryKept {
        attribute n : Integer := 0;
        entry; then s1;
        state s1 {
            entry action e {
                attribute k : Integer := 0;
                assert constraint ks { k < 3 }
                first start;
                then action x { assign k := 2; }
                then action y { assign n := 1; }
                then done;
            }
        }
    }

    state def Enclosing {
        attribute n : Integer := 0;
        entry; then outer;
        state outer {
            assert constraint small { n < 3 }
            entry; then inner;
            state inner { entry action { assign n := 5; } }
        }
    }

    state def EnclosingKept {
        attribute n : Integer := 0;
        entry; then outer;
        state outer {
            assert constraint small { n < 3 }
            entry; then inner;
            state inner { entry action { assign n := 2; } }
        }
    }

    part def Box {
        attribute n : Integer := 0;
        exhibit state m {
            assert constraint small { n < 3 }
            entry; then a;
            state a;
        }
        action move {
            first start;
            then action a { assign n := 9; }
            then done;
        }
        action nudge {
            first start;
            then action a { assign n := 2; }
            then done;
        }
    }
    part box : Box;

    part def Crate {
        attribute n : Integer := 0;
        exhibit state m {
            entry; then a;
            state a { assert constraint small { n < 3 } }
        }
        action move {
            first start;
            then action a { assign n := 9; }
            then done;
        }
    }
    part crate : Crate;

    constraint def Both { in a : Integer; in b : Integer; a > 0 and b < 3 }

    action def Skipped {
        attribute n : Integer := 0;
        assert constraint c : Both { in a = n; in b = 10 / n; }
        first start;
        then action x { assign n := 0; }
        then done;
    }

    action def Guarded {
        attribute n : Integer := 0;
        assert constraint c { n == 0 or 10 / n > 1 }
        first start;
        then action x { assign n := 2; }
        then action y { assign n := 20; }
        then done;
    }

    action def GuardedKept {
        attribute n : Integer := 0;
        assert constraint c { n == 0 or 10 / n > 1 }
        first start;
        then action x { assign n := 2; }
        then done;
    }

    part def Counter {
        attribute m : Integer := 0;
        attribute twice : Integer = m * 2;
        constraint stillZero { twice == 0 }
        action move {
            first start;
            then action a { assign twice := 6; }
            then done;
        }
    }
    part counter : Counter;
}
`

// An entry action of a state asserts over its own performance like any other action.
func TestAssertedConstraintOfAnEntryActionIsChecked(t *testing.T) {
	binary := buildCLI(t)
	for machine, violation := range map[string]string{
		"Held::EntryAsserts":     "entry action: constraint ks: assertion evaluated to false: k < 3",
		"Held::EntryOverMachine": "entry action: constraint ns: assertion evaluated to false: n < 3",
	} {
		t.Run(machine, func(t *testing.T) {
			wantReport(t, check(t, binary, heldModel, "-state", machine), 2, violation)
			wantReport(t, check(t, binary, heldModel, "-engine", "check", "-state", machine), 1, violation, "standing: violated")
		})
	}
	wantReport(t, check(t, binary, heldModel, "-state", "Held::EntryKept"), 0)
	wantReport(t, check(t, binary, heldModel, "-engine", "check", "-state", "Held::EntryKept"), 0, "no violation, exhaustive")
}

// A state's asserted constraint holds while a state nested in it is the active one.
func TestAssertedConstraintOfAnEnclosingStateIsChecked(t *testing.T) {
	binary := buildCLI(t)
	const violation = "constraint small: assertion evaluated to false: n < 3"
	wantReport(t, check(t, binary, heldModel, "-state", "Held::Enclosing"), 2, violation)
	wantReport(t, check(t, binary, heldModel, "-engine", "check", "-state", "Held::Enclosing"), 1, violation, "standing: violated")
	wantReport(t, check(t, binary, heldModel, "-state", "Held::EnclosingKept"), 0)
	wantReport(t, check(t, binary, heldModel, "-engine", "check", "-state", "Held::EnclosingKept"), 0, "no violation, exhaustive")
}

// A machine an object exhibits asserts over the object's values, so an action of the
// object that breaks the assertion fails in a run and in the search.
func TestAssertedConstraintOfAnExhibitedMachineIsChecked(t *testing.T) {
	binary := buildCLI(t)
	const violation = "constraint small: assertion evaluated to false: n < 3"
	move := []string{"-instantiate", "Held::box", "-action", "Held::Box::move box"}
	nudge := []string{"-instantiate", "Held::box", "-action", "Held::Box::nudge box"}
	wantReport(t, check(t, binary, heldModel, move...), 2, violation)
	wantReport(t, check(t, binary, heldModel, append([]string{"-engine", "check"}, move...)...), 1, "failure after 2 moves: "+violation, "standing: violated")
	wantReport(t, check(t, binary, heldModel, nudge...), 0)
	wantReport(t, check(t, binary, heldModel, append([]string{"-engine", "check"}, nudge...)...), 0, "no violation, exhaustive")
}

// The solver checks what an exhibited machine asserts of the object, and refuses
// rather than proves where a state inside the machine asserts it.
func TestSolverChecksAnExhibitedMachinesAssertedConstraint(t *testing.T) {
	binary := buildCLI(t)
	needsSolver(t)
	smt := func(action string) []string {
		part := strings.ToLower(strings.Split(action, "::")[0])
		return []string{"-engine", "smt", "-instantiate", "Held::" + part, "-action", "Held::" + action + " " + part, "-check-timeout", solverTimeout}
	}
	wantReport(t, check(t, binary, heldModel, smt("Box::move")...), 1, "at step 2: constraint small: assertion evaluated to false: n < 3", "standing: violated")
	wantReport(t, check(t, binary, heldModel, smt("Box::nudge")...), 0, "standing: holds (proved")
	crate := []string{"-instantiate", "Held::crate", "-action", "Held::Crate::move crate"}
	wantReport(t, check(t, binary, heldModel, append([]string{"-engine", "check"}, crate...)...), 1, "standing: violated")
	wantReport(t, check(t, binary, heldModel, smt("Crate::move")...), 2, "asserted constraint of a state", "standing: not covered")
}

// A bound argument a short circuit never reads need not have a value: the solver
// refutes the assertion the search refutes.
func TestSolverRefutesAnAssertionThatSkipsAnUndefinedArgument(t *testing.T) {
	binary := buildCLI(t)
	searched := check(t, binary, heldModel, "-engine", "check", "-action", "Held::Skipped")
	wantReport(t, searched, 1, "assert constraint c is false after 0 moves")
	needsSolver(t)
	solved := check(t, binary, heldModel, "-engine", "smt", "-action", "Held::Skipped", "-check-timeout", solverTimeout)
	wantReport(t, solved, 1, "at step 0: constraint c: assertion evaluated to false", "standing: violated")
}

// The solver reads a division a connective guards only where the evaluator
// reaches it, so it proves the assertion that holds and refutes the one that fails.
func TestSolverDecidesAnAssertionDividingBehindAGuard(t *testing.T) {
	binary := buildCLI(t)
	wantReport(t, check(t, binary, heldModel, "-engine", "check", "-action", "Held::GuardedKept"), 0, "no violation, exhaustive")
	wantReport(t, check(t, binary, heldModel, "-engine", "check", "-action", "Held::Guarded"), 1, "assert constraint c is false after 3 moves")
	needsSolver(t)
	kept := check(t, binary, heldModel, "-engine", "smt", "-action", "Held::GuardedKept", "-check-timeout", solverTimeout)
	wantReport(t, kept, 0, "standing: holds (proved")
	broken := check(t, binary, heldModel, "-engine", "smt", "-action", "Held::Guarded", "-check-timeout", solverTimeout)
	wantReport(t, broken, 1, "at step 3: constraint c: assertion evaluated to false", "standing: violated")
}

// The solver refuses an action that writes a derived attribute of the performing
// object rather than prove a property the write breaks.
func TestSolverRefusesAWriteToADerivedAttributeOfThePerformingObject(t *testing.T) {
	binary := buildCLI(t)
	args := []string{"-instantiate", "Held::counter", "-action", "Held::Counter::move counter", "-check-property", "Held::Counter::stillZero"}
	searched := check(t, binary, heldModel, append([]string{"-engine", "check"}, args...)...)
	wantReport(t, searched, 1, "Held::Counter::stillZero is false after 2 moves")
	needsSolver(t)
	solved := check(t, binary, heldModel, append([]string{"-engine", "smt", "-check-timeout", solverTimeout}, args...)...)
	wantReport(t, solved, 2, "not covered", "assignment to twice")
}
