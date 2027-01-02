package runtime

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// maxBehaviorBindingDepth bounds the chain of names an `exhibit`/`perform`
// declaration is followed through to the element stating the body, so a binding
// that names itself is reported rather than followed forever.
const maxBehaviorBindingDepth = 32

// Instance is a runtime-materialized object (Tier 2).
type Instance struct {
	ID            int64                    // unique identity
	Type          *symbols.Symbol          // the def/usage symbol this instantiates
	FeatureValues map[string]*FeatureValue // feature name → feature value
	// classifiers are the features this object was held as a value of since it
	// was materialized, each of which classifies it further (see classify.go).
	classifiers []*symbols.Symbol
	// Ends are the ends of the connector this object materializes, in declaration
	// order, and nil for an object that is no connector. A named end also reads
	// through the feature value of that name; the order is what an end with no name of its
	// own is identified by.
	Ends []ConnectorEnd

	// anonymous holds, per anonymous connector declared, the object it materialized
	// to, 0 for one not materialized yet; nil until any is asked for.
	anonymous []int64

	// keptAnonymous holds the identities those objects had before a carry-over, by
	// the declaration each was of, until the one materialized again here takes it back.
	keptAnonymous []keptAnonymous

	// keptConnectors holds, per feature value of a named connector, the identities the objects
	// of it had before a carry-over, in order, which the ones materialized again take back.
	keptConnectors map[*FeatureValue][]int64

	// behaviors are the executions of the behaviors the object's type exhibits or
	// performs, in declaration order, each bound to this object's identity.
	behaviors []*ObjectBehavior

	// runs are the runs of the behaviors the object's type declares without `perform` or
	// `exhibit`, in begin order: those under way and the latest of each (see owned_runs.go).
	runs []ownedRun

	// owner is the object holding this one as the feature value named ownerFeature,
	// nil for an object no other holds. A nested object reaches its siblings
	// through it.
	owner        *Instance
	ownerFeature string
	// constructedFor is the object whose feature constructedFeature has a constructor value
	// that made this one: it owns it not, yet its connections join the ports it reads it by.
	constructedFor     *Instance
	constructedFeature string

	// performance is the action node performance this object is, nil for any other;
	// performed marks an object an action's or a node's performance runs or ran as.
	performance *actionFrame
	performed   bool

	// explicit marks an object a caller asked for by name, which stands on its
	// own even where its usage is a feature of a type.
	explicit bool

	// owed are the derived values this object took from its shape before
	// materializing all their derivations read (see shared_default.go).
	owed []owedDefault

	// nested are the tails of the nested redefinitions applying below this
	// object, each the chain rest a member of it applies (see nested_redefinition.go).
	nested []pendingRedefinition
}

// Owner answers the object holding this one and the feature of it that does, or
// nil and "" for an object no other holds.
func (inst *Instance) Owner() (*Instance, string) {
	return inst.owner, inst.ownerFeature
}

// keepConnector remembers the identity an object of a named connector feature value had, after
// those of the objects before it, so the one materialized again against the new declarations keeps it.
func (inst *Instance) keepConnector(fv *FeatureValue, id int64) {
	if inst.keptConnectors == nil {
		inst.keptConnectors = make(map[*FeatureValue][]int64)
	}
	inst.keptConnectors[fv] = append(inst.keptConnectors[fv], id)
}

// Feature value holds the runtime value(s) for one feature.
type FeatureValue struct {
	Feature        *EffectiveFeature
	body           *bodyCell
	Value          Value // scalar feature value (multiplicity [1])
	Values         Value // collection feature value (Sequence or Set)
	Materialized   bool  // lazy flag: has this feature value been instantiated?
	Written        bool  // a run assigned this value, so no default derives it again
	BindingDerived bool  // value came from binding propagation rather than a write
	// Assumed marks a value fixed by nothing but the feature's multiplicity: its
	// minimum materialized, or contributions short of its maximum.
	Assumed bool
	// dependents are the derived values that read this one, to unmaterialize when
	// it changes; nil until one does (see dependents.go).
	dependents []*FeatureValue
	// reads are the feature values a `=` value listed itself on, to delist from when
	// derived again; nil until it is derived.
	reads []*FeatureValue
	// changing is set while a write to this value is under way, so a write nested
	// in it counts as part of it (see beforeWrite).
	changing bool
	// intrinsic marks a value the feature's declarations alone materialized, which
	// every occurrence of the shape holds alike (see shared_default.go).
	intrinsic bool
	// made is the object a single-valued feature made for itself, which it holds again when it makes one anew.
	made int64
}

// HeldValue is the value the feature value reads as: its collection when the feature is
// multi-valued, otherwise its scalar.
func (s *FeatureValue) HeldValue() Value {
	if s.Values.Kind != ValInvalid {
		return s.Values
	}
	return s.Value
}

// ReadValue is what the feature value reads as in an expression: what it holds, or the
// empty sequence when it holds nothing and its multiplicity admits that. A required
// feature holding nothing is uninitialized.
func (s *FeatureValue) ReadValue(name string) (Value, error) {
	value := s.HeldValue()
	if value.Kind != ValInvalid {
		return value, nil
	}
	if lower := s.Feature.Multiplicity.Lower; lower.Known && !lower.Infinite && lower.Value == 0 {
		return (*Context)(nil).collectionOf(s.Feature, nil), nil
	}
	return Value{}, fmt.Errorf("%w: %s", errUninitializedFeatureValue, name)
}

// UnsetText is how every surface spells a feature value that holds no value: a valueless
// feature of a value type, whose instances are values rather than objects.
const UnsetText = "<unset>"

// HoldsNoValue reports whether a value is an object materialized for a valueless
// feature of a value type. Such an object has no feature that could hold a value
// and is no value itself (KerML: a DataType classifies values), so it reads as
// unset rather than as an object.
func (ctx *Context) HoldsNoValue(val Value) bool {
	if val.Kind != ValInstance {
		return false
	}
	inst, ok := ctx.instances[val.Instance]
	return ok && semantics.IsValueType(inst.Type) && !ctx.shapeHoldsValue(inst.Type)
}

// shapeHoldsValue reports whether an object of typ carries a value of its own: a record's
// features, or a field the model adds to a value-held type (`:>> mRefs = (m, m)`, `label`).
func (ctx *Context) shapeHoldsValue(typ *symbols.Symbol) bool {
	features := ctx.FeaturesOf(typ)
	if len(features) == 0 {
		return false
	}
	if !ctx.model.semantics.ValueHeld(typ) {
		return true
	}
	usages := ctx.usageAndSpecializedUsages(typ)
	for _, feat := range features {
		if !holdsRecordField(feat.Symbol) {
			continue
		}
		// A library usage's own body (`:>> mRefs default (m, m, m)`) describes the particular
		// frame it names, for the usage and for a usage specializing it (`attribute local :> …`).
		if !ctx.libraryDeclared(feat.Symbol) || usages[feat.OwnerType] {
			return true
		}
	}
	return false
}

// usageAndSpecializedUsages is typ, when it is a usage, with every usage it
// directly specializes (`attribute local :> ...Frame;`); a definition contributes nothing.
func (ctx *Context) usageAndSpecializedUsages(typ *symbols.Symbol) map[*symbols.Symbol]bool {
	usages := map[*symbols.Symbol]bool{}
	if usageSymbol(typ) {
		usages[typ] = true
	}
	for _, sup := range ctx.model.semantics.DirectSupertypes(typ) {
		if usageSymbol(sup) {
			usages[sup] = true
		}
	}
	return usages
}

// usageSymbol reports whether sym declares a usage — a feature — rather than a
// definition; a KerML classifier is parsed as a usage node but classifies.
func usageSymbol(sym *symbols.Symbol) bool {
	_, ok := sym.Decl.(*ast.Usage)
	return ok && !sym.Kind.IsDefinition()
}

// noValueError reports the read of node, which found the unset value val, naming
// the feature that holds it.
func (ctx *Context) noValueError(val Value, node ast.Node) *NoValueError {
	err := &NoValueError{Feature: conditionText(node)}
	if inst, ok := ctx.instances[val.Instance]; ok && inst.owner != nil {
		if fv, ok := inst.owner.FeatureValues[inst.ownerFeature]; ok && fv.Feature != nil {
			err.Symbol = fv.Feature.Symbol
		}
	}
	return err
}

// Instantiate materializes an instance of the given usage/definition symbol.
// Allocates ID, creates feature values per FeaturesOf(sym), evaluates default values,
// leaves composite features lazy, then starts the behaviors the type exhibits or
// performs and runs them to quiescence. Returns the instance or an error.
//
// Each call materializes a distinct object with an identity and behaviors of its
// own. The object becomes what the usage denotes from then on, so an expression
// naming the usage or a feature path under it reads this object as it was run.
func (ctx *Context) Instantiate(sym *symbols.Symbol) (*Instance, error) {
	return ctx.InstantiateRead(sym, nil)
}

// SubjectObject returns the object a check naming sym is about, standing on its own from then
// on: the one a read of the usage reaches, whatever made it, else one instantiated here.
func (ctx *Context) SubjectObject(sym *symbols.Symbol) (*Instance, error) {
	sym = ctx.declaredSymbol(sym)
	if !ctx.registersOccurrence(sym) {
		return ctx.Instantiate(sym)
	}
	objs, denoted, err := ctx.suppliedObjects(sym)
	if err != nil {
		return nil, err
	}
	if !denoted {
		return ctx.Instantiate(sym)
	}
	if len(objs) != 1 {
		return ctx.instantiateBeside(sym)
	}
	inst := objs[0]
	if !inst.explicit {
		ctx.noteProbeUndo(func() { inst.explicit = false })
		inst.explicit = true
	}
	return inst, nil
}

// suppliedObjects is the objects bindings or subsetting usages give a namespace usage, and
// whether any do, found as a run of its own: an earlier run's steps are not charged to it.
func (ctx *Context) suppliedObjects(sym *symbols.Symbol) ([]*Instance, bool, error) {
	defer ctx.beginRun()()
	if objs, bound, err := ctx.namespaceBoundObjects(sym); err != nil || bound {
		return objs, bound, err
	}
	return ctx.namespacedSubsetObjects(sym)
}

// instantiateBeside makes an object standing for a usage that denotes none or several in a check;
// it is never recorded as what the usage denotes, so its own behaviors read those objects too.
func (ctx *Context) instantiateBeside(sym *symbols.Symbol) (*Instance, error) {
	inst, err := ctx.instantiateAs(sym, 0)
	if err != nil {
		return nil, err
	}
	inst.explicit = true
	return inst, nil
}

// InstantiateWhole is InstantiateRead kept whole or not at all: a failure restores
// the context to where it stood, undoing what the older objects the creation
// reached did and what the trace recorded.
func (ctx *Context) InstantiateWhole(sym *symbols.Symbol, read func(*Instance) error) (inst *Instance, err error) {
	err = ctx.ReadWhole(func() (err error) {
		inst, err = ctx.InstantiateRead(sym, read)
		return err
	})
	if err != nil {
		return nil, err
	}
	return inst, nil
}

// ReadWhole runs read kept whole or not at all: a failure restores the context
// to where it stood, releasing the objects the read made on the way.
func (ctx *Context) ReadWhole(read func() error) error {
	before, err := ctx.snapshotScoped()
	if err != nil {
		return err
	}
	defer before.Release()
	if err := read(); err != nil {
		before.Restore()
		return err
	}
	return nil
}

// InstantiateRead is Instantiate with read run over the new object before it is
// returned, as one creation: a read that fails abandons the object with all it
// materialized, so a context under a bound is left as it was.
func (ctx *Context) InstantiateRead(sym *symbols.Symbol, read func(*Instance) error) (*Instance, error) {
	mark, attached := len(ctx.created), len(ctx.objectBehaviors)
	inst, err := ctx.materialize(sym, 0, nil, "")
	if err != nil {
		ctx.abandonInstancesSince(mark)
		return nil, err
	}
	// Registered before its behaviors start, so one of them naming the usage
	// reaches this object; a failed start abandons the occurrence with it.
	inst.explicit = true
	prior, hadPrior := ctx.occurrences[sym]
	restore := func() {
		if hadPrior {
			ctx.occurrences[sym] = prior
		}
	}
	if ctx.registersOccurrence(sym) {
		ctx.noteProbeUndo(func() {
			if hadPrior {
				ctx.occurrences[sym] = prior
			} else {
				delete(ctx.occurrences, sym)
			}
		})
		ctx.occurrences[sym] = []int64{inst.ID}
	}
	if err := ctx.startClassifierBehaviors(inst, mark); err != nil {
		restore()
		return nil, err
	}
	if read != nil {
		if err := read(inst); err != nil {
			ctx.abandonCreationSince(mark, attached)
			restore()
			return nil, err
		}
	}
	return inst, nil
}

// instantiateAs materializes an object under the given identity, falling back to
// the next one this context hands out when that identity is none or taken here.
func (ctx *Context) instantiateAs(sym *symbols.Symbol, id int64) (*Instance, error) {
	return ctx.instantiateOwnedBy(sym, id, nil, "")
}

// instantiateOwnedBy materializes an object held by owner as the feature value
// named feature. The owner is recorded before any behavior starts, so a behavior
// addressing a sibling reaches the object its owner holds rather than a second
// one.
func (ctx *Context) instantiateOwnedBy(sym *symbols.Symbol, id int64, owner *Instance, feature string) (*Instance, error) {
	// A creation that fails leaves none of the objects it reached behind, however
	// deeply nested or however a behavior of it addressed them.
	mark := len(ctx.created)
	inst, err := ctx.materialize(sym, id, owner, feature)
	if err != nil {
		ctx.abandonInstancesSince(mark)
		return nil, err
	}
	if err := ctx.startClassifierBehaviors(inst, mark); err != nil {
		return nil, err
	}
	return inst, nil
}

// newFeatureValue is the unmaterialized feature value inst holds for feat.
func (ctx *Context) newFeatureValue(inst *Instance, feat *EffectiveFeature) *FeatureValue {
	fv := &FeatureValue{}
	ctx.initFeatureValue(inst, fv, feat)
	return fv
}

// initFeatureValue makes fv the unmaterialized feature value inst holds for feat; an admitted constant
// default is folded eagerly, any other default is left for GetFeatureValue to evaluate and report.
func (ctx *Context) initFeatureValue(inst *Instance, fv *FeatureValue, feat *EffectiveFeature) {
	*fv = FeatureValue{Feature: feat}
	if ctx.valueBinds(feat) && feat.Scalar() && !ctx.model.semantics.IsVariationFeature(feat.Symbol) &&
		ctx.restatedInValuedBody(feat) == "" && !ctx.defaultYieldsToSubsetters(inst, feat) && !ctx.portionReadsWhole(inst, feat) &&
		!feat.YieldsToBinding && !ctx.readsContainerSubject(inst, feat) {
		if semVal, ok := ctx.model.exprs.Entry(feat.DefaultValueID).Folded(ctx.model.semantics, ctx.maxIntegerBits); ok {
			val := Value{Kind: ValConst, Const: semVal}
			if ctx.checkDefault(inst, fv, feat.Name, &val, admitDeclared) == nil {
				fv.Value = val
				fv.Materialized, fv.intrinsic = true, true
			}
		}
	}
}

// defaultYieldsToSubsetters reports whether feat's `default` may be superseded by a
// feature of one of inst's types subsetting it, so it must wait to be read rather than be folded.
func (ctx *Context) defaultYieldsToSubsetters(inst *Instance, feat *EffectiveFeature) bool {
	if !feat.defaultIsFallback() {
		return false
	}
	for _, typ := range inst.types() {
		if len(ctx.SubsettingFeatures(nil, typ, feat.Name)) > 0 {
			return true
		}
	}
	return ctx.reachedByASubsetter(inst, feat.Name)
}

// unfoldSubsettedDefaults reopens the folded fallback defaults of inst that the
// features of classifier typ subset, so the next read takes their contributions.
func (ctx *Context) unfoldSubsettedDefaults(inst *Instance, typ *symbols.Symbol, features []EffectiveFeature) {
	for i := range features {
		if features[i].Symbol != nil {
			ctx.unfoldDefaults(inst, ctx.declaredSubsettedNames(features[i].Symbol, typ), map[string]bool{})
		}
	}
}

// unfoldDefaults reopens the folded fallback defaults among the named features of inst and those they subset.
func (ctx *Context) unfoldDefaults(inst *Instance, names []string, seen map[string]bool) {
	for _, name := range names {
		fv, ok := inst.FeatureValues[name]
		if seen[name] || !ok || fv.Feature == nil || fv.Feature.Symbol == nil {
			continue
		}
		seen[name] = true
		if fv.Materialized && !fv.Written && ctx.valueBinds(fv.Feature) && fv.Feature.defaultIsFallback() {
			ctx.noteProbeWrite(fv)
			fv.Value, fv.Values, fv.Materialized, fv.intrinsic = Value{}, Value{}, false, false
			ctx.forgetBoundOutside()
			ctx.invalidateDependents(fv)
		}
		ctx.unfoldDefaults(inst, ctx.declaredSubsettedNamesOf(inst, fv.Feature.Symbol), seen)
	}
}

// materialize builds the object and its feature values and registers it, before
// any behavior of it starts: an entry action reads the object's declared
// defaults, and a behavior can already reach the object it belongs to. It is
// held by owner as the feature named feature, or by nothing when owner is nil; a
// holder records the object it holds before those behaviors run, so one
// addressing it back through its holder reaches this object rather than a second.
func (ctx *Context) materialize(sym *symbols.Symbol, id int64, owner *Instance, feature string) (*Instance, error) {
	defer ctx.beginRun()()

	// Check step limit (I3)
	if err := ctx.incrementStep(); err != nil {
		return nil, err
	}
	if err := ctx.instanceRoom(); err != nil {
		return nil, err
	}

	if _, taken := ctx.instances[id]; taken || id <= 0 {
		id = ctx.allocateID()
	}
	ctx.claimID(id)

	// Get effective features
	features := ctx.FeaturesOf(sym)

	// A nested redefinition written on a type of this object's owner redefines a
	// feature below it: what applies on this object overrides its shape now, and
	// what applies below carries on it (see nested_redefinition.go).
	pending := ctx.pendingNestedRedefinitions(owner, feature)
	// The chains the object's own type and what it specializes declare reach
	// its members the same way, so a valued one governs an inherited bound
	// value (GovernedByChain) before the member materializes.
	for _, src := range append([]*symbols.Symbol{sym}, ctx.model.semantics.MemberSources(sym)...) {
		for _, nr := range ctx.model.semantics.NestedRedefinitionsOf(src) {
			if len(nr.Path) > 1 {
				pending = append(pending, pendingRedefinition{rest: nr.Path, sym: nr.Feature})
			}
		}
	}

	// Create instance
	inst := &Instance{
		ID:            id,
		Type:          sym,
		FeatureValues: make(map[string]*FeatureValue, len(features)),
		owner:         owner,
		ownerFeature:  feature,
	}
	if len(pending) > 0 {
		features, inst.nested = ctx.applyNestedRedefinitions(sym, features, pending)
	}
	features = ctx.withConjoinedTypes(inst, owner, feature, features)
	features = ctx.withBoundMembers(inst, owner, feature, features)

	// Create feature value for each feature, allocated as one block.
	values := make([]FeatureValue, len(features))
	for i := range features {
		fv := &values[i]
		ctx.initFeatureValue(inst, fv, &features[i])
		inst.FeatureValues[features[i].Name] = fv
	}

	// A redefining feature declares the feature it redefines again, so the two
	// names read one feature value, under every type of the object at once.
	if err := ctx.aliasRedefinedFeatureValuesOf(inst, inst.types(), nil, features); err != nil {
		return nil, err
	}
	ctx.bindImplicitSatisfactionSubject(inst, owner)

	// Register instance
	ctx.registerInstance(inst)
	ctx.beginLife(inst)

	if ctx.trace != nil {
		ctx.trace.recordObjectMaterialized(SymbolText(sym), inst.ID)
	}

	return inst, nil
}

