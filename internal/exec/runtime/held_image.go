package runtime

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// errImageIdentityTaken is the typed error for an image whose object's identity
// the destination context already holds an object under.
var errImageIdentityTaken = errors.New("identity already held by the destination context")

// errImageBindingTaken is the typed error for a declaration the image has denote an
// object of its own that already denotes another live object of the destination.
var errImageBindingTaken = errors.New("declaration already denotes an object of the destination context")

// errImageClock is the typed error for a destination clock that cannot stand at the
// instant the image was taken at: already past it, or with a wait due before it.
var errImageClock = errors.New("destination clock cannot stand at the image's instant")

// errImageBound is the typed error for execution state bound to the context that
// made it, which no image carries: an evaluation under way, or a frame of a calc.
var errImageBound = errors.New("execution state bound to its context")

// errImageRoot is the typed error for an object asked of an image that was not
// taken in the context of the object.
var errImageRoot = errors.New("object is not of the context imaged")

// HeldImageError reports what of an object kept an image from being taken or
// materialized: the object, and the typed reason.
type HeldImageError struct {
	ID   int64
	Type *symbols.Symbol
	What string
	Err  error
}

// Error names what was being done to the object and the reason it could not be.
func (e *HeldImageError) Error() string {
	if e.ID == 0 {
		return fmt.Sprintf("%s: %v", e.What, e.Err)
	}
	return fmt.Sprintf("%s of object #%d (%s): %v", e.What, e.ID, SymbolText(e.Type), e.Err)
}

// Unwrap exposes the typed reason.
func (e *HeldImageError) Unwrap() error { return e.Err }

// HeldImage is a closure of held objects by value — objects, lifetimes, executions, messages
// in flight — that materializes into other contexts under the same identities (see Image).
type HeldImage struct {
	roots   []int64
	objects []imagedObject // in the creation order of the context imaged
	// held holds the identity of every object imaged.
	held map[int64]bool

	activations, runs int64
	clock             float64
	// choiceSerial is the last choice serial the context imaged had drawn.
	choiceSerial int64

	occurrences      map[*symbols.Symbol][]int64
	usageOccurrences map[calcUsageKey]int64
	occurrenceTails  map[*symbols.Symbol]*requiredMembers
	metadataObjects  map[metadataAnnotation]int64
	variantObjects   map[variantObject]int64
	selectedVariants map[variantSelection]string

	runStates []imagedRun
	clockRun  int              // index into runStates, -1 for none
	behaviors []imagedBehavior // in the attachment order of the context imaged
	messages  []Message
	// What the run recorded of the held objects: shots, fired successions, transfers.
	shots       map[int64]occurrenceShots
	startValues map[int64]map[string]Value
	fired       map[int64][]int64
	transfers   []transferRecord
}

// imagedObject is one object by value: its identity, types, owner, lifetime,
// feature values and connector ends.
type imagedObject struct {
	id           int64
	typ          *symbols.Symbol
	classifiers  []*symbols.Symbol
	explicit     bool
	performed    bool
	owner        int64
	ownerFeature string
	life         life
	features     []imagedFeature
	ends         []ConnectorEnd
	anonymous    []int64
	keptAnon     []keptAnonymous
	keptConn     []keptConnector
	nested       []pendingRedefinition
	runs         []imagedOwnedRun
}

// imagedFeature is one feature value by value, with every name the object reads it under.
// shared lists what the shape's derivation of a declared value read, when on record,
// and owed marks one taken from the shape before materializing all of that.
type imagedFeature struct {
	names          []string
	feature        EffectiveFeature
	value, values  Value
	materialized   bool
	written        bool
	bindingDerived bool
	assumed        bool
	intrinsic      bool
	shared         [][]string
	owed           bool
	dependents     []imagedFeatureRef
	reads          []imagedFeatureRef
	readsLives     bool // derived from the lives: which objects there are, and when each began and ended
}

// imagedFeatureRef names a feature value of the image: an object's, by position.
type imagedFeatureRef struct {
	object int64
	index  int
}

// keptConnector is the identity a named connector's object had before a carry-over.
type keptConnector struct {
	feature int
	id      int64
}

// keptIDs are the identities set aside for the object's connectors not materialized yet.
func (obj imagedObject) keptIDs() []int64 {
	ids := make([]int64, 0, len(obj.keptAnon)+len(obj.keptConn))
	for _, kept := range obj.keptAnon {
		ids = append(ids, kept.id)
	}
	for _, kept := range obj.keptConn {
		ids = append(ids, kept.id)
	}
	return ids
}

// imagedRun is one run's bookkeeping by value: what it spent and noted, the policy its
// choices draw under, the generator's position where that policy is seeded, and the
// modeled stream's position where the run draws its own randomness from a seed.
type imagedRun struct {
	steps, elements int64
	notes           []RunNote
	marks           orderMarks
	scheduled       bool
	policy          SchedulePolicy
	generator       *rand.PCG
	modeled         *rand.PCG
}

// Holds reports whether the image holds an object under id.
func (img *HeldImage) Holds(id int64) bool { return img.held[id] }

