package codegen

import (
	"fmt"
	"math"
	"math/big"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// exactness is how the interpreter holds a numeric expression's value.
type exactness int

const (
	// binary64 is a Real, held as binary64.
	binary64 exactness = iota
	// exactWhole is an exact whole number of magnitude at most 2^53.
	exactWhole
	// exactDouble is an exact Integer or Rational that binary64 holds exactly.
	exactDouble
	// exactRational is an exact Integer or Rational binary64 may not hold.
	exactRational
)

const maxExactDouble = 1 << 53

const negativePower = "'**' of an exact Rational by an Integer exponent (compiled code holds Rationals as binary64)"

// exactness classifies x. Compiled code holds every Rational as binary64, so
// it compiles exact arithmetic only where one rounding gives the exact result.
func (fc *funcCompiler) exactness(x Expr) exactness { return fc.classify(x, true) }

// classify is exactness; reached is whether exactWiden can still guard x's
// Integer leaves and whole results, which a temporary or element has lost.
func (fc *funcCompiler) classify(x Expr, reached bool) exactness {
	switch x := x.(type) {
	case IntLit:
		if x.Big == nil && x.Value >= -maxExactDouble && x.Value <= maxExactDouble {
			return exactWhole
		}
		return exactRational
	case RealLit:
		if x.Rat == nil {
			return binary64
		}
		if f, exact := x.Rat.Float64(); exact {
			if x.Rat.IsInt() && math.Abs(f) <= maxExactDouble {
				return exactWhole
			}
			return exactDouble
		}
		return exactRational
	case Var:
		if e, ok := fc.exactTemps[x.Name]; ok {
			return e
		}
	case ToReal:
		if !reached && !x.Exact && x.X.Type().Elem() == TypeInt {
			return exactRational
		}
		return fc.classify(x.X, reached)
	case Unary:
		return fc.classify(x.X, reached)
	case Binary:
		if x.T == TypeNum && x.Op == ast.OpDiv && x.Exact {
			return exactRational
		}
		if x.T.Elem() == TypeReal && isArithmetic(x.Op) {
			if fc.classify(x.L, reached) == binary64 || fc.classify(x.R, reached) == binary64 {
				return binary64
			}
			if x.Whole && (reached || x.Guard) {
				return exactWhole
			}
			return exactRational
		}
	case Cond:
		return fc.classifyBranches(reached, x.Then, x.Else)
	case LibCall:
		if x.Exact {
			e := fc.classify(x.Args[0].Value, reached)
			for _, a := range x.Args[1:] {
				e = join(e, fc.classify(a.Value, reached))
			}
			return e
		}
	case ToMany:
		return fc.classify(x.X, reached)
	case Steps:
		return fc.classify(x.X, reached)
	case ToNum:
		return fc.classify(x.X, reached)
	case AsQty:
		return fc.classify(x.X, reached)
	case Mag:
		if t := x.X.Type(); t.IsQuantity() && t.Q.Mag != TypeInt {
			return t.Q.Exact
		}
	case NumSplit:
		return fc.classifyBranches(reached, x.Int, x.Real)
	case ToOne:
		return fc.classify(x.X, reached)
	case Checked:
		return fc.classify(x.X, reached)
	case Held:
		return fc.classify(x.X, reached)
	case Framed:
		return fc.classify(x.X, reached)
	case Let:
		return fc.classify(x.In, reached)
	case Coalesce:
		return join(fc.classify(x.L, false), fc.classify(x.R, false))
	case SeqLit:
		if len(x.Elems) == 0 {
			return binary64
		}
		e := fc.classify(x.Elems[0], false)
		for _, el := range x.Elems[1:] {
			e = join(e, fc.classify(el, false))
		}
		return e
	case Index:
		return fc.classify(x.Seq, false)
	}
	if x.Type().Elem() == TypeInt {
		return exactWhole
	}
	return binary64
}

// classifyBranches is the class of a value one of branches gives, a refusal
// giving none.
func (fc *funcCompiler) classifyBranches(reached bool, branches ...Expr) exactness {
	e, seen := binary64, false
	for _, x := range branches {
		if _, refused := x.(Refusal); refused {
			continue
		}
		if c := fc.classify(x, reached); seen {
			e = join(e, c)
		} else {
			e, seen = c, true
		}
	}
	return e
}

// join is the class of a value that is either of class a or of class b: a Real
// or an exact number binary64 holds is held exactly, though not known whole.
func join(a, b exactness) exactness {
	if (a == binary64) != (b == binary64) && max(a, b) != exactRational {
		return exactDouble
	}
	return max(a, b)
}

// heldExactly is whether binary64 holds every value of class e exactly.
func heldExactly(e exactness) bool { return e == exactWhole || e == exactDouble }

// isBinary64Real reports whether x is a compiled binary64 scaled product
// (exact multiplication over heldExactly operands) with no Refusal or
// unrepresentable decimal literal.
func (fc *funcCompiler) isBinary64Real(x Expr) bool {
	if x.Type() != TypeReal {
		return false
	}
	for {
		switch v := x.(type) {
		case Steps:
			x = v.X
		case Checked:
			x = v.X
		case Held:
			x = v.X
		case Framed:
			x = v.X
		case ToOne:
			x = v.X
		case Let:
			x = v.In
		case Unary:
			x = v.X
		case Var:
			return fc.binary64Temps[v.Name]
		case Binary:
			return v.Exact && v.Op == ast.OpMul
		default:
			return false
		}
	}
}

func (fc *funcCompiler) hasScaledMul(x Expr) bool {
	if fc.isBinary64Real(x) {
		return true
	}
	switch v := bare(x).(type) {
	case LibCall:
		for _, a := range v.Args {
			if fc.hasScaledMul(a.Value) {
				return true
			}
		}
	case Cond:
		return fc.hasScaledMul(v.Then) || fc.hasScaledMul(v.Else)
	}
	return false
}

func isArithmetic(op ast.OperatorKind) bool {
	switch op {
	case ast.OpAdd, ast.OpSub, ast.OpMul, ast.OpDiv, ast.OpMod, ast.OpPow:
		return true
	}
	return false
}

// constRat is the exact value of a constant numeric expression.
func constRat(x Expr) (*big.Rat, bool) {
	switch x := bare(x).(type) {
	case RealLit:
		return x.Rat, x.Rat != nil
	case IntLit:
		if x.Big != nil {
			return new(big.Rat).SetInt(x.Big), true
		}
		return new(big.Rat).SetInt64(x.Value), true
	case ToReal:
		if !x.X.Type().Many() {
			return constRat(x.X)
		}
	}
	return nil, false
}

// boundSource is the exact value a constant Real must carry beside its binary64
// to compare without rounding; none when binary64 already holds that value.
func boundSource(x Expr) (string, bool) {
	q, ok := constRat(x)
	if !ok {
		return "", false
	}
	if _, exact := q.Float64(); exact {
		return "", false
	}
	return q.RatString(), true
}

// exactLit is the literal of the exact Rational r, if binary64 has a finite
// nonzero-for-nonzero value for it.
func exactLit(r *big.Rat) (RealLit, bool) {
	f, _ := r.Float64()
	if math.IsInf(f, 0) || (f == 0 && r.Sign() != 0) {
		return RealLit{}, false
	}
	return RealLit{Value: f + 0, Rat: r}, true
}

// rationalArithmetic checks the Real-typed arithmetic b. With a Real operand
// it is binary64 arithmetic; over exact operands only constants (folded) and a
// single operation over values binary64 holds exactly (one correct rounding)
// agree with the interpreter's exact Rational result.
func (fc *funcCompiler) rationalArithmetic(b Binary) (Expr, error) {
	x, why := fc.exactArith(b)
	if why != "" {
		return nil, fc.unsupported(why)
	}
	return x, nil
}

// foldedChecks keeps the first failing operation at each possible budget.
// Later checks no larger than an earlier one can never fail first.
func foldedChecks(xs ...Expr) *literalCheck {
	var out *literalCheck
	var add func(*literalCheck)
	add = func(c *literalCheck) {
		if c == nil {
			return
		}
		add(c.previous)
		if out == nil {
			out = c
		} else if max(c.Lower, c.Reduced) > max(out.Lower, out.Reduced) {
			next := *c
			next.previous = out
			out = &next
		}
	}
	for _, x := range xs {
		if lit, ok := bare(x).(RealLit); ok {
			add(lit.check)
			// An empty spelling denotes an arithmetic result. Record it before
			// the next operand, even if a later fold reduces the value again.
			if lit.MinBits > runtime.MinMaxIntegerBits {
				add(&literalCheck{Reduced: lit.MinBits})
			}
		}
	}
	return out
}

// exactArith is rationalArithmetic, giving the reason it refuses b.
func (fc *funcCompiler) exactArith(b Binary) (Expr, string) {
	if x, ok := fc.overSplit(b, fc.exactArith); ok {
		return x, ""
	}
	if b.Op == ast.OpMul {
		for i, pair := range [][2]Expr{{b.L, b.R}, {b.R, b.L}} {
			if n, ok := wholeScaled(pair[0]); ok {
				if c, ok := constRat(pair[1]); ok && c.IsInt() && constMinBits(pair[1]) <= runtime.MinMaxIntegerBits {
					k, _ := leading(pair[1])
					factor := intLit(semantics.BigIntValue(c.Num()))
					factor.check = foldedChecks(pair[1])
					mul := Binary{Op: ast.OpMul, L: n, R: restep(k, factor), T: TypeInt, Dyadic: c.Denom()}
					if i == 1 {
						mul.L, mul.R = mul.R, mul.L
					}
					return scaledQuotient(mul, c.Denom()), ""
				}
			}
		}
	}
	l, r := fc.exactness(b.L), fc.exactness(b.R)
	if l == binary64 || r == binary64 {
		return b, ""
	}
	if b.Op == ast.OpPow {
		if !isWidenedInt(bare(b.R)) {
			return b, ""
		}
		if a, okA := constRat(b.L); okA {
			if n, okN := bare(bare(b.R).(ToReal).X).(IntLit); okN && n.Big == nil {
				if v, err := semantics.RatPow(semantics.RatValue(a), semantics.IntValue(n.Value), semantics.DefaultMaxIntegerBits); err == nil {
					if lit, ok := exactLit(v.Rat()); ok {
						lit.check = foldedChecks(b.L, b.R)
						lit.MinBits = max(constMinBits(b.L), ratBits(lit.Rat))
						m, _ := leading(b.L)
						k, _ := leading(b.R)
						return restep(m+k, lit), ""
					}
				}
			}
		}
		return nil, negativePower
	}
	if a, okA := constRat(b.L); okA {
		if c, okC := constRat(b.R); okC && b.Op != ast.OpMod {
			if v, err := semantics.RatArith(b.Op, semantics.RatValue(a), semantics.RatValue(c), semantics.DefaultMaxIntegerBits); err == nil {
				if lit, ok := exactLit(v.Rat()); ok {
					lit.check = foldedChecks(b.L, b.R)
					lit.MinBits = max(constMinBits(b.L), constMinBits(b.R), ratBits(lit.Rat))
					m, _ := leading(b.L)
					k, _ := leading(b.R)
					return restep(m+k, lit), ""
				}
			}
		}
	}
	if b.Op == ast.OpDiv && bare(b.L).Type() == TypeInt {
		return b, ""
	}
	if heldExactly(l) && heldExactly(r) {
		if b.Op == ast.OpMul && (scalesExactly(b.L) || scalesExactly(b.R)) {
			// Scaling by 2^k, k >= 0, commutes with rounding, so neither operand needs a guard.
		} else {
			b.L, b.R = exactWiden(b.L), exactWiden(b.R)
		}
		b.Exact = true
		b.Whole = l == exactWhole && r == exactWhole && (b.Op == ast.OpAdd || b.Op == ast.OpSub || b.Op == ast.OpMul || b.Op == ast.OpMod)
		return b, ""
	}
	return nil, fmt.Sprintf("exact Rational arithmetic '%s' over a value binary64 does not hold exactly (compiled code holds Rationals as binary64)", b.Op)
}

// scalesExactly is whether x is a constant 2^k, k >= 0.
func scalesExactly(x Expr) bool {
	r, ok := constRat(x)
	if !ok || !r.IsInt() || r.Sign() <= 0 {
		return false
	}
	n := r.Num()
	return n.BitLen()-1 == int(n.TrailingZeroBits()) // #nosec G115 -- a trailing-zero count fits
}

// exactWiden guards x's Integer leaves and whole results, so that binary64
// holds them exactly or the program fails.
func exactWiden(x Expr) Expr {
	switch w := x.(type) {
	case Steps:
		w.X = exactWiden(w.X)
		return w
	case ToReal:
		if w.X.Type() == TypeInt {
			w.Exact = true
		}
		return w
	case Binary:
		if w.Whole {
			w.Guard = true
		}
		return w
	case Unary:
		if w.Exact {
			w.X = exactWiden(w.X)
		}
		return w
	case Cond:
		w.Then, w.Else = exactWiden(w.Then), exactWiden(w.Else)
		return w
	case ToOne:
		w.X = exactWiden(w.X)
		return w
	case Checked:
		w.X = exactWiden(w.X)
		return w
	case Held:
		w.X = exactWiden(w.X)
		return w
	case Framed:
		w.X = exactWiden(w.X)
		return w
	case Let:
		w.In = exactWiden(w.In)
		return w
	case NumSplit:
		w.Int, w.Real = exactWiden(w.Int), exactWiden(w.Real)
		return w
	case LibCall:
		if w.Exact {
			args := make([]Arg, len(w.Args))
			for i, a := range w.Args {
				args[i] = Arg{Param: a.Param, Value: exactWiden(a.Value)}
			}
			w.Args = args
		}
		return w
	}
	return x
}

// rationalComparison checks the comparison or equality b over Real operands.
// A nonrepresentable literal falls strictly between adjacent binary64 values.
func (fc *funcCompiler) rationalComparison(b Binary) (Expr, error) {
	x, why := fc.exactCompare(b)
	if why != "" {
		return nil, fc.unsupported(why)
	}
	return x, nil
}

// A whole scaled winner can use intAgainst. Keep the refusal when
// splitting would erase a literal check or round a fractional winner.
func (fc *funcCompiler) unsafeScaledComparison(x, other Expr) bool {
	switch v := bare(x).(type) {
	case Let:
		return fc.unsafeScaledComparison(v.In, other)
	case Cond:
		return v.Extremum && fc.unsafeScaledComparison(v.Then, other)
	case Binary:
		if v.Dyadic != nil && v.Op == ast.OpDiv {
			lit, ok := bare(other).(RealLit)
			// The parser bounds the spelling before reducing the fraction.
			if ok && v.Dyadic.BitLen() == 1 && lit.MinBits > 0 && lit.MinBits <= runtime.MinMaxIntegerBits {
				return false
			}
			if ok && (lit.check != nil || lit.MinBits > runtime.MinMaxIntegerBits) {
				return true
			}
			return fc.exactness(other) == exactRational && (v.Dyadic.BitLen() != 1 || !ok || constMinBits(other) > runtime.MinMaxIntegerBits)
		}
	}
	return false
}

func wholeScaled(x Expr) (Expr, bool) {
	m, v := leading(x)
	q, ok := v.(Binary)
	if !ok || q.Dyadic == nil || q.Op != ast.OpDiv || q.Dyadic.BitLen() != 1 {
		return nil, false
	}
	return restep(m, q.L), true
}

// exactCompare is rationalComparison, giving the reason it refuses b.
func (fc *funcCompiler) exactCompare(b Binary) (Expr, string) {
	if b.L.Type() != TypeReal || b.R.Type() != TypeReal {
		return b, ""
	}
	if fc.unsafeScaledComparison(b.L, b.R) || fc.unsafeScaledComparison(b.R, b.L) {
		return nil, fmt.Sprintf("'%s' of an exact Rational binary64 does not hold exactly (compiled code holds Rationals as binary64)", b.Op)
	}
	if x, ok := fc.overSplit(b, fc.exactCompare); ok {
		return x, ""
	}
	if x, ok := fc.compareWholeScaled(b); ok {
		return x, ""
	}
	l, r := fc.exactness(b.L), fc.exactness(b.R)
	if l != exactRational && r != exactRational {
		if l != binary64 {
			b.L = exactWiden(b.L)
		}
		if r != binary64 {
			b.R = exactWiden(b.R)
		}
		return b, ""
	}
	if x, ok := fc.compareQuotient(b, l, r); ok {
		return x, ""
	}
	if x, ok := fc.compareConst(b, l, r); ok {
		return x, ""
	}
	return nil, fmt.Sprintf("'%s' of an exact Rational binary64 does not hold exactly (compiled code holds Rationals as binary64)", b.Op)
}

// compareWholeScaled compares a whole scaled operand against a constant Rational on the other side.
func (fc *funcCompiler) compareWholeScaled(b Binary) (Expr, bool) {
	if n, ok := wholeScaled(b.L); ok {
		if c, ok := constRat(b.R); ok {
			k, _ := leading(b.R)
			return fc.intAgainst(b.Op, n, k, c), true
		}
	}
	if n, ok := wholeScaled(b.R); ok {
		if c, ok := constRat(b.L); ok {
			k, _ := leading(b.L)
			return restep(k, fc.intAgainst(flipped(b.Op), n, 0, c)), true
		}
	}
	return nil, false
}

// compareQuotient compares an Integer quotient on one side against a whole value on the other.
func (fc *funcCompiler) compareQuotient(b Binary, l, r exactness) (Expr, bool) {
	if m, x := stepped(b.L); r == exactWhole {
		if q, ok := intQuotient(x); ok {
			b.L, b.R = q, exactWiden(b.R)
			return restep(m, b), true
		}
	}
	if m, x := stepped(b.R); l == exactWhole && (m == 0 || pure(b.L)) {
		if q, ok := intQuotient(x); ok {
			b.L, b.R = exactWiden(b.L), q
			return restep(m, b), true
		}
	}
	return nil, false
}

// compareConst compares against a constant Rational on either side.
func (fc *funcCompiler) compareConst(b Binary, l, r exactness) (Expr, bool) {
	if a, okA := constRat(b.L); okA {
		if c, okC := constRat(b.R); okC {
			m, _ := leading(b.L)
			k, _ := leading(b.R)
			return restep(m+k, BoolLit{Value: compares(b.Op, a.Cmp(c))}), true
		}
	}
	if c, ok := constRat(b.R); ok {
		if m, x := leading(b.L); isWidenedInt(x) {
			i, _ := widenedInt(x)
			k, _ := leading(b.R)
			return restep(m, fc.intAgainst(b.Op, i, k, c)), true
		}
	}
	if c, ok := constRat(b.L); ok {
		if m, x := leading(b.R); isWidenedInt(x) {
			i, _ := widenedInt(x)
			k, _ := leading(b.L)
			return restep(k+m, fc.intAgainst(flipped(b.Op), i, 0, c)), true
		}
	}
	if c, ok := constRat(b.R); ok && (l == binary64 || l == exactDouble && !fc.hasScaledMul(b.L)) {
		k, _ := leading(b.R)
		lhs := b.L
		if l != binary64 {
			lhs = exactWiden(lhs)
		}
		return fc.againstRational(b.Op, lhs, k, c), true
	}
	if c, ok := constRat(b.L); ok && (r == binary64 || r == exactDouble && !fc.hasScaledMul(b.R)) {
		m, _ := leading(b.L)
		rhs := b.R
		if r != binary64 {
			rhs = exactWiden(rhs)
		}
		return restep(m, fc.againstRational(flipped(b.Op), rhs, 0, c)), true
	}
	return nil, false
}

// intQuotient is the Integer quotient x marked to be compared exactly.
func intQuotient(x Expr) (Binary, bool) {
	q, ok := x.(Binary)
	if !ok || q.Op != ast.OpDiv || q.L.Type() != TypeInt {
		return Binary{}, false
	}
	q.Exact = true
	return q, true
}

// stepped is x past the steps it spends first.
func stepped(x Expr) (int64, Expr) {
	var m int64
	for {
		s, ok := x.(Steps)
		if !ok {
			return m, x
		}
		m, x = m+s.N, s.X
	}
}

func compares(op ast.OperatorKind, c int) bool {
	switch op {
	case ast.OpLt:
		return c < 0
	case ast.OpLe:
		return c <= 0
	case ast.OpGt:
		return c > 0
	case ast.OpGe:
		return c >= 0
	case ast.OpEq:
		return c == 0
	}
	return c != 0
}

func flipped(op ast.OperatorKind) ast.OperatorKind {
	switch op {
	case ast.OpLt:
		return ast.OpGt
	case ast.OpLe:
		return ast.OpGe
	case ast.OpGt:
		return ast.OpLt
	case ast.OpGe:
		return ast.OpLe
	}
	return op
}

// againstRational compares a binary64 with a constant. If d rounds down,
// x < r means x <= d. If d rounds up, x < r means x < d.
func (fc *funcCompiler) againstRational(op ast.OperatorKind, x Expr, k int64, r *big.Rat) Expr {
	d, exact := r.Float64()
	if !exact {
		if math.IsInf(d, 0) {
			return fc.constantComparison(x, k, compares(op, -r.Sign()))
		}
		if op == ast.OpEq || op == ast.OpNeq {
			return fc.constantComparison(x, k, op == ast.OpNeq)
		}
		below := new(big.Rat).SetFloat64(d).Cmp(r) < 0
		if op == ast.OpLt || op == ast.OpLe {
			op = ast.OpLt
			if below {
				op = ast.OpLe
			}
		} else {
			op = ast.OpGe
			if below {
				op = ast.OpGt
			}
		}
	}
	return Binary{Op: op, L: x, R: restep(k, RealLit{Value: d}), T: TypeBool}
}

// intAgainst is `i op r` for the Integer i and exact constant r, compared as
// Integers; r's literal spends k steps after i.
func (fc *funcCompiler) intAgainst(op ast.OperatorKind, i Expr, k int64, r *big.Rat) Expr {
	against := func(op ast.OperatorKind, n *big.Int) Expr {
		return Binary{Op: op, L: i, R: restep(k, intLit(semantics.BigIntValue(n))), T: TypeBool}
	}
	if r.IsInt() {
		return against(op, r.Num())
	}
	floor := new(big.Int).Div(r.Num(), r.Denom())
	switch op {
	case ast.OpLt, ast.OpLe:
		return against(ast.OpLe, floor)
	case ast.OpGt, ast.OpGe:
		return against(ast.OpGt, floor)
	}
	// No Integer equals a fraction.
	return fc.constantComparison(i, k, op == ast.OpNeq)
}

// constantComparison preserves evaluation and step charges when equality is impossible.
func (fc *funcCompiler) constantComparison(operand Expr, k int64, result bool) Expr {
	_, lets := fc.hoist(operand, nil)
	x := restep(k, BoolLit{Value: result})
	for j := len(lets) - 1; j >= 0; j-- {
		x = Let{Name: lets[j].Name, Value: lets[j].Value, In: x}
	}
	return x
}

// restep is x spending m steps first.
func restep(m int64, x Expr) Expr {
	if m == 0 {
		return x
	}
	return Steps{N: m, X: x}
}

// checkedFold preserves the size check of an arithmetic operation folded
// only after selecting a branch. The interpreter still evaluates it at run time.
func (fc *funcCompiler) checkedFold(b Binary, x Expr) Expr {
	if b.T != TypeReal || !isArithmetic(b.Op) {
		return x
	}
	m, v := leading(x)
	lit, ok := v.(RealLit)
	l, _ := bare(b.L).(RealLit)
	r, _ := bare(b.R).(RealLit)
	if !ok || lit.Rat == nil || (l.check == nil && r.check == nil && lit.Rat.Num().BitLen()+lit.Rat.Denom().BitLen() <= 64) {
		return x
	}
	q := intLit(semantics.RatFloor(semantics.RatValue(lit.Rat)))
	f := new(big.Rat).Sub(lit.Rat, new(big.Rat).SetInt(q.big()))
	q.check = l.check
	check := Binary{Op: ast.OpAdd, L: q, R: IntLit{check: r.check}, T: TypeInt, Fraction: f}
	return Let{Name: fc.temp(TypeInt).Name, Value: restep(m, check), In: v}
}

// overSplit applies exact to b over each branch of a split operand. A right
// operand evaluates per branch after the left; a left evaluates once before it.
func (fc *funcCompiler) overSplit(b Binary, exact func(Binary) (Expr, string)) (Expr, bool) {
	l, r := fc.exactness(b.L), fc.exactness(b.R)
	condSplit := (l == exactRational || r == exactRational) &&
		condLeaves(b.L)*condLeaves(b.R) <= maxCondSplitLeaves
	if b.T != TypeBool && (l == binary64 || r == binary64) {
		return nil, false
	}
	if b.T == TypeBool && !condSplit && (l == binary64 || r == binary64) {
		return nil, false
	}
	if hasSplit(b.L, condSplit) {
		return fc.overSplitLeft(b, condSplit, exact)
	}
	if !hasSplit(b.R, condSplit) {
		return nil, false
	}
	m, lhs := leading(b.L)
	var lets []Let
	// Splitting the right operand must not move a checked left literal
	// past the condition or its bindings. Evaluate its check only once.
	if lit, ok := lhs.(RealLit); ok && lit.check != nil {
		lets = append(lets, Let{Name: fc.temp(TypeInt).Name, Value: restep(m, IntLit{check: lit.check})})
		lit.check = nil
		m, lhs = 0, lit
	} else if !pure(lhs) {
		m, lhs = 0, b.L
		lhs, lets = fc.hoist(lhs, lets)
	}
	isCond := hasCond(b.R)
	okCount := 0
	var x Expr = restep(m, mapSplit(b.R, b.T, condSplit, func(v Expr) Expr {
		if r, ok := bare(v).(Refusal); ok {
			k, _ := leading(v)
			return restep(k, fc.forwardRefusal(r, b, lhs, false))
		}
		c := b
		c.L, c.R = lhs, v
		if res, why := exact(c); why == "" {
			okCount++
			return fc.checkedFold(c, res)
		}
		return fc.settle(c, exact)
	}))
	if isCond && okCount == 0 {
		return nil, false
	}
	for i := len(lets) - 1; i >= 0; i-- {
		x = Let{Name: lets[i].Name, Value: lets[i].Value, In: x}
	}
	return x, true
}

// overSplitLeft applies the operation to each leaf of a split left operand.
func (fc *funcCompiler) overSplitLeft(b Binary, condSplit bool, exact func(Binary) (Expr, string)) (Expr, bool) {
	isCond := hasCond(b.L)
	okCount := 0
	out := mapSplit(b.L, b.T, condSplit, func(v Expr) Expr {
		if r, ok := bare(v).(Refusal); ok {
			m, _ := leading(v)
			return restep(m, fc.forwardRefusal(r, b, b.R, true))
		}
		c := b
		c.L = v
		// The left branch has been selected. Check a folded threshold
		// before its numeric value replaces the original expression.
		if lit, ok := bare(c.R).(RealLit); ok && c.T == TypeBool && lit.check != nil && lit.MinBits > 0 {
			k, _ := leading(c.R)
			check := restep(k, IntLit{check: lit.check})
			lit.check = nil
			c.R = lit
			if x, why := exact(c); why == "" {
				okCount++
				return Let{Name: fc.temp(TypeInt).Name, Value: check, In: x}
			}
			c.R = b.R
		}
		if x, why := exact(c); why == "" {
			okCount++
			return fc.checkedFold(c, x)
		}
		return fc.settle(c, exact)
	})
	if isCond && okCount == 0 {
		return nil, false
	}
	return out, true
}

const maxCondSplitLeaves = 16

// condLeaves counts conditional leaves of x, capped above maxCondSplitLeaves.
func condLeaves(x Expr) int {
	switch w := x.(type) {
	case Steps:
		return condLeaves(w.X)
	case Let:
		return condLeaves(w.In)
	case Cond:
		return min(condLeaves(w.Then)+condLeaves(w.Else), maxCondSplitLeaves+1)
	case NumSplit:
		return min(condLeaves(w.Int)+condLeaves(w.Real), maxCondSplitLeaves+1)
	}
	return 1
}

// hasSplit is whether x, past its steps and bindings, is a split (NumSplit, or
// Cond when condSplit is set).
func hasSplit(x Expr, condSplit bool) bool {
	switch x := x.(type) {
	case Steps:
		return hasSplit(x.X, condSplit)
	case Let:
		return hasSplit(x.In, condSplit)
	case NumSplit:
		return true
	case Cond:
		return condSplit
	}
	return false
}

// mapBound keeps branch-local checks before the consumer of the folded value.
func mapBound(x Expr, f func(Expr) Expr) Expr {
	if l, ok := x.(Let); ok {
		l.In = mapBound(l.In, f)
		return l
	}
	return f(x)
}

// mapSplit applies f to each leaf branch of x's split, with result type t.
func mapSplit(x Expr, t Type, condSplit bool, f func(Expr) Expr) Expr {
	switch w := x.(type) {
	case Steps:
		w.X = mapSplit(w.X, t, condSplit, f)
		return w
	case Let:
		w.In = mapSplit(w.In, t, condSplit, f)
		return w
	case NumSplit:
		w.Int, w.Real, w.T = f(w.Int), f(w.Real), t
		return w
	case Cond:
		if condSplit {
			w.Then, w.Else, w.T = mapBound(w.Then, f), mapBound(w.Else, f), t
			return w
		}
	}
	return f(x)
}

// settle is exact applied to b, or a run-time refusal naming why it cannot be.
func (fc *funcCompiler) settle(b Binary, exact func(Binary) (Expr, string)) Expr {
	x, why := exact(b)
	if why == "" {
		return x
	}
	refusal := fc.refuse(why, b.T, b.L, b.R)
	// A scaled winner and a decimal winner are alternatives of the
	// same source operation. Both must support the eventual consumer.
	for _, operand := range []Expr{b.L, b.R} {
		if q, ok := bare(operand).(Binary); ok && q.Dyadic != nil && q.Op == ast.OpDiv {
			refusal.compileErr = fc.unsupported(why)
			break
		}
	}
	if b.Op != ast.OpDiv && b.Op != ast.OpMod {
		if b.T == TypeReal && (b.Op == ast.OpAdd || b.Op == ast.OpSub) {
			refusal.Floor, refusal.Fraction = floorOffset(b)
		}
		return refusal
	}
	// A zero divisor fails as the interpreter's does, before the quotient is refused.
	l, lets := fc.hoist(b.L, nil)
	r, lets := fc.hoist(b.R, lets)
	_ = l
	zero := Refusal{Parts: []string{semantics.ErrDivisionByZero.Error()}, T: b.T}
	refusal.Operands = nil // Both operands have already been evaluated.
	return bound(Cond{C: Binary{Op: ast.OpEq, L: r, R: RealLit{}, T: TypeBool}, Then: zero, Else: refusal, T: b.T}, lets)
}

// forwardRefusal keeps a floor only through whole shifts and identities.
// For a right-hand refusal the caller already accounts for the left steps.
func (fc *funcCompiler) forwardRefusal(r Refusal, b Binary, other Expr, left bool) Refusal {
	floor, frac := r.Floor, r.Fraction
	r.T, r.Floor, r.Fraction = b.T, nil, nil
	if floor == nil || b.T != TypeReal {
		return r
	}
	c, ok := constRat(other)
	if !ok {
		return r
	}
	m, _ := leading(other)
	cBits := constMinBits(other)
	if frac != nil && (b.Op == ast.OpAdd || left && b.Op == ast.OpSub) {
		sum := new(big.Rat).Set(frac)
		if b.Op == ast.OpSub {
			sum.Sub(sum, c)
		} else {
			sum.Add(sum, c)
		}
		shift := intLit(semantics.RatFloor(semantics.RatValue(sum)))
		if lit, ok := bare(other).(RealLit); ok {
			shift.check = lit.check
		}
		rem := new(big.Rat).Sub(sum, new(big.Rat).SetInt(shift.big()))
		r.Floor = Binary{Op: ast.OpAdd, L: floor, R: restep(m, shift), T: TypeInt, Fraction: rem, MinBits: cBits}
		r.Fraction = rem
		return r
	}
	if frac != nil && !left && b.Op == ast.OpSub && c.Sign() == 0 {
		sum := new(big.Rat).Neg(frac)
		shift := intLit(semantics.RatFloor(semantics.RatValue(sum)))
		if lit, ok := bare(other).(RealLit); ok {
			shift.check = lit.check
		}
		rem := new(big.Rat).Sub(sum, new(big.Rat).SetInt(shift.big()))
		r.Floor = Binary{Op: ast.OpSub, L: restep(m, shift), R: floor, T: TypeInt, Fraction: rem, MinBits: cBits}
		r.Fraction = rem
		return r
	}
	if !c.IsInt() {
		return r
	}
	switch {
	case b.Op == ast.OpAdd || left && b.Op == ast.OpSub:
		// floor(y + n) = floor(y) + n for every integer n.
		shift := restep(m, intLit(semantics.BigIntValue(c.Num())))
		f := frac
		if f == nil && cBits > runtime.MinMaxIntegerBits {
			f = new(big.Rat)
		}
		r.Floor = Binary{Op: b.Op, L: floor, R: shift, T: TypeInt, Fraction: f, MinBits: cBits}
		r.Fraction = frac
	case b.Op == ast.OpMul || left && b.Op == ast.OpDiv:
		if c.Num().Cmp(big.NewInt(1)) == 0 {
			r.Floor = floor
			r.Fraction = frac
			if m != 0 {
				r.Floor = fc.then(floor, m)
			}
		}
	}
	return r
}

// floorOffsetChain builds a nested chain of floor-shifted integer operations
// for n, n ± c, or c ± n, preserving one sysmlFloorShift per arithmetic step
// so intermediate rational size limits are checked even when offsets cancel.
func floorOffsetChain(x Expr) (Expr, *big.Rat, bool) {
	m, v := leading(x)
	if n, ok := widenedInt(v); ok {
		return restep(m, n), new(big.Rat), true
	}
	b, ok := v.(Binary)
	// Consume a whole scaled winner only here. Other projections still
	// need its exact numerator, including beyond the binary64 integer range.
	if ok && b.Op == ast.OpDiv && b.Dyadic != nil && b.Dyadic.BitLen() == 1 {
		return restep(m, b.L), new(big.Rat), true
	}
	if !ok || b.T != TypeReal || (b.Op != ast.OpAdd && b.Op != ast.OpSub) {
		return nil, nil, false
	}
	floor, frac := floorOffset(b)
	if floor == nil {
		return nil, nil, false
	}
	return restep(m, floor), frac, true
}

func ratBits(r *big.Rat) int64 {
	return int64(r.Num().BitLen() + r.Denom().BitLen())
}

func constMinBits(x Expr) int64 {
	switch x := bare(x).(type) {
	case RealLit:
		if x.Rat != nil {
			return max(x.MinBits, ratBits(x.Rat))
		}
		return x.MinBits
	case IntLit:
		if x.Big != nil {
			return int64(x.Big.BitLen() + 1)
		}
		return int64(big.NewInt(x.Value).BitLen() + 1)
	case ToReal:
		if !x.X.Type().Many() {
			return constMinBits(x.X)
		}
	}
	return 0
}

// floorOffset uses floor(n + c) = n + floor(c) and floor(c ± n) = floor(c) ± n,
// chaining intermediate floor shifts so each rational step checks the size budget.
func floorOffset(b Binary) (Expr, *big.Rat) {
	if floorL, fracL, ok := floorOffsetChain(b.L); ok {
		if c2, constant := constRat(b.R); constant {
			mr, _ := leading(b.R)
			sum := new(big.Rat).Set(fracL)
			if b.Op == ast.OpSub {
				sum.Sub(sum, c2)
			} else {
				sum.Add(sum, c2)
			}
			shift := intLit(semantics.RatFloor(semantics.RatValue(sum)))
			if lit, ok := bare(b.R).(RealLit); ok {
				shift.check = lit.check
			}
			rem := new(big.Rat).Sub(sum, new(big.Rat).SetInt(shift.big()))
			return Binary{Op: ast.OpAdd, L: floorL, R: restep(mr, shift), T: TypeInt, Fraction: rem, MinBits: constMinBits(b.R)}, rem
		}
	}
	if c1, constant := constRat(b.L); constant {
		if floorR, fracR, ok := floorOffsetChain(b.R); ok {
			ml, _ := leading(b.L)
			sum := new(big.Rat).Set(c1)
			if b.Op == ast.OpSub {
				sum.Sub(sum, fracR)
			} else {
				sum.Add(sum, fracR)
			}
			shift := intLit(semantics.RatFloor(semantics.RatValue(sum)))
			if lit, ok := bare(b.L).(RealLit); ok {
				shift.check = lit.check
			}
			rem := new(big.Rat).Sub(sum, new(big.Rat).SetInt(shift.big()))
			return Binary{Op: b.Op, L: restep(ml, shift), R: floorR, T: TypeInt, Fraction: rem, MinBits: constMinBits(b.L)}, rem
		}
	}
	return nil, nil
}

var halfRat = big.NewRat(1, 2)

// roundFromFloor is round(m + f) from floor m and fractional part f in [0, 1),
// rounding halves away from zero as RealFunctions::round does.
func (fc *funcCompiler) roundFromFloor(floor Expr, fraction *big.Rat) Expr {
	switch fraction.Cmp(halfRat) {
	case -1:
		return floor
	case 1:
		return Binary{Op: ast.OpAdd, L: floor, R: IntLit{Value: 1}, T: TypeInt}
	default:
		v, lets := fc.hoist(floor, nil)
		return bound(Cond{
			C:    Binary{Op: ast.OpLt, L: v, R: IntLit{}, T: TypeBool},
			Then: v,
			Else: Binary{Op: ast.OpAdd, L: v, R: IntLit{Value: 1}, T: TypeInt},
			T:    TypeInt,
		}, lets)
	}
}

// refuse is a run-time failure of type t once operands are evaluated:
// compiled code cannot compute why.
func (fc *funcCompiler) refuse(why string, t Type, operands ...Expr) Refusal {
	fc.c.collections = true
	return Refusal{Operands: operands, Parts: []string{"unsupported: " + why}, T: t}
}

// reciprocalPow is base ** e for the pure Integer base and negative Integer
// literal e: the exact Rational 1 / base ** -e, undefined for a zero base.
func (fc *funcCompiler) reciprocalPow(base Expr, e IntLit) Expr {
	n := new(big.Int).Neg(e.big())
	var den Expr = base
	if !n.IsInt64() || n.Int64() != 1 {
		den = Binary{Op: ast.OpPow, L: base, R: intLit(semantics.BigIntValue(n)), T: TypeInt}
	}
	fc.c.collections = true
	return Cond{
		C:    Binary{Op: ast.OpEq, L: base, R: IntLit{}, T: TypeBool},
		Then: Refusal{Parts: []string{fmt.Sprintf("%v: 0 ** %s is undefined (negative exponent)", semantics.ErrArithmeticDomain, e.big())}, T: TypeReal},
		Else: Binary{Op: ast.OpDiv, L: IntLit{Value: 1}, R: den, T: TypeReal},
		T:    TypeReal,
	}
}

// kindSplit is b over its one number operand split on its run-time kind: an
// Integer meets the other operand in exact, a Real in binary64 arithmetic. A
// constant other operand stays inline, so exact can fold it.
func (fc *funcCompiler) kindSplit(b Binary, exact func(Binary) (Expr, string)) Expr {
	num, other := b.L, b.R
	left := num.Type() != TypeNum
	if left {
		num, other = other, num
	}
	// Compare the number and exact expression before projecting either to binary64.
	if b.T == TypeBool && fc.canBoundNum(other) {
		if _, ok := constRat(other); ok || other.Type() == TypeInt || fc.exactness(other) == exactRational {
			if left {
				b.L = toBoundNum(other)
			} else {
				b.R = toBoundNum(other)
			}
			return b
		}
	}
	// Split an exact-rational Cond number operand before hoisting it to TypeNum.
	if b.T != TypeBool && hasCond(num) && fc.exactness(num) == exactRational &&
		condLeaves(num)*condLeaves(other) <= maxCondSplitLeaves {
		return fc.kindSplitCond(b, num, other, left, exact)
	}
	m, other, lets := fc.settledOther(other, left)
	branch := func(ints bool) func([]Expr) Expr {
		return func(v []Expr) Expr {
			c := b
			if left {
				c.L, c.R = asReal(other), kindOperand(v[0], ints)
			} else {
				c.L, c.R = kindOperand(v[0], ints), asReal(other)
			}
			return fc.settle(c, exact)
		}
	}
	x := restep(m, fc.split([]Expr{num}, branch(true), branch(false), b.T))
	for i := len(lets) - 1; i >= 0; i-- {
		x = Let{Name: lets[i].Name, Value: lets[i].Value, In: x}
	}
	return x
}

// kindSplitCond splits an exact-rational conditional number operand leaf by leaf.
func (fc *funcCompiler) kindSplitCond(b Binary, num, other Expr, left bool, exact func(Binary) (Expr, string)) Expr {
	m, other, lets := fc.settledOther(other, left)
	x := restep(m, mapSplit(num, b.T, true, func(v Expr) Expr {
		if k, inner := leading(v); inner != nil {
			if n, ok := inner.(ToNum); ok {
				v = restep(k, n.X)
			}
		}
		c := b
		if left {
			c.L, c.R = other, v
		} else {
			c.L, c.R = v, other
		}
		if v.Type() == TypeNum {
			return fc.kindSplit(c, exact)
		}
		c.L, c.R = asReal(c.L), asReal(c.R)
		return fc.settle(c, exact)
	}))
	for i := len(lets) - 1; i >= 0; i-- {
		x = Let{Name: lets[i].Name, Value: lets[i].Value, In: x}
	}
	return x
}

// kindOperand is x as a Real, a number read as the Integer it holds when ints.
func kindOperand(x Expr, ints bool) Expr {
	if ints && x.Type() == TypeNum {
		return ToReal{X: AsInt{X: x}}
	}
	return asReal(x)
}

// canBoundNum is whether toBoundNum keeps a scalar Real's exact value
// (constant, integer quotient, binary64/exact-double, or tree of those).
func (fc *funcCompiler) canBoundNum(x Expr) bool {
	switch w := x.(type) {
	case Steps:
		return fc.canBoundNum(w.X)
	case Let:
		return fc.canBoundNum(w.In)
	case Cond:
		return fc.canBoundNum(w.Then) && fc.canBoundNum(w.Else)
	case Refusal:
		return true
	}
	if _, ok := constRat(x); ok {
		return true
	}
	if _, ok := intQuotient(x); ok {
		return true
	}
	return fc.exactness(x) != exactRational
}

// meetsExact is whether a number operand of l and r meets one the interpreter holds exactly.
func (fc *funcCompiler) meetsExact(l, r Expr) bool {
	return (l.Type() == TypeNum && r.Type() != TypeNum && fc.exactness(r) != binary64) ||
		(r.Type() == TypeNum && l.Type() != TypeNum && fc.exactness(l) != binary64)
}

// rationalNeg is `-x` over Reals; an exact zero negates to itself.
func (fc *funcCompiler) rationalNeg(x Expr) Expr {
	if m, v := leading(x); v != nil {
		if q, ok := v.(Binary); ok && q.Dyadic != nil && q.Op == ast.OpDiv {
			q.L = Unary{Op: ast.OpNeg, X: q.L, T: TypeInt}
			return restep(m, q)
		}
	}
	// Negate the selected value while its exact literal is still visible.
	if hasCond(x) && fc.exactness(x) == exactRational {
		return mapSplit(x, TypeReal, true, fc.rationalNeg)
	}
	if fc.exactness(x) == binary64 {
		return Unary{Op: ast.OpNeg, X: x, T: TypeReal}
	}
	if s, ok := x.(Steps); ok {
		if _, lit := bare(s.X).(RealLit); lit {
			s.X = fc.rationalNeg(s.X)
			return s
		}
	}
	if lit, ok := x.(RealLit); ok && lit.Rat != nil {
		return RealLit{Value: 0 - lit.Value, Rat: new(big.Rat).Neg(lit.Rat), MinBits: lit.MinBits, check: lit.check}
	}
	return Unary{Op: ast.OpNeg, X: x, T: TypeReal, Exact: true}
}

// foldExactLibCall evaluates constant operands before conversion to binary64.
func (fc *funcCompiler) foldExactLibCall(op LibOp, args []Arg) (Expr, bool) {
	switch op {
	case LibFloor, LibRound, LibRealToString:
		return fc.foldExactRounding(op, args)
	case LibAbsReal:
		return foldConstAbs(args)
	case LibMinReal, LibMaxReal:
		return foldConstExtremum(op, args)
	}
	return nil, false
}

// foldExactRounding folds floor, round or ToString of an exact quotient, a constant Rational or an offset Integer.
func (fc *funcCompiler) foldExactRounding(op LibOp, args []Arg) (Expr, bool) {
	if m, v := leading(args[0].Value); v != nil {
		if q, ok := v.(Binary); ok && q.Dyadic != nil && q.Op == ast.OpDiv {
			q.Projection = op
			q.T = TypeInt
			if op == LibRealToString {
				q.T = TypeString
			}
			return restep(m, q), true
		}
	}
	c, ok := constRat(args[0].Value)
	if !ok {
		return fc.foldIntegerRounding(op, args[0].Value)
	}
	m, _ := leading(args[0].Value)
	if op == LibRealToString {
		return restep(m, StrLit{Value: semantics.FormatConst(semantics.RatValue(c))}), true
	}
	round := semantics.RatFloor
	if op == LibRound {
		round = semantics.RatRound
	}
	var out Expr = intLit(round(semantics.RatValue(c)))
	if bits := constMinBits(args[0].Value); bits > runtime.MinMaxIntegerBits {
		out = Binary{Op: ast.OpAdd, L: out, R: IntLit{}, T: TypeInt, Fraction: new(big.Rat), MinBits: bits}
	}
	return restep(m, out), true
}

// foldConstAbs folds the absolute value of a constant Rational.
func foldConstAbs(args []Arg) (Expr, bool) {
	if len(args) != 1 {
		return nil, false
	}
	c, ok := constRat(args[0].Value)
	if !ok {
		return nil, false
	}
	lit, ok := exactLit(new(big.Rat).Abs(c))
	if !ok {
		return nil, false
	}
	lit.check = foldedChecks(args[0].Value)
	lit.MinBits = constMinBits(args[0].Value)
	m, _ := leading(args[0].Value)
	return restep(m, lit), true
}

// foldConstExtremum folds the minimum or maximum of two constant Rationals.
func foldConstExtremum(op LibOp, args []Arg) (Expr, bool) {
	if len(args) != 2 {
		return nil, false
	}
	a, okA := constRat(args[0].Value)
	b, okB := constRat(args[1].Value)
	if !okA || !okB {
		return nil, false
	}
	winner := b
	if cmp := a.Cmp(b); (op == LibMaxReal && cmp >= 0) || (op == LibMinReal && cmp <= 0) {
		winner = a
	}
	lit, ok := exactLit(winner)
	if !ok {
		return nil, false
	}
	lit.check = foldedChecks(args[0].Value, args[1].Value)
	m0, _ := leading(args[0].Value)
	m1, _ := leading(args[1].Value)
	return restep(m0+m1, lit), true
}

// exactConstExtremum compiles exact min/max of an Integer or representable Real
// against an exact Rational constant as an exact comparison and conditional.
func (fc *funcCompiler) exactConstExtremum(op LibOp, args []Arg, rationalFn bool) (Expr, bool) {
	if (op != LibMinReal && op != LibMaxReal) || len(args) != 2 {
		return nil, false
	}
	constIdx, c := fc.rationalConstArg(args)
	if constIdx < 0 {
		return nil, false
	}
	other := args[1-constIdx].Value
	lit, ok := exactLit(c)
	if !ok {
		return nil, false
	}
	k, _ := leading(args[constIdx].Value)
	var before int64
	if constIdx == 0 {
		before, k = k, 0
	}

	cmp, neg := ast.OpGt, ast.OpLe
	if op == LibMinReal {
		cmp, neg = ast.OpLt, ast.OpGe
	}
	if product, den, ok := scaledInteger(other); ok {
		n, lets := fc.hoist(product, nil)
		// The threshold replaces the decimal operand. Its literal budget
		// check must still run in argument order, even when it loses.
		if checks := foldedChecks(args[constIdx].Value); checks != nil {
			check := Let{Name: fc.temp(TypeInt).Name, Value: restep(k, IntLit{check: checks})}
			k = 0
			if constIdx == 0 {
				lets = append([]Let{check}, lets...)
			} else {
				lets = append(lets, check)
			}
		}
		threshold := new(big.Rat).Mul(c, new(big.Rat).SetInt(den))
		winner := scaledQuotient(n, den)
		out := Cond{C: fc.intAgainst(cmp, n, k, threshold), Then: winner, Else: lit, T: TypeReal, Extremum: true}
		return restep(before, bound(out, lets)), true
	}
	otherExact := fc.exactness(other)
	if other.Type() != TypeInt &&
		(other.Type() != TypeReal || (otherExact != binary64 && otherExact != exactDouble)) &&
		(other.Type() != TypeNum || rationalFn || otherExact != binary64) {
		return nil, false
	}
	if other.Type() == TypeReal && otherExact != binary64 {
		other = exactWiden(other)
	}
	v, lets := fc.hoist(other, nil)
	realWins := func(x Expr) Expr {
		return Unary{Op: ast.OpNot, X: fc.againstRational(neg, x, k, c), T: TypeBool}
	}
	var cond Expr
	then := v
	switch v.Type() {
	case TypeInt:
		cond = fc.intAgainst(cmp, v, k, c)
		then = ToReal{X: v, Exact: true}
	case TypeNum:
		// A Real parameter may hold an Integer. Compare in its own
		// domain before widening only the winning operand.
		cond = fc.split([]Expr{v},
			func(vs []Expr) Expr { return fc.intAgainst(cmp, asInt(vs[0]), k, c) },
			func(vs []Expr) Expr { return realWins(asReal(vs[0])) }, TypeBool)
		// The winning Integer remains exact for subsequent arithmetic.
		then = fc.split([]Expr{v},
			func(vs []Expr) Expr { return ToReal{X: asInt(vs[0]), Exact: true} },
			func(vs []Expr) Expr { return asReal(vs[0]) }, TypeReal)
	default:
		cond = realWins(v)
	}
	out := Cond{C: cond, Then: then, Else: lit, T: TypeReal, Extremum: true}
	return restep(before, bound(out, lets)), true
}

// rationalConstArg is the index and value of the first constant Rational argument held exactly, or -1.
func (fc *funcCompiler) rationalConstArg(args []Arg) (int, *big.Rat) {
	for i, a := range args {
		other, scaled := bare(args[1-i].Value).(Binary)
		held := scaled && other.Dyadic != nil && other.Op == ast.OpDiv
		if a.Value.Type() == TypeReal && (held || fc.exactness(a.Value) == exactRational) {
			if r, ok := constRat(a.Value); ok {
				return i, r
			}
		}
	}
	return -1, nil
}

// exactOperands refuses the collection operation what over Real elements the
// interpreter holds exactly.
func (fc *funcCompiler) exactOperands(what string, operands ...Expr) error {
	for _, x := range operands {
		if x.Type().Elem() == TypeReal && fc.exactness(x) != binary64 {
			return fc.unsupported(fmt.Sprintf("%s over exact Rationals (compiled code holds Rationals as binary64)", what))
		}
	}
	return nil
}

func scaledQuotient(n Expr, den *big.Int) Expr {
	return Binary{Op: ast.OpDiv, L: n, R: intLit(semantics.BigIntValue(den)), T: TypeReal, Dyadic: den, Exact: true}
}

// decimalBranches reports whether every alternative is a decimal constant
// independent of whether binary64 can represent the selected value.
func (fc *funcCompiler) decimalBranches(x Expr) bool {
	if c, ok := bare(x).(Cond); ok {
		return fc.decimalBranches(c.Then) && fc.decimalBranches(c.Else)
	}
	_, ok := constRat(x)
	return ok && x.Type() == TypeReal
}

// scaledInteger recognizes n * (p / 2^k) without assuming that n or the
// product fits in binary64. Keep the comparison in the numerator's domain.
func scaledInteger(x Expr) (Expr, *big.Int, bool) {
	m, v := leading(x)
	b, ok := v.(Binary)
	if ok && b.Op == ast.OpDiv && b.Dyadic != nil && b.T == TypeReal {
		return restep(m, b.L), b.Dyadic, true
	}
	if !ok || b.Op != ast.OpMul || b.T != TypeReal || !b.Exact {
		return nil, nil, false
	}
	for i, pair := range [][2]Expr{{b.L, b.R}, {b.R, b.L}} {
		a, operand := leading(pair[0])
		n, ok := widenedInt(operand)
		if !ok {
			continue
		}
		r, ok := constRat(pair[1])
		if !ok {
			continue
		}
		d := r.Denom()
		if d.BitLen()-1 != int(d.TrailingZeroBits()) {
			continue
		}
		// Preserve the operand steps still inside the multiplication.
		k, _ := leading(pair[1])
		factor := intLit(semantics.BigIntValue(r.Num()))
		factor.check = foldedChecks(pair[1])
		mul := Binary{Op: ast.OpMul, L: restep(a, n), R: restep(k, factor), T: TypeInt, Dyadic: d}
		if i == 1 {
			mul.L, mul.R = mul.R, mul.L
		}
		return restep(m, mul), d, true
	}
	return nil, nil, false
}

// foldIntegerRounding folds floor or round of a widened Integer, or of one offset by a constant fraction.
func (fc *funcCompiler) foldIntegerRounding(op LibOp, x Expr) (Expr, bool) {
	if op != LibFloor && op != LibRound {
		return nil, false
	}
	m, v := leading(x)
	if v == nil {
		return nil, false
	}
	if n, ok := widenedInt(v); ok {
		return restep(m, n), true
	}
	b, ok := v.(Binary)
	if !ok || b.T != TypeReal || (b.Op != ast.OpAdd && b.Op != ast.OpSub) {
		return nil, false
	}
	floor, fraction := floorOffset(b)
	if floor == nil {
		return nil, false
	}
	if op == LibRound {
		floor = fc.roundFromFloor(floor, fraction)
	}
	return restep(m, floor), true
}

// settledOther readies a left operand to be read after the number it is split against: a pure one keeps its
// steps aside, any other is hoisted into a binding.
func (fc *funcCompiler) settledOther(other Expr, left bool) (int64, Expr, []Let) {
	if !left {
		return 0, other, nil
	}
	if k, x := leading(other); pure(x) {
		return k, x, nil
	}
	hoisted, lets := fc.hoist(other, nil)
	return 0, hoisted, lets
}
