package runtime

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// This file materializes the two ways a feature of an object takes its values
// from another feature of the same object.
//
// Subsetting: the values of a subsetting feature are always values of the
// feature it subsets (KerML 1.1 §7.3.4.4), so a nested part declared
// `part a : Sub :> subsystem` is one of the objects the `subsystem` collection
// holds. That is what a roll-up over an unbounded feature sums over.
//
// Redefinition: a redefining feature is the same feature as the one it
// redefines, seen through a new declaration (KerML 1.1 §7.3.4.5), so
// the two names read one feature value rather than two — `part subsystems :>> Subsystems`
// makes `Subsystems.mass` read the values held under `subsystems`.

// relatedFeatures returns the features of owner that sym's relationships of the given kind name:
// the resolved target, or owner's own same-named declaration masking it; an unresolved name is looked up on owner.
// A declaration that itself restates sym (`:>> elements` on an object, walked past
// its library chain) masks nothing on that walk: the target stays the resolved one.
func (ctx *Context) relatedFeatures(sym, owner *symbols.Symbol, kind ast.RelationshipKind) []*symbols.Symbol {
	if len(ctx.relationshipsOfKind(sym, kind)) == 0 {
		return nil
	}
	key := relatedKey{sym, owner, kind}
	if features, ok := ctx.model.related[key]; ok {
		return features
	}
	features := slices.Clip(ctx.collectRelatedFeatures(sym, owner, kind))
	ctx.model.related[key] = features
	return features
}

// relatedKey identifies the features of one owner a feature's relationships of a kind name.
type relatedKey struct {
	sym, owner *symbols.Symbol
	kind       ast.RelationshipKind
}

func (ctx *Context) collectRelatedFeatures(sym, owner *symbols.Symbol, kind ast.RelationshipKind) []*symbols.Symbol {
	var features []*symbols.Symbol
	for _, rel := range ctx.relationshipsOfKind(sym, kind) {
		qn := ast.AsQualifiedName(rel.Target)
		resolved := ctx.model.semantics.RelationshipTarget(sym, rel)
		if resolved != nil && resolved != sym {
			if ctx.isFeatureOf(owner, resolved, sym) {
				features = append(features, resolved)
				continue
			}
			if !ctx.inheritsDeclaration(owner, resolved) {
				continue
			}
			if own, declared := ctx.ownDeclarationNamed(owner, sym, relationshipTargetLastName(rel.Target), resolved.Name, resolved.ShortName); declared && !ctx.redefinesTransitively(own, sym) {
				features = append(features, own)
			} else {
				features = append(features, resolved)
			}
			continue
		}
		if qn == nil || len(qn.Parts) != 1 {
			continue
		}
		if member, found := ctx.model.semantics.LookupMember(owner, qn.Parts[0].Text); found && member != nil && member != sym {
			features = append(features, member)
		}
	}
	return features
}

// redefinesTransitively reports whether sym redefines feature, directly or through
// the features those redefine.
func (ctx *Context) redefinesTransitively(sym, feature *symbols.Symbol) bool {
	for _, redefined := range ctx.model.semantics.AllRedefinedFeatures(sym) {
		if redefined == feature {
			return true
		}
	}
	return false
}

// inheritsDeclaration reports whether owner takes its members from the type declaring feature.
func (ctx *Context) inheritsDeclaration(owner, feature *symbols.Symbol) bool {
	if feature.OwnerScope == nil {
		return false
	}
	for _, src := range ctx.model.semantics.MemberSources(owner) {
		if src.Scope == feature.OwnerScope {
			return true
		}
	}
	return false
}

// ownDeclarationNamed returns the first member other than sym that owner itself
// declares under one of names (a feature's written, primary or short name), not one it inherits.
func (ctx *Context) ownDeclarationNamed(owner, sym *symbols.Symbol, names ...string) (*symbols.Symbol, bool) {
	for _, name := range names {
		if name == "" {
			continue
		}
		member, found := ctx.model.semantics.LookupMember(owner, name)
		if !found || member == nil || member == sym {
			continue
		}
		if contributed, ok := ctx.model.semantics.LookupContributedMember(owner, name); ok && contributed == member {
			continue
		}
		return member, true
	}
	return nil, false
}

// relationshipsKey identifies the relationships of one kind a symbol declares.
type relationshipsKey struct {
	sym  *symbols.Symbol
	kind ast.RelationshipKind
}

// relationshipsOfKind returns sym's relationships of the given kind that name a target,
// memoized per symbol and kind; callers read the shared slice and never append to it.
func (ctx *Context) relationshipsOfKind(sym *symbols.Symbol, kind ast.RelationshipKind) []*ast.Relationship {
	if !declaresRelationshipOfKind(sym, kind) {
		return nil
	}
	key := relationshipsKey{sym, kind}
	if rels, ok := ctx.model.relationships[key]; ok {
		return rels
	}
	rels := declaredRelationshipsOfKind(sym, kind)
	ctx.model.relationships[key] = rels
	return rels
}

// declaresRelationshipOfKind reports whether sym declares a relationship of the given kind
// at all; most symbols declare none, and those take no memo entry.
func declaresRelationshipOfKind(sym *symbols.Symbol, kind ast.RelationshipKind) bool {
	for _, rel := range semantics.RelationshipsOf(sym) {
		if rel != nil && rel.Kind == kind {
			return true
		}
	}
	return false
}

// declaredRelationshipsOfKind collects sym's relationships of the given kind that name a target.
func declaredRelationshipsOfKind(sym *symbols.Symbol, kind ast.RelationshipKind) []*ast.Relationship {
	var rels []*ast.Relationship
	for _, rel := range semantics.RelationshipsOf(sym) {
		if rel == nil || rel.Kind != kind || rel.Target == nil {
			continue
		}
		if qn := ast.AsQualifiedName(rel.Target); qn != nil && len(qn.Parts) > 0 {
			rels = append(rels, rel)
			continue
		}
		// A feature-chain target names a feature too: its last segment, which
		// RelationshipTarget resolves — the semantics layer decides whether it does.
		if _, ok := rel.Target.(*ast.FeatureChainExpr); ok {
			rels = append(rels, rel)
		}
	}
	return rels
}

// relationshipTargetLastName returns the final feature name a relationship
// target spells: a qualified name's last part, or a feature chain's member's.
func relationshipTargetLastName(target ast.Node) string {
	if fr, ok := target.(*ast.FeatureReference); ok {
		target = fr.Name
	}
	for {
		switch node := target.(type) {
		case *ast.FeatureReference:
			target = node.Name
		case *ast.FeatureChainExpr:
			target = node.Member
		case *ast.QualifiedName:
			if len(node.Parts) == 0 {
				return ""
			}
			return node.Parts[len(node.Parts)-1].Text
		default:
			return ""
		}
	}
}

// isFeatureOf reports whether owner carries feature under its name, as its own
// declaration or through what it inherits. A declaration restating a feature
// (`attribute :>> own`) masks the feature it restates under that name, so the
// masked feature is still a feature of the owner and masking names it.
func (ctx *Context) isFeatureOf(owner, feature, masking *symbols.Symbol) bool {
	carries := func(member *symbols.Symbol, ok bool) bool {
		return ok && (member == feature || member == masking)
	}
	if carries(ctx.model.semantics.LookupMember(owner, feature.Name)) {
		return true
	}
	return carries(ctx.model.semantics.LookupContributedMember(owner, feature.Name))
}

// relatedFeatureNames is relatedFeatures by name.
func (ctx *Context) relatedFeatureNames(sym, owner *symbols.Symbol, kind ast.RelationshipKind) []string {
	features := ctx.relatedFeatures(sym, owner, kind)
	names := make([]string, 0, len(features))
	for _, feat := range features {
		names = append(names, feat.Name)
	}
	return names
}

// aliasRedefinedFeatureValuesOf makes every name a redefinition chain gives one feature, across
// types sharing a name, read one feature value: a carried one, else the most specific valued declaration's.
func (ctx *Context) aliasRedefinedFeatureValuesOf(inst *Instance, types []*symbols.Symbol, carried map[string]bool, features []EffectiveFeature) error {
	byName := make(map[string]*EffectiveFeature, len(features))
	for i := range features {
		byName[features[i].Name] = &features[i]
	}
	var chains []redefinitionChains
	for _, typ := range types {
		if groups := ctx.redefinitionGroups(typ); len(groups) > 0 {
			chains = append(chains, ctx.redefinitionChainsOf(typ, groups, byName))
		}
	}
	var displaced map[*FeatureValue]struct{}
	for _, names := range mergedRedefinitionGroups(chains) {
		chosen, in, err := ctx.sharedRedefinitionName(inst, byName, chains, names)
		if err != nil {
			return err
		}
		fv := inst.FeatureValues[chosen]
		for _, name := range names {
			if carried[name] {
				fv = inst.FeatureValues[name]
				if err := ctx.refineFeatureValue(inst, fv, byName[chosen], in); err != nil {
					return err
				}
				break
			}
		}
		for _, name := range names {
			prev := inst.FeatureValues[name]
			inst.FeatureValues[name] = fv
			if prev != nil && prev != fv && prev.Feature != nil && ctx.featureSlotsBySymbol != nil {
				if displaced == nil {
					displaced = make(map[*FeatureValue]struct{})
				}
				displaced[prev] = struct{}{}
			}
		}
		ctx.indexFeatureSlot(inst, fv)
	}
	if len(displaced) > 0 {
		for _, cur := range inst.FeatureValues {
			delete(displaced, cur)
		}
		for prev := range displaced {
			if prev.Feature != nil {
				ctx.unindexFeatureSlot(inst, prev, prev.Feature.Symbol)
			}
		}
	}
	return nil
}

// redefinitionChains is one type's redefinition groups with the declarations
// its features canonically have and the names a nested chain overrode.
type redefinitionChains struct {
	typ             *symbols.Symbol
	groups          [][]string
	canonicalByName map[string]*EffectiveFeature
	overridden      map[string]bool
}

// redefinitionChainsOf notes which names of typ's groups a nested chain replaced the
// effective feature of: that chain's declaration is the most specific, so it leads.
func (ctx *Context) redefinitionChainsOf(typ *symbols.Symbol, groups [][]string, byName map[string]*EffectiveFeature) redefinitionChains {
	chains := redefinitionChains{typ: typ, groups: groups}
	canonical := ctx.FeaturesOf(typ)
	chains.canonicalByName = make(map[string]*EffectiveFeature, len(canonical))
	for i := range canonical {
		chains.canonicalByName[canonical[i].Name] = &canonical[i]
		feat, ok := byName[canonical[i].Name]
		if ok && feat.Symbol != nil && feat.Symbol != canonical[i].Symbol {
			if chains.overridden == nil {
				chains.overridden = make(map[string]bool)
			}
			chains.overridden[canonical[i].Name] = true
		}
	}
	return chains
}