// Image takes the objects and everything they hold, own or name by value. It refuses, in a
// HeldImageError, a destroyed root (errOccurrenceDestroyed), ErrSnapshotMidRun,
// ErrSnapshotPausedBody, notPortableError and errImageBound.
func (ctx *Context) Image(objects ...*Instance) (*HeldImage, error) {
	if ctx.midRun() {
		return nil, ErrSnapshotMidRun
	}
	img := &HeldImage{
		held:             make(map[int64]bool),
		activations:      ctx.activations,
		runs:             ctx.runs,
		clock:            ctx.clock.now,
		choiceSerial:     ctx.choiceSerials.last.Load(),
		occurrences:      make(map[*symbols.Symbol][]int64),
		usageOccurrences: make(map[calcUsageKey]int64),
		occurrenceTails:  make(map[*symbols.Symbol]*requiredMembers),
		metadataObjects:  make(map[metadataAnnotation]int64),
		variantObjects:   make(map[variantObject]int64),
		selectedVariants: make(map[variantSelection]string),
		clockRun:         -1,
	}
	t := &imaging{ctx: ctx, img: img, runs: make(map[*runState]int), declared: make(map[*symbols.Symbol]bool)}
	for _, inst := range objects {
		if inst == nil {
			continue
		}
		if held, ok := ctx.instances[inst.ID]; !ok || held != inst {
			return nil, &HeldImageError{ID: inst.ID, Type: inst.Type, What: "image", Err: errImageRoot}
		}
		if l, ok := ctx.lives[inst.ID]; ok && l.destroyed {
			return nil, &HeldImageError{ID: inst.ID, Type: inst.Type, What: "image", Err: fmt.Errorf("%w at %d", errOccurrenceDestroyed, l.ended)}
		}
		if !slices.Contains(img.roots, inst.ID) {
			img.roots = append(img.roots, inst.ID)
		}
		t.reach(inst.ID)
	}
	if err := t.close(); err != nil {
		return nil, err
	}
	return img, nil
}

// midRun reports a context inside a step: a run, action or calc on the stack, a
// body paused there, or a probe under way.
func (ctx *Context) midRun() bool {
	return ctx.runDepth > 0 || ctx.actionDepth > 0 || ctx.calcDepth > 0 || ctx.body != nil || ctx.probes > 0
}

// imaging takes an image: the closure under way, and the runs taken so far.
type imaging struct {
	ctx   *Context
	img   *HeldImage
	queue []int64
	runs  map[*runState]int
	// declared are the types and behaviors of the objects reached: a usage declared
	// under one denotes an occurrence of the held graph's own.
	declared map[*symbols.Symbol]bool
	// open is set once the messages open to any consumer were reached.
	open bool
}

// reach adds an object to the closure, once.
func (t *imaging) reach(id int64) {
	if id == 0 || t.img.held[id] {
		return
	}
	t.img.held[id] = true
	t.queue = append(t.queue, id)
}

// bring is the Bring that records every object a value names as reached, so the
// closure grows to what the imaged values name.
func (t *imaging) bring(id int64) (*Instance, error) {
	inst, ok := t.ctx.instances[id]
	if !ok {
		return nil, fmt.Errorf("%w: object #%d", errImageRoot, id)
	}
	t.reach(id)
	return inst, nil
}

// value checks that v carries, recording the objects it names.
func (t *imaging) value(v Value) error {
	_, err := t.ctx.Carry(v, t.bring)
	return err
}

// values checks that every value carries.
func (t *imaging) values(vals map[string]Value) error {
	for _, v := range vals {
		if err := t.value(v); err != nil {
			return err
		}
	}
	return nil
}

// close takes the closure to a fixpoint: every object reached, its owner, what its
// values name, its behaviors' executions, the occurrences of usages declared under
// its types and behaviors, the messages bound for it and, where an execution of
// the closure could take one, the messages open to any consumer.
func (t *imaging) close() error {
	ctx := t.ctx
	for len(t.queue) > 0 || !t.open {
		if len(t.queue) == 0 {
			if err := t.widen(); err != nil {
				return err
			}
			continue
		}
		id := t.queue[0]
		t.queue = t.queue[1:]
		inst := ctx.instances[id]
		if err := t.object(inst); err != nil {
			return &HeldImageError{ID: inst.ID, Type: inst.Type, What: "image", Err: err}
		}
		if err := t.messagesTo(inst); err != nil {
			return &HeldImageError{ID: inst.ID, Type: inst.Type, What: "image messages", Err: err}
		}
	}
	t.finish()
	return nil
}

// widen reaches the occurrences declared under what is held once the queue
// drains; when none are new it opens the image, taking the bus's open messages.
func (t *imaging) widen() error {
	ctx := t.ctx
	for key, id := range ctx.usageOccurrences {
		if _, live := ctx.instances[id]; live && t.img.held[key.instance] {
			t.reach(id)
		}
	}
	for sym, ids := range ctx.occurrences {
		if !t.declaredUnderHeld(sym) {
			continue
		}
		for _, id := range ids {
			if _, live := ctx.instances[id]; live {
				t.reach(id)
			}
		}
		if r := ctx.occurrenceTail(sym); r != nil {
			for _, inst := range ctx.madeRequired(r) {
				t.reach(inst.ID)
			}
		}
	}
	if len(t.queue) > 0 || t.open {
		return nil
	}
	t.open = true
	if !t.carriesBus() {
		return nil
	}
	for _, msg := range ctx.messages {
		if msg.Object == 0 {
			if err := t.message(msg); err != nil {
				return &HeldImageError{What: "image messages", Err: err}
			}
		}
	}
	return nil
}

