package runtime

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// instanceConforms reports whether an object is an instance of typ by its declaration or by
// a feature it was held as a value of (KerML 1.0 §7.3.4.1: a feature's values are instances of its types).
func (ctx *Context) instanceConforms(inst *Instance, typ *symbols.Symbol) bool {
	// All of the object's types at once: a difference reads the types it subtracts too.
	return ctx.model.semantics.ClassifiesTypes(inst.types(), typ) == semantics.ClassifiesAll
}

// isDirectTypeOf reports whether typ is already a direct type of an object: one it was
// declared by or held by, or a type one of those is typed by when typ declares no more.
func (ctx *Context) isDirectTypeOf(inst *Instance, typ *symbols.Symbol) bool {
	return slices.ContainsFunc(inst.types(), func(t *symbols.Symbol) bool {
		return symbols.SameElement(t, typ) || (!typ.IsFeature() && slices.Contains(ctx.directTypes(t), typ))
	})
}

// canClassify reports whether an object may be held by a feature typed by typ: it is one
// already, or every type classifying it is comparable with typ, so holding it narrows it.
func (ctx *Context) canClassify(inst *Instance, typ *symbols.Symbol) bool {
	if ctx.instanceConforms(inst, typ) {
		return true
	}
	if !ctx.comparableTypes(inst.Type, typ, map[*symbols.Symbol]bool{}) {
		return false
	}
	for _, c := range inst.classifiers {
		if !ctx.comparableTypes(c, typ, map[*symbols.Symbol]bool{}) {
			return false
		}
	}
	return true
}

// comparableTypes reports whether one of typ and other specializes the other. A
// feature stands for the types it is typed by, implicit base included.
func (ctx *Context) comparableTypes(typ, other *symbols.Symbol, seen map[*symbols.Symbol]bool) bool {
	if typ == nil || other == nil || ctx.modelConforms(typ, other) || ctx.modelConforms(other, typ) {
		return true
	}
	if !semantics.IsShapeFeature(typ) || seen[typ] {
		return false
	}
	seen[typ] = true
	for _, super := range ctx.model.semantics.DeclaredSupertypes(typ) {
		if !ctx.comparableTypes(super, other, seen) {
			return false
		}
	}
	return true
}

// classifyHeld classifies every object held as a value of feature by the feature itself,
// so it carries the features its type and body declare; the caller has checked each may be held.
// The value is classified whole: one object refused leaves every object as it was.
func (ctx *Context) classifyHeld(feature *symbols.Symbol, val Value) error {
	return ctx.classifyValues(feature, val, true)
}

// classifyWritten is classifyHeld for a value a write stated: an object written
// into a feature answers to it however else it is held, so the implied-collection
// deferral that the contribution path needs does not apply.
func (ctx *Context) classifyWritten(feature *symbols.Symbol, val Value) error {
	return ctx.classifyValues(feature, val, false)
}

// classifyValues classifies the objects of val by feature. With implied, an
// object held by a feature reaching this one only through subsetting implied
// by nesting is left as it is: it counts as the collection's value by kind,
// not by anything the collection declares.
func (ctx *Context) classifyValues(feature *symbols.Symbol, val Value, implied bool) error {
	if feature == nil {
		return nil
	}
	commit, rollback := ctx.beginJournal()
	for _, el := range elementsOf(val) {
		id, ok := el.Object()
		if !ok {
			continue
		}
		inst, ok := ctx.instances[id]
		if !ok || inst == nil || inst.Type == nil || (implied && ctx.impliedClassifier(inst, feature)) {
			continue
		}
		if err := ctx.classify(inst, feature); err != nil {
			rollback()
			return err
		}
	}
	commit()
	return nil
}

// impliedClassifier reports whether feature is a collection the feature holding inst
// reaches only through a subsetting implied by nesting: the object is one of its
// values by kind already, so the collection classifies it with nothing its own
// declaration does not.
func (ctx *Context) impliedClassifier(inst *Instance, feature *symbols.Symbol) bool {
	owner, name := inst.Owner()
	if owner == nil {
		return false
	}
	return !ctx.reachesSubsetted(owner, name, feature.Name, ctx.declaredSubsettedNamesOf) &&
		ctx.reachesSubsetted(owner, name, feature.Name, ctx.subsettedNamesOf)
}

