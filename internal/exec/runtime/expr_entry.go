package runtime

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ExprEntry is the expression behind id in the model's table, nil for none: what a
// condition's, an objective's or a declared value's id names.
func (ctx *Context) ExprEntry(id program.ExprID) *lower.ExprEntry {
	if id == 0 {
		return nil
	}
	return ctx.model.exprs.Entry(id)
}

// VariantValueEntry is the value a variant states, in the model's table; nil for none.
func (ctx *Context) VariantValueEntry(variant *symbols.Symbol) *lower.ExprEntry {
	if variant == nil {
		return nil
	}
	return ctx.ExprEntry(ctx.model.exprs.Intern(semantics.VariantValue(variant), variant.OwnerScope))
}

// written is the syntax behind entry, nil for none.
func written(entry *lower.ExprEntry) ast.Node {
	if entry == nil {
		return nil
	}
	return entry.Tree
}

// treeOf is the syntax of the expression behind id in table, nil for no expression.
func treeOf(table *lower.ExprTable, id program.ExprID) ast.Node {
	if id == 0 {
		return nil
	}
	return written(table.Entry(id))
}

// exprOf is the record of the expression behind id in table as it was lowered there,
// false for no expression: what a reader of an expression's shape takes in place of its tree.
func exprOf(table *lower.ExprTable, id program.ExprID) (lowered, bool) {
	if id == 0 {
		return lowered{}, false
	}
	entry := table.Entry(id)
	return lowered{entry: entry}, entry != nil
}

// loweredID is the expression behind id in table, lowered for evaluation in this
// context's scope; an id the table does not hold is an error.
func (ec *EvalContext) loweredID(table *lower.ExprTable, id program.ExprID) (lowered, error) {
	return ec.ctx.tableExpr(table, id, ec.scope)
}

// EvalID evaluates the expression behind id in table in this context's scope, as Eval
// does the expression's syntax.
func (ec *EvalContext) EvalID(table *lower.ExprTable, id program.ExprID) (Value, error) {
	x, err := ec.loweredID(table, id)
	if err != nil {
		return Value{}, err
	}
	return ec.evalExpr(x)
}

// EvalID evaluates the expression behind id in table, its names read in scope, as one run.
func (ctx *Context) EvalID(table *lower.ExprTable, id program.ExprID, scope *symbols.Scope) (Value, error) {
	defer ctx.beginRun()()

	return newEvalContext(ctx, scope).EvalID(table, id)
}

// EvalIDOn is EvalID against a concrete instance, whose feature values the names read.
func (ctx *Context) EvalIDOn(table *lower.ExprTable, id program.ExprID, scope *symbols.Scope, self *Instance) (Value, error) {
	defer ctx.beginRun()()

	return NewEvalContextIn(ctx, scope, self).EvalID(table, id)
}

// EvalArgumentIDs evaluates the arguments behind ids in table in one run, so a seeded draw
// continues the one before it; the i-th value is the i-th argument's, or an ArgumentError.
func (ctx *Context) EvalArgumentIDs(table *lower.ExprTable, ids []program.ExprID, scope *symbols.Scope) ([]Value, error) {
	defer ctx.beginRun()()

	values := make([]Value, len(ids))
	for i, id := range ids {
		value, err := newEvalContext(ctx, scope).EvalID(table, id)
		if err != nil {
			return nil, &ArgumentError{Index: i, Err: err}
		}
		values[i] = value
	}
	return values, nil
}

// StepsEvaluatingID is the steps a run of its own spends evaluating the expression behind
// id in table in scope, which a compiled program charges where it reads what that names.
func (ctx *Context) StepsEvaluatingID(table *lower.ExprTable, id program.ExprID, scope *symbols.Scope) (int64, error) {
	defer ctx.beginRun()()
	_, err := newEvalContext(ctx, scope).EvalID(table, id)
	return ctx.run.steps, err
}

// EvalEntry is Eval of a lowered expression.
func (ec *EvalContext) EvalEntry(entry *lower.ExprEntry) (Value, error) {
	return ec.Eval(written(entry))
}

// EvalEntryOn is EvalWithScopeOn of a lowered expression.
func (ctx *Context) EvalEntryOn(entry *lower.ExprEntry, scope *symbols.Scope, self *Instance) (Value, error) {
	return ctx.EvalWithScopeOn(written(entry), scope, self)
}

// ReadEntryInSatisfaction is ReadInSatisfaction of a lowered reference; byData says the
// `by` operand denotes data values, which the subject is then bound to in place of subject.
func (ctx *Context) ReadEntryInSatisfaction(a *SatisfyAssertion, subject *Instance, byData bool, scope *symbols.Scope, ref *lower.ExprEntry) (Value, error) {
	return ctx.readInSatisfaction(a, subject, satisfier{data: byData}, scope, written(ref))
}

// EntryText is ExprText of a lowered expression.
func (ctx *Context) EntryText(entry *lower.ExprEntry, scope *symbols.Scope) string {
	return ctx.ExprText(written(entry), scope)
}

// Written is where the steps begin, empty for none.
func (s *BodySteps) Written() source.Span {
	if s == nil || s.Node == nil {
		return source.Span{}
	}
	return s.Node.Span()
}

// Written is where the condition's own expression was written, false for a condition stating none.
func (c Condition) Written() (source.Span, bool) {
	if c.Expr == nil {
		return source.Span{}, false
	}
	return c.Expr.Span(), true
}

// Written is where the objective's value was written, false for an objective stating none.
func (o Objective) Written() (source.Span, bool) {
	if o.Value == nil {
		return source.Span{}, false
	}
	return o.Value.Span(), true
}

// TokenLabelOf names a token as a choice line does: its ID at the node behind node in graph.
func TokenLabelOf(id int64, graph *lower.ActionGraph, node program.NodeID) string {
	return tokenLabel(id, graph.TraceLabel(node))
}

// DecisionPlaceOf is where a choice line places the branch choice of the decision behind node in graph.
func DecisionPlaceOf(graph *lower.ActionGraph, node program.NodeID) string {
	return "decision " + graph.TraceLabel(node)
}
