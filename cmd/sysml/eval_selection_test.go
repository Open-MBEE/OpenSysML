package main

import "testing"

// selectionModel has features with one value each: a part and a requirement with a calc to
// call, and a variation with variants to name.
const selectionModel = `package test {
    private import ScalarValues::*;
    calc def F { return : Integer = 7; }
    part w { calc f : F; }
    requirement def R { attribute maximumCost : Integer = 100; calc check : F; }
    requirement req : R;
    part def Engine { attribute power : Integer; }
    variation part engine : Engine {
        variant part electric { attribute :>> power = 120; }
        variant part gas { attribute :>> power = 90; }
    }
}`

// TestEvalChainFromASelectionKeepsTheSelection checks that a chain from a value `#` selects
// reads that value: one past the last is out of range whatever is called or read on it, and
// a variant is not named through one value of its variation.
func TestEvalChainFromASelectionKeepsTheSelection(t *testing.T) {
	binary := buildCLI(t)

	for expr, failure := range map[string]string{
		"test::w#(2).f()":                 "index out of range: sequence index 2 is outside 1..1",
		"test::req#(2).check()":           "index out of range: sequence index 2 is outside 1..1",
		"test::req#(2).maximumCost":       "index out of range: sequence index 2 is outside 1..1",
		"test::engine#(2).electric.power": "variation has no variant selected: test::engine",
	} {
		got := check(t, binary, selectionModel, "-e", expr)
		wantReport(t, got, 2, "evaluation failed", failure)
	}
	got := check(t, binary, selectionModel, "-e", "test::w#(1).f()")
	wantReport(t, got, 0, "7")
}
