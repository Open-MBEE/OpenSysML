package codegen

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A quantity's unit is fixed by its expression, so the compiler does the unit
// algebra (the semantics package's) and the program computes magnitudes only.

// magnitude is a compiled magnitude and the unit it is in; a bare number is in
// semantics.UnitOne.
type magnitude struct {
	x    Expr
	unit semantics.Unit
}

// measured is the quantity the interpreter would hold for a magnitude of one
// in unit: what the unit algebra is asked about.
func measured(unit semantics.Unit) semantics.Quantity {
	return semantics.Quantity{Num: semantics.IntValue(1), Unit: unit}
}

// unitText is how the interpreter prints unit after a magnitude.
func unitText(unit semantics.Unit) string {
	if unit.None() {
		return ""
	}
	return " [" + unit.String() + "]"
}

// stripUnit is the magnitude of the scalar quantity x, read through the nodes
// that only carry it; ok is false where x computes it some other way.
func stripUnit(x Expr) (Expr, bool) {
	switch x := x.(type) {
	case AsQty:
		return x.X, true
	case Var:
		if x.T.IsQuantity() && x.T.Q.Exact != binary64 {
			return Mag{X: x}, true
		}
		x.T = x.T.Magnitude()
		return x, true
	case Steps:
		in, ok := stripUnit(x.X)
		x.X = in
		return x, ok
	case Let:
		in, ok := stripUnit(x.In)
		x.In = in
		return x, ok
	case Cond:
		then, okThen := stripUnit(x.Then)
		els, okElse := stripUnit(x.Else)
		x.Then, x.Else, x.T = then, els, x.T.Magnitude()
		return x, okThen && okElse
	}
	return Mag{X: x}, false
}

// magnitudeOf is the scalar operand x as a magnitude in its unit.
func (fc *funcCompiler) magnitudeOf(x Expr, what string) (magnitude, error) {
	t := x.Type()
	switch {
	case t.Scalar() && numeric(t):
		return magnitude{x: x, unit: semantics.UnitOne()}, nil
	case !t.IsQuantity():
		return magnitude{}, fc.unsupported(fmt.Sprintf("a %s as an operand of %s over a quantity", t, what))
	}
	m, _ := stripUnit(x)
	return magnitude{x: m, unit: t.Q.Unit}, nil
}

// quantityOf is the magnitude m as the quantity in unit: a bare number when
// the unit is none.
func (fc *funcCompiler) quantityOf(m magnitude) (Expr, error) {
	x, exact, err := fc.held(m.x, false)
	if err != nil {
		return nil, err
	}
	if m.unit.None() {
		return x, nil
	}
	return AsQty{X: x, T: fc.c.quantityType(x.Type(), m.unit, nil, exact)}, nil
}

// held is the magnitude x of a quantity and how the interpreter holds it. An
// exact Rational binary64 does not hold is refused, as is one proved at run time unless strict.
func (fc *funcCompiler) held(x Expr, strict bool) (Expr, exactness, error) {
	switch x := x.(type) {
	case Let:
		in, exact, err := fc.held(x.In, strict)
		x.In = in
		return x, exact, err
	case ToNum:
		in, exact, err := fc.held(x.X, strict)
		x.X = in
		return x, exact, err
	case Steps:
		in, exact, err := fc.held(x.X, strict)
		x.X = in
		return x, exact, err
	case NumSplit:
		whole, _, err := fc.held(x.Int, strict)
		var refused *UnsupportedError
		if !strict && errors.As(err, &refused) {
			whole, err = fc.refuse(refused.What, x.Int.Type()), nil
		}
		if err != nil {
			return nil, binary64, err
		}
		x.Int = whole
		real, exact, err := fc.held(x.Real, strict)
		x.Real = real
		return x, exact, err
	case Refusal:
		return x, binary64, nil
	case Cond:
		then, thenExact, err := fc.held(x.Then, strict)
		if err != nil {
			return nil, binary64, err
		}
		els, elseExact, err := fc.held(x.Else, strict)
		if err != nil {
			return nil, binary64, err
		}
		x.Then, x.Else = then, els
		_, thenFails := then.(Refusal)
		_, elseFails := els.(Refusal)
		switch {
		case thenFails:
			return x, elseExact, nil
		case elseFails || thenExact == elseExact:
			return x, thenExact, nil
		}
		return nil, binary64, fc.unsupported("an if whose branches are a quantity of Real magnitude and one of exact Rational magnitude")
	}
	exact, err := fc.heldValue(x)
	if heldExactly(exact) {
		// A whole sum or product is held only below 2^53.
		x = exactWiden(x)
	}
	return x, exact, err
}

