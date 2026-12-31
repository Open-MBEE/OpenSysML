package runtime

import (
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// classifierBehaviorDecl is a behavior a type binds to its objects, paired with
// the member symbol that binds it.
type classifierBehaviorDecl struct {
	behavior lower.ClassifierBehavior
	member   *symbols.Symbol
}

// ObjectBehavior is a behavior one object runs because its type exhibits or
// performs it: an execution of its own, bound to that object's identity.
type ObjectBehavior struct {
	// Name is the name the behavior answers to on the object.
	Name string
	Kind lower.ClassifierBehaviorKind
	// Symbol is the state machine or action holding the body being run, which is
	// the binding declaration itself when it states one.
	Symbol *symbols.Symbol
	// Object is the object performing the behavior.
	Object *Instance
	// member is the declaration binding the behavior to the object's type, which
	// tells two behaviors apart even when neither is named.
	member *symbols.Symbol
	// bindings is the chain from member to Symbol: each element names the next,
	// so a machine addressed by any of them is this one.
	bindings []*symbols.Symbol
	// kinds are the types the bindings conform to, so a machine stating its own
	// body under `exhibit state m : M { ... }` is still a machine of kind M.
	kinds []*symbols.Symbol
	// binding is member's position among the type's behavior bindings, which
	// outlives the symbols and so tells the behavior a restart puts in its place.
	binding int
	// performance is the behavior's place among the performances member enacts:
	// a performed action declared [n] attaches n, each performing once.
	performance int64
	// State is the machine the object exhibits, nil for a performed action.
	State *StateExecutor
	// Action is the action the object performs, nil for an exhibited machine.
	Action *ActionExecutor
	// Err is the error a behavior bound by the object's type failed with, at its
	// start or while the creation ran it, recorded rather than failing the creation.
	Err error
	// footprint is what the body of a failed behavior may touch, computed once
	// (failedFootprint) to withhold the verdicts it leaves undecided.
	footprint      lower.Footprint
	footprintKnown bool
	// typeBound marks the behavior bound by the object's type at materialization
	// or restart, rather than started by an explicit `perform obj.beh.start`.
	typeBound bool
	ctx       *Context
	deferred  *classifierBehaviorDecl
}

// Describe names the behavior and the object running it, for diagnostics.
func (b *ObjectBehavior) Describe() string {
	name := b.Name
	if name == "" {
		name = SymbolText(b.Symbol)
	}
	return fmt.Sprintf("%s %s of object #%d", b.Kind, name, b.Object.ID)
}

// forgetBehaviorWrites drops what a run wrote, so a restarted behavior reads the
// object's declared initial values instead of what the discarded run left.
func (inst *Instance) forgetBehaviorWrites(ctx *Context) {
	for _, fv := range inst.FeatureValues {
		if !fv.Written {
			continue
		}
		fv.Value, fv.Values = Value{}, Value{}
		fv.Materialized, fv.Written = false, false
		ctx.invalidateDependents(fv)
	}
}

// Behaviors are the behaviors the object runs, in declaration order.
func (inst *Instance) Behaviors() []*ObjectBehavior {
	return inst.behaviors
}

// behavior returns the behavior of the given name the object runs. An unnamed
// behavior answers to no name and so is never returned.
func (inst *Instance) behavior(name string) (*ObjectBehavior, bool) {
	if name == "" {
		return nil, false
	}
	for _, b := range inst.behaviors {
		if b.Name == name {
			return b, true
		}
	}
	return nil, false
}

// BehaviorNamed returns the behavior the object runs under the given name or
// under another name of the same feature: a redefinition renames the behavior
// it redefines (KerML 1.0 §7.3.4.5), so both names denote one execution. The
// renaming may come from any type of the object, a classifier included.
func (ctx *Context) BehaviorNamed(inst *Instance, name string) (*ObjectBehavior, bool) {
	if b, ok := inst.behavior(name); ok {
		return b, true
	}
	if name == "" {
		return nil, false
	}
	for _, typ := range inst.types() {
		for _, b := range inst.behaviors {
			if b.member != nil && slices.Contains(ctx.redefinedNames(b.member, typ), name) {
				return b, true
			}
		}
		for _, feat := range ctx.FeaturesOf(typ) {
			if feat.Name != name || feat.Symbol == nil {
				continue
			}
			for _, redefined := range ctx.redefinedNames(feat.Symbol, typ) {
				if b, ok := inst.behavior(redefined); ok {
					return b, true
				}
			}
		}
	}
	return nil, false
}

// runsBound reports whether the object already runs the behavior a member of typ binds,
// under that member or one redefinition makes the same feature: a start reached twice, or
// a classifier renaming a running behavior, attaches nothing.
func (ctx *Context) runsBound(inst *Instance, member, typ *symbols.Symbol) bool {
	if inFlight, ok := ctx.attachingBehaviors[inst]; ok && inFlight[member] {
		return true
	}
	for _, b := range inst.behaviors {
		if b.member == member {
			return true
		}
		if b.member == nil || member == nil {
			continue
		}
		if slices.Contains(ctx.redefinedFeatures(member, typ), b.member) ||
			slices.Contains(ctx.redefinedFeatures(b.member, typ), member) {
			return true
		}
	}
	return false
}

// attachBehavior marks member's behavior on inst as under way, so an
// initialization re-scanning the object's types does not attach it again;
// behaviorAttached clears the mark when the attach ends, kept or failed.
func (ctx *Context) attachBehavior(inst *Instance, member *symbols.Symbol) {
	if ctx.attachingBehaviors == nil {
		ctx.attachingBehaviors = make(map[*Instance]map[*symbols.Symbol]bool)
	}
	if ctx.attachingBehaviors[inst] == nil {
		ctx.attachingBehaviors[inst] = make(map[*symbols.Symbol]bool)
	}
	ctx.attachingBehaviors[inst][member] = true
}

func (ctx *Context) behaviorAttached(inst *Instance, member *symbols.Symbol) {
	delete(ctx.attachingBehaviors[inst], member)
}

// ExhibitedState returns the machine the object exhibits, and false when it
// exhibits none. With several, it returns the first declared that started; when
// none did, the first declared, its failure recorded on it: a record, not a
// machine to run.
func (inst *Instance) ExhibitedState() (*ObjectBehavior, bool) {
	var failed *ObjectBehavior
	for _, b := range inst.behaviors {
		if b.Kind != lower.ExhibitedState {
			continue
		}
		if b.Err == nil {
			return b, true
		}
		if failed == nil {
			failed = b
		}
	}
	return failed, failed != nil
}

// ExhibitedStates returns every machine the object exhibits, in declaration order.
func (inst *Instance) ExhibitedStates() []*ObjectBehavior {
	var machines []*ObjectBehavior
	for _, b := range inst.behaviors {
		if b.Kind == lower.ExhibitedState {
			machines = append(machines, b)
		}
	}
	return machines
}

// Symbols lists the declarations through which this behavior is addressed:
// its binding member, the chain's names and the kinds it conforms to.
func (b *ObjectBehavior) Symbols() []*symbols.Symbol {
	if b == nil {
		return nil
	}
	out := make([]*symbols.Symbol, 0, 2+len(b.bindings)+len(b.kinds))
	add := func(sym *symbols.Symbol) {
		if sym != nil {
			out = append(out, sym)
		}
	}
	add(b.member)
	for _, sym := range b.bindings {
		add(sym)
	}
	for _, sym := range b.kinds {
		add(sym)
	}
	return out
}

// ExhibitedStatesOf returns the machines the object exhibits under sym's declaration:
// the one sym itself binds, or else every one reaching sym through its bindings
// (the usage it names, or the definition holding its body) or typed by it, since
// one definition can be the body or the kind of several exhibited usages.
// Declarations are compared.
func (inst *Instance) ExhibitedStatesOf(sym *symbols.Symbol) []*ObjectBehavior {
	return inst.behaviorsOf(lower.ExhibitedState, sym)
}

// PerformedActionsOf returns the actions the object performs under sym's declaration,
// matched as ExhibitedStatesOf matches machines.
func (inst *Instance) PerformedActionsOf(sym *symbols.Symbol) []*ObjectBehavior {
	return inst.behaviorsOf(lower.PerformedAction, sym)
}

// behaviorsOf is the object's behaviors of kind running sym's declaration.
func (inst *Instance) behaviorsOf(kind lower.ClassifierBehaviorKind, sym *symbols.Symbol) []*ObjectBehavior {
	if sym == nil || sym.Decl == nil {
		return nil
	}
	var direct, bodies []*ObjectBehavior
	for _, b := range inst.behaviors {
		if b.Kind != kind {
			continue
		}
		if b.member != nil && b.member.Decl == sym.Decl {
			direct = append(direct, b)
			continue
		}
		if (len(b.bindings) > 1 && declaresAny(b.bindings[1:], sym)) || declaresAny(b.kinds, sym) {
			bodies = append(bodies, b)
		}
	}
	if len(direct) > 0 {
		return direct
	}
	return bodies
}

// ExhibitsState reports whether member is an exhibit declaration whose objects
// run sym's machine: member itself, anything its bindings reach, or a type they
// conform to. Declarations are compared.
func (ctx *Context) ExhibitsState(member, sym *symbols.Symbol) bool {
	if member == nil || member.Decl == nil || sym == nil || sym.Decl == nil {
		return false
	}
	behavior, ok := lower.ClassifierBehaviorOf(member.Decl)
	if !ok || behavior.Kind != lower.ExhibitedState {
		return false
	}
	chain, err := ctx.classifierBehaviorChain(classifierBehaviorDecl{behavior: behavior, member: member})
	return err == nil && (declaresAny(chain, sym) || declaresAny(ctx.behaviorKinds(chain), sym))
}

// behaviorKinds collects the types the bindings of a behavior conform to, in
// chain order, so a machine is addressable by the definition it is typed by
// even when a usage on the way states the body itself.
func (ctx *Context) behaviorKinds(chain []*symbols.Symbol) []*symbols.Symbol {
	var kinds []*symbols.Symbol
	for _, sym := range chain {
		for _, sup := range ctx.model.semantics.AllSupertypes(sym) {
			if !slices.Contains(chain, sup) && !slices.Contains(kinds, sup) {
				kinds = append(kinds, sup)
			}
		}
	}
	return kinds
}

// declaresAny reports whether one of syms declares what sym declares.
func declaresAny(syms []*symbols.Symbol, sym *symbols.Symbol) bool {
	for _, s := range syms {
		if s != nil && s.Decl == sym.Decl {
			return true
		}
	}
	return false
}

// Member is the declaration binding the behavior to the object's type: the
// exhibiting or performing usage, which is what addresses this behavior
// when several run the same body.
func (b *ObjectBehavior) Member() *symbols.Symbol {
	return b.member
}

// classifierBehaviorsOf reports the behaviors every object of a type runs:
// those its own declaration binds and those it inherits. A behavior's own
// `perform`/`exhibit` members are steps its execution runs, so a performance
// occurrence — an object typed by an action or state — runs none as its own.
func (ctx *Context) classifierBehaviorsOf(typeSym *symbols.Symbol) []classifierBehaviorDecl {
	if typeSym == nil || isBehaviorType(typeSym) {
		return nil
	}
	if cached, ok := ctx.model.classifierBehaviors[typeSym]; ok {
		return cached
	}
	var out []classifierBehaviorDecl
	for _, member := range ctx.model.semantics.MembersOf(typeSym) {
		if member.Decl == nil {
			continue
		}
		if behavior, ok := lower.ClassifierBehaviorOf(member.Decl); ok {
			out = append(out, classifierBehaviorDecl{behavior: behavior, member: member})
		}
	}
	ctx.model.classifierBehaviors[typeSym] = out
	return out
}

// startClassifierBehaviors gives the object an execution of every behavior its
// type exhibits or performs, and runs those executions to quiescence: no due
// event, no runnable do action, no deliverable message. A start reached from
// inside a running behavior only attaches, leaving the run to the outermost
// start, so materializing objects that exhibit each other terminates.
func (ctx *Context) startClassifierBehaviors(inst *Instance, mark int) error {
	return ctx.startClassifierBehaviorsOf([]*Instance{inst}, mark)
}

// startClassifierBehaviorsOf starts the behaviors of every one of the objects as
// one collective run, so objects materialized together exchange messages.
func (ctx *Context) startClassifierBehaviorsOf(objects []*Instance, mark int) error {
	if ctx.declarative {
		return nil
	}
	if ctx.heldStarts != nil {
		ctx.heldStarts.objects = append(ctx.heldStarts.objects, objects...)
		return nil
	}
	attached := len(ctx.objectBehaviors)
	if err := ctx.startBehaviorsOfAll(objects); err != nil {
		ctx.abandonCreationSince(mark, attached)
		return err
	}
	return nil
}

// heldStarts is the objects whose start waits for a package's reference to take its value.
type heldStarts struct {
	objects []*Instance
	outer   *heldStarts
}

// holdStarts keeps the objects made from here on unstarted until release, which starts
// those still live: a reference read first holds its objects before any of them sends.
func (ctx *Context) holdStarts(sym *symbols.Symbol) (release func() error) {
	if !isReferenceUsage(sym) {
		return func() error { return nil }
	}
	held := &heldStarts{outer: ctx.heldStarts}
	ctx.heldStarts = held
	return func() error {
		ctx.heldStarts = held.outer
		live := slices.DeleteFunc(held.objects, func(inst *Instance) bool { return ctx.instances[inst.ID] != inst })
		if len(live) == 0 {
			return nil
		}
		return ctx.startClassifierBehaviorsOf(live, len(ctx.created))
	}
}

// abandonCreationSince undoes a creation that failed: neither the objects it
// registered after mark nor the behaviors attached after attached survive it.
func (ctx *Context) abandonCreationSince(mark, attached int) {
	ctx.abandonCreationBetween(mark, len(ctx.created), attached, len(ctx.objectBehaviors))
}

// abandonCreationBetween undoes one stretch of creation: the objects registered
// from mark up to end and the behaviors attached from attached up to started.
func (ctx *Context) abandonCreationBetween(mark, end, attached, started int) {
	ctx.forgetBehaviorsBetween(attached, started)
	ctx.abandonInstancesBetween(mark, end)
}

// abandonInstancesSince removes objects registered after mark, which a failed
// creation would otherwise leave behind, along with occurrences naming them.
func (ctx *Context) abandonInstancesSince(mark int) {
	ctx.abandonInstancesBetween(mark, len(ctx.created))
}

// abandonInstancesBetween removes the objects registered from mark up to end,
// keeping those registered since, along with occurrences naming the removed. A stretch a failed
// creation around it already removed (a hold's journal left open to the store) has none left.
func (ctx *Context) abandonInstancesBetween(mark, end int) {
	if mark >= end {
		return
	}
	ctx.forgetAbandoned(ctx.dropInstances(mark, end, func(*Instance) bool { return true }))
}

// heldSince names the objects registered since mark that are one of roots or
// held by one, directly or below. A variant's object names the object that
// selected it only through the selection, so that link is followed as well.
func (ctx *Context) heldSince(mark int, roots map[*Instance]bool) map[int64]bool {
	selectedBy := make(map[int64]int64, len(ctx.variantObjects))
	for key, id := range ctx.variantObjects {
		selectedBy[id] = key.owner
	}
	held := make(map[int64]bool, len(roots))
	for grew := true; grew; {
		grew = false
		for _, id := range ctx.created[mark:] {
			inst, live := ctx.instances[id]
			if !live || held[id] {
				continue
			}
			if roots[inst] || (inst.owner != nil && held[inst.owner.ID]) || held[selectedBy[id]] {
				held[id] = true
				grew = true
			}
		}
	}
	return held
}

// dropInstances unregisters the objects registered from mark up to end that drop
// accepts, and the dead ones there, answering the identities and objects dropped.
func (ctx *Context) dropInstances(mark, end int, drop func(*Instance) bool) (map[int64]bool, []*Instance) {
	abandoned := make(map[int64]bool)
	var gone []*Instance
	rest := append([]int64(nil), ctx.created[mark:end]...)
	tail := append([]int64(nil), ctx.created[end:]...)
	ctx.created = ctx.created[:mark]
	for _, id := range rest {
		inst, live := ctx.instances[id]
		if !live {
			continue
		}
		if !drop(inst) {
			ctx.created = append(ctx.created, id)
			continue
		}
		abandoned[id] = true
		gone = append(gone, inst)
		delete(ctx.instances, id)
	}
	ctx.created = append(ctx.created, tail...)
	return abandoned, gone
}

// forgetAbandoned drops every record naming the objects abandoned: the
// occurrences, bindings, lives, edges, values and messages that reached them.
func (ctx *Context) forgetAbandoned(abandoned map[int64]bool, gone []*Instance) {
	if len(abandoned) == 0 {
		return
	}
	for sym := range ctx.occurrences {
		if _, live := ctx.liveOccurrences(sym); !live {
			delete(ctx.occurrences, sym)
		}
	}
	for key, id := range ctx.usageOccurrences {
		if _, live := ctx.instances[id]; !live || abandoned[key.instance] {
			delete(ctx.usageOccurrences, key)
		}
	}
	for annotation, id := range ctx.metadataObjects {
		if _, live := ctx.instances[id]; !live {
			delete(ctx.metadataObjects, annotation)
		}
	}
	for sym, val := range ctx.namespaceBindings {
		if namesAbandonedValue(val, abandoned) {
			ctx.unbindNamespace(sym)
		}
	}
	ctx.forgetLives(abandoned)
	ctx.forgetVariantsNaming(abandoned)
	ctx.forgetEdgesOf(gone)
	ctx.forgetValuesNaming(abandoned)
	ctx.forgetFeatureSlots(abandoned, gone)
	ctx.forgetMessagesTo(abandoned)
	ctx.forgetRecordsNaming(abandoned)
}

// forgetVariantsNaming unselects every variant whose object or selecting object
// is abandoned, so the selection is made, and its object built, again when next read.
func (ctx *Context) forgetVariantsNaming(abandoned map[int64]bool) {
	for selection := range ctx.selectedVariants {
		if abandoned[selection.owner] {
			delete(ctx.selectedVariants, selection)
		}
	}
	for key, id := range ctx.variantObjects {
		if !abandoned[id] && !abandoned[key.owner] {
			continue
		}
		delete(ctx.variantObjects, key)
		selection := variantSelection{owner: key.owner, variation: ctx.model.semantics.VariationPointOwning(key.variant)}
		if ctx.selectedVariants[selection] == key.variant.Name {
			delete(ctx.selectedVariants, selection)
		}
	}
}

// forgetValuesNaming unmaterializes every feature value of a surviving object
// that names an abandoned one, so a later read materializes an object the
// session holds rather than reading one it does not.
func (ctx *Context) forgetValuesNaming(abandoned map[int64]bool) {
	for _, inst := range ctx.instances {
		for _, fv := range inst.FeatureValues {
			if !fv.Materialized || !namesAbandoned(fv, abandoned) {
				continue
			}
			fv.Value, fv.Values = Value{}, Value{}
			fv.Materialized, fv.Written, fv.intrinsic = false, false, false
			ctx.invalidateDependents(fv)
		}
	}
}

// namesAbandoned reports whether a feature value holds an object that is gone,
// directly or as the object a selected variant stands for.
func namesAbandoned(fv *FeatureValue, abandoned map[int64]bool) bool {
	if namesAbandonedObject(fv.Value, abandoned) {
		return true
	}
	for _, val := range listedElements(fv.Values) {
		if namesAbandonedObject(val, abandoned) {
			return true
		}
	}
	return false
}

// namesAbandonedValue reports whether a value, or an element of a collection, names an
// abandoned object.
func namesAbandonedValue(val Value, abandoned map[int64]bool) bool {
	if namesAbandonedObject(val, abandoned) {
		return true
	}
	for _, elem := range listedElements(val) {
		if namesAbandonedObject(elem, abandoned) {
			return true
		}
	}
	return false
}

// namesAbandonedObject reports whether a value is, or a variant standing for, an
// object that is gone, or an array, vector or tensor keeping one or an array holding one.
func namesAbandonedObject(val Value, abandoned map[int64]bool) bool {
	if abandoned[keptObject(val)] {
		return true
	}
	switch val.Kind {
	case ValInstance, ValVariant:
		return abandoned[val.Instance]
	case ValArray:
		for _, elem := range val.Array().Elements {
			if namesAbandonedObject(elem, abandoned) {
				return true
			}
		}
	}
	return false
}

// forgetMessagesTo drops the messages addressed to an abandoned or destroyed object, or routed
// to such a port, which nothing can consume once the object holding its consumers is gone.
func (ctx *Context) forgetMessagesTo(abandoned map[int64]bool) {
	kept := make([]Message, 0, len(ctx.messages))
	for _, msg := range ctx.messages {
		if !abandoned[msg.Object] && !abandoned[msg.PortID] {
			kept = append(kept, msg)
		}
	}
	ctx.messages = kept
	ctx.bus.cuts++
}

// restartClassifierBehaviors gives every object a fresh execution of the
// behaviors its type binds, run as one start so machines restarted alongside
// each other still exchange messages. A failure attaches nothing, leaving the
// objects running no behavior at all.
func (ctx *Context) restartClassifierBehaviors(objects []*Instance) error {
	attached := len(ctx.objectBehaviors)
	err := ctx.startBehaviorsOfAll(objects)
	if err != nil {
		ctx.forgetBehaviorsFrom(attached)
	}
	return err
}

// startBehaviorsOfAll attaches the behaviors of every object before running any
// of them, so their starts are one collective run: the behaviors share it rather
// than each owning one, and witness moves they leave are for the runs after. An
// object that ended as it was reached, a part of an ended whole, performs nothing.
func (ctx *Context) startBehaviorsOfAll(objects []*Instance) error {
	defer ctx.beginRun()()
	defer ctx.holdDrivenWork()()
	ctx.behaviorRunDepth++
	for _, inst := range objects {
		if ctx.lifeEnded(inst) {
			continue
		}
		if err := ctx.startBehaviorsOf(inst); err != nil {
			ctx.behaviorRunDepth--
			return err
		}
		if err := ctx.materializeBehavingParts(inst); err != nil {
			ctx.behaviorRunDepth--
			return err
		}
	}
	ctx.behaviorRunDepth--
	return ctx.runAttachedBehaviors()
}

// storing is a store under way and the journal of the hold it reached, nil until it reaches one.
// One that gathers takes the stores under it as its own, running what they start once all are done.
type storing struct {
	commit, rollback func()
	gathers          bool
}

// storedBeforeStarting runs store, a write or materialization, with the behaviors the hold it
// reaches starts (an object classified by the feature holding it) attached but not run until the
// value is stored, then runs them, so one reading the feature reads the object it started for. The
// hold's journal (beginHoldJournal) stays open over their run: a start that fails undoes the hold
// and the store, leaving what the store evaluated. Once kept, the older behaviors it woke answer;
// one of them failing is reported as its own, with the store kept.
func (ctx *Context) storedBeforeStarting(store func() error) error {
	return ctx.stored(store, false)
}

// storedTogether is storedBeforeStarting over several stores, the writes of a constructor's
// arguments: the behaviors any of them starts run once every one has stored its value.
func (ctx *Context) storedTogether(store func() error) error {
	return ctx.stored(store, true)
}

func (ctx *Context) stored(store func() error, gathers bool) error {
	if n := len(ctx.storing); n > 0 && ctx.storing[n-1].gathers {
		return store()
	}
	defer ctx.beginRun()()
	defer ctx.holdDrivenWork()()
	s := &storing{gathers: gathers}
	ctx.storing = append(ctx.storing, s)
	endBoundary := ctx.beginRunBoundary()
	err := store()
	if err == nil {
		err = ctx.runAttachedBehaviors()
	}
	endBoundary()
	ctx.storing = ctx.storing[:len(ctx.storing)-1]
	if err != nil {
		if s.rollback != nil {
			s.rollback()
		}
		return err
	}
	if s.commit != nil {
		s.commit()
	}
	return ctx.runAttachedBehaviors()
}

// beginHoldJournal is beginJournal for a hold on a feature value: under a store, a hold only
// attaches the behaviors it starts, and the journal of the first is left to the store to close
// once it has run them (a later hold's journal is nested in it).
func (ctx *Context) beginHoldJournal() (commit, rollback func()) {
	commit, rollback = ctx.beginJournal()
	n := len(ctx.storing)
	if n == 0 {
		return commit, rollback
	}
	ctx.behaviorRunDepth++
	s := ctx.storing[n-1]
	if s.commit != nil {
		keep, undo := commit, rollback
		return func() { ctx.behaviorRunDepth--; keep() }, func() { ctx.behaviorRunDepth--; undo() }
	}
	s.commit, s.rollback = commit, rollback
	undo := rollback
	return func() { ctx.behaviorRunDepth-- }, func() {
		ctx.behaviorRunDepth--
		s.commit, s.rollback = nil, nil
		undo()
	}
}

// beginTrial is beginJournal for holds that may be given up while the store they are under goes on: it closes the
// hold journal one of them left to that store, which on commit is left the trial's in its place.
func (ctx *Context) beginTrial() (commit, rollback func()) {
	commit, rollback = ctx.beginJournal()
	n := len(ctx.storing)
	if n == 0 || ctx.storing[n-1].commit != nil {
		return commit, rollback
	}
	s, keep, undo := ctx.storing[n-1], commit, rollback
	return func() {
			if s.commit == nil {
				keep()
				return
			}
			s.commit()
			s.commit, s.rollback = keep, undo
		}, func() {
			if s.rollback != nil {
				s.rollback()
				s.commit, s.rollback = nil, nil
			}
			undo()
		}
}

// materializeBehavingParts materializes the required composite parts of an
// object whose type runs behaviors, so the object runs to quiescence as a whole
// when it is created rather than part by part in the order its parts are first
// read. An optional part (lower bound 0) is required to hold nothing, so it is
// left unread. A part that fails to materialize or start fails its holder.
func (ctx *Context) materializeBehavingParts(inst *Instance) error {
	for _, typ := range inst.types() {
		features := ctx.FeaturesOf(typ)
		for _, i := range ctx.behavingParts(typ) {
			fv, ok := inst.FeatureValues[features[i].Name]
			if !ok || fv.Materialized {
				continue
			}
			// An adopted object's feature may differ from its type's; decide on it.
			if fv.Feature != &features[i] && !ctx.holdsBehavingPart(fv.Feature) {
				continue
			}
			if _, err := inst.GetFeatureValue(ctx, features[i].Name); err != nil {
				return err
			}
		}
	}
	return nil
}

// behavingParts returns the positions in FeaturesOf(typeSym) of the required
// composite parts whose objects run behaviors, memoized per type.
func (ctx *Context) behavingParts(typeSym *symbols.Symbol) []int {
	if parts, ok := ctx.model.behavingFeatures[typeSym]; ok {
		return parts
	}
	features := ctx.FeaturesOf(typeSym)
	parts := []int{}
	for i := range features {
		if !ctx.model.semantics.IsConnectorObjectUsage(features[i].Symbol) && ctx.holdsBehavingPart(&features[i]) {
			parts = append(parts, i)
		}
	}
	ctx.model.behavingFeatures[typeSym] = parts
	return parts
}

// holdsBehavingPart reports whether a feature is required to hold objects that run behaviors.
func (ctx *Context) holdsBehavingPart(feat *EffectiveFeature) bool {
	composite := ctx.requiredPartType(feat)
	return composite != nil && ctx.runsBehaviors(composite, make(map[*symbols.Symbol]bool))
}

// requiredPartType is the type of the objects a composite feature is required to
// hold, or nil when it may hold none: an optional part (finite lower bound 0) or
// one whose lower bound is unknown.
func (ctx *Context) requiredPartType(feat *EffectiveFeature) *symbols.Symbol {
	composite := ctx.CompositeTypeOf(feat)
	mult := feat.Multiplicity
	if composite == nil || !mult.Lower.Known {
		return nil
	}
	if !mult.Lower.Infinite && mult.Lower.Value == 0 {
		return nil
	}
	return composite
}

// runsBehaviors reports whether objects of a type run behaviors, of their own or
// of a part they are required to hold; an optional part is left absent, so what
// it would run does not count. A type on the path being decided answers false: a
// composition cycle has no finite object, so nothing is lost by cutting it.
func (ctx *Context) runsBehaviors(typeSym *symbols.Symbol, visiting map[*symbols.Symbol]bool) bool {
	if known, ok := ctx.model.behaving[typeSym]; ok {
		return known
	}
	if visiting[typeSym] {
		return false
	}
	visiting[typeSym] = true
	defer delete(visiting, typeSym)
	runs := len(ctx.classifierBehaviorsOf(typeSym)) > 0
	features := ctx.FeaturesOf(typeSym)
	for i := range features {
		if runs {
			break
		}
		if ctx.model.semantics.IsConnectorObjectUsage(features[i].Symbol) {
			continue
		}
		if composite := ctx.requiredPartType(&features[i]); composite != nil && ctx.runsBehaviors(composite, visiting) {
			runs = true
		}
	}
	ctx.model.behaving[typeSym] = runs
	return runs
}

// isEventOccurrence reports whether the object is an `event occurrence` usage's.
func isEventOccurrence(inst *Instance) bool {
	for _, typ := range inst.types() {
		if usage, ok := typ.Decl.(*ast.Usage); ok && usage.IsEvent {
			return true
		}
	}
	return false
}

// startBehaviorsOf attaches the object's behaviors and, at the outermost start,
// runs everything attached.
func (ctx *Context) startBehaviorsOf(inst *Instance) error {
	// An event occurrence is a point in a lifeline's time: the actions its body
	// performs are performed when the event occurs in a run of its interaction
	// (ExecuteOccurrence), not when the object holding the lifeline is materialized.
	if isEventOccurrence(inst) {
		return nil
	}
	defer ctx.holdDrivenWork()()
	ctx.noteRefusedBehaviorOrders(inst)
	for _, typ := range inst.types() {
		for i, decl := range ctx.classifierBehaviorsOf(typ) {
			if ctx.runsBound(inst, decl.member, typ) {
				continue
			}
			var behaviors []*ObjectBehavior
			var err error
			if ctx.shouldDeferBehavior(inst, decl.member) {
				var count int64
				if count, err = ctx.classifierPerformanceCount(decl); err == nil {
					for k := int64(0); k < count; k++ {
						var behavior *ObjectBehavior
						if behavior, err = ctx.deferredBehaviorFor(inst, decl, i, k); err != nil {
							break
						}
						behaviors = append(behaviors, behavior)
					}
				}
			} else {
				if ctx.trace != nil {
					ctx.trace.recordBehaviorStart(decl.behavior.Kind.String(), decl.behavior.Name, inst.ID)
				}
				ctx.attachBehavior(inst, decl.member)
				behaviors, err = ctx.attachClassifierBehavior(inst, decl)
				ctx.behaviorAttached(inst, decl.member)
			}
			if err != nil {
				// A behavior that cannot start ends there, the object standing: the
				// failure is recorded on the behavior, one made for the record when
				// the binding gave it no execution.
				var failed *ObjectBehavior
				if len(behaviors) > 0 {
					failed = behaviors[len(behaviors)-1]
					behaviors = behaviors[:len(behaviors)-1]
				} else {
					failed = ctx.unstartedBehavior(inst, decl)
				}
				failed.typeBound = true
				if !recordsFailure(failed, err) {
					failed.leaveClock()
					return err
				}
				ctx.endFailedPerformance(failed, err)
				behaviors = append(behaviors, failed)
			}
			for _, behavior := range behaviors {
				behavior.typeBound = true
				behavior.binding = i
				inst.behaviors = append(inst.behaviors, behavior)
				ctx.behaviorsAttached++
				ctx.objectBehaviors = append(ctx.objectBehaviors, behavior)
				if behavior.deferred == nil {
					ctx.pendingBehaviors = append(ctx.pendingBehaviors, behavior)
				}
				ctx.workChanged()
			}
		}
	}

	return ctx.runAttachedBehaviors()
}

// workChanged counts a change that can leave an attached behavior holding work:
// a message posted, the clock moved, an event queued, an executor run or left.
func (ctx *Context) workChanged() { ctx.work++ }

// quiescence is the memo a full behavior scan leaves when it finds every
// attached behavior idle: the work and write marks it holds under, and whether
// the scan read the objects' data, so writes since then invalidate it.
type quiescence struct {
	at        uint64
	writes    uint64
	readsData bool
}

// heldWork is the memo a full behavior scan leaves when it finds some holding
// work: those behaviors, read and never written, under the marks of quiescence.
type heldWork struct {
	quiescence
	behaviors map[*ObjectBehavior]bool
}

// holds reports whether the memo still answers: taken, and nothing it depends
// on moved since, the objects' data counting only where the scan read it.
func (q quiescence) holds(ctx *Context) bool {
	return q.at != 0 && q.at == ctx.work && (!q.readsData || q.writes == ctx.writes)
}

// setClock moves the shared clock, the work due on it moving with it.
func (ctx *Context) setClock(now float64) {
	ctx.clock.now = now
	ctx.workChanged()
}

// holdDrivenWork marks, at an outermost start, the behaviors already holding
// work: a driver put it in flight, so the start leaves it to that driver. Once
// the start returns, the behaviors it attached are as their start left them.
func (ctx *Context) holdDrivenWork() func() {
	if ctx.behaviorRunDepth > 0 || ctx.holdingDriven {
		return func() { /* an outer start already holds them */ }
	}
	var held map[*ObjectBehavior]bool
	if ctx.quiescent.holds(ctx) {
		// Nothing woke a behavior since a full scan found them all idle.
	} else if ctx.holding.holds(ctx) && !ctx.wokeMidCall(ctx.holding.behaviors) {
		// Nothing woke a behavior since a full scan found these holding work.
		held = ctx.holding.behaviors
		if ctx.polling != nil && ctx.holding.readsData {
			ctx.polling.readsData = true
		}
	} else if len(ctx.objectBehaviors) == 0 {
		ctx.quiescent = quiescence{at: ctx.work, writes: ctx.writes}
	} else {
		memo := &pendingMemo{}
		saved := ctx.polling
		ctx.polling = memo
		ctx.behaviorRunDepth++
		for _, behavior := range ctx.objectBehaviors {
			if behavior.hasPendingWork() {
				if held == nil {
					held = map[*ObjectBehavior]bool{}
				}
				held[behavior] = true
			}
		}
		ctx.behaviorRunDepth--
		ctx.polling = saved
		if saved != nil && memo.readsData {
			saved.readsData = true
		}
		scan := quiescence{at: ctx.work, writes: ctx.writes, readsData: memo.readsData}
		if len(held) == 0 {
			ctx.quiescent = scan
		} else {
			ctx.holding = heldWork{quiescence: scan, behaviors: held}
		}
	}
	ctx.heldBehaviors = held
	ctx.holdingDriven = true
	attached := len(ctx.objectBehaviors)
	return func() {
		ctx.holdingDriven = false
		ctx.heldBehaviors = nil
		for _, behavior := range ctx.objectBehaviors[min(attached, len(ctx.objectBehaviors)):] {
			behavior.settle()
		}
	}
}

// wokeMidCall reports a behavior mid-call that holds work and is not among kept:
// its state moves between scans without a mark moving, so it is asked each time.
func (ctx *Context) wokeMidCall(kept map[*ObjectBehavior]bool) bool {
	if len(ctx.onStack) == 0 {
		return false
	}
	saved := ctx.polling
	ctx.polling = &pendingMemo{}
	ctx.behaviorRunDepth++
	woke := slices.ContainsFunc(ctx.objectBehaviors, func(b *ObjectBehavior) bool {
		return !kept[b] && b.midCall() && b.hasPendingWork()
	})
	ctx.behaviorRunDepth--
	ctx.polling = saved
	return woke
}

// midCall reports whether a call into the behavior's executor is under way.
func (b *ObjectBehavior) midCall() bool {
	switch {
	case b.State != nil:
		return !b.State.driven.settled()
	case b.Action != nil:
		return !b.Action.driven.settled()
	default:
		return false
	}
}

// settle records the execution as its start left it: what it does from here on
// is a move, and an object whose executions are all unmoved is pristine.
func (b *ObjectBehavior) settle() {
	switch {
	case b.State != nil:
		b.State.moved = false
	case b.Action != nil:
		b.Action.moved = false
	}
}

// moved reports whether the execution has left the state its start put it in.
func (b *ObjectBehavior) moved() bool {
	switch {
	case b.State != nil:
		return b.State.moved
	case b.Action != nil:
		return b.Action.moved
	default:
		return false
	}
}

// armedWaits lists the waits on the clock that hold the execution, due or not, those
// of the actions its paused work performs included.
func (b *ObjectBehavior) armedWaits() []ClockWait {
	switch {
	case b.State != nil:
		return b.State.visibleArmedWaits()
	case b.Action != nil:
		return b.Action.visibleArmedWaits()
	default:
		return nil
	}
}

// runAttachedBehaviors runs everything attached, at the outermost start: a start
// reached from inside a running behavior leaves the run to that one.
func (ctx *Context) runAttachedBehaviors() error {
	if ctx.behaviorRunDepth > 0 {
		return nil
	}
	ctx.behaviorRunDepth++
	var resume func()
	defer func() {
		ctx.behaviorRunDepth--
		if resume != nil {
			resume()
		}
	}()
	if ctx.hasRunnableBehavior() {
		resume = ctx.suspendFeatureWrite()
	}
	return ctx.drainObjectBehaviors()
}

func (ctx *Context) hasRunnableBehavior() bool {
	first, attached := 0, 0
	if n := len(ctx.runBoundaries); n > 0 {
		boundary := ctx.runBoundaries[n-1]
		first = min(boundary.pending, len(ctx.pendingBehaviors))
		attached = min(boundary.behaviors, len(ctx.objectBehaviors))
	}
	for _, behavior := range ctx.pendingBehaviors[first:] {
		if !behavior.completed() {
			return true
		}
	}
	if ctx.quiescent.holds(ctx) || attached >= len(ctx.objectBehaviors) {
		return false
	}
	memo := &pendingMemo{}
	saved := ctx.polling
	ctx.polling = memo
	defer func() {
		ctx.polling = saved
		if saved != nil && memo.readsData {
			saved.readsData = true
		}
	}()
	for _, behavior := range ctx.objectBehaviors[attached:] {
		if !ctx.heldBehaviors[behavior] && behavior.hasPendingWork() {
			return true
		}
	}
	return false
}

// forgetBehaviorsFrom drops the behaviors attached since a start began, and the
// work queued for them: a start that failed queues nothing for a later one.
func (ctx *Context) forgetBehaviorsFrom(attached int) {
	ctx.forgetBehaviorsBetween(attached, len(ctx.objectBehaviors))
}

// forgetBehaviorsBetween drops the behaviors attached from attached up to end,
// keeping those attached since, and the work queued for the dropped.
func (ctx *Context) forgetBehaviorsBetween(attached, end int) {
	if attached >= end || end > len(ctx.objectBehaviors) {
		return
	}
	ctx.forgetBehaviors(ctx.objectBehaviors[attached:end])
}

// forgetBehaviors detaches the given behaviors from their objects and from the
// context, wherever they stand among the behaviors attached.
func (ctx *Context) forgetBehaviors(behaviors []*ObjectBehavior) {
	if len(behaviors) == 0 {
		return
	}
	dropped := make(map[*ObjectBehavior]bool, len(behaviors))
	for _, behavior := range behaviors {
		dropped[behavior] = true
	}
	for behavior := range dropped {
		behavior.Object.behaviors = behaviorsExcept(behavior.Object.behaviors, dropped)
		behavior.leaveClock()
	}
	ctx.objectBehaviors = behaviorsExcept(ctx.objectBehaviors, dropped)
	ctx.pendingBehaviors = behaviorsExcept(ctx.pendingBehaviors, dropped)
	ctx.workChanged()
}

// failBehavior records a failure that ends the behavior for good, through the
// journal, so a snapshot restore or a rolled-back creation undoes the record.
func (ctx *Context) failBehavior(b *ObjectBehavior, err error) {
	prior := b.Err
	ctx.noteProbeUndo(func() { b.Err = prior })
	b.Err = err
	ctx.noteAdvanceFailure(b)
}

// endFailedPerformance records a failure recordsFailure admits, ending the life
// the performance's occurrence began — unless it failed before beginning — and
// the work it left paused, all through the journal so a restore undoes them.
func (ctx *Context) endFailedPerformance(b *ObjectBehavior, err error) {
	ctx.reachBehavior(b)
	ctx.failBehavior(b, err)
	var occurrence *Instance
	switch {
	case b.Action != nil:
		occurrence = b.Action.occurrence
	case b.State != nil:
		occurrence = b.State.occurrence
	}
	if occurrence != nil {
		if life := ctx.lives[occurrence.ID]; life.began != 0 {
			ctx.endPerformanceLife(occurrence)
		}
	}
	b.leaveClock()
}

// leaveClock releases the behavior's execution, ending the work it left paused
// and withdrawing it from the clock, so a behavior dropped from its object is never driven again.
func (b *ObjectBehavior) leaveClock() {
	switch {
	case b.State != nil:
		b.State.Release()
	case b.Action != nil:
		b.Action.Release()
	}
}

// behaviorsExcept returns the behaviors none of which is one being dropped.
func behaviorsExcept(behaviors []*ObjectBehavior, dropped map[*ObjectBehavior]bool) []*ObjectBehavior {
	kept := make([]*ObjectBehavior, 0, len(behaviors))
	for _, behavior := range behaviors {
		if !dropped[behavior] {
			kept = append(kept, behavior)
		}
	}
	return kept
}

// drainObjectBehaviors runs the attached behaviors until the objects are
// collectively quiescent: nothing left to start, and no behavior holding an
// event a sibling's send put in flight. Bounded by the event budget, so
// endlessly signalling objects report a typed error instead of spinning.
func (ctx *Context) drainObjectBehaviors() error {
	_, err := ctx.drainObjectBehaviorsUntil(nil, nil)
	return err
}

func (ctx *Context) drainObjectBehaviorsUntil(progress *dueProgress, halted func() bool) (bool, error) {
	for rounds := int64(0); ; rounds++ {
		if rounds >= ctx.maxStateEvents {
			return false, budgetExceeded(ErrStateEventLimitExceeded,
				fmt.Sprintf("%s: exceeded max events (%d rounds; raise %s to allow more), possible non-terminating exchange between objects",
					errBehaviorBudget, ctx.maxStateEvents, MaxStateEventsEnvVar), errBehaviorBudget)
		}
		behavior, ok := ctx.nextRunnableBehavior()
		if !ok {
			return false, ctx.successionCycle()
		}
		if err := ctx.runAttachedBehavior(behavior, progress); err != nil {
			return false, err
		}
		if halted != nil && halted() {
			return true, nil
		}
	}
}

func (ctx *Context) runAttachedBehavior(behavior *ObjectBehavior, progress *dueProgress) error {
	ctx.reachBehavior(behavior)
	if behavior.deferred != nil {
		if err := ctx.releaseDeferredBehavior(behavior); err != nil {
			return ctx.handleBehaviorRunError(behavior, err)
		}
		if behavior.Err != nil {
			return nil
		}
	}
	if ctx.trace != nil {
		ctx.trace.recordBehaviorRun(behavior.Kind.String(), behavior.Name, behavior.Object.ID)
	}
	var moved bool
	var waiter clockWaiter
	var err error
	if progress == nil {
		err = behavior.run()
	} else if behavior.State != nil {
		waiter = behavior.State
		moved, err = behavior.State.runDue(progress)
	} else if behavior.Action != nil {
		waiter = behavior.Action
		moved, err = behavior.Action.runDue(progress)
	} else {
		err = behavior.run()
	}
	if err = ctx.handleBehaviorRunError(behavior, err); err != nil {
		return err
	}
	if progress != nil && waiter != nil {
		if moved {
			progress.unsettle()
		} else {
			progress.settle(waiter)
		}
	}
	return nil
}

func (ctx *Context) handleBehaviorRunError(behavior *ObjectBehavior, err error) error {
	if err == nil || behavior == nil {
		return err
	}
	wrapped := fmt.Errorf("%s: %w", behavior.Describe(), err)
	if recordsFailure(behavior, err) {
		ctx.endFailedPerformance(behavior, wrapped)
		return nil
	}
	return wrapped
}

// nextRunnableBehavior returns the next behavior with work to do: one not yet
// started, else one holding an event delivered while suspended — unless it held
// work before the start began (holdDrivenWork), or was attached before the
// innermost run boundary, as what it does cannot be undone with the change under way.
func (ctx *Context) nextRunnableBehavior() (*ObjectBehavior, bool) {
	first, attached := 0, 0
	if n := len(ctx.runBoundaries); n > 0 {
		boundary := ctx.runBoundaries[n-1]
		first = min(boundary.pending, len(ctx.pendingBehaviors))
		attached = min(boundary.behaviors, len(ctx.objectBehaviors))
	}
	// A behavior ended before its first run (its object destroyed) has no run to take.
	for first < len(ctx.pendingBehaviors) {
		behavior := ctx.pendingBehaviors[first]
		ctx.pendingBehaviors = slices.Delete(ctx.pendingBehaviors, first, first+1)
		if !behavior.completed() {
			return behavior, true
		}
	}
	// A context a full scan found idle, unchanged since, holds no runnable behavior.
	if ctx.quiescent.holds(ctx) {
		return nil, false
	}
	if attached >= len(ctx.objectBehaviors) {
		// Every behavior pending is already held by a driver, or there are none.
		if attached == 0 && len(ctx.heldBehaviors) == 0 {
			ctx.quiescent = quiescence{at: ctx.work, writes: ctx.writes}
		}
		return nil, false
	}
	memo := &pendingMemo{}
	saved := ctx.polling
	ctx.polling = memo
	for _, behavior := range ctx.objectBehaviors[attached:] {
		if !ctx.heldBehaviors[behavior] && behavior.hasPendingWork() {
			ctx.polling = saved
			if saved != nil && memo.readsData {
				saved.readsData = true
			}
			return behavior, true
		}
	}
	ctx.polling = saved
	if saved != nil && memo.readsData {
		saved.readsData = true
	}
	if attached == 0 && len(ctx.heldBehaviors) == 0 {
		ctx.quiescent = quiescence{at: ctx.work, writes: ctx.writes, readsData: memo.readsData}
	}
	return nil, false
}

// hasPendingWork reports whether running the behavior again would advance it: a
// machine woken by an event due now, a signal in flight or a change condition a
// write raised, or an action whose awaited message a sibling has since sent. An event scheduled for a later time
// is not work materialization waits for, and an execution that reached its end
// takes no step whatever is left addressed to it.
func (b *ObjectBehavior) hasPendingWork() bool {
	if b.Err != nil {
		return false
	}
	if b.deferred != nil {
		return b.ctx != nil && !b.ctx.lifeEnded(b.Object) && b.ctx.deferredBehaviorReady(b)
	}
	switch {
	case b.State != nil:
		return !b.State.State().Ended() && (b.State.hasDueEvent() || b.State.HasPendingSignal() || b.State.hasPendingChange())
	case b.Action != nil:
		return !b.Action.State().Ended() && b.Action.HasPendingSignal()
	default:
		return false
	}
}

// attachClassifierBehavior builds the object's own executions of one behavior
// its type binds: a performed action declared [n] enacts n performances, each
// its own behavior answering to the same name on the object; [0] enacts none.
// On a per-performance failure the returned slice ends with the failed behavior.
func (ctx *Context) attachClassifierBehavior(inst *Instance, decl classifierBehaviorDecl) ([]*ObjectBehavior, error) {
	count, err := ctx.classifierPerformanceCount(decl)
	if err != nil {
		return nil, err
	}
	var behaviors []*ObjectBehavior
	for i := int64(0); i < count; i++ {
		behavior, err := ctx.attachOneClassifierBehavior(inst, decl, i)
		if behavior != nil {
			behaviors = append(behaviors, behavior)
		}
		if err != nil {
			return behaviors, err
		}
	}
	return behaviors, nil
}

// classifierPerformanceCount is the number of performances a behavior member
// enacts: one, unless a performed-action usage declares or inherits a
// multiplicity, which fixes the count it performs under.
func (ctx *Context) classifierPerformanceCount(decl classifierBehaviorDecl) (int64, error) {
	count := int64(1)
	if usage := decl.behavior.Decl; lower.IsPerformedActionUsage(usage) {
		graph, step := lower.DeclaredStep(usage, decl.member.OwnerScope)
		if graph.HasStepMultiplicityOf(step, ctx.Semantics()) {
			fixed, err := graph.StepCountOf(step, ctx.Semantics())
			if err != nil {
				return 0, fmt.Errorf("%w: %w", errActionStepMultiplicity, err)
			}
			count = fixed
		}
	}
	if count > ctx.maxActionSteps || count > int64(int(^uint(0)>>1)) {
		return 0, budgetExceeded(ErrActionStepLimitExceeded,
			fmt.Sprintf("execution exceeded max steps (%d steps; raise %s to allow more), possible infinite loop",
				ctx.maxActionSteps, MaxActionStepsEnvVar))
	}
	return count, nil
}

// attachOneClassifierBehavior builds the object's own execution of one behavior
// its type binds, seeded with the values the binding declaration supplies, and
// initializes it so its start is reported where every other behavior's is.
func (ctx *Context) attachOneClassifierBehavior(inst *Instance, decl classifierBehaviorDecl, occurrenceIndex int64) (*ObjectBehavior, error) {
	return ctx.attachClassifierBehaviorWith(inst, inst, decl, occurrenceIndex, func() (map[string]Value, error) {
		return ctx.classifierBehaviorArguments(inst, decl)
	})
}

// attachClassifierBehaviorWith is attachOneClassifierBehavior with the arguments
// supplied by arguments, evaluated once the binding is made, and performed by
// self, for a performance the object inst holds but another performs: an event
// occurrence holds the action its body states, which the lifeline object holding
// the event performs, its arguments bound on the interaction being run.
func (ctx *Context) attachClassifierBehaviorWith(inst, self *Instance, decl classifierBehaviorDecl, occurrenceIndex int64, arguments func() (map[string]Value, error)) (*ObjectBehavior, error) {
	behavior, occurrence, err := ctx.bindClassifierBehavior(inst, decl, occurrenceIndex)
	if err != nil {
		return nil, err
	}
	sym := behavior.Symbol

	args, err := arguments()
	if err != nil {
		return nil, err
	}

	switch decl.behavior.Kind {
	case lower.ExhibitedState:
		exec, err := newStateExecutorLowering(ctx, sym, ctx.exhibitedMachine(behavior), inst, occurrence)
		if err != nil {
			return nil, fmt.Errorf("exhibited state machine %s of %s: %w", decl.behavior.Name, SymbolText(inst.Type), err)
		}
		for name, value := range args {
			exec.ctx.writeBodyValue(exec.stateCells, exec.stateData, name, value)
		}
		if err := exec.initialize(); err != nil {
			// A machine that fails to start is returned with the error for a
			// type-bound start to record, its graph telling what it may write.
			exec.Release()
			behavior.State = exec
			return behavior, fmt.Errorf("exhibited state machine %s of %s: %w", decl.behavior.Name, SymbolText(inst.Type), err)
		}
		behavior.State = exec
	case lower.PerformedAction:
		var graph *lower.ActionGraph
		callee := behavior.callee()
		if decl.behavior.StatesBody && decl.behavior.NamesBehavior {
			graph = ctx.model.nodeFlow(decl.member)
			callee = sym
		}
		exec, err := newActionExecutorOfGraph(ctx, decl.member, callee, self, occurrence, graph)
		if err != nil {
			return nil, fmt.Errorf("performed action %s of %s: %w", decl.behavior.Name, SymbolText(inst.Type), err)
		}
		if len(args) > 0 {
			exec.SetInputs(args)
		}
		// An action stating no flow performs no step; the object still performs it,
		// completed at once, rather than failing to be created.
		begin := (*ActionExecutor).completeWithoutFlow
		if exec.hasFlow() {
			begin = (*ActionExecutor).initialize
		}
		if err := ctx.startAction(exec, begin); err != nil {
			// A performed action that fails to start is returned with the error
			// for a type-bound start to record; an explicit start fails it.
			behavior.Action = exec
			return behavior, fmt.Errorf("performed action %s of %s: %w", decl.behavior.Name, SymbolText(inst.Type), err)
		}
		behavior.Action = exec
	default:
		return nil, fmt.Errorf("%w: %s", errUnsupportedClassifierBehavior, decl.behavior.Kind)
	}
	return behavior, nil
}

// bindClassifierBehavior is the object's binding of one behavior its type declares,
// its execution still to be made, and the performance occurrence the binding holds.
func (ctx *Context) bindClassifierBehavior(inst *Instance, decl classifierBehaviorDecl, occurrenceIndex int64) (*ObjectBehavior, *Instance, error) {
	chain, err := ctx.classifierBehaviorChain(decl)
	if err != nil {
		return nil, nil, err
	}
	sym := chain[len(chain)-1]
	behavior := &ObjectBehavior{
		Name:        decl.behavior.Name,
		Kind:        decl.behavior.Kind,
		Symbol:      sym,
		Object:      inst,
		member:      decl.member,
		bindings:    chain,
		kinds:       ctx.behaviorKinds(chain),
		performance: occurrenceIndex,
		ctx:         ctx,
	}
	var occurrence *Instance
	switch decl.behavior.Kind {
	case lower.ExhibitedState:
		occurrence, err = ctx.performanceOccurrence(inst, decl, sym, errStatePerformanceOccurrence, 0)
	case lower.PerformedAction:
		occurrence, err = ctx.performanceOccurrence(inst, decl, sym, errActionPerformanceOccurrence, occurrenceIndex)
	default:
		return nil, nil, fmt.Errorf("%w: %s", errUnsupportedClassifierBehavior, decl.behavior.Kind)
	}
	if err != nil {
		return nil, nil, err
	}
	return behavior, occurrence, nil
}

// performanceOccurrence returns the performance occurrence the binding
// declaration holds: the object the exhibited or performed usage's feature
// names, materialized when the feature holds none yet. sentinel types the
// failures, telling an exhibited machine's from a performed action's.
func (ctx *Context) performanceOccurrence(
	inst *Instance,
	decl classifierBehaviorDecl,
	behavior *symbols.Symbol,
	sentinel error,
	occurrenceIndex int64,
) (*Instance, error) {
	name := decl.behavior.Name
	fv, ok := inst.FeatureValues[name]
	if !ok || fv.Feature == nil || fv.Feature.Symbol != decl.member {
		ok = false
		for candidate, value := range inst.FeatureValues {
			if value.Feature != nil && value.Feature.Symbol == decl.member {
				name, ok = candidate, true
				break
			}
		}
	}
	if !ok {
		return nil, fmt.Errorf("%w: object #%d has no feature for %s %s",
			sentinel, inst.ID, decl.behavior.Kind, decl.behavior.Name)
	}
	// A held occurrence is taken as it stands, so a destroyed object's binding still resolves.
	if fv.HeldValue().Kind == ValInvalid {
		var err error
		if fv, err = inst.GetFeatureValue(ctx, name); err != nil {
			return nil, fmt.Errorf("%w: materialize %s of object #%d: %w",
				sentinel, name, inst.ID, err)
		}
	}
	held := fv.HeldValue()
	var elements []Value
	switch held.Kind {
	case ValSequence:
		elements = append(elements, held.Sequence().Elements()...)
	case ValSet:
		elements = append(elements, held.Set().Elements()...)
	case ValInstance:
		elements = append(elements, held)
	}
	// A performed action declared [n] holds an occurrence per performance: this
	// performance materializes the one at its index when the feature holds
	// fewer, the feature listing every occurrence so far in index order. A held
	// value that is no occurrence at all is left to be reported below.
	materializable := held.Kind == ValInvalid || len(elements) > 0
	materialized := false
	for int64(len(elements)) <= occurrenceIndex && materializable {
		occurrence, err := ctx.materialize(behavior, 0, inst, name)
		if err != nil {
			return nil, fmt.Errorf("%w: materialize %s of object #%d: %w",
				sentinel, name, inst.ID, err)
		}
		elements = append(elements, Value{Kind: ValInstance, Instance: occurrence.ID})
		materialized = true
	}
	if materialized {
		ctx.noteProbeWrite(fv)
		endWrite := ctx.beginFeatureWrite(fv)
		before := ctx.beforeWrite(fv)
		if len(elements) == 1 {
			fv.Value = elements[0]
		} else {
			fv.Value = sequenceOf(elements)
		}
		fv.Materialized = true
		ctx.afterWrite(fv, before)
		endWrite()
	}
	if int64(len(elements)) > occurrenceIndex {
		held = elements[occurrenceIndex]
	}
	id, ok := held.Object()
	if !ok {
		return nil, fmt.Errorf("%w: %s of object #%d holds %s, not an occurrence",
			sentinel, name, inst.ID, fv.HeldValue().Kind)
	}
	occurrence, ok := ctx.Instance(id)
	if !ok {
		return nil, fmt.Errorf("%w: %s of object #%d names unknown object #%d",
			sentinel, name, inst.ID, id)
	}
	return occurrence, nil
}

// run advances the object's behavior until it is quiescent: an action until it
// completes or waits for a message, a machine until no event is due and no do
// action is runnable.
func (b *ObjectBehavior) run() error {
	switch {
	case b.State != nil:
		return b.State.RunToQuiescence()
	case b.Action != nil:
		if !b.Action.hasFlow() {
			return nil
		}
		return b.Action.RunToQuiescence()
	default:
		return fmt.Errorf("%w: %s has no execution", errUnsupportedClassifierBehavior, b.Name)
	}
}

// classifierBehaviorSymbol resolves the element holding the body a binding
// declaration runs: the declaration itself when it states one, otherwise what it
// names — the feature it refers to or the definition it is typed by.
func (ctx *Context) classifierBehaviorSymbol(decl classifierBehaviorDecl) (*symbols.Symbol, error) {
	chain, err := ctx.classifierBehaviorChain(decl)
	if err != nil {
		return nil, err
	}
	return chain[len(chain)-1], nil
}

// classifierBehaviorChain resolves the bindings from a binding declaration to the
// element holding the body it runs: the declaration first, then what each names in
// turn, ending at the one stating a body — or at a performed action or exhibited
// state naming no element, which is the body itself (SysML v2 §8.3.16–8.3.17).
func (ctx *Context) classifierBehaviorChain(decl classifierBehaviorDecl) ([]*symbols.Symbol, error) {
	sym := decl.member
	chain := []*symbols.Symbol{sym}
	for depth := 0; depth < maxBehaviorBindingDepth; depth++ {
		stated := sym == decl.member && decl.behavior.StatesBody
		if !stated && sym != decl.member {
			stated = statesBehaviorBody(sym)
		}
		if stated {
			return chain, nil
		}
		next := ctx.namedBehavior(sym)
		if next == nil || next == sym {
			if sym != decl.member {
				return chain, nil
			}
			// An exhibit/perform naming nothing is its own body: eventOccurrence is
			// the usage itself when there is no ownedReferenceSubsetting (§8.3.16).
			if !decl.behavior.NamesBehavior {
				return chain, nil
			}
			// A declaration naming nothing that holds a body is not executable:
			// the type binds a behavior no element states.
			return nil, fmt.Errorf("%w: %s %s of %s names no behavior body",
				errUnresolvedClassifierBehavior, decl.behavior.Kind, decl.behavior.Name, SymbolText(decl.member))
		}
		sym = next
		chain = append(chain, sym)
	}
	return nil, fmt.Errorf("%w: %s %s of %s names itself through %d bindings",
		errUnresolvedClassifierBehavior, decl.behavior.Kind, decl.behavior.Name, SymbolText(decl.member), maxBehaviorBindingDepth)
}

// namedBehavior reports the element a binding declaration names: what it
// reference-subsets, the type it states, or — for `exhibit m;`, whose name is
// the state usage declared elsewhere — that usage.
func (ctx *Context) namedBehavior(sym *symbols.Symbol) *symbols.Symbol {
	if ref := ctx.model.semantics.ReferencedFeature(sym); ref != nil {
		return ref
	}
	if through := ctx.subsettedBehavior(sym); through != nil {
		return through
	}
	if typ := ctx.extractType(sym); typ != nil {
		return typ
	}
	if sym.Named() && sym.OwnerScope != nil {
		if named, ok := ctx.lookupNameExcluding(sym.OwnerScope, sym.Name, sym); ok {
			return named
		}
	}
	return nil
}

// subsettedBehavior is the one action or state usage of the model sym subsets, whose
// performances sym's are (KerML 1.1 §7.3.4.3); nil for none, several, or a library one.
func (ctx *Context) subsettedBehavior(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil || !sym.Kind.IsFeature() {
		return nil
	}
	sem := ctx.model.semantics
	var found *symbols.Symbol
	for _, sup := range sem.DirectSupertypes(sym) {
		if sup.Kind.IsDefinition() || !(sup.Kind.IsAction() || sup.Kind == symbols.SymbolStateUsage) ||
			ctx.libraryDeclared(sup) || slices.Contains(sem.RedefinedFeatures(sym), sup) {
			continue
		}
		if found != nil {
			return nil
		}
		found = sup
	}
	return found
}

// callee is the behavior the binding declaration names, through which its body is
// performed: a usage whose members value the performance's parameters, else the body.
func (b *ObjectBehavior) callee() *symbols.Symbol {
	if len(b.bindings) > 1 {
		return b.bindings[1]
	}
	return b.Symbol
}

// exhibitedMachine is the declaration an exhibited machine is lowered from: the nearest
// binding that is a state usage stating content of its own, not a bare reference, else the body.
func (ctx *Context) exhibitedMachine(b *ObjectBehavior) *symbols.Symbol {
	for _, sym := range b.bindings {
		if sym == b.Symbol {
			break
		}
		if sym.Kind == symbols.SymbolStateUsage && ctx.model.semantics.ReferencedFeature(sym) == nil {
			return sym
		}
	}
	return b.Symbol
}

// classifierBehaviorArguments evaluates the arguments a behavior declaration binds,
// keyed by the parameter each binds, in the declaration's scope on inst.
func (ctx *Context) classifierBehaviorArguments(inst *Instance, decl classifierBehaviorDecl) (map[string]Value, error) {
	if len(decl.behavior.Arguments) == 0 {
		return nil, nil
	}
	scope := ctx.argumentScope(inst, decl)
	args := make(map[string]Value, len(decl.behavior.Arguments))
	for _, arg := range decl.behavior.Arguments {
		value, err := ctx.classifierBehaviorArgument(inst, decl, scope, arg)
		if err != nil {
			return nil, err
		}
		args[ctx.argumentParameter(scope, arg)] = value
	}
	return args, nil
}

// argumentScope is the scope a behavior declaration's arguments are evaluated in.
func (ctx *Context) argumentScope(inst *Instance, decl classifierBehaviorDecl) *symbols.Scope {
	if scope := DeclScope(decl.member); scope != nil {
		return scope
	}
	return DeclScope(inst.Type)
}

// classifierBehaviorArgument evaluates one argument of a behavior declaration on
// inst, as a step of its own: a calc usage it reads is not held past it.
func (ctx *Context) classifierBehaviorArgument(inst *Instance, decl classifierBehaviorDecl, scope *symbols.Scope, arg lower.Attribute) (Value, error) {
	ec := NewEvalContextIn(ctx, scope, inst)
	defer ec.beginStep()()
	// The scope of an argument is the instance's to say, so its id is the model's table's.
	exprs := ctx.model.exprs
	value, err := ec.reading(exprs).evalPayload(arg.InternedIn(exprs, scope))
	if err != nil {
		return Value{}, fmt.Errorf("%s %s of %s: bind %s: %w",
			decl.behavior.Kind, decl.behavior.Name, SymbolText(inst.Type), arg.Name, err)
	}
	return value, nil
}

// argumentParameter names the behavior parameter an argument binds: the feature
// its declaration redefines (`in <a> :>> x = 4` binds x), else its own name.
func (ctx *Context) argumentParameter(scope *symbols.Scope, arg lower.Attribute) string {
	for _, redefined := range ctx.model.semantics.RedefinedFeatures(memberSymbol(scope, arg.Node)) {
		if redefined.Named() {
			return redefined.Name
		}
	}
	return arg.Name
}

// actionBodyGraph selects the lowered flow a performance of action executes.
func (ctx *Context) actionBodyGraph(action *symbols.Symbol) (*symbols.Symbol, *lower.ActionGraph, error) {
	sym := action
	var fallback *lower.ActionGraph
	for depth := 0; depth < maxBehaviorBindingDepth; depth++ {
		graph, err := ctx.model.actionGraph(sym)
		if err != nil {
			return nil, nil, fmt.Errorf("lower action graph: %w", err)
		}
		if depth == 0 {
			fallback = graph
		}
		if len(graph.NodeIDs()) > 0 {
			return sym, graph, nil
		}
		next := ctx.namedBehavior(sym)
		if next == nil || next == sym || !next.Kind.IsAction() {
			return action, fallback, nil
		}
		sym = next
	}
	return action, fallback, nil
}

func statesBehaviorBody(sym *symbols.Symbol) bool {
	if sym == nil || sym.Decl == nil {
		return false
	}
	members, err := lower.BehaviorMembers(sym.Decl)
	if err != nil {
		return false
	}
	return lower.StatesBehaviorBody(members)
}

// assignPerformerFeature writes a value to the feature of that name of the
// object performing a behavior, and reports whether the object has one: a body
// that assigns a feature of its object writes that object, not shared data.
// The write is refused when the name does not resolve to that feature where the
// statement was written. written is the name the statement spelled, which name
// binds the feature of: a short name, or one a nearer declaration re-uses.
func assignPerformerFeature(ctx *Context, self *Instance, scope *symbols.Scope, name, written string, value Value) (bool, error) {
	if self == nil {
		err := ctx.needsPerformerFor(scope, written)
		return err != nil, err
	}
	if ctx.isClockTime(self, name) {
		return true, fmt.Errorf("assignment to %s: %w: object #%d (%s)", name, errClockNotAssignable, self.ID, SymbolText(self.Type))
	}
	if _, ok := self.FeatureValues[name]; !ok {
		return false, nil
	}
	if !namesPerformerFeature(ctx, self, scope, name) {
		return true, fmt.Errorf("write %s of object #%d: %w: %s is a feature of %s, which the body does not name: "+
			"pass it as a parameter, or write the body in the declaration that holds it",
			name, self.ID, errPerformerFeatureNotInScope, name, SymbolText(self.Type))
	}
	if err := self.SetFeatureValue(ctx, name, value); err != nil {
		return true, fmt.Errorf("write %s of object #%d: %w", name, self.ID, err)
	}
	ctx.noteObjectWrite(self, name, value)
	return true, nil
}

// needsPerformerFor refuses an untargeted write of an object type's feature when no
// object performs the behavior: the referent is the target's feature (SysML v2 §7.17.9).
func (ctx *Context) needsPerformerFor(scope *symbols.Scope, name string) error {
	if ctx == nil || ctx.model.resolver == nil || scope == nil {
		return nil
	}
	sym, ok := ctx.lookupName(scope, name)
	if !ok || sym == nil || !semantics.IsShapeFeature(sym) {
		return nil
	}
	owner := ctx.findOwnerType(sym)
	if owner == nil || !owner.Kind.IsObject() {
		return nil
	}
	return fmt.Errorf("assignment to %s: %w of %s: %s is a feature of it, and the behavior is performed on behalf of none",
		name, ErrNeedsObject, ctx.QualifiedName(owner), name)
}

// namesPerformerFeature reports whether name, resolved where the statement was
// written, denotes a feature of the object performing the behavior under any of
// its types: the performer is not a namespace the body's names are looked up in.
func namesPerformerFeature(ctx *Context, self *Instance, scope *symbols.Scope, name string) bool {
	if ctx == nil || ctx.model.resolver == nil || self == nil || scope == nil {
		return false
	}
	sym, ok := ctx.lookupName(scope, name)
	if !ok {
		return false
	}
	return performerHoldsFeature(ctx, self, sym)
}

// performerHoldsFeature reports whether a resolved feature is one the object
// performing the behavior holds under any of its types.
func performerHoldsFeature(ctx *Context, self *Instance, sym *symbols.Symbol) bool {
	if ctx == nil || self == nil || sym == nil {
		return false
	}
	for _, typ := range self.types() {
		if ctx.typeHoldsFeature(typ, sym) {
			return true
		}
	}
	return false
}

// typeHoldsFeature reports whether a feature symbol is one the type holds:
// declared by the type itself or by one of its supertypes.
func (ctx *Context) typeHoldsFeature(typeSym, feature *symbols.Symbol) bool {
	if typeSym == nil || feature == nil {
		return false
	}
	owner := ctx.findOwnerType(feature)
	if owner == nil {
		return false
	}
	// The owner and the type may be symbols of separate scope trees for one
	// declaration, so they are compared as elements, not as pointers.
	if symbols.SameElement(owner, typeSym) {
		return true
	}
	for _, super := range ctx.model.semantics.AllSupertypes(typeSym) {
		if symbols.SameElement(super, owner) {
			return true
		}
	}
	return false
}

// SymbolText names a symbol in diagnostics, falling back to its kind when it is
// anonymous.
func SymbolText(sym *symbols.Symbol) string {
	if sym == nil {
		return unknownText
	}
	if sym.Named() {
		return sym.Name
	}
	return sym.Kind.String()
}
