package runtime

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// keptApart reports a feature of inst whose subsetters cannot hold its one value: their types are unrelated,
// and it and they each hold their own, or they name different declared parts, which reading them reports.
func (ctx *Context) keptApart(inst *Instance, name string) bool {
	fv := inst.FeatureValues[name]
	if fv == nil || fv.Feature == nil {
		return false
	}
	_, second := ctx.partsNamedBelow(inst, fv.Feature)
	return second != "" || ctx.unrelatedBelow(inst, fv.Feature)
}

// unrelatedBelow reports a feature of inst with features below it, holding objects, of types unrelated to its own or each other's.
func (ctx *Context) unrelatedBelow(inst *Instance, top *EffectiveFeature) bool {
	name := top.Name
	if len(ctx.boundSubsettingFeaturesOf(inst, name)) == 0 {
		return false
	}
	group := []EffectiveFeature{*top}
	for i, seen := 0, map[string]bool{name: true}; i < len(group); i++ {
		for _, sub := range ctx.holdingSubsetters(inst, group[i].Name, map[string]bool{}) {
			if !seen[sub.Name] {
				seen[sub.Name] = true
				group = append(group, sub)
			}
		}
	}
	for i, feat := range group {
		for _, other := range group[:i] {
			if !ctx.holdsData(&feat) && !ctx.holdsData(&other) && ctx.unrelatedTypes(feat.Type, other.Type) {
				return true
			}
		}
	}
	return false
}

// namesPartsApart reports the named feature of inst, or a single-valued one it subsets, with features below it
// naming different declared parts: one value cannot be both. Attributes named are data, compared by value.
func (ctx *Context) namesPartsApart(inst *Instance, name string, seen map[string]bool) error {
	fv := inst.FeatureValues[name]
	if seen[name] || fv == nil || fv.Feature == nil || fv.Feature.Symbol == nil {
		return nil
	}
	seen[name] = true
	// The topmost such feature reports, so every read below it reads the same.
	for _, above := range ctx.declaredSubsettedNamesOf(inst, fv.Feature.Symbol) {
		if err := ctx.namesPartsApart(inst, above, seen); err != nil {
			return err
		}
	}
	if fv.Feature.Scalar() && !fv.Feature.MultiplicityDefaulted && !ctx.unrelatedBelow(inst, fv.Feature) {
		first, second := ctx.partsNamedBelow(inst, fv.Feature)
		// One naming a feature of more values than it holds is refused by its count, as its own read refuses it.
		if count := ctx.namesMany(inst, second); count > 0 {
			if why := inst.FeatureValues[second].Feature.Multiplicity.CountViolation(count); why != "" {
				return &namedManyError{in: inst, feature: second,
					error: fmt.Errorf("feature value %s.%s: %w: %s", inst.Type.Name, second, ErrMultiplicityViolation, why)}
			}
		}
		if second != "" && first == name {
			return fmt.Errorf("feature value %s.%s: %w: %s states %s, which is no value of %s",
				inst.Type.Name, second, ErrSubsettingViolation, second, ctx.partNamed(inst, second), name)
		}
		if second != "" {
			return fmt.Errorf("feature value %s.%s: %w: %s states a value other than the one %s gives %s, which holds at most one",
				inst.Type.Name, second, ErrMultiplicityViolation, second, first, name)
		}
	}
	return nil
}

// namedManyError is the count refusal of a feature naming one of more values than it holds, the same from every read.
type namedManyError struct {
	error
	in      *Instance
	feature string
}

func (e *namedManyError) Unwrap() error { return e.error }

// namesMany is the most values a feature the named one of inst states or is bound whole to must hold, 0 for none of many.
func (ctx *Context) namesMany(inst *Instance, name string) int64 {
	fv := inst.FeatureValues[name]
	if fv == nil || fv.Feature == nil {
		return 0
	}
	named := ctx.boundSiblings(inst, name)
	if stated := ctx.statedSibling(inst, fv.Feature); stated != "" {
		named = append(named, stated)
	}
	var count int64
	for _, other := range named {
		if held := inst.FeatureValues[other]; held != nil && held.Feature != nil && !held.Feature.Scalar() {
			count = max(count, fewestOf(held.Feature.Multiplicity))
		}
	}
	return count
}

