package runtime

import (
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
)

// A default run resolves each choice point by a fixed rule. Whether that rule
// decided anything is read off the alternatives' footprints, the same
// projection the checker's reduction commutes moves by (check_reduce.go): two
// alternatives neither of which writes what the other reads or writes, nor meet
// on the bus, are one outcome in any order, and the choice is Independent. Any
// other pair leaves the features its alternatives write standing at a value
// another order may change; those are the choice's Touches.

// classifyChoice sets c.Independent and c.Touches for a choice of the order of
// its alternatives, from their footprints, one per alternative in order; rel is
// what is known of the executors alternatives i and j belong to, nil for one
// executor's. Footprints not matching the alternatives leave the choice
// conflicting, touching nothing named.
func classifyChoice(serials *choiceSerials, c *ChoicePoint, fps []lower.Footprint, rel func(i, j int) lower.Relation) {
	relation := func(i, j int) lower.Relation {
		if rel == nil {
			return lower.Relation{}
		}
		return rel(i, j)
	}
	classifyBy(serials, c, fps, func(i, j int) bool {
		return onValues(fps[i]).DependentBy(onValues(fps[j]), relation(i, j))
	}, relation)
}

// classifyBy classifies a choice among moves by a dependence of its own — a
// statement order's, which also keeps the successions written among them —
// touching by the footprints as classifyChoice does.
func classifyBy(serials *choiceSerials, c *ChoicePoint, fps []lower.Footprint, dependent func(i, j int) bool, rel func(i, j int) lower.Relation) {
	if len(fps) != len(c.Alternatives) || len(fps) < 2 {
		return
	}
	c.serial = serials.next()
	found := false
	standings := make([]*lower.Standing, len(fps))
	standing := func(i int) *lower.Standing {
		for j := 0; standings[i] == nil && j < len(fps); j++ {
			if standings[j] != nil && fps[j].PlacesEqual(fps[i]) {
				standings[i] = standings[j]
			}
		}
		if standings[i] == nil {
			standings[i] = fps[i].Standing()
		}
		return standings[i]
	}
	for i := range fps {
		for j := i + 1; j < len(fps); j++ {
			if !dependent(i, j) {
				continue
			}
			found = true
			c.touchMeeting(standing(i), standing(j), rel(i, j))
		}
	}
	c.Independent = !found
}

// onValues is the footprint less what the order of two moves changes nothing of
// in a run's values: meeting at a control node (a join fires once whichever
// token arrives first) or both completing a performance.
func onValues(fp lower.Footprint) lower.Footprint {
	fp.Control, fp.Completion = nil, false
	return fp
}

// touchMeeting adds the places of two dependent alternatives whose values the
// order decides: a place both write, and what one writes from a read of a place
// the other writes, which sees it before or after. When no place meets (the
// alternatives meet on the bus, on control, or one is dynamic) every write of
// both may stand at an order-dependent value.
func (c *ChoicePoint) touchMeeting(f, g *lower.Standing, rel lower.Relation) {
	met := c.touchWritesMet(f, g, rel)
	met = c.touchWritesMet(g, f, rel) || met
	if !met {
		c.touchWrites(f.Writes, g.Writes)
	}
}

// touchWritesMet touches the writes of f that meet a write of g, and the writes
// of g standing on a read of g that a write of f meets; it reports whether any did.
func (c *ChoicePoint) touchWritesMet(f, g *lower.Standing, rel lower.Relation) bool {
	met := false
	meet := func(p, q lower.Place) bool { return c.meet(rel, p, q) }
	for _, p := range f.Writes {
		if g.MeetsWrite(p, meet) {
			c.touch(p)
			met = true
		}
		// A pin is each performance's own, delivered to, not raced for: a read of
		// one sees what arrived, whichever order the moves ran.
		if !shared(p) {
			met = g.MeetsRead(p, meet) || met
			continue
		}
		if writes, ok := g.WritesReading(p, meet); ok {
			for _, q := range writes {
				c.touch(q)
			}
			met = true
		}
	}
	return met
}

// meet reports whether p may name the value of q: the declarations' answer,
// narrowed by what the run knows two parts denote.
func (c *ChoicePoint) meet(rel lower.Relation, p, q lower.Place) bool {
	return rel.PlaceMeet(p, q) && (c.alike == nil || c.alike(p, q))
}

// shared reports whether a place is one slot every move names, which a choice
// point records: not a performance's pin or a node's own feature, nor a state.
func shared(p lower.Place) bool {
	return !(p.Local && p.Node != nil || p.State != nil)
}

