package runtime

import (
	"fmt"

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
		if second != "" && first == name {
			return fmt.Errorf("feature value %s.%s: %w: %s states a value that %s, stating another, does not hold",
				inst.Type.Name, second, ErrMultiplicityViolation, second, name)
		}
		if second != "" {
			return fmt.Errorf("feature value %s.%s: %w: %s states a value other than the one %s gives %s, which holds at most one",
				inst.Type.Name, second, ErrMultiplicityViolation, second, first, name)
		}
	}
	return nil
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
		// A name inst declares no feature for is no part; the binding naming it reports that. Nor is one holding data.
		if fv := inst.FeatureValues[naming[1]]; fv == nil || fv.Feature == nil || ctx.holdsData(fv.Feature) {
			continue
		}
		// A named part stating another's object (`part z = y;`) names that one.
		names := naming[1]
		for seen := map[string]bool{}; !seen[names]; {
			seen[names] = true
			feat := inst.FeatureValues[names].Feature
			if stated := ctx.statedSibling(inst, feat); stated != "" && !feat.defaultIsFallback() && inst.FeatureValues[stated] != nil {
				names = stated
			}
		}
		switch {
		case first == "":
			first, part = naming[0], names
		case names != part:
			return first, naming[0]
		}
	}
	return first, ""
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

// boundToData reports a data feature of inst that a binding binds to another: it holds that one's value as one stated.
func (ctx *Context) boundToData(inst *Instance, feat *EffectiveFeature) bool {
	return ctx.holdsData(feat) && len(ctx.boundSiblings(inst, feat.Name)) > 0
}