// mergedRedefinitionGroups joins the groups of every type that share a name, since a
// name is one feature whichever type declares it; first-appearance order is kept.
func mergedRedefinitionGroups(chains []redefinitionChains) [][]string {
	leader := map[string]string{}
	var find func(string) string
	find = func(name string) string {
		next := leader[name]
		if next == name {
			return name
		}
		root := find(next)
		leader[name] = root
		return root
	}
	var order []string
	for _, c := range chains {
		for _, names := range c.groups {
			for _, name := range names {
				if _, ok := leader[name]; !ok {
					leader[name] = name
					order = append(order, name)
				}
				if a, b := find(names[0]), find(name); a != b {
					leader[b] = a
				}
			}
		}
	}
	var merged [][]string
	index := map[string]int{}
	for _, name := range order {
		root := find(name)
		at, ok := index[root]
		if !ok {
			at = len(merged)
			index[root] = at
			merged = append(merged, nil)
		}
		merged[at] = append(merged[at], name)
	}
	return merged
}

// redefinitionGroups groups the names of typ's features by the feature they name,
// in feature order, keeping only names that share a feature with another. Each
// group's names are ordered from the most specific declaration to the least,
// which is the order the features are computed in. The answer is memoized per
// type; callers read it and never write it.
func (ctx *Context) redefinitionGroups(typ *symbols.Symbol) [][]string {
	if groups, ok := ctx.model.redefGroups[typ]; ok {
		return groups
	}
	features := ctx.FeaturesOf(typ)
	byName := make(map[string]*EffectiveFeature, len(features))
	for i := range features {
		if features[i].Symbol != nil {
			byName[features[i].Name] = &features[i]
		}
	}
	leader := map[string]string{}
	var find func(string) string
	find = func(name string) string {
		next, ok := leader[name]
		if !ok || next == name {
			leader[name] = name
			return name
		}
		root := find(next)
		leader[name] = root
		return root
	}
	for _, feat := range features {
		if feat.Symbol == nil {
			continue
		}
		for _, redefined := range ctx.redefinedFeatures(feat.Symbol, typ) {
			slot, held := byName[redefined.Name]
			if !held || slot.Name == feat.Name || !ctx.slotHolds(slot, redefined, typ) {
				continue
			}
			if a, b := find(feat.Name), find(slot.Name); a != b {
				leader[b] = a
			}
		}
	}

	var groups [][]string
	index := map[string]int{}
	for _, feat := range features {
		if _, ok := leader[feat.Name]; !ok {
			continue
		}
		root := find(feat.Name)
		if at, ok := index[root]; ok {
			groups[at] = append(groups[at], feat.Name)
			continue
		}
		index[root] = len(groups)
		groups = append(groups, []string{feat.Name})
	}
	ctx.model.redefGroups[typ] = groups
	return groups
}

// slotHolds reports whether slot's feature is feature itself or in its redefinition
// chain; a namesake no redefinition relates to it is another feature.
func (ctx *Context) slotHolds(slot *EffectiveFeature, feature, typ *symbols.Symbol) bool {
	return slot.Symbol == feature ||
		slices.Contains(ctx.redefinedFeatures(slot.Symbol, typ), feature) ||
		slices.Contains(ctx.redefinedFeatures(feature, typ), slot.Symbol)
}

// redefinitionAliases returns the names under which typ's features read the
// feature called name: name itself and every name redefinition makes one with it.
func (ctx *Context) redefinitionAliases(typ *symbols.Symbol, name string) map[string]bool {
	aliases := map[string]bool{name: true}
	for _, names := range ctx.redefinitionGroups(typ) {
		for _, n := range names {
			if n != name {
				continue
			}
			for _, alias := range names {
				aliases[alias] = true
			}
			return aliases
		}
	}
	return aliases
}

// sharedRedefinitionName returns the name whose feature value a merged group shares, the
// first valued one in most-specific-first order else the most specific, and its type.
func (ctx *Context) sharedRedefinitionName(inst *Instance, byName map[string]*EffectiveFeature, chains []redefinitionChains, names []string) (string, *symbols.Symbol, error) {
	in := map[string]bool{}
	for _, name := range names {
		in[name] = true
	}
	for _, c := range chains {
		for _, group := range c.groups {
			if !in[group[0]] {
				continue
			}
			valued, err := ctx.valuedRedefinitionName(inst, byName, c.canonicalByName, group, c.overridden)
			if err != nil {
				return "", nil, err
			}
			if valued != "" {
				return valued, c.typ, nil
			}
		}
	}
	for _, c := range chains {
		for _, group := range c.groups {
			if group[0] == names[0] {
				return names[0], c.typ, nil
			}
		}
	}
	return names[0], chains[0].typ, nil
}

// valuedRedefinitionName returns the first name of one type's group, overridden
// names first, whose declaration values it, or "" when none does.
func (ctx *Context) valuedRedefinitionName(inst *Instance, byName, canonicalByName map[string]*EffectiveFeature, names []string, overridden map[string]bool) (string, error) {
	valued := ""
	var valuedBy *symbols.Scope
	for _, name := range overriddenFirst(names, overridden) {
		feat, ok := byName[name]
		if !ok || feat.Symbol == nil {
			continue
		}
		for _, cand := range valueCandidates(name, feat, canonicalByName, overridden) {
			if !ctx.declarationValues(cand) {
				continue
			}
			if valued == "" {
				valued, valuedBy = name, cand.Symbol.OwnerScope
				continue
			}
			if cand.Symbol.OwnerScope == valuedBy {
				return "", fmt.Errorf("%w: %s values %s and %s, which redefinition makes one feature",
					errConflictingRedefinition, inst.Type.Name, valued, name)
			}
		}
	}
	return valued, nil
}

// overriddenFirst orders the names with the overridden ones first, each part
// in the given order.
func overriddenFirst(names []string, overridden map[string]bool) []string {
	if len(overridden) == 0 {
		return names
	}
	ordered := make([]string, 0, 2*len(names))
	for _, name := range names {
		if overridden[name] {
			ordered = append(ordered, name)
		}
	}
	for _, name := range names {
		if !overridden[name] {
			ordered = append(ordered, name)
		}
	}
	return ordered
}

// valueCandidates lists the declarations whose value counts for a name: the
// declaration a chain replaced still counts its value, so two names one body
// values conflict however specifically each reads.
func valueCandidates(name string, feat *EffectiveFeature, canonicalByName map[string]*EffectiveFeature, overridden map[string]bool) []*EffectiveFeature {
	if overridden[name] {
		if canon := canonicalByName[name]; canon != nil && canon.Symbol != feat.Symbol {
			return []*EffectiveFeature{canon, feat}
		}
	}
	return []*EffectiveFeature{feat}
}

// declarationValues reports whether a feature's own declaration values it: it
// writes a value, or its body governs the value it inherits (`datum :>> coordinateFrame
// { :>> mRefs = (mm, mm, mm); }` over `coordinateFrame default universal…`).
func (ctx *Context) declarationValues(feat *EffectiveFeature) bool {
	return ctx.extractDefaultValue(feat.Symbol) != nil || ctx.bodyGovernsInheritedValue(feat)
}

// redefinedNames returns the names of every feature of owner sym redefines,
// directly or through a redefinition of a redefinition: a restated redefinition
// still declares the feature at the end of the chain (KerML 1.1 §7.3.4.5).
func (ctx *Context) redefinedNames(sym, owner *symbols.Symbol) []string {
	redefined := ctx.redefinedFeatures(sym, owner)
	names := make([]string, 0, len(redefined))
	for _, feat := range redefined {
		names = append(names, feat.Name)
	}
	return names
}

// redefinedFeatures returns every feature of owner sym redefines, directly or
// through a redefinition of a redefinition, in breadth-first order.
func (ctx *Context) redefinedFeatures(sym, owner *symbols.Symbol) []*symbols.Symbol {
	key := featureOfType{feature: sym, owner: owner}
	if features, ok := ctx.model.redefined[key]; ok {
		return features
	}
	features := ctx.collectRedefinedFeatures(sym, owner)
	ctx.model.redefined[key] = features
	return features
}

func (ctx *Context) collectRedefinedFeatures(sym, owner *symbols.Symbol) []*symbols.Symbol {
	var features []*symbols.Symbol
	seen := map[*symbols.Symbol]bool{sym: true}
	for queue := []*symbols.Symbol{sym}; len(queue) > 0; {
		cur := queue[0]
		queue = queue[1:]
		// A connector end, a behavior or step parameter, and a subject or objective redefine by
		// position or role without naming it (KerML 1.1 §7.3.4.5): the two names read one feature value.
		redefines := append(ctx.relatedFeatures(cur, owner, ast.RelRedefines),
			ctx.model.semantics.ImplicitEndRedefinitions(cur)...)
		redefines = append(redefines, ctx.model.semantics.ImplicitParameterRedefinitions(cur)...)
		redefines = append(redefines, ctx.model.semantics.ImplicitRoleRedefinitions(cur)...)
		for _, redefined := range redefines {
			if seen[redefined] {
				continue
			}
			seen[redefined] = true
			features = append(features, redefined)
			queue = append(queue, redefined)
		}
	}
	return features
}

// subsettedNames returns the features of owner sym subsets, itself or through a feature it
// redefines, which subsets what the redefined one subsets (KerML 1.1 §7.3.4.5).
func (ctx *Context) subsettedNames(sym, owner *symbols.Symbol) []string {
	key := featureOfType{feature: sym, owner: owner}
	if names, ok := ctx.model.subsetted[key]; ok {
		return names
	}
	names := ctx.relatedFeatureNames(sym, owner, ast.RelSubsets)
	for _, redefined := range ctx.redefinedFeatures(sym, owner) {
		names = append(names, ctx.relatedFeatureNames(redefined, owner, ast.RelSubsets)...)
		names = append(names, ctx.metadataSubsettingNames(redefined, owner)...)
	}
	// What an unnamed restatement of sym subsets holds the value they share.
	for _, restated := range ctx.unnamedRestatements(owner, sym) {
		names = append(names, ctx.relatedFeatureNames(restated, owner, ast.RelSubsets)...)
		names = append(names, ctx.implicitSubsettingNames(restated, owner)...)
	}
	// A nested usage also subsets the feature of its owner its kind nests under
	// (SysML v2 §8.3): a part in an item one of its `subparts`.
	names = append(names, ctx.implicitSubsettingNames(sym, owner)...)
	names = append(names, ctx.metadataSubsettingNames(sym, owner)...)
	ctx.model.subsetted[key] = names
	return names
}

// metadataSubsettingNames returns the owner features sym subsets through its semantic metadata
// (SysML v2 §7.27.4, `#cause` for `causes`): the base when owner carries it, else its redefinition.
func (ctx *Context) metadataSubsettingNames(sym, owner *symbols.Symbol) []string {
	var names []string
	for _, base := range ctx.model.semantics.SemanticMetadataBases(sym) {
		if base == nil || base == sym || !base.IsFeature() {
			continue
		}
		if ctx.isFeatureOf(owner, base, sym) {
			names = append(names, base.Name)
			continue
		}
		for _, member := range ctx.model.semantics.MembersOf(owner) {
			if member != sym && member.Named() && ctx.redefinesTransitively(member, base) {
				names = append(names, member.Name)
				break
			}
		}
	}
	return names
}

