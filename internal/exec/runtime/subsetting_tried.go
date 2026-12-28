package runtime

import (
	"errors"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// standingDraw has fv draw values from a pool derived while a feature it may read skipped fv: the first ones the pool,
// read again with fv holding them, still has.
type standingDraw struct {
	inst      *Instance
	ctx       *Context
	fv        *FeatureValue
	name      string
	composite *symbols.Symbol
	slots     []subsetterSlot
	want      int64
	pool      []Value
	pooled    map[valueKey]bool
	// listed counts, per slot, the most often it listed each value while fv did not hold that one.
	listed  []map[valueKey]int
	refused map[valueKey]bool
	objects *triedObjects
}

type drawVerdict int

const (
	drawRefused drawVerdict = iota
	drawStands
	// drawOwn is for values the pool lists once more for fv holding them, so has of fv, where an object of fv's own stands.
	drawOwn
)

// hold tries chosen, then what pick draws of the pool not refused. Values refused are undone whole, with what was made and
// classified for them; held is false where fv is to make its own.
func (d *standingDraw) hold(chosen []Value, pick func(pool []Value, refused func(Value) bool) []Value) (held bool, err error) {
	d.refused, d.objects = map[valueKey]bool{}, newTriedObjects(d.ctx)
	d.pooled = make(map[valueKey]bool, len(d.pool))
	for _, v := range d.pool {
		d.pooled[d.ctx.valueKey(v)] = true
	}
	listed, err := d.read()
	if err != nil {
		return false, err
	}
	d.listed = d.counts(listed)
	// What values are made again for is kept for those tried next, a population being made once, and only as long.
	keep, drop := d.beginTry()
	others := false
	charge, uncharge := d.ctx.beginDraw()
	defer uncharge()
	for {
		mark := len(d.ctx.created)
		values, found, err := d.objects.make(chosen)
		commit, rollback := d.beginTry()
		verdict := drawRefused
		if err == nil && found {
			verdict, err = d.try(values)
		} else {
			d.refuse(chosen)
		}
		if others && (err == nil && verdict == drawStands || errors.Is(err, ErrInstanceLimitExceeded)) {
			// Chosen is held, or short of room, with what was made for others: it is tried once more without.
			rollback()
			drop()
			keep, drop = d.beginTry()
			others = false
			continue
		}
		if err == nil && verdict == drawStands {
			commit()
			keep()
			return true, nil
		}
		rollback()
		if err != nil || verdict == drawOwn {
			drop()
			return false, err
		}
		if err := charge(); err != nil {
			drop()
			return false, err
		}
		others = others || len(d.ctx.created) > mark
		for len(d.pool) > 0 && d.isRefused(d.pool[0]) {
			d.pool = d.pool[1:]
		}
		chosen = pick(d.pool, d.isRefused)
		if int64(len(chosen)) < d.want || slices.ContainsFunc(chosen, d.isRefused) {
			drop()
			return false, nil
		}
	}
}

// beginTry begins a trial that, undone, no longer counts the elements it made as held.
func (d *standingDraw) beginTry() (commit, rollback func()) {
	run, elements := d.ctx.run, d.ctx.run.elements
	commit, undo := d.ctx.beginTrial()
	return commit, func() {
		undo()
		run.elements = elements
	}
}

func (d *standingDraw) isRefused(v Value) bool { return d.refused[d.ctx.valueKey(v)] }

// try has fv hold values. The ones the pool then lacks are refused, and what it lists instead joins the pool.
func (d *standingDraw) try(values []Value) (drawVerdict, error) {
	drawn, listed, whole, err := d.draw(values, true)
	if err != nil {
		return drawRefused, err
	}
	drawn = d.objects.name(drawn)
	named := make([][]Value, len(listed))
	for i := range listed {
		named[i] = d.objects.name(listed[i])
	}
	counts := d.counts(named)
	lost := d.lacking(drawn, counts)
	if len(lost) == 0 && whole {
		if !d.listsMore(drawn, counts) {
			return drawStands, nil
		}
		if own, err := d.ownStands(); err != nil || own {
			return drawOwn, err
		}
		return drawStands, nil
	}
	if len(lost) == 0 {
		lost = drawn
	}
	d.refuse(lost)
	d.note(drawn, counts)
	return drawRefused, d.widen(listed)
}

func (d *standingDraw) refuse(values []Value) {
	for _, v := range values {
		d.refused[d.ctx.valueKey(v)] = true
	}
}

// ownStands reports whether the pool lists what fv makes itself.
func (d *standingDraw) ownStands() (bool, error) {
	_, undo := d.ctx.beginTrial()
	defer undo()
	own, listed, whole, err := d.draw(nil, false)
	return whole && len(d.lacking(own, d.counts(listed))) == 0, err
}

// draw has fv hold values, or objects of its own where not pooled, and gives those with what each of slots lists once
// read again; whole is false where one cannot be read.
func (d *standingDraw) draw(values []Value, pooled bool) (drawn []Value, listed [][]Value, whole bool, err error) {
	// Holding a value classifies its object, so one its collection has yet to make is made first.
	for _, v := range values {
		if id, ok := v.Object(); ok {
			if _, _, err := d.ctx.reachedObject(id); err != nil {
				return nil, nil, false, err
			}
		}
	}
	d.ctx.noteProbeWrite(d.fv)
	if _, err := d.inst.holdDrawn(d.ctx, d.fv, d.name, d.composite, values, d.want, pooled); err != nil {
		return nil, nil, false, err
	}
	drawn = elementsOf(d.fv.HeldValue())
	reread := d.ctx.rereadSkipping(d.inst, d.fv, d.name)
	if reread != nil && endsRun(reread) {
		return nil, nil, false, reread
	}
	listed, err = d.read()
	return drawn, listed, reread == nil && err == nil, err
}

// read gives what each of slots holds.
func (d *standingDraw) read() ([][]Value, error) {
	listed := make([][]Value, len(d.slots))
	for i, slot := range d.slots {
		held, err := d.ctx.HeldElements(slot.holder.FeatureValues[slot.name].HeldValue())
		if err != nil {
			return nil, err
		}
		listed[i] = held
	}
	return listed, nil
}

func (d *standingDraw) counts(listed [][]Value) []map[valueKey]int {
	counts := make([]map[valueKey]int, len(listed))
	for i, values := range listed {
		counts[i] = make(map[valueKey]int, len(values))
		for _, v := range values {
			counts[i][d.ctx.valueKey(v)]++
		}
	}
	return counts
}

// lacking gives the values one of the slots counted does not list.
func (d *standingDraw) lacking(values []Value, counts []map[valueKey]int) []Value {
	return slices.DeleteFunc(slices.Clone(values), func(v Value) bool {
		return !slices.ContainsFunc(counts, func(count map[valueKey]int) bool { return count[d.ctx.valueKey(v)] == 0 })
	})
}

// note has listed know what the slots counted list while fv holds drawn.
func (d *standingDraw) note(drawn []Value, counts []map[valueKey]int) {
	held := d.counts([][]Value{drawn})[0]
	for i, count := range counts {
		for key, n := range count {
			if held[key] == 0 {
				d.listed[i][key] = max(d.listed[i][key], n)
			}
		}
	}
}

// listsMore reports whether a slot lists one of values more often than it did while fv did not hold it.
func (d *standingDraw) listsMore(values []Value, counts []map[valueKey]int) bool {
	return slices.ContainsFunc(values, func(v Value) bool {
		key := d.ctx.valueKey(v)
		for i, count := range counts {
			if count[key] > d.listed[i][key] {
				return true
			}
		}
		return false
	})
}

// widen adds to the pool, after what it has, the values every slot lists that fv admits.
func (d *standingDraw) widen(listed [][]Value) error {
	var all []Value
	for i, values := range listed {
		if i == 0 {
			all = d.ctx.poolValues(values, true)
		} else {
			all = d.ctx.valuesAlsoIn(all, values)
		}
	}
	named := d.objects.name(all)
	for i, v := range all {
		key := d.ctx.valueKey(named[i])
		if d.pooled[key] {
			continue
		}
		admits, err := d.ctx.poolAdmits(d.inst, d.fv, d.composite, v)
		if err != nil {
			return err
		}
		if admits {
			d.pool, d.pooled[key] = append(d.pool, named[i]), true
		}
	}
	return nil
}

// endsRun reports an error that ends the run, not only the read that met it.
func endsRun(err error) bool {
	return exhaustsBudget(err) || errors.Is(err, ErrInterrupted)
}

// objectHome is where an object is held: the element at index of a feature of the object holder identifies or, where
// usage is set, of what that namespace usage denotes; one variant selects is that variant's for holder.
type objectHome struct {
	holder  int64
	name    string
	usage   *symbols.Symbol
	index   int
	variant variantObject
}

// triedObjects finds the objects made while a value was tried once the trial is undone. Made again an object has
// another identity, so each goes by the one it had when first met, whichever trial made it.
type triedObjects struct {
	ctx   *Context
	homes map[int64]objectHome
	named map[objectHome]int64
	// since is the first identity the trials had to give: what has one before it stood already.
	since int64
	// again gives the identity one made again was first met with: held by what drew it, its home may be another.
	again map[int64]int64
	// now gives the identity an object was last made again with.
	now map[int64]int64
	// held is what name finds homes in, for one call of it.
	held heldObjectIndex
}

func newTriedObjects(ctx *Context) *triedObjects {
	return &triedObjects{ctx: ctx, homes: map[int64]objectHome{}, named: map[objectHome]int64{}, since: ctx.ids.next, again: map[int64]int64{}, now: map[int64]int64{}}
}

// name gives values with each object the trial made going by the identity it was first met with.
func (t *triedObjects) name(values []Value) []Value {
	named := slices.Clone(values)
	t.held = heldObjectIndex{ctx: t.ctx}
	for i, v := range named {
		if id, ok := v.Object(); ok {
			named[i].Instance = t.nameOf(id)
		}
	}
	return named
}

func (t *triedObjects) nameOf(id int64) int64 {
	if first, ok := t.again[id]; ok {
		return first
	}
	if _, ok := t.homes[id]; ok {
		return id
	}
	if id < t.since {
		return id
	}
	home, ok := t.held.homeOf(id)
	if !ok {
		return id
	}
	home.holder = t.nameOf(home.holder)
	if first, ok := t.named[home]; ok {
		t.again[id] = first
		return first
	}
	t.named[home], t.homes[id] = id, home
	return id
}

// make gives values with each object that is gone made again where it was held; ok is false where one is not. A member
// its collection holds before it is made (requiredMembers) is left to the try drawing it.
func (t *triedObjects) make(values []Value) (made []Value, ok bool, err error) {
	made = slices.Clone(values)
	for i, v := range made {
		id, isObject := v.Object()
		if !isObject {
			continue
		}
		id, err := t.identity(id)
		if err != nil && endsRun(err) {
			return nil, false, err
		}
		if err != nil || id == 0 {
			return nil, false, nil
		}
		made[i].Instance = id
	}
	return made, true, nil
}

// identity gives the identity the object first met with id goes by now, its home made again where that is gone; zero
// where its home has another by now.
func (t *triedObjects) identity(id int64) (int64, error) {
	if t.stands(id) {
		return id, nil
	}
	if now := t.now[id]; t.stands(now) {
		return now, nil
	}
	home, ok := t.homes[id]
	if !ok {
		return 0, nil
	}
	var holder *Instance
	if home.holder != 0 {
		held, err := t.identity(home.holder)
		if err != nil || held == 0 {
			return 0, err
		}
		if holder, _, err = t.ctx.reachedObject(held); err != nil {
			return 0, err
		}
	}
	held, err := home.held(t.ctx, holder)
	if err != nil {
		return 0, err
	}
	now, ok := objectIdentityAt(held, home.index)
	if !ok || now < t.since {
		return 0, nil
	}
	t.again[now], t.now[id] = id, now
	return now, nil
}

// stands reports whether id identifies an object that is made, or will be once reached.
func (t *triedObjects) stands(id int64) bool {
	if t.ctx.instances[id] != nil {
		return true
	}
	_, ok := t.ctx.requiredOf(id)
	return ok
}

// objectIdentityAt is the identity of the object held has at index.
func objectIdentityAt(held Value, index int) (int64, bool) {
	if seq := requiredTail(held); seq != nil {
		el, err := seq.At(index)
		if err != nil {
			return 0, false
		}
		return el.Object()
	}
	elements := elementsOf(held)
	if index >= len(elements) {
		return 0, false
	}
	return elements[index].Object()
}

// held is what home holds, holder being the object its holder identifies.
func (home objectHome) held(ctx *Context, holder *Instance) (Value, error) {
	switch {
	case home.variant.variant != nil:
		owner := int64(0)
		if holder != nil {
			owner = holder.ID
		}
		return ctx.variantValue(home.variant.variation, home.variant.variant, owner)
	case home.usage == nil:
		fv, err := holder.GetFeatureValue(ctx, home.name)
		if err != nil {
			return Value{}, err
		}
		return fv.HeldValue(), nil
	case namespaceObjectUsage(home.usage):
		return ctx.namespaceObjectValue(home.usage)
	}
	return ctx.denotedValue(home.usage)
}

// heldObjectIndex finds where objects are held, looking through each collection once. It stands while none changes.
type heldObjectIndex struct {
	ctx         *Context
	occurrences map[*symbols.Symbol]objectPositions
	features    map[objectHome]objectPositions
	bound       map[*symbols.Symbol]objectPositions
	variants    map[int64]objectHome
}

// homeOf gives where the object id identifies is held: by the namespace usage denoting it, the first of several by name, or the variant it
// stands for, though a feature drawing it has it for its own; else in the feature of its owner that made it.
func (x *heldObjectIndex) homeOf(id int64) (home objectHome, ok bool) {
	var typ *symbols.Symbol
	var owner *Instance
	var feature string
	if obj := x.ctx.instances[id]; obj != nil {
		typ = obj.Type
		owner, feature = obj.Owner()
	} else if member, ok := x.ctx.requiredOf(id); ok {
		typ, owner, feature = member.typ, x.ctx.instances[member.owner], member.feature
	} else {
		return home, false
	}
	if index := x.occurrencesOf(typ).of(id); index >= 0 {
		return objectHome{usage: typ, index: index}, true
	}
	for usage, positions := range x.boundUsages() {
		index := positions.of(id)
		if index < 0 || ok && x.ctx.QualifiedName(usage) >= x.ctx.QualifiedName(home.usage) {
			continue
		}
		home, ok = objectHome{usage: usage, index: index}, true
	}
	if ok {
		return home, true
	}
	if variant, ok := x.variantOf(id); ok {
		return variant, true
	}
	if owner == nil || owner.FeatureValues[feature] == nil {
		return home, false
	}
	home = objectHome{holder: owner.ID, name: feature}
	positions, ok := x.features[home]
	if !ok {
		positions = positionsIn(owner.FeatureValues[feature].HeldValue())
		if x.features == nil {
			x.features = map[objectHome]objectPositions{}
		}
		x.features[home] = positions
	}
	home.index = positions.of(id)
	return home, home.index >= 0
}

func (x *heldObjectIndex) occurrencesOf(typ *symbols.Symbol) objectPositions {
	positions, ok := x.occurrences[typ]
	if ok {
		return positions
	}
	positions = objectPositions{made: map[int64]int{}, count: len(x.ctx.occurrences[typ]), tail: x.ctx.occurrenceTail(typ)}
	for i, id := range x.ctx.occurrences[typ] {
		positions.made[id] = i
	}
	if x.occurrences == nil {
		x.occurrences = map[*symbols.Symbol]objectPositions{}
	}
	x.occurrences[typ] = positions
	return positions
}

func (x *heldObjectIndex) boundUsages() map[*symbols.Symbol]objectPositions {
	if x.bound == nil {
		x.bound = map[*symbols.Symbol]objectPositions{}
		for usage, val := range x.ctx.namespaceBindings {
			if namespaceObjectUsage(usage) {
				x.bound[usage] = positionsIn(val)
			}
		}
	}
	return x.bound
}

func (x *heldObjectIndex) variantOf(id int64) (objectHome, bool) {
	if x.variants == nil {
		x.variants = make(map[int64]objectHome, len(x.ctx.variantObjects))
		for key, id := range x.ctx.variantObjects {
			x.variants[id] = objectHome{holder: key.owner, variant: variantObject{variation: key.variation, variant: key.variant}}
		}
	}
	home, ok := x.variants[id]
	return home, ok
}

// objectPositions gives the index at which a collection has each object: those made, then the members of its tail.
type objectPositions struct {
	made  map[int64]int
	count int
	tail  *requiredMembers
}

func positionsIn(held Value) objectPositions {
	var elements []Value
	positions := objectPositions{made: map[int64]int{}}
	if seq := requiredTail(held); seq != nil {
		elements, positions.tail = seq.elements, seq.required
	} else {
		elements = elementsOf(held)
	}
	positions.count = len(elements)
	for i, v := range elements {
		id, ok := v.Object()
		if _, before := positions.made[id]; ok && !before {
			positions.made[id] = i
		}
	}
	return positions
}

// of is the index of the object id identifies, negative where the collection has it not.
func (p objectPositions) of(id int64) int {
	if index, ok := p.made[id]; ok {
		return index
	}
	if p.tail != nil && p.tail.holds(id) {
		return p.count + int(id-p.tail.first)
	}
	return -1
}
