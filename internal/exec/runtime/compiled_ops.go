package runtime

import (
	"fmt"
	"math"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// scalar is an Integer, Rational, Real or Boolean constant packed into three
// words, the value the compiled calc tier passes between nodes and holds in frames.
type scalar struct{ semantics.Packed }

// #nosec G115 -- the Integer's two's-complement bits are stored, not its magnitude.
func intScalar(i int64) scalar {
	return scalar{semantics.Packed{Kind: semantics.ValInt, Bits: uint64(i)}}
}

func realScalar(f float64) scalar {
	return scalar{semantics.Packed{Kind: semantics.ValReal, Bits: math.Float64bits(f)}}
}

func boolScalar(b bool) scalar {
	if b {
		return scalar{semantics.Packed{Kind: semantics.ValBool, Bits: 1}}
	}
	return scalar{semantics.Packed{Kind: semantics.ValBool}}
}

// #nosec G115 -- the inverse of intScalar: the same bits read back as an Integer.
func (s scalar) int() int64 { return int64(s.Bits) }

func (s scalar) truth() bool { return s.Bits != 0 }

// smallInt answers s as an int64 when it is an Integer within int64.
func (s scalar) smallInt() (int64, bool) {
	return s.int(), s.Kind == semantics.ValInt && s.Ext == nil
}

// smallInts answers l and r as int64 when both are Integers within int64.
func smallInts(l, r scalar) (a, b int64, ok bool) {
	return l.int(), r.int(), l.Kind == semantics.ValInt && r.Kind == semantics.ValInt && l.Ext == nil && r.Ext == nil
}

// semantic is the constant the scalar stands for.
func (s scalar) semantic() semantics.Value { return s.Unpack() }

// boxed is the scalar as the evaluator's Value.
func (s scalar) boxed() Value {
	return Value{Kind: ValConst, Const: s.Unpack()}
}

// scalarOfConst unboxes a scalar constant, declining any other constant kind.
func scalarOfConst(c semantics.Value) (scalar, bool) {
	switch c.Kind {
	case semantics.ValInt, semantics.ValReal, semantics.ValRational, semantics.ValBool:
		return scalar{c.Pack()}, true
	}
	return scalar{}, false
}

// scalarOf unboxes a Value holding a scalar constant, declining any other value.
func scalarOf(v Value) (scalar, bool) {
	if v.Kind != ValConst {
		return scalar{}, false
	}
	return scalarOfConst(v.Const)
}

// compiledExpr evaluates one compiled expression over the invocation's
// parameters, charging the evaluator's step for each node it stands for.
type compiledExpr func(ctx *Context, args []scalar) (scalar, error)

// chargeSteps spends n evaluation steps at once, for a subtree of nodes none of
// which can fail. It leaves the counter where the evaluator's would stop.
func (ctx *Context) chargeSteps(n int64) error {
	if n > ctx.stepBudget()-ctx.run.steps {
		return ctx.stepsExhausted()
	}
	ctx.run.steps += n
	return nil
}

// stepsExhausted is the refusal of a charge the budget cannot meet, kept out
// of line so chargeSteps inlines into every compiled node.
//
//go:noinline
func (ctx *Context) stepsExhausted() error {
	ctx.run.steps = ctx.stepBudget()
	if ctx.run.steps < math.MaxInt64 {
		ctx.run.steps++
	}
	return ctx.stepLimitExceeded()
}

// binaryOp combines two evaluated operands.
type binaryOp func(ctx *Context, l, r scalar) (scalar, error)

// arithmeticOp is constArithmetic for one operator, the Integer sum and
// difference answered without boxing.
func arithmeticOp(op program.Operator) binaryOp {
	switch op {
	case program.OpAdd:
		return addScalars
	case program.OpSub:
		return subScalars
	}
	return func(ctx *Context, l, r scalar) (scalar, error) { return arithScalars(ctx, op, l, r) }
}

func addScalars(ctx *Context, l, r scalar) (scalar, error) {
	if a, b, ok := smallInts(l, r); ok {
		if res := a + b; (b <= 0 || res > a) && (b >= 0 || res < a) {
			return intScalar(res), nil
		}
	}
	return arithScalars(ctx, program.OpAdd, l, r)
}

func subScalars(ctx *Context, l, r scalar) (scalar, error) {
	if a, b, ok := smallInts(l, r); ok {
		if res := a - b; (b >= 0 || res > a) && (b <= 0 || res < a) {
			return intScalar(res), nil
		}
	}
	return arithScalars(ctx, program.OpSub, l, r)
}

// arithScalars is constArithmetic over scalars; a compiled node keeps no span.
func arithScalars(ctx *Context, op program.Operator, l, r scalar) (scalar, error) {
	res, err := constArithmetic(op, l.semantic(), r.semantic(), ctx.maxIntegerBits, source.Span{})
	if err != nil {
		return scalar{}, err
	}
	return scalarResult(op, res)
}

// scalarResult unboxes an operator's result, which constArithmetic and
// constUnary keep on the scalar lattice.
func scalarResult(op program.Operator, res semantics.Value) (scalar, error) {
	out, ok := scalarOfConst(res)
	if !ok {
		return scalar{}, fmt.Errorf("compiled '%s' produced a non-scalar %s", op,
			DescribeValue(Value{Kind: ValConst, Const: res}))
	}
	return out, nil
}

// comparisonOp is constComparison for one operator, two Integers answered
// without boxing.
func comparisonOp(op program.Operator) binaryOp {
	switch op {
	case program.OpLt:
		return func(_ *Context, l, r scalar) (scalar, error) {
			if a, b, ok := smallInts(l, r); ok {
				return boolScalar(a < b), nil
			}
			return compareScalars(op, l, r)
		}
	case program.OpLe:
		return func(_ *Context, l, r scalar) (scalar, error) {
			if a, b, ok := smallInts(l, r); ok {
				return boolScalar(a <= b), nil
			}
			return compareScalars(op, l, r)
		}
	case program.OpGt:
		return func(_ *Context, l, r scalar) (scalar, error) {
			if a, b, ok := smallInts(l, r); ok {
				return boolScalar(a > b), nil
			}
			return compareScalars(op, l, r)
		}
	case program.OpGe:
		return func(_ *Context, l, r scalar) (scalar, error) {
			if a, b, ok := smallInts(l, r); ok {
				return boolScalar(a >= b), nil
			}
			return compareScalars(op, l, r)
		}
	}
	return func(_ *Context, l, r scalar) (scalar, error) { return compareScalars(op, l, r) }
}

// compareScalars is constComparison over scalars.
func compareScalars(op program.Operator, l, r scalar) (scalar, error) {
	res, err := constComparison(op, l.semantic(), r.semantic())
	if err != nil {
		return scalar{}, err
	}
	return boolScalar(res), nil
}

// equalScalars is the evaluator's `==` over two scalar constants.
func equalScalars(l, r scalar) bool {
	return valueEqual(l.boxed(), r.boxed())
}

// identicalScalars is the evaluator's `===` over two scalar constants.
func identicalScalars(l, r scalar) bool {
	return valueIdentical(l.boxed(), r.boxed())
}

// unaryScalar is constUnary over a scalar.
func unaryScalar(op program.Operator, v scalar) (scalar, error) {
	res, err := constUnary(op, v.semantic())
	if err != nil {
		return scalar{}, err
	}
	return scalarResult(op, res)
}

// scalarTruth reads a Boolean operand, reporting any other scalar as the
// evaluator's boolOperand does.
func scalarTruth(what string, v scalar) (bool, error) {
	if v.Kind != semantics.ValBool {
		return boolOperand(what, v.boxed())
	}
	return v.truth(), nil
}

// constNode is a literal or a folded constant.
func constNode(v scalar) *cnode {
	n := &cnode{prefix: 1, infallible: true, leaf: true, isConst: true, constant: v}
	n.emit = func(precharged bool) compiledExpr {
		if precharged {
			return func(*Context, []scalar) (scalar, error) { return v, nil }
		}
		return func(ctx *Context, _ []scalar) (scalar, error) {
			if err := ctx.incrementStep(); err != nil {
				return scalar{}, err
			}
			return v, nil
		}
	}
	return n
}

// slotNode reads frame slot i: a parameter, or a body local its declaration
// has bound by the time the read runs.
func slotNode(i int) *cnode {
	n := &cnode{prefix: 1, infallible: true, leaf: true, slot: i}
	n.emit = func(precharged bool) compiledExpr {
		if precharged {
			return func(_ *Context, args []scalar) (scalar, error) { return args[i], nil }
		}
		return func(ctx *Context, args []scalar) (scalar, error) {
			if err := ctx.incrementStep(); err != nil {
				return scalar{}, err
			}
			return args[i], nil
		}
	}
	return n
}

// binaryNode evaluates both operands in order, then applies op; opInfallible
// says op itself cannot fail on any two scalars.
func binaryNode(kids []*cnode, op binaryOp, opInfallible bool) *cnode {
	l, r := kids[0], kids[1]
	n := &cnode{prefix: 1 + l.prefix, infallible: opInfallible && l.infallible && r.infallible}
	if l.infallible {
		n.prefix += r.prefix
	}
	n.emit = func(precharged bool) compiledExpr {
		var pre int64
		if !precharged {
			pre = n.prefix
		}
		if l.leaf && r.leaf {
			return leafPair(pre, l, r, op)
		}
		le, re := l.emit(true), r.emit(l.infallible)
		return func(ctx *Context, args []scalar) (scalar, error) {
			if err := ctx.chargeSteps(pre); err != nil {
				return scalar{}, err
			}
			lv, err := le(ctx, args)
			if err != nil {
				return scalar{}, err
			}
			rv, err := re(ctx, args)
			if err != nil {
				return scalar{}, err
			}
			return op(ctx, lv, rv)
		}
	}
	return n
}

// leafPair is a binary operator over two leaves, reading them in place.
func leafPair(pre int64, l, r *cnode, op binaryOp) compiledExpr {
	switch {
	case !l.isConst && r.isConst:
		i, c := l.slot, r.constant
		return func(ctx *Context, args []scalar) (scalar, error) {
			if err := ctx.chargeSteps(pre); err != nil {
				return scalar{}, err
			}
			return op(ctx, args[i], c)
		}
	case !l.isConst && !r.isConst:
		i, j := l.slot, r.slot
		return func(ctx *Context, args []scalar) (scalar, error) {
			if err := ctx.chargeSteps(pre); err != nil {
				return scalar{}, err
			}
			return op(ctx, args[i], args[j])
		}
	case l.isConst && !r.isConst:
		c, j := l.constant, r.slot
		return func(ctx *Context, args []scalar) (scalar, error) {
			if err := ctx.chargeSteps(pre); err != nil {
				return scalar{}, err
			}
			return op(ctx, c, args[j])
		}
	default:
		c, d := l.constant, r.constant
		return func(ctx *Context, _ []scalar) (scalar, error) {
			if err := ctx.chargeSteps(pre); err != nil {
				return scalar{}, err
			}
			return op(ctx, c, d)
		}
	}
}

func arithmeticNode(op program.Operator, kids []*cnode) *cnode {
	return binaryNode(kids, arithmeticOp(op), false)
}

func comparisonNode(op program.Operator, kids []*cnode) *cnode {
	return binaryNode(kids, comparisonOp(op), true)
}

func equalityNode(op program.Operator, kids []*cnode) *cnode {
	negate := op == program.OpNeq
	return binaryNode(kids, func(_ *Context, l, r scalar) (scalar, error) {
		return boolScalar(equalScalars(l, r) != negate), nil
	}, true)
}

func identityNode(op program.Operator, kids []*cnode) *cnode {
	negate := op == program.OpNeqEqEq
	return binaryNode(kids, func(_ *Context, l, r scalar) (scalar, error) {
		return boolScalar(identicalScalars(l, r) != negate), nil
	}, true)
}

// unaryNode applies `-`, `+` or `not` to its operand.
func unaryNode(op program.Operator, kids []*cnode) *cnode {
	k := kids[0]
	n := &cnode{prefix: 1 + k.prefix}
	n.emit = func(precharged bool) compiledExpr {
		var pre int64
		if !precharged {
			pre = n.prefix
		}
		ke := k.emit(true)
		return func(ctx *Context, args []scalar) (scalar, error) {
			if err := ctx.chargeSteps(pre); err != nil {
				return scalar{}, err
			}
			v, err := ke(ctx, args)
			if err != nil {
				return scalar{}, err
			}
			return unaryScalar(op, v)
		}
	}
	return n
}

// logicalNode is `and`, `or`, `xor` and `implies`, deciding on the left
// operand alone where the evaluator does.
func logicalNode(op program.Operator, kids []*cnode) *cnode {
	l, r := kids[0], kids[1]
	n := &cnode{prefix: 1 + l.prefix}
	leftWhat := fmt.Sprintf("left operand of '%s'", op)
	rightWhat := fmt.Sprintf("right operand of '%s'", op)
	var short func(l bool) (bool, bool)
	switch op {
	case program.OpAnd, program.OpConditionalAnd:
		short = func(l bool) (bool, bool) { return false, !l }
	case program.OpOr, program.OpConditionalOr:
		short = func(l bool) (bool, bool) { return true, l }
	case program.OpImplies:
		short = func(l bool) (bool, bool) { return true, !l }
	default:
		short = func(bool) (bool, bool) { return false, false }
	}
	combine := func(l, r bool) bool {
		switch op {
		case program.OpAnd, program.OpConditionalAnd:
			return l && r
		case program.OpOr, program.OpConditionalOr:
			return l || r
		case program.OpXor:
			return l != r
		default:
			return !l || r
		}
	}
	n.emit = func(precharged bool) compiledExpr {
		var pre int64
		if !precharged {
			pre = n.prefix
		}
		le, re := l.emit(true), r.emit(false)
		return func(ctx *Context, args []scalar) (scalar, error) {
			if err := ctx.chargeSteps(pre); err != nil {
				return scalar{}, err
			}
			lv, err := le(ctx, args)
			if err != nil {
				return scalar{}, err
			}
			lb, err := scalarTruth(leftWhat, lv)
			if err != nil {
				return scalar{}, err
			}
			if res, decided := short(lb); decided {
				return boolScalar(res), nil
			}
			rv, err := re(ctx, args)
			if err != nil {
				return scalar{}, err
			}
			rb, err := scalarTruth(rightWhat, rv)
			if err != nil {
				return scalar{}, err
			}
			return boolScalar(combine(lb, rb)), nil
		}
	}
	return n
}

// conditionalNode is `if c ? t else e`, evaluating one branch.
func conditionalNode(_ program.Operator, kids []*cnode) *cnode {
	c, t, e := kids[0], kids[1], kids[2]
	n := &cnode{prefix: 1 + c.prefix}
	n.emit = func(precharged bool) compiledExpr {
		var pre int64
		if !precharged {
			pre = n.prefix
		}
		ce, te, ee := c.emit(true), t.emit(false), e.emit(false)
		return func(ctx *Context, args []scalar) (scalar, error) {
			if err := ctx.chargeSteps(pre); err != nil {
				return scalar{}, err
			}
			cv, err := ce(ctx, args)
			if err != nil {
				return scalar{}, err
			}
			held, err := scalarTruth("condition of 'if'", cv)
			if err != nil {
				return scalar{}, err
			}
			if held {
				return te(ctx, args)
			}
			return ee(ctx, args)
		}
	}
	return n
}

// argumentPrefix folds the steps of the leading infallible arguments into one
// charge and says, per argument, whether its own steps are in it.
func argumentPrefix(args []*cnode) (prefix int64, precharged []bool) {
	prefix = 1
	precharged = make([]bool, len(args))
	fused := true
	for i, arg := range args {
		precharged[i] = fused
		if fused {
			prefix += arg.prefix
		}
		fused = fused && arg.infallible
	}
	return prefix, precharged
}

// emitArguments emits the argument closures, each charging its own steps
// unless the call's prefix already did.
func emitArguments(args []*cnode, precharged []bool) []compiledExpr {
	exprs := make([]compiledExpr, len(args))
	for i, arg := range args {
		exprs[i] = arg.emit(precharged[i])
	}
	return exprs
}

// callNode calls a compiled calc, evaluating args in source order into the
// slots they bind; bound marks the bound parameters, the callee defaults the rest.
func callNode(callee *compiledCalc, args []*cnode, slots []int, bound paramSet) *cnode {
	n := &cnode{}
	var precharged []bool
	n.prefix, precharged = argumentPrefix(args)
	positional := true
	for i, slot := range slots {
		positional = positional && slot == i
	}
	n.emit = func(precharged0 bool) compiledExpr {
		var pre int64
		if !precharged0 {
			pre = n.prefix
		}
		exprs := emitArguments(args, precharged)
		if positional && len(exprs) == 1 {
			arg := exprs[0]
			return func(ctx *Context, frame []scalar) (scalar, error) {
				if err := ctx.chargeSteps(pre); err != nil {
					return scalar{}, err
				}
				v, err := arg(ctx, frame)
				if err != nil {
					return scalar{}, err
				}
				base := len(ctx.scalarStack)
				ctx.scalarStack = append(ctx.scalarStack, v)
				res, err := callee.invoke(ctx, base, bound)
				ctx.scalarStack = ctx.scalarStack[:base]
				return res, err
			}
		}
		if positional {
			return func(ctx *Context, frame []scalar) (scalar, error) {
				if err := ctx.chargeSteps(pre); err != nil {
					return scalar{}, err
				}
				base := len(ctx.scalarStack)
				for _, arg := range exprs {
					v, err := arg(ctx, frame)
					if err != nil {
						ctx.scalarStack = ctx.scalarStack[:base]
						return scalar{}, err
					}
					ctx.scalarStack = append(ctx.scalarStack, v)
				}
				res, err := callee.invoke(ctx, base, bound)
				ctx.scalarStack = ctx.scalarStack[:base]
				return res, err
			}
		}
		// Named arguments land in their slots as they are evaluated, so the
		// parameters' slots are reserved before the first one runs.
		nParams := len(callee.params)
		return func(ctx *Context, frame []scalar) (scalar, error) {
			if err := ctx.chargeSteps(pre); err != nil {
				return scalar{}, err
			}
			base := ctx.reserveScalars(nParams)
			for i, arg := range exprs {
				v, err := arg(ctx, frame)
				if err != nil {
					ctx.scalarStack = ctx.scalarStack[:base]
					return scalar{}, err
				}
				ctx.scalarStack[base+slots[i]] = v
			}
			res, err := callee.invoke(ctx, base, bound)
			ctx.scalarStack = ctx.scalarStack[:base]
			return res, err
		}
	}
	return n
}

// reserveScalars pushes n slots on the scalar stack, to be written by slot,
// and answers the index of the first.
func (ctx *Context) reserveScalars(n int) int {
	base := len(ctx.scalarStack)
	ctx.scalarStack = slices.Grow(ctx.scalarStack, n)[:base+n]
	return base
}

// libraryArity bounds the parameters of a scalar library function the tier
// calls, so a call's arguments fit a fixed buffer.
const libraryArity = 4

// libraryCallNode calls a scalar library function: args evaluated in source
// order into slots, boxed for the very function the evaluator applies, unboxed back.
func libraryCallNode(fn *libraryFunction, args []*cnode, slots []int) *cnode {
	n := &cnode{}
	var precharged []bool
	n.prefix, precharged = argumentPrefix(args)
	nParams := len(fn.params)
	n.emit = func(precharged0 bool) compiledExpr {
		var pre int64
		if !precharged0 {
			pre = n.prefix
		}
		exprs := emitArguments(args, precharged)
		return func(ctx *Context, frame []scalar) (scalar, error) {
			if err := ctx.chargeSteps(pre); err != nil {
				return scalar{}, err
			}
			var got [libraryArity]scalar
			for i, arg := range exprs {
				v, err := arg(ctx, frame)
				if err != nil {
					return scalar{}, err
				}
				got[slots[i]] = v
			}
			values := ctx.libraryArgs(nParams)
			for i := range values {
				values[i] = got[i].boxed()
			}
			res, err := fn.apply(fn.name, ctx, values)
			if err != nil {
				return scalar{}, err
			}
			return scalarOfResult(fn.name, res)
		}
	}
	return n
}

// aggregateNode calls a collection builtin over its one scalar argument, which
// the builtin reads as the one-element sequence the evaluator makes of it.
func aggregateNode(name string, fn builtinFunc, arg *cnode) *cnode {
	n := &cnode{prefix: 1 + arg.prefix}
	n.emit = func(precharged bool) compiledExpr {
		var pre int64
		if !precharged {
			pre = n.prefix
		}
		arg := arg.emit(true)
		return func(ctx *Context, frame []scalar) (scalar, error) {
			if err := ctx.chargeSteps(pre); err != nil {
				return scalar{}, err
			}
			v, err := arg(ctx, frame)
			if err != nil {
				return scalar{}, err
			}
			values := ctx.libraryArgs(1)
			values[0] = v.boxed()
			ec := &ctx.libraryEval
			*ec = EvalContext{ctx: ctx}
			res, err := fn(ec, values)
			if err != nil {
				return scalar{}, err
			}
			return scalarOfResult(name, res)
		}
	}
	return n
}

// libraryArgs is the shared buffer of one library call's boxed arguments, filled
// only after the arguments are evaluated and free again once the call returns.
func (ctx *Context) libraryArgs(n int) []Value {
	if cap(ctx.libraryArgBuf) < n {
		ctx.libraryArgBuf = make([]Value, n)
	}
	return ctx.libraryArgBuf[:n]
}

// scalarOfResult unboxes a library function's result, which a function the
// tier calls keeps on the scalar lattice.
func scalarOfResult(name string, res Value) (scalar, error) {
	out, ok := scalarOf(soleElement(res))
	if !ok {
		return scalar{}, fmt.Errorf("compiled call of %s produced a non-scalar %s", name, DescribeValue(res))
	}
	return out, nil
}