// implicitSubsettingNames returns the names of the owner features sym and the
// features it redefines implicitly subset by nesting (SysML v2 §8.3), whichever
// document declares them: a library's nested usages contribute like a model's.
func (ctx *Context) implicitSubsettingNames(sym, owner *symbols.Symbol) []string {
	var names []string
	for _, sub := range ctx.model.semantics.ImplicitSubsettings(sym) {
		names = append(names, sub.Name)
	}
	for _, redefined := range ctx.redefinedFeatures(sym, owner) {
		for _, sub := range ctx.model.semantics.ImplicitSubsettings(redefined) {
			names = append(names, sub.Name)
		}
	}
	return names
}

// declaredSubsettedNames is subsettedNames without the implicit owner-context
// subsettings, for readers that follow only declared edges.
func (ctx *Context) declaredSubsettedNames(sym, owner *symbols.Symbol) []string {
	key := featureOfType{feature: sym, owner: owner}
	if names, ok := ctx.model.declaredSubsetted[key]; ok {
		return names
	}
	names := ctx.collectDeclaredSubsettedNames(sym, owner)
	ctx.model.declaredSubsetted[key] = names
	return names
}

func (ctx *Context) collectDeclaredSubsettedNames(sym, owner *symbols.Symbol) []string {
	names := ctx.subsettedNames(sym, owner)
	implicit := ctx.implicitSubsettingNames(sym, owner)
	if len(implicit) == 0 {
		return names
	}
	skip := make(map[string]int, len(implicit))
	for _, name := range implicit {
		skip[name]++
	}
	// names is the memoized slice subsettedNames shares; copy, never write it.
	out := make([]string, 0, len(names)-len(implicit))
	for _, name := range names {
		if skip[name] > 0 {
			skip[name]--
			continue
		}
		out = append(out, name)
	}
	return out
}

// SubsettingFeatures returns the features of typ subsetting the named feature under any
// of its redefinition names, in declaration order, reading nothing; inst is nil for a type alone.
func (ctx *Context) SubsettingFeatures(inst *Instance, typ *symbols.Symbol, name string) []EffectiveFeature {
	ofType := ctx.subsettersOf(typ, name)
	if inst == nil {
		return ofType
	}
	for i, feat := range ofType {
		if _, ok := inst.FeatureValues[feat.Name]; ok {
			continue
		}
		// The first feature inst does not hold: the rest is filtered into a slice of its own.
		subsetting := append(make([]EffectiveFeature, 0, len(ofType)-1), ofType[:i]...)
		for _, feat := range ofType[i+1:] {
			if _, ok := inst.FeatureValues[feat.Name]; ok {
				subsetting = append(subsetting, feat)
			}
		}
		return subsetting
	}
	return ofType
}

// subsettersOf is SubsettingFeatures for the type alone, memoized per type and name;
// callers read the shared slice and never append to it.
func (ctx *Context) subsettersOf(typ *symbols.Symbol, name string) []EffectiveFeature {
	byName, ok := ctx.model.subsetters[typ]
	if !ok {
		byName = make(map[string][]EffectiveFeature)
		ctx.model.subsetters[typ] = byName
	}
	if subsetting, ok := byName[name]; ok {
		return subsetting
	}
	aliases := ctx.redefinitionAliases(typ, name)
	var subsetting []EffectiveFeature
	for _, feat := range ctx.FeaturesOf(typ) {
		if aliases[feat.Name] || feat.Symbol == nil {
			continue
		}
		for _, subsetted := range ctx.subsettedNames(feat.Symbol, typ) {
			if aliases[subsetted] {
				subsetting = append(subsetting, feat)
				break
			}
		}
	}
	subsetting = slices.Clip(subsetting)
	byName[name] = subsetting
	return subsetting
}

// subsettingContributions returns the values the features subsetting the named
// feature contribute to it, in declaration order. A redefinition shares one feature value
// under two names, so membership is decided by the feature value a subsetted name reads
// rather than by the name this collection was read under. Reading a subsetting
// feature materializes it, so a cycle between subsetting features is reported as
// ErrCyclicFeatureValue rather than recursing until the step budget runs out.
func (ctx *Context) subsettingContributions(inst *Instance, name string) ([]Value, error) {
	c := &subsetContributions{ctx: ctx, inst: inst, name: name}
	// A connector usage bound to another is one feature with it, so the subsetters of each add to both.
	for _, bound := range ctx.boundConnectorsOf(inst, name) {
		_, err := ctx.eachSubsetterOf(inst, bound, false, c.read,
			func(denoted []Value) { c.values, c.seen = appendUniqueInstances(c.values, denoted, c.seen) })
		if err != nil {
			return nil, err
		}
	}
	if len(c.values) == 0 {
		c.values, c.seen = appendUniqueInstances(c.values, c.open, c.seen)
	}
	values, err := ctx.endContributions(inst, name, c.values, c.seen)
	if err != nil {
		return nil, err
	}
	if err := ctx.chargeElements(int64(len(values))); err != nil {
		return nil, err
	}
	return values, nil
}

// subsetContributions gathers what the subsetters of one feature of inst add to it: the
// values held, and the open value data features left unset give a feature of one value.
type subsetContributions struct {
	ctx          *Context
	inst         *Instance
	name         string
	values, open []Value
	seen         map[int64]bool
}

// read adds what the subsetter feat of holder holds.
func (c *subsetContributions) read(holder *Instance, feat *EffectiveFeature) error {
	ctx, inst, name := c.ctx, c.inst, c.name
	// A subsetter that is to draw one of the values this feature's `default` states adds none to it.
	if fv, sub := inst.FeatureValues[name], holder.FeatureValues[feat.Name]; fv != nil && sub != nil &&
		ctx.drawsDefaultOf(holder, sub, ctx.CompositeTypeOf(feat), fv) {
		// A value later written to it takes the default's place, so this feature reads it again.
		ctx.listHeld(sub, fv)
		return nil
	}
	// One bound to a required feature the model gives no value holds that one's, as one stating it does.
	if sub := holder.FeatureValues[feat.Name]; sub != nil && ctx.readThrough(rootObject(holder)) {
		if unset, ok := ctx.boundToUnset(holder, sub); ok {
			c.values = append(c.values, unset)
			return nil
		}
	}
	// One drawing its values adds none until it holds some: this feature is read again where it lacks those.
	if ctx.drawingSubsetters[featureValueRef{instance: holder.ID, feature: feat.Name}] {
		sub, fv := holder.FeatureValues[feat.Name], inst.FeatureValues[name]
		if sub != nil && fv != nil && !slices.Contains(ctx.skippedBy[sub], fv) {
			ctx.skippedBy[sub] = append(ctx.skippedBy[sub], fv)
		}
		if sub == nil || !sub.Materialized {
			return nil
		}
	}
	sub, err := c.subsetterValue(holder, feat)
	if err != nil {
		return err
	}
	fv := inst.FeatureValues[name]
	scalar := fv != nil && fv.Feature != nil && fv.Feature.Scalar()
	// A reference bound to data holds nothing until that data is read: it is read first.
	if scalar && !sub.Materialized && ctx.boundToData(holder, feat) {
		for _, bound := range ctx.boundSiblings(holder, feat.Name) {
			if _, err := holder.GetFeatureValue(ctx, bound); err != nil {
				return err
			}
		}
	}
	held, err := ctx.HeldElements(sub.HeldValue())
	if err != nil {
		return err
	}
	// The feature holds what its subsetter does, so a write to the subsetter is one it reads again.
	if fv != nil && fv != sub {
		ctx.listHeld(sub, fv)
	}
	// Data features bound to ones left unset give a feature of one value the one open value, in any read order.
	if scalar && ctx.boundToData(holder, feat) && ctx.leftOpen(sub) {
		if c.open == nil {
			c.open = held
		}
		return nil
	}
	c.values, c.seen = appendUniqueInstances(c.values, held, c.seen)
	return nil
}

// rereadSkipping has the features read without fv while it drew its values read again where they lack one it
// now holds (KerML 1.1 §7.3.4.4), then what fv drew from: a cycle where that no longer holds fv's values.
func (ctx *Context) rereadSkipping(inst *Instance, fv *FeatureValue, name string) error {
	skipping := ctx.skippedBy[fv]
	if len(skipping) == 0 || !fv.Materialized {
		return nil
	}
	// A draw still under way may yet replace the object fv made for a value read meanwhile.
	if !ctx.drawingSubsetters[featureValueRef{instance: inst.ID, feature: name}] {
		delete(ctx.skippedBy, fv)
	}
	drawn, err := ctx.HeldElements(fv.HeldValue())
	if err != nil {
		return err
	}
	lacking := slices.DeleteFunc(slices.Clone(skipping), func(above *FeatureValue) bool {
		return !above.Materialized || ctx.holdsEach(above.HeldValue(), drawn)
	})
	slots, err := ctx.subsettedSlots(inst, name, ctx.declaredSubsettedNamesOf(inst, fv.Feature.Symbol))
	if err != nil {
		return err
	}
	// What fv drew from is read again under it rather than unmaterializing it.
	slots = drawnFrom(fv, slots)
	if len(lacking) > 0 {
		for _, slot := range slots {
			ctx.delist(slot.holder.FeatureValues[slot.name], fv)
			ctx.delistRead(fv, slot.holder.FeatureValues[slot.name])
		}
		ctx.invalidate(lacking)
	}
	for _, slot := range slots {
		above := slot.holder.FeatureValues[slot.name]
		_, err := slot.holder.GetFeatureValue(ctx, slot.name)
		ctx.listRead(above, fv)
		if err != nil {
			return ctx.belowErr(inst, "subsetted", slot.name, name, err)
		}
		if !fv.Materialized || !ctx.holdsOnlyOpen(above) && !ctx.holdsEach(above.HeldValue(), drawn) {
			return fmt.Errorf("%w: %s.%s", ErrCyclicFeatureValue, inst.Type.Name, name)
		}
	}
	return nil
}

// drawnFrom keeps the slots of the features a write to which has fv draw again.
func drawnFrom(fv *FeatureValue, slots []subsetterSlot) []subsetterSlot {
	return slices.DeleteFunc(slices.Clone(slots), func(slot subsetterSlot) bool {
		above := slot.holder.FeatureValues[slot.name]
		return above == nil || !slices.Contains(above.dependents, fv)
	})
}

// holdsEach reports whether held holds each of values, listing no population it ends in.
func (ctx *Context) holdsEach(held Value, values []Value) bool {
	if requiredTail(held) == nil {
		return len(ctx.valuesNotIn(values, elementsOf(held))) == 0
	}
	return !slices.ContainsFunc(values, func(v Value) bool {
		return v.Kind != ValInstance || !holdsMember(held, v.Instance)
	})
}

