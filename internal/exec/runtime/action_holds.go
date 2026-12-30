package runtime

import (
	"errors"
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// Holds evaluates a requirement or constraint against the run's state as the
// executor now holds it: a feature the condition names resolves to the
// performance's value first, then to the performer's, then to the declaration.
// It reports whether the conditions hold as CheckRequirementOn and
// CheckConstraintOn decide, the condition that failed carried as a
// ViolationError, and a runtime failure of the evaluation as its own error.
func (e *ActionExecutor) Holds(sym *symbols.Symbol, scope *symbols.Scope) (bool, error) {
	if sym == nil {
		return false, fmt.Errorf("%w: no constraint or requirement named", ErrNotAConstraint)
	}
	defer e.ctx.beginExecutorRun(&e.driven)()
	return e.ctx.everyStatementOrder(func() (bool, error) {
		return e.holds(sym, scope)
	})
}

func (e *ActionExecutor) holds(sym *symbols.Symbol, scope *symbols.Scope) (bool, error) {
	return e.ctx.holdsIn(sym, scope, e.self, e.root.lexicalFrames())
}

// Holds evaluates a requirement or constraint against the machine's state as it now
// holds it: a name resolves to the machine's value first, then to the performer's.
func (e *StateExecutor) Holds(sym *symbols.Symbol, scope *symbols.Scope) (bool, error) {
	if sym == nil {
		return false, fmt.Errorf("%w: no constraint or requirement named", ErrNotAConstraint)
	}
	defer e.ctx.beginExecutorRun(&e.driven)()
	return e.ctx.everyStatementOrder(func() (bool, error) {
		return e.ctx.holdsIn(sym, scope, e.self, []frame{e.dataFrame()})
	})
}

// holdsIn evaluates sym's conditions about self with frames resolving names ahead of it.
func (ctx *Context) holdsIn(sym *symbols.Symbol, scope *symbols.Scope, self *Instance, frames []frame) (bool, error) {
	if satisfyAssertionUsage(sym) {
		return ctx.satisfactionHoldsIn(sym, self, frames)
	}
	kind, what := "constraint", "assertion"
	if err := RequireConstraint(sym); err != nil {
		if RequireRequirement(sym) != nil {
			return false, err
		}
		kind, what = "requirement", "require condition"
	}
	subject, err := ctx.checkSubject(kind, sym.Name, sym, self)
	if err != nil {
		return false, err
	}
	defer ctx.beginCheckObjects(false)()
	members := ctx.chainMembers(sym, scope)
	check := conditionCheck{
		sym:     sym,
		kind:    kind,
		what:    what,
		self:    subject.instance,
		frames:  frames,
		negated: NegatedDecl(sym),
	}
	if kind == "requirement" {
		bindings, err := ctx.memberBindings(sym, kind, sym.Name, members, subject.instance, nil, frame{})
		if err != nil {
			return false, err
		}
		check.bindings = mapFrame(bindings)
		check.frames = maskedFrames(frames, bindings)
		check.self = ctx.conditionSelf(sym, subject.instance)
	}
	holds, err := ctx.evaluateConditions(check, ctx.conditionsOf(sym, members))
	if err != nil {
		var violation *ViolationError
		if errors.As(err, &violation) {
			return false, err
		}
		if kind == "requirement" {
			err = unboundSubjectError(err, kind, sym.Name, ctx.unboundSubjectNames(sym, members, subject.instance))
		}
	}
	return holds, err
}

// satisfactionHoldsIn is holdsIn for a satisfaction a type of self asserts of its
// objects with no `by`: self is the subject it binds (SysML v2 §7.21.4).
func (ctx *Context) satisfactionHoldsIn(sym *symbols.Symbol, self *Instance, frames []frame) (bool, error) {
	a := ctx.satisfyAssertionOf(sym)
	if err := ctx.assertsRequirement(a); err != nil {
		return false, err
	}
	reached, err := ctx.checkSubject("satisfaction", a.Text(), ctx.carryingRequirement(a), self)
	if err != nil {
		return false, err
	}
	defer ctx.beginCheckObjects(false)()
	result, err := ctx.checkSatisfactionOn(a, sym, reached, satisfier{}, frames...)
	return result.Holds, err
}