// reachesSubsetted reports whether the feature of owner named from subsets the one
// named to, transitively along the edges of gives.
func (ctx *Context) reachesSubsetted(owner *Instance, from, to string, gives func(*Instance, *symbols.Symbol) []string) bool {
	lookup := func(name string) *symbols.Symbol {
		if fv, ok := owner.FeatureValues[name]; ok {
			return fv.Feature.Symbol
		}
		return nil
	}
	return reachesNames(lookup, from, to, func(sym *symbols.Symbol) []string {
		return gives(owner, sym)
	})
}

// reachesSubsettedType is reachesSubsetted for a type alone, over the features
// its instances would hold.
func (ctx *Context) reachesSubsettedType(typ *symbols.Symbol, from, to string, gives func(sym, owner *symbols.Symbol) []string) bool {
	byName := make(map[string]*symbols.Symbol)
	for _, feat := range ctx.FeaturesOf(typ) {
		if feat.Symbol != nil {
			byName[feat.Name] = feat.Symbol
		}
	}
	return reachesNames(func(name string) *symbols.Symbol { return byName[name] }, from, to, func(sym *symbols.Symbol) []string {
		return gives(sym, typ)
	})
}

// reachesNames walks the feature names of an owner from `from`, returning true
// when `to` is reached transitively along the edges of gives; lookup names the
// symbol of each feature, nil for none.
func reachesNames(lookup func(string) *symbols.Symbol, from, to string, gives func(*symbols.Symbol) []string) bool {
	var seen map[string]bool
	var queue []string
	for name := from; ; name, queue = queue[0], queue[1:] {
		if sym := lookup(name); sym != nil {
			for _, next := range gives(sym) {
				if next == to {
					return true
				}
				if seen == nil {
					seen = map[string]bool{from: true}
				}
				if !seen[next] {
					seen[next] = true
					queue = append(queue, next)
				}
			}
		}
		if len(queue) == 0 {
			return false
		}
	}
}

// ImpliedCollection reports whether the feature of inst named name is reached
// only through subsetting implied by nesting: enumeration surfaces skip it, an
// object it holds being listed under the declared feature that holds it.
func (ctx *Context) ImpliedCollection(inst *Instance, name string) bool {
	for _, of := range ctx.FeaturesOfObject(inst) {
		if of.Feature == nil || of.Feature.Symbol == nil || of.Name == name {
			continue
		}
		if ctx.reachesSubsetted(inst, of.Name, name, ctx.subsettedNamesOf) &&
			!ctx.reachesSubsetted(inst, of.Name, name, ctx.declaredSubsettedNamesOf) {
			return true
		}
	}
	return false
}

// ImpliedCollectionOfType is ImpliedCollection for a type alone, over the
// features its instances would hold.
func (ctx *Context) ImpliedCollectionOfType(typ *symbols.Symbol, name string) bool {
	for _, feat := range ctx.FeaturesOf(typ) {
		if feat.Name == name || feat.Symbol == nil {
			continue
		}
		if ctx.reachesSubsettedType(typ, feat.Name, name, ctx.subsettedNames) &&
			!ctx.reachesSubsettedType(typ, feat.Name, name, ctx.declaredSubsettedNames) {
			return true
		}
	}
	return false
}

// holdWritten makes the objects written to a feature of inst its values (KerML §7.3.4.1): a composite
// feature adopts the ownerless ones first, so the behaviors the feature adds start on a part of a whole.
// The write is journaled whole: a refused classification leaves ownership as it was.
func (ctx *Context) holdWritten(inst *Instance, fv *FeatureValue, val Value) error {
	if !holdsObjects(fv.Feature) {
		return nil
	}
	commit, rollback := ctx.beginHoldJournal()
	if err := ctx.adoptWritten(inst, fv, val); err != nil {
		rollback()
		return err
	}
	if err := ctx.classifyWritten(fv.Feature.heldBy(), val); err != nil {
		rollback()
		return err
	}
	if err := ctx.applyPendingToHeld(inst, fv, val, true); err != nil {
		rollback()
		return err
	}
	commit()
	return nil
}