// subsetterValue reads the value the subsetter feat of holder holds.
func (c *subsetContributions) subsetterValue(holder *Instance, feat *EffectiveFeature) (*FeatureValue, error) {
	sub, err := holder.GetFeatureValue(c.ctx, feat.Name)
	// A feature reporting what was written apart below it still gives a collection above what it was written.
	if errors.Is(err, errWrittenApart) {
		if err := c.ctx.apartBelow(c.inst, c.name, err); err != nil {
			return nil, err
		}
		return holder.FeatureValues[feat.Name], nil
	}
	return sub, err
}

// endContributions appends the attached ends of a connector object whose end feature subsets the
// named feature: an end's value is a value of what the end subsets (KerML 1.1 §7.3.4.4).
func (ctx *Context) endContributions(inst *Instance, name string, values []Value, seen map[int64]bool) ([]Value, error) {
	for _, end := range inst.Ends {
		if end.Feature == nil || !slices.Contains(ctx.subsettedNamesOf(inst, end.Feature), name) {
			continue
		}
		held, err := ctx.HeldElements(end.Value)
		if err != nil {
			return nil, fmt.Errorf("end %s of %s: %w", endName(end), name, err)
		}
		values, seen = appendUniqueInstances(values, held, seen)
	}
	return values, nil
}

// endName names an end in a report: its own name, else the feature it attaches.
func endName(end ConnectorEnd) string {
	if end.Name != "" {
		return end.Name
	}
	return FormatValue(end.Value)
}

// apartBelow reports the values err found written apart below the named feature, which holding at most one holds neither.
func (ctx *Context) apartBelow(inst *Instance, name string, err error) error {
	var apart *writtenApartError
	if fv := inst.FeatureValues[name]; fv == nil || !fv.Feature.Scalar() || !errors.As(err, &apart) {
		return nil
	}
	above := *apart
	above.typ, above.feature = inst.Type.Name, name
	return &above
}

// openSubsettingContributions is subsettingContributions for a model-level read: an open
// subsetter is not made up, contributing what it certainly holds and its fewest as atLeast.
func (ctx *Context) openSubsettingContributions(inst *Instance, name string) (values []Value, atLeast int64, err error) {
	var seen map[int64]bool
	missing, err := ctx.eachSubsetterOf(inst, name, true, func(holder *Instance, feat *EffectiveFeature) error {
		sub, open, err := holder.openFeatureValue(ctx, feat.Name)
		if errors.Is(err, errWrittenApart) {
			if err := ctx.apartBelow(inst, name, err); err != nil {
				return err
			}
			sub, open, err = holder.FeatureValues[feat.Name], &openPopulation{}, nil
		}
		if err != nil {
			return err
		}
		if !open.Stopped {
			held, err := ctx.HeldElements(sub.HeldValue())
			if err != nil {
				return err
			}
			values, seen = appendUniqueInstances(values, held, seen)
			return nil
		}
		values = append(values, open.Contributed...)
		atLeast = max(atLeast, open.AtLeast, fewestOf(feat.Multiplicity))
		return nil
	}, func(denoted []Value) { values, seen = appendUniqueInstances(values, denoted, seen) })
	if err != nil {
		return nil, 0, err
	}
	if values, err = ctx.endContributions(inst, name, values, seen); err != nil {
		return nil, 0, err
	}
	if err := ctx.chargeElements(int64(len(values))); err != nil {
		return nil, 0, err
	}
	if missing > 0 {
		atLeast = max(atLeast, int64(len(values))+missing)
	}
	return values, atLeast, nil
}

// appendUniqueInstances appends els to out, dropping an object already seen:
// a subsetted set holds each instance once, however many subsetting paths reach it.
// The seen set is made on the first object and returned.
func appendUniqueInstances(out, els []Value, seen map[int64]bool) ([]Value, map[int64]bool) {
	for _, v := range els {
		if v.Kind == ValInstance {
			if seen[v.Instance] {
				continue
			}
			if seen == nil {
				seen = make(map[int64]bool)
			}
			seen[v.Instance] = true
		}
		out = append(out, v)
	}
	return out, seen
}

// eachSubsetterOf reads each feature subsetting the named feature of inst through read with
// the object holding it, in declaration order: those of inst, then those declared elsewhere
// (subsetting_reaching.go). A cycle between subsetting features is an error.
func (ctx *Context) eachSubsetterOf(inst *Instance, name string, open bool, read func(holder *Instance, feat *EffectiveFeature) error, denoted func(values []Value)) (missing int64, err error) {
	key := featureValueRef{instance: inst.ID, feature: name}
	if ctx.collectingSubsets[key] {
		return 0, fmt.Errorf("%w: %s.%s subsets itself", ErrCyclicFeatureValue, inst.Type.Name, name)
	}
	ctx.collectingSubsets[key] = true
	defer delete(ctx.collectingSubsets, key)

	for _, feat := range ctx.subsettingFeaturesOf(inst, name) {
		if err := read(inst, &feat); err != nil && !ctx.readsBack(inst, name, err) {
			return 0, ctx.belowErr(inst, "subsetting", feat.Name, name, err)
		}
	}
	slots, missing, err := ctx.reachingSlots(inst, name, open)
	if err != nil {
		return 0, err
	}
	readSlots := func(slots []subsetterSlot) error {
		for _, slot := range slots {
			if err := read(slot.holder, slot.holder.FeatureValues[slot.name].Feature); err != nil {
				return ctx.belowErr(inst, "subsetting", slot.name, name, err)
			}
		}
		return nil
	}
	if err := readSlots(slots); err != nil {
		return 0, err
	}
	for _, sub := range ctx.namespaceReachingOf(inst, name) {
		if len(sub.down) == 0 {
			values, err := ctx.namespaceUsageValues(sub.feature)
			if err != nil {
				return 0, fmt.Errorf("subsetting usage %s of %s: %w", SymbolText(sub.feature), name, err)
			}
			denoted(values)
			continue
		}
		held := len(slots)
		var short int64
		if slots, short, err = ctx.namespaceReachingSlots(sub, inst, name, open, slots); err != nil {
			return 0, err
		}
		missing += short
		if err := readSlots(slots[held:]); err != nil {
			return 0, err
		}
	}
	return missing, nil
}

// readsBack reports the failed read of a subsetter whose value is bound to one that reads the named feature of
// inst, which has no default to fall back on: it gives that feature no value, rather than a cycle.
func (ctx *Context) readsBack(inst *Instance, name string, err error) bool {
	fv := inst.FeatureValues[name]
	return (errors.Is(err, errBindingCycle) || errors.Is(err, ErrCyclicFeatureValue)) && fv != nil && fv.Feature != nil && !fv.Feature.defaultIsFallback() &&
		len(ctx.derivingFeatureValues)+len(ctx.resolvingBindings) > 0
}

// hasImpliedSubsetter reports whether a feature subsets the named feature of inst
// only through subsetting implied by nesting: reading the collection would
// materialize objects an eager fill has no business creating.
func (ctx *Context) hasImpliedSubsetter(inst *Instance, name string) bool {
	for _, feat := range ctx.subsettingFeaturesOf(inst, name) {
		if !slices.Contains(ctx.declaredSubsettedNamesOf(inst, feat.Symbol), name) {
			return true
		}
	}
	return false
}

// fewestOf is the fewest values a feature of multiplicity mult holds.
func fewestOf(mult semantics.Range) int64 {
	if mult.Lower.Known && !mult.Lower.Infinite {
		return mult.Lower.Value
	}
	return 0
}

// fillsFromSubsetted reports whether feat may hold objects a collection it
// subsets makes up: it is optional, holds objects, and states no value.
func (ctx *Context) fillsFromSubsetted(feat *EffectiveFeature) bool {
	lower := feat.Multiplicity.Lower
	return lower.Known && !lower.Infinite && lower.Value == 0 &&
		!ctx.model.semantics.IsConnectorObjectUsage(feat.Symbol) && ctx.CompositeTypeOf(feat) != nil
}

// materializeSubsettedCollections reads the collections an optional feature subsets before the
// feature itself, so what they make up for their lower bounds is held by it whichever is read first.
func (ctx *Context) materializeSubsettedCollections(inst *Instance, fv *FeatureValue) error {
	if !ctx.fillsFromSubsetted(fv.Feature) && !ctx.connectorFillsFromSubsetted(fv.Feature) {
		return nil
	}
	key := featureValueRef{instance: inst.ID, feature: fv.Feature.Name}
	// A feature read as the end of a binding holds what the binding gives it, not what a collection makes up.
	if ctx.readingSubsetted[key] || len(ctx.resolvingBindings) > 0 && len(ctx.boundSiblings(inst, fv.Feature.Name)) > 0 {
		return nil
	}
	ctx.readingSubsetted[key] = true
	defer delete(ctx.readingSubsetted, key)
	for _, name := range ctx.declaredSubsettedNamesOf(inst, fv.Feature.Symbol) {
		sub, ok := inst.FeatureValues[name]
		// A collection whose value is being derived reads fv: one holding objects without it is not sent back to it.
		subKey := featureValueRef{instance: inst.ID, feature: name}
		holds := fewestOf(fv.Feature.Multiplicity) > 0 && ctx.makesOwnObjects(fv.Feature, ctx.CompositeTypeOf(fv.Feature))
		if !ok || sub.Materialized || sub.Feature.Scalar() || ctx.derivingFeatureValues[subKey] && holds ||
			ctx.collectingSubsets[subKey] ||
			ctx.readingSubsetted[featureValueRef{instance: inst.ID, feature: name}] ||
			ctx.hasImpliedSubsetter(inst, name) {
			continue
		}
		if _, err := inst.GetFeatureValue(ctx, name); err != nil {
			return ctx.belowErr(inst, "subsetted", name, fv.Feature.Name, err)
		}
	}
	return nil
}

// subsetterRoom is how many objects the optional subsetters fillOptionalSubsetters fills
// could still take for the collection name: math.MaxInt64 when one takes any number.
func (ctx *Context) subsetterRoom(inst *Instance, name string) int64 {
	var room int64
	for _, feat := range ctx.subsettingFeaturesOf(inst, name) {
		// One a binding identifies whole with another feature holds what that one does, not objects made up here.
		if !ctx.fillsFromSubsetted(&feat) || len(ctx.boundSiblings(inst, feat.Name)) > 0 {
			continue
		}
		upper := feat.Multiplicity.Upper
		if !upper.Known || upper.Infinite {
			return math.MaxInt64
		}
		heldValue := inst.FeatureValues[feat.Name].HeldValue()
		if spare := upper.Value - elementCount(&heldValue); spare > 0 {
			if room > math.MaxInt64-spare {
				return math.MaxInt64
			}
			room += spare
		}
	}
	return room
}