// occurrenceOf returns the object a usage denotes, materializing it once: a part
// declared in a package names one occurrence, so reading its features twice
// reads the same object.
// beganWithRun dates the object a package-level usage denotes from the run's
// first activation: it exists throughout the run, not from its first read.
func (ctx *Context) beganWithRun(inst *Instance) {
	l := ctx.lives[inst.ID]
	if l.began <= 1 {
		return
	}
	// reached stays where the read materialized it, so `create` can still start it there.
	l.began, l.beganAt = 1, 0
	ctx.lives[inst.ID] = l
	ctx.livesChanged()
}

func (ctx *Context) occurrenceOf(sym *symbols.Symbol) (*Instance, error) {
	if objs, bound, err := ctx.namespaceBoundObjects(sym); err != nil {
		return nil, err
	} else if bound && len(objs) == 1 {
		return objs[0], nil
	} else if bound {
		return nil, fmt.Errorf("usage %s: %w: denotes %d occurrences, not one", SymbolText(sym), ErrMultiplicityViolation, len(objs))
	}
	if objs, subsetted, err := ctx.namespacedSubsetObjects(sym); err != nil {
		return nil, err
	} else if subsetted && len(objs) == 1 {
		return objs[0], nil
	} else if subsetted {
		return nil, fmt.Errorf("usage %s: %w: denotes %d occurrences, not one", SymbolText(sym), ErrMultiplicityViolation, len(objs))
	}
	return ctx.makeOccurrence(sym, nil, func(inst *Instance) {
		ctx.occurrences[sym] = []int64{inst.ID}
		if owner := sym.Owner(); owner == nil || owner.Kind == symbols.SymbolPackage {
			ctx.beganWithRun(inst)
		}
	})
}

// bodyOccurrence is the object a part declared in a `{ … }` body denotes on holder, the object the
// body is read on: one per holder, enclosed by it, so it reads holder's values (KerML 8.4.4.9.3).
func (ctx *Context) bodyOccurrence(sym *symbols.Symbol, holder *Instance) (*Instance, error) {
	key := bodyOccurrenceKey{holder: holder.ID, part: sym}
	if inst, live := ctx.instances[ctx.bodyOccurrences[key]]; live && inst.Type == sym && inst.owner == holder {
		return inst, nil
	}
	return ctx.makeOccurrence(sym, holder, func(inst *Instance) { ctx.bodyOccurrences[key] = inst.ID })
}

// bodyOccurrenceKey identifies the object a body's part denotes on one holder of the body's value.
type bodyOccurrenceKey struct {
	holder int64
	part   *symbols.Symbol
}

// makeOccurrence makes the one object sym denotes, enclosed by owner when it has one, and
// starts its behaviors; record notes it as made before they start.
func (ctx *Context) makeOccurrence(sym *symbols.Symbol, owner *Instance, record func(*Instance)) (*Instance, error) {
	// The occurrence is recorded before its behaviors start, so a behavior that
	// reaches the usage it belongs to reads this object rather than a second one.
	mark := len(ctx.created)
	commit, rollback, drain := ctx.connectorJournal(sym)
	inst, err := ctx.materializeMember(sym, 0, owner, "")
	if err != nil {
		rollback()
		ctx.abandonInstancesSince(mark)
		return nil, err
	}
	record(inst)
	if err := ctx.startClassifierBehaviors(inst, mark); err != nil {
		rollback()
		return nil, err
	}
	commit()
	if err := drain(); err != nil {
		return nil, err
	}
	return inst, nil
}

// occurrencesOf returns the objects a namespace-level usage of several occurrences denotes,
// materializing its lower bound once, in declaration order, as a nested collection's is.
func (ctx *Context) occurrencesOf(sym *symbols.Symbol) ([]*Instance, error) {
	if objs, bound, err := ctx.namespaceBoundObjects(sym); err != nil {
		return nil, err
	} else if bound {
		return objs, nil
	}
	if objs, subsetted, err := ctx.namespacedSubsetObjects(sym); err != nil {
		return nil, err
	} else if subsetted {
		return objs, nil
	}
	count, err := ctx.lowerBoundCount(ctx.featureMultiplicity(sym, ctx.findOwnerType(sym)), 0, SymbolText(sym))
	if err != nil {
		return nil, err
	}
	made, lazy := count, ctx.holdsLazily(sym, count)
	if lazy {
		made = 0
	}
	// The whole collection is recorded before any of its objects starts, so a behavior
	// reading the usage back reads the objects it denotes; a failure leaves none behind.
	release := ctx.elementScope()
	if err := ctx.chargeElements(made); err != nil {
		release()
		return nil, err
	}
	mark := len(ctx.created)
	commit, rollback, drain := ctx.connectorJournal(sym)
	members, err := ctx.materializeMembers(sym, int(made), nil, "")
	if err != nil {
		rollback()
		ctx.abandonInstancesSince(mark)
		release()
		return nil, err
	}
	ids := make([]int64, len(members))
	for i, inst := range members {
		ids[i] = inst.ID
	}
	if lazy {
		seq, err := ctx.withRequired(nil, sym, nil, "", count-made)
		if err != nil {
			rollback()
			ctx.abandonInstancesSince(mark)
			release()
			return nil, err
		}
		ctx.recordOccurrenceTail(sym, seq.required)
	}
	ctx.occurrences[sym] = ids
	if err := ctx.startClassifierBehaviorsOf(members, mark); err != nil {
		rollback()
		release()
		return nil, err
	}
	commit()
	if err := drain(); err != nil {
		return nil, err
	}
	return members, nil
}

// recordOccurrenceTail records r as the members sym denotes past its recorded occurrences.
func (ctx *Context) recordOccurrenceTail(sym *symbols.Symbol, r *requiredMembers) {
	prior, had := ctx.occurrenceTails[sym]
	ctx.occurrenceTails[sym] = r
	ctx.noteProbeUndo(func() {
		if had {
			ctx.occurrenceTails[sym] = prior
		} else {
			delete(ctx.occurrenceTails, sym)
		}
	})
}

// occurrenceTail is the members sym denotes past the occurrences recorded for it, when its
// lower bound is held lazily.
func (ctx *Context) occurrenceTail(sym *symbols.Symbol) *requiredMembers {
	r, ok := ctx.occurrenceTails[sym]
	if !ok {
		return nil
	}
	if live, ok := ctx.requiredOf(r.first); !ok || live != r {
		return nil
	}
	return r
}

// everyOccurrence is occurrencesOf with every member a lazily held lower bound denotes made,
// the work of reaching every one, charged to the element budget.
func (ctx *Context) everyOccurrence(sym *symbols.Symbol) ([]*Instance, error) {
	members, err := ctx.occurrencesOf(sym)
	if err != nil {
		return nil, err
	}
	r := ctx.occurrenceTail(sym)
	if r == nil {
		return members, nil
	}
	seq := &Sequence{elements: make([]Value, len(members)), required: r}
	if err := ctx.makeRequired(seq); err != nil {
		return nil, err
	}
	out := slices.Clone(members)
	for i := int64(0); i < r.count; i++ {
		out = append(out, ctx.instances[r.first+i])
	}
	return out, nil
}

// denotedObjects is the objects a namespace usage carrying no value denotes for the run: one
// occurrence, its lower bound of several, none when it admits none; a port denotes no object.
func (ctx *Context) denotedObjects(sym *symbols.Symbol) ([]*Instance, error) {
	if objs, several, err := ctx.severalSubsetObjects(sym); err != nil || several {
		return objs, err
	}
	switch {
	case ctx.namesOneObject(sym):
		inst, err := ctx.occurrenceOf(sym)
		if err != nil {
			return nil, fmt.Errorf("usage %s: %w", SymbolText(sym), err)
		}
		return []*Instance{inst}, nil
	case ctx.namesObjects(sym):
		// The run denotes the lower bound of a count it can materialize; a bound the
		// model does not evaluate leaves nothing to denote beyond what binds the usage.
		if mult := ctx.featureMultiplicity(sym, ctx.findOwnerType(sym)); !mult.Upper.Known && !ctx.namespaceValued(sym) {
			if !ctx.optionalValueless(sym) {
				return nil, ctx.undenotedUsage(sym)
			}
			return nil, nil
		}
		members, err := ctx.everyOccurrence(sym)
		if err != nil {
			return nil, fmt.Errorf("usage %s: %w", SymbolText(sym), err)
		}
		return members, nil
	case ctx.optionalValueless(sym):
		// Of itself an optional usage denotes nothing, but a binding connector
		// may have bound it to another usage's value.
		if objs, bound, err := ctx.namespaceBoundObjects(sym); err != nil {
			return nil, err
		} else if bound {
			return objs, nil
		}
		return nil, nil
	}
	return nil, ctx.undenotedUsage(sym)
}

// severalSubsetObjects is the objects a namespace usage of no stated or inherited multiplicity
// denotes where two or more usages subset it: all of theirs (KerML 1.0 §7.3.4.4).
func (ctx *Context) severalSubsetObjects(sym *symbols.Symbol) ([]*Instance, bool, error) {
	if _, _, defaulted := ctx.featureRange(sym, ctx.findOwnerType(sym)); !defaulted {
		return nil, false, nil
	}
	// What a binding gives the usage is what it denotes, and no subsetter is filled to read it.
	if ctx.namespaceValued(sym) {
		return nil, false, nil
	}
	objs, subsetted, err := ctx.namespacedSubsetObjects(sym)
	if err != nil || !subsetted || len(objs) < 2 {
		return nil, false, err
	}
	return objs, true, nil
}

// denotedValue is what a usage carrying no value reads as: its object, the collection of its
// objects, or undetermined of its count where the model leaves its lower bound unmet.
func (ctx *Context) denotedValue(sym *symbols.Symbol) (Value, error) {
	// A reader of another document's scope tree holds its own symbol for the
	// usage; its occurrences are recorded under the declaring tree's.
	sym = ctx.declaredSymbol(sym)
	if objs, several, err := ctx.severalSubsetObjects(sym); err != nil {
		return Value{}, err
	} else if several {
		elements := make([]Value, 0, len(objs))
		for _, inst := range objs {
			val, err := ctx.objectValue(inst)
			if err != nil {
				return Value{}, err
			}
			elements = append(elements, val)
		}
		return ctx.declaredCollection(sym, sequenceOf(elements))
	}
	if !ctx.namesObjects(sym) {
		inst, err := ctx.occurrenceOf(sym)
		if err != nil {
			return Value{}, fmt.Errorf("usage %s: %w", SymbolText(sym), err)
		}
		return ctx.objectValue(inst)
	}
	mult := ctx.featureMultiplicity(sym, ctx.findOwnerType(sym))
	if val, decided, err := ctx.openDenotedValue(sym, mult); err != nil {
		return Value{}, fmt.Errorf("usage %s: %w", SymbolText(sym), err)
	} else if decided {
		return val, nil
	}
	members, err := ctx.occurrencesOf(sym)
	if err != nil {
		return Value{}, fmt.Errorf("usage %s: %w", SymbolText(sym), err)
	}
	tail := ctx.occurrenceTail(sym)
	held := int64(len(members))
	if tail != nil {
		held += tail.count
	}
	if held < fewestOf(mult) {
		spelled := ctx.QualifiedName(sym)
		return undeterminedFeatureValue(openCountReason(spelled, mult), mult, sym), nil
	}
	elements := make([]Value, 0, len(members))
	for _, inst := range members {
		val, err := ctx.objectValue(inst)
		if err != nil {
			return Value{}, err
		}
		elements = append(elements, val)
	}
	if tail != nil {
		return NewSequenceValue(&Sequence{elements: elements, required: tail}), nil
	}
	return ctx.declaredCollection(sym, sequenceOf(elements))
}

// liveOccurrences is the objects recorded as what sym denotes, while every one of them lives.
func (ctx *Context) liveOccurrences(sym *symbols.Symbol) ([]*Instance, bool) {
	ids, ok := ctx.occurrences[sym]
	if !ok {
		return nil, false
	}
	out := make([]*Instance, 0, len(ids))
	for _, id := range ids {
		inst, live := ctx.instances[id]
		if !live {
			return nil, false
		}
		out = append(out, inst)
	}
	return out, true
}

// denotesOccurrence reports whether inst is one of the objects its usage denotes.
func (ctx *Context) denotesOccurrence(inst *Instance) bool {
	if r := ctx.occurrenceTail(inst.Type); r != nil && r.holds(inst.ID) {
		return true
	}
	return slices.Contains(ctx.occurrences[inst.Type], inst.ID)
}

// OccurrenceUsage is the qualified name of the declared usage inst is an
// occurrence of, or "" for an object materialized any other way.
func (ctx *Context) OccurrenceUsage(inst *Instance) string {
	if inst == nil || !ctx.denotesOccurrence(inst) {
		return ""
	}
	return ctx.QualifiedName(inst.Type)
}

// isOccurrenceUsage reports whether sym declares a usage that is an occurrence:
// a part, item, individual or a performance, which is a thing with features rather
// than a value, so a chain through it reads the features of that thing.
func isOccurrenceUsage(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || usage.Value != nil {
		return false
	}
	return objectUsageKind(usage.Kind) || performanceUsageKind(usage.Kind) && sym.OwnerScope != nil && namespaceScope(sym.OwnerScope)
}

// isPerformanceUsage reports whether sym declares an action or state usage.
func isPerformanceUsage(sym *symbols.Symbol) bool {
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && performanceUsageKind(usage.Kind)
}

// performanceUsageKind reports a usage kind whose values are performances: an action or
// state usage (SysML v2 §7.17, §7.18) denotes one performance per occurrence, which a read
// materializes as an object, starting what its type exhibits or performs but not its body.
func performanceUsageKind(kind ast.UsageKind) bool {
	return kind == ast.UsageAction || kind == ast.UsageState
}

// objectUsageKind reports a usage kind whose values are objects: the occurrence usages
// (SysML v2 §7.9), cases, views, viewpoints, concerns and renderings among them (§7.21–7.26).
func objectUsageKind(kind ast.UsageKind) bool {
	switch kind {
	case ast.UsagePart, ast.UsageItem, ast.UsageOccurrence, ast.UsageIndividual,
		ast.UsageCase, ast.UsageUseCase, ast.UsageSatisfy,
		ast.UsageView, ast.UsageViewpoint, ast.UsageConcern, ast.UsageFramedConcern,
		ast.UsageRendering, ast.UsageViewRendering,
		ast.UsageConnection, ast.UsageInterface, ast.UsageAllocation:
		return true
	}
	return false
}

// namesOneObject reports whether a usage denotes one object of its own — which
// a name evaluates to and a feature chain reads members from — rather than a
// value: an occurrence, or a structured value whose own features carry it.
func (ctx *Context) namesOneObject(sym *symbols.Symbol) bool {
	if sym == nil || !ctx.occursOnce(sym) || ctx.optionalValueless(sym) {
		return false
	}
	// A variation classifies its variants abstractly, so it is no object of
	// itself: it holds nothing until it is bound to one.
	if ctx.model.semantics.IsVariationFeature(sym) {
		return false
	}
	return isOccurrenceUsage(sym) || ctx.namesStructuredValue(sym)
}

// namesObjects reports whether a usage denotes several objects of its own: an occurrence
// usage a namespace declares of a collection multiplicity whose lower bound the model fixes.
func (ctx *Context) namesObjects(sym *symbols.Symbol) bool {
	if sym == nil || sym.OwnerScope == nil || !namespaceScope(sym.OwnerScope) || !isOccurrenceUsage(sym) {
		return false
	}
	if ctx.occursOnce(sym) || ctx.model.semantics.IsVariationFeature(sym) {
		return false
	}
	mult := ctx.featureMultiplicity(sym, ctx.findOwnerType(sym))
	return mult.Lower.Known && !mult.Lower.Infinite
}

// registersOccurrence reports whether an object materialized for a usage is the one a
// later read reaches: the object it denotes, or a unit's, read through the unit's reference.
func (ctx *Context) registersOccurrence(sym *symbols.Symbol) bool {
	if ctx.namesOneObject(sym) {
		return true
	}
	return ctx.declaresUnit(sym) && ctx.occursOnce(sym)
}

// namesStructuredValue reports whether a usage carrying no value of its own is
// typed by a structured value — a non-scalar `attribute def` with features — so
// it holds those features rather than one scalar value.
func (ctx *Context) namesStructuredValue(sym *symbols.Symbol) bool {
	if !ctx.structuredAttribute(sym, false) {
		return false
	}
	typ := ctx.extractType(sym)
	return typ != nil && ctx.model.semantics.PrimTypeOf(typ) == semantics.PrimUnknown && ctx.shapeHoldsValue(sym)
}

// statesStructuredValue reports whether an attribute usage may be given a structured value: its
// declared type, its value's or a written element's is one. Plain data (`= 1..3`, `= a + 1`) is not read.
func (ctx *Context) statesStructuredValue(sym *symbols.Symbol) bool {
	return ctx.statedStructure(sym, nil) != semantics.StatedNever
}

// statesUnreadPlainData reports whether the value feat states on inst, which could not be read, is
// plain data as far as a run tells: the operand each `if ? else` or `??` in it takes is not structured.
func (ctx *Context) statesUnreadPlainData(inst *Instance, feat *EffectiveFeature) bool {
	if feat.Symbol == nil {
		return false
	}
	state := ctx.statedStructure(feat.Symbol, nil)
	if state == semantics.StatedNever {
		return false
	}
	_ = ctx.Probe(func() error {
		state = ctx.statedStructure(feat.Symbol, ctx.takenOperands(inst, feat))
		return nil
	})
	return state != semantics.StatedAlways
}

// takenOperands tells the operand a choice written at a span of the value feat states takes on
// inst: the branch its condition selects, the side of `??` its first operand leaves to be read.
func (ctx *Context) takenOperands(inst *Instance, feat *EffectiveFeature) func(source.Span) (int, bool) {
	scope := feat.DefaultScope()
	if scope == nil {
		scope = inst.Type.OwnerScope
	}
	root, err := ctx.tableExpr(ctx.model.exprs, feat.DefaultValueID, scope)
	if err != nil || root.expr().Origin.Doc != feat.Symbol.DocName {
		return nil
	}
	ec := NewEvalContextIn(ctx, scope, ctx.bindingContext(inst, feat))
	if inst.Type.Kind.IsBehaviorDef() {
		ec.occurrence = inst
	}
	ec = ec.reading(ctx.model.exprs)
	choices := map[*lower.ExprEntry]bool{}
	return func(at source.Span) (int, bool) {
		x, ok := choiceAt(root, at)
		if !ok {
			// Any other expression is asked only whether it reads as nothing.
			if x, ok = exprAt(root, at, func(*lower.ExprEntry) bool { return true }); !ok {
				return 0, false
			}
			defer ec.beginStep()()
			if val, err := ec.evalHeldExpr(x); err == nil && isEmptyValue(val) {
				return semantics.TakesNothing, true
			}
			return 0, false
		}
		defer ec.beginStep()()
		// An operand taken that reads as nothing gives the value no object to hold. One holding
		// a further choice is left to that choice, so each part of the value is read once.
		taken := func(operand int) int {
			if holdsChoice(x.entry.Operands[operand], choices) {
				return operand
			}
			if val, err := ec.evalHeldExpr(x.arg(operand)); err == nil && isEmptyValue(val) {
				return semantics.TakesNothing
			}
			return operand
		}
		if x.op() == program.OpConditional {
			cond, err := ec.valueOperandExpr(x.arg(0))
			if err != nil {
				return 0, false
			}
			held, err := boolOperand("condition of 'if'", cond)
			switch {
			case err != nil:
				return 0, false
			case held:
				return taken(1), true
			}
			return taken(2), true
		}
		// A first operand that cannot be read is the one `??` takes: the second is never reached.
		first, err := ec.evalHeldExpr(x.arg(0))
		switch {
		case err != nil:
			return 0, true
		case first.Kind == ValUndetermined:
			return 0, false
		case isEmptyValue(first):
			return taken(1), true
		}
		return 0, true
	}
}