// holdDeclared is admitted for a declared value (a default or a binding's), with the composite
// adoption holdWritten gives a written one; a refused value leaves ownership as it was.
func (ctx *Context) holdDeclared(inst *Instance, fv *FeatureValue, val Value) (Value, error) {
	commit, rollback := ctx.beginHoldJournal()
	if err := ctx.adoptWritten(inst, fv, val); err != nil {
		rollback()
		return Value{}, err
	}
	val, err := ctx.admitted(fv.Feature, val, admitDeclared)
	if err != nil {
		rollback()
		return Value{}, err
	}
	if err := ctx.applyPendingToHeld(inst, fv, val, false); err != nil {
		rollback()
		return Value{}, err
	}
	commit()
	return val, nil
}

// ownsHeld reports a composite usage (SysML v2 §7.6.2), whose objects are portions of the object holding
// it however they got there — instantiated, written, or stated by a default or a binding.
func (ctx *Context) ownsHeld(feat *EffectiveFeature) bool {
	return holdsObjects(feat) && semantics.UsageIsComposite(feat.Symbol) && !isSubjectUsage(feat.Symbol) &&
		!ctx.model.semantics.IsVariationFeature(feat.Symbol)
}

// adoptWritten makes inst the home (Instance.owner) of the ownerless objects a write to its composite
// feature holds, releasing the ones it drops; each change is noted for the journal under way to undo.
// Being a portion of inst does not depend on it: portionsOf reads the composite features themselves,
// so a write that would make inst a portion of itself is refused before anything is held; so is one
// that would give an ended inst a live portion, a portion's life lying within its whole's.
func (ctx *Context) adoptWritten(inst *Instance, fv *FeatureValue, val Value) error {
	if !ctx.ownsHeld(fv.Feature) {
		return nil
	}
	whole := ctx.lives[inst.ID]
	for _, el := range elementsOf(val) {
		id, ok := el.Object()
		if !ok {
			continue
		}
		child, found := ctx.instances[id]
		if !found {
			continue
		}
		if ctx.isPortionOf(inst, child) {
			return fmt.Errorf("%w: %s #%d would hold %s #%d, a whole it is a portion of, as a portion of itself",
				errOccurrenceLifetime, SymbolText(inst.Type), inst.ID, SymbolText(child.Type), child.ID)
		}
		if part := ctx.lives[id]; whole.ended != 0 && (part.ended == 0 || part.ended > whole.ended) {
			return fmt.Errorf("%w: %s #%d ended at %d and cannot hold %s #%d, %s, as a portion of itself",
				errOccurrenceLifetime, SymbolText(inst.Type), inst.ID, whole.ended, SymbolText(child.Type), child.ID, endedText(part))
		}
	}
	ctx.releaseDropped(inst, fv, val)
	for _, el := range elementsOf(val) {
		id, ok := el.Object()
		if !ok {
			continue
		}
		child, ok := ctx.instances[id]
		if !ok || child.owner != nil {
			continue
		}
		child.owner, child.ownerFeature = inst, fv.Feature.Name
		ctx.noteProbeUndo(func() { child.owner, child.ownerFeature = nil, "" })
	}
	return nil
}

// endedText says when a life ended, or that it has not.
func endedText(l life) string {
	if l.ended == 0 {
		return "live"
	}
	return fmt.Sprintf("ended at %d", l.ended)
}

// releaseDropped moves the home of an object the composite feature owned and the write no longer
// holds: to another composite feature still holding it, else free for the next feature written
// into to own it; each move is noted for the journal.
func (ctx *Context) releaseDropped(inst *Instance, fv *FeatureValue, val Value) {
	kept := map[int64]bool{}
	for _, el := range listedElements(val) {
		if id, ok := el.Object(); ok {
			kept[id] = true
		}
	}
	for _, el := range standingElements(fv.HeldValue()) {
		id, ok := el.Object()
		if !ok || kept[id] || requiredTail(val) != nil && holdsMember(val, id) {
			continue
		}
		child, ok := ctx.instances[id]
		if !ok || child.owner != inst || inst.FeatureValues[child.ownerFeature] != fv {
			continue
		}
		feature := child.ownerFeature
		child.owner, child.ownerFeature = ctx.otherHomeOf(child, fv)
		ctx.noteProbeUndo(func() { child.owner, child.ownerFeature = inst, feature })
	}
}