// fillOptionalSubsetters makes up to n objects for the optional features subsetting the named
// collection, in declaration order and within their upper bounds; undo puts every filled feature
// back, as does the journal under way (see noteProbeWrite).
func (ctx *Context) fillOptionalSubsetters(inst *Instance, name string, n int) (made []*Instance, undo func(), err error) {
	type filled struct {
		fv     *FeatureValue
		before FeatureValue
		held   []Value
	}
	var fills []filled
	undo = func() {
		for _, fill := range fills {
			*fill.fv = fill.before
		}
	}
	for _, feat := range ctx.subsettingFeaturesOf(inst, name) {
		if n == 0 {
			break
		}
		// One a binding identifies whole with another feature holds what that one does, not objects made up here.
		if !ctx.fillsFromSubsetted(&feat) || len(ctx.boundSiblings(inst, feat.Name)) > 0 {
			continue
		}
		fv := inst.FeatureValues[feat.Name]
		spare := n
		if upper := feat.Multiplicity.Upper; upper.Known && !upper.Infinite {
			if spare = int(upper.Value - ElementCount(fv.HeldValue())); spare > n {
				spare = n
			}
		}
		if spare <= 0 {
			continue
		}
		held, err := ctx.HeldElements(fv.HeldValue())
		if err != nil {
			return made, undo, err
		}
		composite := ctx.CompositeTypeOf(&feat)
		for i := 0; i < spare; i++ {
			obj, err := ctx.materialize(composite, 0, inst, feat.Name)
			if err != nil {
				return made, undo, err
			}
			made = append(made, obj)
			held = append(held, Value{Kind: ValInstance, Instance: obj.ID})
		}
		fills = append(fills, filled{fv: fv, before: *fv, held: held})
		n -= spare
	}
	for _, fill := range fills {
		ctx.noteProbeWrite(fill.fv)
		if fill.fv.Feature.Scalar() {
			fill.fv.Value = fill.held[0]
		} else {
			fill.fv.Values = ctx.collectionOf(fill.fv.Feature, fill.held)
		}
		fill.fv.Materialized, fill.fv.intrinsic = true, false
		ctx.invalidateDependents(fill.fv)
	}
	return made, undo, nil
}

// referencedFeatureName is the feature of inst that sym reference-subsets (`ref part y ::> x`),
// or "" when it names no feature this object holds.
func (ctx *Context) referencedFeatureName(inst *Instance, sym *symbols.Symbol) string {
	target := ctx.model.semantics.ReferencedFeature(sym)
	if target == nil || target == sym {
		return ""
	}
	fv, held := inst.FeatureValues[target.Name]
	if !held {
		return ""
	}
	// A redefinition under another name (`part renamed :>> own`) keeps the name it
	// redefines as an alias of its own slot, which the types no longer look up.
	if fv.Feature.Symbol == target || ctx.redefinesTransitively(fv.Feature.Symbol, target) {
		return target.Name
	}
	for _, typ := range inst.types() {
		if ctx.isFeatureOf(typ, target, sym) {
			return target.Name
		}
	}
	return ""
}

// materializeReferenced holds in fv the values of the feature of the same object it
// reference-subsets: a reference subsetting is a subsetting (KerML 1.1 §8.3.3.3.9), so the
// values of `ref part y ::> x` are values of x (§7.3.4.4). Reports whether it held any.
func (inst *Instance) materializeReferenced(ctx *Context, fv *FeatureValue, name string) (bool, error) {
	source := ctx.referencedFeatureName(inst, fv.Feature.Symbol)
	if source == "" || source == name {
		return false, nil
	}
	key := featureValueRef{instance: inst.ID, feature: name}
	if ctx.readingSubsetted[key] || ctx.readingSubsetted[featureValueRef{instance: inst.ID, feature: source}] {
		return false, nil
	}
	ctx.readingSubsetted[key] = true
	defer delete(ctx.readingSubsetted, key)
	sfv, err := inst.GetFeatureValue(ctx, source)
	if err != nil {
		return false, fmt.Errorf("referenced feature %s of %s: %w", source, name, err)
	}
	// The reference reads the source for as long as it holds it: a write to the
	// source unmaterializes it, and the next read follows the source again.
	ctx.listRead(sfv, fv)
	val := sfv.HeldValue()
	if val.Kind == ValInvalid {
		return false, nil
	}
	if err := ctx.checkDefault(inst, fv, name, &val, admitDeclared); err != nil {
		return false, err
	}
	if val, err = ctx.holdDeclared(inst, fv, val); err != nil {
		return false, err
	}
	if fv.Feature.Scalar() {
		fv.Value = val
	} else {
		fv.Values = val
	}
	fv.Materialized = true
	return true, nil
}

// materializeFromSubsetted holds in a feature stating no value the values of what it subsets (KerML
// 1.1 §7.3.4.4): its bindings' witnesses, then what the lower bound needs; false where none names any.
// A nil composite is a feature holding values rather than objects of its own, so it makes none up.
func (inst *Instance) materializeFromSubsetted(ctx *Context, fv *FeatureValue, name string, composite *symbols.Symbol) (bool, error) {
	mult := fv.Feature.Multiplicity
	if ctx.model.semantics.IsConnectorObjectUsage(fv.Feature.Symbol) {
		return false, nil
	}
	// A data feature a binding binds to another holds that one's value, set or not, and draws none but the
	// one value a feature it subsets fixes.
	if ctx.boundToData(inst, fv.Feature) && (ctx.fixedAbove(inst, fv.Feature) == "" || ctx.boundToStated(inst, name)) {
		return false, nil
	}
	subsetted := ctx.declaredSubsettedNamesOf(inst, fv.Feature.Symbol)
	key := featureValueRef{instance: inst.ID, feature: name}
	if ctx.drawingSubsetters[key] || len(subsetted) == 0 && !ctx.subsetsElsewhere(inst, name) {
		return false, nil
	}
	ctx.drawingSubsetters[key] = true
	defer delete(ctx.drawingSubsetters, key)

	slots, err := ctx.subsettedSlots(inst, name, subsetted)
	if err != nil {
		return false, err
	}
	pool, pooled, err := ctx.subsettedPool(inst, fv, slots, composite)
	if err != nil {
		return false, err
	}
	// One below a feature the model leaves undetermined draws no value from it: it is as open as that one.
	if pooled && len(pool) == 0 && slices.ContainsFunc(slots, func(slot subsetterSlot) bool {
		above := slot.holder.FeatureValues[slot.name]
		return above != nil && ctx.holdsOnlyOpen(above)
	}) {
		return false, nil
	}
	pool, keeps := ctx.ownObjectsFirst(fv, composite, pool)
	if keeps {
		return true, nil
	}
	taken := ctx.siblingSubsetterValues(fv, slots)
	if fv.Materialized && ctx.makesOwnObjects(fv.Feature, composite) {
		// An object fv made is its own, though a sibling it subsets holds it too.
		made, err := ctx.HeldElements(fv.HeldValue())
		if err != nil {
			return false, err
		}
		for _, own := range made {
			delete(taken, ctx.valueKey(own))
		}
	}
	draw, err := ctx.bindingWitnesses(inst, name, composite, pool, pooled, taken)
	if err != nil {
		return false, err
	}
	chosen, seen := draw.chosen, draw.seen
	pool, pooled = draw.pool, draw.pooled
	want := fewestOf(mult)
	// One stating no multiplicity below a feature stating one value holds that value (SysML v2 §7.6.3).
	inherits := ctx.fixedAbove(inst, fv.Feature)
	if want == 0 && inherits != "" {
		want = 1
	}
	if mult.Upper.Known && !mult.Upper.Infinite && int64(len(chosen)) > mult.Upper.Value {
		chosen = chosen[:mult.Upper.Value]
	}
	witnesses, witnessed := slices.Clone(chosen), maps.Clone(seen)
	if pooled && want > 0 {
		chosen, _ = ctx.pickFromPool(chosen, seen, pool, taken, want)
		// One inheriting the one value of the feature it subsets, whose type admits none of it, holds too few.
		if inherits != "" && len(chosen) == 0 {
			return false, inst.lacksFixedValue(name)
		}
	} else if len(chosen) == 0 || composite == nil && int64(len(chosen)) < want {
		return false, nil
	}
	if pooled && len(ctx.skippedBy[fv]) > 0 && ctx.makesOwnObjects(fv.Feature, composite) {
		return inst.holdStanding(ctx, fv, name, composite, slots, chosen, want, func(refused map[valueKey]bool, listed []Value) ([]Value, error) {
			// What the pool lists only once read again may be drawn too, after what it listed at first.
			for _, v := range ctx.valuesNotIn(ctx.poolValues(listed, true), pool) {
				admits, err := ctx.poolAdmits(inst, fv, composite, v)
				if err != nil {
					return nil, err
				}
				if admits {
					pool = append(pool, v)
				}
			}
			left := slices.DeleteFunc(slices.Clone(pool), func(v Value) bool { return refused[ctx.valueKey(v)] })
			next, _ := ctx.pickFromPool(slices.Clone(witnesses), maps.Clone(witnessed), left, taken, want)
			return next, nil
		})
	}
	return inst.holdDrawn(ctx, fv, name, composite, chosen, want, pooled)
}

// holdStanding is holdDrawn for a pool derived while a feature it may read skipped fv: fv holds the first values
// drawn that the pool, read again with fv holding them, still has; held is false where fv is to make its own.
func (inst *Instance) holdStanding(ctx *Context, fv *FeatureValue, name string, composite *symbols.Symbol, slots []subsetterSlot, chosen []Value, want int64, redraw func(refused map[valueKey]bool, listed []Value) ([]Value, error)) (held bool, err error) {
	slots = drawnFrom(fv, slots)
	refused := map[valueKey]bool{}
	for {
		commit, rollback := ctx.beginTrial()
		lost, added, err := inst.tryDrawn(ctx, fv, name, composite, slots, chosen, want, true)
		// A pool listing the values once more for fv holding them has them of fv: it makes its own where those stand.
		if err == nil && len(lost) == 0 && added {
			_, undo := ctx.beginTrial()
			lost, _, err = inst.tryDrawn(ctx, fv, name, composite, slots, nil, want, false)
			undo()
			if err != nil || len(lost) == 0 {
				rollback()
				return false, err
			}
			lost = nil
		}
		if err == nil && len(lost) == 0 {
			commit()
			return true, nil
		}
		if err != nil {
			rollback()
			return false, err
		}
		listed := ctx.listedByEach(slots)
		homes := ctx.homesOf(listed)
		rollback()
		listed = slices.DeleteFunc(listed, func(v Value) bool {
			id, isObject := v.Object()
			return isObject && ctx.instances[id] == nil
		})
		// An object the pool made on being read again is made first, to be there to draw once the value is given up.
		if made, err := ctx.makeAtHome(homes); err != nil {
			return false, err
		} else if made {
			continue
		}
		for _, v := range lost {
			refused[ctx.valueKey(v)] = true
		}
		if chosen, err = redraw(refused, listed); err != nil {
			return false, err
		}
		if int64(len(chosen)) < want || slices.ContainsFunc(chosen, func(v Value) bool { return refused[ctx.valueKey(v)] }) {
			return false, nil
		}
	}
}

