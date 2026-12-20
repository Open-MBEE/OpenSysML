package runtime

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// statedSibling names the feature of inst that feat's value names alone (`part v = y;`), "" for any other value.
func (ctx *Context) statedSibling(inst *Instance, feat *EffectiveFeature) string {
	ref, ok := feat.DefaultValue.(*ast.FeatureReference)
	if !ok || ref.Name == nil || len(ref.Name.Parts) != 1 {
		return ""
	}
	name := ref.Name.Parts[0].Text
	fv := inst.FeatureValues[name]
	if name == feat.Name || fv == nil || fv.Feature == nil {
		return ""
	}
	if sym, found := ctx.pathSymbol(feat.DeclScope(), []string{name}); !found || !ctx.denotes(inst, sym, name) {
		return ""
	}
	return name
}

// makesAlone reports a feature of inst making one object by its declaration alone: it states no value,
// subsets no feature of inst and holds no subsetter's value.
func (ctx *Context) makesAlone(inst *Instance, feat *EffectiveFeature) bool {
	one := feat.Multiplicity.AtMostOne() && fewestOf(feat.Multiplicity) == 1
	return one && feat.DefaultValue == nil && ctx.makesOwnObjects(feat, ctx.CompositeTypeOf(feat)) &&
		len(ctx.declaredSubsettedNamesOf(inst, feat.Symbol)) == 0 && len(ctx.holdingSubsetters(inst, feat.Name, map[string]bool{})) == 0
}

// madeAs names the first declared feature of inst whose object the named one is, "" for none: features stating
// or bound to both hold one value, and only disjoint types share no instance (KerML 1.0 §7.3.2.5).
func (ctx *Context) madeAs(inst *Instance, name string) string {
	fv := inst.FeatureValues[name]
	if fv == nil || fv.Feature == nil || !ctx.makesAlone(inst, fv.Feature) {
		return ""
	}
	feats := ctx.FeaturesOfObject(inst)
	same := make(sameObject, len(feats))
	held, makers := same.hold(ctx, inst, feats)
	same.bind(ctx, inst)
	class := same.find(name)
	if !slices.ContainsFunc(held, func(sub string) bool { return same.find(sub) == class }) {
		return ""
	}
	// A subsetter making the object of a feature held to one, read before name, has made the one object already.
	for _, sub := range makers {
		made := inst.FeatureValues[sub]
		if same.find(sub) == class && made != nil && made.Materialized && !ctx.disjointTypes(made.Feature.Type, fv.Feature.Type) {
			return sub
		}
	}
	return ""
}

// sameObject groups the features of one object that hold one object between them, each
// feature named with another of its group.
type sameObject map[string]string

// find gives the name standing for the group n is in.
func (same sameObject) find(n string) string {
	if p, ok := same[n]; ok && p != n {
		same[n] = same.find(p)
		return same[n]
	}
	return n
}

// union makes one group of those of a and b.
func (same sameObject) union(a, b string) { same[same.find(a)] = same.find(b) }

// hold groups each feature held to one value with the subsetters holding its object: held
// names those subsetters, and makers the ones among them that make the object.
func (same sameObject) hold(ctx *Context, inst *Instance, feats []ObjectFeature) (held, makers []string) {
	// Bindings alone leave two made objects a conflict; a feature held to one value is what makes them one.
	for _, of := range feats {
		// A value naming one is the whole value only of a feature held to one, or naming a feature held to one:
		// a collection holds more beside a `default`, and as many as the collection it names.
		one := ctx.holdsOneValue(inst, of.Name)
		stated := ctx.statedSibling(inst, of.Feature)
		if stated != "" && (of.Feature.defaultIsFallback() || !one && !ctx.holdsOneValue(inst, stated)) {
			stated = ""
		}
		if stated != "" {
			same.union(of.Name, stated)
		}
		if stated == "" && !one {
			continue
		}
		for _, sub := range ctx.holdingSubsetters(inst, of.Name, map[string]bool{}) {
			if fewestOf(sub.Multiplicity) == 0 && !sub.statesValue() {
				continue
			}
			same.union(of.Name, sub.Name)
			held = append(held, sub.Name)
			if one && !sub.statesValue() {
				makers = append(makers, sub.Name)
			}
		}
	}
	return held, makers
}

// bind groups the features the bindings of inst's types bind whole.
func (same sameObject) bind(ctx *Context, inst *Instance) {
	for typ := range inst.eachType {
		for _, binding := range ctx.objectBindings(typ) {
			if wholeFeatureEnd(binding.Ends[0]) && wholeFeatureEnd(binding.Ends[1]) && !ctx.bindingStatesLinks(binding) {
				same.union(binding.Ends[0].Path, binding.Ends[1].Path)
			}
		}
	}
}