// otherHomeOf is the composite feature still holding child besides dropped — the lowest object's,
// its first feature by name, so the choice is the same on every run — or none.
func (ctx *Context) otherHomeOf(child *Instance, dropped *FeatureValue) (*Instance, string) {
	ids := slices.Sorted(maps.Keys(ctx.instances))
	for _, id := range ids {
		whole := ctx.instances[id]
		if whole == child || ctx.lives[id].destroyed {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(whole.FeatureValues)) {
			fv := whole.FeatureValues[name]
			if fv == dropped || fv.Feature == nil || fv.Feature.Name != name || !ctx.ownsHeld(fv.Feature) {
				continue
			}
			if holdsMember(fv.HeldValue(), child.ID) {
				return whole, name
			}
		}
	}
	return nil, ""
}

// isPortionOf reports whether inst is whole itself or one of the portions whole holds, transitively.
func (ctx *Context) isPortionOf(inst, whole *Instance) bool {
	return slices.Contains(ctx.portionsOf(whole), inst)
}

// classify records typ as a classifier of inst with the features and behaviors it adds; a
// type the object already conforms to adds nothing and is recorded as a direct type alone.
// It is one transaction: a failure, or a probe rolling it back, leaves the object, what its
// behaviors wrote, the bus and the objects they made as they were.
func (ctx *Context) classify(inst *Instance, typ *symbols.Symbol) error {
	if ctx.isDirectTypeOf(inst, typ) {
		return nil
	}
	inherited := ctx.instanceConforms(inst, typ)
	ctx.observeClassify(inst, typ)
	commit, rollback := ctx.beginJournal()
	// A classifier may redefine what a value taken from the shape read: what the take
	// left unmaterialized is materialized first, so the redefinition reaches the value.
	if !inherited && ctx.classifierRedeclares(inst, typ) {
		if err := ctx.settleOwed(inst); err != nil {
			rollback()
			return err
		}
	}
	classifiers, values, running := inst.classifiers, maps.Clone(inst.FeatureValues), len(inst.behaviors)
	ctx.noteProbeUndo(func() {
		if len(inst.behaviors) > running {
			ctx.forgetBehaviors(inst.behaviors[running:])
		}
		inst.classifiers, inst.FeatureValues = classifiers, values
		ctx.featureSlotsBySymbol = nil
	})
	inst.classifiers = append(inst.classifiers, typ)
	if inherited {
		commit()
		return nil
	}
	carried := make(map[string]bool, len(inst.FeatureValues))
	for name := range inst.FeatureValues {
		carried[name] = true
	}
	features := ctx.FeaturesOf(typ)
	for i := range features {
		feat := &features[i]
		if !carried[feat.Name] {
			fv := ctx.newFeatureValue(inst, feat)
			inst.FeatureValues[feat.Name] = fv
			ctx.indexFeatureSlot(inst, fv)
			continue
		}
		if err := ctx.refineFeatureValue(inst, inst.FeatureValues[feat.Name], feat, typ); err != nil {
			rollback()
			return err
		}
	}
	ctx.unfoldSubsettedDefaults(inst, typ, features)
	if err := ctx.aliasRedefinedFeatureValuesOf(inst, []*symbols.Symbol{typ}, carried, ctx.FeaturesOf(typ)); err != nil {
		rollback()
		return err
	}
	// The classifier's nested redefinitions refine the children materialized
	// already; the ones still to materialize pick them up from inst's types.
	if err := ctx.applyClassifierNestedRedefinitions(inst, typ); err != nil {
		rollback()
		return err
	}
	if err := ctx.startClassifierBehaviors(inst, len(ctx.created)); err != nil {
		rollback()
		return err
	}
	commit()
	return nil
}