// declaredUnderHeld reports a usage declared under a type or behavior of an object
// reached, whose occurrence is the held graph's own.
func (t *imaging) declaredUnderHeld(sym *symbols.Symbol) bool {
	for scope := sym.OwnerScope; scope != nil; scope = scope.Parent() {
		if owner := scope.Owner(); owner != nil && t.declared[owner] {
			return true
		}
	}
	return false
}

// object takes one object's state, its behaviors' included, reaching what it names.
func (t *imaging) object(inst *Instance) error {
	ctx := t.ctx
	if inst.owner != nil {
		t.reach(inst.owner.ID)
	}
	t.declared[inst.Type] = true
	for _, classifier := range inst.classifiers {
		t.declared[classifier] = true
	}
	obj := imagedObject{
		id: inst.ID, typ: inst.Type, classifiers: slices.Clone(inst.classifiers),
		explicit: inst.explicit, performed: inst.performed, ownerFeature: inst.ownerFeature,
		life:      ctx.lives[inst.ID],
		ends:      slices.Clone(inst.Ends),
		anonymous: slices.Clone(inst.anonymous),
		keptAnon:  slices.Clone(inst.keptAnonymous),
		nested:    clonePendingRedefinitions(inst.nested),
	}
	if inst.owner != nil {
		obj.owner = inst.owner.ID
	}
	for i := range obj.ends {
		if err := t.value(obj.ends[i].Value); err != nil {
			return fmt.Errorf("connector end %s: %w", obj.ends[i].Name, err)
		}
	}
	for _, id := range obj.anonymous {
		t.reach(id)
	}
	t.reachRecorded(inst)
	if err := t.values(t.ctx.startValues[inst.ID]); err != nil {
		return fmt.Errorf("object #%d start values: %w", inst.ID, err)
	}
	owed := make(map[*FeatureValue]*sharedDefault, len(inst.owed))
	for _, o := range inst.owed {
		owed[o.fv] = o.shared
	}
	index := make(map[*FeatureValue]int)
	for _, name := range slices.Sorted(maps.Keys(inst.FeatureValues)) {
		fv := inst.FeatureValues[name]
		if at, ok := index[fv]; ok {
			obj.features[at].names = append(obj.features[at].names, name)
			continue
		}
		if fv.changing {
			return fmt.Errorf("%w: feature %s is being written", errImageBound, name)
		}
		if err := t.value(fv.Value); err != nil {
			return fmt.Errorf("feature %s: %w", name, err)
		}
		if err := t.value(fv.Values); err != nil {
			return fmt.Errorf("feature %s: %w", name, err)
		}
		index[fv] = len(obj.features)
		f := imagedFeature{
			names: []string{name}, value: fv.Value, values: fv.Values,
			materialized: fv.Materialized, written: fv.Written, bindingDerived: fv.BindingDerived,
			assumed: fv.Assumed, intrinsic: fv.intrinsic,
		}
		if fv.Feature != nil {
			f.feature = *fv.Feature
		}
		if o, ok := owed[fv]; ok && fv.declared() {
			f.shared, f.owed = o.paths, true
		} else if fv.declared() && len(fv.reads) != 0 {
			if shared, ok := ctx.sharedRecordOf(inst, fv); ok {
				f.shared = shared.paths
			}
		}
		obj.features = append(obj.features, f)
	}
	for fv, ids := range inst.keptConnectors {
		if at, ok := index[fv]; ok {
			for _, id := range ids {
				obj.keptConn = append(obj.keptConn, keptConnector{feature: at, id: id})
			}
		}
	}
	slices.SortStableFunc(obj.keptConn, func(a, b keptConnector) int { return a.feature - b.feature })
	runs, err := t.ownedRuns(inst)
	if err != nil {
		return err
	}
	obj.runs = runs
	t.img.objects = append(t.img.objects, obj)
	for _, b := range inst.behaviors {
		if err := t.behavior(b); err != nil {
			return fmt.Errorf("%s %s: %w", b.Kind, b.Name, err)
		}
	}
	return nil
}

// messagesTo takes the messages in flight bound for the object, reaching what they name.
func (t *imaging) messagesTo(inst *Instance) error {
	for _, msg := range t.ctx.messages {
		if msg.Object != inst.ID {
			continue
		}
		if err := t.message(msg); err != nil {
			return err
		}
	}
	return nil
}

// carriesBus reports whether the image carries the messages open to any consumer:
// only an execution of the closure could take one, so a closure without any does not.
func (t *imaging) carriesBus() bool {
	return len(t.img.behaviors) > 0
}

// message checks that a message carries, reaching the objects it names; one the
// context does not hold is errImageRoot.
func (t *imaging) message(msg Message) error {
	for _, id := range []int64{msg.EventObject, msg.PortID, msg.Transfer} {
		if id == 0 {
			continue
		}
		if _, err := t.bring(id); err != nil {
			return fmt.Errorf("signal %s: %w", msg.SignalType, err)
		}
	}
	if err := t.values(msg.Payload); err != nil {
		return fmt.Errorf("signal %s: %w", msg.SignalType, err)
	}
	if msg.Value != nil {
		if err := t.value(*msg.Value); err != nil {
			return fmt.Errorf("signal %s: %w", msg.SignalType, err)
		}
	}
	return nil
}

