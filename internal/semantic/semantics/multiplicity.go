package semantics

import (
	"fmt"
	"math"
	"strconv"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Bound is one end of a multiplicity range. Known is false when the bound
// expression is not model-level-evaluable (checks then skip it). Infinite marks
// the `*` unbounded upper.
type Bound struct {
	Value    int64
	Infinite bool
	Known    bool
}

// Range is an extracted multiplicity [lower..upper]. For the single-bound form
// `[n]`, Lower and Upper are both n, except for `[*]`, whose lower bound is 0
// (KerML 1.0 §8.2.5.11, multiplicity textual notation).
type Range struct {
	Lower Bound
	Upper Bound
}

// boundIn evaluates a multiplicity bound expression, reading through features it
// names when scope is non-nil: `*` is infinite, an integer known, else unknown.
func (m *Model) boundIn(scope *symbols.Scope, n ast.Node) Bound {
	if n == nil {
		return Bound{}
	}
	if _, isInf := n.(*ast.LiteralInfinity); isInf {
		return Bound{Infinite: true, Known: true}
	}
	var v Value
	var ok bool
	if scope != nil {
		v, ok = m.EvalIn(scope, n)
	} else {
		v, ok = m.Eval(n)
	}
	if !ok {
		return Bound{}
	}
	switch v.Kind {
	case ValInt:
		// A bound beyond int64 bounds no collection that can exist; it is left unknown.
		n, ok := v.Int64()
		return Bound{Value: n, Known: ok}
	case ValInfinity:
		// `-*` is no Natural, so it bounds nothing.
		if v.IsUnbounded() {
			return Bound{Infinite: true, Known: true}
		}
		return Bound{}
	default:
		return Bound{}
	}
}

// UnaddressableBoundIn returns the first bound of mult that evaluates to an Integer beyond int64.
func (m *Model) UnaddressableBoundIn(scope *symbols.Scope, mult *ast.Multiplicity) (Value, bool) {
	if m == nil || mult == nil {
		return Value{}, false
	}
	unaddressable := func(n ast.Node) (Value, bool) {
		if n == nil {
			return Value{}, false
		}
		var v Value
		var ok bool
		if scope != nil {
			v, ok = m.EvalIn(scope, n)
		} else {
			v, ok = m.Eval(n)
		}
		if !ok || v.Kind != ValInt {
			return Value{}, false
		}
		if _, fits := v.Int64(); fits {
			return Value{}, false
		}
		return v, true
	}
	if v, ok := unaddressable(mult.Lower); ok {
		return v, true
	}
	if mult.IsRange {
		return unaddressable(mult.Upper)
	}
	return Value{}, false
}

// multiplicityRange extracts a Range from a parsed *ast.Multiplicity. ok is
// false when the multiplicity is nil.
func (m *Model) multiplicityRange(mult *ast.Multiplicity) (Range, bool) {
	return m.multiplicityRangeIn(nil, mult)
}

// multiplicityRangeIn is multiplicityRange evaluating bounds that name valued
// features (`[one]`) in scope; a nil scope evaluates constants only.
func (m *Model) multiplicityRangeIn(scope *symbols.Scope, mult *ast.Multiplicity) (Range, bool) {
	if mult == nil {
		return Range{}, false
	}
	if mult.IsRange {
		return Range{Lower: m.boundIn(scope, mult.Lower), Upper: m.boundIn(scope, mult.Upper)}, true
	}
	// Single-bound `[n]`: the parser stores the sole bound in Lower. The bound is
	// both bounds, unless it is unbounded, where the lower bound is 0.
	b := m.boundIn(scope, mult.Lower)
	if b.Infinite {
		return Range{Lower: Bound{Value: 0, Known: true}, Upper: b}, true
	}
	return Range{Lower: b, Upper: b}, true
}

// RangeOf extracts the multiplicity range declared on a usage node, or ok=false
// when it declares none.
func (m *Model) RangeOf(mult *ast.Multiplicity) (Range, bool) {
	return m.multiplicityRange(mult)
}

// RangeIn is RangeOf evaluating bounds that name valued features in scope; a nil
// scope evaluates constants only.
func (m *Model) RangeIn(scope *symbols.Scope, mult *ast.Multiplicity) (Range, bool) {
	return m.multiplicityRangeIn(scope, mult)
}

// MultiplicityOf returns the extracted multiplicity range of a usage symbol, a
// subject or a requirement constraint included, or ok=false when the symbol is
// not a usage or declares none.
func (m *Model) MultiplicityOf(sym *symbols.Symbol) (Range, bool) {
	if sym.Recorded() {
		if sym.Kind == symbols.SymbolMultiplicity || sym.Facts.Node == symbols.NodeDefinition {
			return Range{}, false
		}
		return recordedRange(sym.Facts.Multiplicity)
	}
	mult := UsageMultiplicityOf(sym)
	if mult == nil {
		return Range{}, false
	}
	return m.multiplicityRange(mult)
}

// recordedRange is the range a multiplicity fact states, ok=false for none.
func recordedRange(facts *symbols.MultiplicityFacts) (Range, bool) {
	if facts == nil {
		return Range{}, false
	}
	bound := func(b symbols.BoundFacts) Bound {
		if b.Named {
			return Bound{}
		}
		return Bound{Value: b.Value, Known: b.Known, Infinite: b.Infinite}
	}
	return Range{Lower: bound(facts.Lower), Upper: bound(facts.Upper)}, true
}

// recordedRangeIn is recordedRange as multiplicityRangeIn would read the
// declaration in its scope: a bound written as a feature name has its value.
func recordedRangeIn(facts *symbols.MultiplicityFacts) (Range, bool) {
	if facts == nil {
		return Range{}, false
	}
	bound := func(b symbols.BoundFacts) Bound {
		return Bound{Value: b.Value, Known: b.Known, Infinite: b.Infinite}
	}
	return Range{Lower: bound(facts.Lower), Upper: bound(facts.Upper)}, true
}

// MultiplicityFactsOf states the multiplicity sym declares — as a usage or a
// definition does, or as a `multiplicity` member's range — as a record fact,
// nil when it declares none. A bound only the declaring scope evaluates is
// marked Named.
func (m *Model) MultiplicityFactsOf(sym *symbols.Symbol) *symbols.MultiplicityFacts {
	mult := UsageMultiplicityOf(sym)
	scope := declScope(sym)
	switch decl := sym.Decl.(type) {
	case *ast.MultiplicityDecl:
		mult, scope = decl.Range, sym.OwnerScope
	case *ast.Definition:
		mult = decl.Multiplicity
	}
	if mult == nil {
		return nil
	}
	plain, _ := m.multiplicityRangeIn(nil, mult)
	scoped, _ := m.multiplicityRangeIn(scope, mult)
	bound := func(plain, scoped Bound) symbols.BoundFacts {
		if plain.Known || !scoped.Known {
			return symbols.BoundFacts{Value: plain.Value, Known: plain.Known, Infinite: plain.Infinite}
		}
		return symbols.BoundFacts{Value: scoped.Value, Known: true, Infinite: scoped.Infinite, Named: true}
	}
	return &symbols.MultiplicityFacts{
		Lower: bound(plain.Lower, scoped.Lower),
		Upper: bound(plain.Upper, scoped.Upper),
	}
}

// SubsettedMultiplicity is the multiplicity a `multiplicity` member subsets
// (`multiplicity m subsets n;`), resolved; nil for any other declaration.
func (m *Model) SubsettedMultiplicity(sym *symbols.Symbol) *symbols.Symbol {
	decl, ok := sym.Decl.(*ast.MultiplicityDecl)
	if !ok || decl.Subsets == nil {
		return nil
	}
	w := &multiplicityWalk{m: m}
	return w.resolve(sym.OwnerScope, decl.Subsets)
}

// UsageMultiplicityOf returns the multiplicity a usage, subject, cross feature or
// owned constraint symbol declares as its own, or nil; an end's `end [m]` is its cross feature's.
func UsageMultiplicityOf(sym *symbols.Symbol) *ast.Multiplicity {
	if sym == nil {
		return nil
	}
	if oc, ok := ast.OwnedConstraintOf(sym.Decl); ok {
		return oc.Multiplicity
	}
	switch decl := sym.Decl.(type) {
	case *ast.Usage:
		return decl.Multiplicity
	case *ast.SubjectMember:
		return decl.Multiplicity
	case *ast.CrossFeatureMember:
		return decl.Multiplicity
	case *ast.ConnectorEnd:
		return decl.Multiplicity
	case *ast.TransitionMember:
		return decl.Multiplicity
	}
	return successionEndMultiplicity(sym)
}

// AssumedRange is the implicit [1..1]: what SysML v2 §7.6.3 declares for an
// eligible usage and an end feature that state no multiplicity. It is not the
// default of a feature in general — that is DefaultMultiplicityOf.
func AssumedRange() Range {
	return Range{
		Lower: Bound{Value: 1, Known: true},
		Upper: Bound{Value: 1, Known: true},
	}
}

// UnboundedRange is the usual default multiplicity of a feature that declares
// and inherits none: [0..*] (KerML 1.1 §7.4.12, §7.4.5.2; SysML v2 §7.6.3).
func UnboundedRange() Range {
	return Range{
		Lower: Bound{Value: 0, Known: true},
		Upper: Bound{Infinite: true, Known: true},
	}
}

// ImplicitMultiplicityApplies reports whether a SysML usage metaclass takes
// [1..1] unless a subset, redefinition, reference, or cross-subsetting targets a type-owned feature.
func (m *Model) ImplicitMultiplicityApplies(sym *symbols.Symbol) bool {
	if sym == nil || m == nil || m.isKerMLDoc(sym) {
		return false
	}
	if !featureOwnedByType(sym) || sym.Keyword() == "feature" {
		return false
	}
	if sym.Recorded() {
		if sym.Facts.Node == symbols.NodeSubject {
			return false
		}
		if kind, ok := sym.UsageKind(); ok && (kind == ast.UsageSubject || kind == ast.UsageObjective) {
			return false
		}
	}
	if IsSubjectUsage(sym) || sym.Keyword() == "subject" || sym.Keyword() == "objective" {
		return false
	}
	if usage, ok := sym.Decl.(*ast.Usage); ok && usage.Kind == ast.UsageObjective {
		return false
	}
	if _, ok := implicitMultiplicityMetaclasses[sysmlMetaclassName(sym)]; !ok && !isNamedTriggerPayload(sym) {
		// A trigger's named payload is a ReferenceUsage that takes the default all the same, as the tree writes it.
		return false
	}
	if sym.Decl == nil {
		for _, kind := range implicitMultiplicityRelationshipKinds {
			for _, target := range m.RecordedRelationshipTargets(sym, kind) {
				if withholdsImplicitMultiplicityBy(kind, target) {
					return false
				}
			}
		}
	} else {
		for _, rel := range RelationshipsOf(sym) {
			if rel == nil || rel.Target == nil || !isImplicitMultiplicityRelationship(rel.Kind) {
				continue
			}
			if withholdsImplicitMultiplicityBy(rel.Kind, m.RelationshipTarget(sym, rel)) {
				return false
			}
		}
	}
	return true
}

var implicitMultiplicityMetaclasses = map[string]struct{}{
	"AttributeUsage":   {},
	"EnumerationUsage": {},
	"ItemUsage":        {},
	"PartUsage":        {},
	"ViewUsage":        {},
	"RenderingUsage":   {},
	"PortUsage":        {},
}

var implicitMultiplicityRelationshipKinds = [...]ast.RelationshipKind{
	ast.RelSubsets,
	ast.RelRedefines,
	ast.RelReferences,
	ast.RelCrosses,
}

func isImplicitMultiplicityRelationship(kind ast.RelationshipKind) bool {
	for _, candidate := range implicitMultiplicityRelationshipKinds {
		if kind == candidate {
			return true
		}
	}
	return false
}

// withholdsImplicitMultiplicityBy reports whether a relationship of kind to target
// withholds the implicit [1..1]: a redefinition always, whatever it redefines (the
// redefining feature takes the redefined one's multiplicity, KerML 1.1 §7.3.4.5);
// a subsetting, reference or cross-subsetting when its target is a type-owned feature.
func withholdsImplicitMultiplicityBy(kind ast.RelationshipKind, target *symbols.Symbol) bool {
	if kind == ast.RelRedefines {
		return target == nil || target.Kind != symbols.SymbolMetadataUsage
	}
	return withholdsImplicitMultiplicity(target)
}

func withholdsImplicitMultiplicity(target *symbols.Symbol) bool {
	return target != nil && target.Kind != symbols.SymbolMetadataUsage && featureOwnedByType(target)
}

// featureOwnedByType reports whether a feature is owned by a definition or
// usage rather than by a package or namespace.
func featureOwnedByType(sym *symbols.Symbol) bool {
	if sym == nil || sym.OwnerScope == nil {
		return false
	}
	owner := sym.OwnerScope.Owner()
	if owner == nil {
		return false
	}
	switch owner.Kind {
	case symbols.SymbolPackage, symbols.SymbolNamespace:
		return false
	}
	return true
}

// EffectiveParameterRange is the multiplicity a parameter is held to
// (SysML v2 §7.6.3): what its redefinition chain and related features declare,
// the implicit [1..1] where it qualifies, else [0..*].
func (m *Model) EffectiveParameterRange(sym *symbols.Symbol) Range {
	if sym == nil {
		return UnboundedRange()
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.paramRanges[sym]; ok {
		return cached
	}
	r := m.EffectiveParameterRangeAlong(m.ParameterRedefinitionChain(sym))
	if m.computingRedefinedFeatures == 0 {
		journal(m, m.paramRanges, sym, sym.Decl)
		m.paramRanges[sym] = r
	}
	return r
}

// EffectiveParameterRangeAlong is EffectiveParameterRange over an explicit
// redefinition chain; the ranges of all subsetted and redefined features
// intersect (KerML 1.0 §7.3.4.4, §7.3.4.5).
func (m *Model) EffectiveParameterRangeAlong(chain []*symbols.Symbol) Range {
	if len(chain) == 0 {
		return UnboundedRange()
	}
	if r, ok := m.rangeWalkAlong(chain).rangeOf(chain[0]); ok {
		return r
	}
	return UnboundedRange()
}

// InheritedMultiplicityOf is the range a feature declaring no multiplicity takes from the features
// it redefines or subsets (KerML 1.1 §7.3.4.5), ok=false when none of them declares one.
func (m *Model) InheritedMultiplicityOf(sym *symbols.Symbol) (Range, bool) {
	if sym == nil {
		return Range{}, false
	}
	if _, declared := m.MultiplicityOf(sym); declared || m.ImplicitMultiplicityApplies(sym) {
		return Range{}, false
	}
	defer m.own(sym).LeaveDoc()
	w := m.rangeWalkAlong(m.ParameterRedefinitionChain(sym))
	r, ok := w.rangeOf(sym)
	return r, ok && w.declared
}

func (m *Model) rangeWalkAlong(chain []*symbols.Symbol) *rangeWalk {
	w := &rangeWalk{m: m, next: make(map[*symbols.Symbol]*symbols.Symbol, len(chain)), visited: map[*symbols.Symbol]bool{}}
	for i := 0; i+1 < len(chain); i++ {
		w.next[chain[i]] = chain[i+1]
	}
	return w
}

// rangeWalk intersects ranges along a redefinition chain and its relationships,
// visiting each feature once; declared records that one of them wrote its range.
type rangeWalk struct {
	m        *Model
	next     map[*symbols.Symbol]*symbols.Symbol
	visited  map[*symbols.Symbol]bool
	declared bool
}

func (w *rangeWalk) rangeOf(p *symbols.Symbol) (Range, bool) {
	if w.visited[p] {
		return Range{}, false
	}
	w.visited[p] = true
	if r, ok := w.m.MultiplicityOf(p); ok {
		w.declared = true
		return r, true
	}
	if w.m.ImplicitMultiplicityApplies(p) {
		return AssumedRange(), true
	}
	var acc Range
	found := false
	for _, t := range w.targets(p) {
		r, ok := w.rangeOf(t)
		if !ok {
			continue
		}
		if found {
			acc = acc.Intersect(r)
		} else {
			acc, found = r, true
		}
	}
	return acc, found
}

// targets lists the related features p's range is read from, then the next of
// the redefinition chain.
func (w *rangeWalk) targets(p *symbols.Symbol) []*symbols.Symbol {
	var targets []*symbols.Symbol
	if p.Decl == nil {
		for _, kind := range implicitMultiplicityRelationshipKinds {
			targets = append(targets, w.m.RecordedRelationshipTargets(p, kind)...)
		}
	} else {
		for _, rel := range RelationshipsOf(p) {
			if rel == nil || rel.Target == nil || !isImplicitMultiplicityRelationship(rel.Kind) {
				continue
			}
			if target := w.m.RelationshipTarget(p, rel); target != nil {
				targets = append(targets, target)
			}
		}
	}
	if n, ok := w.next[p]; ok {
		targets = append(targets, n)
	}
	return targets
}

// EffectiveMultiplicityOf returns the multiplicity governing a feature symbol: the
// one it declares, or its default (DefaultMultiplicityOf) when it declares none.
func (m *Model) EffectiveMultiplicityOf(sym *symbols.Symbol) Range {
	if r, ok := m.MultiplicityOf(sym); ok {
		return r
	}
	return m.DefaultMultiplicityOf(sym)
}

// DefaultMultiplicityOf is the multiplicity of a feature that declares and inherits
// none: the usual default [0..*] (KerML 1.1 §7.4.12, §7.4.5.2; SysML v2 §7.6.3), or
// the implicit [1..1] of an eligible SysML usage (ImplicitMultiplicityApplies) and of
// an end feature — every SysML end (SysML v2 §7.13.1), and a KerML end of a binary
// association or connector, whose ends redefine the [1..1] ends of BinaryLink.
func (m *Model) DefaultMultiplicityOf(sym *symbols.Symbol) Range {
	if m.ImplicitlyDeclaresOne(sym) {
		return AssumedRange()
	}
	return UnboundedRange()
}

// ImplicitlyDeclaresOne reports whether a feature declaring no multiplicity has the
// implicit [1..1] declared for it: an eligible SysML usage or an end feature.
func (m *Model) ImplicitlyDeclaresOne(sym *symbols.Symbol) bool {
	return m.ImplicitMultiplicityApplies(sym) || m.endDefaultsToOne(sym)
}

// endDefaultsToOne reports whether an end feature declaring no multiplicity is
// held to [1..1]: in SysML always, in KerML when it is one of exactly two ends of
// an association or connector, which redefine BinaryLink's source and target.
func (m *Model) endDefaultsToOne(sym *symbols.Symbol) bool {
	if sym == nil || m == nil || !DeclaresEndFeature(sym) {
		return false
	}
	if !m.isKerMLDoc(sym) {
		return true
	}
	if sym.OwnerScope == nil {
		return false
	}
	owner := sym.OwnerScope.Owner()
	return m.IsAssociationOrConnector(owner) && len(m.EndFeatures(owner)) == 2
}

// DeclaresEndFeature reports whether a feature is a connector end or carries the
// `end` modifier.
func DeclaresEndFeature(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	switch d := sym.Decl.(type) {
	case *ast.ConnectorEnd:
		return true
	case *ast.Usage:
		return d.IsEnd
	}
	return false
}

// AtMostOne reports whether the range is known to admit no more than one value,
// as `[1]` and `[0..1]` do; an unknown or unbounded upper bound is not.
func (r Range) AtMostOne() bool {
	return r.Upper.Known && !r.Upper.Infinite && r.Upper.Value <= 1
}

// AllowsNone reports whether the range admits no value at all: a known lower
// bound of 0, as `[0..1]` and `[*]` declare.
func (r Range) AllowsNone() bool {
	return r.Lower.Known && !r.Lower.Infinite && r.Lower.Value == 0
}

// IsOptionalParameter reports whether a parameter may be left without an
// argument: its declared multiplicity admits no value (KerML 1.0 §7.4.7.2, an
// input parameter with lower bound 0). One declaring none holds one value.
func (m *Model) IsOptionalParameter(usage *ast.Usage) bool {
	if usage == nil {
		return false
	}
	r, ok := m.multiplicityRange(usage.Multiplicity)
	return ok && r.AllowsNone()
}

// Intersect returns the range both ranges allow: the greater lower bound and the
// lesser upper bound, an unknown bound deferring to a known one.
func (r Range) Intersect(o Range) Range {
	return Range{Lower: greaterBound(r.Lower, o.Lower), Upper: lesserBound(r.Upper, o.Upper)}
}

func greaterBound(a, b Bound) Bound {
	switch {
	case !a.Known:
		return b
	case !b.Known, a.Infinite:
		return a
	case b.Infinite, b.Value > a.Value:
		return b
	}
	return a
}

func lesserBound(a, b Bound) Bound {
	switch {
	case !a.Known:
		return b
	case !b.Known, b.Infinite:
		return a
	case a.Infinite, b.Value < a.Value:
		return b
	}
	return a
}

// CountViolation returns why count values do not conform to the range, phrased
// for a diagnostic, or "" when they conform or a bound is not evaluable. It is
// the one wording for a count against a multiplicity, shared by the static
// check on a bound value and the runtime check on a materialized default.
func (r Range) CountViolation(count int64) string {
	if r.Upper.Known && !r.Upper.Infinite && count > r.Upper.Value {
		return fmt.Sprintf("%d value(s) bound to a feature with multiplicity upper bound %d", count, r.Upper.Value)
	}
	if r.Lower.Known && !r.Lower.Infinite && count < r.Lower.Value {
		return fmt.Sprintf("%d value(s) bound to a feature with multiplicity lower bound %d", count, r.Lower.Value)
	}
	return ""
}

// HeldViolation is CountViolation for a value whose count is only bounded: reported where even
// its fewest values exceed the upper bound, or its most fall short of the lower.
func (r Range) HeldViolation(held Range) string {
	if n, ok := held.Exactly(); ok {
		return r.CountViolation(n)
	}
	if r.Upper.Known && !r.Upper.Infinite && held.Lower.Known && (held.Lower.Infinite || held.Lower.Value > r.Upper.Value) {
		fewest := "at least " + held.Lower.Text()
		if held.Lower.Infinite {
			fewest = fmt.Sprintf("more than %d", int64(math.MaxInt64))
		}
		return fmt.Sprintf("%s value(s) bound to a feature with multiplicity upper bound %d", fewest, r.Upper.Value)
	}
	if r.Lower.Known && !r.Lower.Infinite && held.Upper.Known && !held.Upper.Infinite && held.Upper.Value < r.Lower.Value {
		return fmt.Sprintf("at most %d value(s) bound to a feature with multiplicity lower bound %d", held.Upper.Value, r.Lower.Value)
	}
	return ""
}

// AdmitsMore reports whether the range certainly admits more than count values.
func (r Range) AdmitsMore(count int64) bool {
	return r.Upper.Known && (r.Upper.Infinite || count < r.Upper.Value)
}

// MayAdmitMore reports whether the range does not certainly cap the values at count:
// it admits more, or its upper bound is not evaluable.
func (r Range) MayAdmitMore(count int64) bool {
	return !r.Upper.Known || r.AdmitsMore(count)
}

// Exactly is the one count the range admits, ok where both bounds are that finite count.
func (r Range) Exactly() (int64, bool) {
	if !r.Lower.Known || !r.Upper.Known || r.Lower.Infinite || r.Upper.Infinite || r.Lower.Value != r.Upper.Value {
		return 0, false
	}
	return r.Lower.Value, true
}

// HasBounds reports whether the range is exactly lower..upper — the spec's
// multiplicityHasBounds (SysML v2 8.3.3.1). ok is false when a bound is not
// evaluable, so callers can skip the check.
func (r Range) HasBounds(lower, upper int64) (holds bool, ok bool) {
	if !r.Lower.Known || !r.Upper.Known {
		return false, false
	}
	if r.Lower.Infinite || r.Upper.Infinite {
		return false, true
	}
	return r.Lower.Value == lower && r.Upper.Value == upper, true
}

// Text renders the range in multiplicity notation: `[1]`, `[0..1]`, `[1..*]`.
// A bound that is not evaluable renders as `?`.
func (r Range) Text() string {
	lower, upper := r.Lower.Text(), r.Upper.Text()
	if lower == upper && r.Lower.Known && !r.Lower.Infinite {
		return "[" + lower + "]"
	}
	return "[" + lower + ".." + upper + "]"
}

// Text renders one bound: a number, `*`, or `?` when it is not evaluable.
func (b Bound) Text() string {
	switch {
	case !b.Known:
		return "?"
	case b.Infinite:
		return "*"
	}
	return strconv.FormatInt(b.Value, 10)
}

// LowerLeUpper reports whether a range's lower bound does not exceed its upper
// bound. It returns ok=false when either bound is unknown (not evaluable), so
// callers can skip the check. An infinite upper always satisfies the ordering;
// an infinite lower is only valid when the upper is also infinite.
func (r Range) LowerLeUpper() (valid bool, ok bool) {
	if !r.Lower.Known || !r.Upper.Known {
		return false, false
	}
	if r.Upper.Infinite {
		return true, true
	}
	if r.Lower.Infinite {
		// finite upper with infinite lower is invalid.
		return false, true
	}
	return r.Lower.Value <= r.Upper.Value, true
}
