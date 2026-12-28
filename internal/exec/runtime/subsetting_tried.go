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

// hold tries chosen, then what pick draws of the pool left. Values refused are undone whole, with what was made and
// classified for them, before the next are tried; held is false where fv is to make its own.
func (d *standingDraw) hold(chosen []Value, pick func(left []Value) []Value) (held bool, err error) {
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
	refused := func(v Value) bool { return d.refused[d.ctx.valueKey(v)] }
	for {
		commit, rollback := d.ctx.beginTrial()
		verdict, err := d.try(chosen)
		if err == nil && verdict == drawStands {
			commit()
			return true, nil
		}
		rollback()
		if err != nil || verdict == drawOwn {
			return false, err
		}
		chosen = pick(slices.DeleteFunc(slices.Clone(d.pool), refused))
		if int64(len(chosen)) < d.want || slices.ContainsFunc(chosen, refused) {
			return false, nil
		}
	}
}

// try has fv hold chosen. The ones the pool then lacks are refused, and what it lists instead joins the pool.
func (d *standingDraw) try(chosen []Value) (drawVerdict, error) {
	mark := len(d.ctx.created)
	values, made, err := d.objects.make(chosen)
	if err != nil {
		return drawRefused, err
	}
	if !made {
		d.refuse(chosen)
		return drawRefused, nil
	}
	drawn, listed, whole, err := d.draw(values, true)
	if err != nil {
		return drawRefused, err
	}
	d.objects.meet(mark)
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
	// made holds the identities of what the trial under way made.
	made map[int64]bool
	// again gives the identity one made again was first met with: held by what drew it, its home may be another.
	again map[int64]int64
}

func newTriedObjects(ctx *Context) *triedObjects {
	return &triedObjects{ctx: ctx, homes: map[int64]objectHome{}, named: map[objectHome]int64{}, again: map[int64]int64{}}
}

// meet has name know the objects made since mark.
func (t *triedObjects) meet(mark int) {
	t.made = make(map[int64]bool, len(t.ctx.created)-mark)
	for _, id := range t.ctx.created[mark:] {
		t.made[id] = true
	}
}

// name gives values with each object the trial made going by the identity it was first met with.
func (t *triedObjects) name(values []Value) []Value {
	named := slices.Clone(values)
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
	obj := t.ctx.instances[id]
	if obj == nil || !t.made[id] {
		return id
	}
	home, ok := t.ctx.homeOf(obj)
	if !ok {
		return id
	}
	home.holder = t.nameOf(home.holder)
	if first, ok := t.named[home]; ok {
		return first
	}
	t.named[home], t.homes[id] = id, home
	return id
}

// make gives values with each object that is gone made again where it was held; ok is false where one is not.
func (t *triedObjects) make(values []Value) (made []Value, ok bool, err error) {
	mark := len(t.ctx.created)
	made = slices.Clone(values)
	for i, v := range made {
		id, isObject := v.Object()
		if !isObject {
			continue
		}
		obj, err := t.object(id, mark)
		if err != nil && endsRun(err) {
			return nil, false, err
		}
		if err != nil || obj == nil {
			return nil, false, nil
		}
		made[i].Instance = obj.ID
	}
	return made, true, nil
}

// object gives the object id identifies, made again since mark where it is gone; nil where its home has another by now.
func (t *triedObjects) object(id int64, mark int) (*Instance, error) {
	if obj := t.ctx.instances[id]; obj != nil {
		return obj, nil
	}
	home, ok := t.homes[id]
	if !ok {
		return nil, nil
	}
	var holder *Instance
	if home.holder != 0 {
		var err error
		if holder, err = t.object(home.holder, mark); err != nil || holder == nil {
			return nil, err
		}
	}
	held, err := home.held(t.ctx, holder)
	if err != nil {
		return nil, err
	}
	el, err := t.ctx.ElementAt(held, home.index)
	if err != nil {
		return nil, err
	}
	made, _ := el.Object()
	if !slices.Contains(t.ctx.created[mark:], made) {
		return nil, nil
	}
	t.again[made] = id
	return t.ctx.instances[made], nil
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

// homeOf gives where obj is held: by the namespace usage denoting it, the first of several by name, or the variant it
// stands for, though a feature drawing it has it for its own; else in the feature of its owner that made it.
func (ctx *Context) homeOf(obj *Instance) (home objectHome, ok bool) {
	if index := slices.Index(ctx.occurrences[obj.Type], obj.ID); index >= 0 {
		return objectHome{usage: obj.Type, index: index}, true
	}
	if tail := ctx.occurrenceTail(obj.Type); tail != nil && tail.holds(obj.ID) {
		return objectHome{usage: obj.Type, index: len(ctx.occurrences[obj.Type]) + int(obj.ID-tail.first)}, true
	}
	for usage, val := range ctx.namespaceBindings {
		index := objectPosition(val, obj.ID)
		if index < 0 || !namespaceObjectUsage(usage) || ok && ctx.QualifiedName(usage) >= ctx.QualifiedName(home.usage) {
			continue
		}
		home, ok = objectHome{usage: usage, index: index}, true
	}
	if ok {
		return home, true
	}
	for key, id := range ctx.variantObjects {
		if id == obj.ID {
			return objectHome{holder: key.owner, variant: variantObject{variation: key.variation, variant: key.variant}}, true
		}
	}
	owner, feature := obj.Owner()
	if owner == nil || owner.FeatureValues[feature] == nil {
		return home, false
	}
	index := objectPosition(owner.FeatureValues[feature].HeldValue(), obj.ID)
	return objectHome{holder: owner.ID, name: feature, index: index}, index >= 0
}

// objectPosition is the index at which held has the object id identifies, negative where it has none.
func objectPosition(held Value, id int64) int {
	if seq := requiredTail(held); seq != nil {
		return memberPosition(seq, id)
	}
	return slices.IndexFunc(elementsOf(held), func(v Value) bool {
		own, ok := v.Object()
		return ok && own == id
	})
}
