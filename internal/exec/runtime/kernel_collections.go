package runtime

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"maps"
	"slices"
)

// kernelCollectionRead answers a read of a Kernel collection the shape leaves out from the
// shape features that subset it (KerML 1.0 §7.3.4.4); the second result is whether name is one.
func (ctx *Context) kernelCollectionRead(inst *Instance, name string, open *openPopulation) (*FeatureValue, bool, error) {
	sym, ok := ctx.kernelCollection(inst.Type, name)
	if !ok {
		return nil, false, nil
	}
	fv, err := ctx.kernelCollectionValue(inst, sym, open)
	return fv, true, err
}

// kernelCollection is the Kernel-tier `[0..*]` collection of typ that name reads, if the library
// defines it by subsetting alone (no `inverse of`, `unions`, own value, lower bound or frame root).
func (ctx *Context) kernelCollection(typ *symbols.Symbol, name string) (*symbols.Symbol, bool) {
	if ctx == nil || typ == nil {
		return nil, false
	}
	sym, found := ctx.model.semantics.LookupMember(typ, name)
	if !found || sym == nil || !sym.DeclaresUsage() || !ctx.libraryTier(sym).Frame() {
		return nil, false
	}
	sem := ctx.model.semantics
	if sem.FrameRoot(typ, sym) || semantics.IsParameter(sym) || sem.HeldByValue(sym) {
		return nil, false
	}
	for _, kind := range []program.RelationshipKind{program.RelInverseOf, program.RelUnions} {
		if len(ctx.relationshipsOfKind(sym, kind)) > 0 {
			return nil, false
		}
	}
	if !ctx.intersectsOnlySubsetted(sym) || ctx.extractDefaultValue(sym) != nil {
		return nil, false
	}
	mult := ctx.featureMultiplicity(sym, typ)
	if !mult.Upper.Infinite && (!mult.Upper.Known || mult.Upper.Value <= 1) {
		return nil, false
	}
	if !mult.Lower.Known || mult.Lower.Infinite || mult.Lower.Value != 0 {
		return nil, false
	}
	return sym, true
}

// derivesKernelCollection reports whether a read of name on inst, absent from its
// feature values, is answered by kernelCollectionRead.
func (ctx *Context) derivesKernelCollection(inst *Instance, name string) bool {
	if inst == nil {
		return false
	}
	_, ok := ctx.kernelCollection(inst.Type, name)
	return ok
}

// kernelCollectionValue unions, in shape order, what the shape features subsetting sym hold on
// inst (each object once unless nonunique); an open subsetter on a model-level read leaves it open.
func (ctx *Context) kernelCollectionValue(inst *Instance, sym *symbols.Symbol, open *openPopulation) (*FeatureValue, error) {
	feat := ctx.effectiveFeature(sym.Name, sym, inst.Type)
	if val, ok := ctx.timeOrderOpen(inst, sym, &feat); ok {
		return &FeatureValue{Feature: &feat, Values: val, Materialized: true}, nil
	}
	// What the run recorded leads: the successions that fired, the transfers that completed.
	held, _, err := ctx.recordedValues(inst, sym)
	if err != nil {
		return nil, err
	}
	values, stopped, err := ctx.shapeContributions(inst, sym, &feat, held, open)
	if err != nil {
		return nil, err
	}
	return &FeatureValue{Feature: &feat, Values: ctx.collectionOf(&feat, values), Materialized: !stopped}, nil
}

// shapeContributions unions onto held, in shape order, what the shape features of inst
// subsetting the Kernel collection sym hold (KerML 1.0 §7.3.4.4), each object once unless
// feat is nonunique. A non-nil open records an open subsetter on a model-level read instead
// of making up its lower bound, with the values before it as the positions the model fixes;
// the second result reports that it did.
func (ctx *Context) shapeContributions(inst *Instance, sym *symbols.Symbol, feat *EffectiveFeature, held []Value, open *openPopulation) ([]Value, bool, error) {
	var values []Value
	var seen map[int64]bool
	stopped, atLeast := false, int64(0)
	add := func(elements []Value) {
		if feat.Unique {
			values, seen = appendUniqueInstances(values, elements, seen)
		} else {
			values = append(values, elements...)
		}
	}
	add(held)
	fixed := -1
	for _, shape := range ctx.shapeSubsettersOf(inst, sym) {
		var sub *openPopulation
		if open != nil {
			sub = &openPopulation{}
		}
		fv, err := inst.getFeatureValue(ctx, shape.Name, sub)
		if err != nil {
			return nil, false, err
		}
		if sub != nil && sub.Stopped {
			if !stopped {
				stopped, fixed = true, len(values)
			}
			atLeast = max(atLeast, int64(len(sub.Contributed)), sub.AtLeast, fewestOf(shape.Multiplicity))
			add(sub.Contributed)
			continue
		}
		held, err := ctx.HeldElements(fv.HeldValue())
		if err != nil {
			return nil, false, err
		}
		add(held)
	}
	if stopped {
		open.Stopped, open.Contributed, open.AtLeast, open.Fixed = true, values, atLeast, fixed
	}
	if err := ctx.chargeElements(int64(len(values))); err != nil {
		return nil, false, err
	}
	return values, stopped, nil
}