// heldValue is held of a magnitude computed without a branch.
func (fc *funcCompiler) heldValue(x Expr) (exactness, error) {
	if x.Type() == TypeInt {
		return binary64, nil
	}
	if power, ok := x.(Binary); ok && power.Op == ast.OpPow {
		// A power by a fraction is a Real whatever it is of.
		if by, ok := constRat(power.R); ok && !by.IsInt() {
			return binary64, nil
		}
	}
	exact := fc.exactness(x)
	if exact == binary64 {
		return exact, nil
	}
	if r, ok := constRat(x); ok {
		f, _ := r.Float64()
		if shortest, ok := new(big.Rat).SetString(strconv.FormatFloat(f, 'g', -1, 64)); ok && shortest.Cmp(r) == 0 {
			return exact, nil
		}
		return binary64, fc.unsupported("a quantity whose magnitude is an exact Rational binary64 does not print as (compiled code holds Rationals as binary64)")
	}
	if _, read := x.(Mag); read || exact == exactWhole {
		return exact, nil
	}
	return binary64, fc.unsupported("a quantity whose magnitude is an exact Rational computed at run time (compiled code holds Rationals as binary64)")
}

// overKinds is f over operands whose numbers of run-time kind are split into
// Integers and Reals; t is TypeBool for a predicate f, else TypeNum.
func (fc *funcCompiler) overKinds(operands []Expr, t Type, f func([]Expr) (Expr, error)) (Expr, error) {
	split := false
	for _, x := range operands {
		split = split || x.Type() == TypeNum
	}
	if !split {
		return f(operands)
	}
	var failed error
	branch := func(as func(Expr) Expr) func([]Expr) Expr {
		return func(v []Expr) Expr {
			w := make([]Expr, len(v))
			for i, x := range v {
				if w[i] = x; x.Type() == TypeNum {
					w[i] = as(x)
				}
			}
			x, err := f(w)
			if err != nil {
				failed = err
				return BoolLit{}
			}
			if t == TypeNum && x.Type() != TypeNum {
				x = ToNum{X: x}
			}
			return x
		}
	}
	x := fc.split(operands, branch(asInt), branch(asReal), t)
	return x, failed
}

// unitRatio reports a conversion that leaves a binary64 as it is.
func unitRatio(from, to semantics.Scale) bool {
	return from.Num*to.Den == 1 && from.Den*to.Num == 1
}

// rescale is the magnitude m over the scale from, expressed over to as
// semantics.ConvertMagnitude does; always converts a binary64 between equal scales too.
func (fc *funcCompiler) rescale(m Expr, from, to semantics.Scale, always bool) (Expr, error) {
	return fc.overKinds([]Expr{m}, TypeNum, func(v []Expr) (Expr, error) {
		// A literal folds with the factor, the steps reading it spent kept.
		steps, m := leading(v[0])
		x, err := fc.rescaled(m, from, to, always)
		if err != nil || steps == 0 {
			return x, err
		}
		return charged(steps, x), nil
	})
}

