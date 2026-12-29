//go:build review_repro

// Reproducer: exported lowering entry points panic on nil inputs instead of
// returning an error (ToStateSpaceDynamics, ToCalc's helpers CalcKind/PredicateKind).
package main

import (
	"fmt"
	"os"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
)

func check(name string, f func()) (panicked bool) {
	defer func() {
		if r := recover(); r != nil {
			panicked = true
			fmt.Printf("%s panics: %v\n", name, r)
		}
	}()
	f()
	return false
}

func main() {
	failed := false
	if check("lower.ToStateSpaceDynamics(nil)", func() { _, _ = lower.ToStateSpaceDynamics(nil, nil, nil, nil) }) {
		failed = true
	}
	if check("lower.CalcKind(nil)", func() { _ = lower.CalcKind(nil) }) {
		failed = true
	}
	if check("lower.PredicateKind(nil)", func() { _ = lower.PredicateKind(nil) }) {
		failed = true
	}
	if failed {
		fmt.Println("FAIL: exported lowering APIs panic on nil inputs")
		os.Exit(1)
	}
	fmt.Println("PASS: nil inputs handled")
}
