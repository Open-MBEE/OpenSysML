package main

import (
	"testing"
)

// What the performing object holds beyond plain values: a binding connector between two
// attributes, a redefinition of one as derived or constant, a machine that reacts to a write.
const assertedObjectModel = `package Ob {
    private import ScalarValues::*;
    part def Bound {
        attribute a : Integer := 0;
        attribute b : Integer := 0;
        bind a = b;
        action same { assert constraint ok { a < 3 } first start; then action w { assign b := 0; } then done; }
        action far { assert constraint ok { a < 3 } first start; then action w { assign b := 9; } then done; }
        action back { assert constraint ok { b < 3 } first start; then action w { assign a := 9; } then done; }
        action read {
            attribute c : Integer := 0;
            first start; then action w { assign b := 2; } then action r { assign c := a; } then done;
        }
        action forked {
            assert constraint ok { a < 3 }
            first start; then fork f;
            then x; then y;
            action x { assign b := 9; } then j;
            action y { assign a := 9; } then j;
            join j; then done;
        }
    }
    part bound : Bound;
    part def Base {
        attribute n : Integer := 1;
        attribute d : Integer;
        attribute k : Integer;
        attribute lim : Integer;
        action keep { assert constraint ok { n < lim } first start; then action w { assign n := 2; } then done; }
        action derive { first start; then action w { assign d := 5; } then done; }
        action fix { first start; then action w { assign k := 5; } then done; }
    }
    part def Narrow :> Base {
        derived attribute :>> d = n * 2;
        constant attribute :>> k = 4;
        attribute :>> lim := 3;
    }
    part narrow : Narrow;
    part def Raised :> Base { attribute :>> lim := 2; }
    part raised : Raised;
    part def Kept {
        attribute n : Integer := 0;
        attribute t : Integer := 0;
        exhibit state m {
            entry; then a;
            state a { assert constraint small { n < 3 } }
            transition first a accept when t == 1 do action { assign n := 1; } then a;
        }
        action poke { first start; then action x { assign t := 1; } then done; }
    }
    part kept : Kept;
    part def Broken {
        attribute n : Integer := 0;
        attribute t : Integer := 0;
        exhibit state m {
            entry; then a;
            state a { assert constraint small { n < 3 } }
            transition first a accept when t == 1 do action { assign n := 9; } then a;
        }
        action poke { first start; then action x { assign t := 1; } then done; }
    }
    part broken : Broken;
    part def Recount {
        attribute n : Integer := 0;
        attribute k : Integer := 0;
        exhibit state m {
            assert constraint small { k < 5 }
            entry; then a;
            state a { entry action e { assign k := k + 1; } }
            transition t first a accept when n > 0 then a;
        }
        action go { first start; then action x { assign n := 1; } then done; }
    }
    part recount : Recount;
    part def Overcount {
        attribute n : Integer := 0;
        attribute k : Integer := 0;
        exhibit state m {
            assert constraint small { k < 2 }
            entry; then a;
            state a { entry action e { assign k := k + 1; } }
            transition t first a accept when n > 0 then a;
        }
        action go { first start; then action x { assign n := 1; } then done; }
    }
    part overcount : Overcount;
    part def Quiet {
        attribute n : Integer := 0;
        attribute t : Integer := 0;
        exhibit state m {
            entry; then a;
            state a { assert constraint small { n < 3 } }
            state b;
            transition first a accept when t == 5 then b;
        }
        action low { first start; then action x { assign n := 2; } then done; }
        action high { first start; then action x { assign n := 9; } then done; }
    }
    part quiet : Quiet;
    part def Raced {
        attribute a : Integer := 0;
        attribute b : Integer := 0;
        attribute k : Integer := 0;
        bind a = b;
        action race {
            assert constraint ok { k == 0 or a < 3 }
            first start; then fork f;
            then x; then y;
            action x { first start; then action x1 { assign b := 9; } then action x2 { assign b := 0; } then done; } then j;
            action y { first start; then action y1 { assign k := 1; } then action y2 { assign k := 0; } then done; } then j;
            join j; then done;
        }
    }
    part raced : Raced;
    action def Held {
        attribute a : Integer := 0;
        attribute b : Integer := 0;
        bind a = b;
        assert constraint ok { a < 3 }
        first start; then action w { assign b := 0; } then done;
    }
    action def Parted {
        attribute a : Integer := 0;
        attribute b : Integer := 0;
        bind a = b;
        assert constraint ok { a < 3 }
        first start; then action w { assign b := 9; } then done;
    }
    action def Unasserted {
        attribute a : Integer := 0;
        attribute b : Integer := 0;
        bind a = b;
        first start; then action w { assign b := 2; } then done;
    }
    action def Inner {
        first start;
        then action o {
            attribute a : Integer := 0;
            attribute b : Integer := 0;
            bind a = b;
            first start; then action w { assign a := 4; } then done;
        }
        then done;
    }
    action def Derived {
        attribute n : Integer := 0;
        attribute a : Integer = n * 2;
        attribute b : Integer := 0;
        bind a = b;
        first start; then action w1 { assign n := 3; } then action w2 { assign n := 0; } then done;
    }
    action def Unlinked {
        attribute a : Integer := 0;
        attribute b : Integer := 0;
        binding [0] bind a = b;
        first start; then action w { assign b := 9; } then done;
    }
    action def Qualified {
        attribute a : Integer := 0;
        attribute b : Integer := 0;
        bind a = Qualified::b;
        first start; then action w { assign b := 9; } then done;
    }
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
    action def General {
        attribute a : Integer := 0;
        attribute b : Integer := 0;
        bind a = General::b;
    }
    action def Hidden :> General {
        attribute b : Integer := 5;
        first start; then action w { assign b := 6; } then done;
    }
    action def HiddenParted :> General {
        attribute b : Integer := 5;
        first start; then action w { assign a := 6; } then done;
    }
    action def Plain {
        attribute b : Integer := 0;
    }
    action def Inherited :> Plain {
        attribute c : Integer := 0;
        bind c = Plain::b;
        first start; then action w { assign b := 9; } then done;
    }
    alias P for Plain;
    action def Aliased :> Plain {
        attribute c : Integer := 0;
        bind c = P::b;
        first start; then action w { assign b := 9; } then done;
    }
    action def Stepped :> Plain {
        attribute c : Integer := 0;
        bind c = Plain::b;
        first start; then action b { assign c := 9; } then done;
    }
    action def Product {
        attribute n : Integer := 0;
        attribute m : Integer := 1;
        attribute b : Integer = n * m;
    }
    action def HiddenDerived :> Product {
        attribute b : Integer := 0;
        bind b = Product::b;
        first start;
        then fork f;
        then x;
        then y;
        action x { assign m := 0; }
        action y { assign n := 1; }
    }
    action def Open {
        attribute a : Integer := 0;
        attribute b : Integer;
    }
    action def Redefined :> Open {
        attribute n : Integer := 0;
        attribute m : Integer := 1;
        attribute :>> b = n * m;
        bind a = Open::b;
        first start;
        then fork f;
        then x;
        then y;
        action x { assign m := 0; }
        action y { assign n := 1; }
    }
    action def RG { attribute n : Integer := 0; attribute m : Integer := 1; attribute a : Integer := 0; attribute b : Integer; bind a = b; }
    action def RDerSeq :> RG {
        attribute :>> b = n * m;
        first start;
        then action w { assign n := 3; }
        then done;
    }
}
`