// rescaled is rescale of a magnitude of one kind that spends no leading step.
func (fc *funcCompiler) rescaled(m Expr, from, to semantics.Scale, always bool) (Expr, error) {
	if fc.exactness(m) == binary64 {
		if unitRatio(from, to) || from == to && !always {
			return m, nil
		}
		return Rescale{X: asReal(m), From: from, To: to}, nil
	}
	if from == to {
		return m, nil
	}
	f, fromExact := from.Exact()
	t, toExact := to.Exact()
	if !fromExact || !toExact {
		return Rescale{X: asReal(m), From: from, To: to}, nil
	}
	ratio := new(big.Rat).Quo(f, t)
	if _, constant := constRat(m); m.Type() == TypeInt && !ratio.IsInt() && !constant {
		// An Integer read at run time over a fractional factor is one
		// exact quotient; a literal folds with the factor instead.
		scaled, err := fc.arithmetic(ast.OpMul, m, wholeLit(ratio.Num()))
		if err != nil {
			return nil, err
		}
		return fc.arithmetic(ast.OpDiv, scaled, wholeLit(ratio.Denom()))
	}
	factor, ok := exactLit(ratio)
	if !ok {
		return nil, fc.unsupported("a unit conversion by a factor beyond the Real range")
	}
	return fc.arithmetic(ast.OpMul, m, factor)
}

// wholeLit is the literal of the Integer n.
func wholeLit(n *big.Int) IntLit {
	if n.IsInt64() {
		return IntLit{Value: n.Int64()}
	}
	return IntLit{Big: n}
}

// scaledQuotient is the Integer dividend and divisor of a quotient over the
// scale from, multiplied so that it is over to where both scales are exact.
func (fc *funcCompiler) scaledQuotient(l, r Expr, from, to semantics.Scale) (Expr, Expr, error) {
	f, fromExact := from.Exact()
	t, toExact := to.Exact()
	if !fromExact || !toExact {
		return l, r, nil
	}
	ratio := new(big.Rat).Quo(f, t)
	var err error
	if ratio.Num().Cmp(big.NewInt(1)) != 0 {
		if l, err = fc.arithmetic(ast.OpMul, l, wholeLit(ratio.Num())); err != nil {
			return nil, nil, err
		}
	}
	if !ratio.IsInt() {
		r, err = fc.arithmetic(ast.OpMul, r, wholeLit(ratio.Denom()))
	}
	return l, r, err
}

// constant is the exact value of x where it is a literal or a temporary holding one.
func (fc *funcCompiler) constant(x Expr) (*big.Rat, bool) {
	if v, ok := x.(Var); ok {
		r, ok := fc.constTemps[v.Name]
		return r, ok
	}
	return constRat(x)
}

// foldedScale is the product or quotient op of l and r, one a constant and the
// other held exactly, with the conversion from the scale from to the scale to
// folded into the constant: the one exact operation binary64 rounds once, where
// converting its result would be a second.
func (fc *funcCompiler) foldedScale(op ast.OperatorKind, l, r Expr, from, to semantics.Scale) (ast.OperatorKind, Expr, Expr, bool) {
	f, fromExact := from.Exact()
	t, toExact := to.Exact()
	if from == to || !fromExact || !toExact {
		return op, l, r, false
	}
	ratio := new(big.Rat).Quo(f, t)
	a, constL := fc.constant(l)
	c, constR := fc.constant(r)
	held := func(v *big.Rat) (Expr, bool) {
		lit, ok := exactLit(v)
		return lit, ok && heldExactly(fc.exactness(lit))
	}
	folded := func(was Expr, v *big.Rat) (Expr, bool) {
		lit, ok := held(v)
		if steps, _ := leading(was); ok && steps > 0 {
			return charged(steps, lit), true
		}
		return lit, ok
	}
	switch {
	case constL == constR:
	case constL && fc.exactness(r) != binary64:
		if x, ok := folded(l, new(big.Rat).Mul(a, ratio)); ok {
			return op, x, r, true
		}
	case constR && fc.exactness(l) != binary64 && op == ast.OpMul:
		if x, ok := folded(r, new(big.Rat).Mul(c, ratio)); ok {
			return op, l, x, true
		}
	case constR && fc.exactness(l) != binary64 && c.Sign() != 0:
		if x, ok := folded(r, new(big.Rat).Quo(ratio, c)); ok {
			return ast.OpMul, l, x, true
		}
		if x, ok := folded(r, new(big.Rat).Quo(c, ratio)); ok {
			return op, l, x, true
		}
	}
	return op, l, r, false
}

