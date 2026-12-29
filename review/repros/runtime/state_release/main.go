//go:build review_repro

// Demonstrates that StateExecutor.Release does not mark the executor released,
// so later RunToCompletion/ProcessNextEvent/SendSignal calls are accepted
// instead of returning ErrExecutorReleased as ActionExecutor does.
package main

import (
	"errors"
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

const model = `package test {
	state def M { entry; then init; state init; state waiting; transition first init accept after 10 then waiting; }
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
	exec.Release()
	err = exec.RunToCompletion()
	fmt.Printf("RunToCompletion after Release: err=%v isErrExecutorReleased=%v\n", err, errors.Is(err, runtime.ErrExecutorReleased))
	exec.SendSignal("x", nil)
	fmt.Printf("events queued after SendSignal on released executor: %d\n", exec.EventQueue().Len())
}
