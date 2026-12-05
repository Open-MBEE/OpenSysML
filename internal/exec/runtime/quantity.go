package runtime

import (
	"fmt"
	"math"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Quantity is a scalar quantity value, the representation the semantic layer
// shares with the query engine: a magnitude in a measurement reference.
type Quantity = semantics.Quantity

// Unit is a measurement reference as a quantity carries it.
type Unit = semantics.Unit

// quantityResult is the runtime value of a quantity computation: a number when
// its unit cancelled, else the quantity.
func quantityResult(q semantics.Quantity, err error) (Value, error) {
	if err != nil {
		return Value{}, err
	}
	if q.Unit.None() {
		return Value{Kind: ValConst, Const: q.Num}, nil
	}
	return NewQuantityValue(&q), nil
}

// coherentResult is quantityResult over a quantity whose unit an operation
// composed, re-expressed in the coherent unit the library declares for its dimension.
func (ctx *Context) coherentResult(q semantics.Quantity, err error) (Value, error) {
	if err == nil && ctx != nil {
		q, err = ctx.model.semantics.CoherentQuantity(q, nil)
	}
	return ctx.systemResult(q, err)
}

// systemResult is quantityResult over a computed quantity, re-expressed in the
// unit system the run selected; with none selected the quantity is kept as given.
func (ctx *Context) systemResult(q semantics.Quantity, err error) (Value, error) {
	if err == nil && ctx != nil && ctx.unitSystem != semantics.UnitSystemNone {
		q, err = ctx.model.semantics.QuantityInSystem(q, ctx.unitSystem, nil)
	}
	return quantityResult(q, err)
}

// composedQuantity is a result in the canonical form of its composed unit (`m**2`, `m`).
func (ctx *Context) composedQuantity(num semantics.Value, product semantics.UnitProduct, term semantics.UnitTerm) (Value, error) {
	return ctx.coherentResult(semantics.ComposedQuantity(num, product, term))
}

// evalIndexExpr evaluates `magnitude [unit]`, the quantity expression: a
// number and the measurement reference it is expressed in. The sequence index
// `seq#(i)` shares the node but not the meaning; the bracket the notation was
// written with is what tells the two apart, and the index is evaluated as the
// sequence operation it is (collections.go).
func (ec *EvalContext) evalIndexExpr(x lowered) (Value, error) {
	// The unit a bracket names is read off its tree: the semantic layer's question.
	n, _ := x.tree().(*ast.IndexExpr)
	if !x.expr().Bracket {
		return ec.evalSequenceIndex(n)
	}
	// A frame or scale in unit position is the VectorCalculations::'[' case.
	if frame, ok, err := ec.frameIndex(n.Index); err != nil {
		return Value{}, err
	} else if ok {
		return ec.framedQuantity(n, frame)
	}
	term, err := ec.ctx.model.semantics.UnitTermOfExpr(ec.scope, n.Index)
	if err != nil {
		return Value{}, ec.notAQuantityError(n, err)
	}

	magnitude, err := ec.valueOperandExpr(x.arg(0))
	if err != nil {
		return Value{}, err
	}
	if magnitude.Kind == ValUndetermined {
		if !ec.ctx.openMagnitudeMayBe(magnitude) {
			return Value{}, fmt.Errorf("%w: magnitude of a quantity is %s, want a number or a vector", errNotAQuantity, ec.ctx.describeOpenOperand(magnitude))
		}
		// A quantity of a magnitude the model leaves open is as open as the magnitude.
		return undeterminedOf(countOf(magnitude), magnitude), nil
	}
	if magnitude.Kind != ValVector && (magnitude.Kind != ValConst || !magnitude.Const.IsNumeric()) {
		return Value{}, fmt.Errorf("%w: magnitude of a quantity is %s, want a number or a vector", errNotAQuantity, magnitude.Kind)
	}

	product, err := ec.ctx.model.semantics.UnitProductOfExpr(ec.scope, n.Index)
	if err != nil {
		return Value{}, fmt.Errorf("%w: %w", errNotAQuantity, err)
	}
	unit := Unit{Text: semantics.UnitExprText(n.Index), Product: product, Term: term}
	if magnitude.Kind == ValVector {
		// A vector in a unit is the vector quantity with that unit on every axis.
		num := magnitude.Vector().Elements
		units := make([]Unit, len(num))
		for i := range units {
			units[i] = unit
		}
		return ec.ctx.vectorQuantityValue(num, units)
	}
	return NewQuantityValue(&Quantity{Num: magnitude.Const, Unit: unit}), nil
}

// notAQuantityError reports a bracket whose index is no unit; over an operand
// declared a collection it adds that `#(…)` indexes. The operand is not evaluated.
func (ec *EvalContext) notAQuantityError(n *ast.IndexExpr, cause error) error {
	err := fmt.Errorf("%w: %w", errNotAQuantity, cause)
	if what, ok := ec.declaredCollection(n.Operand); ok {
		return fmt.Errorf("%w; `[…]` is the quantity notation `num [unit]`, index %s with `#(…)`", err, what)
	}
	return err
}

// declaredCollection names the collection an operand's declaration makes it:
// an Array, a vector, or a feature of more than one value.
func (ec *EvalContext) declaredCollection(operand ast.Node) (string, bool) {
	var qn *ast.QualifiedName
	switch node := operand.(type) {
	case *ast.QualifiedName:
		qn = node
	case *ast.FeatureReference:
		qn = node.Name
	}
	if qn == nil || ec.ctx.model.resolver == nil {
		return "", false
	}
	sym, ok := ec.ctx.resolveQualified(ec.scope, qn)
	if !ok || sym == nil || !semantics.IsShapeFeature(sym) {
		return "", false
	}
	if typ := ec.ctx.extractType(sym); typ != nil {
		for _, lib := range []struct{ fqn, what string }{{vectorTypeFQN, "a vector"}, {arrayTypeFQN, "an array"}} {
			if libSym := ec.ctx.librarySymbol(lib.fqn); libSym != nil && ec.ctx.modelConforms(typ, libSym) {
				return lib.what, true
			}
		}
	}
	if !ec.ctx.occursOnce(sym) {
		return "a sequence", true
	}
	return "", false
}

// asQuantity views a value as a quantity: a quantity as itself, and a bare
// number as a magnitude of dimension one, since a number is commensurable with
// a count or a ratio of like quantities but with nothing else.
func asQuantity(val Value) (*Quantity, bool) {
	switch val.Kind {
	case ValQuantity:
		return val.Quantity(), true
	case ValConst:
		if val.Const.IsNumeric() {
			return &Quantity{Num: val.Const, Unit: semantics.UnitOne()}, true
		}
	}
	return nil, false
}

// inUnit is a magnitude in the unit of a quantity asQuantity read; the unit a bare
// number was read with is no unit at all, so the result is a bare number again.
func inUnit(num semantics.Value, unit Unit) (Value, error) {
	return quantityResult(semantics.InUnit(num, unit))
}

// quantityOperands views both operands of an operation as quantities, reporting
// false when neither is one — then the operation is ordinary arithmetic.
func quantityOperands(left, right Value) (*Quantity, *Quantity, bool) {
	if left.Kind != ValQuantity && right.Kind != ValQuantity {
		return nil, nil, false
	}
	lq, lok := asQuantity(left)
	rq, rok := asQuantity(right)
	if !lok || !rok {
		return nil, nil, false
	}
	return lq, rq, true
}

// scaleQuantities is a product or quotient in the composed unit (`10 [m] / 2 [s]` is `5 ['m/s']`):
// a point is refused, a cyclic value is its magnitude, and its multiple by a number stays on its scale.
func (ctx *Context) scaleQuantities(op ast.OperatorKind, left, right *Quantity) (Value, error) {
	operands, cyclic, err := ctx.ratioOperands(operatorText(op), scaleNotAFactor, left, right)
	if err != nil {
		return Value{}, err
	}
	val, err := ctx.coherentResult(semantics.ScaleQuantities(op, *operands[0], *operands[1], ctx.maxIntegerBits))
	switch {
	case err != nil:
		return Value{}, err
	case cyclic[0] != nil && right.Unit.None():
		return ctx.onCyclicScale(val, cyclic[0])
	case cyclic[1] != nil && left.Unit.None() && op == ast.OpMul:
		return ctx.onCyclicScale(val, cyclic[1])
	}
	return val, nil
}

// scaleNotAFactor is why a point enters no product, quotient, power or root.
const scaleNotAFactor = "a point has no multiple and its scale is no unit to compose; convert it to a unit with ConvertQuantity first"

// powQuantity raises a quantity to a constant exponent, its unit included.
func (ctx *Context) powQuantity(base *Quantity, exponent semantics.Value) (Value, error) {
	if !exponent.IsNumeric() {
		return Value{}, fmt.Errorf("%w: exponent of a quantity is not a number", ErrTypeMismatch)
	}
	operands, _, err := ctx.ratioOperands(operatorText(ast.OpPow), scaleNotAFactor, base)
	if err != nil {
		return Value{}, err
	}
	return ctx.coherentResult(semantics.PowQuantity(*operands[0], exponent, ctx.maxIntegerBits))
}

// sqrtQuantity is the square root of a quantity, `9 [m**2]` giving `3.0 [m]`;
// a unit with a base unit at an odd power has no root, so `sqrt(9 [m])` is rejected.
// A root the named units cannot spell at whole powers (`km*m`) is taken over the
// base units instead, unless a dimension-one unit (`rad`, `°`) would be lost there.
func (ctx *Context) sqrtQuantity(q *Quantity) (Value, error) {
	operands, _, err := ctx.ratioOperands("sqrt", scaleNotAFactor, q)
	if err != nil {
		return Value{}, err
	}
	q = operands[0]
	for _, f := range q.Unit.Term.Factors {
		if math.Mod(f.Exponent, 2) != 0 {
			return Value{}, fmt.Errorf("%w: %s (%s) raises %s to the odd power %g",
				errUnitRoot, q.Unit, q.Unit.Term, f.Unit.Name, f.Exponent)
		}
	}
	magnitude, term := toReal(q.Num), q.Unit.Term
	if magnitude < 0 {
		return Value{}, fmt.Errorf("%w: sqrt of a negative quantity %s", semantics.ErrArithmeticDomain, q)
	}
	root, ok := q.Unit.Product.Root(2)
	if !ok {
		for _, f := range q.Unit.Product.Powers {
			if f.DimensionOne && math.Mod(f.Exponent, 2) != 0 {
				return Value{}, fmt.Errorf("%w: %s raises the dimension-one unit %s to the odd power %g",
					errUnitRoot, q.Unit, f.Name, f.Exponent)
			}
		}
		magnitude = q.BaseMagnitude()
		term = semantics.UnitTerm{Scale: semantics.UnitScale(1), Factors: term.Factors}
		root, _ = term.BaseProduct().Root(2)
	}
	num, err := semantics.RealResult(math.Sqrt(magnitude))
	if err != nil {
		return Value{}, err
	}
	return ctx.composedQuantity(num, root, term.Pow(0.5))
}