// classifyExclusive marks a choice among alternatives of which one runs and the
// others do not (a decision's branches, a state's transitions): never
// independent, since the alternatives are different continuations, and touching
// whatever any of them writes.
func classifyExclusive(serials *choiceSerials, c *ChoicePoint, fps []lower.Footprint) {
	c.Independent = false
	c.serial = serials.next()
	for _, fp := range fps {
		c.touchWrites(fp.Writes)
	}
}

func (c *ChoicePoint) touchWrites(writes ...[]lower.Place) {
	for _, places := range writes {
		for _, p := range places {
			c.touch(p)
		}
	}
}

func (c *ChoicePoint) touch(p lower.Place) {
	if !shared(p) {
		return
	}
	if !slices.ContainsFunc(c.touched, func(q lower.Place) bool { return q.Name == p.Name && q.Sym == p.Sym && q.Via == p.Via }) {
		c.touched = append(c.touched, p)
	}
	name := p.String()
	i := sort.SearchStrings(c.Touches, name)
	if i < len(c.Touches) && c.Touches[i] == name {
		return
	}
	c.Touches = slices.Insert(c.Touches, i, name)
}

// futureFootprints is what the run's executors may still touch, made on first
// use; asking for it lets go of the futures the last gate kept.
func (ctx *Context) futureFootprints() *futureFootprints {
	if ctx.futures == nil {
		ctx.futures = newFutureFootprints(ctx)
	}
	ctx.futures.forget()
	return ctx.futures
}

// placeNamed reports whether a value reported under name is the one a write to
// the place may have left, among the performing objects selves. A bare name is a
// feature of the behavior's own, so a write to a performing object's feature of
// that name does not touch it; `this.<name>` is the one performing object's
// feature, touched only by a write to a feature it owns; any other qualifier (an
// object's name, a state path) is matched by the written feature's name alone,
// which over-marks rather than under-marks.
func (ctx *Context) placeNamed(p lower.Place, name string, selves []*Instance) bool {
	qualifier, leaf := "", name
	if i := strings.LastIndex(name, "."); i >= 0 {
		qualifier, leaf = name[:i], name[i+1:]
	}
	if p.Name != name && lastSegment(p.Name) != leaf {
		return false
	}
	if p.Local && p.Node != nil && qualifier == "" {
		return false // a pin or a node's own feature is not the bare name's
	}
	if p.Node != nil {
		if node := ActionNodeName(p.Node); node != "" {
			return node == lastSegment(qualifier)
		}
	}
	if p.Sym != nil && qualifier != "" && qualifier != "this" && ctx.run.marks.performed(lastSegment(qualifier)) {
		return declaredUnder(p.Sym, lastSegment(qualifier))
	}
	if p.Via != nil && qualifier != "" && qualifier != "this" && !ctx.partNamedHolds(p.Via, lastSegment(qualifier)) {
		return false // held by a part other than the one named
	}
	holder := ctx.performerOwning(selves, p.Sym)
	switch {
	case p.Sym == nil, len(selves) == 0:
		return true
	case qualifier == "":
		return holder == nil
	case qualifier != "this" && holder == nil:
		return true // a feature of an object a part of the action denotes, no performer's own
	default:
		return len(selves) == 1 && holder == selves[0]
	}
}

// declaredUnder reports whether the symbol may be the member named under owner:
// not when owner is declared beside it, a sibling whose members it is not among;
// otherwise the declarations do not say, and it may.
func declaredUnder(sym *symbols.Symbol, owner string) bool {
	if sym.OwnerScope == nil {
		return true
	}
	sibling, ok := sym.OwnerScope.LookupLocal(owner)
	return !ok || sibling == sym
}

// performerSelves are the distinct objects the run's executors perform or have
// performed on: those noted as they joined the clock, and any driven now.
func (ctx *Context) performerSelves() []*Instance {
	selves := slices.Clone(ctx.run.performers)
	for _, w := range ctx.clock.waiters {
		if self := executorSelf(w); self != nil && !slices.Contains(selves, self) {
			selves = append(selves, self)
		}
	}
	return selves
}

// performerOwning is the performing object whose own feature sym is, nil for none.
func (ctx *Context) performerOwning(selves []*Instance, sym *symbols.Symbol) *Instance {
	for _, self := range selves {
		if ctx.ownsFeature(self, sym) {
			return self
		}
	}
	return nil
}

// OrderDependenceText is the marker a value nothing fixed prints with: how many
// of the run's unresolved choice points touch it, and where the set it stands
// in is shown. Empty for a value no conflicting alternative wrote.
func OrderDependenceText(unresolved int) string {
	if unresolved <= 0 {
		return ""
	}
	return fmt.Sprintf("(order-dependent; %d %s — explore shows the set)", unresolved, pluralChoicePoints(unresolved))
}