// composed is the magnitude num of the unit the interpreter composed as q,
// whose scale was in: folded into the coherent unit q is spelt by.
func (fc *funcCompiler) composed(num Expr, in semantics.Scale, q semantics.Quantity) (magnitude, string, error) {
	q, err := fc.c.model.CoherentQuantity(q, nil)
	if err != nil {
		return magnitude{}, err.Error(), nil
	}
	out := q.Unit.Term.Scale
	if q.Unit.None() {
		out = semantics.UnitScale(1)
	}
	num, err = fc.rescale(num, in, out, false)
	return magnitude{x: num, unit: q.Unit}, "", err
}

// quantityArithmetic is an arithmetic operator over magnitudes one of which is
// in a unit; a non-empty string is the failure the interpreter reports of these units.
func (fc *funcCompiler) quantityArithmetic(op ast.OperatorKind, l, r magnitude) (magnitude, string, error) {
	const bits = semantics.DefaultMaxIntegerBits
	switch op {
	case ast.OpAdd, ast.OpSub:
		sum, err := semantics.AddQuantities(op, measured(l.unit), measured(r.unit), bits)
		if err != nil {
			return magnitude{}, err.Error(), nil
		}
		rx, err := fc.rescale(r.x, r.unit.Term.Scale, l.unit.Term.Scale, true)
		if err != nil {
			return magnitude{}, "", err
		}
		num, err := fc.arithmetic(op, l.x, rx)
		return magnitude{x: num, unit: sum.Unit}, "", err
	case ast.OpMul, ast.OpDiv:
		q, err := semantics.ScaleQuantities(op, measured(l.unit), measured(r.unit), bits)
		if err != nil {
			return magnitude{}, err.Error(), nil
		}
		in := l.unit.Term.Times(r.unit.Term)
		if op == ast.OpDiv {
			in = l.unit.Term.DividedBy(r.unit.Term)
		}
		lx, rx, scale := l.x, r.x, in.Scale
		coherent, err := fc.c.model.CoherentQuantity(q, nil)
		if err != nil {
			return magnitude{}, err.Error(), nil
		}
		out := semantics.UnitScale(1)
		if !coherent.Unit.None() {
			out = coherent.Unit.Term.Scale
		}
		if op == ast.OpDiv && lx.Type() == TypeInt && rx.Type() == TypeInt {
			// An Integer quotient takes the conversion into its two terms, so
			// that it stays the one exact quotient the interpreter computes.
			if lx, rx, err = fc.scaledQuotient(lx, rx, scale, out); err != nil {
				return magnitude{}, "", err
			}
			scale = out
		} else if by, fl, fr, ok := fc.foldedScale(op, lx, rx, scale, out); ok {
			op, lx, rx, scale = by, fl, fr, out
		}
		num, err := fc.arithmetic(op, lx, rx)
		if err != nil {
			return magnitude{}, "", err
		}
		return fc.composed(num, scale, q)
	case ast.OpPow:
		exponent, ok := constRat(r.x)
		if !ok || !r.unit.None() {
			return magnitude{}, "", fc.unsupported("`**` of a quantity by an exponent that is not a literal number")
		}
		by := semantics.RatValue(exponent)
		q, err := semantics.PowQuantity(measured(l.unit), by, bits)
		if err != nil {
			return magnitude{}, err.Error(), nil
		}
		num, err := fc.arithmetic(op, l.x, r.x)
		if err != nil {
			return magnitude{}, "", err
		}
		return fc.composed(num, l.unit.Term.Pow(by.AsReal()).Scale, q)
	}
	return magnitude{}, "", fc.unsupported(fmt.Sprintf("'%s' over a quantity", op))
}