// partsNamedBelow names the first two features, top or ones below it, that state or are bound to different
// declared parts of inst; the second is empty where all name one.
func (ctx *Context) partsNamedBelow(inst *Instance, top *EffectiveFeature) (first, second string) {
	var named [][2]string
	if stated := ctx.statedSibling(inst, top); stated != "" && !top.defaultIsFallback() {
		named = append(named, [2]string{top.Name, stated})
	}
	named = ctx.namedBelow(inst, top.Name, named, map[string]bool{top.Name: true})
	part := ""
	for _, naming := range named {
		names := ctx.partNamed(inst, naming[1])
		switch {
		case names == "":
		case first == "":
			first, part = naming[0], names
		case names != part:
			return first, naming[0]
		}
	}
	return first, ""
}

// partNamed names the declared part of inst the named feature denotes, the first in name order of those stated as
// or bound whole to one object; "" for an undeclared name, for data, and for an optional part nothing populates.
func (ctx *Context) partNamed(inst *Instance, name string) string {
	if fv := inst.FeatureValues[name]; fv == nil || fv.Feature == nil || ctx.holdsData(fv.Feature) {
		return ""
	}
	// The names stating each name alone, so that a part stated as another names what that one does.
	statedAs := map[string][]string{}
	for other, fv := range inst.FeatureValues {
		if fv.Feature == nil || fv.Feature.defaultIsFallback() {
			continue
		}
		if stated := ctx.statedSibling(inst, fv.Feature); stated != "" {
			statedAs[stated] = append(statedAs[stated], other)
			statedAs[other] = append(statedAs[other], stated)
		}
	}
	same := map[string]bool{}
	for pending := []string{name}; len(pending) > 0; {
		name, pending = pending[0], pending[1:]
		fv := inst.FeatureValues[name]
		if same[name] || fv == nil || fv.Feature == nil {
			continue
		}
		same[name] = true
		// A named part stating another's object (`part z = y;`) names that one, as does one bound whole to it.
		pending = append(append(pending, statedAs[name]...), ctx.boundSiblings(inst, name)...)
	}
	names := slices.Sorted(maps.Keys(same))
	// One stating another of them holds that one's object and none of its own.
	if !slices.ContainsFunc(names, func(name string) bool {
		feat := inst.FeatureValues[name].Feature
		return (feat.defaultIsFallback() || ctx.statedSibling(inst, feat) == "") && !ctx.holdsNoObject(inst, name) &&
			!ctx.emptyButBound(inst, name)
	}) {
		return ""
	}
	return names[0]
}

// holdsNoObject reports an optional feature of inst that states no value, whose body binds no feature of an
// object it would hold, and that nothing writes or populates.
func (ctx *Context) holdsNoObject(inst *Instance, name string) bool {
	fv := inst.FeatureValues[name]
	return fv.Feature.Symbol != nil && ctx.optionalValueless(fv.Feature.Symbol) && !ctx.bodyBindsAFeature(fv.Feature) &&
		!fv.Written && !fv.BindingDerived && !ctx.populatedBelow(inst, name)
}

// emptyButBound reports an optional feature of inst holding no object of its own that a binding identifies whole
// with others: it holds what they do, which is nothing where none of them holds an object.
func (ctx *Context) emptyButBound(inst *Instance, name string) bool {
	fv := inst.FeatureValues[name]
	return fv.Feature.Symbol != nil && ctx.optionalValueless(fv.Feature.Symbol) && !ctx.bodyBindsAFeature(fv.Feature) &&
		!fv.Written && !ctx.populatedBelow(inst, name) && len(ctx.boundSiblings(inst, name)) > 0
}

// namedBelow adds to named, as pairs of the naming feature and the name, the declared parts the features below the
// named one of inst state or are bound to, in declaration order.
func (ctx *Context) namedBelow(inst *Instance, name string, named [][2]string, seen map[string]bool) [][2]string {
	for _, feat := range ctx.subsettingFeaturesOf(inst, name) {
		if seen[feat.Name] {
			continue
		}
		seen[feat.Name] = true
		if stated := ctx.statedSibling(inst, &feat); stated != "" && !seen[stated] {
			named = append(named, [2]string{feat.Name, stated})
		}
		for _, bound := range ctx.boundSiblings(inst, feat.Name) {
			if !seen[bound] {
				named = append(named, [2]string{feat.Name, bound})
			}
		}
		named = ctx.namedBelow(inst, feat.Name, named, seen)
	}
	return named
}