// classifierRedeclares reports whether typ declares a feature inst does not hold, or one
// it holds under another declaration: classifying by it may change what inst's values read.
func (ctx *Context) classifierRedeclares(inst *Instance, typ *symbols.Symbol) bool {
	features := ctx.FeaturesOf(typ)
	for i := range features {
		if fv, ok := inst.FeatureValues[features[i].Name]; !ok || fv.Feature.Symbol != features[i].Symbol {
			return true
		}
	}
	return false
}

// refineFeatureValue makes a carried feature value read the classifier's declaration when it redefines the
// one read (KerML 1.0 §7.3.4.5), or the classifier specializes the type declaring it and so masks it (§7.3.2.1).
func (ctx *Context) refineFeatureValue(inst *Instance, fv *FeatureValue, feat *EffectiveFeature, typ *symbols.Symbol) error {
	have := fv.Feature
	if feat.Symbol == nil || have.Symbol == nil || feat.Symbol == have.Symbol {
		return nil
	}
	if !slices.Contains(ctx.redefinedFeatures(feat.Symbol, typ), have.Symbol) &&
		(!ctx.modelConforms(typ, have.OwnerType) || slices.Contains(ctx.redefinedFeatures(have.Symbol, have.OwnerType), feat.Symbol)) {
		return nil
	}
	return ctx.installFeatureValue(inst, fv, feat)
}

// fixedValuesAgree checks the value fv holds against each literal value another type of the object fixes
// for it: an object bound into a second feature is an instance of both (KerML 1.0 §7.3.4.6, §8.4.4.6.2).
func (ctx *Context) fixedValuesAgree(inst *Instance, fv *FeatureValue, name string) error {
	if len(inst.classifiers) == 0 || fv == nil || !fv.Materialized || fv.Written || !fv.Feature.Binds() {
		return nil
	}
	have := fv.Feature
	for _, typ := range inst.types() {
		features := ctx.FeaturesOf(typ)
		for i := range features {
			feat := &features[i]
			if !ctx.fixesBeside(feat, have, typ) {
				continue
			}
			stated, err := ctx.evalFeatureValueDefault(inst, &FeatureValue{Feature: feat}, name)
			if err == nil {
				stated, err = ctx.heldShape(feat, stated)
			}
			if err != nil {
				return err
			}
			if held := fv.HeldValue(); !ctx.sameFixedValues(feat, have, typ, stated, held) {
				return &bindingConflictError{
					Target: inst.Type.Name + "." + name,
					Left:   SymbolText(have.DefaultDecl), LeftValue: held,
					Right: SymbolText(feat.DefaultDecl), RightValue: stated,
				}
			}
		}
	}
	return nil
}

// fixesBeside reports whether feat, a feature of typ, fixes a literal value with `=` beside the literal one
// have fixes: both redefine one feature under any name, neither redefines the other nor is of a narrower type.
func (ctx *Context) fixesBeside(feat, have *EffectiveFeature, typ *symbols.Symbol) bool {
	if !feat.Binds() || feat.DefaultDecl == have.DefaultDecl {
		return false
	}
	redefined, held := ctx.redefinedFeatures(feat.DefaultDecl, typ), ctx.redefinedFeatures(have.DefaultDecl, have.OwnerType)
	return !ctx.modelConforms(typ, have.OwnerType) && !ctx.modelConforms(have.OwnerType, typ) &&
		!slices.Contains(redefined, have.DefaultDecl) && !slices.Contains(held, feat.DefaultDecl) &&
		slices.ContainsFunc(redefined, func(sym *symbols.Symbol) bool { return slices.Contains(held, sym) }) &&
		ctx.statesLiteral(feat.DefaultValueID) && ctx.statesLiteral(have.DefaultValueID)
}