func pluralChoicePoints(n int) string {
	if n == 1 {
		return "choice point"
	}
	return "choice points"
}

// OrderDependent reports how many unresolved choice points of the run the
// feature's value stands on, by its name alone or as the last segment of a
// written path: those whose alternatives touched it and those what was computed
// into it stood on (order_marks.go).
func (ctx *Context) OrderDependent(feature string) int {
	selves := ctx.performerSelves()
	return ctx.run.marks.standingOn(ctx.liveChoices(), func(p lower.Place) bool { return ctx.placeNamed(p, feature, selves) })
}

// OrderDependentFeature reports how many unresolved choice points inst's
// feature stands on, matching by declaration symbol and owner when known.
func (ctx *Context) OrderDependentFeature(inst *Instance, fv *FeatureValue) int {
	if fv == nil || fv.Feature == nil {
		return 0
	}
	if inst == nil {
		return ctx.OrderDependent(fv.Feature.Name)
	}
	live := ctx.liveChoices()
	if by, ok := ctx.run.marks.objects[featureMarkKey{inst: inst, fv: fv}]; ok {
		count := 0
		for _, s := range by {
			if live[s] {
				count++
			}
		}
		return count
	}
	selves := ctx.performerSelves()
	return ctx.run.marks.standingOnFor(live, func(p lower.Place, s int64, owner *Instance) bool {
		if ctx.run.marks.hasWrittenPlace(s, p) {
			return false
		}
		return ctx.placeOnFeature(p, owner, inst, fv.Feature, selves)
	})
}

func (ctx *Context) seedObjectMarks(c ChoicePoint, owner *Instance) {
	if c.Independent || c.serial == 0 || len(c.touched) == 0 || len(ctx.run.marks.objects) == 0 {
		return
	}
	selves := ctx.performerSelves()
	by := []int64{c.serial}
	for key, existing := range ctx.run.marks.objects {
		if key.inst == nil || key.fv == nil || key.fv.Feature == nil {
			continue
		}
		for _, p := range c.touched {
			if ctx.placeOnFeature(p, owner, key.inst, key.fv.Feature, selves) {
				ctx.run.marks.objects[key] = unionSerials(existing, by)
				break
			}
		}
	}
}

func (ctx *Context) featureMatchesPlace(feat *EffectiveFeature, p lower.Place) bool {
	if p.Local {
		return false
	}
	if p.Sym != nil && feat.Symbol != nil {
		return p.Sym == feat.Symbol || ctx.redefinesTransitively(feat.Symbol, p.Sym) || ctx.redefinesTransitively(p.Sym, feat.Symbol)
	}
	return p.Name == feat.Name || lastSegment(p.Name) == feat.Name
}

func (ctx *Context) placeOnFeature(p lower.Place, owner, inst *Instance, feat *EffectiveFeature, selves []*Instance) bool {
	if !ctx.featureMatchesPlace(feat, p) {
		return false
	}
	if p.Via != nil {
		if owner != nil {
			if targets, found := ctx.viaTargetsUnder(owner, p.Via); found {
				return slices.Contains(targets, inst)
			}
		}
		if objs, ok := ctx.liveOccurrences(p.Via); ok {
			return slices.Contains(objs, inst)
		}
		return false
	}
	if owner != nil {
		return owner == inst
	}
	if len(selves) > 0 {
		qualifier := ""
		if i := strings.LastIndex(p.Name, "."); i >= 0 {
			qualifier = p.Name[:i]
		}
		if qualifier == "this" || (p.Sym != nil && ctx.performerOwning(selves, p.Sym) != nil) {
			return slices.Contains(selves, inst)
		}
		if qualifier == "" && p.Sym == nil {
			for _, self := range selves {
				if _, ok := self.FeatureValues[feat.Name]; ok {
					return slices.Contains(selves, inst)
				}
			}
		}
	}
	return true
}

// OrderDependentAmong is, for each named value an unresolved choice point of the
// run touches, how many do; a value nothing order-dependent wrote is absent.
func (ctx *Context) OrderDependentAmong(names []string) map[string]int {
	var out map[string]int
	for _, name := range names {
		if n := ctx.OrderDependent(name); n > 0 {
			if out == nil {
				out = make(map[string]int)
			}
			out[name] = n
		}
	}
	return out
}

// UnresolvedChoices counts the run's choice points whose alternatives may not
// commute: the ones a default run's result stands only up to.
func (ctx *Context) UnresolvedChoices() int {
	count := 0
	for _, n := range ctx.run.notes {
		if c, ok := n.(ChoicePoint); ok && !c.Independent {
			count++
		}
	}
	return count
}