// run takes a run's bookkeeping once, however many executors share it, and
// answers its position; -1 for none.
func (t *imaging) run(state *runState) (int, error) {
	if state == nil {
		return -1, nil
	}
	if at, ok := t.runs[state]; ok {
		return at, nil
	}
	if len(state.calcUsageRuns) > 0 {
		return 0, fmt.Errorf("%w: calc usage evaluations open", ErrSnapshotMidRun)
	}
	run := imagedRun{steps: state.steps, elements: state.elements, notes: slices.Clone(state.notes), marks: state.marks.clone()}
	if s := state.scheduler; s != nil {
		if s.explore != nil {
			return 0, fmt.Errorf("%w: an exploration of the schedule under way", errImageBound)
		}
		if s.replay != nil {
			return 0, fmt.Errorf("%w: a witness being followed", errImageBound)
		}
		run.scheduled, run.policy = true, s.policy
		if s.pcg != nil {
			generator := *s.pcg
			run.generator = &generator
		}
		if s.modeled.seeded() {
			modeled := *s.modeled.pcg
			run.modeled = &modeled
		}
	}
	at := len(t.img.runStates)
	t.runs[state] = at
	t.img.runStates = append(t.img.runStates, run)
	return at, nil
}

// finish takes what the context derives for the closure once it is complete: the
// feature-value edges within it, the derived objects it holds and the run driving the clock.
func (t *imaging) finish() {
	ctx := t.ctx
	img := t.img
	created := make(map[int64]int, len(ctx.created))
	for i, id := range ctx.created {
		created[id] = i
	}
	slices.SortFunc(img.objects, func(a, b imagedObject) int { return created[a.id] - created[b.id] })
	t.finishFeatureEdges()
	t.finishOccurrences()
	for key, id := range ctx.metadataObjects {
		if img.held[id] {
			img.metadataObjects[key] = id
		}
	}
	for key, id := range ctx.variantObjects {
		if img.held[id] && img.held[key.owner] {
			img.variantObjects[key] = id
		}
	}
	for key, variant := range ctx.selectedVariants {
		if img.held[key.owner] {
			img.selectedVariants[key] = variant
		}
	}
	if at, ok := t.runs[ctx.clockRun.state]; ok {
		img.clockRun = at
	}
	slices.SortStableFunc(img.behaviors, func(a, b imagedBehavior) int { return a.attached - b.attached })
	for _, msg := range ctx.messages {
		if (msg.Object == 0 && t.carriesBus()) || img.held[msg.Object] {
			img.messages = append(img.messages, msg)
		}
	}
	img.shots, img.fired = make(map[int64]occurrenceShots), make(map[int64][]int64)
	for id, shots := range ctx.shots {
		if img.held[id] {
			img.shots[id] = shots
		}
	}
	img.startValues = make(map[int64]map[string]Value)
	for id, values := range ctx.startValues {
		if img.held[id] {
			img.startValues[id] = maps.Clone(values)
		}
	}
	for id, predecessors := range ctx.fired {
		if img.held[id] {
			img.fired[id] = slices.Clone(predecessors)
		}
	}
	for _, record := range ctx.transfers {
		if img.held[record.id] {
			img.transfers = append(img.transfers, record)
		}
	}
}

// reachRecorded reaches inst's shots, the performances fired successions join it
// to, and the transfers it is an end of or is, with their ends and payload.
func (t *imaging) reachRecorded(inst *Instance) {
	ctx := t.ctx
	shots := ctx.shots[inst.ID]
	t.reach(shots.start)
	t.reach(shots.end)
	for _, id := range ctx.fired[inst.ID] {
		t.reach(id)
	}
	for _, record := range ctx.transfers {
		if record.id != inst.ID && !slices.Contains(record.sources, inst.ID) && !slices.Contains(record.targets, inst.ID) {
			continue
		}
		t.reach(record.id)
		for _, id := range append(append(nonzeroIDs(record.source, record.target), record.sources...), record.targets...) {
			t.reach(id)
		}
		for _, elem := range elementsOf(record.payload) {
			if elem.Kind == ValInstance {
				t.reach(elem.Instance)
			}
		}
	}
}

// finishFeatureEdges maps each imaged feature's dependency and read edges onto the image.
func (t *imaging) finishFeatureEdges() {
	ctx, img := t.ctx, t.img
	for i := range img.objects {
		inst := ctx.instances[img.objects[i].id]
		for j := range img.objects[i].features {
			fv := inst.FeatureValues[img.objects[i].features[j].names[0]]
			img.objects[i].features[j].dependents = t.edges(fv.dependents)
			img.objects[i].features[j].reads = t.edges(fv.reads)
			img.objects[i].features[j].readsLives = slices.Contains(fv.reads, &ctx.lifetimes)
		}
	}
}

