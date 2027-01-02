package runtime

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// assignThroughChain writes value to the feature a chained target names, on the
// object its chain reaches: `assign a.b := v` writes feature `b` of the object
// `a` reaches, resolved in the scope the statement was written in. This is
// Actions::AssignmentAction, which "updates the accessedFeature of its target
// Occurrence with the given replacementValues".
func assignThroughChain(ec *EvalContext, host string, s lower.Assign, value Value) error {
	if err := writeThroughChain(ec, s.Chain, s.Target, value); err != nil {
		return fmt.Errorf("%s: assignment to %s: %w", host, s.Chain.Text, err)
	}
	return nil
}

// writeThroughChain writes value to feature of the object chain reaches, as an
// assignment or a binding at a node's pin does.
func writeThroughChain(ec *EvalContext, chain *lower.AssignTarget, feature string, value Value) error {
	target, err := ec.chainCarrier(chain)
	if err != nil {
		return err
	}
	return writeOnReached(ec, target, chain, feature, value)
}

// writeOnReached writes value to feature of target, the object chain reached.
func writeOnReached(ec *EvalContext, target *Instance, chain *lower.AssignTarget, feature string, value Value) error {
	// The target names the feature it resolves to, which the object may hold
	// under the name of a feature redefining it (KerML 1.0 §7.3.4.5).
	if slot, ok := ec.ctx.featureSlot(target, ec.chainTargetMember(chain, feature)); ok {
		feature = slot
	}
	if ec.ctx.isClockTime(target, feature) {
		return fmt.Errorf("%w: object #%d (%s)", errClockNotAssignable, target.ID, SymbolText(target.Type))
	}
	if _, ok := target.FeatureValues[feature]; !ok {
		return fmt.Errorf("%w: object #%d (%s) has no feature %s",
			ErrNoSuchFeature, target.ID, SymbolText(target.Type), feature)
	}
	// Written through the object itself, so the value is multiplicity-checked and
	// seen by every feature reaching that object, as a direct write is.
	if err := target.SetFeatureValue(ec.ctx, feature, value); err != nil {
		return err
	}
	ec.ctx.noteObjectWrite(target, feature, value)
	return nil
}

// chainCarrier walks a chained target's steps to the object whose feature the
// assignment writes, reading each step as a chain read does so a write and a
// read of one path reach one object. A step holding no object, or holding more
// than one, names no object to write on and is reported.
func (ec *EvalContext) chainCarrier(target *lower.AssignTarget) (*Instance, error) {
	// A chain through a step of the action performed starts at what the step's performance holds.
	base := treeOf(ec.exprs, target.BaseID)
	if name := simpleEndName(base); name != "" {
		if perf, declared, err := ec.lookupSubaction(name); declared {
			if err != nil {
				return nil, err
			}
			steps := target.Steps
			for len(steps) > 0 {
				inner, nested, err := perf.subaction(steps[0], nil, false)
				if !nested {
					break
				}
				if err != nil {
					return nil, err
				}
				perf, steps = inner, steps[1:]
			}
			if len(steps) > 0 {
				value, err := ec.evalSubactionPath(perf, []ast.NameSegment{{Text: steps[0]}})
				if err != nil {
					return nil, err
				}
				return ec.chainSteps(value, steps[0], steps[1:])
			}
		}
	}
	value, err := ec.chainRoot(base, target.BaseID)
	if err != nil {
		return nil, err
	}
	return ec.chainSteps(value, lower.FeaturePath(base), target.Steps)
}

// chainSteps walks steps from value, which reached names, to the one object the last reaches.
func (ec *EvalContext) chainSteps(value Value, reached string, steps []string) (*Instance, error) {
	for _, step := range steps {
		if _, err := ec.chainObject(value, reached); err != nil {
			return nil, err
		}
		var err error
		if value, err = ec.chainMemberValue(value, []ast.NameSegment{{Text: step}}, reached); err != nil {
			return nil, err
		}
		reached = step
	}
	return ec.chainObject(value, reached)
}

// chainRoot evaluates the node a chained target starts from, as the object it
// names: a part names an occurrence rather than a value, and a calc usage names
// an evaluation, which holds no object a write could reach.
func (ec *EvalContext) chainRoot(base ast.Node, id program.ExprID) (Value, error) {
	if sym, ok, err := ec.calcUsageOperand(base); err != nil {
		return Value{}, err
	} else if ok {
		return Value{}, fmt.Errorf("%w: calc usage %s computes output features and holds no object",
			ErrTypeMismatch, SymbolText(sym))
	}
	if sym, ok, err := ec.occurrenceOperand(base); err != nil {
		return Value{}, err
	} else if ok {
		// A connection the behavior performed declares is the performance's connector.
		if val, ok, err := ec.performedConnector(sym); ok {
			return val, err
		}
		// A usage of the behavior performed is the part its performance holds.
		if val, ok, err := ec.performanceFeatureOf(sym); ok {
			return val, err
		}
		// A collection reads as its objects; the step after it writes on one of them.
		if ec.ctx.namesObjects(sym) {
			return ec.ctx.denotedValue(sym)
		}
		inst, err := ec.ctx.occurrenceOf(sym)
		if err != nil {
			return Value{}, fmt.Errorf("usage %s: %w", SymbolText(sym), err)
		}
		return Value{Kind: ValInstance, Instance: inst.ID}, nil
	}
	return ec.evalPayload(id)
}

// chainObject is the one object a step of a chained target reaches, which the
// step after it walks from and the last step writes on. A collection of one
// element is that element, as KerML reads a single value as a sequence of one.
// named names the step for the diagnostic.
func (ec *EvalContext) chainObject(value Value, named string) (*Instance, error) {
	if literal := value.EnumerationLiteral(); literal != nil {
		return ec.ctx.enumLiteralObject(literal)
	}
	switch value.Kind {
	case ValNull, ValInvalid:
		return nil, fmt.Errorf("%w: %s", errUninitializedFeatureValue, named)
	case ValSequence, ValSet:
		var elements []Value
		if value.Kind == ValSequence {
			elements = value.Sequence().Elements()
		} else {
			elements = value.Set().Elements()
		}
		switch len(elements) {
		case 0:
			return nil, fmt.Errorf("%w: %s", errUninitializedFeatureValue, named)
		case 1:
			return ec.chainObject(elements[0], named)
		}
		return nil, fmt.Errorf("%w: %s holds %s, and a write reaches one object",
			ErrTypeMismatch, named, DescribeValue(value))
	}
	id, isObject := value.Object()
	if !isObject {
		return nil, fmt.Errorf("%w: %s is %s, not an object to write a feature of",
			ErrTypeMismatch, named, DescribeValue(value))
	}
	inst, ok := ec.ctx.instances[id]
	if !ok {
		return nil, fmt.Errorf("%w: object #%d of %s no longer exists", ErrUnresolvedReference, id, named)
	}
	return inst, nil
}