// homesOf gives the features that made the objects of values, and those that made the objects holding them.
func (ctx *Context) homesOf(values []Value) []subsetterSlot {
	var homes []subsetterSlot
	seen := map[*Instance]bool{}
	for _, v := range values {
		id, _ := v.Object()
		for obj := ctx.instances[id]; obj != nil && !seen[obj]; {
			seen[obj] = true
			owner, feature := obj.Owner()
			if owner != nil && feature != "" {
				homes = append(homes, subsetterSlot{holder: owner, name: feature})
			}
			obj = owner
		}
	}
	return homes
}

// makeAtHome reads the features of homes not read yet whose holder is there, and reports whether one now holds a value.
// One that cannot be read is left out, but for a read the budget or an interrupt ended.
func (ctx *Context) makeAtHome(homes []subsetterSlot) (made bool, err error) {
	for _, home := range homes {
		fv := home.holder.FeatureValues[home.name]
		if fv == nil || fv.Materialized || ctx.instances[home.holder.ID] != home.holder {
			continue
		}
		_, err := home.holder.GetFeatureValue(ctx, home.name)
		if err != nil && (exhaustsBudget(err) || errors.Is(err, ErrInterrupted)) {
			return made, err
		}
		made = made || err == nil && fv.Materialized
	}
	return made, nil
}

// listedByEach is what each of the slots holds, in the order of the first; none where one is held past the element budget.
func (ctx *Context) listedByEach(slots []subsetterSlot) (listed []Value) {
	for i, slot := range slots {
		els, err := ctx.HeldElements(slot.holder.FeatureValues[slot.name].HeldValue())
		switch {
		case err != nil:
			return nil
		case i == 0:
			listed = els
		default:
			listed = ctx.valuesAlsoIn(listed, els)
		}
	}
	return listed
}

// tryDrawn has fv hold chosen, or objects of its own where not pooled, and what it subsets read again: lost are the
// values that then lacks, every one where it cannot be read, and added tells that it lists one more often than before.
func (inst *Instance) tryDrawn(ctx *Context, fv *FeatureValue, name string, composite *symbols.Symbol, slots []subsetterSlot, chosen []Value, want int64, pooled bool) (lost []Value, added bool, err error) {
	counts := func() ([]map[valueKey]int, error) {
		listed := make([]map[valueKey]int, len(slots))
		for i, slot := range slots {
			els, err := ctx.HeldElements(slot.holder.FeatureValues[slot.name].HeldValue())
			if err != nil {
				return nil, err
			}
			listed[i] = make(map[valueKey]int, len(els))
			for _, v := range els {
				listed[i][ctx.valueKey(v)]++
			}
		}
		return listed, nil
	}
	before, err := counts()
	if err != nil {
		return nil, false, err
	}
	ctx.noteProbeWrite(fv)
	if _, err := inst.holdDrawn(ctx, fv, name, composite, chosen, want, pooled); err != nil {
		return nil, false, err
	}
	drawn := elementsOf(fv.HeldValue())
	reread := ctx.rereadSkipping(inst, fv, name)
	if reread != nil && (exhaustsBudget(reread) || errors.Is(reread, ErrInterrupted)) {
		return nil, false, reread
	}
	after, err := counts()
	if err != nil {
		return nil, false, err
	}
	for _, v := range drawn {
		key := ctx.valueKey(v)
		for i := range slots {
			added = added || after[i][key] > before[i][key]
			if after[i][key] == 0 {
				lost = append(lost, v)
				break
			}
		}
	}
	if reread != nil && len(lost) == 0 {
		lost = drawn
	}
	return lost, added, nil
}

// subsettedSlots gives the features the named feature of inst subsets: those subsetted
// name on inst itself, then the ones reached elsewhere.
func (ctx *Context) subsettedSlots(inst *Instance, name string, subsetted []string) ([]subsetterSlot, error) {
	slots := make([]subsetterSlot, 0, len(subsetted))
	for _, sub := range subsetted {
		slots = append(slots, subsetterSlot{holder: inst, name: sub})
	}
	elsewhere, err := ctx.reachedSubsetted(inst, name)
	if err != nil {
		return nil, err
	}
	return append(slots, elsewhere...), nil
}

// ownObjectsFirst orders pool so that the objects fv made for a subsetted feature's value read
// meanwhile are drawn first, and reports whether fv keeps what it made, drawing none.
func (ctx *Context) ownObjectsFirst(fv *FeatureValue, composite *symbols.Symbol, pool []Value) ([]Value, bool) {
	made := elementsOf(fv.HeldValue())
	if !fv.Materialized || len(made) == 0 || !ctx.makesOwnObjects(fv.Feature, composite) {
		return pool, false
	}
	own := ctx.valuesAlsoIn(pool, made)
	// An optional one, which draws none, keeps the object it made where the subsetted feature holds it.
	return append(own, ctx.valuesNotIn(pool, own)...), fewestOf(fv.Feature.Multiplicity) == 0 && len(own) == len(made)
}

// holdDrawn has fv hold the values chosen for it, making the objects it still lacks of the
// want it must hold where no pool supplies them.
func (inst *Instance) holdDrawn(ctx *Context, fv *FeatureValue, name string, composite *symbols.Symbol, chosen []Value, want int64, pooled bool) (bool, error) {
	mult := fv.Feature.Multiplicity
	mark := len(ctx.created)
	if int64(len(chosen)) < want && !pooled {
		if err := ctx.chargeElements(want - int64(len(chosen))); err != nil {
			return false, err
		}
		made, err := ctx.materializeMembers(composite, int(want)-len(chosen), inst, name)
		if err != nil {
			ctx.abandonInstancesSince(mark)
			return false, err
		}
		for _, child := range made {
			chosen = append(chosen, Value{Kind: ValInstance, Instance: child.ID})
		}
		if _, err := inst.holdContributed(ctx, fv, name, chosen); err != nil {
			ctx.abandonInstancesSince(mark)
			return false, err
		}
		fv.Assumed = mult.AdmitsMore(int64(len(chosen)))
		return true, ctx.startClassifierBehaviorsOf(made, mark)
	}
	if _, err := inst.holdContributed(ctx, fv, name, chosen); err != nil {
		return false, err
	}
	fv.Assumed = mult.AdmitsMore(int64(len(chosen)))
	return true, nil
}

// makesOwnObjects reports whether a subsetter of the composite type makes the objects its lower
// bound asks where it draws none: not a data, referential, abstract or optional one.
func (ctx *Context) makesOwnObjects(feat *EffectiveFeature, composite *symbols.Symbol) bool {
	// An optional feature makes one only where its body binds a feature of the object it then holds.
	if lower := feat.Multiplicity.Lower; lower.Known && !lower.Infinite && lower.Value == 0 && !ctx.bodyBindsAFeature(feat) {
		return false
	}
	return composite != nil && !ctx.holdsData(feat) && !ctx.holdsOnlyContributions(feat)
}

// subsettedPool is the values of fv's type every subsetted feature holds by its own declaration (a
// value, a write or a binding, not a `default`); pooled is false where none does and they hold what fv makes.
func (ctx *Context) subsettedPool(inst *Instance, fv *FeatureValue, subsetted []subsetterSlot, composite *symbols.Symbol) (pool []Value, pooled bool, err error) {
	for _, slot := range subsetted {
		sub := slot.name
		subFV, ok := slot.holder.FeatureValues[sub]
		draws := ok && ctx.drawsDefaultOf(inst, fv, composite, subFV)
		if !ok || !draws && !ctx.holdsStated(slot.holder, subFV, map[string]bool{}) {
			continue
		}
		// A value later written to fv takes the default's place, so the subsetted feature reads fv again.
		if draws {
			ctx.listHeld(fv, subFV)
		}
		if skip, err := ctx.readSubsettedToPool(inst, fv, slot, composite); skip || err != nil {
			if err != nil {
				return nil, false, err
			}
			continue
		}
		held, err := ctx.HeldElements(subFV.HeldValue())
		if err != nil {
			return nil, false, ctx.belowErr(inst, "subsetted", sub, fv.Feature.Name, err)
		}
		// A write to the subsetted feature unmaterializes fv, to draw again from what it then holds.
		ctx.listRead(subFV, fv)
		if !pooled {
			pool = ctx.poolValues(held, fv.Feature.Unique)
			pooled = true
			continue
		}
		pool = ctx.valuesAlsoIn(pool, held)
	}
	kept := pool[:0:0]
	for _, v := range pool {
		admits, err := ctx.poolAdmits(inst, fv, composite, v)
		if err != nil {
			return nil, false, fmt.Errorf("subsetted feature value of %s: %w", fv.Feature.Name, err)
		}
		if admits {
			kept = append(kept, v)
		}
	}
	return kept, pooled, nil
}

// readSubsettedToPool reads the subsetted feature at slot before fv draws from it, and
// reports whether fv is to draw nothing from it instead.
func (ctx *Context) readSubsettedToPool(inst *Instance, fv *FeatureValue, slot subsetterSlot, composite *symbols.Symbol) (skip bool, err error) {
	sub := slot.name
	subFV := slot.holder.FeatureValues[sub]
	subKey := featureValueRef{instance: slot.holder.ID, feature: sub}
	if subFV.Materialized {
		// A subsetted feature refused on its reads is refused here as there, though it holds a value.
		if err := ctx.boundOutside[subKey]; err != nil {
			refused := &FeatureValueError{Err: err, Instance: slot.holder, Feature: sub}
			return false, ctx.belowErr(inst, "subsetted", sub, fv.Feature.Name, refused)
		}
		return false, nil
	}
	if ctx.collectingSubsets[subKey] || ctx.readingSubsetted[subKey] || ctx.drawingSubsetters[subKey] {
		return true, nil
	}
	if ctx.derivingFeatureValues[subKey] {
		// A subsetted feature whose value reads fv is derived by fv's own draw, where fv makes
		// an object of its own; a data or referential fv, or an optional one below a collection, is a cycle.
		shares := fewestOf(fv.Feature.Multiplicity) > 0 || subFV.Feature.Scalar()
		if shares && ctx.makesOwnObjects(fv.Feature, composite) {
			return false, &subsetterFirstError{subsetted: subFV, subsettedIn: slot.holder, subsettedName: sub, holder: inst, subsetter: fv.Feature.Name}
		}
		// One a required feature below populates holds that feature's objects, which the value then reads.
		// One whose value reads fv, bound to another feature, awaits that one's value, not one drawn from it.
		if shares && ctx.populatedBelow(inst, fv.Feature.Name) || len(ctx.boundSiblings(inst, fv.Feature.Name)) > 0 {
			return true, nil
		}
	}
	if _, err := slot.holder.GetFeatureValue(ctx, sub); err != nil {
		return false, ctx.belowErr(inst, "subsetted", sub, fv.Feature.Name, err)
	}
	return false, nil
}