// holdsChoice reports whether entry is or holds an `if ? else` or `??`, each entry asked once.
func holdsChoice(entry *lower.ExprEntry, known map[*lower.ExprEntry]bool) bool {
	if holds, ok := known[entry]; ok {
		return holds
	}
	known[entry] = false
	holds := entry.Expr.Kind == program.ExprOp &&
		(entry.Expr.Op == program.OpConditional || entry.Expr.Op == program.OpNullCoalesce)
	for _, operand := range entry.Operands {
		holds = holdsChoice(operand, known) || holds
	}
	known[entry] = holds
	return holds
}

// choiceAt is the `if ? else` or `??` written at span within x.
func choiceAt(x lowered, at source.Span) (lowered, bool) {
	return exprAt(x, at, func(entry *lower.ExprEntry) bool {
		switch expr := &entry.Expr; {
		case expr.Kind != program.ExprOp:
			return false
		case expr.Op == program.OpConditional && len(entry.Operands) == 3,
			expr.Op == program.OpNullCoalesce && len(entry.Operands) == 2:
			return true
		}
		return false
	})
}

// exprAt is the outermost expression of the kind written at span within x, each operand two
// records share searched once.
func exprAt(x lowered, at source.Span, is func(*lower.ExprEntry) bool) (lowered, bool) {
	searched := map[*lower.ExprEntry]bool{}
	var within func(entry *lower.ExprEntry) *lower.ExprEntry
	within = func(entry *lower.ExprEntry) *lower.ExprEntry {
		if searched[entry] {
			return nil
		}
		searched[entry] = true
		if entry.Expr.Origin.Span == at && is(entry) {
			return entry
		}
		for _, operand := range entry.Operands {
			if found := within(operand); found != nil {
				return found
			}
		}
		return nil
	}
	found := within(x.entry)
	return lowered{entry: found}, found != nil
}

// structuredAttribute reports whether sym is an attribute usage, stating a value or not as
// valued asks, of a non-scalar type that carries a value of its own.
func (ctx *Context) structuredAttribute(sym *symbols.Symbol, valued bool) bool {
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usage.Kind == ast.UsageAttribute && (usage.Value != nil) == valued
}

// statedStructure says how surely an attribute usage stating a value holds a structured one: always under a
// structured declared type, never under a scalar one, else as its value reads, chosen telling its choices.
func (ctx *Context) statedStructure(sym *symbols.Symbol, chosen func(source.Span) (int, bool)) semantics.Stated {
	if !ctx.structuredAttribute(sym, true) {
		return semantics.StatedNever
	}
	sem := ctx.model.semantics
	structured := func(typ *symbols.Symbol) bool {
		return sem.PrimTypeOf(typ) == semantics.PrimUnknown && ctx.shapeHoldsValue(typ)
	}
	if typ := ctx.extractType(sym); typ != nil {
		if sem.PrimTypeOf(typ) != semantics.PrimUnknown {
			return semantics.StatedNever
		}
		if structured(typ) {
			return semantics.StatedAlways
		}
	}
	return sem.StatesValueChosenOf(sym, structured, chosen)
}

// occursOnce reports whether a usage names at most one occurrence; several occurrences, or
// a count the model does not fix, are a collection rather than one object to read features from.
func (ctx *Context) occursOnce(sym *symbols.Symbol) bool {
	mult := ctx.featureMultiplicity(sym, ctx.findOwnerType(sym))
	return mult.Upper.Known && !mult.Upper.Infinite && mult.Upper.Value <= 1
}

// optionalValueless reports whether a usage or subject declares no value and a
// lower bound of zero: it holds only what is contributed to it, so of itself it is empty.
func (ctx *Context) optionalValueless(sym *symbols.Symbol) bool {
	switch sym.Decl.(type) {
	case *ast.Usage, *ast.SubjectMember:
	default:
		return false
	}
	if ctx.extractDefaultValue(sym) != nil {
		return false
	}
	return ctx.admitsNoValue(sym)
}

// admitsNoValue reports whether the feature's effective multiplicity has a lower
// bound of zero, so that holding no value at all is within it.
func (ctx *Context) admitsNoValue(sym *symbols.Symbol) bool {
	lower := ctx.featureMultiplicity(sym, ctx.findOwnerType(sym)).Lower
	return lower.Known && !lower.Infinite && lower.Value == 0
}

// checkDefault reports a value the feature does not admit: a count outside its
// multiplicity (1..1 when none is declared) or an element outside its type.
func (ctx *Context) checkDefault(inst *Instance, fv *FeatureValue, name string, val *Value, how admission) error {
	what := func() string { return fmt.Sprintf("feature value %s.%s", inst.Type.Name, name) }
	return ctx.checkAdmits(fv.Feature, what, val, how)
}

// checkAdmits reports a value the feature does not admit, by count where a
// multiplicity is stated for it, by type or by uniqueness, naming the value as what spells it.
func (ctx *Context) checkAdmits(feat *EffectiveFeature, what func() string, val *Value, how admission) error {
	if msg := feat.Multiplicity.HeldViolation(heldCountOf(val)); msg != "" && !feat.MultiplicityDefaulted {
		return fmt.Errorf("%s: %w: %s", what(), ErrMultiplicityViolation, msg)
	}
	if err := ctx.checkWriteType(feat.DeclScope(), what, feat.Type, val, how); err != nil {
		return err
	}
	if msg := ctx.uniquenessRefusal(feat.Unique, feat.HoldsSet, val); msg != "" {
		return fmt.Errorf("%s: %w: %s", what(), ErrUniquenessViolation, msg)
	}
	return nil
}

// heldBy is the declaration whose values the feature's are: the feature itself,
// or its type for a feature the run time made up.
func (feat *EffectiveFeature) heldBy() *symbols.Symbol {
	if feat.Symbol != nil {
		return feat.Symbol
	}
	return feat.Type
}

// heldShape is val in the shape feat holds it (KerML 1.0 §7.3.4.1, §7.4.12): a multi-valued
// feature holds a charged collection, one value its one element; an at-most-one feature holds it bare.
func (ctx *Context) heldShape(feat *EffectiveFeature, val Value) (Value, error) {
	if val.Kind == ValUndetermined {
		// A value the model leaves open is held as it is: it is of no fixed count to collect.
		return val, nil
	}
	if feat.Scalar() {
		return soleElement(val), nil
	}
	if val.Kind != ValSequence && val.Kind != ValSet || feat.HoldsSet != (val.Kind == ValSet) {
		elements := elementsOf(val)
		if err := ctx.chargeElements(int64(len(elements))); err != nil {
			return Value{}, err
		}
		return ctx.collectionOf(feat, elements), nil
	}
	if err := ctx.chargeShaped(val); err != nil {
		return Value{}, err
	}
	return val, nil
}

// admitted is the value an admitted val is stored as: a collection for a multi-valued
// feature, its elements charged, the objects a declared value holds classified by the feature.
func (ctx *Context) admitted(feat *EffectiveFeature, val Value, how admission) (Value, error) {
	val, err := ctx.heldShape(feat, val)
	if err != nil {
		return Value{}, err
	}
	if how == admitDeclared {
		if err := ctx.classifyHeld(feat.heldBy(), val); err != nil {
			return Value{}, err
		}
		val = ctx.classifiedFrame(feat.Symbol, val)
	}
	return val, nil
}

// GetFeatureValue retrieves the feature value for the named feature, materializing it lazily
// if it's a composite feature that hasn't been accessed yet. A feature value that could
// not be materialized is marked as such — it unwraps to ErrFeatureValueMaterialization —
// so a caller can tell it from any other failure to evaluate, whatever the
// expression it surfaced through.
func (inst *Instance) GetFeatureValue(ctx *Context, name string) (*FeatureValue, error) {
	return inst.getFeatureValue(ctx, name, nil)
}

// Probe previews one read and undoes what it materializes, writes or starts.
// fn must copy any value it keeps before the probe ends.
func (ctx *Context) Probe(fn func() error) error {
	if ctx == nil || fn == nil {
		return fmt.Errorf("%w: probing a read needs a context and reader", ErrNoSuchFeature)
	}
	end := ctx.beginProbe()
	defer end()
	return fn()
}

// ProbeEvidence previews a read on an independent budget, undoing what it
// materializes or writes; nested runtime calls share it until the probe ends.
func (ctx *Context) ProbeEvidence(fn func() error) error {
	if ctx == nil || fn == nil {
		return fmt.Errorf("%w: probing evidence needs a context and reader", ErrNoSuchFeature)
	}
	outer := ctx.run
	ctx.run = ctx.newEvidenceRunState()
	end := ctx.beginProbe()
	defer func() {
		end()
		ctx.run = outer
	}()
	return fn()
}

// ProbeFeatureValue previews a feature read and undoes what it materializes,
// writes or starts. use must copy any value it keeps before the probe ends.
func (ctx *Context) ProbeFeatureValue(inst *Instance, name string, use func(Value) error) error {
	if ctx == nil || inst == nil || use == nil {
		return fmt.Errorf("%w: probing a feature needs a context, object and reader", ErrNoSuchFeature)
	}
	return ctx.Probe(func() error {
		fv, err := inst.GetFeatureValue(ctx, name)
		if err != nil {
			return err
		}
		if fv == nil {
			return nil
		}
		return use(fv.HeldValue())
	})
}

// openPopulation is where a read that stops short of making up a collection's lower bound
// leaves what it certainly holds: its subsetters' values, and the fewest an open one holds.
type openPopulation struct {
	Stopped     bool
	Contributed []Value
	AtLeast     int64
	Fixed       int // the leading Contributed whose positions the model fixes
}

// openFeatureValue is GetFeatureValue for a model-level read: a collection whose count
// the model leaves open is not made up to its lower bound, and open reports that.
func (inst *Instance) openFeatureValue(ctx *Context, name string) (*FeatureValue, *openPopulation, error) {
	open := &openPopulation{}
	fv, err := inst.getFeatureValue(ctx, name, open)
	return fv, open, err
}

func (inst *Instance) getFeatureValue(ctx *Context, name string, open *openPopulation) (*FeatureValue, error) {
	if err := ctx.checkNotDestroyed(inst); err != nil {
		return nil, err
	}
	if _, ok := inst.FeatureValues[name]; !ok {
		if fv, derived, err := ctx.kernelCollectionRead(inst, name, open); derived {
			return fv, err
		}
		// Naming no feature value of the object is no materialization of one.
		return nil, fmt.Errorf("%w: feature %q not found in instance %d (type %s)", ErrNoSuchFeature, name, inst.ID, inst.Type.Name)
	}
	if fv, err := inst.shotFeatureValue(ctx, name); fv != nil || err != nil {
		return fv, err
	}
	inst.settleSubsetting(ctx)
	key := featureValueRef{instance: inst.ID, feature: name}
	if refused := ctx.settledRefusals[key]; refused != nil {
		return nil, refused
	}
	inst.readBoundData(ctx, name)
	ctx.materializing[key]++
	fv, err := inst.materializeFeatureValue(ctx, name, open)
	if ctx.materializing[key]--; ctx.materializing[key] == 0 {
		delete(ctx.materializing, key)
	}
	if err == nil {
		err = inst.refuseBoundOutside(ctx, fv, key)
	}
	if err == nil {
		err = ctx.fixedValuesAgree(inst, fv, name)
	}
	if err != nil {
		// A default read back by what replaces it is one cycle, told the same way by every feature in it.
		var back *defaultReadBack
		if errors.As(err, &back) {
			return nil, back
		}
		// A refusal of this feature met again through the features it reads is that refusal, told the same way.
		if own := ownRefusal(err, inst, name); own != nil {
			return nil, own
		}
		return nil, &FeatureValueError{Err: err, Instance: inst, Feature: name}
	}
	return fv, nil
}

// readBoundData reads, before a data feature stating no value is first read, the features bound whole to it:
// it holds what they do, whichever is read first.
func (inst *Instance) readBoundData(ctx *Context, name string) {
	fv := inst.FeatureValues[name]
	if fv.Materialized || fv.Feature == nil || fv.Feature.statesValue() || !ctx.holdsData(fv.Feature) {
		return
	}
	// One below a feature stating a single value holds that value, unless that value is being derived from it.
	if above := ctx.fixedAbove(inst, fv.Feature); above != "" && !ctx.derivingFeatureValues[featureValueRef{instance: inst.ID, feature: above}] {
		return
	}
	key := featureValueRef{instance: inst.ID, feature: name}
	if ctx.readingBound[key] {
		return
	}
	ctx.readingBound[key] = true
	defer delete(ctx.readingBound, key)
	for _, bound := range ctx.boundSiblings(inst, name) {
		other := inst.FeatureValues[bound]
		otherKey := featureValueRef{instance: inst.ID, feature: bound}
		if other == nil || other.Materialized || ctx.materializing[otherKey] > 0 || ctx.readingBound[otherKey] {
			continue
		}
		// What that read reports is reported by the read of the feature it is of.
		_, _ = inst.GetFeatureValue(ctx, bound)
	}
}

// ownRefusal is the refusal of inst's named feature that err wraps, or nil.
func ownRefusal(err error, inst *Instance, name string) *FeatureValueError {
	switch wrapped := err.(type) {
	case *FeatureValueError:
		// A cycle is told by the read that closes it, along the features it runs through.
		if errors.Is(wrapped.Err, ErrCyclicFeatureValue) || errors.Is(wrapped.Err, errBindingCycle) {
			return nil
		}
		if wrapped.Instance == inst && wrapped.Feature == name {
			return wrapped
		}
		return ownRefusal(wrapped.Err, inst, name)
	case interface{ Unwrap() error }:
		return ownRefusal(wrapped.Unwrap(), inst, name)
	}
	return nil
}

// settleSubsetting reads, before the first read of any feature of the object, each of its features that
// subsets another of them and the one it subsets, in a fixed order: what they hold then depends on no read order.
func (inst *Instance) settleSubsetting(ctx *Context) {
	if ctx.settled[inst.ID] || len(ctx.materializing) > 0 {
		return
	}
	ctx.settled[inst.ID] = true
	ctx.noteProbeUndo(func() { ctx.unsettle(inst) })
	for _, name := range ctx.subsettingGroup(inst) {
		// What a read reports is reported again by each later read of the feature.
		if _, err := inst.GetFeatureValue(ctx, name); err != nil {
			ctx.settleRefusal(inst, name, err)
		}
	}
}

// settleRefusal records what the read of inst's named feature reported, and for each other feature of inst
// whose own refusal that was, that refusal: it reports it whichever of them is read.
func (ctx *Context) settleRefusal(inst *Instance, name string, err error) {
	key := featureValueRef{instance: inst.ID, feature: name}
	if ctx.settledRefusals[key] == nil {
		ctx.settledRefusals[key] = err
	}
	for cause := err; cause != nil; {
		switch wrapped := cause.(type) {
		case *FeatureValueError:
			if wrapped.Instance == inst && wrapped.Feature != name {
				ctx.settleRefusal(inst, wrapped.Feature, wrapped)
				return
			}
			cause = wrapped.Err
		case interface{ Unwrap() error }:
			cause = wrapped.Unwrap()
		default:
			return
		}
	}
}

// unsettle forgets that the subsetting features of inst were read together, and what those reads reported.
func (ctx *Context) unsettle(inst *Instance) {
	delete(ctx.settled, inst.ID)
	for key := range ctx.settledRefusals {
		if key.instance == inst.ID {
			delete(ctx.settledRefusals, key)
		}
	}
}