// finishOccurrences carries the occurrences held whole by the image.
func (t *imaging) finishOccurrences() {
	ctx, img := t.ctx, t.img
	// The occurrence a usage is on a held object goes with that object.
	for key, id := range ctx.usageOccurrences {
		if img.held[key.instance] && img.held[id] {
			img.usageOccurrences[key] = id
		}
	}
	// A usage's occurrences are imaged whole: an image holding some of them holds none.
	for sym, ids := range ctx.occurrences {
		if !slices.ContainsFunc(ids, func(id int64) bool { return !img.held[id] }) {
			img.occurrences[sym] = ids
			if r := ctx.occurrenceTail(sym); r != nil &&
				!slices.ContainsFunc(ctx.madeRequired(r), func(inst *Instance) bool { return !img.held[inst.ID] }) {
				img.occurrenceTails[sym] = r
			}
		}
	}
}

// edges names, of the feature values given, those the image holds.
func (t *imaging) edges(fvs []*FeatureValue) []imagedFeatureRef {
	var refs []imagedFeatureRef
	for _, fv := range fvs {
		if ref, ok := t.locate(fv); ok {
			refs = append(refs, ref)
		}
	}
	return refs
}

// locate finds a feature value among the imaged objects' by identity.
func (t *imaging) locate(fv *FeatureValue) (imagedFeatureRef, bool) {
	for _, obj := range t.img.objects {
		inst := t.ctx.instances[obj.id]
		for j, f := range obj.features {
			if inst.FeatureValues[f.names[0]] == fv {
				return imagedFeatureRef{object: obj.id, index: j}, true
			}
		}
	}
	return imagedFeatureRef{}, false
}

// Materialize gives dst objects of its own for the image under the same identities, advancing
// dst's sequence past them and past the identities set aside for connectors not materialized
// yet; errImageIdentityTaken and errImageClock refuse, leaving dst as it was.
func (img *HeldImage) Materialize(dst *Context) error {
	if dst.midRun() {
		return ErrSnapshotMidRun
	}
	held := dst.heldIdentities()
	for _, obj := range img.objects {
		if held[obj.id] {
			return &HeldImageError{ID: obj.id, Type: obj.typ, What: "materialize", Err: errImageIdentityTaken}
		}
		for _, id := range obj.keptIDs() {
			if held[id] {
				return &HeldImageError{ID: obj.id, Type: obj.typ, What: "materialize", Err: fmt.Errorf("%w: connector #%d set aside", errImageIdentityTaken, id)}
			}
		}
	}
	if err := img.bindingsFree(dst); err != nil {
		return err
	}
	if err := img.clockFree(dst); err != nil {
		return err
	}
	m := &materializing{
		dst: dst, img: img, made: make(map[int64]*Instance, len(img.objects)),
		nextMessageSerial: dst.messageSerial, messageSerials: make(map[uint64]uint64),
	}
	mark := dst.materializeMark()
	if err := m.run(); err != nil {
		mark.rollBack(dst)
		m.unrecord()
		return err
	}
	return nil
}

// clockFree refuses a destination whose clock is past the image's instant or has a wait
// due before it, already due or not: the clock reaches an instant by running what is due on the way.
func (img *HeldImage) clockFree(dst *Context) error {
	if dst.clock.now > img.clock {
		return fmt.Errorf("%w: at t=%v, image at t=%v", errImageClock, dst.clock.now, img.clock)
	}
	if waits := dst.clock.armed(); len(waits) > 0 && waits[0].Due < img.clock {
		return fmt.Errorf("%w: %s of %s is due at t=%v, before the image's t=%v",
			errImageClock, waits[0].What(), waits[0].Holder(), waits[0].Due, img.clock)
	}
	return nil
}

// bindingsFree refuses a destination where a usage or annotation the image has denote an
// object of its own already denotes another live object: the two would disagree on what
// the declaration denotes. Variant bindings are keyed by their owner's identity, which the
// identity preflight settles.
func (img *HeldImage) bindingsFree(dst *Context) error {
	var err *HeldImageError
	refuse := func(id int64, reason error) {
		if err == nil || id < err.ID {
			obj := img.objects[slices.IndexFunc(img.objects, func(o imagedObject) bool { return o.id == id })]
			err = &HeldImageError{ID: id, Type: obj.typ, What: "materialize", Err: reason}
		}
	}
	for sym, ids := range img.occurrences {
		priors, ok := dst.occurrences[sym]
		if !ok || slices.Equal(priors, ids) {
			continue
		}
		for _, prior := range priors {
			if dst.holds(prior) {
				refuse(ids[0], fmt.Errorf("%w: usage %s denotes #%d", errImageBindingTaken, dst.QualifiedName(sym), prior))
				break
			}
		}
	}
	for key, id := range img.usageOccurrences {
		if prior, ok := dst.usageOccurrences[key]; ok && prior != id && dst.holds(prior) {
			refuse(id, fmt.Errorf("%w: usage %s on #%d denotes #%d", errImageBindingTaken, dst.QualifiedName(key.sym), key.instance, prior))
		}
	}
	for key, id := range img.metadataObjects {
		if prior, ok := dst.metadataObjects[key]; ok && prior != id && dst.holds(prior) {
			refuse(id, fmt.Errorf("%w: annotation %d of %s denotes #%d", errImageBindingTaken, key.index, dst.QualifiedName(key.element), prior))
		}
	}
	if err == nil {
		return nil
	}
	return err
}