// partNamedHolds reports whether the part named beside via may hold what via
// holds: via itself, a sibling denoting an object in common, or one the
// declarations do not place.
func (ctx *Context) partNamedHolds(via *symbols.Symbol, name string) bool {
	if via.Name == name || via.OwnerScope == nil {
		return true
	}
	sibling, ok := via.OwnerScope.LookupLocal(name)
	if !ok {
		return true
	}
	return ctx.partsShareObject(via, sibling)
}

func (ctx *Context) reachableFrom(owner, target *Instance) bool {
	if owner == nil || target == nil {
		return false
	}
	if owner == target {
		return true
	}
	seen := map[int64]bool{owner.ID: true}
	queue := []*Instance{owner}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, fv := range cur.FeatureValues {
			if fv == nil || !fv.Materialized {
				continue
			}
			for _, id := range materializedObjectIDs(fv) {
				if id == target.ID {
					return true
				}
				if seen[id] {
					continue
				}
				if child, ok := ctx.instances[id]; ok {
					seen[id] = true
					queue = append(queue, child)
				}
			}
		}
	}
	return false
}

func (ctx *Context) viaTargetsUnder(owner *Instance, sym *symbols.Symbol) ([]*Instance, bool) {
	if owner == nil || sym == nil {
		return nil, false
	}
	var targets []*Instance
	found := false
	seen := map[int64]bool{owner.ID: true}
	level := []*Instance{owner}
	for len(level) > 0 && !found {
		var next []*Instance
		for _, cur := range level {
			for _, fv := range cur.FeatureValues {
				if fv == nil {
					continue
				}
				matched := fv.Feature != nil && fv.Feature.Symbol != nil &&
					(fv.Feature.Symbol == sym || ctx.redefinesTransitively(fv.Feature.Symbol, sym))
				if matched {
					found = true
				}
				if !fv.Materialized {
					continue
				}
				for _, id := range materializedObjectIDs(fv) {
					child, ok := ctx.instances[id]
					if !ok {
						continue
					}
					if matched && !slices.Contains(targets, child) {
						targets = append(targets, child)
					}
					if !seen[id] {
						seen[id] = true
						next = append(next, child)
					}
				}
			}
		}
		level = next
	}
	return targets, found
}

type featureSlot struct {
	inst *Instance
	name string
	fv   *FeatureValue
}

func (ctx *Context) indexFeatureSlot(inst *Instance, name string, fv *FeatureValue) {
	if ctx.featureSlotsBySymbol == nil || inst == nil || fv == nil || fv.Feature == nil || fv.Feature.Symbol == nil {
		return
	}
	sym := fv.Feature.Symbol
	bucket := ctx.featureSlotsBySymbol[sym]
	if bucket == nil {
		bucket = make(map[featureSlot]struct{})
		ctx.featureSlotsBySymbol[sym] = bucket
	}
	bucket[featureSlot{inst: inst, name: name, fv: fv}] = struct{}{}
}

func (ctx *Context) indexInstanceFeatureSlots(inst *Instance) {
	if ctx.featureSlotsBySymbol == nil || inst == nil {
		return
	}
	for name, fv := range inst.FeatureValues {
		ctx.indexFeatureSlot(inst, name, fv)
	}
}

func (ctx *Context) reindexFeatureValue(inst *Instance, fv *FeatureValue, prev *EffectiveFeature) {
	if ctx.featureSlotsBySymbol == nil || inst == nil || fv == nil {
		return
	}
	var prevSym, nextSym *symbols.Symbol
	if prev != nil {
		prevSym = prev.Symbol
	}
	if fv.Feature != nil {
		nextSym = fv.Feature.Symbol
	}
	if prevSym == nextSym {
		return
	}
	var prevBucket map[featureSlot]struct{}
	if prevSym != nil {
		prevBucket = ctx.featureSlotsBySymbol[prevSym]
	}
	for name, cur := range inst.FeatureValues {
		if cur != fv {
			continue
		}
		if prevBucket != nil {
			delete(prevBucket, featureSlot{inst: inst, name: name, fv: fv})
		}
		if nextSym != nil {
			ctx.indexFeatureSlot(inst, name, fv)
		}
	}
	if prevBucket != nil && len(prevBucket) == 0 {
		delete(ctx.featureSlotsBySymbol, prevSym)
	}
}