// sameFixedValues reports whether two features fix one value: collections of a feature neither
// declares ordered, nor any it redefines, are the same in any order (KerML 1.0 §7.3.4.2).
func (ctx *Context) sameFixedValues(feat, have *EffectiveFeature, typ *symbols.Symbol, stated, held Value) bool {
	ordered := func(sym, owner *symbols.Symbol) bool {
		return semantics.DeclaredOrdered(sym) || slices.ContainsFunc(ctx.redefinedFeatures(sym, owner), semantics.DeclaredOrdered)
	}
	if stated.Kind != ValSequence || held.Kind != ValSequence || ordered(feat.Symbol, typ) || ordered(have.Symbol, have.OwnerType) {
		return ctx.equalValues(stated, held)
	}
	statedElems, heldElems := elementsOf(stated), elementsOf(held)
	if len(statedElems) != len(heldElems) {
		return false
	}
	// Equal values share a key, so each is looked for among the few values of its key.
	rest := make(map[valueKey][]Value, len(heldElems))
	for _, elem := range heldElems {
		key := ctx.valueKey(elem)
		rest[key] = append(rest[key], elem)
	}
	for _, elem := range statedElems {
		key := ctx.valueKey(elem)
		at := slices.IndexFunc(rest[key], func(other Value) bool { return ctx.valueEqual(elem, other) })
		if at < 0 {
			return false
		}
		rest[key] = slices.Delete(rest[key], at, at+1)
	}
	return true
}

// statesLiteral reports an expression of literals, `()`, operators and sequences alone: its value is
// the same read against any object.
func (ctx *Context) statesLiteral(id program.ExprID) bool {
	expr := ctx.model.exprs.At(id)
	if expr == nil {
		return false
	}
	switch expr.Kind {
	case program.ExprInt, program.ExprReal, program.ExprBool, program.ExprString, program.ExprInfinity, program.ExprNull:
		return true
	case program.ExprOp, program.ExprSequence:
		return !slices.ContainsFunc(expr.Args, func(arg program.ExprID) bool { return !ctx.statesLiteral(arg) })
	}
	return false
}

// installFeatureValue puts the classifier's declaration on a carried feature
// value without asking whether it outranks the one read: the caller has
// decided it does (see refineFeatureValue and refineNestedBelow).
func (ctx *Context) installFeatureValue(inst *Instance, fv *FeatureValue, feat *EffectiveFeature) error {
	have := fv.Feature
	ctx.noteProbeWrite(fv)
	if !fv.Materialized || (!fv.Written && feat.DefaultValue != have.DefaultValue) {
		ctx.invalidateDependents(fv)
		ctx.initFeatureValue(inst, fv, feat)
		ctx.reindexFeatureValue(inst, fv, have)
		return nil
	}
	how := admitDeclared
	if fv.Written {
		how = admitWritten
	}
	held := fv.HeldValue()
	what := func() string { return fmt.Sprintf("feature value %s.%s", inst.Type.Name, feat.Name) }
	if err := ctx.checkAdmits(feat, what, &held, how); err != nil {
		return err
	}
	val, err := ctx.admitted(feat, held, how)
	if err != nil {
		return err
	}
	fv.Feature, fv.Value, fv.Values = feat, Value{}, Value{}
	if feat.Scalar() {
		fv.Value = val
	} else {
		fv.Values = val
	}
	ctx.reindexFeatureValue(inst, fv, have)
	return nil
}

// declaredBy gathers what each of an object's types declares for it, in type order and once
// per declaring scope: a classifier adds only what the types before it do not declare.
func declaredBy[T any](ctx *Context, types []*symbols.Symbol, of func(*symbols.Symbol) []T, scopeOf func(T) *symbols.Scope) []T {
	if len(types) == 1 {
		return of(types[0])
	}
	// The scopes the earlier types cover are gathered only once a later type declares
	// something, since most features have nothing declared for them.
	var covered map[*symbols.Scope]bool
	cover := func(typ *symbols.Symbol) {
		covered[DeclScope(typ)] = true
		for _, sup := range ctx.model.semantics.AllSupertypes(typ) {
			covered[DeclScope(sup)] = true
		}
	}
	var out []T
	for i, typ := range types {
		rels := of(typ)
		if len(rels) != 0 && covered == nil {
			covered = map[*symbols.Scope]bool{}
			for _, earlier := range types[:i] {
				cover(earlier)
			}
		}
		for _, rel := range rels {
			if scope := scopeOf(rel); scope == nil || !covered[scope] {
				out = append(out, rel)
			}
		}
		if covered != nil {
			cover(typ)
		}
	}
	return out
}

