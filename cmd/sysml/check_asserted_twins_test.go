package main

import (
	"strings"
	"testing"
)

// Each true assertion beside the same assertion made false: a proof counts only where
// the false twin is refuted.
const assertedTwinsModel = `package Tw {
    private import ScalarValues::*;
    part def ETrue {
        attribute n : Integer := 0;
        exhibit state m { entry; then a; state a { assert constraint small { n < 3 } } }
        action go { first start; then action x { assign n := 2; } then done; }
    }
    part eTrue : ETrue;
    part def EFalse {
        attribute n : Integer := 0;
        exhibit state m { entry; then a; state a { assert constraint small { n < 3 } } }
        action go { first start; then action x { assign n := 9; } then done; }
    }
    part eFalse : EFalse;
    part def FTrue {
        attribute n : Integer := 0; attribute k : Integer := 0;
        exhibit state m { assert constraint small { n < 3 } entry; then a; state a; }
        action go { assert constraint small { k < 3 } first start; then action x { assign k := 1; } then done; }
    }
    part fTrue : FTrue;
    part def FFalseAction {
        attribute n : Integer := 0; attribute k : Integer := 0;
        exhibit state m { assert constraint small { n < 3 } entry; then a; state a; }
        action go { assert constraint small { k < 3 } first start; then action x { assign k := 9; } then done; }
    }
    part fFalseAction : FFalseAction;
    part def FFalseMachine {
        attribute n : Integer := 0; attribute k : Integer := 0;
        exhibit state m { assert constraint small { n < 3 } entry; then a; state a; }
        action go { assert constraint small { k < 3 } first start; then action x { assign n := 9; } then done; }
    }
    part fFalseMachine : FFalseMachine;
    part def GPlain {
        attribute m : Integer := 0;
        attribute twice : Integer = m * 2;
        action go { first start; then action a { assign twice := 6; } then done; }
    }
    part gPlain : GPlain;
    part def GTrue {
        attribute m : Integer := 0;
        attribute twice : Integer = m * 2;
        action go { assert constraint ok { twice < 10 } first start; then action a { assign twice := 6; } then done; }
    }
    part gTrue : GTrue;
    part def GFalse {
        attribute m : Integer := 0;
        attribute twice : Integer = m * 2;
        action go { assert constraint ok { twice < 3 } first start; then action a { assign twice := 6; } then done; }
    }
    part gFalse : GFalse;
    part def Obj {
        attribute a : Integer := 0; attribute b : Integer := 0;
        perform action bg { first start; then action p1 { assign a := 1; } then action p2 { assign a := 0; } then done; }
        action go { assert constraint apart { not (a == 1 and b == 1) }
            first start; then action q1 { assign b := 1; } then action q2 { assign b := 0; } then done; }
    }
    part obj : Obj;
    part def ObjFalse {
        attribute a : Integer := 0; attribute b : Integer := 0;
        perform action bg { first start; then action p1 { assign a := 1; } then action p2 { assign a := 0; } then done; }
        action go { assert constraint five { a == 5 }
            first start; then action q1 { assign b := 1; } then action q2 { assign b := 0; } then done; }
    }
    part objFalse : ObjFalse;
    part def Plain {
        attribute a : Integer := 0; attribute b : Integer := 0;
        action go { assert constraint five { a == 5 }
            first start; then action q1 { assign b := 1; } then action q2 { assign b := 0; } then done; }
    }
    part plain : Plain;
    part def Own {
        attribute a : Integer := 0; attribute b : Integer := 0;
        action go { assert constraint low { b < 1 }
            first start; then action q1 { assign b := 1; } then action q2 { assign b := 0; } then done; }
    }
    part own : Own;
    action def GuardOut {
        attribute n : Integer := 0;
        out x : Integer;
        assert constraint c { not (n == 0 or 10 / n > x) }
        first start;
        then action a { assign n := 1; assign x := 20; }
        then done;
    }
    action def GuardOutKept {
        attribute n : Integer := 0;
        out x : Integer;
        assert constraint c { n == 0 or 10 / n < x }
        first start;
        then action a { assign n := 1; assign x := 20; }
        then done;
    }
}
`

// The solver proves an asserted constraint of a behavior of an object only where it
// refutes the same constraint made false, as the search does.
func TestSolverProofOfAnAssertedConstraintHasARefutedTwin(t *testing.T) {
	binary := buildCLI(t)
	needsSolver(t)
	on := func(part string) []string {
		def := strings.ToUpper(part[:1]) + part[1:]
		return []string{"-instantiate", "Tw::" + part, "-action", "Tw::" + def + "::go " + part}
	}
	alone := func(action string) []string { return []string{"-action", "Tw::" + action} }
	const proved, refuted = "standing: holds (proved", "standing: violated"
	rows := []struct {
		start    []string
		searched int
		solved   int
		standing string
	}{
		{on("eTrue"), 0, 0, proved}, {on("eFalse"), 1, 1, refuted},
		{on("fTrue"), 0, 0, proved}, {on("fFalseAction"), 1, 1, refuted}, {on("fFalseMachine"), 1, 1, refuted},
		{on("gPlain"), 0, 0, "no deadlock or failure (no property named)"},
		{on("gTrue"), 0, 0, proved}, {on("gFalse"), 1, 1, refuted},
		{on("obj"), 0, 0, proved}, {on("objFalse"), 1, 1, refuted},
		{on("plain"), 1, 1, refuted}, {on("own"), 1, 1, refuted},
		{alone("GuardOutKept"), 0, 0, proved}, {alone("GuardOut"), 1, 1, refuted},
	}
	for _, row := range rows {
		wantReport(t, check(t, binary, assertedTwinsModel, append([]string{"-engine", "check"}, row.start...)...), row.searched)
		solved := check(t, binary, assertedTwinsModel, append([]string{"-engine", "smt", "-check-timeout", solverTimeout}, row.start...)...)
		wantReport(t, solved, row.solved, row.standing)
	}
}

// An action checked apart from any object reads no value of the object's features: the
// solver refuses the assertion, true or false, rather than prove it of no state.
func TestSolverRefusesAnAssertionOverAnObjectTheActionIsNotPerformedOn(t *testing.T) {
	binary := buildCLI(t)
	needsSolver(t)
	for _, action := range []string{"Obj::go", "ObjFalse::go"} {
		solved := check(t, binary, assertedTwinsModel, "-engine", "smt", "-action", "Tw::"+action, "-check-timeout", solverTimeout)
		wantReport(t, solved, 2, "standing: not covered", "a feature the action does not carry")
	}
}