// subsettingGroup is the features of inst subsetted by a declared subsetting of another of them, each before
// those subsetting it, in name order, then the features bound whole to either.
func (ctx *Context) subsettingGroup(inst *Instance) []string {
	var out []string
	seen := map[string]bool{}
	for _, name := range inst.featureNames() {
		fv := inst.FeatureValues[name]
		if fv.Feature == nil || fv.Feature.Symbol == nil || ctx.libraryDeclared(fv.Feature.Symbol) ||
			ctx.model.semantics.IsConnectorObjectUsage(fv.Feature.Symbol) {
			continue
		}
		grouped := false
		for _, above := range ctx.declaredSubsettedNamesOf(inst, fv.Feature.Symbol) {
			// A collection of objects is made up to its count by a read, which a read of another feature does not ask for.
			subsetted, ok := inst.FeatureValues[above]
			if !ok || subsetted.Feature == nil || !subsetted.Feature.Scalar() && ctx.CompositeTypeOf(subsetted.Feature) != nil {
				continue
			}
			grouped = true
			if !seen[above] {
				seen[above] = true
				out = append(out, above)
			}
		}
		if grouped && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	for _, name := range slices.Clone(out) {
		for _, bound := range ctx.boundSiblings(inst, name) {
			if _, ok := inst.FeatureValues[bound]; ok && !seen[bound] {
				seen[bound] = true
				out = append(out, bound)
			}
		}
	}
	return out
}

// SetFeatureValue writes a value to the named feature value of the object, which is how a
// behavior the object performs updates the object's own state. The value must
// conform to the multiplicity governing the feature; a feature the object does
// not have is reported rather than added. A feature declared `constant` or
// `derived`, or redefining or subsetting one that is, is refused as
// errReadOnlyFeature and keeps what it held: a constant feature does not change
// over the lifetime of its featuring occurrence, and a derived one has the
// values the model determines (KerML 1.0 §8.3.3.3.4, Feature::isConstant and
// Feature::isDerived).
func (inst *Instance) SetFeatureValue(ctx *Context, name string, value Value) error {
	fv, err := inst.writableFeatureValue(ctx, name)
	if err != nil {
		return err
	}
	if fv.Feature.Symbol != nil {
		what := func() string { return fmt.Sprintf("write %s of object #%d (%s)", name, inst.ID, SymbolText(inst.Type)) }
		if err := ctx.readOnlyRefusal(what, name, fv.Feature.Symbol); err != nil {
			return err
		}
	}
	return inst.storeFeatureValue(ctx, fv, name, value)
}

// BindFeatureValue writes a value to the named feature value of the object as
// the model determines it rather than as a behavior changes it: the object's
// initial values, the seeding of a performance occurrence with what its run
// already holds, a parameter bound at a call, a binding's other end, a message's
// payload. It answers to the declaration as SetFeatureValue does, but a constant
// or derived feature is not refused, since that is how such a feature gets its
// values.
func (inst *Instance) BindFeatureValue(ctx *Context, name string, value Value) error {
	fv, err := inst.writableFeatureValue(ctx, name)
	if err != nil {
		return err
	}
	return inst.storeFeatureValue(ctx, fv, name, value)
}

// writableFeatureValue is the feature value a write of name lands in.
func (inst *Instance) writableFeatureValue(ctx *Context, name string) (*FeatureValue, error) {
	if err := ctx.checkNotDestroyed(inst); err != nil {
		return nil, err
	}
	fv, ok := inst.FeatureValues[name]
	if !ok {
		return nil, fmt.Errorf("%w: feature %q not found in instance %d (type %s)", ErrNoSuchFeature, name, inst.ID, inst.Type.Name)
	}
	return fv, nil
}

// storeFeatureValue stores value in fv once it conforms to the feature's declaration.
func (inst *Instance) storeFeatureValue(ctx *Context, fv *FeatureValue, name string, value Value) error {
	// Checked before the write, so a value the feature does not admit leaves it
	// holding what it held.
	if err := ctx.checkDefault(inst, fv, name, &value, admitWritten); err != nil {
		return err
	}
	value, err := ctx.admitted(fv.Feature, value, admitWritten)
	if err != nil {
		return err
	}
	endWrite := ctx.beginFeatureWrite(fv)
	defer endWrite()
	return ctx.storedBeforeStarting(func() error {
		if err := ctx.holdWritten(inst, fv, value); err != nil {
			return fmt.Errorf("feature %s.%s: %w", inst.Type.Name, name, err)
		}
		ctx.noteProbeWrite(fv)
		// A write changes what the features read together hold, so they are read together again.
		clear(ctx.settled)
		clear(ctx.settledRefusals)
		before := ctx.beforeWrite(fv)
		held := fv.HeldValue()
		if fv.Feature.Scalar() {
			fv.Value = value
			fv.Values = Value{}
		} else {
			fv.Values = value
			fv.Value = Value{}
		}
		fv.Materialized, fv.Written = true, true
		fv.BindingDerived, fv.Assumed, fv.intrinsic = false, false, false
		// A `default` of a feature this one subsets yields to the value written here.
		if fv.Feature.Symbol != nil {
			ctx.unfoldDefaults(inst, ctx.declaredSubsettedNamesOf(inst, fv.Feature.Symbol), map[string]bool{})
		}
		ctx.forgetBoundOutside()
		ctx.unshareTraces()
		ctx.afterWrite(fv, before)
		ctx.adoptOccurrenceWrite(inst, fv)
		ctx.adoptBodyCellValue(fv)
		ctx.releaseStandIns(held)
		if ctx.probes == 0 && ctx.trackingWrites > 0 {
			ctx.writtenFeatures = append(ctx.writtenFeatures, featureMarkKey{inst: inst, fv: fv})
		}
		return nil
	})
}

// releaseStandIns drops the objects a value-typed feature materialized to stand for its
// unspecified values once a write gives it some: a data value has no identity of its own.
func (ctx *Context) releaseStandIns(held Value) {
	switch held.Kind {
	case ValInstance:
		ctx.releaseStandIn(held)
	case ValSequence, ValSet, ValArray:
		for _, elem := range listedElements(held) {
			ctx.releaseStandIn(elem)
		}
	}
}

// releaseStandIn drops elem when it is a stand-in a write just replaced that nothing names any more.
func (ctx *Context) releaseStandIn(elem Value) {
	if elem.Kind != ValInstance || !ctx.HoldsNoValue(elem) {
		return
	}
	standIn := ctx.instances[elem.Instance]
	if len(standIn.behaviors) != 0 {
		return
	}
	named := map[int64]bool{standIn.ID: true}
	if ctx.featureValuesName(named) || ctx.runDataNames(named) {
		return
	}
	ctx.dropStandIn(standIn)
}

// featureValuesName reports whether any materialized feature value still names one of the objects.
func (ctx *Context) featureValuesName(named map[int64]bool) bool {
	for _, inst := range ctx.instances {
		for _, fv := range inst.FeatureValues {
			if fv.Materialized && namesAbandoned(fv, named) {
				return true
			}
		}
	}
	return false
}

// dropStandIn unregisters a stand-in, lifetime included; a journal rolled back puts it back.
func (ctx *Context) dropStandIn(standIn *Instance) {
	id := standIn.ID
	at := slices.Index(ctx.created, id)
	if at < 0 {
		return
	}
	l, lived := ctx.lives[id]
	ctx.forgetAbandoned(ctx.dropInstances(at, at+1, func(*Instance) bool { return true }))
	ctx.noteProbeUndo(func() {
		ctx.instances[id] = standIn
		ctx.indexInstanceFeatureSlots(standIn)
		ctx.created = slices.Insert(ctx.created, min(at, len(ctx.created)), id)
		if lived {
			ctx.lives[id] = l
		}
	})
}

// adoptOccurrenceWrite has every run over inst whose data mirrors fv hold what the
// write landed on it, before anything the write replaced is released.
func (ctx *Context) adoptOccurrenceWrite(inst *Instance, fv *FeatureValue) {
	if ctx.mirroringBodyCell != 0 || ctx.probes > 0 {
		return
	}
	mirrored := false
	for _, exec := range ctx.stateExecutors {
		if exec.occurrence == inst && exec.mirrorOccurrenceWrite(fv) {
			mirrored = true
		}
	}
	for _, exec := range ctx.actionExecutors {
		if exec.occurrence == inst {
			exec.mirrorOccurrenceWrite(fv)
		}
	}
	ctx.adoptPerformanceWrite(inst, fv)
	ctx.adoptOwnedRunWrite(inst, fv)
	if mirrored {
		ctx.noteStateDataWrite()
	}
}

// runDataNames reports whether the data of a live run still names one of the objects.
func (ctx *Context) runDataNames(named map[int64]bool) bool {
	for _, exec := range ctx.stateExecutors {
		if valuesName(exec.stateData, named) {
			return true
		}
	}
	for _, exec := range ctx.actionExecutors {
		for _, perf := range exec.reachableFrames() {
			if valuesName(perf.data, named) {
				return true
			}
		}
	}
	return false
}

// valuesName reports whether any of vars names one of the objects.
func valuesName(vars map[string]Value, objects map[int64]bool) bool {
	for _, val := range vars {
		if namesAbandonedValue(val, objects) {
			return true
		}
	}
	return false
}

// materializeFeatureValue is GetFeatureValue's materialization: the feature value's value, evaluated and
// checked against the multiplicity governing its feature the first time it is read.
func (inst *Instance) materializeFeatureValue(ctx *Context, name string, open *openPopulation) (*FeatureValue, error) {
	fv := inst.FeatureValues[name]
	err := ctx.storedBeforeStarting(func() error {
		ctx.delistDrawnDefaults(inst, fv)
		before := ctx.beforeWrite(fv)
		err := inst.materializeBoundOrIntrinsic(ctx, fv, name, open)
		ctx.afterWrite(fv, before)
		return err
	})
	if err != nil {
		return nil, err
	}
	ctx.noteRead(inst, fv)
	return fv, nil
}

// materializeBoundOrIntrinsic gives fv the value a binding determines, else the one
// its feature states, once.
func (inst *Instance) materializeBoundOrIntrinsic(ctx *Context, fv *FeatureValue, name string, open *openPopulation) error {
	if val, found, err := ctx.resolveBindingValue(inst, name); err != nil {
		return err
	} else if found {
		if val, err = inst.fixedForOpen(ctx, fv, name, val); err != nil {
			return err
		}
		return ctx.assignBindingValue(inst, fv, name, val)
	} else if !fv.Materialized {
		_, err := inst.materializeIntrinsicValue(ctx, name, open)
		return err
	}
	return nil
}

// bindingContext is the object a feature's value is read against: the owner of inst for a
// case's or requirement's subject (KerML 1.0 §7.4.11, `subject subj default Case::result`).
func (ctx *Context) bindingContext(inst *Instance, feat *EffectiveFeature) *Instance {
	if feat == nil || !isSubjectUsage(feat.Symbol) {
		return inst
	}
	if owner, _ := inst.Owner(); owner != nil {
		return owner
	}
	return inst
}

// materializeFeatureValueIntrinsic evaluates a feature without following
// binding connectors; binding resolution calls it to inspect an endpoint.
func (inst *Instance) materializeFeatureValueIntrinsic(ctx *Context, name string) (*FeatureValue, error) {
	return inst.materializeIntrinsicValue(ctx, name, nil)
}

func (inst *Instance) materializeIntrinsicValue(ctx *Context, name string, open *openPopulation) (*FeatureValue, error) {
	fv := inst.FeatureValues[name]
	err := ctx.storedBeforeStarting(func() error {
		before := ctx.beforeWrite(fv)
		err := inst.holdMadeBefore(ctx, fv, name)
		if err == nil && !fv.Materialized {
			_, err = inst.materializeIntrinsic(ctx, fv, name, open)
		}
		if err == nil && fv.Materialized && fv.Feature.Symbol != nil {
			err = inst.readUngivenDeriving(ctx, fv, name)
		}
		ctx.afterWrite(fv, before)
		if err != nil {
			return err
		}
		if err = ctx.rereadSkipping(inst, fv, name); err != nil {
			ctx.invalidate([]*FeatureValue{fv})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return fv, nil
}

// holdMadeBefore gives fv the object of the feature declared before it that the model leaves it no way to
// differ from, classified by fv's type too; nothing where it makes its own.
func (inst *Instance) holdMadeBefore(ctx *Context, fv *FeatureValue, name string) error {
	first := ctx.madeAs(inst, name)
	if first == "" {
		return nil
	}
	made, err := inst.GetFeatureValue(ctx, first)
	if err != nil {
		return err
	}
	if err := ctx.classifyShared(fv.Feature, []Value{made.HeldValue()}); err != nil {
		return err
	}
	return ctx.assignBindingValue(inst, fv, name, made.HeldValue())
}

// givenBelow reports whether a feature below the named one, stating a value or making an object, holds any.
// Each is read, so that the failure of one declared after the first to hold a value is still reported.
func (inst *Instance) givenBelow(ctx *Context, name string) (bool, error) {
	given := false
	for _, feat := range ctx.holdingSubsetters(inst, name, map[string]bool{}) {
		val, err := inst.GetFeatureValue(ctx, feat.Name)
		switch {
		// One whose value reads a feature still being derived back gives no value; any other cycle is its own.
		case err != nil && ctx.readsDerivingBack(err):
		case err != nil:
			return false, ctx.belowErr(inst, "subsetting", feat.Name, name, err)
		case !isEmptyValue(val.HeldValue()):
			given = true
		}
	}
	return given, nil
}

// readsDerivingBack reports the failed read of a feature whose value reads back a feature whose value is
// still being derived: a cycle through the read that asked, not one among the features it read.
func (ctx *Context) readsDerivingBack(err error) bool {
	if cycle := (*derivingCycleError)(nil); errors.As(err, &cycle) {
		return ctx.derivingFeatureValues[featureValueRef{instance: cycle.in.ID, feature: cycle.feature}]
	}
	if first := (*subsetterFirstError)(nil); errors.As(err, &first) {
		return ctx.derivingFeatureValues[featureValueRef{instance: first.subsettedIn.ID, feature: first.subsettedName}]
	}
	return false
}

// readUngivenDeriving reads each collection fv subsets whose value is being derived, where fv was
// held without a feature below it giving it a value: what it holds is then that collection's, a cycle.
func (inst *Instance) readUngivenDeriving(ctx *Context, fv *FeatureValue, name string) error {
	deriving := slices.ContainsFunc(ctx.declaredSubsettedNamesOf(inst, fv.Feature.Symbol), func(sub string) bool {
		return ctx.derivingFeatureValues[featureValueRef{instance: inst.ID, feature: sub}]
	})
	// One whose value governs it holds that value, not the collection's.
	if !deriving || ctx.valueBinds(fv.Feature) || !ctx.populatedBelow(inst, name) {
		return nil
	}
	given, err := inst.givenBelow(ctx, name)
	if err == nil && !given {
		err = inst.readDerivingSubsetted(ctx, fv, name)
	}
	if err != nil {
		fv.Value, fv.Values, fv.Materialized, fv.intrinsic = Value{}, Value{}, false, false
	}
	return err
}

// materializeIntrinsic evaluates fv from what the model states of its feature: a
// variation, a default, the members subsetting it, or the objects it holds. A non-nil
// open stops the read short of making up an open collection's lower bound.
func (inst *Instance) materializeIntrinsic(ctx *Context, fv *FeatureValue, name string, open *openPopulation) (*FeatureValue, error) {
	ctx.noteProbeWrite(fv)

	// A feature listing this one as a value, on this object or an owner reaching it by a
	// chain, classifies its objects: each is read first, and may have materialized this one.
	ctx.materializeHolders(inst, name)
	if fv.Materialized {
		return fv, nil
	}

	// A variation holds the variant it was bound to, and nothing until it is
	// bound: it classifies its variants abstractly, so it is no object of itself.
	if ctx.model.semantics.IsVariationFeature(fv.Feature.Symbol) {
		return inst.materializeVariation(ctx, fv, name)
	}

	// A portion holds the whole's value of a feature its own body does not value (portion.go).
	if held, err := inst.materializeFromWhole(ctx, fv, name); err != nil || held {
		return fv, err
	}

	// A subrequirement declaring no subject reads its container's (SysML v2 §7.21.2).
	if held, err := inst.materializeFromContainerSubject(ctx, fv, name); err != nil || held {
		return fv, err
	}

	// A bound value supplies the feature's own features, so a body restating one
	// of them states two values for it.
	if restated := ctx.restatedInValuedBody(fv.Feature); restated != "" {
		return nil, fmt.Errorf("feature value %s.%s: %w: %s", inst.Type.Name, name, errValuedFeatureRestated, restated)
	}
	if restated := ctx.restatedByNestedChain(inst, name, fv.Feature); restated != "" {
		return nil, fmt.Errorf("feature value %s.%s: %w: %s", inst.Type.Name, name, errValuedFeatureRestated, restated)
	}

	// A `default` applies only where nothing else populates the feature: the members subsetting it do
	// (KerML 1.1 §7.4.11), whether the feature holds one value or many.
	if ctx.valueBinds(fv.Feature) && ctx.defaultYields(inst, fv.Feature) {
		// Where only an optional feature below makes an object, the feature holds that one.
		if !ctx.populatedBelow(inst, name) {
			contributed, err := ctx.subsettingContributions(inst, name)
			if err != nil {
				return nil, err
			}
			if len(contributed) > 0 {
				return inst.holdContributed(ctx, fv, name, contributed)
			}
		}
		// Data the features below leave open populates nothing: the default applies.
		held, err := inst.materializeUnvalued(ctx, fv, name, open)
		if unread := !fv.Materialized && ctx.holdsData(fv.Feature); err != nil || !unread && !ctx.leftOpen(fv) {
			return held, err
		}
		fv.Materialized = false
	}
	if ctx.valueBinds(fv.Feature) && fv.Feature.defaultIsFallback() && !fv.Feature.defaultsToOne() {
		contributed, err := ctx.subsettingContributions(inst, name)
		if err != nil {
			return nil, err
		}
		if len(contributed) > 0 {
			return inst.holdContributed(ctx, fv, name, contributed)
		}
	}

	// A default that did not constant-fold is a derived value: evaluate it
	// against this instance, so that it sees the sibling feature values it refers to.
	// The feature holds what the default states, once that conforms to the
	// feature's multiplicity and type.
	if ctx.valueBinds(fv.Feature) && !(fv.Feature.YieldsToBinding && ctx.bindingDeclaredFor(inst, name)) {
		held, err := inst.materializeDerived(ctx, fv, name)
		if err == nil && ctx.leftOpen(fv) {
			err = inst.holdFixedAbove(ctx, fv, name)
		}
		return held, err
	}
	return inst.materializeUnvalued(ctx, fv, name, open)
}

// fixedForOpen is the one value a feature above fv or above a feature bound whole to it fixes, in place of a
// bound value the model leaves open; val where none does.
func (inst *Instance) fixedForOpen(ctx *Context, fv *FeatureValue, name string, val Value) (Value, error) {
	open := elementsOf(val)
	if len(open) == 0 || !ctx.holdsData(fv.Feature) || slices.ContainsFunc(open, func(value Value) bool {
		return value.Kind != ValUndetermined && !ctx.HoldsNoValue(value)
	}) {
		return val, nil
	}
	for _, below := range append([]string{name}, ctx.boundSiblings(inst, name)...) {
		bound := inst.FeatureValues[below]
		if bound == nil || bound.Feature == nil {
			continue
		}
		if fixed, ok, err := inst.fixedFrom(ctx, bound, below, fv); err != nil || ok {
			return fixed, err
		}
	}
	return val, nil
}

// holdFixedAbove gives fv, whose stated value the model leaves open, the one value the feature it subsets
// states, where that one is determined.
func (inst *Instance) holdFixedAbove(ctx *Context, fv *FeatureValue, name string) error {
	fixed, ok, err := inst.fixedFrom(ctx, fv, name, fv)
	if ok {
		fv.Value = fixed
	}
	return err
}

// fixedFrom is the one value the feature the named below subsets states for it, read on behalf of reader; none
// where that feature's own value is being derived or is left open, and a refusal where below's type admits no such value.
func (inst *Instance) fixedFrom(ctx *Context, below *FeatureValue, name string, reader *FeatureValue) (Value, bool, error) {
	above := ctx.fixedAbove(inst, below.Feature)
	if above == "" || ctx.derivingFeatureValues[featureValueRef{instance: inst.ID, feature: above}] {
		return Value{}, false, nil
	}
	fixed, err := inst.GetFeatureValue(ctx, above)
	if err != nil {
		return Value{}, false, fmt.Errorf("subsetted feature %s of %s: %w", above, name, err)
	}
	ctx.listRead(fixed, reader)
	elements := elementsOf(fixed.HeldValue())
	if len(elements) != 1 || ctx.leftOpen(fixed) {
		return Value{}, false, nil
	}
	if admits, err := ctx.poolAdmits(inst, below, nil, elements[0]); err != nil || admits {
		return elements[0], admits, err
	}
	// The one value the feature may hold is not of its type, so it holds none (KerML 1.1 §7.3.4.4).
	return Value{}, false, inst.lacksFixedValue(name)
}

// lacksFixedValue refuses the named feature, held to the one value of the feature it subsets, holding none of it:
// stating no multiplicity, it inherits that one's (SysML v2 §7.6.3).
func (inst *Instance) lacksFixedValue(name string) error {
	one := semantics.Bound{Value: 1, Known: true}
	msg := semantics.Range{Lower: one, Upper: one}.CountViolation(0)
	return fmt.Errorf("feature value %s.%s: %w: %s", inst.Type.Name, name, ErrMultiplicityViolation, msg)
}

// holdsOnlyContributions reports whether a feature no value populates makes no object or value of
// its own: abstract or optional, unless its declaration's body binds a feature of the one object it then holds.
func (ctx *Context) holdsOnlyContributions(feat *EffectiveFeature) bool {
	return feat.HoldsOnlyContributions() && !ctx.bodyBindsAFeature(feat) &&
		(symbols.IsAbstract(feat.Symbol) || ctx.model.semantics.IsConnectorObjectUsage(feat.Symbol) || ctx.CompositeTypeOf(feat) != nil)
}

// materializeUnvalued is materializeIntrinsic for a feature no value of its own populates: it holds
// what the model contributes to it, else the objects or values its declaration gives it.
func (inst *Instance) materializeUnvalued(ctx *Context, fv *FeatureValue, name string, open *openPopulation) (*FeatureValue, error) {
	// A collection an optional feature subsets fills its objects: it is read first.
	if err := ctx.materializeSubsettedCollections(inst, fv); err != nil {
		return nil, err
	}
	if fv.Materialized {
		return fv, nil
	}

	// A feature reference-subsetting another of this object holds that one's values.
	if held, err := inst.materializeReferenced(ctx, fv, name); err != nil || held {
		return fv, err
	}

	// A `default` the holding declaration inherits and a body governs over supplies
	// the features of the one object that body leaves unvalued (see default_body.go).
	if held, err := inst.materializeFromHolderDefault(ctx, fv, name); err != nil || held {
		return fv, err
	}

	// An abstract feature has no values of its own (KerML 1.0 §7.3.3.1) and an
	// optional one demands none: each, a connector included, holds only contributions —
	// unless the declaration's body binds a feature of the one object it then holds.
	if ctx.holdsOnlyContributions(fv.Feature) {
		return inst.materializeContributed(ctx, fv, name)
	}

	// A connector holds the features it connects at its ends rather than objects
	// of its own, so it is materialized from what the `connect` clause names.
	if ctx.model.semantics.IsConnectorObjectUsage(fv.Feature.Symbol) {
		if err := ctx.materializeConnectorFeatureValue(inst, fv, name); err != nil {
			return nil, err
		}
		return fv, nil
	}

	// The last feature of a chain a namespace-owned binding ends at holds its class's value.
	if held, err := inst.holdNamespaceClassValue(ctx, fv, name); err != nil || held {
		return fv, err
	}

	// Lazy instantiation: a composite feature holds objects of its own.
	if composite := ctx.CompositeTypeOf(fv.Feature); composite != nil {
		return inst.materializeComposite(ctx, fv, name, open, composite)
	}

	// A feature holding values rather than objects holds values of what it subsets, as an object feature does.
	if held, err := inst.materializeFromSubsetted(ctx, fv, name, nil); err != nil || held {
		return fv, err
	}
	return inst.materializeReferentialCollection(ctx, fv, name, open)
}

// materializeContributed materializes a feature holding only contributions: what
// subsets it, a link stated of it or its namespace class gives it its values.
func (inst *Instance) materializeContributed(ctx *Context, fv *FeatureValue, name string) (*FeatureValue, error) {
	// One a feature below populates holds that feature's values, which the collection's value then reads.
	if inst.subsetsDerivingCollection(ctx, fv) && !ctx.populatedBelow(inst, name) {
		if err := inst.readDerivingSubsetted(ctx, fv, name); err != nil {
			return nil, err
		}
	}
	if held, err := inst.holdSubsetterObjects(ctx, fv, name); err != nil || held {
		return fv, err
	}
	// A binding stating a link makes an optional subsetter hold a value its other end holds.
	if composite := ctx.CompositeTypeOf(fv.Feature); composite != nil {
		if held, err := inst.materializeFromSubsetted(ctx, fv, name, composite); err != nil || held {
			return fv, err
		}
	}
	// One no feature subsets, the last of a chain a namespace-owned binding ends at, holds its class's value.
	if len(ctx.subsettingFeaturesOf(inst, name)) == 0 {
		if held, err := inst.holdNamespaceClassValue(ctx, fv, name); err != nil || held {
			return fv, err
		}
	}
	return inst.holdContributions(ctx, fv, name)
}

// derivingCollection reports a collection of inst whose value is being derived.
func (inst *Instance) derivingCollection(ctx *Context, name string) bool {
	above := inst.FeatureValues[name]
	return above != nil && !above.Feature.Scalar() && ctx.derivingFeatureValues[featureValueRef{instance: inst.ID, feature: name}]
}

// subsetsDerivingCollection reports whether fv subsets a collection whose value is being derived.
func (inst *Instance) subsetsDerivingCollection(ctx *Context, fv *FeatureValue) bool {
	return slices.ContainsFunc(ctx.declaredSubsettedNamesOf(inst, fv.Feature.Symbol), func(sub string) bool {
		return inst.derivingCollection(ctx, sub)
	})
}

// readDerivingSubsetted reads each collection fv subsets whose value is being derived:
// one whose value is reading fv is a cycle.
func (inst *Instance) readDerivingSubsetted(ctx *Context, fv *FeatureValue, name string) error {
	for _, sub := range ctx.declaredSubsettedNamesOf(inst, fv.Feature.Symbol) {
		if inst.derivingCollection(ctx, sub) {
			if _, err := inst.GetFeatureValue(ctx, sub); err != nil {
				return ctx.belowErr(inst, "subsetted", sub, name, err)
			}
		}
	}
	return nil
}

func hasNonEndSubsetter(subsetters []EffectiveFeature) bool {
	for _, feat := range subsetters {
		if feat.Symbol == nil {
			return true
		}
		if usage, ok := feat.Symbol.Decl.(*ast.Usage); !ok || !usage.IsEnd {
			return true
		}
	}
	return false
}

// materializeReferentialCollection holds, in a referential collection, what the features
// subsetting it hold (KerML 1.1 §7.3.4.5): a requirement's `actors` is its actor parameters.
func (inst *Instance) materializeReferentialCollection(ctx *Context, fv *FeatureValue, name string, open *openPopulation) (*FeatureValue, error) {
	// A collection only connector ends subset (`participant`) is answered by the ends, not gathered here.
	if !hasNonEndSubsetter(ctx.subsettingFeaturesOf(inst, name)) && !ctx.reachedByASubsetter(inst, name) {
		return fv, nil
	}
	if fv.Feature.Scalar() {
		return inst.holdReferentialSubsetters(ctx, fv, name)
	}
	// A subsetter without a value yet (`otherParticipants` of a port no interface connects)
	// leaves the collection unread rather than failing it.
	if open == nil {
		held, err := inst.holdContributions(ctx, fv, name)
		if errors.Is(err, ErrNoValue) {
			return fv, nil
		}
		return held, err
	}
	// A model-level read holds what the subsetters certainly hold and stops where one is open.
	release := ctx.elementScope()
	contributed, atLeast, err := ctx.openSubsettingContributions(inst, name)
	release()
	if errors.Is(err, ErrNoValue) {
		return fv, nil
	}
	if err != nil {
		return nil, err
	}
	if max(atLeast, fewestOf(fv.Feature.Multiplicity)) > int64(len(contributed)) {
		open.Stopped, open.Contributed, open.AtLeast = true, contributed, atLeast
		return fv, nil
	}
	return inst.holdContributed(ctx, fv, name, contributed)
}

// holdReferentialSubsetters makes a referential feature of one representative value, which makes none of its
// own, hold what the features subsetting it hold; one of them without a value yet leaves it unread.
func (inst *Instance) holdReferentialSubsetters(ctx *Context, fv *FeatureValue, name string) (*FeatureValue, error) {
	held, err := inst.holdSubsetterObjects(ctx, fv, name)
	if err == nil && !held {
		err = inst.holdSubsettersBeside(ctx, fv, name)
	}
	if errors.Is(err, ErrNoValue) {
		return fv, nil
	}
	return fv, err
}

// materializeVariation binds a variation to the variant its default selects.
func (inst *Instance) materializeVariation(ctx *Context, fv *FeatureValue, name string) (*FeatureValue, error) {
	if fv.Feature.DefaultValue == nil {
		return nil, fmt.Errorf("%w: %s.%s", ErrVariationUnselected, inst.Type.Name, name)
	}
	val, err := ctx.evalFeatureValueDefault(inst, fv, name)
	if err != nil {
		return nil, err
	}
	bound, err := ctx.bindVariation(fv.Feature, val, inst.ID)
	if err != nil {
		return nil, fmt.Errorf("feature value %s.%s: %w", inst.Type.Name, name, err)
	}
	fv.Value = bound
	fv.Materialized, fv.intrinsic = true, false
	return fv, nil
}

// materializeDerived evaluates a default against this instance and holds what
// it states once that conforms to the feature's multiplicity and type.
func (inst *Instance) materializeDerived(ctx *Context, fv *FeatureValue, name string) (*FeatureValue, error) {
	if ctx.takeShared(inst, fv) {
		return fv, nil
	}
	held, err := inst.holdDerived(ctx, fv, name, func() (Value, error) { return ctx.evalFeatureValueDefault(inst, fv, name) })
	// A subsetter this value reads draws from it: read first, its draw derives this value, each once.
	// One whose own read is reading this value ahead of it draws next: the cycle is left to that read.
	var read []featureValueRef
	for first := (*subsetterFirstError)(nil); errors.As(err, &first) && first.subsetted == fv; {
		key := featureValueRef{instance: first.holder.ID, feature: first.subsetter}
		if ctx.readingHoldersOf[key] || slices.Contains(read, key) {
			break
		}
		read = append(read, key)
		if _, err := first.holder.GetFeatureValue(ctx, first.subsetter); err != nil {
			return nil, err
		}
		if fv.Materialized {
			return fv, nil
		}
		held, err = inst.holdDerived(ctx, fv, name, func() (Value, error) { return ctx.evalFeatureValueDefault(inst, fv, name) })
	}
	if err == nil && fv.body == nil {
		place := bindingPlace(fv.Feature.Symbol, name)
		place.Via = inst.heldBy()
		ctx.deriveMarks(inst, fv, place, ctx.defaultScope(inst, fv), fv.Feature.DefaultValue)
	}
	return held, err
}

// nothingJournaled is the commit and the rollback of a value no journal follows.
func nothingJournaled() {
	// Nothing was journaled, so there is nothing to keep or to undo.
}

// holdDerived holds what derive states for the feature, recording what it reads, once
// that conforms to the feature's multiplicity and type.
func (inst *Instance) holdDerived(ctx *Context, fv *FeatureValue, name string, derive func() (Value, error)) (*FeatureValue, error) {
	// The object a constructor value makes starts as the feature takes it, not as it is made.
	construction := &heldConstruction{holder: inst, feature: name, outer: ctx.heldConstruction}
	if fv.body == nil {
		construction.expr, _ = fv.Feature.DefaultValue.(*ast.ConstructorExpr)
	}
	ctx.heldConstruction = construction
	defer func() { ctx.heldConstruction = construction.outer }()
	// A constructor value is held whole or not at all: refused, it leaves no object behind.
	commit, rollback := nothingJournaled, nothingJournaled
	if construction.expr != nil {
		commit, rollback = ctx.beginJournal()
	}
	val, clean, reads, err := ctx.deriveFeatureValue(inst, fv, derive)
	if err == nil {
		err = ctx.checkDefault(inst, fv, name, &val, admitDeclared)
	}
	if err == nil {
		val, err = ctx.holdDeclared(inst, fv, val)
	}
	if err != nil {
		rollback()
		return nil, err
	}
	ctx.noteProbeWrite(fv)
	if fv.Feature.Scalar() {
		fv.Value = val
	} else {
		fv.Values = val
	}
	fv.Materialized, fv.intrinsic = true, clean
	ctx.shareDerived(inst, fv, val, clean, reads)
	if made := construction.object; made != nil {
		ctx.noteProbeUndo(func() { made.constructedFor, made.constructedFeature = nil, "" })
		made.constructedFor, made.constructedFeature = inst, name
		if err := ctx.startClassifierBehaviors(made, len(ctx.created)); err != nil {
			rollback()
			return nil, fmt.Errorf("new %s: %w", made.Type.Name, err)
		}
	}
	commit()
	return fv, nil
}

// materializeComposite instantiates the objects a composite feature holds: one
// for a scalar, otherwise the members making up the collection's lower bound.
func (inst *Instance) materializeComposite(ctx *Context, fv *FeatureValue, name string, open *openPopulation, composite *symbols.Symbol) (*FeatureValue, error) {
	mult := fv.Feature.Multiplicity
	// A model-level read holds what the model declares: it makes up no member for a
	// lower bound the declared contributions leave unmet, and reports that instead.
	_, exact := mult.Exactly()
	if open != nil && !exact && !(fv.Feature.Scalar() && ctx.bodyBindsAFeature(fv.Feature)) {
		release := ctx.elementScope()
		contributed, atLeast, err := ctx.openSubsettingContributions(inst, name)
		release()
		if err != nil {
			return nil, err
		}
		held := int64(len(contributed))
		if !mult.Lower.Known || !mult.Upper.Known || max(atLeast, fewestOf(mult)) > held || semantics.IsBehaviorParameter(fv.Feature.Symbol) {
			open.Stopped, open.Contributed, open.AtLeast = true, contributed, atLeast
			return fv, nil
		}
	}

	if !mult.Upper.Known || !mult.Lower.Known {
		return nil, fmt.Errorf("cannot materialize feature %q with unknown multiplicity", name)
	}

	// A required feature subsetting another holds that one's values (KerML 1.0 §7.3.4.4).
	if held, err := inst.materializeFromSubsetted(ctx, fv, name, composite); err != nil || held {
		return fv, err
	}

	if held, err := inst.holdLedValue(ctx, fv, name); err != nil || held {
		return fv, err
	}
	if held, err := inst.holdSubsetterObjects(ctx, fv, name); err != nil || held {
		return fv, err
	}

	if !mult.Upper.Infinite && mult.Upper.Value == 1 {
		// The object it made before a value it read changed is the one it holds again, with what that object holds.
		if own := ctx.instances[fv.made]; own != nil && own.owner == inst && own.ownerFeature == name && ctx.checkNotDestroyed(own) == nil {
			fv.Value = Value{Kind: ValInstance, Instance: own.ID}
			fv.Materialized, fv.intrinsic = true, true
			return fv, inst.holdSubsettersBeside(ctx, fv, name)
		}
		// Scalar: instantiate one, held by this feature before its behaviors
		// start, so one addressing it back reads the object held here.
		mark := len(ctx.created)
		childInst, err := ctx.materialize(composite, 0, inst, name)
		if err != nil {
			ctx.abandonInstancesSince(mark)
			return nil, err
		}
		fv.Value = Value{Kind: ValInstance, Instance: childInst.ID}
		fv.Materialized, fv.intrinsic, fv.made = true, true, childInst.ID
		if err := ctx.startClassifierBehaviors(childInst, mark); err != nil {
			return nil, err
		}
		if err := inst.holdSubsettersBeside(ctx, fv, name); err != nil {
			return nil, err
		}
	} else if err := inst.materializeCompositeCollection(ctx, fv, name, composite); err != nil {
		return nil, err
	}
	fv.Materialized = true
	return fv, nil
}

// materializeCompositeCollection fills a composite collection: subsetting
// features' objects are members; optional subsetters with room, then anonymous
// objects, make up the lower bound. A failed read leaves nothing behind.
func (inst *Instance) materializeCompositeCollection(ctx *Context, fv *FeatureValue, name string, composite *symbols.Symbol) error {
	mult := fv.Feature.Multiplicity
	release := ctx.elementScope()
	contributed, err := ctx.subsettingContributions(inst, name)
	if err != nil {
		release()
		return err
	}

	count, err := ctx.lowerBoundCount(mult, len(contributed), fmt.Sprintf("feature %q", name))
	if err != nil {
		release()
		return err
	}
	// Past eagerLowerBound, the anonymous members beyond the first are held as required
	// members, made when reached, unless the optional subsetters could hold them all.
	lazy := !fv.Feature.HoldsSet && ctx.holdsLazily(composite, count) && ctx.subsetterRoom(inst, name) < count
	fill := count
	if lazy {
		fill = min(count, ctx.subsetterRoom(inst, name)+1)
	}

	// The whole collection is held before any of its objects starts, so a
	// behavior reading the feature back reads the objects held in it.
	if err := ctx.chargeElements(fill); err != nil {
		release()
		return err
	}
	mark := len(ctx.created)
	children, unfill, err := ctx.fillOptionalSubsetters(inst, name, int(fill))
	fail := func(err error) error {
		fv.Values, fv.Materialized, fv.intrinsic = Value{}, false, false
		ctx.abandonInstancesSince(mark)
		unfill()
		release()
		return err
	}
	if err != nil {
		return fail(err)
	}
	made, err := ctx.materializeMembers(composite, int(fill)-len(children), inst, name)
	if err != nil {
		return fail(err)
	}
	children = append(children, made...)
	elements := make([]Value, 0, len(contributed)+len(children))
	elements = append(elements, contributed...)
	for _, child := range children {
		elements = append(elements, Value{Kind: ValInstance, Instance: child.ID})
	}
	if lazy {
		seq, err := ctx.withRequired(elements, composite, inst, name, count-fill)
		if err != nil {
			return fail(err)
		}
		fv.Values = NewSequenceValue(seq)
	} else {
		fv.Values = ctx.collectionOf(fv.Feature, elements)
	}
	fv.Materialized = true
	fv.Assumed = semantics.IsBehaviorParameter(fv.Feature.Symbol) || count > 0 && mult.AdmitsMore(int64(len(contributed))+count)
	fv.intrinsic = ctx.subsettersDeclared(inst, name)
	if err := ctx.startClassifierBehaviorsOf(children, mark); err != nil {
		return fail(err)
	}
	return nil
}

// holdsLazily reports whether count objects of typ making up a lower bound are held as
// required members: more than eagerLowerBound of a type whose objects start no behavior,
// so making one when it is first reached is indistinguishable from making it now.
func (ctx *Context) holdsLazily(typ *symbols.Symbol, count int64) bool {
	if count <= eagerLowerBound {
		return false
	}
	return ctx.declarative || !ctx.runsBehaviors(typ, make(map[*symbols.Symbol]bool))
}

// lowerBoundCount is how many anonymous objects fill a collection to its lower bound
// beyond the held objects already counted. An unknown bound fixes no count, and an
// infinite one no finite number of values (KerML 1.0 §7.4.12), so neither is filled.
func (ctx *Context) lowerBoundCount(mult semantics.Range, held int, what string) (int64, error) {
	if !mult.Upper.Known || !mult.Lower.Known {
		return 0, fmt.Errorf("cannot materialize %s with unknown multiplicity", what)
	}
	if mult.Lower.Infinite {
		return 0, fmt.Errorf("%w for %s: a lower bound of * requires no finite number of values (KerML 1.0 §7.4.12 Multiplicities)", errInfiniteLowerBound, what)
	}
	return max(mult.Lower.Value-int64(held), 0), nil
}

// materializeMembers makes count objects of sym in order, the members a collection
// is filled with; the caller abandons what a failed one leaves behind.
func (ctx *Context) materializeMembers(sym *symbols.Symbol, count int, owner *Instance, feature string) ([]*Instance, error) {
	members := make([]*Instance, 0, count)
	for i := 0; i < count; i++ {
		inst, err := ctx.materializeMember(sym, 0, owner, feature)
		if err != nil {
			return nil, err
		}
		members = append(members, inst)
	}
	return members, nil
}

// materializeMember makes one object of sym under identity id (0 for the next), held by owner in
// feature, its behaviors left for the caller to start once it is recorded; a namespace-level
// connector usage's object is made with its ends attached.
func (ctx *Context) materializeMember(sym *symbols.Symbol, id int64, owner *Instance, feature string) (*Instance, error) {
	if owner == nil && ctx.model.semantics.IsConnectorObjectUsage(sym) {
		var inst *Instance
		err := ctx.materializeConnectorStarting(nil, sym, sym, id, false, func(conn *Instance) { inst = conn })
		return inst, err
	}
	return ctx.materialize(sym, id, owner, feature)
}

// HoldsOnlyContributions reports whether a feature of known multiplicity
// materializes no object of its own: it is abstract, or a scalar whose lower
// bound demands none and whose own body describes none.
func (f *EffectiveFeature) HoldsOnlyContributions() bool {
	mult := f.Multiplicity
	if !mult.Lower.Known || !mult.Upper.Known {
		return false
	}
	return symbols.IsAbstract(f.Symbol) || (!mult.Lower.Infinite && mult.Lower.Value == 0 && f.Scalar())
}

// holdContributions fills an abstract or optional feature with the values the
// features subsetting it contribute, checked against the multiplicity governing it.
func (inst *Instance) holdContributions(ctx *Context, fv *FeatureValue, name string) (*FeatureValue, error) {
	contributed, err := ctx.subsettingContributions(inst, name)
	if err != nil {
		return nil, err
	}
	return inst.holdContributed(ctx, fv, name, contributed)
}

// defaultReadBack is the cycle of a feature whose default is read by the value that takes its place.
type defaultReadBack struct{ error }

func (e *defaultReadBack) Unwrap() error { return e.error }

// holdSubsetterObjects makes a single-valued fv hold what its leading subsetter holds rather than an
// object of its own, as a collection holds its subsetters' as members (KerML 1.1 §7.3.4.4); false where that holds none.
func (inst *Instance) holdSubsetterObjects(ctx *Context, fv *FeatureValue, name string) (bool, error) {
	if !fv.Feature.Scalar() || !ctx.holdsOneValue(inst, name) {
		return false, nil
	}
	var contributed []Value
	var led *FeatureValue
	open := map[string]bool{}
	leader := ctx.leadingSubsetter(inst, name)
	for leader != nil {
		key := featureValueRef{instance: inst.ID, feature: name}
		// Features subsetting each other in a ring hold one object, made where the ring closes; so does a
		// subsetter whose stated value, being read, reads this feature.
		// A default read while the value that would take its place is being read is no value of the feature.
		if ctx.leadingSubsetters[key] && fv.Feature.DefaultValue != nil && ctx.holdsData(fv.Feature) {
			return false, &defaultReadBack{error: fmt.Errorf("%w: %s.%s subsets itself", ErrCyclicFeatureValue, inst.Type.Name, name)}
		}
		if ctx.leadingSubsetters[key] || leader.DefaultValue != nil && ctx.materializing[featureValueRef{instance: inst.ID, feature: leader.Name}] > 0 {
			return false, nil
		}
		ctx.leadingSubsetters[key] = true
		var err error
		led, err = inst.GetFeatureValue(ctx, leader.Name)
		delete(ctx.leadingSubsetters, key)
		// What is written apart below a leader is apart below this feature too, which holds at most one.
		if errors.Is(err, errWrittenApart) {
			return false, ctx.apartBelow(inst, name, err)
		}
		if ctx.readsBack(inst, name, err) {
			return false, nil
		}
		if err != nil {
			return false, ctx.belowErr(inst, "subsetting", leader.Name, name, err)
		}
		if contributed, err = ctx.HeldElements(led.HeldValue()); err != nil {
			return false, err
		}
		// One stating no value, or data the model leaves open, leads nothing: the next subsetter does.
		if len(contributed) != 0 && !ctx.statesNone(inst, leader) {
			break
		}
		// A data feature bound to one left unset holds nothing to read as none.
		open[leader.Name] = ctx.boundToData(inst, leader) || len(ctx.boundSiblings(inst, leader.Name)) > 0
		next := ctx.leadingSubsetterBut(inst, name, maps.Clone(open))
		if next == nil || next.Name == leader.Name {
			break
		}
		leader, led = next, nil
	}
	if leader == nil && ctx.reachedBelow(inst, name, map[string]bool{}) {
		var err error
		if contributed, err = ctx.subsettingContributions(inst, name); err != nil {
			return false, err
		}
	}
	if len(contributed) == 0 {
		return false, nil
	}
	if err := ctx.classifyShared(fv.Feature, contributed); err != nil {
		return false, err
	}
	if _, err := inst.holdContributed(ctx, fv, name, contributed); err != nil {
		return false, err
	}
	// The two hold one value, so a write to either is one the other reads again.
	if led != nil {
		ctx.listHeld(led, fv)
		ctx.listHeld(fv, led)
	}
	return true, nil
}

// refuseBoundOutside reports a feature stating a value (bound, default or initial) other than the one a feature
// it subsets holds, on every read of it: a subsetter holds no value outside what it subsets (KerML 1.1 §7.3.4.4).
func (inst *Instance) refuseBoundOutside(ctx *Context, fv *FeatureValue, key featureValueRef) error {
	if fv.Feature == nil || fv.Feature.Symbol == nil {
		return nil
	}
	if !fv.Materialized {
		// A reference holding no object still holds at most one of the parts the features below it name.
		return ctx.namesPartsApart(inst, key.feature, map[string]bool{})
	}
	if err, checked := ctx.boundOutside[key]; checked {
		// A verdict being reached answers nothing yet: the read asking waits for it.
		if ctx.checkingOutside[key] {
			ctx.awaitOutside(key)
		}
		return err
	}
	// Marked before the subsetted features are read, as each may read this one back.
	ctx.boundOutside[key] = nil
	ctx.checkingOutside[key] = true
	outer := ctx.awaitedOutside
	ctx.awaitedOutside = nil
	err := ctx.namesPartsApart(inst, key.feature, map[string]bool{})
	if err == nil {
		err = inst.typedOutsideSubsetted(ctx, fv, fv, map[string]bool{key.feature: true})
	}
	switch seen := map[string]bool{key.feature: true}; {
	case err != nil:
	case fv.Feature.DefaultValue != nil || fv.Written:
		err = inst.boundOutsideSubsetted(ctx, fv, fv, seen)
	default:
		err = inst.subsettedBoundOutside(ctx, fv, seen)
	}
	if err == nil && fv.Feature.statesValue() && ctx.subsetsElsewhere(inst, key.feature) {
		err = inst.boundOutsideElsewhere(ctx, fv, key)
	}
	if err == nil {
		err = inst.subsetterBoundOutside(ctx, fv, key)
	}
	if err == nil {
		err = inst.valueDisagrees(ctx, fv, key)
	}
	delete(ctx.checkingOutside, key)
	// A verdict that waited for another still being reached is reached again on the next read.
	delete(ctx.awaitedOutside, key)
	awaited := ctx.awaitedOutside
	ctx.awaitedOutside = outer
	for key := range awaited {
		ctx.awaitOutside(key)
	}
	waiting := len(awaited) > 0
	if errors.Is(err, errStillMaterializing) || err == nil && waiting {
		delete(ctx.boundOutside, key)
		return nil
	}
	ctx.boundOutside[key] = err
	return err
}

// valueDisagrees reports a feature whose value read a feature subsetting it before that one drew from it and,
// read with what that one drew, is another: no value of the subsetter agrees with it.
func (inst *Instance) valueDisagrees(ctx *Context, fv *FeatureValue, key featureValueRef) error {
	// A `default` is stated once and lists no read: those it has are the subsetters it yields to.
	if !fv.Feature.statesValue() || !ctx.derivable(fv) || len(fv.reads) == 0 {
		return nil
	}
	for _, below := range ctx.subsettingFeaturesOf(inst, key.feature) {
		subsetter := inst.FeatureValues[below.Name]
		if subsetter == nil || !slices.Contains(fv.reads, subsetter) {
			continue
		}
		// One still drawing holds the object it made meanwhile: this verdict waits for what it draws.
		if subKey := (featureValueRef{instance: inst.ID, feature: below.Name}); !subsetter.Materialized || ctx.materializing[subKey] > 0 {
			ctx.awaitOutside(subKey)
			return nil
		}
		again, err := ctx.evalFeatureValueDefault(inst, fv, key.feature)
		if err != nil {
			return nil
		}
		stated, held := elementsOf(again), elementsOf(fv.HeldValue())
		differs := len(stated) != len(held)
		for i := 0; i < len(stated) && !differs; i++ {
			same := func(in Value) bool {
				// Two values the model leaves undetermined are no two values to disagree.
				return ctx.equalValues(stated[i], in) || stated[i].Kind == ValUndetermined && in.Kind == ValUndetermined
			}
			differs = !same(held[i]) && !slices.ContainsFunc(held, same)
		}
		if differs {
			return fmt.Errorf("%w: %s.%s: the value of %s reads %s, and no value %s draws from it agrees with it",
				ErrCyclicFeatureValue, inst.Type.Name, key.feature, key.feature, below.Name, below.Name)
		}
		return nil
	}
	return nil
}

// boundOutsideElsewhere is refuseBoundOutside of fv for the features of other objects it subsets that state a value.
func (inst *Instance) boundOutsideElsewhere(ctx *Context, fv *FeatureValue, key featureValueRef) error {
	slots, err := ctx.reachedSubsetted(inst, key.feature)
	if err != nil {
		return err
	}
	for _, slot := range slots {
		subsetted := slot.holder.FeatureValues[slot.name]
		if subsetted == nil || subsetted.Feature == nil {
			continue
		}
		other := ctx.statingValueOf(slot.holder, subsetted, slot.name)
		if other == "" {
			continue
		}
		slotKey := featureValueRef{instance: slot.holder.ID, feature: slot.name}
		if ctx.materializing[slotKey] > 0 {
			return errStillMaterializing
		}
		_, err := slot.holder.GetFeatureValue(ctx, slot.name)
		if err == nil || subsetted.Materialized && ctx.boundOutside[slotKey] != nil {
			if outside := ctx.valueOutside(inst, fv, subsetted, other, true); outside != nil {
				return outside
			}
		}
		if err != nil && !errors.Is(err, ErrCyclicFeatureValue) && !errors.Is(err, ErrNoValue) && !fv.readAsWritten(err) {
			return ctx.belowErr(inst, "subsetted", slot.name, key.feature, err)
		}
	}
	return nil
}

// typedOutsideSubsetted reports a data value fv states that the type of a feature of inst above subsets, or one
// that one subsets in turn, admits none like: a value of the subsetter is one of each (KerML 1.1 §7.3.4.4).
func (inst *Instance) typedOutsideSubsetted(ctx *Context, fv, above *FeatureValue, seen map[string]bool) error {
	if !fv.Feature.statesValue() && !fv.Written {
		return nil
	}
	for _, name := range ctx.declaredSubsettedNamesOf(inst, above.Feature.Symbol) {
		subsetted := inst.FeatureValues[name]
		if seen[name] || subsetted == nil || subsetted.Feature == nil || subsetted.Feature.Symbol == nil {
			continue
		}
		seen[name] = true
		for _, value := range elementsOf(fv.HeldValue()) {
			if _, object := value.Object(); object || subsetted.Feature.Type == nil {
				continue
			}
			if refusal, refused := ctx.elementRefusal(subsetted.Feature.DeclScope(), subsetted.Feature.Type, &value, admitDeclared); refused {
				return fmt.Errorf("feature value %s.%s: %w: %s", inst.Type.Name, fv.Feature.Name, ErrTypeMismatch, refusal)
			}
		}
		if err := inst.typedOutsideSubsetted(ctx, fv, subsetted, seen); err != nil {
			return err
		}
	}
	return nil
}

// subsetterBoundOutside is refuseBoundOutside of a feature for the features below it that state a value:
// one stating a value it does not hold is reported on its reads as on theirs.
func (inst *Instance) subsetterBoundOutside(ctx *Context, fv *FeatureValue, key featureValueRef) error {
	other := ctx.statingValueOf(inst, fv, key.feature)
	if other == "" {
		return nil
	}
	if ctx.collectingSubsets[key] {
		return errStillMaterializing
	}
	held, listed := fv.HeldValue(), false
	var within []Value
	outside := func(value Value) bool {
		if !listed {
			within, listed = elementsOf(held), true
		}
		return !slices.ContainsFunc(within, func(in Value) bool { return ctx.equalValues(value, in) })
	}
	var denotedOutside bool
	seen := map[featureValueRef]bool{key: true}
	var stated func(holder *Instance, feat *EffectiveFeature) error
	stated = func(holder *Instance, feat *EffectiveFeature) error {
		subKey := featureValueRef{instance: holder.ID, feature: feat.Name}
		if seen[subKey] {
			return nil
		}
		seen[subKey] = true
		if !feat.statesValue() && !ctx.written(holder, feat.Name) && !ctx.boundToData(holder, feat) {
			// A feature stating none is passed through to those below it that do, without being read.
			for _, below := range ctx.subsettingFeaturesOf(holder, feat.Name) {
				if err := stated(holder, &below); err != nil {
					return err
				}
			}
			return nil
		}
		// One being materialized has no value to compare yet: this verdict waits for it.
		if ctx.materializing[subKey] > 0 {
			ctx.awaitOutside(subKey)
			return nil
		}
		sub, err := holder.GetFeatureValue(ctx, feat.Name)
		if err == nil {
			return ctx.valueOutside(holder, sub, fv, other, false)
		}
		// What is written apart below the subsetter is apart below this feature too.
		if errors.Is(err, errWrittenApart) {
			return ctx.apartBelow(inst, key.feature, err)
		}
		// A value the subsetter cannot hold is no value of this feature; a cycle or none is left to its own read.
		if errors.Is(err, ErrCyclicFeatureValue) || errors.Is(err, ErrNoValue) {
			return nil
		}
		// One whose value is what reads this feature has none to compare yet: this verdict waits for it.
		if errors.Is(err, errBindingCycle) && len(ctx.derivingFeatureValues) > 0 {
			ctx.awaitOutside(subKey)
			return nil
		}
		return err
	}
	_, err := ctx.eachSubsetterOf(inst, key.feature, false, stated,
		func(values []Value) { denotedOutside = denotedOutside || slices.ContainsFunc(values, outside) })
	if err == nil && denotedOutside {
		err = fmt.Errorf("feature value %s.%s: %w: a usage subsetting %s states a value that is no value of %s",
			inst.Type.Name, key.feature, ErrSubsettingViolation, key.feature, key.feature)
	}
	return err
}

// awaitOutside notes that the verdict being reached read key's while it was still being reached.
func (ctx *Context) awaitOutside(key featureValueRef) {
	if ctx.awaitedOutside == nil {
		ctx.awaitedOutside = map[featureValueRef]bool{}
	}
	ctx.awaitedOutside[key] = true
}

// forgetBoundOutside drops the verdicts reached, as a value they compared has changed; one being reached stays marked.
func (ctx *Context) forgetBoundOutside() {
	for key := range ctx.boundOutside {
		if !ctx.checkingOutside[key] {
			delete(ctx.boundOutside, key)
		}
	}
}

// errStillMaterializing defers refuseBoundOutside to a later read: a feature it compares with has no value yet.
var errStillMaterializing = errors.New("still materializing")

// boundOutsideSubsetted is refuseBoundOutside of fv for the features of inst that above subsets, and
// those they subset in turn: each stating a value, or held to one that another subsetter states.
func (inst *Instance) boundOutsideSubsetted(ctx *Context, fv, above *FeatureValue, seen map[string]bool) error {
	for _, name := range ctx.declaredSubsettedNamesOf(inst, above.Feature.Symbol) {
		subsetted := inst.FeatureValues[name]
		if seen[name] || subsetted == nil || subsetted.Feature == nil || subsetted.Feature.Symbol == nil {
			continue
		}
		seen[name] = true
		// The feature stating the subsetted one's value is compared with it where another states one too.
		if other := ctx.statingValueOf(inst, subsetted, name); other != "" && (other != fv.Feature.Name || ctx.statedBeside(inst, name, other)) {
			if ctx.materializing[featureValueRef{instance: inst.ID, feature: name}]+ctx.materializing[featureValueRef{instance: inst.ID, feature: other}] > 0 {
				return errStillMaterializing
			}
			// A subsetted feature refused for a value outside it still holds the value this one is compared with.
			_, err := inst.GetFeatureValue(ctx, name)
			if err == nil || subsetted.Materialized && ctx.boundOutside[featureValueRef{instance: inst.ID, feature: name}] != nil {
				if outside := ctx.valueOutside(inst, fv, subsetted, other, true); outside != nil {
					return outside
				}
			}
			// A subsetted feature the model leaves open refuses no value of this one.
			if err != nil && !errors.Is(err, ErrNoValue) && !fv.readAsWritten(err) {
				return ctx.belowErr(inst, "subsetted", name, fv.Feature.Name, err)
			}
		}
		// A single-valued one no feature leads is refused for holding this collection's values: more than it may.
		if subsetted.Feature.Scalar() && !fv.Feature.Scalar() && ctx.statingValueOf(inst, subsetted, name) == fv.Feature.Name {
			if ctx.materializing[featureValueRef{instance: inst.ID, feature: name}] > 0 {
				return errStillMaterializing
			}
			if _, err := inst.GetFeatureValue(ctx, name); err != nil && errors.Is(err, ErrMultiplicityViolation) &&
				!errors.Is(err, errWrittenApart) && ownRefusal(err, inst, name) != nil {
				return ctx.belowErr(inst, "subsetted", name, fv.Feature.Name, err)
			}
		}
		if err := inst.boundOutsideSubsetted(ctx, fv, subsetted, seen); err != nil {
			return err
		}
	}
	return nil
}

// subsettedBoundOutside is refuseBoundOutside of a feature stating no value: the refusal of a feature it
// subsets that states one, as its value is one of that feature's.
func (inst *Instance) subsettedBoundOutside(ctx *Context, fv *FeatureValue, seen map[string]bool) error {
	for _, name := range ctx.declaredSubsettedNamesOf(inst, fv.Feature.Symbol) {
		subsetted := inst.FeatureValues[name]
		if seen[name] || subsetted == nil || subsetted.Feature == nil || subsetted.Feature.Symbol == nil {
			continue
		}
		seen[name] = true
		if ctx.statingValueOf(inst, subsetted, name) == "" {
			if err := inst.subsettedBoundOutside(ctx, subsetted, seen); err != nil {
				return err
			}
			continue
		}
		subsettedKey := featureValueRef{instance: inst.ID, feature: name}
		if ctx.materializing[subsettedKey] > 0 || !subsetted.Materialized && len(ctx.materializing) > 0 {
			return errStillMaterializing
		}
		// What the subsetted feature's own value is refused for is reported as a value outside it is.
		if _, err := inst.GetFeatureValue(ctx, name); err != nil &&
			(ctx.boundOutside[subsettedKey] != nil || !errors.Is(err, ErrNoValue) && !errors.Is(err, errWrittenApart) && ownRefusal(err, inst, name) != nil) {
			return ctx.belowErr(inst, "subsetted", name, fv.Feature.Name, err)
		}
	}
	return nil
}

// statedBeside reports a subsetter of the named feature of inst, other than the one named, stating a value or assigned one.
func (ctx *Context) statedBeside(inst *Instance, name, other string) bool {
	return slices.ContainsFunc(ctx.holdingSubsetters(inst, name, map[string]bool{}), func(feat EffectiveFeature) bool {
		return feat.Name != other && (feat.statesValue() || ctx.written(inst, feat.Name) || ctx.boundToData(inst, &feat))
	})
}

// statingValueOf names the feature stating the value the subsetted feature holds: itself assigned one or with `=`, `:=` or a `default`
// stating one, else the subsetter stating one that leads a single-valued one; empty where subsetters' values add up.
func (ctx *Context) statingValueOf(inst *Instance, subsetted *FeatureValue, name string) string {
	if subsetted.Feature.statesValue() && !ctx.defaultYields(inst, subsetted.Feature) || subsetted.Written {
		return name
	}
	if !subsetted.Feature.Scalar() || !ctx.holdsOneValue(inst, name) {
		return ""
	}
	if leader := ctx.leadingSubsetter(inst, name); leader != nil && (leader.DefaultValue != nil || ctx.written(inst, leader.Name) || ctx.boundToData(inst, leader)) {
		return leader.Name
	}
	return ""
}

// written reports a feature of inst holding a value assigned to it.
func (ctx *Context) written(inst *Instance, name string) bool {
	fv := inst.FeatureValues[name]
	return fv != nil && fv.Written
}

// valueOutside reports a value of fv that held, whose value other states, does not hold: values that must
// differ violate held's multiplicity, and two objects made apart that may be one are not merged.
func (ctx *Context) valueOutside(inst *Instance, fv, held *FeatureValue, other string, own bool) error {
	// The refusal is fv's own, whichever feature's read finds it.
	if err := ctx.outsideRefusal(inst, fv, held, other, own); err != nil && fv.Feature != nil && !errors.Is(err, errWrittenApart) {
		return &FeatureValueError{Err: err, Instance: inst, Feature: fv.Feature.Name}
	} else {
		return err
	}
}

// outsideRefusal is the refusal valueOutside reports.
func (ctx *Context) outsideRefusal(inst *Instance, fv, held *FeatureValue, other string, own bool) error {
	within := elementsOf(held.HeldValue())
	// A value the model leaves open differs from none.
	if slices.ContainsFunc(append(elementsOf(fv.HeldValue()), within...), func(value Value) bool {
		return value.Kind == ValUndetermined || ctx.HoldsNoValue(value)
	}) {
		return nil
	}
	for _, value := range elementsOf(fv.HeldValue()) {
		if slices.ContainsFunc(within, func(in Value) bool { return ctx.equalValues(value, in) }) {
			continue
		}
		if err := ctx.outsideValueRefusal(inst, fv, held, other, own, value, within); err != nil {
			return err
		}
	}
	return nil
}

// outsideValueRefusal is outsideRefusal for one value fv holds that is none of within, which held holds.
func (ctx *Context) outsideValueRefusal(inst *Instance, fv, held *FeatureValue, other string, own bool, value Value, within []Value) error {
	name, subsetted := fv.Feature.Name, held.Feature.Name
	// A value written apart from what a feature it subsets holds, or from one written to an optional feature
	// beside it, is read as written; the subsetted feature, holding at most one, reports the two.
	if fv.Written && (other == subsetted || ctx.subsetsFeature(inst, name, other) ||
		(fewestOf(fv.Feature.Multiplicity) == 0 || held.Feature.DefaultValue != nil) && ctx.written(inst, other)) {
		if own || !held.Feature.Scalar() {
			return nil
		}
		return &writtenApartError{in: inst, typ: inst.Type.Name, feature: subsetted, held: other, heldValue: ctx.heldNames(inst, held),
			below: name, belowValue: ctx.heldNames(inst, fv)}
	}
	// Two declared parts stay apart, each feature holding the one it names; two objects written apart are not merged.
	if ctx.mayBeOneObject(value, within) {
		if !fv.Written && !held.Written && !ctx.written(inst, other) {
			return nil
		}
		// Only a feature of one value has its features hold one object; one of many is told what it lacks.
		if held.Feature.Scalar() {
			return fmt.Errorf("feature value %s.%s: %w: %s and %s must hold one object, as %s holds both",
				inst.Type.Name, name, errOneValueNotBuilt, name, other, subsetted)
		}
	}
	// A data value the subsetted feature's type admits none like is refused for its type, whatever that one states.
	if _, object := value.Object(); !object && held.Feature.Type != nil {
		if refusal, refused := ctx.elementRefusal(held.Feature.DeclScope(), held.Feature.Type, &value, admitDeclared); refused {
			return fmt.Errorf("feature value %s.%s: %w: %s", inst.Type.Name, name, ErrTypeMismatch, refusal)
		}
	}
	// A value the subsetted feature states itself is one its subsetter's must be (KerML 1.1 §7.3.4.4); one it
	// takes from a subsetter is another value of a feature holding one.
	if other == subsetted && !held.Feature.defaultIsFallback() {
		return fmt.Errorf("feature value %s.%s: %w: %s states %s, which is no value of %s",
			inst.Type.Name, name, ErrSubsettingViolation, name, ctx.heldNames(inst, fv), subsetted)
	}
	return fmt.Errorf("feature value %s.%s: %w: %s states a value other than the one %s gives %s, which holds at most one",
		inst.Type.Name, name, ErrMultiplicityViolation, name, other, subsetted)
}

// errWrittenApart marks the multiplicity violation of a feature of one value written apart from one below it.
var errWrittenApart = errors.New("")

// writtenApartError is that violation, naming the feature read and the two features holding the values that differ.
type writtenApartError struct {
	typ, feature, held, heldValue, below, belowValue string
	in                                               *Instance
}

func (e *writtenApartError) Error() string {
	return fmt.Sprintf("feature value %s.%s: %v: %s holds %s, %s holds %s",
		e.typ, e.feature, ErrMultiplicityViolation, e.held, e.heldValue, e.below, e.belowValue)
}

// belowErr words a failed read of a feature related to the named one of inst; values written apart at or below
// the named feature are reported as that feature's own.
func (ctx *Context) belowErr(inst *Instance, relation, related, name string, err error) error {
	if many := (*namedManyError)(nil); errors.As(err, &many) && many.in == inst && many.feature == name {
		return err
	}
	apart := (*writtenApartError)(nil)
	if !errors.As(err, &apart) || apart.in != inst {
		return fmt.Errorf("%s feature %s of %s: %w", relation, related, name, err)
	}
	if apart.feature == name {
		return err
	}
	within := func(feature string) bool { return feature == name || ctx.subsetsFeature(inst, feature, name) }
	if above := ctx.apartBelow(inst, name, err); above != nil && within(apart.held) && within(apart.below) {
		if errors.Is(err, ErrFeatureValueMaterialization) {
			return &FeatureValueError{Err: above, Instance: inst, Feature: name}
		}
		return above
	}
	return fmt.Errorf("%s feature %s of %s: %w", relation, related, name, err)
}

func (e *writtenApartError) Unwrap() []error {
	return []error{ErrMultiplicityViolation, errWrittenApart}
}

// heldNames words what fv holds for a report: an object by the part of inst declared for it, where one is.
func (ctx *Context) heldNames(inst *Instance, fv *FeatureValue) string {
	elements := elementsOf(fv.HeldValue())
	if len(elements) == 0 {
		return "nothing"
	}
	words := make([]string, len(elements))
	for i, value := range elements {
		words[i] = FormatValue(value)
		for _, name := range slices.Sorted(maps.Keys(inst.FeatureValues)) {
			part := inst.FeatureValues[name]
			if part.Written || part.Feature == nil || len(ctx.subsettingFeaturesOf(inst, name)) != 0 ||
				slices.ContainsFunc(ctx.subsettedNamesOf(inst, part.Feature.Symbol), func(above string) bool {
					subsetted := inst.FeatureValues[above]
					return subsetted != nil && subsetted.Feature != nil && subsetted.Feature.DeclScope() == part.Feature.DeclScope()
				}) {
				continue
			}
			// A collection of other than one is not listed: its members may be reserved, not made.
			held := part.HeldValue()
			if held.Kind == ValSequence && held.Sequence() != nil && held.Sequence().Size() != 1 {
				continue
			}
			if made := elementsOf(held); len(made) == 1 && value.Kind == ValInstance && ctx.equalValues(made[0], value) {
				words[i] = name
				break
			}
		}
	}
	return strings.Join(words, ", ")
}

// readAsWritten reports a written value read as written though the feature it subsets holds more than it may.
func (fv *FeatureValue) readAsWritten(err error) bool {
	return fv.Written && (errors.Is(err, ErrMultiplicityViolation) || errors.Is(err, ErrSubsettingViolation))
}

// mayBeOneObject reports whether value and each of the others are objects of types that are not disjoint,
// which nothing in the model keeps apart.
func (ctx *Context) mayBeOneObject(value Value, others []Value) bool {
	id, ok := value.Object()
	if !ok || ctx.instances[id] == nil || len(others) == 0 {
		return false
	}
	for _, other := range others {
		otherID, ok := other.Object()
		if !ok || ctx.instances[otherID] == nil || ctx.disjointTypes(ctx.instances[id].Type, ctx.instances[otherID].Type) {
			return false
		}
	}
	return true
}

// holdsOneValue reports a feature of inst sharing the one value of a feature held to one that its subsetters can
// all hold.
func (ctx *Context) holdsOneValue(inst *Instance, name string) bool {
	return ctx.heldToOne(inst, name, true)
}

// heldToOne reports a feature of inst that it, a connection bound to it or a feature it subsets holds to one
// value (SysML v2 §7.6.3), or that subsets itself in a ring. With shared, one kept apart from its subsetters is not.
func (ctx *Context) heldToOne(inst *Instance, name string, shared bool) bool {
	// onPath is the features between name and the one being looked at: a ring comes back to one of them.
	onPath, looked := map[string]bool{}, map[string]bool{}
	var above func(name string, top bool) bool
	above = func(name string, top bool) bool {
		bound := ctx.boundConnectorsOf(inst, name)
		for _, feature := range bound {
			// A ring holds one value throughout, as each feature of it holds the next one's.
			if onPath[feature] && !top {
				return true
			}
		}
		for _, feature := range bound {
			onPath[feature] = true
		}
		defer func() {
			for _, feature := range bound {
				delete(onPath, feature)
			}
		}()
		for _, feature := range bound {
			fv := inst.FeatureValues[feature]
			if looked[feature] || fv == nil || fv.Feature == nil || fv.Feature.Symbol == nil {
				continue
			}
			if fv.Feature.Scalar() && !fv.Feature.MultiplicityDefaulted && !(shared && ctx.keptApart(inst, feature)) {
				return true
			}
			for _, sub := range ctx.declaredSubsettedNamesOf(inst, fv.Feature.Symbol) {
				if above(sub, false) {
					return true
				}
			}
			// Two paths meeting at a feature held to no one value are no ring.
			looked[feature] = true
		}
		return false
	}
	return above(name, true)
}

// holdSubsettersBeside makes a feature under the default 0..* hold, beside the value it made, what the
// features subsetting it hold: it is held to no count, so they add to it (KerML 1.0 §7.3.4.4).
func (inst *Instance) holdSubsettersBeside(ctx *Context, fv *FeatureValue, name string) error {
	if !fv.Feature.MultiplicityDefaulted || ctx.heldToOne(inst, name, false) {
		return nil
	}
	var held []Value
	var seen map[int64]bool
	if fv.Value.Kind == ValInstance {
		held, seen = appendUniqueInstances(nil, []Value{fv.Value}, nil)
	}
	// A subsetter stating or making a value is read itself: an optional one above it may not hold it yet.
	for _, holder := range ctx.holdingSubsetters(inst, name, map[string]bool{}) {
		sub, err := inst.GetFeatureValue(ctx, holder.Name)
		if ctx.readsBack(inst, name, err) {
			continue
		}
		if err != nil {
			return ctx.belowErr(inst, "subsetting", holder.Name, name, err)
		}
		values, err := ctx.HeldElements(sub.HeldValue())
		if err != nil {
			return err
		}
		held, seen = appendUniqueInstances(held, values, seen)
	}
	contributed, err := ctx.subsettingContributions(inst, name)
	if err != nil {
		return err
	}
	switch held, _ = appendUniqueInstances(held, contributed, seen); {
	case len(held) > 1:
		fv.Values = sequenceOf(held)
	case len(held) == 1:
		fv.Value = held[0]
	}
	fv.Materialized = fv.Materialized || len(held) > 0
	return nil
}

// disjointTypes reports types sharing no instance: declared so, or a performance and an object, or
// a data value and an occurrence, which the library declares disjoint (Performances.kerml, Occurrences.kerml).
func (ctx *Context) disjointTypes(a, b *symbols.Symbol) bool {
	sem := ctx.model.semantics
	return sem.Disjoint(a, b) || sem.IsBehaviorType(a) != sem.IsBehaviorType(b) || sem.IsDataType(a) != sem.IsDataType(b)
}

// classifyShared classifies a shared value by feat's type where that type neither classifies it nor is disjoint
// from its own: the value is an instance of both types (KerML 1.0 §7.3.2.5). Disjoint types are left a type mismatch.
func (ctx *Context) classifyShared(feat *EffectiveFeature, held []Value) error {
	for _, value := range held {
		id, ok := value.Object()
		if !ok || feat.Type == nil {
			continue
		}
		obj := ctx.instances[id]
		if obj == nil || obj.Type == nil || ctx.canClassify(obj, feat.Type) || slices.ContainsFunc(obj.types(), func(typ *symbols.Symbol) bool { return ctx.disjointTypes(typ, feat.Type) }) {
			continue
		}
		if err := ctx.classify(obj, feat.Type); err != nil {
			return err
		}
	}
	return nil
}

// reachedBelow reports whether a subsetter declared elsewhere reaches the named feature of inst,
// itself or through the optional subsetters below it.
func (ctx *Context) reachedBelow(inst *Instance, name string, seen map[string]bool) bool {
	if seen[name] {
		return false
	}
	bound := ctx.boundConnectorsOf(inst, name)
	for _, name := range bound {
		seen[name] = true
	}
	if slices.ContainsFunc(bound, func(name string) bool { return ctx.reachedByASubsetter(inst, name) }) {
		return true
	}
	for _, feat := range ctx.boundSubsettingFeaturesOf(inst, name) {
		if !seen[feat.Name] && ctx.reachedBelow(inst, feat.Name, seen) {
			return true
		}
	}
	return false
}

// leadingSubsetter is the subsetter whose value a single-valued feature of inst holds: the first stating
// a value, else the first required one making its own, each reached through optional ones; nil where none is.
func (ctx *Context) leadingSubsetter(inst *Instance, name string) *EffectiveFeature {
	if len(ctx.boundSubsettingFeaturesOf(inst, name)) == 0 {
		return nil
	}
	return ctx.leadingSubsetterBut(inst, name, map[string]bool{})
}

// leadingSubsetterBut is leadingSubsetter over the subsetters not named in none, which it adds to.
func (ctx *Context) leadingSubsetterBut(inst *Instance, name string, none map[string]bool) *EffectiveFeature {
	// A subsetter read to state no value (`= ()`) leads nothing: the next one does.
	for {
		leader := ctx.leaderBut(inst, name, none)
		if leader == nil || !ctx.statesNone(inst, leader) {
			return leader
		}
		none[leader.Name] = true
	}
}

// leaderBut is leadingSubsetter over the subsetters not named in none.
func (ctx *Context) leaderBut(inst *Instance, name string, none map[string]bool) *EffectiveFeature {
	if len(ctx.boundSubsettingFeaturesOf(inst, name)) == 0 {
		return nil
	}
	// One assigned a value holds it whatever the others state or make.
	if written := ctx.writtenBelow(inst, name, maps.Clone(none)); written != nil {
		return written
	}
	if stating := ctx.statingBelow(inst, name, maps.Clone(none)); stating != nil {
		return stating
	}
	if holders := ctx.holdingSubsetters(inst, name, maps.Clone(none)); len(holders) > 0 {
		return &holders[0]
	}
	return nil
}

// writtenBelow is the first feature below the named one of inst assigned a value, in declaration order.
func (ctx *Context) writtenBelow(inst *Instance, name string, seen map[string]bool) *EffectiveFeature {
	if seen[name] {
		return nil
	}
	for _, bound := range ctx.boundConnectorsOf(inst, name) {
		seen[bound] = true
	}
	for _, feat := range ctx.boundSubsettingFeaturesOf(inst, name) {
		if seen[feat.Name] {
			continue
		}
		if ctx.written(inst, feat.Name) {
			written := feat
			return &written
		}
		if written := ctx.writtenBelow(inst, feat.Name, seen); written != nil {
			return written
		}
	}
	return nil
}

// leftOpen reports a data feature read to hold only values the model leaves undetermined or unset.
func (ctx *Context) leftOpen(fv *FeatureValue) bool {
	return ctx.holdsData(fv.Feature) && ctx.holdsOnlyOpen(fv)
}

// holdsOnlyOpen reports a feature read to hold values, each one the model leaves undetermined or unset.
func (ctx *Context) holdsOnlyOpen(fv *FeatureValue) bool {
	held := elementsOf(fv.HeldValue())
	return len(held) > 0 && !slices.ContainsFunc(held, func(value Value) bool {
		return value.Kind != ValUndetermined && !ctx.HoldsNoValue(value)
	})
}

// statesNone reports a feature of inst whose stated value, read, is empty, or is data the model leaves open.
func (ctx *Context) statesNone(inst *Instance, feat *EffectiveFeature) bool {
	fv := inst.FeatureValues[feat.Name]
	if fv == nil || !fv.Materialized || feat.DefaultValue == nil && !fv.Written && !ctx.boundToData(inst, feat) && len(ctx.boundSiblings(inst, feat.Name)) == 0 {
		return false
	}
	// A part stating or bound to data holds that data, open as the data is.
	held := fv.HeldValue()
	return elementCount(&held) == 0 || ctx.holdsOnlyOpen(fv)
}

// settledLeader is leadingSubsetter once each subsetter stating a value ahead of it is read, as one stating none leads nothing.
func (ctx *Context) settledLeader(inst *Instance, name string) *EffectiveFeature {
	for {
		leader := ctx.leadingSubsetter(inst, name)
		if leader == nil || leader.DefaultValue == nil && !ctx.boundToData(inst, leader) {
			return leader
		}
		key := featureValueRef{instance: inst.ID, feature: leader.Name}
		if fv := inst.FeatureValues[leader.Name]; fv == nil || fv.Materialized || ctx.materializing[key] > 0 {
			return leader
		}
		if _, err := inst.GetFeatureValue(ctx, leader.Name); err != nil || !ctx.statesNone(inst, leader) {
			return leader
		}
	}
}

// statingBelow is the first feature below the named one of inst stating a value, in declaration order, each
// reached through those stating none: a required one between holds that value too.
func (ctx *Context) statingBelow(inst *Instance, name string, seen map[string]bool) *EffectiveFeature {
	if seen[name] {
		return nil
	}
	for _, bound := range ctx.boundConnectorsOf(inst, name) {
		seen[bound] = true
	}
	for _, feat := range ctx.boundSubsettingFeaturesOf(inst, name) {
		if seen[feat.Name] {
			continue
		}
		// One bound whole to a part declared alone holds that part, as one stating it does.
		if feat.DefaultValue != nil || ctx.boundToPartAlone(inst, feat.Name) {
			stating := feat
			return &stating
		}
		if stating := ctx.statingBelow(inst, feat.Name, seen); stating != nil {
			return stating
		}
	}
	return nil
}

// holdingSubsetters is the subsetters of the named feature that state a value or must make one, in
// declaration order, those below an optional subsetter in its place.
func (ctx *Context) holdingSubsetters(inst *Instance, name string, seen map[string]bool) []EffectiveFeature {
	if seen[name] {
		return nil
	}
	for _, bound := range ctx.boundConnectorsOf(inst, name) {
		seen[bound] = true
	}
	var out []EffectiveFeature
	for _, feat := range ctx.boundSubsettingFeaturesOf(inst, name) {
		// A feature already on the chain closes a ring and holds what the chain does.
		if seen[feat.Name] {
			continue
		}
		if holder := ctx.valueHolder(inst, &feat); holder != nil {
			out = append(out, *holder)
			continue
		}
		out = append(out, ctx.holdingSubsetters(inst, feat.Name, seen)...)
	}
	return out
}

// valueHolder is the feature of inst stating a value or making one that feat holds the value of:
// feat itself, else a connector usage bound to it; nil where feat need hold none.
func (ctx *Context) valueHolder(inst *Instance, feat *EffectiveFeature) *EffectiveFeature {
	if feat.DefaultValue != nil || ctx.requiresOwnObject(feat) {
		return feat
	}
	// A feature a binding identifies with another holds that one's value.
	if !ctx.model.semantics.IsConnectorObjectUsage(feat.Symbol) && ctx.boundByOwners(inst, feat.Name) {
		return feat
	}
	for _, name := range ctx.boundConnectorsOf(inst, feat.Name) {
		if fv := inst.FeatureValues[name]; fv != nil && fv.Feature != nil && name != feat.Name && ctx.requiresOwnObject(fv.Feature) {
			return fv.Feature
		}
	}
	return nil
}

// requiresOwnObject reports whether a feature stating no value must hold an object or connector it makes.
func (ctx *Context) requiresOwnObject(feat *EffectiveFeature) bool {
	lower := feat.Multiplicity.Lower
	if !lower.Known || lower.Infinite || lower.Value == 0 || ctx.valueBinds(feat) || ctx.holdsOnlyContributions(feat) {
		return false
	}
	return ctx.model.semantics.IsConnectorObjectUsage(feat.Symbol) || ctx.CompositeTypeOf(feat) != nil
}

// ledFeature is the single-valued feature above fv, through optional ones and bindings, whose value
// another subsetter leads or that draws its own from above: fv holds its value. Nil where none is.
func (ctx *Context) ledFeature(inst *Instance, feat *EffectiveFeature) *FeatureValue {
	if !ctx.requiresOwnObject(feat) {
		return nil
	}
	self := ctx.boundConnectorsOf(inst, feat.Name)
	seen := map[string]bool{}
	for _, name := range self {
		seen[name] = true
	}
	return ctx.ledAbove(inst, self, self, seen)
}

// ledAbove is ledFeature over what the named features subset, for the bound features self.
func (ctx *Context) ledAbove(inst *Instance, names, self []string, seen map[string]bool) *FeatureValue {
	for _, name := range names {
		fv := inst.FeatureValues[name]
		if fv == nil || fv.Feature == nil || fv.Feature.Symbol == nil {
			continue
		}
		for _, sub := range ctx.declaredSubsettedNamesOf(inst, fv.Feature.Symbol) {
			if seen[sub] {
				continue
			}
			bound := ctx.boundConnectorsOf(inst, sub)
			single := ctx.singleValuedAmong(inst, bound)
			leader := ctx.settledLeader(inst, sub)
			leads := leader != nil && slices.Contains(self, leader.Name)
			if single != nil && (leader != nil && !leads || single.Written || ctx.statesReadableValue(inst, single)) {
				return single
			}
			for _, name := range bound {
				seen[name] = true
			}
			// A feature self leads holds self's value, so self leads what that one leads in turn.
			above := self
			if leads {
				above = slices.Concat(self, bound)
			}
			if led := ctx.ledAbove(inst, bound, above, seen); led != nil {
				return led
			}
		}
	}
	return nil
}

// statesReadableValue reports a feature of inst stating its value (not a `default null`) that no read is
// materializing: one that is reads its value from the feature asking, which then makes it.
func (ctx *Context) statesReadableValue(inst *Instance, fv *FeatureValue) bool {
	return fv.Feature.statesValue() && !ctx.defaultYields(inst, fv.Feature) &&
		ctx.materializing[featureValueRef{instance: inst.ID, feature: fv.Feature.Name}] == 0
}

// singleValuedAmong is the first of the named features of inst holding at most one value, nil where none does.
func (ctx *Context) singleValuedAmong(inst *Instance, names []string) *FeatureValue {
	for _, name := range names {
		if fv := inst.FeatureValues[name]; fv != nil && fv.Feature != nil && fv.Feature.Scalar() && ctx.holdsOneValue(inst, name) {
			return fv
		}
	}
	return nil
}

// holdLedValue makes fv hold the value of the single-valued feature it subsets that another
// subsetter leads, so the subsetters of one hold one object; false where fv subsets none such.
func (inst *Instance) holdLedValue(ctx *Context, fv *FeatureValue, name string) (bool, error) {
	subFV := ctx.ledFeature(inst, fv.Feature)
	// A data feature a binding binds to another holds that one's value, set or not, rather than the led one.
	if subFV == nil || ctx.boundToData(inst, fv.Feature) && ctx.fixedAbove(inst, fv.Feature) == "" {
		return false, nil
	}
	key := featureValueRef{instance: inst.ID, feature: name}
	// A led feature gathering what its subsetters hold takes what fv makes rather than giving fv its own.
	if ctx.readingLed[key] || ctx.collectingSubsets[featureValueRef{instance: inst.ID, feature: subFV.Feature.Name}] {
		return false, nil
	}
	ctx.readingLed[key] = true
	led, err := inst.GetFeatureValue(ctx, subFV.Feature.Name)
	delete(ctx.readingLed, key)
	if err != nil {
		return false, ctx.belowErr(inst, "subsetted", subFV.Feature.Name, name, err)
	}
	held, err := ctx.HeldElements(led.HeldValue())
	if err != nil || len(held) == 0 {
		return false, err
	}
	if err := ctx.classifyShared(fv.Feature, held); err != nil {
		return false, err
	}
	if _, err = inst.holdContributed(ctx, fv, name, held); err != nil {
		return false, err
	}
	// The two hold one value, so a write to either is one the other reads again.
	ctx.listHeld(led, fv)
	ctx.listHeld(fv, led)
	return true, nil
}

// holdContributed makes fv hold the values the features subsetting it contribute,
// once they conform to its multiplicity and type and are classified as its values.
func (inst *Instance) holdContributed(ctx *Context, fv *FeatureValue, name string, contributed []Value) (*FeatureValue, error) {
	val := sequenceOf(contributed)
	if err := ctx.checkDefault(inst, fv, name, &val, admitDeclared); err != nil {
		return nil, err
	}
	val, err := ctx.holdDeclared(inst, fv, val)
	if err != nil {
		return nil, fmt.Errorf("feature value %s.%s: %w", inst.Type.Name, name, err)
	}
	if fv.Feature.Scalar() {
		if len(contributed) == 1 {
			fv.Value = val
		}
	} else {
		fv.Values = val
	}
	fv.Materialized, fv.intrinsic = true, ctx.subsettersDeclared(inst, name)
	fv.Assumed = semantics.IsBehaviorParameter(fv.Feature.Symbol)
	return fv, nil
}

// CompositeTypeOf returns what a feature is materialized from, or nil for one
// that holds a value rather than an object — a default that binds takes precedence
// over instantiation, as in GetFeatureValue above. A usage with features of its own is
// instantiated as itself, so its body governs and an untyped nested part
// materializes at all. Answering costs no allocation, so a caller walking an
// object graph can decide whether to descend before descending.
func (ctx *Context) CompositeTypeOf(feat *EffectiveFeature) *symbols.Symbol {
	if ctx.valueBinds(feat) {
		return nil
	}
	// A variation is materialized from the variant it is bound to, never from
	// itself: it is an abstract classifier of its variants.
	if ctx.model.semantics.IsVariationFeature(feat.Symbol) {
		return nil
	}
	// A reference usage — a subject (SysML.xtext SubjectUsage), a `ref` usage or
	// one that `references` another — holds what is bound to it, never an object of its own.
	if isSubjectUsage(feat.Symbol) || isReferenceUsage(feat.Symbol) {
		return nil
	}
	// A behavior's parameter is referential too (SysML v2 `validateUsageIsReferential`): an
	// object flows into it, so it holds none of its own; a value-typed one keeps its placeholder.
	if semantics.IsBehaviorParameter(feat.Symbol) && !ctx.model.semantics.IsDataType(feat.Type) {
		return nil
	}
	if feat.Symbol != nil && (ctx.declaresFeatures(feat) || untypedOccurrenceUsage(feat) || satisfyAssertionUsage(feat.Symbol) ||
		feat.Type == nil && ctx.heldSubrequirement(feat.Symbol)) {
		return feat.Symbol
	}
	return feat.Type
}

// declaresFeatures reports whether a usage's body, or that of a feature it redefines or
// directly subsets, declares features: a specializing feature inherits them (KerML 1.0 §7.3.4.5).
// A satisfy usage binds its subject (`by`, or the owner without one) as a body member would.
func (ctx *Context) declaresFeatures(feat *EffectiveFeature) bool {
	if declaresFeatures(feat.Symbol) {
		return true
	}
	for _, redefined := range ctx.redefinedFeatures(feat.Symbol, feat.OwnerType) {
		if declaresFeatures(redefined) {
			return true
		}
	}
	for _, sup := range ctx.model.semantics.DeclaredSupertypes(feat.Symbol) {
		if usageSymbol(sup) && declaresFeatures(sup) {
			return true
		}
	}
	return false
}

// untypedOccurrenceUsage reports an occurrence, port, action or state usage declaring no
// type, which its kind's implicit base still classifies (SysML v2 §7.9.2: an untyped `item`
// is an Items::Item, an untyped `port` a Ports::Port; §7.16.2, §7.17.2: an untyped `action`
// an Actions::Action, an untyped `state` a States::StateAction), held as a typed one is
// (Parts.sysml `ownedActions`, `ownedStates`; Actions.sysml `subactions`).
func untypedOccurrenceUsage(feat *EffectiveFeature) bool {
	if feat.Type != nil || !(isOccurrenceUsage(feat.Symbol) || untypedPortUsage(feat.Symbol) || untypedPerformanceUsage(feat.Symbol)) {
		return false
	}
	usage, ok := feat.Symbol.Decl.(*ast.Usage)
	return !ok || !usage.IsReference
}

// untypedPerformanceUsage reports an action or state usage, or a requirement's `assume`/`require`
// constraint, declaring no type and no value, a performance its owner holds as it holds a typed
// one: one object for a usage declaring no multiplicity, as many as a fixed bound states, none
// made up for an open bound.
func untypedPerformanceUsage(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	// A requirement's `assume`/`require` constraint is composite by its grammar (no `ref`),
	// an object of the collection it subsets (SysML v2 §8.3.20.4, Requirements.sysml).
	if owned, ok := ast.OwnedConstraintOf(sym.Decl); ok {
		return owned.Value == nil
	}
	switch sym.Decl.(type) {
	case *ast.AssumeMember, *ast.RequireMember:
		// The reference form (`assume c;`) checks the named constraint on this object.
		return true
	}
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usage.Value == nil && (performanceUsageKind(usage.Kind) || usage.IsRequirementConstraint())
}

// untypedPortUsage reports a port usage, whose object a binding connector can join to another's.
func untypedPortUsage(sym *symbols.Symbol) bool {
	if sym == nil || sym.Kind != symbols.SymbolPortUsage {
		return false
	}
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usage.Value == nil
}

// isSubjectUsage reports whether sym is the subject parameter of a case.
func isSubjectUsage(sym *symbols.Symbol) bool {
	return semantics.IsSubjectUsage(sym)
}

// isReferenceUsage reports a usage declared `ref` or with a `references` relationship
// (SysML v2 §7.6.2: Usage::isReference), which owns none of the objects it holds.
func isReferenceUsage(sym *symbols.Symbol) bool {
	return semantics.IsReferenceUsage(sym)
}

// declaresFeatures reports whether a usage's own body restates or adds features,
// which the object it materializes has to carry.
func declaresFeatures(sym *symbols.Symbol) bool {
	for member := range lower.EachUnwrappedDeclMember(sym.Decl) {
		if memberDeclaresFeature(member) {
			return true
		}
	}
	return false
}

// declaresAFeature reports whether one of a body's members declares a feature: a
// named or specializing usage, or a state body's named substate or entry, do or
// exit action, each a feature of the state declaring it (SysML v2 §7.18.2).
func declaresAFeature(members []ast.Node) bool {
	return slices.ContainsFunc(members, memberDeclaresFeature)
}

// memberDeclaresFeature reports whether one body member declares a feature (see declaresAFeature).
func memberDeclaresFeature(member ast.Node) bool {
	switch m := member.(type) {
	case *ast.Usage:
		if m.Ident.Name != "" || m.Ident.ShortName != "" || len(m.Relationships) > 0 {
			return true
		}
	case *ast.SubjectMember:
		// A subject the body values or defaults (`subject = x;`) restates the inherited parameter.
		if m.BindingExpr != nil {
			return true
		}
	case *ast.SubstateMember:
		if m.Name != "" {
			return true
		}
	case *ast.StateNode:
		if m.Name != "" {
			return true
		}
	case *ast.EntryMember:
		if declaresAFeature(m.Actions) {
			return true
		}
	case *ast.DoMember:
		if declaresAFeature(m.Actions) {
			return true
		}
	case *ast.ExitMember:
		if declaresAFeature(m.Actions) {
			return true
		}
	}
	return false
}

// valueBinds reports whether the value bound to a feature governs it: a redefining
// declaration's own value body governs over one the redefined declaration wrote,
// being the more specific declaration of the feature (KerML 1.0 §7.3.4.5).
func (ctx *Context) valueBinds(feat *EffectiveFeature) bool {
	if feat == nil || feat.DefaultValue == nil {
		return false
	}
	return !ctx.bodyGovernsInheritedValue(feat)
}

// ValueBinds reports whether the value bound to feat governs it, as valueBinds does.
func (ctx *Context) ValueBinds(feat *EffectiveFeature) bool { return ctx.valueBinds(feat) }

// bodyGovernsInheritedValue reports whether a feature's own body values what the value
// it inherits from the declaration it redefines would supply, superseding that value.
func (ctx *Context) bodyGovernsInheritedValue(feat *EffectiveFeature) bool {
	if feat.GovernedByChain {
		return true
	}
	if feat.Symbol == nil || feat.DefaultDecl == nil || feat.DefaultDecl == feat.Symbol {
		return false
	}
	return ctx.restatedValueInBody(feat.Symbol, feat.Type) != ""
}

// restatedInValuedBody returns the name of a feature valued again in the body of the
// declaration that binds a value to it — two values, neither more specific — or ""
// when there is none. A body over an inherited value governs instead, above.
func (ctx *Context) restatedInValuedBody(feat *EffectiveFeature) string {
	if feat.Symbol == nil {
		return ""
	}
	if !lower.StatesValue(feat.Symbol) {
		return ""
	}
	return ctx.restatedValueInBody(feat.Symbol, feat.Type)
}

// restatedByNestedChain returns the next segment of a nested redefinition a
// type of inst applies below the value-bound feature name — a bound value
// supplies the feature's own features, so a chain redefining one below it
// states two values as a restating body would — or "" when none does.
func (ctx *Context) restatedByNestedChain(inst *Instance, name string, feat *EffectiveFeature) string {
	if feat.Symbol == nil {
		return ""
	}
	if !lower.StatesValue(feat.Symbol) {
		return ""
	}
	for _, p := range ctx.pendingNestedRedefinitions(inst, name) {
		if len(p.rest) > 0 && valuedChain(p) && !ctx.chainGovernsValue(p.sym, feat.Symbol) {
			return p.rest[0]
		}
	}
	return ""
}

// restatedValueInBody returns the name of a feature the body of sym values
// again — restating it with `:>>`/`:>`, or re-declaring a feature typ carries —
// or "" when the body values none of them.
func (ctx *Context) restatedValueInBody(sym, typ *symbols.Symbol) string {
	inherited := make(map[string]bool)
	for _, f := range ctx.FeaturesOf(typ) {
		inherited[f.Name] = true
	}
	for _, member := range lower.UnwrappedDeclMembers(sym.Decl) {
		usage, ok := member.(*ast.Usage)
		if !ok || !valuesAFeature(usage) {
			continue
		}
		if name := restatedFeatureName(usage); name != "" {
			return name
		}
		if inherited[usage.Ident.Name] {
			return usage.Ident.Name
		}
	}
	return ""
}

// bodyBindsAFeature reports whether feat's declaration, or one it redefines, binds a
// feature of what it holds (`:>> unitConversion { :>> prefix = kilo; }`): one object, not none.
func (ctx *Context) bodyBindsAFeature(feat *EffectiveFeature) bool {
	if feat.Symbol == nil || symbols.IsAbstract(feat.Symbol) {
		return false
	}
	if ctx.bindsAFeature(feat.Symbol) {
		return true
	}
	for _, redefined := range ctx.redefinedFeatures(feat.Symbol, feat.OwnerType) {
		if ctx.bindsAFeature(redefined) {
			return true
		}
	}
	return false
}

// bindsAFeature reports whether a declaration's body binds a value to a feature of its object,
// directly or under a nested one that exists whenever it does (not an optional or abstract one).
// A framing member (`transformation { :>> target = that; }`) binds no field of it.
func (ctx *Context) bindsAFeature(sym *symbols.Symbol) bool {
	if sym == nil || sym.Scope == nil {
		return false
	}
	for _, member := range sym.Scope.AllMembers() {
		usage, ok := member.Decl.(*ast.Usage)
		if !ok || !holdsRecordField(member) || ctx.model.semantics.FrameFeature(member) {
			continue
		}
		if usage.Value != nil {
			return true
		}
		if !symbols.IsAbstract(member) && !ctx.optionalValueless(member) && ctx.bindsAFeature(member) {
			return true
		}
	}
	return false
}

// holdsRecordField reports a member whose value is its object's own: a structural shape
// feature, not a behavior, a constraint or a parameter, whose values bind no field.
func holdsRecordField(sym *symbols.Symbol) bool {
	switch sym.Kind {
	case symbols.SymbolStateUsage, symbols.SymbolConstraintUsage, symbols.SymbolRequirementUsage:
		return false
	}
	if sym.Kind.IsActionUsage() {
		return false
	}
	return semantics.IsShapeFeature(sym) && !semantics.IsParameter(sym)
}

// valuesAFeature reports whether a usage states a value: its own, or one its
// body states at any depth. A body that only re-declares features states none.
func valuesAFeature(usage *ast.Usage) bool {
	if usage.Value != nil {
		return true
	}
	for _, member := range lower.UnwrappedDeclMembers(usage) {
		if nested, ok := member.(*ast.Usage); ok && valuesAFeature(nested) {
			return true
		}
	}
	return false
}

// restatedFeatureName returns the name a usage restates with `:>>` or `:>`, or
// "" when it restates nothing.
func restatedFeatureName(usage *ast.Usage) string {
	for _, rel := range usage.Relationships {
		if rel == nil || (rel.Kind != ast.RelRedefines && rel.Kind != ast.RelSubsets) {
			continue
		}
		target := rel.Target
		if fr, ok := target.(*ast.FeatureReference); ok {
			target = fr.Name
		}
		if qn, ok := target.(*ast.QualifiedName); ok && len(qn.Parts) > 0 {
			return qn.Parts[len(qn.Parts)-1].Text
		}
	}
	return ""
}

// evalFeatureValueDefault evaluates a feature value's default-value expression bound to the
// owning instance. Recursion back through the feature value being computed is reported
// as ErrCyclicFeatureValue rather than recursing until the step budget runs out.
func (ctx *Context) evalFeatureValueDefault(inst *Instance, fv *FeatureValue, name string) (Value, error) {
	key := featureValueRef{instance: inst.ID, feature: name}
	if ctx.derivingFeatureValues[key] {
		return Value{}, &derivingCycleError{in: inst, feature: name}
	}
	ctx.derivingFeatureValues[key] = true
	defer delete(ctx.derivingFeatureValues, key)
	if fv.body != nil {
		value, ok, err := ctx.readBodyCell(fv.body.owner, fv.body.name)
		if err != nil {
			return Value{}, err
		}
		if !ok {
			return Value{}, &NoValueError{Feature: name}
		}
		return value, nil
	}

	// A declared redefinition of `this` holds the context occurrence the member read answers.
	if r := ctx.model.resolver; r != nil && r.IsOccurrenceThis(fv.Feature.Symbol) {
		return ctx.objectValue(ctx.contextOccurrence(inst))
	}
	scope := ctx.defaultScope(inst, fv)
	ec := NewEvalContextIn(ctx, scope, ctx.bindingContext(inst, fv.Feature))
	if inst.Type.Kind.IsBehaviorDef() {
		// A feature default of a behavior def is evaluated on the def's
		// occurrence, which the instance being evaluated is.
		ec.occurrence = inst
	}
	defer ec.beginStep()()
	if val, ok, err := ctx.subjectMemberValue(fv.Feature, ec.self, scope, fv.Feature.DefaultValue); ok || err != nil {
		if err != nil {
			return Value{}, fmt.Errorf("feature value %s.%s: %w", inst.Type.Name, name, err)
		}
		return val, nil
	}
	val, err := ec.reading(ctx.model.exprs).evalPayload(fv.Feature.DefaultValueID)
	if err != nil {
		return Value{}, fmt.Errorf("feature value %s.%s: %w", inst.Type.Name, name, err)
	}
	return val, nil
}

// defaultScope is the scope a feature's value expression is read in: the one it
// was declared in, else the one the object's type is.
func (ctx *Context) defaultScope(inst *Instance, fv *FeatureValue) *symbols.Scope {
	if scope := fv.Feature.DefaultScope(); scope != nil {
		return scope
	}
	return inst.Type.OwnerScope
}

// subjectMemberValue reads a subject's value expression that is a qualified feature name of
// self's type (`subject subj default Case::result;` on a case object) as self's own member.
func (ctx *Context) subjectMemberValue(feat *EffectiveFeature, self *Instance, scope *symbols.Scope, expr ast.Node) (Value, bool, error) {
	if feat == nil || !isSubjectUsage(feat.Symbol) {
		return Value{}, false, nil
	}
	return ctx.qualifiedMemberOf(self, scope, expr)
}

// qualifiedMemberOf reads a qualified feature name of self's type as self's own member.
func (ctx *Context) qualifiedMemberOf(self *Instance, scope *symbols.Scope, expr ast.Node) (Value, bool, error) {
	qn := ast.AsQualifiedName(expr)
	if self == nil || qn == nil || len(qn.Parts) < 2 {
		return Value{}, false, nil
	}
	feature, ok := ctx.readQualified(scope, qn).Symbol()
	if !ok || feature == nil || !ctx.model.semantics.Conforms(self.Type, ctx.findOwnerType(feature)) {
		return Value{}, false, nil
	}
	// The object holds the feature under its redefiner's name where one redefines it.
	name := feature.Name
	if denoted, ok := ctx.denotedFeature(self.Type, feature); ok {
		name = denoted
	}
	fv, err := self.MemberValue(ctx, name)
	if err != nil {
		return Value{}, true, err
	}
	return fv.HeldValue(), true, nil
}

// heldBy is the one part or item usage the object is held as the value of, nil
// where none or more than one classifies it so.
func (inst *Instance) heldBy() *symbols.Symbol {
	if inst.Type != nil && (inst.Type.Kind == symbols.SymbolPartUsage || inst.Type.Kind == symbols.SymbolItemUsage) {
		return inst.Type
	}
	var held *symbols.Symbol
	for _, sym := range inst.classifiers {
		if sym.Kind != symbols.SymbolPartUsage && sym.Kind != symbols.SymbolItemUsage {
			continue
		}
		if held != nil && held != sym {
			return nil
		}
		held = sym
	}
	return held
}
