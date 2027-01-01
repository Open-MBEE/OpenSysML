package runtime

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// gatheredKey is a feature of a checked element whose subsetters are being read.
type gatheredKey struct {
	owner *symbols.Symbol
	name  string
}

// gathered is what the features subsetting one feature of a checked element hold: values
// and the reads the model leaves undetermined, in declaration order.
type gathered struct {
	held []Value
	// read is the surest value each subsetter read so far holds, if any: one reached along two paths
	// adds its values once.
	read map[*symbols.Symbol][]Value
	// shared is the surest value subsetters another path added hold, if any.
	shared []Value
	// uncounted reports a `default` that may apply and cannot be evaluated: no multiplicity says how
	// many values there are.
	uncounted bool
}

// surest is the one of vals that says most surely that there is a value, if any.
func surest(vals ...Value) []Value {
	if i := slices.IndexFunc(vals, certainlyNonEmpty); i >= 0 {
		return vals[i : i+1 : i+1]
	}
	return vals[:min(len(vals), 1):min(len(vals), 1)]
}

// gatheredValue reads name, a feature of the checked element stating no value, as the values its
// subsetters hold (KerML 1.1 §7.3.4.4), before its `default` (§7.4.11); ok is false when none holds any.
func (ec *EvalContext) gatheredValue(name string) (val Value, ok bool, err error) {
	feat, own := ec.features[name]
	if !own || !feat.gathers() || ec.resolving[name] {
		return Value{}, false, nil
	}
	// An object holding the feature gathers its subsetters itself.
	if performerHoldsFeature(ec.ctx, ec.self, feat.held) || performerHoldsFeature(ec.ctx, ec.occurrence, feat.held) {
		return Value{}, false, nil
	}
	if len(ec.ctx.subsettersOf(feat.owner, name)) == 0 {
		return Value{}, false, nil
	}
	in := ec.checkEnv(feat.around)
	g, err := in.gather(feat.owner, name, nil)
	if err != nil {
		return Value{}, true, err
	}
	held, ok, err := in.valueOf(g, feat, name)
	if !ok || err != nil {
		return Value{}, err != nil, err
	}
	val, err = in.holdGathered(held, feat.held, name, g.uncounted)
	return val, true, err
}

// gatheredFeature is gatheredValue of the checked element's feature sym, named by its short or qualified name.
func (ec *EvalContext) gatheredFeature(sym *symbols.Symbol) (Value, bool, error) {
	if ec.features[sym.Name].held != sym {
		return Value{}, false, nil
	}
	return ec.gatheredValue(sym.Name)
}

// gathers reports a feature whose subsetters give it its values: one stating none but a `default`.
func (f scopedExpr) gathers() bool {
	return f.owner != nil && f.held != nil && (!f.valued || f.fallback)
}

// beginCheck marks the frames pushed so far as those the checked element's features are read over.
func (ec *EvalContext) beginCheck() {
	frames := len(ec.frames)
	ec.checkFrames = &frames
}

// checkEnv is the environment the checked element's own features are read in: around when a nested
// check's features mask them, without the frames an expression's body pushed.
func (ec *EvalContext) checkEnv(around *conditionEnv) *EvalContext {
	if ec.gathering == nil {
		ec.gathering = make(map[gatheredKey]bool)
	}
	if around != nil {
		return ec.inEnv(around)
	}
	frames := ec.frames
	if start := ec.checkFrames; start != nil && *start < len(frames) {
		frames = frames[:*start:*start]
	}
	return ec.over(ec.scope, frames)
}

// valueOf is what the subsetters of the feature feat, named name, give it; ok is false where they
// hold none and its `default` or declaration does. Where they may hold none, either may.
func (ec *EvalContext) valueOf(g *gathered, feat scopedExpr, name string) (held []Value, ok bool, err error) {
	sure := surest(slices.Concat(g.held, g.shared)...)
	if len(sure) == 0 {
		return nil, false, nil
	}
	if !feat.valued || certainlyNonEmpty(sure[0]) {
		return g.held, true, nil
	}
	fallback, counted, err := ec.fallbackCount(feat, name)
	if err != nil {
		return nil, false, err
	}
	g.uncounted = g.uncounted || !counted
	return []Value{eitherValue(g, sure[0], fallback)}, true, nil
}

