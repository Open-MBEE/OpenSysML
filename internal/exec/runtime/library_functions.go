package runtime

import (
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// errUnevaluableLibraryFunction is returned for a function library declaration
// this runtime has no representation for the values of. It names the function,
// so a model is told which declaration it is rather than answered wrongly.
var errUnevaluableLibraryFunction = errors.New("library function is not evaluable")

// errAmbiguousInvocation is returned for a call whose name denotes several
// declarations the arguments fit equally well, none more specific than the rest.
var errAmbiguousInvocation = errors.New("ambiguous invocation")

// libraryPi is the value of TrigFunctions::pi. The library fixes it by an
// invariant rather than a value (round(pi * 1E20) == 314159265358979323846.0),
// 21 significant digits, of which a Real carries the nearest float64.
const libraryPi = math.Pi

// libraryFunction is the built-in implementation of a function library
// declaration. Its name is the fully-qualified name dispatch matches, and its
// parameters carry the names and order the declared signature gives.
type libraryFunction struct {
	name string
	// params are the declared parameters in declared order: one declared [0..1]
	// binds null where a call omits it; an anonymous one is "" and binds by position only.
	params []declaredParam
	apply  libraryApply
	// unevaluable marks a declaration registered only to report why a call to
	// it cannot be computed.
	unevaluable bool
	// scalar marks a function whose result is a scalar whenever its arguments
	// are, which the compiled calc tier may call with unboxed arguments.
	scalar bool
}

// libraryApply computes one library function. It is passed the name it was
// dispatched under, so an implementation shared by several declarations reports
// the one the model called.
type libraryApply func(name string, ctx *Context, args []Value) (Value, error)

// writtenName is fqn as a model writes it: a segment that is no basic name, an
// operator or a keyword, in the quotes of an unrestricted name.
func writtenName(fqn string) string {
	parts := strings.Split(fqn, "::")
	for i, part := range parts {
		if !source.IsIdentifier(part) || source.IsKeywordIn(part, source.KindKerML) {
			parts[i] = source.UnrestrictedNameText(part)
		}
	}
	return strings.Join(parts, "::")
}

// libraryFunctions maps a function's fully-qualified name to its
// implementation. Dispatch is by the declaration a call resolves to, so a
// user-declared calc of the same local name resolves to itself and is never
// routed here.
var libraryFunctions = map[string]*libraryFunction{}

func init() {
	// RealFunctions (Kernel Function Library). `abs`, `max` and `min` take Real
	// parameters, so an Integer argument widens (ScalarValues declares
	// Integer :> Rational :> Real); `floor` and `round` return Integer.
	registerLibraryFunction("RealFunctions::sqrt", []string{"x"}, realUnary(math.Sqrt))
	registerOrderedFunction("RealFunctions::abs", []string{"x"}, realUnary(math.Abs))
	registerLibraryFunction("RealFunctions::floor", []string{"x"}, floorToInteger)
	registerLibraryFunction("RealFunctions::round", []string{"x"}, roundToInteger)
	registerOrderedFunction("RealFunctions::max", []string{"x", "y"}, realBinary(math.Max))
	registerOrderedFunction("RealFunctions::min", []string{"x", "y"}, realBinary(math.Min))

	// RationalFunctions declares the same three operations over Rational.
	registerOrderedFunction("RationalFunctions::abs", []string{"x"}, numericAbs)
	registerOrderedFunction("RationalFunctions::max", []string{"x", "y"}, numericExtremum(true))
	registerOrderedFunction("RationalFunctions::min", []string{"x", "y"}, numericExtremum(false))

	// NumericalFunctions declares them abstractly over NumericalValue, so the
	// result keeps the operands' kind: Integer arguments give an Integer.
	registerOrderedFunction("NumericalFunctions::abs", []string{"x"}, numericAbs)
	registerOrderedFunction("NumericalFunctions::max", []string{"x", "y"}, numericExtremum(true))
	registerOrderedFunction("NumericalFunctions::min", []string{"x", "y"}, numericExtremum(false))
	registerLibraryFunction("NumericalFunctions::isZero", []string{"x"}, isZero)
	registerLibraryFunction("NumericalFunctions::isUnit", []string{"x"}, isUnit)

	// IntegerFunctions and NaturalFunctions declare Integer parameters, so a
	// Real argument does not conform and is rejected rather than truncated.
	registerOrderedFunction("IntegerFunctions::abs", []string{"x"}, integerAbs, integerDomain)
	registerOrderedFunction("IntegerFunctions::max", []string{"x", "y"}, integerExtremum(true), integerDomain, integerDomain)
	registerOrderedFunction("IntegerFunctions::min", []string{"x", "y"}, integerExtremum(false), integerDomain, integerDomain)
	registerOrderedFunction("NaturalFunctions::max", []string{"x", "y"}, integerExtremum(true), naturalDomain, naturalDomain)
	registerOrderedFunction("NaturalFunctions::min", []string{"x", "y"}, integerExtremum(false), naturalDomain, naturalDomain)

	// TrigFunctions. The library names the angle `theta` and the inverse
	// functions `arcsin`/`arccos`/`arctan` over a `x` parameter; `tan` and `cot`
	// carry bodies there (sin/cos and cos/sin), which these compute directly.
	registerAngleFunction("TrigFunctions::sin", []string{"theta"}, realUnary(math.Sin))
	registerAngleFunction("TrigFunctions::cos", []string{"theta"}, realUnary(math.Cos))
	registerAngleFunction("TrigFunctions::tan", []string{"theta"}, realUnary(tanReal))
	registerAngleFunction("TrigFunctions::cot", []string{"theta"}, realUnary(cotReal))
	registerLibraryFunction("TrigFunctions::arcsin", []string{"x"}, realUnary(math.Asin))
	registerLibraryFunction("TrigFunctions::arccos", []string{"x"}, realUnary(math.Acos))
	registerLibraryFunction("TrigFunctions::arctan", []string{"x"}, realUnary(math.Atan))

	// `deg` and `rad` carry bodies in the library — theta * 180 / pi and
	// theta * pi / 180 — whose only unknown is TrigFunctions::pi, which the
	// feature-value seam below supplies. These compute the same conversion.
	registerLibraryFunction("TrigFunctions::deg", []string{"theta_rad"}, degreesFromRadians)
	registerLibraryFunction("TrigFunctions::rad", []string{"theta_deg"}, radiansFromDegrees)

	registerVectorFunctions()
	registerComplexFunctions()
	registerStringFunctions()
	registerConversionFunctions()
	registerGenericExtrema()
	registerOperatorFunctions()
	registerUnevaluableDeclarations()

	// OpenSysMLMathFunctions is the non-normative OpenSysML extension library
	// (OpenSysML Libraries/OpenSysMLMathFunctions.kerml),
	// which declares the exponential, logarithmic and two-argument arctangent
	// functions, the ceiling and the Integer quotient the OMG Kernel Function Library omits.
	registerLibraryFunction("OpenSysMLMathFunctions::exp", []string{"x"}, realUnary(math.Exp))
	registerLibraryFunction("OpenSysMLMathFunctions::ln", []string{"x"}, naturalLog, positiveReal)
	registerLibraryFunction("OpenSysMLMathFunctions::log", []string{"x", "base"}, logToBase, positiveReal, logarithmBase)
	registerLibraryFunction("OpenSysMLMathFunctions::atan2", []string{"y", "x"}, atan2Real)
	registerLibraryFunction("OpenSysMLMathFunctions::ceiling", []string{"x"}, ceilingToInteger)
	registerLibraryFunction("OpenSysMLMathFunctions::quotient", []string{"x", "y"}, integerQuotient, integerDomain, integerDomain)

	registerRandomFunctions()
}

// registerVectorFunctions registers VectorFunctions (Kernel Function Library).
// A vector is a ValVector, the NumericalVectorValue of its `elements`; a bare
// sequence of numbers is read as one where a vector is required, so the
// operator forms keep working over `(1, 2, 3)`.
// The abstract declarations over VectorValue and their Cartesian specializations
// compute alike over that representation, so both are registered.
func registerVectorFunctions() {
	registerValueFunction("VectorFunctions::isZeroVector", []string{"v"}, 1, vectorIsZero)
	registerValueFunction("VectorFunctions::isCartesianZeroVector", []string{"v"}, 1, cartesian(vectorIsZero))
	registerValueFunction("VectorFunctions::+", []string{"v", "w"}, 1, vectorAdd)
	registerValueFunction("VectorFunctions::cartesian+", []string{"v", "w"}, 1, cartesian(vectorAdd))
	registerValueFunction("VectorFunctions::-", []string{"v", "w"}, 1, vectorSubtract)
	registerValueFunction("VectorFunctions::cartesian-", []string{"v", "w"}, 1, cartesian(vectorSubtract))
	registerValueFunction("VectorFunctions::VectorOf", []string{"components"}, 1, vectorOf)
	registerValueFunction("VectorFunctions::CartesianVectorOf", []string{"components"}, 0, cartesianVectorOf)
	registerValueFunction("VectorFunctions::CartesianThreeVectorOf", []string{"components"}, 1, cartesianThreeVectorOf)
	registerValueFunction("VectorFunctions::inner", []string{"v", "w"}, 2, vectorInner)
	registerValueFunction("VectorFunctions::cartesianInner", []string{"v", "w"}, 2, cartesian(vectorInner))
	registerValueFunction("VectorFunctions::norm", []string{"v"}, 1, vectorNorm)
	registerValueFunction("VectorFunctions::cartesianNorm", []string{"v"}, 1, cartesian(vectorNorm))
	registerValueFunction("VectorFunctions::angle", []string{"v", "w"}, 2, vectorAngle)
	registerValueFunction("VectorFunctions::cartesianAngle", []string{"v", "w"}, 2, cartesian(vectorAngle))

	// scalarVectorMult takes the scalar first and vectorScalarMult the vector,
	// and the library aliases '*' for the former.
	registerValueFunction("VectorFunctions::scalarVectorMult", []string{"x", "v"}, 2, scalarVectorMult)
	registerValueFunction("VectorFunctions::*", []string{"x", "v"}, 2, scalarVectorMult)
	registerValueFunction("VectorFunctions::cartesianScalarVectorMult", []string{"x", "v"}, 2, cartesian(scalarVectorMult))
	registerValueFunction("VectorFunctions::vectorScalarMult", []string{"v", "x"}, 2, vectorScalarMult)
	registerValueFunction("VectorFunctions::cartesianVectorScalarMult", []string{"v", "x"}, 2, cartesian(vectorScalarMult))
	registerValueFunction("VectorFunctions::vectorScalarDiv", []string{"v", "x"}, 2, vectorScalarDiv)

	registerDeclaredFunction("VectorFunctions::sum0", []declaredParam{optionalParam("coll"), param("zero")}, vectorSum0)
	registerValueFunction("VectorFunctions::sum", []string{"coll"}, 0, vectorSum)
}

// registerComplexFunctions registers ComplexFunctions (Kernel Function Library).
// A Complex is one ValComplex value, and a Real is a Complex with a zero
// imaginary part (ScalarValues declares Real :> Complex), so both bind to a
// Complex parameter.
func registerComplexFunctions() {
	registerValueFunction("ComplexFunctions::rect", []string{"re", "im"}, 2, complexRect)
	registerValueFunction("ComplexFunctions::polar", []string{"abs", "arg"}, 2, complexPolar)
	registerScalarResultFunction("ComplexFunctions::re", []string{"x"}, complexRealPart)
	registerScalarResultFunction("ComplexFunctions::im", []string{"x"}, complexImagPart)
	registerScalarResultFunction("ComplexFunctions::isZero", []string{"x"}, complexIsZero)
	registerScalarResultFunction("ComplexFunctions::isUnit", []string{"x"}, complexIsUnit)
	registerScalarResultFunction("ComplexFunctions::abs", []string{"x"}, complexModulus)
	registerScalarResultFunction("ComplexFunctions::arg", []string{"x"}, complexArgument)
	registerValueFunction("ComplexFunctions::+", []string{"x", "y"}, 1, complexAdd)
	registerValueFunction("ComplexFunctions::-", []string{"x", "y"}, 1, complexSubtract)
	registerValueFunction("ComplexFunctions::*", []string{"x", "y"}, 2, complexMultiply)
	registerValueFunction("ComplexFunctions::/", []string{"x", "y"}, 2, complexDivide)
	registerValueFunction("ComplexFunctions::**", []string{"x", "y"}, 2, complexPower)
	registerValueFunction("ComplexFunctions::^", []string{"x", "y"}, 2, complexPower)
	registerValueFunction("ComplexFunctions::==", []string{"x", "y"}, 0, complexEquals)

	registerValueFunction("ComplexFunctions::sum", []string{"collection"}, 0, complexSum)
	registerValueFunction("ComplexFunctions::product", []string{"collection"}, 0, complexProduct)

	// The two string conversions of a Complex: the library defines no notation
	// for one, and inventing a rendering would make ToComplex(ToString(x)) a
	// value nothing else in the library agrees on.
	registerUnevaluable("ComplexFunctions::ToString", []declaredParam{param("x")},
		"no string notation for a Complex value is defined")
	registerUnevaluable("ComplexFunctions::ToComplex", []declaredParam{param("x")},
		"no string notation for a Complex value is defined")
}

// registerStringFunctions registers every function StringFunctions declares:
// '+', the four comparisons, '==', Length, Substring and ToString.
func registerStringFunctions() {
	registerValueFunction("StringFunctions::+", []string{"x", "y"}, 2, stringConcat)
	registerValueFunction("StringFunctions::Length", []string{"x"}, 1, stringLength)
	registerValueFunction("StringFunctions::Substring", []string{"x", "lower", "upper"}, 3, stringSubstring)
	registerValueFunction("StringFunctions::<", []string{"x", "y"}, 2, stringOrdering(program.OpLt))
	registerValueFunction("StringFunctions::>", []string{"x", "y"}, 2, stringOrdering(program.OpGt))
	registerValueFunction("StringFunctions::<=", []string{"x", "y"}, 2, stringOrdering(program.OpLe))
	registerValueFunction("StringFunctions::>=", []string{"x", "y"}, 2, stringOrdering(program.OpGe))
	registerValueFunction("StringFunctions::==", []string{"x", "y"}, 0, stringEquals)
	registerValueFunction("StringFunctions::ToString", []string{"x"}, 1, stringToString)
}

// registerLibraryFunction adds one implementation over scalar numeric
// arguments, which is what most of the numeric library declares, under the
// domain each parameter puts on its argument by itself.
func registerLibraryFunction(name string, params []string, apply func([]semantics.Value) (semantics.Value, error), domains ...scalarDomain) {
	registerContextFunction(name, params, pureScalars(apply), domains...)
}

// registerOrderedFunction is registerLibraryFunction for `abs`, `max` and `min`,
// which the ordering of the unbounded `*` answers as well as a number does.
func registerOrderedFunction(name string, params []string, apply func([]semantics.Value) (semantics.Value, error), domains ...scalarDomain) {
	finite := numericScalars(params, pureScalars(apply), domains)
	registerValueFunction(name, params, len(params), orderedOverUnbounded(finite, strings.HasSuffix(name, "::min")))
	libraryFunctions[name].scalar = true
	undeterminedAware[name] = true
}

// orderedOverUnbounded extends finite (an `abs`, `max` or `min`) to `*` above and `-*` below every number:
// either's absolute value is `*`, an extremum the infinity or the number as finite alone holds it.
func orderedOverUnbounded(finite libraryApply, least bool) libraryApply {
	infinite := func(arg Value) bool { return isInfinity(soleElement(arg)) }
	return func(name string, ctx *Context, args []Value) (Value, error) {
		switch {
		case len(args) == 1 && infinite(args[0]):
			return Value{Kind: ValConst, Const: semantics.PositiveInfinity()}, nil
		case len(args) == 2 && (infinite(args[0]) || infinite(args[1])):
		default:
			// A call without an infinity is finite's, as is the check of the other operand's domain.
			return finite(name, ctx, args)
		}
		x, y := soleElement(args[0]), soleElement(args[1])
		for _, operand := range []Value{x, y} {
			// `-*` is an Integer and no Natural (KerML 9.3.2.2.3, 9.3.2.2.4).
			if strings.HasPrefix(name, "NaturalFunctions::") && isInfinity(operand) && operand.Const.IsNegativeInfinity() {
				return Value{}, fmt.Errorf("%w: function %s requires Natural arguments, got -*", ErrTypeMismatch, name)
			}
		}
		if infinite(args[0]) && infinite(args[1]) {
			if (x.Const.Sign() < y.Const.Sign()) == least {
				return x, nil
			}
			return y, nil
		}
		infinity, other := x, args[1]
		if infinite(args[1]) {
			infinity, other = y, args[0]
		}
		held, err := finite(name, ctx, []Value{other, other})
		if err != nil || infinity.Const.IsNegativeInfinity() != least {
			return held, err
		}
		return infinity, nil
	}
}

// infinityLimits is a scalar function's limit at an infinite argument, computed over the IEEE infinities,
// which are exact for these; a function absent here has no value at an infinity (a sine, a gcd).
var infinityLimits = map[string]func(args []float64) float64{
	"RealFunctions::sqrt":             func(a []float64) float64 { return math.Sqrt(a[0]) },
	"RealFunctions::floor":            func(a []float64) float64 { return a[0] },
	"RealFunctions::round":            func(a []float64) float64 { return a[0] },
	"RationalFunctions::floor":        func(a []float64) float64 { return a[0] },
	"RationalFunctions::round":        func(a []float64) float64 { return a[0] },
	"OpenSysMLMathFunctions::ceiling": func(a []float64) float64 { return a[0] },
	"OpenSysMLMathFunctions::exp":     func(a []float64) float64 { return math.Exp(a[0]) },
	"OpenSysMLMathFunctions::ln":      func(a []float64) float64 { return math.Log(a[0]) },
	"OpenSysMLMathFunctions::log":     func(a []float64) float64 { return math.Log(a[0]) / math.Log(a[1]) },
	"OpenSysMLMathFunctions::atan2": func(a []float64) float64 {
		// math.Atan2 answers a quarter turn's half for two infinities, where no limit exists.
		if math.IsInf(a[0], 0) && math.IsInf(a[1], 0) {
			return math.NaN()
		}
		return math.Atan2(a[0], a[1])
	},
	"TrigFunctions::arctan": func(a []float64) float64 { return math.Atan(a[0]) },
	"TrigFunctions::deg":    func(a []float64) float64 { return a[0] },
	"TrigFunctions::rad":    func(a []float64) float64 { return a[0] },
}

// limitAtInfinity answers scalar function name where a value is an infinity: an infinite limit is that
// infinity, a finite one a Real, and no limit ErrArithmeticDomain. No infinity is zero or one.
func limitAtInfinity(name string, values []semantics.Value) (semantics.Value, error) {
	switch name {
	case "NumericalFunctions::isZero", "NumericalFunctions::isUnit":
		return semantics.Value{Kind: semantics.ValBool}, nil
	case "RationalFunctions::rat":
		// rat(numer, denum) is numer / denum, over an infinity as over an Integer.
		return semantics.InfinityArith(lower.OperatorKindOf(program.OpDiv), values[0], values[1])
	case "OpenSysMLMathFunctions::quotient":
		// The quotient truncated toward zero: an infinity is whole, a vanishing one zero.
		q, err := semantics.InfinityArith(lower.OperatorKindOf(program.OpDiv), values[0], values[1])
		if err != nil || q.IsInfinite() {
			return q, err
		}
		return semantics.IntValue(0), nil
	}
	undefined := func() (semantics.Value, error) {
		shown := make([]string, len(values))
		for i, v := range values {
			shown[i] = semantics.FormatConst(v)
		}
		return semantics.Value{}, fmt.Errorf("%w: function %s is undefined at (%s)",
			semantics.ErrArithmeticDomain, name, strings.Join(shown, ", "))
	}
	limit, ok := infinityLimits[name]
	if !ok {
		return undefined()
	}
	args := make([]float64, len(values))
	for i, v := range values {
		if v.IsInfinite() {
			args[i] = math.Inf(v.Sign())
		} else {
			args[i] = asReal(v)
		}
	}
	switch res := limit(args); {
	case math.IsNaN(res):
		return undefined()
	case math.IsInf(res, 1):
		return semantics.PositiveInfinity(), nil
	case math.IsInf(res, -1):
		return semantics.NegativeInfinity(), nil
	default:
		return semantics.Value{Kind: semantics.ValReal, Real: res}, nil
	}
}

// pureScalars lifts an implementation over its arguments alone to a contextApply.
func pureScalars(apply func([]semantics.Value) (semantics.Value, error)) contextApply {
	return func(_ *Context, _ string, values []semantics.Value) (semantics.Value, error) {
		return apply(values)
	}
}

// registerContextFunction is registerLibraryFunction for an implementation that
// reads the run it is called in — a random draw from its modeled stream.
func registerContextFunction(name string, params []string, apply contextApply, domains ...scalarDomain) {
	registerValueFunction(name, params, len(params), numericScalars(params, apply, domains))
	libraryFunctions[name].scalar = true
	undeterminedAware[name] = true
}

// registerScalarResultFunction adds an implementation whose result is always a scalar
// (Real or Boolean), so the compiled tier may call it where a scalar argument selects it.
func registerScalarResultFunction(name string, params []string, apply libraryApply) {
	registerValueFunction(name, params, len(params), apply)
	libraryFunctions[name].scalar = true
}

// registerValueFunction adds one implementation over runtime values, for the
// declarations whose parameters or results are not scalars: a vector, a Complex,
// or a parameter the signature declares [0..1]. The first required parameters
// are declared [1]; the rest [0..1].
func registerValueFunction(name string, params []string, required int, apply libraryApply) {
	declared := make([]declaredParam, len(params))
	for i, p := range params {
		declared[i] = declaredParam{name: p, optional: i >= required}
	}
	registerDeclaredFunction(name, declared, apply)
}

// registerDeclaredFunction adds one implementation under the signature the
// library declares, parameter by parameter.
func registerDeclaredFunction(name string, params []declaredParam, apply libraryApply) {
	libraryFunctions[name] = &libraryFunction{name: name, params: params, apply: apply}
}

// registerUnevaluable registers a declaration this runtime cannot evaluate, so
// that a call to it is reported by name with the reason rather than resolving to
// a library body that computes something else or to no declaration at all.
func registerUnevaluable(name string, params []declaredParam, reason string) {
	registerDeclaredFunction(name, params, func(called string, _ *Context, _ []Value) (Value, error) {
		return Value{}, fmt.Errorf("%w: %s: %s", errUnevaluableLibraryFunction, called, reason)
	})
	libraryFunctions[name].unevaluable = true
}

// scalarDomain is the condition one scalar numeric parameter puts on its argument
// by itself, which every determined argument meets before the function applies.
type scalarDomain func(x semantics.Value) error

// contextApply computes one scalar numeric function in the run calling it, under
// the name it was dispatched by.
type contextApply func(ctx *Context, name string, values []semantics.Value) (semantics.Value, error)

// numericScalars adapts an implementation over scalar numeric values: every
// parameter of such a declaration is one number, so a collection of several, a
// string, an instance or a quantity does not conform to it. An argument the
// model leaves open leaves the result open once the determined ones conform.
func numericScalars(params []string, apply contextApply, domains []scalarDomain) libraryApply {
	return func(name string, ctx *Context, args []Value) (Value, error) {
		values := make([]semantics.Value, len(args))
		infinite := false
		for i, arg := range args {
			if u := arg.Undetermined(); u != nil {
				if err := openScalar(name, parameterLabel(params, i), u); err != nil {
					return Value{}, err
				}
				if !ctx.openOperandAdmits(arg, numericalValueTypeFQN) {
					return Value{}, fmt.Errorf(
						"%w: function %s parameter %s requires a numeric value, got %s",
						ErrTypeMismatch, name, parameterLabel(params, i), ctx.describeOpenOperand(arg),
					)
				}
				continue
			}
			arg = soleElement(arg)
			if isInfinity(arg) {
				values[i], infinite = arg.Const, true
				continue
			}
			if arg.Kind != ValConst || !arg.Const.IsNumeric() {
				return Value{}, fmt.Errorf(
					"%w: function %s parameter %s requires a numeric value, got %s",
					ErrTypeMismatch, name, parameterLabel(params, i), DescribeValue(arg),
				)
			}
			if strings.HasPrefix(name, "RationalFunctions::") {
				arg.Const = arg.Const.ComparisonValue()
			}
			if i < len(domains) && domains[i] != nil {
				if err := domains[i](arg.Const); err != nil {
					return Value{}, fmt.Errorf("function %s: %w", name, err)
				}
			}
			values[i] = arg.Const
		}
		if val, open := ctx.openInvocation(name, args...); open {
			return val, nil
		}
		if infinite {
			result, err := limitAtInfinity(name, values)
			return Value{Kind: ValConst, Const: result}, err
		}
		result, err := apply(ctx, name, values)
		if err != nil {
			return Value{}, fmt.Errorf("function %s: %w", name, err)
		}
		return Value{Kind: ValConst, Const: result}, nil
	}
}

// libraryFunctionByName returns the implementation of the function with that
// fully-qualified name.
func libraryFunctionByName(fqn string) (*libraryFunction, bool) {
	fn, ok := libraryFunctions[fqn]
	return fn, ok
}

// LibraryFunctionParams is the declared parameter names of the library function
// fqn in declared order, an anonymous parameter as "".
func LibraryFunctionParams(fqn string) (params []string, ok bool) {
	fn, ok := libraryFunctions[fqn]
	if !ok {
		return nil, false
	}
	return fn.paramNames(), true
}

// paramNames lists the declared parameter names in declared order.
func (fn *libraryFunction) paramNames() []string {
	names := make([]string, len(fn.params))
	for i, p := range fn.params {
		names[i] = p.name
	}
	return names
}

// hasOptional reports whether any parameter may be omitted.
func (fn *libraryFunction) hasOptional() bool {
	return slices.ContainsFunc(fn.params, func(p declaredParam) bool { return p.optional })
}

// leastPositional is the fewest positional arguments that bind every required
// parameter: one past the last of them.
func (fn *libraryFunction) leastPositional() int {
	for i := len(fn.params) - 1; i >= 0; i-- {
		if !fn.params[i].optional {
			return i + 1
		}
	}
	return 0
}

// libraryFunctionFor answers the implementation of a library-declared scalar
// function; a calc the model declares under the same name is never answered here.
func (ctx *Context) libraryFunctionFor(sym *symbols.Symbol) (*libraryFunction, bool) {
	if sym == nil || !isCalcSymbol(sym) || !ctx.libraryDeclared(sym) {
		return nil, false
	}
	fn, ok := libraryFunctions[ctx.QualifiedName(sym)]
	return fn, ok
}

// libraryDeclared reports whether sym was declared by one of the library
// documents rather than by the model under evaluation.
func (ctx *Context) libraryDeclared(sym *symbols.Symbol) bool {
	if ctx == nil || ctx.model.resolver == nil {
		return false
	}
	idx := ctx.model.resolver.Index()
	return idx != nil && idx.Library(sym)
}

// frameDeclared reports a library declaration the runtime realizes rather than
// executes as written: the semantic libraries, and a calc it implements natively.
func (ctx *Context) frameDeclared(sym *symbols.Symbol) bool {
	if ctx == nil || ctx.model.resolver == nil || ctx.model.resolver.Index() == nil {
		return false
	}
	tier := ctx.model.resolver.Index().LibraryTier(sym)
	if !tier.Library() {
		return false
	}
	if tier.Semantic() {
		return true
	}
	if _, ok := ctx.builtinFor(sym); ok {
		return true
	}
	_, ok := ctx.libraryFunctionFor(sym)
	return ok
}

// libraryLoaded reports whether any bundled library document is loaded.
func (ctx *Context) libraryLoaded() bool {
	if ctx == nil || ctx.model.resolver == nil || ctx.model.resolver.Index() == nil {
		return false
	}
	return ctx.model.resolver.Index().HasLibrary()
}

// librarySymbol is the declaration the bundled library makes under fqn, nil
// where it is not loaded.
func (ctx *Context) librarySymbol(fqn string) *symbols.Symbol {
	if ctx == nil || ctx.model.resolver == nil || ctx.model.resolver.Index() == nil {
		return nil
	}
	if sym, ok := ctx.model.librarySymbols[fqn]; ok {
		return sym
	}
	var found *symbols.Symbol
	for _, sym := range ctx.model.resolver.Index().LookupLibrary(fqn) {
		if ctx.libraryDeclared(sym) {
			found = sym
			break
		}
	}
	ctx.model.librarySymbols[fqn] = found
	return found
}

// written is the function's name as a model writes it, which it reports itself by.
func (fn *libraryFunction) written() string { return writtenName(fn.name) }

// invoke binds args to the declared parameters and applies the function,
// recording the trace events a calc invocation records so a built-in function
// appears in a trace like any other invocation.
func (fn *libraryFunction) invoke(ctx *Context, args calcArgs) (Value, error) {
	if ctx.trace != nil {
		ctx.trace.recordCalcEnter(fn.name)
	}
	result, err := fn.bindAndApply(ctx, args)
	if ctx.trace != nil {
		if err != nil {
			ctx.trace.recordCalcExitError(fn.name, err)
		} else {
			ctx.trace.recordCalcExit(fn.name, result)
		}
	}
	return result, err
}

// bindAndApply resolves each declared parameter to an argument and applies the
// function. A parameter the signature declares [1] must be given an argument; a
// parameter it declares [0..1] binds null where the call omits it, which is how
// the library's own one-argument `'+'` and `'-'` are called. Positional
// arguments fill the parameters in order, so they must reach the last required one.
func (fn *libraryFunction) bindAndApply(ctx *Context, args calcArgs) (Value, error) {
	if len(args.positional) > 0 && len(args.named) > 0 {
		return Value{}, fmt.Errorf("%w: function %s takes either positional or named arguments", errCalcArity, fn.written())
	}
	if len(args.named) > 0 {
		if err := fn.checkNamedArguments(args); err != nil {
			return Value{}, err
		}
	} else if given := len(args.positional); given < fn.leastPositional() || given > len(fn.params) {
		return Value{}, fmt.Errorf(
			"%w: function %s takes %s argument(s), got %d",
			errCalcArity, fn.written(), fn.arity(), given,
		)
	}

	values := make([]Value, len(fn.params))
	for i, param := range fn.params {
		arg, err := fn.argumentFor(i, param, args)
		if err != nil {
			return Value{}, err
		}
		values[i] = arg
		if ctx.trace != nil {
			label := param.name
			if label == "" {
				label = fn.parameterLabel(i)
			}
			ctx.trace.recordCalcBind(label, arg, "argument")
		}
	}
	if val, open, err := ctx.undeterminedInvocation(fn.name, values); open {
		return val, err
	}
	return fn.apply(fn.written(), ctx, values)
}

// checkNamedArguments rejects an argument named for a parameter the signature
// does not declare, which an omitted optional parameter would otherwise absorb.
func (fn *libraryFunction) checkNamedArguments(args calcArgs) error {
	unknown := make([]string, 0, len(args.named))
	for name := range args.named {
		if name == "" || !slices.Contains(fn.paramNames(), name) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	slices.Sort(unknown)
	return fmt.Errorf(
		"%w: function %s has no input parameter %q (expected %s)",
		errUnknownParameter, fn.written(), unknown[0], fn.parameterList(),
	)
}

// parameterList renders the declared parameters for an error message.
func (fn *libraryFunction) parameterList() string {
	labels := make([]string, len(fn.params))
	for i := range fn.params {
		labels[i] = fn.parameterLabel(i)
	}
	return strings.Join(labels, ", ")
}

// parameterLabel names the i-th parameter in a diagnostic: its declared name
// quoted, or its position (`#2`) when it is anonymous.
func (fn *libraryFunction) parameterLabel(i int) string {
	return parameterLabel(fn.paramNames(), i)
}

// parameterLabel is libraryFunction.parameterLabel over a list of parameter names.
func parameterLabel(params []string, i int) string {
	if params[i] == "" {
		return positionLabel(i)
	}
	return fmt.Sprintf("%q", params[i])
}

// positionLabel names the anonymous parameter at 0-based index i by its position.
func positionLabel(i int) string {
	return fmt.Sprintf("#%d", i+1)
}

// argumentFor returns the argument bound to the i-th declared parameter: the
// positional argument in that place, the named argument the library's own
// parameter name matches, or null for an omitted [0..1] parameter. An anonymous
// parameter has no name to match, so a named call cannot bind it.
func (fn *libraryFunction) argumentFor(i int, param declaredParam, args calcArgs) (Value, error) {
	if len(args.named) > 0 {
		if bound, ok := args.named[param.name]; ok && param.name != "" {
			return bound, nil
		}
		if !param.optional {
			if param.name == "" {
				return Value{}, fmt.Errorf(
					"%w: function %s parameter %s is anonymous and binds only by position",
					errUnknownParameter, fn.name, fn.parameterLabel(i),
				)
			}
			return Value{}, fmt.Errorf(
				"%w: function %s is called without an argument for parameter %q",
				errCalcArity, fn.written(), param.name,
			)
		}
		return nullValue(), nil
	}
	if i < len(args.positional) {
		return args.positional[i], nil
	}
	return nullValue(), nil
}

// arity reports the positional argument count the signature accepts, as one
// number or as the range a trailing optional parameter opens.
func (fn *libraryFunction) arity() string {
	least := fn.leastPositional()
	if least == len(fn.params) {
		return fmt.Sprintf("%d", least)
	}
	return fmt.Sprintf("%d..%d", least, len(fn.params))
}

// realUnary adapts a one-argument function over the reals: the argument widens
// to Real and the result is a Real, which is what every such library
// declaration returns.
func realUnary(f func(float64) float64) func([]semantics.Value) (semantics.Value, error) {
	return func(args []semantics.Value) (semantics.Value, error) {
		x := asReal(args[0])
		res, err := semantics.RealResult(f(x))
		if err != nil {
			return semantics.Value{}, fmt.Errorf("%w (argument %v)", err, x)
		}
		return res, nil
	}
}

// realBinary adapts a two-argument function over the reals.
func realBinary(f func(a, b float64) float64) func([]semantics.Value) (semantics.Value, error) {
	return func(args []semantics.Value) (semantics.Value, error) {
		x, y := asReal(args[0]), asReal(args[1])
		res, err := semantics.RealResult(f(x, y))
		if err != nil {
			return semantics.Value{}, fmt.Errorf("%w (arguments %v, %v)", err, x, y)
		}
		return res, nil
	}
}

// tanReal is sin/cos, the ratio TrigFunctions::tan declares as its body. A zero
// cosine has no tangent and yields an infinity, which realResult reports.
func tanReal(theta float64) float64 { return math.Sin(theta) / math.Cos(theta) }

// cotReal is cos/sin, the ratio TrigFunctions::cot declares as its body.
func cotReal(theta float64) float64 { return math.Cos(theta) / math.Sin(theta) }

// naturalLog is OpenSysMLMathFunctions::ln over the positive argument positiveReal admits.
func naturalLog(args []semantics.Value) (semantics.Value, error) {
	return semantics.RealResult(math.Log(asReal(args[0])))
}

// positiveReal is the domain of a logarithm's argument: zero and a negative have
// no Real logarithm, so both are reported rather than returned as an infinity or a NaN.
func positiveReal(v semantics.Value) error {
	if x := asReal(v); x <= 0 {
		return fmt.Errorf("%w: the logarithm of %v is not a Real (requires x > 0.0)", semantics.ErrArithmeticDomain, x)
	}
	return nil
}

// logarithmBase is the domain of a logarithm's base: positive, and not 1.0,
// every power of which is 1.0.
func logarithmBase(v semantics.Value) error {
	switch base := asReal(v); {
	case base <= 0:
		return fmt.Errorf("%w: base %v has no logarithm (requires base > 0.0)", semantics.ErrArithmeticDomain, base)
	case base == 1:
		return fmt.Errorf("%w: base 1.0 has no logarithm", semantics.ErrArithmeticDomain)
	}
	return nil
}

// logToBase is OpenSysMLMathFunctions::log, the logarithm of x to the given
// base, computed as ln(x)/ln(base) over the arguments positiveReal and
// logarithmBase admit.
func logToBase(args []semantics.Value) (semantics.Value, error) {
	x, base := asReal(args[0]), asReal(args[1])
	// Base 10 and base 2 have their own library functions, which are exact where
	// the ratio of logarithms is not: log10(1000.0) is 3.0, ln(1000.0)/ln(10.0)
	// is 2.9999999999999996.
	switch base {
	case 10:
		return semantics.RealResult(math.Log10(x))
	case 2:
		return semantics.RealResult(math.Log2(x))
	}
	return semantics.RealResult(math.Log(x) / math.Log(base))
}

// atan2Real is OpenSysMLMathFunctions::atan2, the angle to the point (x, y)
// with the parameters ordered y then x as math.Atan2 orders them. The origin has
// no angle, which math.Atan2 answers 0 for, so it is reported instead.
func atan2Real(args []semantics.Value) (semantics.Value, error) {
	y, x := asReal(args[0]), asReal(args[1])
	if y == 0 && x == 0 {
		return semantics.Value{}, fmt.Errorf("%w: atan2(0.0, 0.0) has no angle", semantics.ErrArithmeticDomain)
	}
	return semantics.RealResult(math.Atan2(y, x))
}

// floorToInteger is RealFunctions::floor and RationalFunctions::floor, which
// return Integer; an exact argument is floored exactly.
func floorToInteger(args []semantics.Value) (semantics.Value, error) {
	if args[0].IsExact() {
		return semantics.RatFloor(args[0]), nil
	}
	return integerResult(math.Floor(asReal(args[0])))
}

// ceilingToInteger is OpenSysMLMathFunctions::ceiling, which returns Integer.
func ceilingToInteger(args []semantics.Value) (semantics.Value, error) {
	if args[0].IsExact() {
		return semantics.IntNeg(semantics.RatFloor(semantics.RatNeg(args[0]))), nil
	}
	return integerResult(math.Ceil(asReal(args[0])))
}

// roundToInteger is RealFunctions::round and RationalFunctions::round, which
// return Integer. Halves round away from zero, as math.Round does.
func roundToInteger(args []semantics.Value) (semantics.Value, error) {
	if args[0].IsExact() {
		return semantics.RatRound(args[0]), nil
	}
	return integerResult(math.Round(asReal(args[0])))
}

// numericAbs is the kind-preserving absolute value NumericalFunctions declares
// over NumericalValue: an Integer argument gives an Integer, a Rational a Rational.
func numericAbs(args []semantics.Value) (semantics.Value, error) {
	if args[0].IsExact() {
		return semantics.RatAbs(args[0]), nil
	}
	return semantics.RealResult(math.Abs(args[0].Real))
}

// integerAbs is the absolute value over the Integer integerDomain admits, which
// IntegerFunctions declares as returning Natural.
func integerAbs(args []semantics.Value) (semantics.Value, error) {
	return semantics.IntAbs(args[0]), nil
}

// numericExtremum is the kind-preserving max (larger=true) or min that
// NumericalFunctions declares over NumericalValue: two Integer arguments give
// an Integer, a mixed pair a Real.
func numericExtremum(larger bool) func([]semantics.Value) (semantics.Value, error) {
	return func(args []semantics.Value) (semantics.Value, error) {
		if args[0].Kind == semantics.ValInt && args[1].Kind == semantics.ValInt {
			return integerExtremum(larger)(args)
		}
		if args[0].IsExact() && args[1].IsExact() {
			if order := semantics.CompareRat(args[0], args[1]); (larger && order >= 0) || (!larger && order <= 0) {
				return semantics.RatOf(args[0]), nil
			}
			return semantics.RatOf(args[1]), nil
		}
		if args[0].IsExact() != args[1].IsExact() {
			exact, real := args[0], args[1]
			if !exact.IsExact() {
				exact, real = args[1], args[0]
			}
			if !math.IsNaN(real.Real) {
				cmp := semantics.CompareReal(exact, real.Real)
				if cmp == 0 || (larger && cmp > 0) || (!larger && cmp < 0) {
					return semantics.RatOf(exact), nil
				}
				return semantics.RealResult(real.Real)
			}
		}
		return semantics.RealResult(pickReal(larger, asReal(args[0]), asReal(args[1])))
	}
}

// integerExtremum is max/min over the Integer (or Natural) arguments the
// parameters' domains admit.
func integerExtremum(larger bool) func([]semantics.Value) (semantics.Value, error) {
	return func(args []semantics.Value) (semantics.Value, error) {
		order := semantics.CompareInt(args[0], args[1])
		if (larger && order > 0) || (!larger && order < 0) {
			return args[0], nil
		}
		return args[1], nil
	}
}

// integerQuotient is OpenSysMLMathFunctions::quotient, the exact ratio of two
// Integers truncated toward zero.
func integerQuotient(args []semantics.Value) (semantics.Value, error) {
	q, ok := semantics.IntDivTrunc(args[0], args[1])
	if !ok {
		return semantics.Value{}, ErrDivisionByZero
	}
	return q, nil
}

// integerDomain is the domain of an Integer parameter: a Real does not conform.
func integerDomain(v semantics.Value) error {
	_, err := asInteger(v)
	return err
}

// naturalDomain is the domain of a Natural parameter: an Integer that is not negative.
func naturalDomain(v semantics.Value) error {
	x, err := asInteger(v)
	if err != nil {
		return err
	}
	if x.IntSign() < 0 {
		return fmt.Errorf("%w: requires Natural arguments, got %s", ErrTypeMismatch, x.FormatInt())
	}
	return nil
}

// isZero and isUnit are the NumericalFunctions predicates the library's sum0
// and product1 assert on their identity element.
func isZero(args []semantics.Value) (semantics.Value, error) {
	return semantics.Value{Kind: semantics.ValBool, Bool: numberEquals(args[0], 0)}, nil
}

func isUnit(args []semantics.Value) (semantics.Value, error) {
	return semantics.Value{Kind: semantics.ValBool, Bool: numberEquals(args[0], 1)}, nil
}

// numberEquals reports whether the number x is n, an exact x compared exactly.
func numberEquals(x semantics.Value, n int64) bool {
	if x.IsExact() {
		return semantics.CompareRat(x, semantics.IntValue(n)) == 0
	}
	return asReal(x) == float64(n)
}

// pickReal returns the larger or the smaller of two reals.
func pickReal(larger bool, a, b float64) float64 {
	if larger {
		return math.Max(a, b)
	}
	return math.Min(a, b)
}

// asReal widens a numeric value to a float64. ScalarValues declares
// Integer :> Rational :> Real, so an Integer argument conforms to a Real
// parameter.
func asReal(v semantics.Value) float64 {
	return v.AsReal()
}

// asInteger requires an Integer value: a Real does not conform to an Integer
// parameter, and silently truncating it would compute something the model did
// not ask for.
func asInteger(v semantics.Value) (semantics.Value, error) {
	if v.Kind != semantics.ValInt {
		return semantics.Value{}, fmt.Errorf("%w: requires an Integer argument, got %s", ErrTypeMismatch,
			DescribeValue(Value{Kind: ValConst, Const: v}))
	}
	return v, nil
}

// integerResult is the Integer a whole Real is, of any magnitude; an infinity
// is no Integer and is reported as overflow.
func integerResult(x float64) (semantics.Value, error) {
	if math.IsNaN(x) {
		return semantics.Value{}, fmt.Errorf("%w: argument outside the function's domain", semantics.ErrArithmeticDomain)
	}
	n, ok := semantics.IntegerOfReal(x)
	if !ok {
		return semantics.Value{}, fmt.Errorf("%w: %v is no Integer", semantics.ErrArithmeticOverflow, x)
	}
	return n, nil
}

// libraryFeature is the value this runtime supplies for one library feature: a
// named constant a library declares and gives no evaluable value of its own,
// which function dispatch cannot answer because a feature is not a call.
type libraryFeature struct {
	name  string
	value func(ctx *Context) (Value, error)
}

// libraryFeatures maps a feature's fully-qualified name to its value. The value
// is recomputed per read, so no two readers share a sequence and no value
// depends on whether the library index cache was warm.
var libraryFeatures = map[string]*libraryFeature{}

func init() {
	registerLibraryFeature("TrigFunctions::pi", func(*Context) (Value, error) {
		return checkedReal(libraryPi)
	})

	// ComplexFunctions::i = rect(0.0, 1.0), the imaginary unit.
	registerLibraryFeature("ComplexFunctions::i", func(*Context) (Value, error) {
		return NewComplex(complex(0, 1)), nil
	})

	// cartesianZeroVector is the 1-, 2- and 3-dimensional zero vectors as one
	// feature of three vectors; cartesian3DZeroVector = cartesianZeroVector#(3).
	registerLibraryFeature("VectorFunctions::cartesian3DZeroVector", func(ctx *Context) (Value, error) {
		return ctx.realVector([]float64{0, 0, 0})
	})
	registerLibraryFeature("VectorFunctions::cartesianZeroVector", func(ctx *Context) (Value, error) {
		zeros := make([]Value, 3)
		for i := range zeros {
			vec, err := ctx.realVector(make([]float64, i+1))
			if err != nil {
				return Value{}, err
			}
			zeros[i] = vec
		}
		return ctx.newSequence(zeros)
	})
}

// registerLibraryFeature adds one feature value to the seam.
func registerLibraryFeature(name string, value func(ctx *Context) (Value, error)) {
	libraryFeatures[name] = &libraryFeature{name: name, value: value}
}

// libraryFeatureValue returns the value the seam supplies for sym. It is keyed by
// the resolved symbol and answers for a library declaration only, so ordinary
// name resolution decides and a model's own feature keeps its own value.
func (ctx *Context) libraryFeatureValue(sym *symbols.Symbol) (Value, bool, error) {
	if sym == nil || !ctx.libraryDeclared(sym) {
		return Value{}, false, nil
	}
	feature, ok := libraryFeatures[ctx.QualifiedName(sym)]
	if !ok {
		return Value{}, false, nil
	}
	val, err := feature.value(ctx)
	if err != nil {
		return Value{}, true, err
	}
	return val, true, nil
}

// libraryFeatureByName returns the seam's entry for a fully-qualified feature
// name, which is how a name that resolves to no declaration — a model that
// imports no part of the libraries — reads a library constant.
func libraryFeatureByName(fqn string) (*libraryFeature, bool) {
	feature, ok := libraryFeatures[fqn]
	return feature, ok
}

// degreesFromRadians is TrigFunctions::deg, whose library body is
// `theta_rad * 180 / pi` over the pi the feature seam supplies.
func degreesFromRadians(args []semantics.Value) (semantics.Value, error) {
	return semantics.RealResult(asReal(args[0]) * 180 / libraryPi)
}

// radiansFromDegrees is TrigFunctions::rad, `theta_deg * pi / 180`.
func radiansFromDegrees(args []semantics.Value) (semantics.Value, error) {
	return semantics.RealResult(asReal(args[0]) * libraryPi / 180)
}

// ---------------------------------------------------------------------------
// ComplexFunctions.
// ---------------------------------------------------------------------------

// asComplex reads a Complex argument: a Complex value, or a Real, which
// ScalarValues declares a Complex (Real :> Complex) with a zero imaginary part.
func asComplex(name, param string, val Value) (complex128, error) {
	z, ok := complexOf(soleElement(val))
	if !ok {
		return 0, fmt.Errorf(
			"%w: function %s parameter %q requires a Complex value, got %s",
			ErrTypeMismatch, name, param, DescribeValue(val),
		)
	}
	return z, nil
}

// complexRect is ComplexFunctions::rect, the Complex with the given real and
// imaginary parts.
func complexRect(name string, _ *Context, args []Value) (Value, error) {
	re, err := scalarArg(name, "re", args[0])
	if err != nil {
		return Value{}, err
	}
	im, err := scalarArg(name, "im", args[1])
	if err != nil {
		return Value{}, err
	}
	return complexResult(complex(asReal(re), asReal(im)))
}

// complexPolar is ComplexFunctions::polar, the Complex with the given modulus
// and argument.
func complexPolar(name string, _ *Context, args []Value) (Value, error) {
	abs, err := scalarArg(name, "abs", args[0])
	if err != nil {
		return Value{}, err
	}
	arg, err := scalarArg(name, "arg", args[1])
	if err != nil {
		return Value{}, err
	}
	return complexResult(cmplx.Rect(asReal(abs), asReal(arg)))
}

// complexRealPart is ComplexFunctions::re.
func complexRealPart(name string, _ *Context, args []Value) (Value, error) {
	z, err := asComplex(name, "x", args[0])
	if err != nil {
		return Value{}, err
	}
	return checkedReal(real(z))
}

// complexImagPart is ComplexFunctions::im.
func complexImagPart(name string, _ *Context, args []Value) (Value, error) {
	z, err := asComplex(name, "x", args[0])
	if err != nil {
		return Value{}, err
	}
	return checkedReal(imag(z))
}

// complexIsZero is ComplexFunctions::isZero, `re(x) == 0.0 and im(x) == 0.0`.
func complexIsZero(name string, _ *Context, args []Value) (Value, error) {
	z, err := asComplex(name, "x", args[0])
	if err != nil {
		return Value{}, err
	}
	return boolValue(z == 0), nil
}

// complexIsUnit is ComplexFunctions::isUnit, `re(x) == 1.0 and im(x) == 0.0`.
func complexIsUnit(name string, _ *Context, args []Value) (Value, error) {
	z, err := asComplex(name, "x", args[0])
	if err != nil {
		return Value{}, err
	}
	return boolValue(z == 1), nil
}

// complexModulus is ComplexFunctions::abs, the distance from the origin.
func complexModulus(name string, _ *Context, args []Value) (Value, error) {
	z, err := asComplex(name, "x", args[0])
	if err != nil {
		return Value{}, err
	}
	return checkedReal(cmplx.Abs(z))
}

// complexArgument is ComplexFunctions::arg, the angle to the point. The origin
// has no angle, which is reported rather than answered 0.
func complexArgument(name string, _ *Context, args []Value) (Value, error) {
	z, err := asComplex(name, "x", args[0])
	if err != nil {
		return Value{}, err
	}
	if z == 0 {
		return Value{}, fmt.Errorf(
			"%w: function %s has no argument for %s",
			semantics.ErrArithmeticDomain, name, FormatComplex(z),
		)
	}
	return checkedReal(cmplx.Phase(z))
}

// complexAdd is ComplexFunctions::'+', whose second operand the library declares
// [0..1]: given one argument it is that value.
func complexAdd(name string, _ *Context, args []Value) (Value, error) {
	x, y, given, err := complexOptionalOperands(name, args)
	if err != nil {
		return Value{}, err
	}
	if !given {
		return complexResult(x)
	}
	return complexResult(x + y)
}

// complexSubtract is ComplexFunctions::'-': given one argument, the value that
// added to it gives zero.
func complexSubtract(name string, _ *Context, args []Value) (Value, error) {
	x, y, given, err := complexOptionalOperands(name, args)
	if err != nil {
		return Value{}, err
	}
	if !given {
		return complexResult(-x)
	}
	return complexResult(x - y)
}

// complexMultiply is ComplexFunctions::'*'.
func complexMultiply(name string, _ *Context, args []Value) (Value, error) {
	x, y, err := complexBinaryOperands(name, args)
	if err != nil {
		return Value{}, err
	}
	return complexResult(x * y)
}

// complexDivide is ComplexFunctions::'/'.
func complexDivide(name string, _ *Context, args []Value) (Value, error) {
	x, y, err := complexBinaryOperands(name, args)
	if err != nil {
		return Value{}, err
	}
	if y == 0 {
		return Value{}, fmt.Errorf("%w: function %s divides by zero", ErrDivisionByZero, name)
	}
	return complexResult(x / y)
}

// complexPower is ComplexFunctions::'**' and its '^' synonym.
func complexPower(name string, _ *Context, args []Value) (Value, error) {
	x, y, err := complexBinaryOperands(name, args)
	if err != nil {
		return Value{}, err
	}
	res, err := complexPow(x, y)
	if err != nil {
		return Value{}, fmt.Errorf("function %s: %w", name, err)
	}
	return res, nil
}

// complexEquals is ComplexFunctions::'==', which declares both operands [0..1]:
// two empty operands are equal, an empty one and a value are not.
func complexEquals(name string, _ *Context, args []Value) (Value, error) {
	xGiven, yGiven := !argumentOmitted(args[0]), !argumentOmitted(args[1])
	if !xGiven || !yGiven {
		return boolValue(xGiven == yGiven), nil
	}
	x, y, err := complexBinaryOperands(name, args)
	if err != nil {
		return Value{}, err
	}
	return boolValue(x == y), nil
}

// complexSum is ComplexFunctions::sum: the sum of the collection's elements, and
// `rect(0.0, 0.0)` for an empty collection, as the library's `sum0` computes.
func complexSum(name string, ctx *Context, args []Value) (Value, error) {
	return ctx.aggregateComplex(name, args[0], program.OpAdd)
}

// complexProduct is ComplexFunctions::product, with `rect(1.0, 0.0)` for an
// empty collection, as the library's `product1` computes.
func complexProduct(name string, ctx *Context, args []Value) (Value, error) {
	return ctx.aggregateComplex(name, args[0], program.OpMul)
}

// aggregateComplex folds a collection under sum or product from its identity; like the
// library's `reduce '+'`, only a collection holding a Complex (or none) folds to a Complex.
func (ctx *Context) aggregateComplex(name string, collection Value, operator program.Operator) (Value, error) {
	elements := elementsOf(collection)
	if len(elements) > 0 && !holdsComplex(elements) {
		return ctx.aggregate(name, []Value{collection}, lower.OperatorKindOf(operator), aggregateNumber)
	}
	acc := complex(0, 0)
	if operator == program.OpMul {
		acc = 1
	}
	for _, elem := range elements {
		z, err := asComplex(name, "collection", elem)
		if err != nil {
			return Value{}, err
		}
		if operator == program.OpMul {
			acc *= z
		} else {
			acc += z
		}
	}
	return complexResult(acc)
}

// complexBinaryOperands reads the two operands of a Complex function that
// declares both as one value each.
func complexBinaryOperands(name string, args []Value) (x, y complex128, err error) {
	if x, err = asComplex(name, "x", args[0]); err != nil {
		return 0, 0, err
	}
	if y, err = asComplex(name, "y", args[1]); err != nil {
		return 0, 0, err
	}
	return x, y, nil
}

// complexOptionalOperands reads the operands of '+' and '-', whose second operand
// the library declares [0..1], reporting whether it was given.
func complexOptionalOperands(name string, args []Value) (x, y complex128, given bool, err error) {
	x, err = asComplex(name, "x", args[0])
	if err != nil {
		return 0, 0, false, err
	}
	if argumentOmitted(args[1]) {
		return x, 0, false, nil
	}
	y, err = asComplex(name, "y", args[1])
	if err != nil {
		return 0, 0, false, err
	}
	return x, y, true, nil
}

// concatStrings is StringFunctions::'+': the characters of x then those of y.
func concatStrings(x, y string) Value {
	return NewStringValue(x + y)
}

// compareStrings applies one of StringFunctions' comparisons. UTF-8 orders bytes
// as it orders code points, so Go's own comparison is character order.
func compareStrings(op program.Operator, x, y string) (bool, error) {
	switch op {
	case program.OpLt:
		return x < y, nil
	case program.OpLe:
		return x <= y, nil
	case program.OpGt:
		return x > y, nil
	case program.OpGe:
		return x >= y, nil
	}
	return false, fmt.Errorf("%w: '%s' does not order two strings", errUnsupportedOperator, op)
}

// stringArg reads a String argument, reporting another kind rather than
// rendering it as a string.
func stringArg(name, param string, val Value) (string, error) {
	val = soleElement(val)
	if val.Kind != ValString {
		return "", fmt.Errorf(
			"%w: function %s parameter %q requires a string value, got %s",
			ErrTypeMismatch, name, param, describeOperand(val),
		)
	}
	return val.Str(), nil
}

// stringPositionArg reads an Integer position argument of Substring.
func stringPositionArg(name, param string, val Value) (int64, error) {
	val = soleElement(val)
	if val.Kind != ValConst || val.Const.Kind != semantics.ValInt {
		return 0, fmt.Errorf(
			"%w: function %s parameter %q requires an Integer value, got %s",
			ErrTypeMismatch, name, param, describeOperand(val),
		)
	}
	return addressableInteger(name, param, val.Const)
}

// stringConcat is StringFunctions::'+', which declares both operands String[1].
func stringConcat(name string, _ *Context, args []Value) (Value, error) {
	x, y, err := stringPair(name, args)
	if err != nil {
		return Value{}, err
	}
	return concatStrings(x, y), nil
}

// stringLength is StringFunctions::Length: characters of x, one per Unicode code
// point, so a multi-byte character counts once.
func stringLength(name string, _ *Context, args []Value) (Value, error) {
	x, err := stringArg(name, "x", args[0])
	if err != nil {
		return Value{}, err
	}
	count := int64(utf8.RuneCountInString(x))
	return Value{Kind: ValConst, Const: semantics.Value{Kind: semantics.ValInt, Int: count}}, nil
}

// stringSubstring is StringFunctions::Substring: characters lower to upper
// inclusive, 1-based, bounded as SequenceFunctions::subsequence is. An open
// argument leaves the result open once the determined ones check out.
func stringSubstring(name string, ctx *Context, args []Value) (Value, error) {
	var chars []rune
	last := semantics.Bound{Infinite: true, Known: true}
	if args[0].Kind != ValUndetermined {
		x, err := stringArg(name, "x", args[0])
		if err != nil {
			return Value{}, err
		}
		chars = []rune(x)
		last = semantics.Bound{Value: int64(len(chars)), Known: true}
	}
	position := func(param string) func(Value) (int64, error) {
		return func(v Value) (int64, error) { return stringPositionArg(name, param, v) }
	}
	lower, lowerFixed, err := fixedArg(args[1], position("lower"))
	if err != nil {
		return Value{}, err
	}
	upper, upperFixed, err := fixedArg(args[2], position("upper"))
	if err != nil {
		return Value{}, err
	}
	if lowerFixed && lower < 1 {
		return Value{}, fmt.Errorf("%w: function %s lower character %d is outside 1..%s",
			ErrIndexOutOfRange, name, lower, last.Text())
	}
	if lowerFixed && upperFixed {
		if lower > upper {
			return Value{Kind: ValString}, nil
		}
		if !last.Infinite && upper > last.Value {
			return Value{}, fmt.Errorf("%w: function %s upper character %d is outside 1..%d",
				ErrIndexOutOfRange, name, upper, last.Value)
		}
	}
	if val, open := ctx.openInvocation(name, args...); open {
		return val, nil
	}
	return NewStringValue(string(chars[lower-1 : upper])), nil
}

// stringOrdering is one of StringFunctions' comparisons over two String[1].
func stringOrdering(op program.Operator) libraryApply {
	return func(name string, _ *Context, args []Value) (Value, error) {
		x, y, err := stringPair(name, args)
		if err != nil {
			return Value{}, err
		}
		ordered, err := compareStrings(op, x, y)
		if err != nil {
			return Value{}, err
		}
		return boolValue(ordered), nil
	}
}

// stringEquals is StringFunctions::'==', whose operands are String[0..1]: two
// empty operands are equal, an empty one and a string are not.
func stringEquals(name string, _ *Context, args []Value) (Value, error) {
	xGiven, yGiven := !argumentOmitted(args[0]), !argumentOmitted(args[1])
	if !xGiven || !yGiven {
		return boolValue(xGiven == yGiven), nil
	}
	x, y, err := stringPair(name, args)
	if err != nil {
		return Value{}, err
	}
	return boolValue(x == y), nil
}

// stringToString is StringFunctions::ToString, whose vendored body is `x`.
func stringToString(name string, _ *Context, args []Value) (Value, error) {
	x, err := stringArg(name, "x", args[0])
	if err != nil {
		return Value{}, err
	}
	return NewStringValue(x), nil
}

// stringPair reads the two String operands x and y.
func stringPair(name string, args []Value) (x, y string, err error) {
	if x, err = stringArg(name, "x", args[0]); err != nil {
		return "", "", err
	}
	if y, err = stringArg(name, "y", args[1]); err != nil {
		return "", "", err
	}
	return x, y, nil
}