// The search and the solver agree on a behavior of an object, or the solver refuses it:
// nothing the search refutes is proved.
func TestSolverProvesNothingTheSearchRefutesOfAnObject(t *testing.T) {
	binary := buildCLI(t)
	needsSolver(t)
	const proved, refuted, refused = "standing: holds (proved", "standing: violated", "standing: not covered"
	rows := []struct {
		part, action string
		searched     int
		solved       int
		standing     []string
	}{
		{"bound", "Bound::same", 0, 2, []string{refused, "a binding connector of the performing object ends at it"}},
		{"bound", "Bound::far", 1, 2, []string{refused, "a binding connector of the performing object ends at it"}},
		{"bound", "Bound::back", 1, 2, []string{refused, "a binding connector of the performing object ends at it"}},
		{"bound", "Bound::read", 1, 2, []string{refused, "a binding connector of the performing object ends at it"}},
		{"bound", "Bound::forked", 1, 2, []string{refused, "a binding connector of the performing object ends at it"}},
		{"narrow", "Base::keep", 0, 0, []string{proved}},
		{"raised", "Base::keep", 1, 1, []string{refuted}},
		{"narrow", "Base::derive", 1, 2, []string{refused, "the run refuses the write"}},
		{"narrow", "Base::fix", 1, 2, []string{refused, "the run refuses the write"}},
		{"kept", "Kept::poke", 0, 2, []string{refused, "the encoding does not carry the machine's transitions"}},
		{"broken", "Broken::poke", 1, 2, []string{refused, "the encoding does not carry the machine's transitions"}},
		{"recount", "Recount::go", 0, 2, []string{refused}},
		{"overcount", "Overcount::go", 1, 2, []string{refused}},
		{"quiet", "Quiet::low", 0, 0, []string{proved}},
		{"quiet", "Quiet::high", 1, 1, []string{refuted}},
		{"raced", "Raced::race", 1, 2, []string{refused}},
	}
	for _, row := range rows {
		start := []string{"-instantiate", "Ob::" + row.part, "-action", "Ob::" + row.action + " " + row.part}
		wantReport(t, check(t, binary, assertedObjectModel, append([]string{"-engine", "check"}, start...)...), row.searched)
		solved := check(t, binary, assertedObjectModel, append([]string{"-engine", "smt", "-check-timeout", solverTimeout}, start...)...)
		wantReport(t, solved, row.solved, row.standing...)
	}
}