// quantityComparison is an ordering or `==`/`!=` of two magnitudes, the right
// one read in the left one's unit (semantics.CompareMagnitudes).
func (fc *funcCompiler) quantityComparison(n *ast.OperatorExpr, l, r magnitude) (Expr, string, error) {
	// A bare zero is the null quantity of every dimension; any other bare
	// number is one only of dimension one.
	for _, side := range [][2]*magnitude{{&l, &r}, {&r, &l}} {
		bare, other := side[0], side[1]
		if !bare.unit.None() || bare.unit.Term.Commensurable(other.unit.Term) {
			continue
		}
		value, ok := constRat(bare.x)
		switch {
		case !ok:
			return nil, "", fc.unsupported(fmt.Sprintf("'%s' between a quantity in [%s] and a number that is not a literal: only zero compares with it", n.Operator, other.unit))
		case value.Sign() == 0:
			bare.unit = other.unit
		}
	}
	if _, err := semantics.CompareMagnitudes(measured(l.unit), measured(r.unit)); err != nil {
		return nil, err.Error(), nil
	}
	from, to := r.unit.Term.Scale, l.unit.Term.Scale
	_, fromExact := from.Exact()
	_, toExact := to.Exact()
	x, err := fc.overKinds([]Expr{l.x, r.x}, TypeBool, func(v []Expr) (Expr, error) {
		lx, rx := v[0], v[1]
		if lx.Type() == TypeInt && rx.Type() == TypeInt && fromExact && toExact {
			// Integers compare cross-multiplied, which no conversion rounds.
			var err error
			if rx, lx, err = fc.scaledQuotient(rx, lx, from, to); err != nil {
				return nil, err
			}
		} else if fc.exactness(lx) != binary64 && fc.exactness(rx) != binary64 && fromExact && toExact {
			var err error
			if rx, err = fc.rescale(rx, from, to, false); err != nil {
				return nil, err
			}
		} else if lx, rx = asReal(lx), asReal(rx); !unitRatio(from, to) {
			rx = Rescale{X: rx, From: from, To: to}
		}
		switch n.Operator {
		case ast.OpEq, ast.OpNeq:
			return fc.equality(n, lx, rx)
		}
		return fc.ordering(n.Operator, lx, rx)
	})
	return x, "", err
}

// quantityOperator is the binary operator n where an operand is a quantity or
// a tensor; ok is false where neither is.
func (fc *funcCompiler) quantityOperator(n *ast.OperatorExpr, l, r Expr) (Expr, bool, error) {
	lt, rt := l.Type(), r.Type()
	if lt.Elem().k != kindQty && rt.Elem().k != kindQty {
		return nil, false, nil
	}
	what := fmt.Sprintf("'%s'", n.Operator)
	if lt.Many() || rt.Many() || lt.MayUnset() || rt.MayUnset() {
		return nil, true, fc.unsupported(fmt.Sprintf("%s over %s and %s", what, lt, rt))
	}
	if lt.IsTensor() || rt.IsTensor() {
		x, err := fc.tensorOperator(n, l, r)
		return x, true, err
	}
	lm, err := fc.magnitudeOf(l, what)
	if err != nil {
		return nil, true, err
	}
	rm, err := fc.magnitudeOf(r, what)
	if err != nil {
		return nil, true, err
	}
	switch n.Operator {
	case ast.OpAdd, ast.OpSub, ast.OpMul, ast.OpDiv, ast.OpPow:
		m, failure, err := fc.quantityArithmetic(n.Operator, lm, rm)
		if err != nil {
			return nil, true, err
		}
		if failure != "" {
			return fc.unitFailure(failure, lm.x, rm.x), true, nil
		}
		q, err := fc.quantityOf(m)
		return q, true, err
	case ast.OpLt, ast.OpLe, ast.OpGt, ast.OpGe, ast.OpEq, ast.OpNeq:
		x, failure, err := fc.quantityComparison(n, lm, rm)
		if err != nil {
			return nil, true, err
		}
		if failure != "" {
			return fc.unitFailure(failure, lm.x, rm.x), true, nil
		}
		return x, true, nil
	}
	return nil, true, fc.unsupported(fmt.Sprintf("%s over a quantity", what))
}

// unitFailure evaluates operands, then fails as the interpreter does of their units.
func (fc *funcCompiler) unitFailure(failure string, operands ...Expr) Expr {
	fc.c.collections = true
	return Refusal{Operands: operands, Parts: []string{failure}, T: TypeBool}
}