// holds reports whether ctx holds an object under id.
func (ctx *Context) holds(id int64) bool {
	_, ok := ctx.instances[id]
	return ok
}

// materializeMark is what a materialization changes of dst besides the objects it
// makes and the behaviors it attaches, as it stood before, so a failed one is undone whole.
type materializeMark struct {
	created, attached int
	nextID, tookHigh  int64
	ids               *idSequence
	activations, runs int64
	clock             float64
	clockRun          *runState
	readLives         []*FeatureValue
	required          []*requiredMembers
}

func (ctx *Context) materializeMark() materializeMark {
	return materializeMark{
		created: len(ctx.created), attached: len(ctx.objectBehaviors),
		nextID: ctx.ids.next, tookHigh: ctx.took.high, ids: ctx.ids,
		activations: ctx.activations, runs: ctx.runs,
		clock: ctx.clock.now, clockRun: ctx.clockRun.state,
		readLives: slices.Clone(ctx.lifetimes.dependents),
		required:  slices.Clone(ctx.required),
	}
}

// rollBack puts ctx as the mark found it: the objects made and behaviors attached since
// are dropped with what named them, and the identities taken are handed out again.
func (mark materializeMark) rollBack(ctx *Context) {
	ctx.forgetBehaviorsFrom(mark.attached)
	ctx.abandonInstancesSince(mark.created)
	ctx.required = mark.required
	ctx.took.high = mark.tookHigh
	if ctx.ids == mark.ids {
		ctx.ids.release(ctx, mark.nextID)
	}
	ctx.activations, ctx.runs = mark.activations, mark.runs
	ctx.setClock(mark.clock)
	ctx.clockRun.state = mark.clockRun
	ctx.lifetimes.dependents = mark.readLives
}

// materializing builds one context's objects for an image.
type materializing struct {
	dst               *Context
	img               *HeldImage
	made              map[int64]*Instance
	runs              []*runState
	recorded          []sharedKey
	nextMessageSerial uint64
	messageSerials    map[uint64]uint64
}

// bring answers the object made here for an imaged identity.
func (m *materializing) bring(id int64) (*Instance, error) {
	inst, ok := m.made[id]
	if !ok {
		return nil, fmt.Errorf("%w: object #%d", errImageRoot, id)
	}
	return inst, nil
}

// value is v as a value of dst.
func (m *materializing) value(v Value) (Value, error) {
	return m.dst.Carry(v, m.bring)
}

// values is every value of the map as a value of dst, in a map of dst's own.
func (m *materializing) values(vals map[string]Value) (map[string]Value, error) {
	if vals == nil {
		return nil, nil
	}
	out := make(map[string]Value, len(vals))
	for name, v := range vals {
		carried, err := m.value(v)
		if err != nil {
			return nil, err
		}
		out[name] = carried
	}
	return out, nil
}

func (m *materializing) run() error {
	dst, img := m.dst, m.img
	for _, obj := range img.objects {
		inst := &Instance{
			ID: obj.id, Type: obj.typ, classifiers: slices.Clone(obj.classifiers),
			FeatureValues: make(map[string]*FeatureValue, len(obj.features)),
			explicit:      obj.explicit, performed: obj.performed, ownerFeature: obj.ownerFeature,
			anonymous:     slices.Clone(obj.anonymous),
			keptAnonymous: slices.Clone(obj.keptAnon),
			nested:        clonePendingRedefinitions(obj.nested),
		}
		dst.registerInstance(inst)
		dst.claimID(obj.id)
		for _, id := range obj.keptIDs() {
			dst.claimID(id)
		}
		m.made[obj.id] = inst
	}
	for _, obj := range img.objects {
		if err := m.object(obj); err != nil {
			return &HeldImageError{ID: obj.id, Type: obj.typ, What: "materialize", Err: err}
		}
	}
	for _, obj := range img.objects {
		m.edges(obj)
		m.records(obj)
	}
	if err := m.recordedOccurrences(); err != nil {
		return err
	}
	// The objects made are lives of dst: what derived from the lives, imaged or dst's own, derives again.
	dst.livesChanged()
	dst.activations = max(dst.activations, img.activations)
	dst.runs = max(dst.runs, img.runs)
	// The runs made keep the serials they stood on: dst draws above them.
	dst.choiceSerials.atLeast(img.choiceSerial)
	dst.setClock(img.clock)
	for _, run := range img.runStates {
		m.runs = append(m.runs, m.runState(run))
	}
	if img.clockRun >= 0 {
		dst.clockRun.state = m.runs[img.clockRun]
	}
	for _, b := range img.behaviors {
		if err := m.behavior(b); err != nil {
			return &HeldImageError{ID: b.object, Type: m.made[b.object].Type, What: fmt.Sprintf("materialize %s %s", b.kind, b.name), Err: err}
		}
	}
	for _, obj := range img.objects {
		if err := m.ownedRuns(obj); err != nil {
			return &HeldImageError{ID: obj.id, Type: obj.typ, What: "materialize the runs", Err: err}
		}
	}
	messages := make([]Message, 0, len(img.messages))
	for _, msg := range img.messages {
		carried, err := m.message(msg)
		if err != nil {
			return &HeldImageError{ID: msg.Object, What: "materialize messages", Err: err}
		}
		messages = append(messages, carried)
	}
	tails := make(map[*symbols.Symbol]*requiredMembers, len(img.occurrenceTails))
	for sym, r := range img.occurrenceTails {
		keep := make(map[int64]bool)
		for id := range m.made {
			keep[id] = r.holds(id)
		}
		carried, err := dst.carriedRequired(r, r.typ, keep)
		if err != nil {
			return &HeldImageError{What: "materialize the members " + SymbolText(sym) + " denotes", Err: err}
		}
		tails[sym] = carried
	}
	// Nothing below fails: what names the objects made is installed once they all stand.
	dst.messages = append(dst.messages, messages...)
	dst.messageSerial = m.nextMessageSerial
	dst.bus.posts += uint64(len(messages))
	dst.workChanged()
	for sym, ids := range img.occurrences {
		dst.occurrences[sym] = slices.Clone(ids)
	}
	for key, id := range img.usageOccurrences {
		dst.usageOccurrences[key] = id
	}
	for sym, r := range tails {
		dst.recordOccurrenceTail(sym, r)
	}
	for key, id := range img.metadataObjects {
		dst.metadataObjects[key] = id
	}
	for key, id := range img.variantObjects {
		dst.variantObjects[key] = id
	}
	for key, variant := range img.selectedVariants {
		dst.selectedVariants[key] = variant
	}
	return nil
}