// shapeSubsettersOf lists the shape features of inst, through every type classifying it,
// that transitively subset the Kernel collection sym, in shape order and once per name.
func (ctx *Context) shapeSubsettersOf(inst *Instance, sym *symbols.Symbol) []*EffectiveFeature {
	var out []*EffectiveFeature
	var seen map[string]bool
	types := inst.types()
	if len(types) > 1 {
		seen = make(map[string]bool)
	}
	for _, typ := range types {
		features := ctx.FeaturesOf(typ)
		for i := range features {
			shape := &features[i]
			if shape.Symbol == nil || seen[shape.Name] || !ctx.subsetsTransitively(shape.Symbol, typ, sym) {
				continue
			}
			if seen != nil {
				seen[shape.Name] = true
			}
			out = append(out, shape)
		}
	}
	// A member the object holds outside its shape (a library parameter the run
	// filled, such as a loop's `body`) contributes like any other subsetter.
	for _, name := range slices.Sorted(maps.Keys(inst.FeatureValues)) {
		fv := inst.FeatureValues[name]
		if fv == nil || fv.Feature == nil || fv.Feature.Symbol == nil || seen[name] || fv.Feature.Symbol == sym {
			continue
		}
		if slices.ContainsFunc(out, func(f *EffectiveFeature) bool { return f.Name == name }) {
			continue
		}
		if !ctx.subsetsTransitively(fv.Feature.Symbol, inst.Type, sym) {
			continue
		}
		out = append(out, fv.Feature)
	}
	return out
}

// subsetsTransitively reports whether feature, a member of owner, subsets target through
// any chain of declared `:>` edges, implicit nesting subsettings and redefinitions.
func (ctx *Context) subsetsTransitively(feature, owner, target *symbols.Symbol) bool {
	key := subsettingKey{feature, owner, target}
	if subsets, ok := ctx.model.subsetsTransitively[key]; ok {
		return subsets
	}
	subsets := ctx.walkSubsetsTransitively(feature, owner, target)
	ctx.model.subsetsTransitively[key] = subsets
	return subsets
}

// subsettingKey identifies one question subsetsTransitively answers.
type subsettingKey struct {
	feature, owner, target *symbols.Symbol
}

func (ctx *Context) walkSubsetsTransitively(feature, owner, target *symbols.Symbol) bool {
	seen := map[*symbols.Symbol]bool{feature: true}
	queue := []*symbols.Symbol{feature}
	for _, restated := range ctx.unnamedRestatements(owner, feature) {
		seen[restated] = true
		queue = append(queue, restated)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, next := range [][]*symbols.Symbol{
			ctx.relatedFeatures(cur, owner, program.RelSubsets),
			ctx.redefinedFeatures(cur, owner),
			ctx.model.semantics.ImplicitSubsettings(cur),
		} {
			for _, sub := range next {
				if sub == target {
					return true
				}
				if sub != nil && !seen[sub] {
					seen[sub] = true
					queue = append(queue, sub)
				}
			}
		}
	}
	return false
}

// unnamedRestatements lists the unnamed members of owner, own and inherited, that redefine
// feature and so share its value under its name (`entry accept S;` as `entryAction`).
func (ctx *Context) unnamedRestatements(owner, feature *symbols.Symbol) []*symbols.Symbol {
	sem := ctx.model.semantics
	var out []*symbols.Symbol
	for i, source := range append([]*symbols.Symbol{owner}, sem.MemberSources(owner)...) {
		if source == nil || source.Scope == nil {
			continue
		}
		for _, member := range source.Scope.AnonymousMembers() {
			if (i > 0 && !semantics.Inheritable(member)) || !semantics.IsShapeFeature(member) {
				continue
			}
			if ctx.redefinesTransitively(member, feature) {
				out = append(out, member)
			}
		}
	}
	return out
}

// intersectsOnlySubsetted reports whether every feature sym intersects is one it also subsets,
// an intersection its subsetting alone implies (`subobjects`), so it states no further value.
func (ctx *Context) intersectsOnlySubsetted(sym *symbols.Symbol) bool {
	subsetted := map[*symbols.Symbol]bool{}
	for _, rel := range ctx.relationshipsOfKind(sym, program.RelSubsets) {
		if target := ctx.model.semantics.RelationshipTarget(sym, rel); target != nil {
			subsetted[target] = true
		}
	}
	for _, rel := range ctx.relationshipsOfKind(sym, program.RelIntersects) {
		if target := ctx.model.semantics.RelationshipTarget(sym, rel); target == nil || !subsetted[target] {
			return false
		}
	}
	return true
}