// quantitySign is the unary `-` or `+` of the scalar quantity x.
func (fc *funcCompiler) quantitySign(op ast.OperatorKind, x Expr) (Expr, error) {
	if x.Type().IsTensor() {
		return fc.vectorSign(op, x)
	}
	m, err := fc.magnitudeOf(x, fmt.Sprintf("unary '%s'", op))
	if err != nil {
		return nil, err
	}
	if m.x, err = fc.signOf(op, m.x); err != nil {
		return nil, err
	}
	return fc.quantityOf(m)
}

// compileQuantity is `magnitude [unit]`, the quantity expression.
func (fc *funcCompiler) compileQuantity(n *ast.IndexExpr) (Expr, error) {
	model := fc.c.model
	if dim, ok := model.DimensionOfExpr(fc.scope, n); !ok || !dim.IsMagnitude() {
		return nil, fc.unsupported(fmt.Sprintf("the quantity expression `%s`: its bracket names no unit, or a measurement scale or coordinate frame, on which a value is a point", semantics.UnitExprText(n.Index)))
	}
	term, err := model.UnitTermOfExpr(fc.scope, n.Index)
	if err != nil {
		return nil, fc.unsupported(fmt.Sprintf("a quantity expression: %v", err))
	}
	product, err := model.UnitProductOfExpr(fc.scope, n.Index)
	if err != nil {
		return nil, fc.unsupported(fmt.Sprintf("a quantity expression: %v", err))
	}
	x, err := fc.compileExpr(n.Operand)
	if err != nil {
		return nil, err
	}
	if x = fc.need(x); !x.Type().Scalar() || !numeric(x.Type()) {
		return nil, fc.unsupported(fmt.Sprintf("a %s as the magnitude of a quantity", x.Type()))
	}
	return fc.quantityOf(magnitude{x: x, unit: semantics.Unit{Text: semantics.UnitExprText(n.Index), Product: product, Term: term}})
}

// quantityDeclared reports whether typ is a quantity value type: a feature it
// types holds quantities, whose compiled type is the one of the value bound.
func (fc *funcCompiler) quantityDeclared(typ *symbols.Symbol) bool {
	return fc.c.name(typ) == tensorType || slices.ContainsFunc(fc.c.model.AllSupertypes(typ), func(s *symbols.Symbol) bool {
		return fc.c.name(s) == tensorType
	})
}

// heldAs is the quantity v as a feature of the quantity value type declared
// holds it (the interpreter's holdForDeclared), in the type's coherent unit.
func (fc *funcCompiler) heldAs(v Expr, declared *symbols.Symbol, where string) (Expr, error) {
	held, err := fc.heldType(v.Type(), declared, where)
	if err != nil || held == v.Type() {
		return v, err
	}
	m, _ := stripUnit(v)
	return AsQty{X: m, T: held}, nil
}

// heldType is the type heldAs gives a value of type t.
func (fc *funcCompiler) heldType(t Type, declared *symbols.Symbol, where string) (Type, error) {
	model := fc.c.model
	refuse := func() error {
		return fc.unsupported(fmt.Sprintf("a %s bound at %s, which holds %s", t, where, fc.c.name(declared)))
	}
	switch {
	case t.Many() || t.MayUnset() || t.k != kindQty:
		return t, refuse()
	case t.IsTensor():
		// A tensor conforms to the type every quantity is of, a vector to its own too.
		if name := fc.c.name(declared); name != tensorType && (len(t.Q.Tensor.Dims) != 1 || name != vectorType) {
			return t, refuse()
		}
		return t, nil
	}
	q := t.Q
	if want, fixed := model.DimensionOfType(declared); fixed {
		got, ok := model.DimensionOfUnit(q.Unit.Term)
		if !ok || !want.Term.Commensurable(got.Term) {
			return t, refuse()
		}
	}
	kind := q.Kind
	if model.IsQuantityValueType(declared) {
		switch {
		case kind == nil || model.Conforms(declared, kind):
			kind = declared
		case !model.Conforms(kind, declared):
			return t, refuse()
		}
	}
	return fc.c.quantityType(q.Mag, model.CoherentSpelling(measured(q.Unit), declared).Unit, kind, q.Exact), nil
}