// object fills one object made: its owner, lifetime, feature values and ends.
func (m *materializing) object(obj imagedObject) error {
	dst := m.dst
	inst := m.made[obj.id]
	if obj.owner != 0 {
		inst.owner = m.made[obj.owner]
	}
	dst.lives[obj.id] = obj.life
	for _, f := range obj.features {
		fv := &FeatureValue{
			Feature:      m.feature(inst, f.feature),
			Materialized: f.materialized, Written: f.written, BindingDerived: f.bindingDerived,
			Assumed: f.assumed, intrinsic: f.intrinsic,
		}
		var err error
		if fv.Value, err = m.value(f.value); err != nil {
			return fmt.Errorf("feature %s: %w", f.names[0], err)
		}
		if fv.Values, err = m.value(f.values); err != nil {
			return fmt.Errorf("feature %s: %w", f.names[0], err)
		}
		for _, name := range f.names {
			inst.FeatureValues[name] = fv
		}
		dst.indexFeatureSlot(inst, fv)
	}
	for _, kept := range obj.keptConn {
		inst.keepConnector(inst.FeatureValues[obj.features[kept.feature].names[0]], kept.id)
	}
	if obj.ends != nil {
		inst.Ends = make([]ConnectorEnd, len(obj.ends))
		for i, end := range obj.ends {
			v, err := m.value(end.Value)
			if err != nil {
				return fmt.Errorf("connector end %s: %w", end.Name, err)
			}
			inst.Ends[i] = ConnectorEnd{Name: end.Name, Feature: end.Feature, Value: v}
		}
	}
	return nil
}

// feature is dst's declaration of an imaged feature: the one of the object's types
// declaring the same symbol, so dst's own shape tables answer for it, else a copy.
// A feature the source adjusted — a chain governing its bound value marks it
// and clears the declared one — is not the canonical's, and restores as imaged.
func (m *materializing) feature(inst *Instance, f EffectiveFeature) *EffectiveFeature {
	if f.Symbol == nil && f.Name == "" {
		return nil
	}
	for _, typ := range inst.types() {
		features := m.dst.FeaturesOf(typ)
		for i := range features {
			if features[i].Symbol != f.Symbol || features[i].Name != f.Name || features[i].OwnerType != f.OwnerType {
				continue
			}
			if features[i].GovernedByChain == f.GovernedByChain &&
				(features[i].DefaultValue == nil) == (f.DefaultValue == nil) {
				return &features[i]
			}
		}
	}
	copied := f
	return &copied
}

// edges links the feature values of one object made to the ones they read and
// that read them, within the image, and to dst's lives where they read the lives.
func (m *materializing) edges(obj imagedObject) {
	inst := m.made[obj.id]
	for _, f := range obj.features {
		fv := inst.FeatureValues[f.names[0]]
		for _, ref := range f.dependents {
			fv.dependents = append(fv.dependents, m.featureAt(ref))
		}
		for _, ref := range f.reads {
			fv.reads = append(fv.reads, m.featureAt(ref))
		}
		if f.readsLives {
			fv.reads = append(fv.reads, &m.dst.lifetimes)
			m.dst.lifetimes.dependents = append(m.dst.lifetimes.dependents, fv)
		}
	}
}

// records puts on dst's shared table what the imaged values' derivations read, so the
// object's shape shares them on, and owes again what a value taken from it left unmaterialized.
func (m *materializing) records(obj imagedObject) {
	inst := m.made[obj.id]
	shape := m.dst.shapeOf(inst)
	for _, f := range obj.features {
		if f.shared == nil {
			continue
		}
		fv := inst.FeatureValues[f.names[0]]
		shared := &sharedDefault{value: fv.Value, paths: f.shared}
		if shape != nil {
			key := sharedKey{shape: shape, feature: fv.Feature}
			if prior, ok := m.dst.sharedDefaults[key]; ok {
				shared = prior
			} else {
				m.dst.sharedDefaults[key] = shared
				m.recorded = append(m.recorded, key)
			}
		}
		if f.owed {
			inst.owed = append(inst.owed, owedDefault{fv: fv, shared: shared})
		}
	}
}