// unrelatedTypes reports two types neither of which specializes the other.
func (ctx *Context) unrelatedTypes(a, b *symbols.Symbol) bool {
	sem := ctx.model.semantics
	return a != nil && b != nil && a != b && !sem.Conforms(a, b) && !sem.Conforms(b, a)
}

// boundSiblings names the features of inst that its bindings bind whole to the named one.
func (ctx *Context) boundSiblings(inst *Instance, name string) []string {
	var out []string
	for typ := range inst.eachType {
		for _, binding := range ctx.objectBindings(typ) {
			if !wholeFeatureEnd(binding.Ends[0]) || !wholeFeatureEnd(binding.Ends[1]) || ctx.bindingStatesLinks(binding) {
				continue
			}
			switch name {
			case binding.Ends[0].Path:
				out = append(out, binding.Ends[1].Path)
			case binding.Ends[1].Path:
				out = append(out, binding.Ends[0].Path)
			}
		}
	}
	return out
}

// boundToData reports a feature of inst that a binding binds to data, its own or the other end's: it holds
// that one's value as one stated.
func (ctx *Context) boundToData(inst *Instance, feat *EffectiveFeature) bool {
	bound := ctx.boundSiblings(inst, feat.Name)
	return len(bound) > 0 && (ctx.holdsData(feat) || slices.ContainsFunc(bound, func(name string) bool {
		fv := inst.FeatureValues[name]
		return fv != nil && fv.Feature != nil && ctx.holdsData(fv.Feature)
	}))
}

// boundToStated reports a feature of inst bound whole to one stating a value: it holds that value, which
// the feature it subsets is then judged to hold or not, rather than drawing one of that feature's.
func (ctx *Context) boundToStated(inst *Instance, name string) bool {
	return slices.ContainsFunc(ctx.boundSiblings(inst, name), func(other string) bool {
		fv := inst.FeatureValues[other]
		return fv != nil && fv.Feature != nil && fv.Feature.statesValue() && !fv.Feature.defaultIsFallback()
	})
}

// fixedAbove names the single-valued feature of inst stating a value that feat, required and single-valued,
// subsets: feat holds that value whatever else it is bound to or states (KerML 1.1 §7.3.4.4); "" for none.
func (ctx *Context) fixedAbove(inst *Instance, feat *EffectiveFeature) string {
	if feat.Symbol == nil || !feat.Scalar() {
		return ""
	}
	// One stating no multiplicity and redefining none is held to one value, as where it states no value (SysML v2 §7.6.3).
	if fewestOf(feat.Multiplicity) != 1 && !ctx.declaresNoMultiplicity(feat.Symbol, inst.Type) {
		return ""
	}
	for _, name := range ctx.declaredSubsettedNamesOf(inst, feat.Symbol) {
		if above := inst.FeatureValues[name]; above != nil && above.Feature != nil && above.Feature.Scalar() &&
			above.Feature.statesValue() && !above.Feature.defaultIsFallback() {
			return name
		}
	}
	return ""
}

// declaresNoMultiplicity reports a feature of owner that neither states a multiplicity nor inherits one from what it redefines.
func (ctx *Context) declaresNoMultiplicity(sym, owner *symbols.Symbol) bool {
	if _, stated := ctx.extractMultiplicity(sym); stated || semantics.IsParameter(sym) {
		return false
	}
	_, inherited, _ := ctx.inheritedMultiplicity(sym, owner, map[*symbols.Symbol]bool{sym: true}, symbols.IsAbstract(sym))
	return !inherited
}

// boundToPartAlone reports a feature of inst that a binding binds whole to a part inst declares making its own
// object alone, or, holding objects, to data; the features bound to a connection share its connectors instead.
func (ctx *Context) boundToPartAlone(inst *Instance, name string) bool {
	own := inst.FeatureValues[name]
	objects := own != nil && own.Feature != nil && !ctx.holdsData(own.Feature)
	return slices.ContainsFunc(ctx.boundSiblings(inst, name), func(bound string) bool {
		fv := inst.FeatureValues[bound]
		if fv == nil || fv.Feature == nil {
			return false
		}
		if ctx.holdsData(fv.Feature) {
			return objects
		}
		return !ctx.model.semantics.IsConnectorObjectUsage(fv.Feature.Symbol) && ctx.makesAlone(inst, fv.Feature)
	})
}
