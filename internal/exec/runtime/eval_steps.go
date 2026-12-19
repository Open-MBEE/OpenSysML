package runtime

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// StepsEvaluating is the steps a run of its own spends evaluating node in
// scope, which a compiled program charges where it reads what node names.
func (ctx *Context) StepsEvaluating(node ast.Node, scope *symbols.Scope) (int64, error) {
	defer ctx.beginRun()()
	_, err := newEvalContext(ctx, scope).Eval(node)
	return ctx.run.steps, err
}