// unrecord takes off dst's shared table the records a failed materialization put there.
func (m *materializing) unrecord() {
	for _, key := range m.recorded {
		delete(m.dst.sharedDefaults, key)
	}
}

// featureAt is the feature value made for an imaged reference.
func (m *materializing) featureAt(ref imagedFeatureRef) *FeatureValue {
	at := slices.IndexFunc(m.img.objects, func(o imagedObject) bool { return o.id == ref.object })
	return m.made[ref.object].FeatureValues[m.img.objects[at].features[ref.index].names[0]]
}

// runState is a run of dst's own standing where an imaged run stood: what it spent
// and noted, where both schedules are seeded the imaged generator's position, and
// where the imaged run drew from a seed its modeled stream's position.
func (m *materializing) runState(run imagedRun) *runState {
	state := &runState{
		steps: run.steps, elements: run.elements, notes: slices.Clone(run.notes), marks: run.marks.clone(),
		calcUsageRuns: make(map[int64]map[calcUsageKey]*calcRun),
	}
	if run.scheduled {
		state.scheduler = m.dst.schedulerUnder(run.policy)
		if run.generator != nil && state.scheduler.pcg != nil {
			*state.scheduler.pcg = *run.generator
		}
		if run.modeled != nil {
			state.scheduler.modeled = modeledAt(*run.modeled)
		}
	}
	return state
}

// message is a message as dst carries it.
func (m *materializing) message(msg Message) (Message, error) {
	out := msg
	if msg.Serial != 0 {
		serial, ok := m.messageSerials[msg.Serial]
		if !ok {
			m.nextMessageSerial++
			serial = m.nextMessageSerial
			m.messageSerials[msg.Serial] = serial
		}
		out.Serial = serial
	}
	if inst, ok := m.made[msg.Transfer]; ok {
		out.Transfer = inst.ID
	} else {
		out.Transfer = 0
	}
	var err error
	if out.Payload, err = m.values(msg.Payload); err != nil {
		return Message{}, err
	}
	if msg.Value != nil {
		v, err := m.value(*msg.Value)
		if err != nil {
			return Message{}, err
		}
		out.Value = &v
	}
	return out, nil
}

// recordedOccurrences brings the image's shots, fired successions and transfers
// to dst under the identities the objects were made with.
func (m *materializing) recordedOccurrences() error {
	for id, values := range m.img.startValues {
		to := m.madeID(id)
		if to == 0 {
			continue
		}
		carried, err := m.carriedStartValues(id, values)
		if err != nil {
			return err
		}
		m.dst.startValues[to] = carried
	}
	for id, shots := range m.img.shots {
		if to := m.madeID(id); to != 0 {
			m.dst.shots[to] = occurrenceShots{start: m.madeID(shots.start), end: m.madeID(shots.end)}
		}
	}
	for id, predecessors := range m.img.fired {
		if to := m.madeID(id); to != 0 {
			m.dst.fired[to] = m.madeIDs(predecessors)
		}
	}
	for _, record := range m.img.transfers {
		to := m.madeID(record.id)
		if to == 0 || slices.ContainsFunc(m.dst.transfers, func(r transferRecord) bool { return r.id == to }) {
			continue
		}
		m.dst.transfers = append(m.dst.transfers, m.carriedTransfer(to, record))
	}
	return nil
}

// madeID is the identity the image's object id was made under, 0 when it was not made.
func (m *materializing) madeID(id int64) int64 {
	if inst, ok := m.made[id]; ok {
		return inst.ID
	}
	return 0
}

// madeIDs maps ids to the identities they were made under, dropping those not made.
func (m *materializing) madeIDs(ids []int64) []int64 {
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if to := m.madeID(id); to != 0 {
			out = append(out, to)
		}
	}
	return out
}

// carriedStartValues brings the start values recorded for the image's object id to dst.
func (m *materializing) carriedStartValues(id int64, values map[string]Value) (map[string]Value, error) {
	carried := make(map[string]Value, len(values))
	for name, value := range values {
		value, err := m.value(value)
		if err != nil {
			return nil, fmt.Errorf("object #%d start value %s: %w", id, name, err)
		}
		carried[name] = value
	}
	return carried, nil
}

// carriedTransfer is record for the transfer made as to, its ends and payload mapped alike.
func (m *materializing) carriedTransfer(to int64, record transferRecord) transferRecord {
	payload := record.payload
	if elems := elementsOf(payload); len(elems) > 0 {
		mapped := make([]Value, 0, len(elems))
		for _, elem := range elems {
			if elem.Kind == ValInstance {
				elem = Value{Kind: ValInstance, Instance: m.madeID(elem.Instance)}
			}
			mapped = append(mapped, elem)
		}
		if payload.Kind == ValInstance {
			payload = mapped[0]
		} else {
			payload = sequenceOf(mapped)
		}
	}
	return transferRecord{
		id: to, source: m.madeID(record.source), target: m.madeID(record.target), payload: payload,
		sources: m.madeIDs(record.sources), targets: m.madeIDs(record.targets),
	}
}
