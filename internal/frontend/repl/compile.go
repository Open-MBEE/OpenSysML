package repl

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ReadSteps is the evaluation steps the interpreter spends evaluating node in
// scope, which a compiled program charges where it reads a model-level object.
type ReadSteps = func(node ast.Node, scope *symbols.Scope) (int64, error)

// CompileCalc compiles the named calc def and every calc it invokes with
// compile, the codegen compiler a caller links. The error names the construct
// that kept a calc from compiling.
func CompileCalc[P any](s *Session, name string, compile func(*semantics.Model, *resolve.Resolver, *symbols.Symbol, ReadSteps) (P, error)) (P, error) {
	defer s.enter()()
	sym, _, err := s.lookupSymbolOfKinds(name, symbols.SymbolCalcDef, symbols.SymbolCalcUsage)
	if err != nil {
		var zero P
		return zero, err
	}
	idx := s.browseIndex()
	if idx == nil {
		var zero P
		return zero, fmt.Errorf("no declarations loaded")
	}
	resolver := resolve.New(idx)
	model := semantics.NewModel(resolver)
	resolver.SetModel(model)
	rt, err := s.runtimeModel()
	if err != nil {
		var zero P
		return zero, err
	}
	// A context of its own, so that no object an earlier reading made is found made.
	return compile(model, resolver, sym, func(node ast.Node, scope *symbols.Scope) (int64, error) {
		return runtime.NewContext(rt, runtime.DefaultMaxSteps).StepsEvaluating(node, scope)
	})
}