// drawsDefaultOf reports a required feature of holder, neither written nor bound, making no object of its own and
// given none from below, under a `default` of many values and no feature stating its own: it holds one the default states.
func (ctx *Context) drawsDefaultOf(holder *Instance, fv *FeatureValue, composite *symbols.Symbol, subsetted *FeatureValue) bool {
	feat, above := fv.Feature, subsetted.Feature
	return above != nil && ctx.valueBinds(above) && above.defaultIsFallback() && above.statesValue() && !above.Scalar() &&
		!feat.statesValue() && !fv.Written && !fv.BindingDerived && !ctx.boundToValue(holder, feat.Name) &&
		fewestOf(feat.Multiplicity) > 0 && !ctx.makesOwnObjects(feat, composite) && !ctx.subsetsStated(holder, fv) &&
		!ctx.populatedBelow(holder, feat.Name)
}

// delistDrawnDefaults delists from fv, about to be read first, the features whose `default` it draws from:
// the draw changes none of them, and lists each again for a later write.
func (ctx *Context) delistDrawnDefaults(inst *Instance, fv *FeatureValue) {
	if fv.Materialized || fv.Feature == nil {
		return
	}
	for _, dep := range slices.Clone(fv.dependents) {
		if ctx.drawsDefaultOf(inst, fv, ctx.CompositeTypeOf(fv.Feature), dep) {
			ctx.delist(fv, dep)
		}
	}
}

// subsetsStated reports a feature of holder subsetting one of it that holds values by its own declaration.
func (ctx *Context) subsetsStated(holder *Instance, fv *FeatureValue) bool {
	if fv.Feature.Symbol == nil {
		return false
	}
	return slices.ContainsFunc(ctx.declaredSubsettedNamesOf(holder, fv.Feature.Symbol), func(name string) bool {
		above := holder.FeatureValues[name]
		return above != nil && ctx.holdsStated(holder, above, map[string]bool{})
	})
}

// boundByOwners reports a feature of inst that a binding of inst, or of an owner naming it through its path, constrains.
func (ctx *Context) boundByOwners(inst *Instance, name string) bool {
	for current, path := inst, name; current != nil; {
		if ctx.declaresBindings(current) && len(ctx.bindingsOf(current, path)) != 0 {
			return true
		}
		owner, ownerFeature := current.Owner()
		if owner == nil || ownerFeature == "" || !ctx.ownersDeclareBindings(owner) {
			return false
		}
		path = ownerFeature + "." + path
		current = owner
	}
	return false
}

// boundToValue reports a feature of inst that a binding of inst or of an owner constrains to an end that may hold
// a value: any end but an optional feature of the binding's holder that nothing gives a value yet.
func (ctx *Context) boundToValue(inst *Instance, name string) bool {
	for current, path := inst, name; current != nil; {
		if ctx.declaresBindings(current) {
			for _, binding := range ctx.bindingsOf(current, path) {
				for i, end := range binding.Ends {
					if end.Path == path && !ctx.endHoldsNothing(current, binding.Ends[1-i]) {
						return true
					}
				}
			}
		}
		owner, ownerFeature := current.Owner()
		if owner == nil || ownerFeature == "" || !ctx.ownersDeclareBindings(owner) {
			return false
		}
		path = ownerFeature + "." + path
		current = owner
	}
	return false
}

// endHoldsNothing reports a binding end that is an optional feature of holder, whole, that neither states, makes
// nor was given a value and that no feature subsetting it populates.
func (ctx *Context) endHoldsNothing(holder *Instance, end lower.BindingEnd) bool {
	if !wholeFeatureEnd(end) {
		return false
	}
	fv := holder.FeatureValues[end.Path]
	if fv == nil || fv.Feature == nil || fewestOf(fv.Feature.Multiplicity) > 0 || fv.Feature.statesValue() {
		return false
	}
	if fv.Written || fv.BindingDerived || ctx.populatedBelow(holder, end.Path) ||
		ctx.holdsData(fv.Feature) || ctx.makesOwnObjects(fv.Feature, ctx.CompositeTypeOf(fv.Feature)) {
		return false
	}
	return !fv.Materialized
}

// defaultYields reports a `default` of one value that a feature of inst below it, stating a value or making an
// object, populates in its place.
func (ctx *Context) defaultYields(inst *Instance, feat *EffectiveFeature) bool {
	if !feat.defaultsToOne() {
		return false
	}
	yields := false
	for _, bound := range ctx.boundConnectorsOf(inst, feat.Name) {
		_, err := ctx.eachSubsetterOf(inst, bound, false, func(holder *Instance, sub *EffectiveFeature) error {
			// A subsetter populates it with the value it states until written, one written at or below it, or an
			// object its body or a feature below it asks for.
			unwritten := !ctx.written(holder, sub.Name)
			makes := unwritten && ctx.valueHolder(holder, sub) != nil || ctx.bodyBindsAFeature(sub) || ctx.populatedUnwritten(holder, sub.Name)
			states := unwritten && (sub.DefaultValue != nil || sub.statesValue() || ctx.boundToData(holder, sub)) || ctx.holdsWrite(holder, sub.Name, map[string]bool{})
			yields = yields || states || !ctx.holdsData(sub) && makes
			return nil
		}, func([]Value) {
			// The values a subsetter denotes populate nothing: only its own do.
		})
		if err != nil {
			return false
		}
	}
	return yields
}

// populatedUnwritten is populatedBelow for the features below that no write has replaced the value of.
func (ctx *Context) populatedUnwritten(inst *Instance, name string) bool {
	return slices.ContainsFunc(ctx.holdingSubsetters(inst, name, map[string]bool{}), func(feat EffectiveFeature) bool {
		return !ctx.written(inst, feat.Name)
	})
}

// holdsWrite reports a feature of inst, or one below it, that a write left holding a value.
func (ctx *Context) holdsWrite(inst *Instance, name string, seen map[string]bool) bool {
	if seen[name] {
		return false
	}
	seen[name] = true
	// A feature written empty holds nothing of the features below it.
	if fv := inst.FeatureValues[name]; fv != nil && fv.Written {
		held := fv.HeldValue()
		return elementCount(&held) > 0
	}
	for _, feat := range ctx.boundSubsettingFeaturesOf(inst, name) {
		if ctx.holdsWrite(inst, feat.Name, seen) {
			return true
		}
	}
	return false
}

// populatedBelow reports a feature of inst that a feature below it, stating a value or making an object, populates.
func (ctx *Context) populatedBelow(inst *Instance, name string) bool {
	return len(ctx.holdingSubsetters(inst, name, map[string]bool{})) > 0
}

// holdsStated reports a feature of holder holding values by declaration: its own (a value, a write or a
// binding, not a `default null`), or those of a feature it is held to one value under that holds such.
func (ctx *Context) holdsStated(holder *Instance, fv *FeatureValue, seen map[string]bool) bool {
	if fv.Feature == nil || seen[fv.Feature.Name] {
		return false
	}
	seen[fv.Feature.Name] = true
	if (ctx.valueBinds(fv.Feature) && !fv.Feature.defaultIsFallback()) || fv.Written || fv.BindingDerived {
		return true
	}
	// A `default` of one value is held where no subsetter states a value or makes one in its place.
	if ctx.valueBinds(fv.Feature) && fv.Feature.defaultsToOne() && !ctx.defaultYields(holder, fv.Feature) {
		return true
	}
	if fv.Feature.Symbol == nil || fv.Feature.DefaultValue != nil || fewestOf(fv.Feature.Multiplicity) == 0 {
		return false
	}
	for _, name := range ctx.declaredSubsettedNamesOf(holder, fv.Feature.Symbol) {
		if above := holder.FeatureValues[name]; above != nil && ctx.holdsStated(holder, above, seen) {
			return true
		}
	}
	return false
}

// poolAdmits reports whether fv may hold v drawn from what it subsets: an object its types classify,
// or a value its declared type admits. A subsetter with a body is its own type, of the types it declares.
func (ctx *Context) poolAdmits(inst *Instance, fv *FeatureValue, composite *symbols.Symbol, v Value) (bool, error) {
	var types []*symbols.Symbol
	switch {
	case composite == nil && fv.Feature.Type != nil:
		types = []*symbols.Symbol{fv.Feature.Type}
	case composite != nil && composite.IsFeature():
		types = ctx.directTypes(composite)
	case composite != nil:
		types = []*symbols.Symbol{composite}
	}
	if v.Kind == ValInstance {
		obj := ctx.instances[v.Instance]
		return obj != nil && !slices.ContainsFunc(types, func(t *symbols.Symbol) bool { return !ctx.canClassify(obj, t) }), nil
	}
	if !drawable(v) {
		return false, nil
	}
	scope := ctx.defaultScope(inst, fv)
	for _, t := range types {
		if conforms, _, err := ctx.valueConforms(scope, &v, t, admitDeclared); err != nil || !conforms {
			return false, err
		}
	}
	return true, nil
}

// drawable reports a value a subsetter may draw: one value, determined and valid.
func drawable(v Value) bool {
	return !isEmptyValue(v) && v.Kind != ValUndetermined && v.Kind != ValInvalid
}

// poolValues is the drawable values of held, each once for a unique subsetter, every occurrence else.
func (ctx *Context) poolValues(held []Value, unique bool) []Value {
	if unique {
		pool, _ := ctx.appendUniqueValues(nil, held, nil)
		return pool
	}
	return slices.DeleteFunc(slices.Clone(held), func(v Value) bool { return !drawable(v) })
}

// appendUniqueValues appends the drawable values of els to out, dropping one already seen, as a
// unique feature holds each value once; seen counts the values chosen and is made on the first.
func (ctx *Context) appendUniqueValues(out, els []Value, seen map[valueKey]int) ([]Value, map[valueKey]int) {
	for _, v := range els {
		if !drawable(v) {
			continue
		}
		key := ctx.valueKey(v)
		if seen[key] > 0 {
			continue
		}
		if seen == nil {
			seen = make(map[valueKey]int)
		}
		seen[key]++
		out = append(out, v)
	}
	return out, seen
}

// valuesAlsoIn keeps, in order, the values of pool that els also holds, each as many times as els holds it.
func (ctx *Context) valuesAlsoIn(pool, els []Value) []Value {
	in := make(map[valueKey]int, len(els))
	for _, v := range els {
		in[ctx.valueKey(v)]++
	}
	return slices.DeleteFunc(slices.Clone(pool), func(v Value) bool {
		key := ctx.valueKey(v)
		if in[key] == 0 {
			return true
		}
		in[key]--
		return false
	})
}

// valuesNotIn keeps, in order, the values of pool beyond the occurrences els holds.
func (ctx *Context) valuesNotIn(pool, els []Value) []Value {
	in := make(map[valueKey]int, len(els))
	for _, v := range els {
		in[ctx.valueKey(v)]++
	}
	return slices.DeleteFunc(slices.Clone(pool), func(v Value) bool {
		key := ctx.valueKey(v)
		if in[key] == 0 {
			return false
		}
		in[key]--
		return true
	})
}