// holdsQuantity is the quantity value type the usage u is typed by, nil where
// it is typed by none.
func (fc *funcCompiler) holdsQuantity(scope *symbols.Scope, u *ast.Usage, name string) (*symbols.Symbol, error) {
	if !hasTyping(u) {
		return nil, nil
	}
	typ, err := fc.typingOf(scope, u, name)
	if err != nil || !fc.quantityDeclared(typ) {
		return nil, err
	}
	if m, err := fc.multOf(u, name); err != nil {
		return nil, err
	} else if m != MultOne {
		return nil, fc.unsupported(fmt.Sprintf("%s: a feature of a multiplicity other than `[1]` holding quantities of type %s", name, fc.c.name(typ)))
	}
	return typ, nil
}

// quantityParam is the binding of the parameter u where it is declared by a
// quantity value type: it takes the quantity its calls pass.
func (fc *funcCompiler) quantityParam(scope *symbols.Scope, u *ast.Usage, name string) (binding, bool, error) {
	holds, err := fc.holdsQuantity(scope, u, name)
	if holds == nil || err != nil {
		return binding{}, false, err
	}
	b := binding{m: MultOne, holds: holds}
	if passed, ok := fc.c.quantityArgs[slot{key: fc.key, name: name}]; ok {
		if b.t, err = fc.heldType(passed, holds, paramWhere(name)); err != nil {
			return binding{}, false, err
		}
	} else if fc.key == fc.c.entry {
		return binding{}, false, fc.unsupported(fmt.Sprintf("parameter %s takes a quantity, whose unit a command-line argument cannot state", name))
	} else {
		return binding{}, false, fc.unsupported(fmt.Sprintf("parameter %s takes a quantity, which only a direct call of the calc passes", name))
	}
	return b, true, nil
}

// passQuantities records the quantities args pass the value parameters of
// the calc compiled as key.
func (fc *funcCompiler) passQuantities(key specKey, params []paramDecl, args []Arg) error {
	var names []string
	for _, p := range params {
		if !p.fn {
			names = append(names, p.name)
		}
	}
	for _, a := range args {
		t := a.Value.Type()
		if a.Param < 0 || t.k != kindQty || t.Many() || t.MayUnset() {
			continue
		}
		s := slot{key: key, name: names[a.Param]}
		if have, ok := fc.c.quantityArgs[s]; ok && have != t {
			return fc.unsupported(fmt.Sprintf("calls passing parameter %s both a %s and a %s: a compiled calc takes quantities of one unit and one kind of magnitude", s.name, have, t))
		}
		fc.c.quantityArgs[s] = t
	}
	return nil
}

// inheritQuantities passes the calc compiled as to the quantities calls
// passed the member-less calc from, which compiles to it.
func (c *Compiler) inheritQuantities(from, to specKey) error {
	for s, t := range c.quantityArgs {
		if s.key != from {
			continue
		}
		at := slot{key: to, name: s.name}
		if have, ok := c.quantityArgs[at]; ok && have != t {
			return &UnsupportedError{Calc: c.name(to.sym), What: fmt.Sprintf("calls passing parameter %s both a %s and a %s: a compiled calc takes quantities of one unit and one kind of magnitude", s.name, have, t)}
		}
		c.quantityArgs[at] = t
	}
	return nil
}

// declareQuantity declares the body-local attribute s typed by the quantity
// value type holds: its initializer fixes the unit it holds.
func (fc *funcCompiler) declareQuantity(s lower.Declare, u *ast.Usage, holds *symbols.Symbol) ([]Stmt, error) {
	if _, err := fc.holdsQuantity(s.Scope, u, s.Name); err != nil {
		return nil, err
	}
	if s.Syntax() == nil {
		return nil, fc.unsupported(fmt.Sprintf("attribute %s holds quantities and has no value to fix their unit", s.Name))
	}
	v, err := fc.compileExpr(s.Syntax())
	if err != nil {
		return nil, err
	}
	if v, err = fc.heldAs(fc.need(v), holds, "declaration of "+s.Name); err != nil {
		return nil, err
	}
	fc.env.bind(s.Name, binding{t: v.Type(), m: MultOne, local: true, holds: holds})
	return []Stmt{Declare{Name: s.Name, T: v.Type(), Init: v}}, nil
}
