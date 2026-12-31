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

// gathered is what the features subsetting one feature of a checked element hold: the
// values known, and the reads the model leaves undetermined.
type gathered struct {
	known, open []Value
	// read are the subsetters read so far: one reached along two paths adds its values once.
	read map[*symbols.Symbol]bool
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
	g := &gathered{read: make(map[*symbols.Symbol]bool)}
	if err := in.gather(g, feat.owner, name); err != nil {
		return Value{}, true, err
	}
	if len(g.known) == 0 && (len(g.open) == 0 || feat.expr != nil) {
		return Value{}, false, nil
	}
	val, err = in.holdGathered(g, feat.held, name)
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
	return f.owner != nil && f.held != nil && (f.expr == nil || f.fallback)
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

// gather adds to g what each feature of owner subsetting the named one holds, in declaration order.
func (ec *EvalContext) gather(g *gathered, owner *symbols.Symbol, name string) error {
	key := gatheredKey{owner, name}
	if ec.gathering[key] {
		return fmt.Errorf("%w: %s subsets itself", ErrCyclicFeatureValue, name)
	}
	ec.gathering[key] = true
	defer delete(ec.gathering, key)
	subsetters := ec.ctx.subsettersOf(owner, name)
	for i := range subsetters {
		sub := &subsetters[i]
		if g.read[sub.Symbol] || ec.ctx.readThroughAnother(owner, sub, subsetters) {
			continue
		}
		g.read[sub.Symbol] = true
		if err := ec.gatherFrom(g, owner, sub); err != nil {
			return err
		}
	}
	return nil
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

// gatherFrom adds to g what sub, a feature of owner, holds: what the check binds or the feature states,
// else what its own subsetters hold, else its `default` or its declaration.
func (ec *EvalContext) gatherFrom(g *gathered, owner *symbols.Symbol, sub *EffectiveFeature) error {
	if val, ok, err := ec.Lookup(sub.Name); ok || err != nil {
		return g.add(ec, val, err)
	}
	feat := ec.features[sub.Name]
	if feat.expr == nil || feat.fallback {
		below := &gathered{read: maps.Clone(g.read)}
		if err := ec.gather(below, owner, sub.Name); err != nil {
			return err
		}
		if len(below.known) > 0 || len(below.open) > 0 && feat.expr == nil {
			g.known, g.open, g.read = append(g.known, below.known...), append(g.open, below.open...), below.read
			return nil
		}
	}
	if val, ok, err := ec.valuedFeatureValue(sub.Name); ok {
		return g.add(ec, val, err)
	}
	if ec.resolving[sub.Name] {
		return fmt.Errorf("%w: %s subsets itself", ErrCyclicFeatureValue, sub.Name)
	}
	if val, ok := ec.openConditionInput(sub.Name); ok {
		return g.add(ec, val, nil)
	}
	val, err := ec.declarationValue(sub.Symbol, sub.Name, sub.Name)
	var unset *NoValueError
	if errors.As(err, &unset) && unset.Feature == sub.Name {
		val, err = ec.undeterminedFeature(sub.Symbol, sub.Name), nil
	}
	return g.add(ec, val, err)
}

// add adds what a subsetter read as val holds.
func (g *gathered) add(ec *EvalContext, val Value, err error) error {
	if err != nil {
		return err
	}
	held, err := ec.ctx.HeldElements(val)
	if err != nil {
		return err
	}
	for _, v := range held {
		if v.Kind == ValUndetermined {
			g.open = append(g.open, v)
		} else {
			g.known = append(g.known, v)
		}
	}
	return ec.ctx.chargeElements(int64(len(held)))
}

// holdGathered holds the values gathered as those of sym: a unique feature holds each once, and
// values its lower bound asks for beyond them are undetermined.
func (ec *EvalContext) holdGathered(g *gathered, sym *symbols.Symbol, name string) (Value, error) {
	unique := ec.ctx.model.semantics.IsUnique(sym)
	known := g.known
	if unique {
		known = ec.ctx.distinctValues(known)
	}
	mult := ec.ctx.featureMultiplicity(sym, ec.ctx.findOwnerType(sym))
	count := int64(len(known))
	if len(g.open) == 0 && count >= fewestOf(mult) || mult.Upper.Known && !mult.Upper.Infinite && count > mult.Upper.Value {
		return ec.conformBodyDeclared(sym, sequenceOf(known))
	}
	elements := append(append([]Value{}, known...), g.open...)
	atLeast := max(fewestOf(mult), count)
	if len(g.open) == 0 {
		rest := semantics.Range{Lower: semantics.Bound{Value: atLeast - count, Known: true}, Upper: semantics.Bound{Infinite: true, Known: true}}
		elements = append(elements, undeterminedFeatureValue(noValueReason(name), rest, sym))
	}
	val := undeterminedElements(elements)
	u := val.Undetermined()
	if unique {
		// Two subsetters may hold one value, so the open ones add at least one only to none.
		if u.count.Lower.Known && u.count.Lower.Value > 0 {
			atLeast = max(atLeast, 1)
		}
		u.count.Lower = semantics.Bound{Value: atLeast, Known: true}
	}
	if mult.Upper.Known && !mult.Upper.Infinite && (u.count.Upper.Infinite || u.count.Upper.Value > mult.Upper.Value) {
		u.count.Upper = mult.Upper
	}
	return val, nil
}

// distinctValues keeps the first of each value of els.
func (ctx *Context) distinctValues(els []Value) []Value {
	seen := make(map[valueKey]bool, len(els))
	out := make([]Value, 0, len(els))
	for _, v := range els {
		key := ctx.valueKey(v)
		if !seen[key] {
			seen[key] = true
			out = append(out, v)
		}
	}
	return out
}
