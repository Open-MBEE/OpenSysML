package semantics

import (
	"math"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Kernel Function Library collection functions whose result the arguments specialize.
const (
	fqnCollect   = "ControlFunctions::collect"
	fqnSelect    = "ControlFunctions::select"
	fqnReject    = "ControlFunctions::reject"
	fqnSelectOne = "ControlFunctions::selectOne"
	fqnReduce    = "ControlFunctions::reduce"
)

// collectionSource is what the elements of a collection function's result are: an
// expression in its scope — the result of the body applied, or the collection kept —
// the result parameter of the function applied by name, or the type an extent is of.
type collectionSource struct {
	scope  *symbols.Scope
	node   ast.Node
	result *symbols.Symbol
	extent *symbols.Symbol
}

// CollectionResultTypes is the types every element of a collection value — `xs.{…}`, a call
// of a ControlFunctions collection function or an extent `all T` — has, and whether its
// arguments decide the value rather than the declared result alone; nil types where they are
// unknown or say nothing.
func (m *Model) CollectionResultTypes(scope *symbols.Scope, node ast.Node) ([]*symbols.Symbol, bool) {
	if m == nil || m.resolver == nil || node == nil {
		return nil, false
	}
	srcs, ok := m.sourcesOf(scope, node)
	if !ok {
		return nil, false
	}
	return m.sourcesTypes(srcs), true
}

// IsCollectionOperation reports `xs.{…}`, `xs.?{…}` or a call of a ControlFunctions collection
// function, whether or not the model types its result by its arguments.
func (m *Model) IsCollectionOperation(scope *symbols.Scope, node ast.Node) bool {
	if m == nil || m.resolver == nil || node == nil {
		return false
	}
	_, ok := m.collectionOf(scope, node)
	return ok
}

// CollectionValues is how many values a collection value — `xs.{…}`, `xs.?{…}`, a call of a
// ControlFunctions collection function or an extent `all T` — holds, where the value is one
// and its size is known.
func (m *Model) CollectionValues(scope *symbols.Scope, node ast.Node) (Range, bool) {
	if m == nil || m.resolver == nil || node == nil {
		return Range{}, false
	}
	if _, ok := m.collectionOf(scope, node); !ok && !IsExtentExpr(node) {
		return Range{}, false
	}
	return m.valuesHeldBy(scope, node)
}

// sourcesOf is the sources typing a collection value: `xs.{…}` by its body, `xs.?{…}` by xs, a
// collection function call by its arguments, an extent by the type it names; not ok for any
// other value.
func (m *Model) sourcesOf(scope *symbols.Scope, node ast.Node) ([]collectionSource, bool) {
	switch n := node.(type) {
	case *ast.CollectExpr:
		return m.collectSources(scope, n)
	case *ast.SelectExpr:
		return m.keptSources(scope, n.Operand)
	case *ast.InvocationExpr:
		return m.invocationSources(scope, n, m.invocationCallee(scope, n))
	case *ast.OperatorExpr:
		if IsExtentExpr(n) {
			if sym := m.ExtentType(scope, n); sym != nil {
				return []collectionSource{{extent: sym}}, true
			}
			return nil, false
		}
	}
	return nil, false
}

// heldSourcesOf is the sources of the elements a collection value holds: those typing it, less
// any known to yield nothing — all of them over a collection holding nothing.
func (m *Model) heldSourcesOf(scope *symbols.Scope, node ast.Node) ([]collectionSource, bool) {
	if collection, ok := m.collectionOf(scope, node); ok && m.holdsNothing(scope, collection) {
		return nil, true
	}
	srcs, ok := m.sourcesOf(scope, node)
	if !ok {
		return nil, false
	}
	held := make([]collectionSource, 0, len(srcs))
	for _, src := range srcs {
		if src.result != nil && m.resultHoldsNothing(src.result) || src.node != nil && m.holdsNothing(src.scope, src.node) {
			continue
		}
		held = append(held, src)
	}
	return held, true
}

// resultHoldsNothing reports a result parameter whose multiplicity admits no value.
func (m *Model) resultHoldsNothing(result *symbols.Symbol) bool {
	r, ok := m.governingMultiplicity(result)
	return ok && r.Upper.Known && !r.Upper.Infinite && r.Upper.Value == 0
}

// GoverningMultiplicitySource returns the alias-resolved feature whose declared
// multiplicity governs sym: sym itself when it declares one, else the first
// feature it redefines that does. Subsetting alone does not inherit multiplicity.
func (m *Model) GoverningMultiplicitySource(sym *symbols.Symbol) (*symbols.Symbol, bool) {
	if m == nil || sym == nil {
		return nil, false
	}
	if m.resolver != nil {
		if alias, ok := m.resolver.ResolveAliasTarget(sym); ok && alias != nil {
			sym = alias
		}
	}
	if _, ok := m.MultiplicityOf(sym); ok {
		return sym, true
	}
	for _, redefined := range m.AllRedefinedFeatures(sym) {
		if _, ok := m.MultiplicityOf(redefined); ok {
			return redefined, true
		}
	}
	return nil, false
}

// governingMultiplicity is the multiplicity a feature declares, or inherits from a feature it
// redefines by clause or position, read through an alias — the implicit [1..1] of a redefined
// feature included (SysML v2 §7.6.3); not ok where it declares and inherits none.
func (m *Model) governingMultiplicity(sym *symbols.Symbol) (Range, bool) {
	if source, ok := m.GoverningMultiplicitySource(sym); ok {
		return m.MultiplicityOf(source)
	}
	for _, redefined := range m.AllRedefinedFeatures(m.aliasTarget(sym)) {
		if m.ImplicitlyDeclaresOne(redefined) {
			return AssumedRange(), true
		}
	}
	return Range{}, false
}

// StatedMultiplicityOf is the multiplicity stated for a feature: declared, inherited by
// redefinition, or the implicit [1..1]; not ok for one the usual default 0..* alone governs.
func (m *Model) StatedMultiplicityOf(sym *symbols.Symbol) (Range, bool) {
	if r, ok := m.governingMultiplicity(sym); ok {
		return r, true
	}
	if m.ImplicitlyDeclaresOne(sym) {
		return AssumedRange(), true
	}
	return Range{}, false
}

// GoverningMultiplicityOf returns the multiplicity governing a feature: the one
// it declares or inherits by redefinition, or its default where it has none.
func (m *Model) GoverningMultiplicityOf(sym *symbols.Symbol) Range {
	if r, ok := m.governingMultiplicity(sym); ok {
		return r
	}
	return m.DefaultMultiplicityOf(sym)
}

func knownRange(r Range, ok bool) (Range, bool) {
	return r, ok && r.Lower.Known && r.Upper.Known
}

// collectionOf is the collection a collection value operates over: the operand of `xs.{…}` or
// `xs.?{…}`, the first argument of a collection function call; not ok for any other value.
func (m *Model) collectionOf(scope *symbols.Scope, node ast.Node) (ast.Node, bool) {
	switch n := node.(type) {
	case *ast.CollectExpr:
		return n.Operand, true
	case *ast.SelectExpr:
		return n.Operand, true
	case *ast.InvocationExpr:
		fn := m.invocationCallee(scope, n)
		if fn == nil || !m.isCollectionFunction(fn) {
			return nil, false
		}
		return m.argumentTo(scope, n, fn, 0), true
	}
	return nil, false
}

func (m *Model) isCollectionFunction(fn *symbols.Symbol) bool {
	for _, fqn := range []string{fqnCollect, fqnSelect, fqnReject, fqnSelectOne, fqnReduce} {
		if fn == m.libSymbol(fqn) {
			return true
		}
	}
	return false
}

// invocationSources type a collection function call: collect by what it applies, select/reject/
// selectOne by the collection, reduce by the reducer and the one element it may return unreduced.
func (m *Model) invocationSources(scope *symbols.Scope, e *ast.InvocationExpr, fn *symbols.Symbol) ([]collectionSource, bool) {
	// The specification types a call by its declared result alone (KerML 9.4.17).
	if fn == nil || e == nil || m.bySpecification {
		return nil, false
	}
	srcs, ok := m.inferredInvocationSources(scope, e, fn)
	m.inferredTyping = m.inferredTyping || ok
	return srcs, ok
}

// inferredInvocationSources is invocationSources under the typing OpenSysML infers.
func (m *Model) inferredInvocationSources(scope *symbols.Scope, e *ast.InvocationExpr, fn *symbols.Symbol) ([]collectionSource, bool) {
	switch fn {
	case m.libSymbol(fqnCollect):
		return m.appliedSources(scope, m.argumentTo(scope, e, fn, 1))
	case m.libSymbol(fqnReduce):
		return m.reducedSources(scope, m.argumentTo(scope, e, fn, 0), m.argumentTo(scope, e, fn, 1))
	case m.libSymbol(fqnSelect), m.libSymbol(fqnReject), m.libSymbol(fqnSelectOne):
		return m.keptSources(scope, m.argumentTo(scope, e, fn, 0))
	}
	return nil, false
}

// reducedSources type a reduction: the reducer is applied only over two elements or more, the one
// element a collection may hold is returned unreduced; over nothing the reducer types the result.
func (m *Model) reducedSources(scope *symbols.Scope, collection, reducer ast.Node) ([]collectionSource, bool) {
	var srcs []collectionSource
	size, known := m.valuesHeldBy(scope, collection)
	if !known || size.Upper.Infinite || size.Upper.Value != 1 {
		applied, ok := m.appliedSources(scope, reducer)
		if !ok {
			return nil, false
		}
		srcs = applied
	}
	if collection != nil && (!known || !size.Lower.Infinite && size.Lower.Value <= 1 && (size.Upper.Infinite || size.Upper.Value >= 1)) {
		srcs = append(srcs, collectionSource{scope: scope, node: collection})
	}
	return srcs, true
}

// keptSources is the source of a selection: the collection whose elements it keeps.
func (m *Model) keptSources(scope *symbols.Scope, collection ast.Node) ([]collectionSource, bool) {
	if collection == nil {
		return nil, false
	}
	return []collectionSource{{scope: scope, node: collection}}, true
}

// holdsNothing reports a collection statically known to hold no element: `()`, or a feature
// whose multiplicity admits none.
func (m *Model) holdsNothing(scope *symbols.Scope, collection ast.Node) bool {
	r, ok := m.valuesHeldBy(scope, collection)
	return ok && !r.Upper.Infinite && r.Upper.Value == 0
}

// ValuesHeldBy is how many values an expression holds wherever it is evaluated, as far as the
// declarations it reads fix that: see valuesHeldBy. Not ok where they leave it open.
func (m *Model) ValuesHeldBy(scope *symbols.Scope, node ast.Node) (Range, bool) {
	if m == nil || m.resolver == nil || node == nil {
		return Range{}, false
	}
	return m.valuesHeldBy(scope, node)
}

// valuesHeldBy is how many values a collection expression holds: `()` none, a literal one, a
// sequence the sum over its elements, a feature or chain the multiplicity governing it, a chain
// holding through each value of its operand the values of its last feature, a collection
// operation what it maps to, keeps or reduces, an extent any number, a conditional what either
// branch holds; not ok where unknown.
func (m *Model) valuesHeldBy(scope *symbols.Scope, node ast.Node) (Range, bool) {
	switch n := node.(type) {
	case *ast.NullExpr:
		return CountRange(0), true
	case *ast.OperatorExpr:
		if IsExtentExpr(n) {
			return ExtentRange(), true
		}
		if n.Operator == ast.OpConditional && len(n.Operands) == 3 {
			return m.valuesHeldByEither(scope, n.Operands[1], n.Operands[2])
		}
	case *ast.CollectExpr:
		return m.valuesMappedBy(scope, n.Operand, n.Body)
	case *ast.SelectExpr:
		return m.valuesKeptFrom(scope, n.Operand, Bound{Infinite: true, Known: true})
	case *ast.InvocationExpr:
		return m.valuesHeldByCall(scope, n)
	case *ast.LiteralInteger, *ast.LiteralReal, *ast.LiteralString, *ast.LiteralBool, *ast.LiteralInfinity:
		return CountRange(1), true
	case *ast.SequenceExpr:
		sum := CountRange(0)
		for _, element := range n.Elements {
			r, ok := m.valuesHeldBy(scope, element)
			if !ok {
				return Range{}, false
			}
			sum = addRanges(sum, r)
		}
		return sum, true
	case *ast.FeatureReference, *ast.QualifiedName:
		return m.valuesHeldByFeature(scope, n)
	case *ast.FeatureChainExpr:
		last, ok := m.valuesHeldByFeature(scope, n)
		if !ok {
			return Range{}, false
		}
		through, ok := m.valuesHeldBy(scope, n.Operand)
		if !ok {
			return Range{}, false
		}
		return mulRanges(through, last), true
	}
	return Range{}, false
}

// valuesHeldByEither is how many values one of two branches holds: the fewest of either to the
// most of either; not ok where either is unknown.
func (m *Model) valuesHeldByEither(scope *symbols.Scope, a, b ast.Node) (Range, bool) {
	ra, ok := m.valuesHeldBy(scope, a)
	if !ok {
		return Range{}, false
	}
	rb, ok := m.valuesHeldBy(scope, b)
	if !ok {
		return Range{}, false
	}
	return ra.Covering(rb), true
}

// valuesHeldByCall is how many values a call holds: collect what it maps to, select/reject up to
// all, selectOne up to one, reduce what it reduces to, any other function what its result
// parameter declares.
func (m *Model) valuesHeldByCall(scope *symbols.Scope, e *ast.InvocationExpr) (Range, bool) {
	fn := m.invocationCallee(scope, e)
	if fn == nil {
		return Range{}, false
	}
	switch fn {
	case m.libSymbol(fqnCollect):
		return m.valuesMappedBy(scope, m.argumentTo(scope, e, fn, 0), m.argumentTo(scope, e, fn, 1))
	case m.libSymbol(fqnSelect), m.libSymbol(fqnReject):
		return m.valuesKeptFrom(scope, m.argumentTo(scope, e, fn, 0), Bound{Infinite: true, Known: true})
	case m.libSymbol(fqnSelectOne):
		return m.valuesKeptFrom(scope, m.argumentTo(scope, e, fn, 0), Bound{Value: 1, Known: true})
	case m.libSymbol(fqnReduce):
		return m.valuesReducedFrom(scope, m.argumentTo(scope, e, fn, 0), m.argumentTo(scope, e, fn, 1))
	}
	if result := m.ResultParameterOf(fn); result != nil {
		return m.valuesGoverning(result)
	}
	return Range{}, false
}

// valuesMappedBy is how many values mapping each of a collection's values through applied
// yields: as many as the body's result or the function's result parameter holds per value.
func (m *Model) valuesMappedBy(scope *symbols.Scope, collection, applied ast.Node) (Range, bool) {
	if collection == nil {
		return Range{}, false
	}
	through, ok := m.valuesHeldBy(scope, collection)
	if !ok {
		return Range{}, false
	}
	return mulRanges(through, m.valuesApplied(scope, applied)), true
}

// valuesReducedFrom is how many values reducing a collection yields: none from none, the one
// element it holds unreduced, the reducer's result over two or more; either where it may hold
// one or more than one.
func (m *Model) valuesReducedFrom(scope *symbols.Scope, collection, reducer ast.Node) (Range, bool) {
	if collection == nil {
		return Range{}, false
	}
	through, ok := m.valuesHeldBy(scope, collection)
	if !ok {
		return Range{}, false
	}
	one := Bound{Value: 1, Known: true}
	unreduced := Range{Lower: minBound(through.Lower, one), Upper: minBound(through.Upper, one)}
	if !through.Upper.Infinite && through.Upper.Value <= 1 {
		return unreduced, true
	}
	reduced := m.valuesApplied(scope, reducer)
	if through.Lower.Infinite || through.Lower.Value >= 2 {
		return reduced, true
	}
	return Range{Lower: minBound(unreduced.Lower, reduced.Lower), Upper: maxBound(unreduced.Upper, reduced.Upper)}, true
}

// valuesApplied is how many values one application of a body or named function yields: as many
// as the body's result or the function's result parameter holds; any number where unknown.
func (m *Model) valuesApplied(scope *symbols.Scope, applied ast.Node) Range {
	switch a := applied.(type) {
	case *ast.BodyExpr:
		if a.Result != nil {
			if r, ok := m.valuesHeldBy(symbols.BodyExprScope(scope, a), a.Result); ok {
				return r
			}
		}
	case *ast.FeatureReference, *ast.QualifiedName, *ast.FeatureChainExpr:
		if result := m.appliedResult(scope, a); result != nil {
			if r, ok := m.valuesGoverning(result); ok {
				return r
			}
		}
	}
	return Range{Lower: Bound{Known: true}, Upper: unbounded}
}

// valuesKeptFrom is how many values a selection keeps: none up to the collection's, capped at most.
func (m *Model) valuesKeptFrom(scope *symbols.Scope, collection ast.Node, most Bound) (Range, bool) {
	if collection == nil {
		return Range{}, false
	}
	through, ok := m.valuesHeldBy(scope, collection)
	if !ok {
		return Range{}, false
	}
	return Range{Lower: Bound{Known: true}, Upper: minBound(through.Upper, most)}, true
}

// valuesHeldByFeature is how many values the feature a name or chain resolves to holds.
func (m *Model) valuesHeldByFeature(scope *symbols.Scope, node ast.Node) (Range, bool) {
	sym, ok := m.resolver.ResolveTarget(scope, node)
	if !ok || sym == nil {
		return Range{}, false
	}
	return m.valuesGoverning(sym)
}

// valuesGoverning is how many values a feature holds: the multiplicity governing it, through an
// alias, declared or inherited by redefinition — one where it states none, the representative
// value the runtime holds for the usual default 0..*; not ok while a bound it declares is not evaluable.
func (m *Model) valuesGoverning(sym *symbols.Symbol) (Range, bool) {
	if r, ok := m.governingMultiplicity(sym); ok {
		return knownRange(r, true)
	}
	return AssumedRange(), true
}

// CountRange is the range admitting n values alone.
func CountRange(n int64) Range {
	b := Bound{Value: n, Known: true}
	return Range{Lower: b, Upper: b}
}

// Plus is the values two collections hold together: the sum of their bounds.
func (r Range) Plus(o Range) Range {
	return addRanges(r, o)
}

// addRanges is the values two collections hold together; a bound summing past int64 exceeds
// every multiplicity bound, so it is unbounded.
func addRanges(a, b Range) Range {
	return Range{Lower: addBounds(atLeast(a.Lower), atLeast(b.Lower)), Upper: addBounds(a.Upper, b.Upper)}
}

// atLeast is the fewest values a lower bound certainly admits: none where it is not evaluable.
func atLeast(lower Bound) Bound {
	if !lower.Known {
		return Bound{Known: true}
	}
	return lower
}

// Times is the values held through each value of r, each holding o: the product of their bounds.
func (r Range) Times(o Range) Range {
	return mulRanges(r, o)
}

// Covering is the least range admitting every count either range admits: the lesser lower
// bound and the greater upper bound, the upper unknown where either is not evaluable.
func (r Range) Covering(o Range) Range {
	covering := Range{Lower: lesserBound(atLeast(r.Lower), atLeast(o.Lower))}
	if r.Upper.Known && o.Upper.Known {
		covering.Upper = greaterBound(r.Upper, o.Upper)
	}
	return covering
}

// mulRanges is the values held through each value of a, each holding b; a bound multiplying
// past int64 exceeds every multiplicity bound, so it is unbounded.
func mulRanges(a, b Range) Range {
	return Range{Lower: mulBounds(atLeast(a.Lower), atLeast(b.Lower)), Upper: mulBounds(a.Upper, b.Upper)}
}

var unbounded = Bound{Infinite: true, Known: true}

// addBounds is a + b: unknown where either is, unbounded past where int64 reaches.
func addBounds(a, b Bound) Bound {
	if !a.Known || !b.Known {
		return Bound{}
	}
	if a.Infinite || b.Infinite || a.Value > math.MaxInt64-b.Value {
		return unbounded
	}
	return Bound{Value: a.Value + b.Value, Known: true}
}

func minBound(a, b Bound) Bound {
	switch {
	case a.Infinite:
		return b
	case b.Infinite || a.Value <= b.Value:
		return a
	}
	return b
}

func maxBound(a, b Bound) Bound {
	switch {
	case a.Infinite || b.Infinite:
		return unbounded
	case a.Value >= b.Value:
		return a
	}
	return b
}

// mulBounds is a × b: none through none, else unknown where either is, unbounded past
// where int64 reaches.
func mulBounds(a, b Bound) Bound {
	if (a.Known && !a.Infinite && a.Value == 0) || (b.Known && !b.Infinite && b.Value == 0) {
		return Bound{Known: true}
	}
	if !a.Known || !b.Known {
		return Bound{}
	}
	if a.Infinite || b.Infinite || a.Value > math.MaxInt64/b.Value {
		return unbounded
	}
	return Bound{Value: a.Value * b.Value, Known: true}
}

// collectSources is the source of `xs.{ in x; … }`: its body's result.
func (m *Model) collectSources(scope *symbols.Scope, e *ast.CollectExpr) ([]collectionSource, bool) {
	body, ok := e.Body.(*ast.BodyExpr)
	// The specification gives a collect expression no result typing (KerML 8.3.4.8.2).
	if !ok || m.bySpecification {
		return nil, false
	}
	m.inferredTyping = true
	return m.bodySources(scope, body)
}

// appliedSources is the source of the expression applied to each element: a body
// `{ in x; … }` by its result, a function or expression named by its result parameter.
func (m *Model) appliedSources(scope *symbols.Scope, applied ast.Node) ([]collectionSource, bool) {
	switch n := applied.(type) {
	case *ast.BodyExpr:
		return m.bodySources(scope, n)
	case *ast.FeatureReference, *ast.QualifiedName, *ast.FeatureChainExpr:
		if result := m.appliedResult(scope, n); result != nil {
			return []collectionSource{{result: result}}, true
		}
	}
	return nil, false
}

// bodySources is the result of a body `{ in x; … }`, resolved among its parameters.
func (m *Model) bodySources(scope *symbols.Scope, body *ast.BodyExpr) ([]collectionSource, bool) {
	if body == nil || body.Result == nil || m.resolver == nil {
		return nil, false
	}
	return []collectionSource{{scope: symbols.BodyExprScope(scope, body), node: body.Result}}, true
}

// appliedResult is the result parameter of the function or expression the name applied denotes.
func (m *Model) appliedResult(scope *symbols.Scope, applied ast.Node) *symbols.Symbol {
	if m.resolver == nil {
		return nil
	}
	sym, ok := m.resolver.ResolveTarget(scope, applied)
	if !ok || sym == nil {
		return nil
	}
	if alias, ok := m.resolver.ResolveAliasTarget(sym); ok {
		sym = alias
	}
	return m.ResultParameterOf(sym)
}

// argumentTo is the expression e passes to the i-th input parameter of fn: the receiver of
// `xs->fn(…)` binds the first, then positional arguments in order, then named ones by name.
func (m *Model) argumentTo(scope *symbols.Scope, e *ast.InvocationExpr, fn *symbols.Symbol, i int) ast.Node {
	positional := make([]ast.Node, 0, len(e.Args)+1)
	if e.Operand != nil {
		positional = append(positional, e.Operand)
	}
	positional = append(positional, e.Args...)
	if i < len(positional) {
		return positional[i]
	}
	if len(e.NamedArgs) == 0 {
		return nil
	}
	sig := m.signatureOf(fn)
	for _, arg := range e.NamedArgs {
		if arg.Name != nil && m.parameterIndex(scope, sig, arg.Name) == i {
			return arg.Value
		}
	}
	return nil
}

// collectionResultTypes is the types every element of a collection function call's result
// has; nil where they are unknown or say nothing.
func (m *Model) collectionResultTypes(scope *symbols.Scope, e *ast.InvocationExpr, fn *symbols.Symbol) []*symbols.Symbol {
	srcs, ok := m.invocationSources(scope, e, fn)
	if !ok {
		return nil
	}
	return m.sourcesTypes(srcs)
}

// collectResultTypes is the types every element of `xs.{ in x; … }` has; nil when unknown.
func (m *Model) collectResultTypes(scope *symbols.Scope, e *ast.CollectExpr) []*symbols.Symbol {
	srcs, ok := m.collectSources(scope, e)
	if !ok {
		return nil
	}
	return m.sourcesTypes(srcs)
}

// selectResultTypes is the types every element of `xs.?{ in x; … }` has: those of the elements
// of xs, as `xs->select {…}` keeps them; nil when unknown.
func (m *Model) selectResultTypes(scope *symbols.Scope, e *ast.SelectExpr) []*symbols.Symbol {
	srcs, ok := m.keptSources(scope, e.Operand)
	if !ok {
		return nil
	}
	return m.sourcesTypes(srcs)
}

// CollectionElement is one element a collection value may hold: the expression producing it,
// in its scope, or nil where a function's result parameter does; and its types, nil where unknown.
type CollectionElement struct {
	Scope *symbols.Scope
	Node  ast.Node
	Types []*symbols.Symbol
}

// CollectionElements is each element a collection value may hold (a nested collection value by
// its own elements), and whether the value's arguments decide it rather than its declaration.
func (m *Model) CollectionElements(scope *symbols.Scope, node ast.Node) ([]CollectionElement, bool) {
	if m == nil || m.resolver == nil || node == nil {
		return nil, false
	}
	srcs, ok := m.heldSourcesOf(scope, node)
	if !ok {
		return nil, false
	}
	return m.heldElements(srcs), true
}

// CollectionHeldTypes is the types every element a collection value holds has, and whether the
// value's arguments decide it; nil types where it holds nothing or they are unknown.
func (m *Model) CollectionHeldTypes(scope *symbols.Scope, node ast.Node) ([]*symbols.Symbol, bool) {
	elements, ok := m.CollectionElements(scope, node)
	if !ok {
		return nil, false
	}
	lists := make([][]*symbols.Symbol, 0, len(elements))
	for _, element := range elements {
		lists = append(lists, element.Types)
	}
	return informativeTypes(m.sharedAmong(lists)), true
}

// heldElements is each element the sources hold, a collection-valued one by its elements in turn.
func (m *Model) heldElements(srcs []collectionSource) []CollectionElement {
	var out []CollectionElement
	for _, element := range m.sourcesElements(srcs) {
		if element.Node == nil {
			out = append(out, element)
			continue
		}
		if m.holdsNothing(element.Scope, element.Node) {
			continue
		}
		inner, ok := m.heldSourcesOf(element.Scope, element.Node)
		if !ok {
			out = append(out, element)
			continue
		}
		out = append(out, m.heldElements(inner)...)
	}
	return out
}

// sourcesTypes is the types every element of every source conforms to; nil when unknown or
// when only Anything, which says nothing.
func (m *Model) sourcesTypes(srcs []collectionSource) []*symbols.Symbol {
	var lists [][]*symbols.Symbol
	for _, element := range m.sourcesElements(srcs) {
		lists = append(lists, element.Types)
	}
	return informativeTypes(m.sharedAmong(lists))
}

// sourcesElements is each element of every source: a result parameter by its own types, a
// sequence `(a, b)` each element in turn; types nil where they say nothing.
func (m *Model) sourcesElements(srcs []collectionSource) []CollectionElement {
	var out []CollectionElement
	for _, src := range srcs {
		if src.result != nil {
			out = append(out, CollectionElement{Types: informativeTypes(m.featureResultTypes(src.result))})
			continue
		}
		if src.extent != nil {
			out = append(out, CollectionElement{Types: informativeTypes(m.instanceTypes(src.extent))})
			continue
		}
		out = append(out, m.elementsOf(src.scope, src.node)...)
	}
	return out
}

func (m *Model) elementsOf(scope *symbols.Scope, node ast.Node) []CollectionElement {
	seq, ok := node.(*ast.SequenceExpr)
	if !ok {
		return []CollectionElement{{Scope: scope, Node: node, Types: informativeTypes(m.resultTypes(scope, node))}}
	}
	var out []CollectionElement
	for _, element := range seq.Elements {
		out = append(out, m.elementsOf(scope, element)...)
	}
	return out
}

// sharedAmong is the types a value of every list conforms to; nil when there is no list or
// one is empty.
func (m *Model) sharedAmong(lists [][]*symbols.Symbol) []*symbols.Symbol {
	var common []*symbols.Symbol
	for i, types := range lists {
		if i > 0 {
			types = m.sharedTypes(common, types)
		}
		if common = types; len(common) == 0 {
			return nil
		}
	}
	return common
}

// sharedTypes is the most specific types a value of each list conforms to: those of either
// list, else the nearest supertypes the lists share (Truck and Car share Vehicle).
func (m *Model) sharedTypes(a, b []*symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, list := range [][]*symbols.Symbol{a, b} {
		for _, typ := range list {
			if !containsElement(out, typ) && m.anyConforms(a, typ) && m.anyConforms(b, typ) {
				out = append(out, typ)
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	return m.nearestShared(a, b)
}

// nearestShared is the types a value of each list conforms to, among all either list's types
// may conform to, less any a more specific one among them specializes.
func (m *Model) nearestShared(a, b []*symbols.Symbol) []*symbols.Symbol {
	var shared []*symbols.Symbol
	for _, sup := range m.conformableFrom(append(append([]*symbols.Symbol(nil), a...), b...)) {
		if m.anyConforms(a, sup) && m.anyConforms(b, sup) {
			shared = append(shared, sup)
		}
	}
	var out []*symbols.Symbol
	for _, typ := range shared {
		if !m.anySpecializes(shared, typ) {
			out = append(out, typ)
		}
	}
	return out
}

// conformableFrom is every type the types may conform to: their supertypes, and — a union
// conforming to whatever all its unioning types do — those of their unioning types in turn.
func (m *Model) conformableFrom(types []*symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	visited := make(map[*symbols.Symbol]bool)
	var visit func(sym *symbols.Symbol)
	visit = func(sym *symbols.Symbol) {
		if visited[sym] {
			return
		}
		visited[sym] = true
		for _, sup := range m.AllSupertypes(sym) {
			if !containsElement(out, sup) {
				out = append(out, sup)
			}
		}
		for _, u := range m.UnioningTypes(sym) {
			if !containsElement(out, u) {
				out = append(out, u)
			}
			visit(u)
		}
	}
	for _, typ := range types {
		visit(typ)
	}
	return out
}

// anySpecializes reports a type among types conforming to want that want does not conform to.
func (m *Model) anySpecializes(types []*symbols.Symbol, want *symbols.Symbol) bool {
	for _, typ := range types {
		if typ != want && m.Conforms(typ, want) && !m.Conforms(want, typ) {
			return true
		}
	}
	return false
}

func (m *Model) anyConforms(types []*symbols.Symbol, want *symbols.Symbol) bool {
	for _, typ := range types {
		if m.Conforms(typ, want) {
			return true
		}
	}
	return false
}

// collectionConformance judges `xs.{…}` or a collection function call by the elements it
// holds: every one must conform. Not ok where they are unknown and the declaration decides.
func (m *Model) collectionConformance(scope *symbols.Scope, node ast.Node, want *symbols.Symbol, byUnit bool) (Conformance, bool) {
	srcs, ok := m.heldSourcesOf(scope, node)
	if !ok {
		return conformanceUnknown(), false
	}
	return m.sourcesConformance(srcs, want, byUnit)
}

// sourcesConformance judges a collection value by its sources: every element must conform. A
// value with no source holds nothing, an empty value typed Anything as `null` is.
func (m *Model) sourcesConformance(srcs []collectionSource, want *symbols.Symbol, byUnit bool) (Conformance, bool) {
	if len(srcs) == 0 {
		c := m.typeConformance(m.libSymbol(fqnAnything), want)
		if c.Known && !c.Holds {
			c.Found = "an empty value over a collection holding nothing, typed Anything"
			c.Untyped = true
		}
		return c, true
	}
	judged := m.judgeSources(srcs,
		func(scope *symbols.Scope, node ast.Node) Conformance {
			return m.elementConformance(scope, node, want, byUnit)
		},
		func(result *symbols.Symbol) Conformance { return m.featureConformance(result, want) },
		func(extent *symbols.Symbol) Conformance { return m.instanceConformance(extent, want) })
	return decided(everyHolds(judged))
}

// instanceConformance judges an instance of sym: a value of the feature, else one of the classifier.
func (m *Model) instanceConformance(sym, want *symbols.Symbol) Conformance {
	if sym.IsFeature() {
		return m.featureConformance(sym, want)
	}
	return m.typeConformance(sym, want)
}

// collectionCastConformance judges a collection value cast to T by the elements it holds: sound
// when some element and T specialize one another, or none is held (as `null as T` is).
func (m *Model) collectionCastConformance(scope *symbols.Scope, operand ast.Node, target *symbols.Symbol) (Conformance, bool) {
	srcs, ok := m.heldSourcesOf(scope, operand)
	if !ok {
		return conformanceUnknown(), false
	}
	if len(srcs) == 0 {
		return Conformance{Known: true, Holds: true}, true
	}
	judged := m.judgeSources(srcs,
		func(scope *symbols.Scope, node ast.Node) Conformance { return m.castConformance(scope, node, target) },
		func(result *symbols.Symbol) Conformance {
			return m.castTypesConformance(m.featureResultTypes(result), target)
		},
		func(extent *symbols.Symbol) Conformance {
			return m.castTypesConformance(m.instanceTypes(extent), target)
		})
	return decided(anyHolds(judged))
}

// judgeSources judges each element of every source: a result parameter as the feature, an extent
// as an instance of its type, an expression by itself, a sequence `(a, b)` element by element,
// one holding nothing not at all.
func (m *Model) judgeSources(
	srcs []collectionSource,
	byNode func(*symbols.Scope, ast.Node) Conformance,
	byResult, byExtent func(*symbols.Symbol) Conformance,
) []Conformance {
	var out []Conformance
	for _, src := range srcs {
		if src.result != nil {
			out = append(out, byResult(src.result))
			continue
		}
		if src.extent != nil {
			out = append(out, byExtent(src.extent))
			continue
		}
		out = append(out, m.elementJudgements(src.scope, src.node, byNode)...)
	}
	return out
}

func (m *Model) elementJudgements(scope *symbols.Scope, node ast.Node, judge func(*symbols.Scope, ast.Node) Conformance) []Conformance {
	if m.holdsNothing(scope, node) {
		return nil
	}
	seq, ok := node.(*ast.SequenceExpr)
	if !ok {
		return []Conformance{judge(scope, node)}
	}
	var out []Conformance
	for _, element := range seq.Elements {
		out = append(out, m.elementJudgements(scope, element, judge)...)
	}
	return out
}

// elementConformance judges one element; a value typed Anything alone says nothing of it.
func (m *Model) elementConformance(scope *symbols.Scope, node ast.Node, want *symbols.Symbol, byUnit bool) Conformance {
	c := m.exprConformance(scope, node, want, byUnit)
	if c.Known && !c.Holds && m.typedAnything(scope, node) {
		return conformanceUnknown()
	}
	return c
}

// typedAnything reports a value whose only type is Anything.
func (m *Model) typedAnything(scope *symbols.Scope, node ast.Node) bool {
	types := m.resultTypes(scope, node)
	return len(types) > 0 && len(informativeTypes(types)) == 0
}

// everyHolds holds when every judgement does, fails naming each known not to, and is
// unknown while none fails and one is unknown or untyped.
func everyHolds(judged []Conformance) Conformance {
	if len(judged) == 0 {
		return conformanceUnknown()
	}
	var found []string
	unknown := false
	for _, c := range judged {
		switch {
		case !c.Known || c.Untyped:
			unknown = true
		case !c.Holds:
			found = appendUnique(found, c.Found)
		}
	}
	switch {
	case len(found) > 0:
		return Conformance{Known: true, Found: strings.Join(found, " and ")}
	case unknown:
		return conformanceUnknown()
	}
	return Conformance{Known: true, Holds: true}
}

// anyHolds holds when any judgement does, fails naming each when every one is known not
// to, and is unknown while none holds and one is unknown or untyped.
func anyHolds(judged []Conformance) Conformance {
	if len(judged) == 0 {
		return conformanceUnknown()
	}
	var found []string
	unknown := false
	for _, c := range judged {
		switch {
		case c.Known && c.Holds:
			return c
		case !c.Known || c.Untyped:
			unknown = true
		default:
			found = appendUnique(found, c.Found)
		}
	}
	if unknown {
		return conformanceUnknown()
	}
	return Conformance{Known: true, Found: strings.Join(found, " and ")}
}

// decided is c with whether it decides anything: an unknown or untyped value leaves the
// declared result to decide.
func decided(c Conformance) (Conformance, bool) {
	return c, c.Known && !c.Untyped
}

// informativeTypes is types unless every one is Anything, which says nothing; then nil.
func informativeTypes(types []*symbols.Symbol) []*symbols.Symbol {
	for _, typ := range types {
		if !IsAnything(typ) {
			return types
		}
	}
	return nil
}

func appendUnique(list []string, s string) []string {
	for _, item := range list {
		if item == s {
			return list
		}
	}
	return append(list, s)
}
