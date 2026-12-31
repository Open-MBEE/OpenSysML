//go:build review_repro

// Demonstrates that two states with the same written path in parallel regions
// share one StateData key, whose value is then whichever stateAttr map entry
// the map iteration visits last (non-deterministic across calls).
package main

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

const model = `package test {
	private import ScalarValues::*;
	state def M parallel {
		state r { entry; then s; state s { attribute v : Integer = 1; } }
		state r { entry; then s; state s { attribute v : Integer = 2; } }
	}
}`

func main() {
	src := source.New("<test>", []byte(model))
	file := parser.New(src).ParseFile()
	idx := symbols.NewIndex()
	idx.AddDocument("<test>", file)
	resolver := resolve.New(idx)
	sem := semantics.NewModel(resolver)
	ctx := runtime.NewContext(runtime.NewModel(sem, resolver), 10000)
	syms := idx.LookupQualified("test::M")
	if len(syms) != 1 {
		panic(fmt.Sprintf("found %d M symbols", len(syms)))
	}
	exec, err := ctx.CreateStateExecutor(syms[0])
	if err != nil {
		panic(err)
	}
	seen := map[string]int{}
	for i := 0; i < 100; i++ {
		v := exec.StateData()["r.s.v"]
		seen[runtime.FormatValue(v)]++
	}
	fmt.Printf("value of StateData()[r.s.v] over 100 calls: %v\n", seen)
}