// A binding between two features of an action holds them equal throughout a performance:
// the run and the search fail the move that parts them, and the solver refuses the action.
func TestBindingBetweenAnActionsOwnFeaturesIsHeld(t *testing.T) {
	binary := buildCLI(t)
	needsSolver(t)
	const refused = "a binding connector between two features of the action is not encoded"
	rows := []struct {
		action           string
		ran, searched    int
		conflict         string
		solved           int
		solvedSubstrings []string
	}{
		{"Held", 0, 0, "", 2, []string{"standing: not covered", refused}},
		{"Parted", 2, 1, "binding conflict: a = 0, b = 9", 2, []string{"standing: not covered", refused}},
		{"Unasserted", 2, 1, "binding conflict: a = 0, b = 2", 2, []string{"standing: not covered", refused}},
		{"Inner", 2, 1, "binding conflict: a = 4, b = 0", 2, []string{"standing: not covered", refused}},
		// A derived end is read afresh after each move, so a later move restoring it hides nothing.
		{"Derived", 2, 1, "binding conflict: a = 6, b = 0", 2, []string{"standing: not covered", refused}},
		// A binding of multiplicity [0] links no value and constrains neither end.
		{"Unlinked", 0, 0, "", 0, []string{"no deadlock or failure"}},
		// An end qualified by the action names its feature as the plain name does.
		{"Qualified", 2, 1, "binding conflict: a = 0, b = 9", 2, []string{"standing: not covered", refused}},
		// Two branches writing what a derived end reads are ordered against each other.
		{"Forked", 2, 1, "binding conflict: a = 1, b = 0", 2, []string{"standing: not covered", refused}},
		// An inherited binding reads the general's feature, not a same-named one hiding it.
		{"Hidden", 0, 0, "", 2, []string{"standing: not covered", refused}},
		{"HiddenParted", 2, 1, "binding conflict: a = 6, b = 0", 2, []string{"standing: not covered", refused}},
		// An end qualified by a general names the feature the action inherits.
		{"Inherited", 2, 1, "binding conflict: c = 0, b = 9", 2, []string{"standing: not covered", refused}},
		// So does one qualified by an alias of the general, and one a same-named step hides.
		{"Aliased", 2, 1, "binding conflict: c = 0, b = 9", 2, []string{"standing: not covered", refused}},
		{"Stepped", 2, 1, "binding conflict: c = 9, b = 0", 2, []string{"standing: not covered", refused}},
		// Branches writing what a hidden or a redefining derived end reads are ordered too.
		{"HiddenDerived", 2, 1, "binding conflict: b = 0, b = 1", 2, []string{"standing: not covered", refused}},
		{"Redefined", 2, 1, "binding conflict: a = 0, b = 1", 2, []string{"standing: not covered", refused}},
		// An inherited binding reads its redefining end afresh after a write to what that reads.
		{"RDerSeq", 2, 1, "binding conflict: a = 0, b = 3", 2, []string{"standing: not covered", refused}},
	}
	for _, row := range rows {
		start := []string{"-action", "Ob::" + row.action}
		var conflict []string
		if row.conflict != "" {
			conflict = []string{row.conflict}
		}
		wantReport(t, check(t, binary, assertedObjectModel, start...), row.ran, conflict...)
		wantReport(t, check(t, binary, assertedObjectModel, append([]string{"-engine", "check"}, start...)...), row.searched, conflict...)
		solved := check(t, binary, assertedObjectModel, append([]string{"-engine", "smt", "-check-timeout", solverTimeout}, start...)...)
		wantReport(t, solved, row.solved, row.solvedSubstrings...)
	}
}
