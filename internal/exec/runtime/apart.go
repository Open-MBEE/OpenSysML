package runtime

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// keptApart reports a feature of inst whose subsetters cannot hold its one value: their types are unrelated,
// or they name different declared parts. It and they then each hold their own. Attributes named are data, compared
// by value, and keep nothing apart.
func (ctx *Context) keptApart(inst *Instance, name string) bool {
	fv := inst.FeatureValues[name]
	if fv == nil || fv.Feature == nil {
		return false
	}
	group := []EffectiveFeature{*fv.Feature}
	for i, seen := 0, map[string]bool{name: true}; i < len(group); i++ {
		for _, sub := range ctx.holdingSubsetters(inst, group[i].Name, map[string]bool{}) {
			if !seen[sub.Name] {
				seen[sub.Name] = true
				group = append(group, sub)
			}
		}
	}
	if len(group) < 2 {
		return false
	}
	for i, feat := range group {
		for _, other := range group[:i] {
			if !ctx.holdsData(&feat) && !ctx.holdsData(&other) && ctx.unrelatedTypes(feat.Type, other.Type) {
				return true
			}
		}
	}
	named := map[string]bool{}
	if !fv.Feature.defaultIsFallback() {
		if stated := ctx.statedSibling(inst, fv.Feature); stated != "" {
			named[stated] = true
		}
	}
	ctx.namedBelow(inst, name, named, map[string]bool{name: true})
	// A named part stating another's object (`part z = y;`) names that one.
	parts := map[string]bool{}
	for part := range named {
		// A name inst declares no feature for is no part; the binding naming it reports that. Nor is one holding data.
		if fv := inst.FeatureValues[part]; fv == nil || fv.Feature == nil || ctx.holdsData(fv.Feature) {
			continue
		}
		for seen := map[string]bool{}; !seen[part]; {
			seen[part] = true
			feat := inst.FeatureValues[part].Feature
			if stated := ctx.statedSibling(inst, feat); stated != "" && !feat.defaultIsFallback() {
				part = stated
			}
		}
		parts[part] = true
	}
	return len(parts) > 1
}

// namedBelow adds to named the declared parts the features below the named one of inst state or are bound to.
func (ctx *Context) namedBelow(inst *Instance, name string, named, seen map[string]bool) {
	for _, feat := range ctx.subsettingFeaturesOf(inst, name) {
		if seen[feat.Name] {
			continue
		}
		seen[feat.Name] = true
		if stated := ctx.statedSibling(inst, &feat); stated != "" && !seen[stated] {
			named[stated] = true
		}
		for _, bound := range ctx.boundSiblings(inst, feat.Name) {
			if !seen[bound] {
				named[bound] = true
			}
		}
		ctx.namedBelow(inst, feat.Name, named, seen)
	}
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