// fallbackCount is how many values the `default` of feat, named name, gives where it applies; counted
// is false for one that cannot be evaluated, which may not apply. A value feat cannot hold is an error.
func (ec *EvalContext) fallbackCount(feat scopedExpr, name string) (count semantics.Range, counted bool, err error) {
	bound, ok := ec.valuedFeature(name)
	if !ok {
		return openRange(), false, nil
	}
	// Only the count is kept: no feature holds the objects the `default` makes.
	_, rollback := ec.ctx.beginJournal()
	defer rollback()
	val, err := ec.evaluatedFeature(bound, name)
	if err != nil {
		if endsRun(err) {
			return semantics.Range{}, false, err
		}
		return openRange(), false, nil
	}
	val, err = ec.conformFeature(bound, val)
	return countOf(val), true, err
}

// eitherValue is the undetermined value of a feature whose subsetters may hold none, open as they
// are: at least one value of theirs, or the fallback values its `default` gives.
func eitherValue(g *gathered, open Value, fallback semantics.Range) Value {
	count := semantics.CountRange(0)
	for _, v := range g.held {
		count = count.Plus(countOf(v))
	}
	if len(g.shared) == 0 {
		count.Lower = semantics.CountRange(min(1, fewestOf(fallback))).Lower
	}
	if most := count.Upper; most.Known && !most.Infinite {
		if upper := fallback.Upper; !upper.Known || upper.Infinite || upper.Value > most.Value {
			count.Upper = upper
		}
	}
	return open.Undetermined().counting(count)
}

// gather is what each feature of owner subsetting the named one holds, in declaration order,
// beyond the subsetters read already.
func (ec *EvalContext) gather(owner *symbols.Symbol, name string, read map[*symbols.Symbol][]Value) (*gathered, error) {
	key := gatheredKey{owner, name}
	if ec.gathering[key] {
		return nil, fmt.Errorf("%w: %s subsets itself", ErrCyclicFeatureValue, name)
	}
	ec.gathering[key] = true
	defer delete(ec.gathering, key)
	g := &gathered{read: make(map[*symbols.Symbol][]Value, len(read))}
	maps.Copy(g.read, read)
	subsetters := ec.ctx.subsettersOf(owner, name)
	for i := range subsetters {
		sub := &subsetters[i]
		if holds, seen := g.read[sub.Symbol]; seen {
			g.shared = surest(slices.Concat(g.shared, holds)...)
			continue
		}
		if ec.ctx.readThroughAnother(owner, sub, subsetters) {
			continue
		}
		part, err := ec.gatherFrom(owner, sub, g.read)
		if err != nil {
			return nil, err
		}
		g.held = append(g.held, part.held...)
		maps.Copy(g.read, part.read)
		g.read[sub.Symbol] = surest(slices.Concat(part.held, part.shared)...)
		g.shared = surest(slices.Concat(g.shared, part.shared)...)
		g.uncounted = g.uncounted || part.uncounted
	}
	return g, nil
}

// readThroughAnother reports a subsetter whose values another of subsetters holds: one that other
// redefines, or one subsetting it.
func (ctx *Context) readThroughAnother(owner *symbols.Symbol, sub *EffectiveFeature, subsetters []EffectiveFeature) bool {
	for i := range subsetters {
		other := &subsetters[i]
		if other.Symbol == sub.Symbol {
			continue
		}
		if slices.Contains(ctx.redefinedFeatures(other.Symbol, owner), sub.Symbol) {
			return true
		}
		if ctx.directlySubsets(owner, sub, other) && !ctx.directlySubsets(owner, other, sub) {
			return true
		}
	}
	return false
}

// directlySubsets reports whether sub, a feature of owner, directly subsets general.
func (ctx *Context) directlySubsets(owner *symbols.Symbol, sub, general *EffectiveFeature) bool {
	for _, feat := range ctx.subsettersOf(owner, general.Name) {
		if feat.Symbol == sub.Symbol {
			return true
		}
	}
	return false
}