// siblingSubsetterValues is the values the other features subsetting what fv subsets already
// hold: a value drawn for fv is one of them only where the subsetted feature has no other.
func (ctx *Context) siblingSubsetterValues(fv *FeatureValue, subsetted []subsetterSlot) map[valueKey]bool {
	var taken map[valueKey]bool
	take := func(sibling *FeatureValue) {
		if sibling == nil || sibling == fv || !sibling.Materialized {
			return
		}
		for _, v := range elementsOf(sibling.HeldValue()) {
			if drawable(v) {
				if taken == nil {
					taken = map[valueKey]bool{}
				}
				taken[ctx.valueKey(v)] = true
			}
		}
	}
	for _, slot := range subsetted {
		for _, feat := range ctx.subsettingFeaturesOf(slot.holder, slot.name) {
			take(slot.holder.FeatureValues[feat.Name])
		}
		// A sibling declared elsewhere counts once it holds a value: one not yet reached holds none.
		for _, rc := range ctx.reachingContextsOf(slot.holder, slot.name) {
			for _, holder := range ctx.heldDown(rc.context, rc.subsetter.down) {
				if feature, ok := ctx.slotDenoting(holder, rc.subsetter.feature); ok {
					take(holder.FeatureValues[feature])
				}
			}
		}
	}
	return taken
}

// bindingWitnesses draws, per binding constraining the named feature, as many of its other end's
// values as the binding links, from pool where the subsetted features fix one (KerML 1.1 §7.4.6).
func (ctx *Context) bindingWitnesses(inst *Instance, name string, composite *symbols.Symbol, pool []Value, pooled bool, taken map[valueKey]bool) (*witnessDraw, error) {
	draw := witnessDraw{ctx: ctx, inst: inst, fv: inst.FeatureValues[name], composite: composite, pooled: pooled, pool: pool, taken: taken}
	// A binding of an owner naming the feature through its path constrains it as well.
	for current, path := inst, name; current != nil; {
		if ctx.declaresBindings(current) {
			for _, binding := range ctx.bindingsOf(current, path) {
				if err := ctx.drawBindingWitnesses(&draw, inst, current, binding, path); err != nil {
					return nil, err
				}
			}
		}
		owner, ownerFeature := current.Owner()
		if owner == nil || ownerFeature == "" || !ctx.ownersDeclareBindings(owner) {
			break
		}
		path = ownerFeature + "." + path
		current = owner
	}
	draw.narrow()
	return &draw, nil
}

// ownersDeclareBindings reports whether inst or an owner of it declares a binding: where none
// does, a walk up from inst spells out no feature path, as no binding could name it.
func (ctx *Context) ownersDeclareBindings(inst *Instance) bool {
	for current := inst; current != nil; {
		if ctx.declaresBindings(current) {
			return true
		}
		owner, ownerFeature := current.Owner()
		if owner == nil || ownerFeature == "" {
			return false
		}
		current = owner
	}
	return false
}

// declaresBindings reports whether any type of inst declares a binding, so that a walk over
// its owners spells out a feature path only where a binding could name it.
func (ctx *Context) declaresBindings(inst *Instance) bool {
	if inst.Type != nil && len(ctx.objectBindings(inst.Type)) != 0 {
		return true
	}
	for _, typ := range inst.classifiers {
		if len(ctx.objectBindings(typ)) != 0 {
			return true
		}
	}
	return false
}

// witnessDraw is one bindingWitnesses draw: the feature drawn for, the pool it may draw
// from, what sibling subsetters hold, and what it has chosen so far.
type witnessDraw struct {
	ctx       *Context
	inst      *Instance
	fv        *FeatureValue
	composite *symbols.Symbol
	pooled    bool
	pool      []Value
	inPool    map[valueKey]int
	taken     map[valueKey]bool
	chosen    []Value
	seen      map[valueKey]int
	// required counts the leading chosen values an end requiring a link makes the feature hold;
	// within lists, per binding whose other end requires one, the values the feature's are among.
	required int
	within   [][]Value
}

// require draws every candidate ahead of the witnesses a binding only may link.
func (d *witnessDraw) require(candidates []Value) {
	n := len(d.chosen)
	d.pick(candidates, int64(len(candidates)))
	added := slices.Clone(d.chosen[n:])
	d.chosen = slices.Insert(d.chosen[:n:n], d.required, added...)
	d.required += len(added)
}

// narrow keeps of the chosen values and the pool those every within holds, which stand for
// the pool of a feature that has none.
func (d *witnessDraw) narrow() {
	if len(d.within) == 0 {
		return
	}
	for _, els := range d.within {
		d.chosen = d.ctx.valuesAlsoIn(d.chosen, els)
		if !d.pooled {
			d.pool, d.pooled = d.ctx.poolValues(els, d.fv.Feature.Unique), true
			continue
		}
		d.pool = d.ctx.valuesAlsoIn(d.pool, els)
	}
	d.seen = make(map[valueKey]int, len(d.chosen))
	for _, v := range d.chosen {
		d.seen[d.ctx.valueKey(v)]++
	}
}

// typed keeps the candidates the drawn feature may hold: objects for an object feature, else values its type admits.
func (d *witnessDraw) typed(candidates []Value) ([]Value, error) {
	kept := candidates[:0:0]
	for _, v := range candidates {
		admits := v.Kind == ValInstance
		if d.composite == nil || (!admits && d.ctx.model.semantics.IsDataType(d.composite)) {
			var err error
			if admits, err = d.ctx.poolAdmits(d.inst, d.fv, d.composite, v); err != nil {
				return nil, err
			}
		}
		if admits {
			kept = append(kept, v)
		}
	}
	return kept, nil
}

// pooledOccurrences is how many times a pooled draw may choose v, as often as the pool holds
// it: the pool index is built on the first candidate, so a walk that finds no binding never pays for it.
func (d *witnessDraw) pooledOccurrences(v Value) int {
	if d.inPool == nil {
		d.inPool = make(map[valueKey]int, len(d.pool))
		for _, p := range d.pool {
			d.inPool[d.ctx.valueKey(p)]++
		}
	}
	return d.inPool[d.ctx.valueKey(v)]
}

// drawBindingWitnesses draws from the other end of binding, when it constrains path at
// current, as many of that end's values as the binding links, by its ends' cross multiplicities.
func (ctx *Context) drawBindingWitnesses(draw *witnessDraw, inst, current *Instance, binding lower.Binding, path string) error {
	end := bindingEndForPath(binding, path)
	if end < 0 {
		return nil
	}
	constrains, err := ctx.constrainingBinding(current, binding)
	if err != nil || !constrains {
		return err
	}
	other, err := ctx.resolveBindingEndpoint(current, binding, 1-end)
	if err != nil {
		return err
	}
	// An end drawing its own values meanwhile has none to share yet; nor, for a binding an
	// owner declares, one that will draw them from what it subsets when read.
	if slices.ContainsFunc(other.locations, func(loc bindingLocation) bool {
		return ctx.drawingSubsetters[featureValueRef{instance: loc.instance.ID, feature: loc.name}] ||
			(current != inst && ctx.drawsFromSubsetted(loc))
	}) {
		return nil
	}
	for _, loc := range other.locations {
		if src, ok := loc.instance.FeatureValues[loc.name]; ok && src != draw.fv {
			ctx.listRead(src, draw.fv)
		}
	}
	// An end that cannot be read shares nothing here; validating the binding reports why.
	val, found, err := ctx.bindingEndpointValue(other, current, endMaterialized)
	if err != nil || !found {
		return nil
	}
	candidates, err := ctx.HeldElements(val)
	if err != nil {
		return nil
	}
	if candidates, err = draw.typed(candidates); err != nil {
		return err
	}
	// The other end requiring a link has this end's values among its own (KerML 1.1 §7.4.5.2).
	if cross, stated := ctx.endCross(binding, 1-end); stated && requiresLink(cross) {
		draw.within = append(draw.within, candidates)
	}
	// This end requiring one holds every value of the other.
	if cross, stated := ctx.endCross(binding, end); stated && requiresLink(cross) {
		draw.require(candidates)
		return nil
	}
	links, _ := ctx.bindingLinks(binding)
	draw.pick(candidates, links)
	return nil
}

// pick draws up to links admitted candidates, those no sibling subsetter holds first: a value as
// many times as the candidates and the pool both hold it, once for a unique subsetter.
func (d *witnessDraw) pick(candidates []Value, links int64) {
	if d.seen == nil {
		d.seen = make(map[valueKey]int)
	}
	held := make(map[valueKey]int, len(candidates))
	for _, v := range candidates {
		held[d.ctx.valueKey(v)]++
	}
	used := make([]bool, len(candidates))
	first := func(fresh bool) int {
		for i, v := range candidates {
			key := d.ctx.valueKey(v)
			most := held[key]
			if d.fv.Feature.Unique {
				most = 1
			}
			if d.pooled {
				most = min(most, d.pooledOccurrences(v))
			}
			if !used[i] && d.seen[key] < most && !(fresh && d.taken[key]) {
				return i
			}
		}
		return -1
	}
	for n := int64(0); n < links; n++ {
		pick := first(true)
		if pick < 0 {
			pick = first(false)
		}
		if pick < 0 {
			return
		}
		used[pick] = true
		d.chosen = append(d.chosen, candidates[pick])
		d.seen[d.ctx.valueKey(candidates[pick])]++
	}
}

// drawsFromSubsetted reports a feature at loc that holds no value yet and states none of its
// own, so that it draws its values from the features it subsets when read.
func (ctx *Context) drawsFromSubsetted(loc bindingLocation) bool {
	fv, ok := loc.instance.FeatureValues[loc.name]
	return ok && !fv.Materialized && !fv.Written && !fv.BindingDerived && !ctx.valueBinds(fv.Feature) &&
		(len(ctx.declaredSubsettedNamesOf(loc.instance, fv.Feature.Symbol)) != 0 || ctx.subsetsElsewhere(loc.instance, loc.name))
}

// pickFromPool fills chosen to want values from pool, those no sibling subsetter holds first.
func (ctx *Context) pickFromPool(chosen []Value, seen map[valueKey]int, pool []Value, taken map[valueKey]bool, want int64) ([]Value, map[valueKey]int) {
	if seen == nil {
		seen = make(map[valueKey]int)
	}
	for _, fresh := range []bool{true, false} {
		// A nonunique subsetter may hold each occurrence the pool holds: the nth is free while fewer are chosen.
		occurrence := make(map[valueKey]int, len(pool))
		for _, v := range pool {
			if int64(len(chosen)) >= want {
				return chosen, seen
			}
			key := ctx.valueKey(v)
			occurrence[key]++
			if seen[key] >= occurrence[key] || (fresh && taken[key]) {
				continue
			}
			chosen = append(chosen, v)
			seen[key]++
		}
	}
	return chosen, seen
}