// bindingsOf returns the binding connectors of inst's types involving the named feature,
// save a library binding over a Kernel frame member the object holds no value of
// (ControlPerformances.kerml `whileDecision.thenClause = body`): the library states how its
// frame derives, and what the object holds under the feature is read as held.
func (ctx *Context) bindingsOf(inst *Instance, name string) []lower.Binding {
	bindings := declaredBy(ctx, inst.types(),
		func(typ *symbols.Symbol) []lower.Binding { return ctx.bindingsForFeature(typ, name) },
		func(b lower.Binding) *symbols.Scope { return b.Scope })
	if slices.ContainsFunc(bindings, func(b lower.Binding) bool { return ctx.bindsUnheldFrameMember(inst, b) }) {
		bindings = slices.DeleteFunc(slices.Clone(bindings), func(b lower.Binding) bool { return ctx.bindsUnheldFrameMember(inst, b) })
	}
	return bindings
}

// bindsUnheldFrameMember reports a library binding with an end through a Kernel frame
// member of the object that holds no feature value, which no read or write can reach.
// A binding the model declares is kept, so its unresolved end is reported.
func (ctx *Context) bindsUnheldFrameMember(inst *Instance, b lower.Binding) bool {
	if b.Scope == nil || !ctx.model.resolver.Index().IsLibraryDocument(b.Scope.DocName()) {
		return false
	}
	for _, end := range b.Ends {
		head, _, _ := strings.Cut(end.HolderPath(), ".")
		if head == "" {
			continue
		}
		if _, held := inst.FeatureValues[head]; held {
			continue
		}
		if sym, found := ctx.model.semantics.LookupMember(inst.Type, head); found && sym != nil && ctx.kernelFrameMember(sym) {
			return true
		}
	}
	return false
}

// connectionsOf returns the connections inst owns through each of its types.
func (ctx *Context) connectionsOf(inst *Instance) []lower.Connection {
	return declaredBy(ctx, inst.types(), ctx.objectConnections,
		func(c lower.Connection) *symbols.Scope { return c.Scope })
}

// anonymousConnectorsOf returns the unnamed connector usages an object of types owns.
func (ctx *Context) anonymousConnectorsOf(types []*symbols.Symbol) []*symbols.Symbol {
	return declaredBy(ctx, types, ctx.anonymousConnectors,
		func(sym *symbols.Symbol) *symbols.Scope { return sym.OwnerScope })
}

// subsettingFeaturesOf returns the features of inst subsetting the named one through any
// of its types, in declaration order, each once.
func (ctx *Context) subsettingFeaturesOf(inst *Instance, name string) []EffectiveFeature {
	types := inst.types()
	if len(types) == 1 {
		return ctx.SubsettingFeatures(inst, types[0], name)
	}
	seen := map[string]bool{}
	var out []EffectiveFeature
	for _, typ := range types {
		for _, feat := range ctx.SubsettingFeatures(inst, typ, name) {
			if !seen[feat.Name] {
				seen[feat.Name] = true
				out = append(out, feat)
			}
		}
	}
	return out
}

// subsettedNamesOf returns the features of inst that its feature sym subsets, through any of its types.
func (ctx *Context) subsettedNamesOf(inst *Instance, sym *symbols.Symbol) []string {
	return ctx.namesOfThroughTypes(inst, sym, ctx.subsettedNames)
}

// declaredSubsettedNamesOf is subsettedNamesOf for the declared subsettings alone.
func (ctx *Context) declaredSubsettedNamesOf(inst *Instance, sym *symbols.Symbol) []string {
	return ctx.namesOfThroughTypes(inst, sym, ctx.declaredSubsettedNames)
}

func (ctx *Context) namesOfThroughTypes(inst *Instance, sym *symbols.Symbol, of func(sym, owner *symbols.Symbol) []string) []string {
	types := inst.types()
	if len(types) == 1 {
		return of(sym, types[0])
	}
	seen := map[string]bool{}
	var out []string
	for _, typ := range types {
		for _, name := range of(sym, typ) {
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	return out
}