// gatherFrom is what sub, a feature of owner, holds: what the check binds or the feature states,
// else what its own subsetters hold, else its `default` or its declaration.
func (ec *EvalContext) gatherFrom(owner *symbols.Symbol, sub *EffectiveFeature, read map[*symbols.Symbol][]Value) (*gathered, error) {
	if val, ok, err := ec.Lookup(sub.Name); ok || err != nil {
		return ec.gatheredFrom(val, err)
	}
	feat := ec.features[sub.Name]
	if !feat.valued || feat.fallback {
		below, err := ec.gather(owner, sub.Name, read)
		if err != nil {
			return nil, err
		}
		held, ok, err := ec.valueOf(below, feat, sub.Name)
		if err != nil {
			return nil, err
		}
		if ok {
			below.held = held
			return below, nil
		}
	}
	if val, ok, err := ec.valuedFeatureValue(sub.Name); ok {
		return ec.gatheredFrom(val, err)
	}
	if ec.resolving[sub.Name] {
		return nil, fmt.Errorf("%w: %s subsets itself", ErrCyclicFeatureValue, sub.Name)
	}
	if val, ok := ec.openConditionInput(sub.Name); ok {
		return ec.gatheredFrom(val, nil)
	}
	val, err := ec.declarationValue(sub.Symbol, sub.Name, sub.Name)
	var unset *NoValueError
	if errors.As(err, &unset) && unset.Feature == sub.Name {
		val, err = ec.undeterminedFeature(sub.Symbol, sub.Name), nil
	}
	return ec.gatheredFrom(val, err)
}

// gatheredFrom is what a subsetter read as val holds; an unknown value of count zero is none.
func (ec *EvalContext) gatheredFrom(val Value, err error) (*gathered, error) {
	if err != nil {
		return nil, err
	}
	held, err := ec.ctx.HeldElements(val)
	if err != nil {
		return nil, err
	}
	if err := ec.ctx.chargeElements(int64(len(held))); err != nil {
		return nil, err
	}
	return &gathered{held: slices.DeleteFunc(slices.Clone(held), certainlyEmpty)}, nil
}

// holdGathered holds the values gathered as those of sym: a unique feature holds each once, and
// values its lower bound asks for beyond them are undetermined, unless uncounted, at no fixed position.
func (ec *EvalContext) holdGathered(held []Value, sym *symbols.Symbol, name string, uncounted bool) (Value, error) {
	unique := ec.ctx.model.semantics.IsUnique(sym)
	if unique {
		held = ec.ctx.distinctValues(held)
	}
	count, leading := semantics.CountRange(0), len(held)
	for i, v := range held {
		count = count.Plus(countOf(v))
		if v.Kind == ValUndetermined {
			leading = min(leading, i)
		}
	}
	open := leading < len(held)
	if unique && open {
		count.Lower = ec.ctx.fewestDistinct(held)
	}
	mult := ec.ctx.featureMultiplicity(sym, ec.ctx.findOwnerType(sym))
	short := !uncounted && count.Lower.Value < fewestOf(mult)
	if !open && !short {
		return ec.conformBodyDeclared(sym, sequenceOf(held))
	}
	if short {
		count = semantics.Range{Lower: semantics.CountRange(fewestOf(mult)).Lower, Upper: openRange().Upper}
		held = append(slices.Clone(held), undeterminedFeatureValue(noValueReason(name), openRange(), sym))
	}
	if stated, ok := ec.ctx.statedMultiplicity(sym); ok {
		if msg := stated.HeldViolation(count); msg != "" {
			return Value{}, fmt.Errorf("feature value %s: %w: %s", ec.ctx.QualifiedName(sym), ErrMultiplicityViolation, msg)
		}
		if upper := stated.Upper; !uncounted && upper.Known && !upper.Infinite && (count.Upper.Infinite || count.Upper.Value > upper.Value) {
			count.Upper = upper
		}
	}
	val := undeterminedElements(held)
	u := val.Undetermined()
	u.count = count
	switch {
	case short:
		u.positions = nil
	case unique:
		// An open value may equal a later one, which then holds no position of its own.
		u.positions = held[:leading:leading]
	}
	return val, nil
}

// fewestDistinct is the fewest values a unique feature holding held has: each known one once,
// an open one possibly equal to one of them.
func (ctx *Context) fewestDistinct(held []Value) semantics.Bound {
	var known []Value
	var some bool
	for _, v := range held {
		known = append(known, knownElementsOf(v)...)
		some = some || certainlyNonEmpty(v)
	}
	fewest := int64(len(ctx.distinctValues(known)))
	if some {
		fewest = max(fewest, 1)
	}
	return semantics.CountRange(fewest).Lower
}

// distinctValues keeps the first of each value of els, and every undetermined one.
func (ctx *Context) distinctValues(els []Value) []Value {
	seen := make(map[valueKey]bool, len(els))
	out := make([]Value, 0, len(els))
	for _, v := range els {
		if v.Kind == ValUndetermined {
			out = append(out, v)
			continue
		}
		key := ctx.valueKey(v)
		if !seen[key] {
			seen[key] = true
			out = append(out, v)
		}
	}
	return out
}