func (ctx *Context) forgetFeatureSlots(abandoned map[int64]bool, gone []*Instance) {
	if ctx.featureSlotsBySymbol == nil || len(abandoned) == 0 {
		return
	}
	for _, inst := range gone {
		if inst == nil {
			continue
		}
		for name, fv := range inst.FeatureValues {
			if fv == nil || fv.Feature == nil || fv.Feature.Symbol == nil {
				continue
			}
			sym := fv.Feature.Symbol
			bucket := ctx.featureSlotsBySymbol[sym]
			if bucket == nil {
				continue
			}
			delete(bucket, featureSlot{inst: inst, name: name, fv: fv})
			if len(bucket) == 0 {
				delete(ctx.featureSlotsBySymbol, sym)
			}
		}
	}
}

func (ctx *Context) ensureFeatureSlotsBySymbol() map[*symbols.Symbol]map[featureSlot]struct{} {
	if ctx.featureSlotsBySymbol == nil {
		ctx.featureSlotsBySymbol = make(map[*symbols.Symbol]map[featureSlot]struct{})
		for _, inst := range ctx.instances {
			ctx.indexInstanceFeatureSlots(inst)
		}
	}
	return ctx.featureSlotsBySymbol
}

func (ctx *Context) partsKnownToShareObject(a, b *symbols.Symbol) bool {
	if a == nil || b == nil {
		return false
	}
	if a == b {
		return true
	}
	aIDs := ctx.materializedFeatureObjects(a)
	if len(aIDs) == 0 {
		return false
	}
	return ctx.symbolSharesAnyObjectID(b, aIDs)
}

func (ctx *Context) materializedFeatureObjects(sym *symbols.Symbol) map[int64]bool {
	var ids map[int64]bool
	if objs, ok := ctx.liveOccurrences(sym); ok {
		ids = make(map[int64]bool, len(objs))
		for _, obj := range objs {
			ids[obj.ID] = true
		}
	}
	for slot := range ctx.ensureFeatureSlotsBySymbol()[sym] {
		if ctx.instances[slot.inst.ID] != slot.inst || slot.inst.FeatureValues[slot.name] != slot.fv {
			continue
		}
		if slot.fv == nil || !slot.fv.Materialized || slot.fv.Feature == nil || slot.fv.Feature.Symbol != sym {
			continue
		}
		for _, id := range materializedObjectIDs(slot.fv) {
			if ids == nil {
				ids = make(map[int64]bool)
			}
			ids[id] = true
		}
	}
	return ids
}

func (ctx *Context) symbolSharesAnyObjectID(sym *symbols.Symbol, targetIDs map[int64]bool) bool {
	if sym == nil || len(targetIDs) == 0 {
		return false
	}
	if objs, ok := ctx.liveOccurrences(sym); ok {
		for _, obj := range objs {
			if targetIDs[obj.ID] {
				return true
			}
		}
	}
	for slot := range ctx.ensureFeatureSlotsBySymbol()[sym] {
		if ctx.instances[slot.inst.ID] != slot.inst || slot.inst.FeatureValues[slot.name] != slot.fv {
			continue
		}
		if slot.fv == nil || !slot.fv.Materialized || slot.fv.Feature == nil || slot.fv.Feature.Symbol != sym {
			continue
		}
		if featureValueHasAnyObjectID(slot.fv, targetIDs) {
			return true
		}
	}
	return false
}

func featureValueHasAnyObjectID(fv *FeatureValue, targetIDs map[int64]bool) bool {
	if id, ok := fv.Value.Object(); ok && targetIDs[id] {
		return true
	}
	switch fv.Values.Kind {
	case ValSequence:
		if seq := fv.Values.Sequence(); seq != nil {
			for _, elem := range seq.elements {
				if id, ok := elem.Object(); ok && targetIDs[id] {
					return true
				}
			}
		}
	case ValSet:
		if set := fv.Values.Set(); set != nil {
			for _, elem := range set.order {
				if id, ok := elem.Object(); ok && targetIDs[id] {
					return true
				}
			}
		}
	}
	return false
}

// materializedObjectIDs reads only already-materialized members without
// expanding lazy sequence tails.
func materializedObjectIDs(fv *FeatureValue) []int64 {
	var ids []int64
	if id, ok := fv.Value.Object(); ok {
		ids = append(ids, id)
	}
	switch fv.Values.Kind {
	case ValSequence:
		if seq := fv.Values.Sequence(); seq != nil {
			for _, elem := range seq.elements {
				if id, ok := elem.Object(); ok {
					ids = append(ids, id)
				}
			}
		}
	case ValSet:
		if set := fv.Values.Set(); set != nil {
			for _, elem := range set.order {
				if id, ok := elem.Object(); ok {
					ids = append(ids, id)
				}
			}
		}
	}
	return ids
}
