package runtime

import (
	"maps"
	"slices"
	"sync/atomic"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A value is order-dependent when an unresolved choice point may have left it
// different, directly or through what was computed from it. The run keeps, per
// place written, the choice points its value now stands on: a choice seeds the
// places its conflicting alternatives touch (classifyChoice), and every later
// move writes its targets with what its reads stand on — the union over the
// places its footprint reads, with the control it runs under (a guard read, a
// branch drawn), everything when the footprint is dynamic — so a write that
// reads nothing order-dependent clears the places it rewrites. The mark follows
// the data dependence KerML leaves open: successions (Performances.kerml) and
// send-before-accept (Transfers.kerml) order moves, and only what no such
// HappensBefore (Occurrences.kerml) orders stands open.
//
// A set of choice points is a sorted, duplicate-free []int64 never written once
// shared, so places, values and captures stand on one set (design/scheduling.md).

// choiceSerials numbers the choice points a context classifies, so a mark names
// a choice independently of where the run's notes keep it. The sequence is the
// context's own and is never rewound: a serial drawn on a path a restore
// abandoned is not drawn again, and a choice point's serial stays above every
// serial of the sets it joins. A context whose notes another reports draws from
// that context's sequence (NewDeclaredReaderIn), and one a held image is
// materialized into draws above the serials the image carries.
type choiceSerials struct {
	last atomic.Int64
}

// next is the serial of the next choice point; no serial is 0.
func (s *choiceSerials) next() int64 {
	return s.last.Add(1)
}

// atLeast raises the sequence so the next serial is above n.
func (s *choiceSerials) atLeast(n int64) {
	for {
		last := s.last.Load()
		if last >= n || s.last.CompareAndSwap(last, n) {
			return
		}
	}
}

// markSeed is what a choice point left when it was noted: the instant drawn at,
// whether the clock orders its alternatives against later moves, and the names
// it touched.
type markSeed struct {
	at      float64
	clocked bool
	touched []lower.Place
	owner   *Instance
}

// orderMark is one place and the choice points its value stands on.
type orderMark struct {
	place lower.Place
	by    []int64
}

type featureMarkKey struct {
	inst *Instance
	fv   *FeatureValue
}

type writtenPlaceKey struct {
	serial int64
	sym    *symbols.Symbol
	via    *symbols.Symbol
	name   string
}

func makeWrittenPlaceKey(serial int64, p lower.Place) writtenPlaceKey {
	if p.Sym != nil {
		return writtenPlaceKey{serial: serial, sym: p.Sym, via: p.Via}
	}
	return writtenPlaceKey{serial: serial, via: p.Via, name: p.Name}
}

// orderMarks is what the run's values stand on, by place written.
type orderMarks struct {
	entries       []orderMark
	seeds         map[int64]markSeed
	objects       objectMarks
	writtenPlaces map[writtenPlaceKey]bool
}

// clone is the marks by value, for a capture to restore; the sets are shared,
// being never written.
func (m orderMarks) clone() orderMarks {
	out := orderMarks{entries: slices.Clone(m.entries)}
	if m.seeds != nil {
		out.seeds = make(map[int64]markSeed, len(m.seeds))
		for s, seed := range m.seeds {
			out.seeds[s] = seed
		}
	}
	out.objects = m.objects.clone()
	if m.writtenPlaces != nil {
		out.writtenPlaces = maps.Clone(m.writtenPlaces)
	}
	return out
}

// objectMark is one feature of an object and the choice points its value stands on.
type objectMark struct {
	key featureMarkKey
	by  []int64
}

// objectMarks is what the features written on objects stand on, in the order first
// written: a run writing few is scanned, one writing more than objectMarkScanLimit indexed.
type objectMarks struct {
	list  []objectMark
	index map[featureMarkKey]int
}

// objectMarkScanLimit is how many marks are found by scanning before an index is kept.
const objectMarkScanLimit = 8

func (o *objectMarks) at(key featureMarkKey) (int, bool) {
	if o.index != nil {
		i, ok := o.index[key]
		return i, ok
	}
	i := slices.IndexFunc(o.list, func(m objectMark) bool { return m.key == key })
	return i, i >= 0
}

// get is what the feature stands on, and whether a write of it was recorded.
func (o *objectMarks) get(key featureMarkKey) ([]int64, bool) {
	if i, ok := o.at(key); ok {
		return o.list[i].by, true
	}
	return nil, false
}

func (o *objectMarks) set(key featureMarkKey, by []int64) {
	if i, ok := o.at(key); ok {
		o.list[i].by = by
		return
	}
	o.list = append(o.list, objectMark{key: key, by: by})
	switch {
	case o.index != nil:
		o.index[key] = len(o.list) - 1
	case len(o.list) > objectMarkScanLimit:
		o.index = make(map[featureMarkKey]int, 2*len(o.list))
		for i, m := range o.list {
			o.index[m.key] = i
		}
	}
}

func (o objectMarks) clone() objectMarks {
	return objectMarks{list: slices.Clone(o.list), index: maps.Clone(o.index)}
}

func (m *orderMarks) setObject(key featureMarkKey, by []int64) {
	m.objects.set(key, by)
}

func (m *orderMarks) recordWrittenPlace(serial int64, p lower.Place) {
	if m.writtenPlaces == nil {
		m.writtenPlaces = make(map[writtenPlaceKey]bool)
	}
	m.writtenPlaces[makeWrittenPlaceKey(serial, p)] = true
}

func (m *orderMarks) hasWrittenPlace(serial int64, p lower.Place) bool {
	return m.writtenPlaces[makeWrittenPlaceKey(serial, p)]
}

// clockedChoice reports whether the kind's alternatives are moves of the shared
// clock's instant: the run orders none of that instant's moves against them, so
// what they touched stands until the clock advances, whatever else writes it there.
func clockedChoice(kind ChoiceKind) bool {
	switch kind {
	case ChoiceRegionOrder, ChoiceDueOrder, choiceDispatchOrder,
		choiceEntryOrder, choiceExitOrder, choiceStepOrder, choiceEntryStep:
		return true
	}
	return false
}

// seed marks what the choice touched as standing on it, at the instant now.
func (m *orderMarks) seed(c ChoicePoint, now float64) {
	m.seedFor(c, now, nil)
}

// seedFor records a choice point's touched places and performing object.
func (m *orderMarks) seedFor(c ChoicePoint, now float64, owner *Instance) {
	if c.Independent || c.serial == 0 || len(c.touched) == 0 {
		return
	}
	if m.seeds == nil {
		m.seeds = make(map[int64]markSeed)
	}
	m.seeds[c.serial] = markSeed{at: now, clocked: clockedChoice(c.Kind), touched: c.touched, owner: owner}
	by := []int64{c.serial}
	// Places that stood on one set before stand on one set after: it is joined once.
	var from, joined []int64
	joinedFrom := false
	for _, p := range c.touched {
		i := slices.IndexFunc(m.entries, func(e orderMark) bool { return e.place == p })
		if i < 0 {
			m.entries = append(m.entries, orderMark{place: p, by: by})
			continue
		}
		if !joinedFrom || !sameSerials(m.entries[i].by, from) {
			from, joinedFrom = m.entries[i].by, true
			joined = unionSerials(from, by)
		}
		m.entries[i].by = joined
	}
}

// of is what a read of the place stands on: every entry the place may name.
func (m *orderMarks) of(p lower.Place, alike func(p, q lower.Place) bool) []int64 {
	var out []int64
	for _, e := range m.entries {
		if e.place.Conflicts(p) && alike(e.place, p) {
			out = unionSerials(out, e.by)
		}
	}
	return out
}

// at is what the one declaration the place names stands on, the marks a rewrite
// of the place replaces; a read, which may reach same-named places, uses of.
func (m *orderMarks) at(p lower.Place, alike func(p, q lower.Place) bool) []int64 {
	var out []int64
	for _, e := range m.entries {
		if samePlace(e.place, p) && alike(e.place, p) {
			out = unionSerials(out, e.by)
		}
	}
	return out
}

// all is every choice point some value stands on, what a dynamic read may reach.
func (m *orderMarks) all() []int64 {
	var out []int64
	for _, e := range m.entries {
		out = unionSerials(out, e.by)
	}
	return out
}

// rewrite sets what a write of the place leaves it standing on: by, and what a
// choice drawn at this instant of the clock left on it, which the write is not
// ordered after. Only the place itself is rewritten: a same-named place of
// another declaration may hold a different value, which the write leaves as it was.
func (m *orderMarks) rewrite(p lower.Place, by []int64, now float64, alike func(p, q lower.Place) bool) []int64 {
	return m.rewriteWithActive(p, by, now, nil, alike)
}

func (m *orderMarks) rewriteWithActive(p lower.Place, by []int64, now float64, active []int64, alike func(p, q lower.Place) bool) []int64 {
	kept := by
	entries := m.entries[:0]
	for _, e := range m.entries {
		if !samePlace(e.place, p) || !alike(e.place, p) {
			entries = append(entries, e)
			continue
		}
		var left []int64
		for _, s := range e.by {
			if seed, ok := m.seeds[s]; ok && touchesPlace(seed.touched, p) &&
				((seed.clocked && seed.at == now) || slices.Contains(active, s)) {
				left = append(left, s)
			}
		}
		kept = unionSerials(kept, left)
	}
	// A place written stays listed, bare: it witnesses that its node performed.
	m.entries = append(entries, orderMark{place: p, by: kept})
	return kept
}

// performed reports whether a node of the name has written a place of its own:
// a qualified name reports the node's pin precisely only then, else what the
// enclosing feature of the name stands on, which an unperformed node's pin reads.
func (m *orderMarks) performed(node string) bool {
	for _, e := range m.entries {
		if e.place.Node.Named() && e.place.Node.Graph.NodeName(e.place.Node.ID) == node {
			return true
		}
	}
	return false
}

// samePlace reports whether two places certainly name one value: the same
// declaration, or the same name where neither is resolved to one. A place that may
// merely conflict (Place.Conflicts) is read conservatively, never rewritten.
func samePlace(p, q lower.Place) bool {
	if p.Node.Named() && q.Node.Named() && p.Node != q.Node {
		return false
	}
	if p.State.Named() || q.State.Named() {
		return p.State == q.State
	}
	if p.Sym != nil || q.Sym != nil {
		return p.Sym == q.Sym
	}
	return p.Name == q.Name
}

// standingOn is the choice points a value stands on, among those live: the marks
// on every place named reports as the value's, a state's activity aside.
func (m *orderMarks) standingOn(live map[int64]bool, named func(lower.Place) bool) int {
	return m.standingOnFor(live, func(p lower.Place, _ int64, _ *Instance) bool { return named(p) })
}

func (m *orderMarks) standingOnFor(live map[int64]bool, match func(lower.Place, int64, *Instance) bool) int {
	var found []int64
	for _, e := range m.entries {
		if e.place.State.Named() {
			continue
		}
		for _, s := range e.by {
			if live[s] && match(e.place, s, m.seeds[s].owner) {
				found = unionSerials(found, []int64{s})
			}
		}
	}
	return len(found)
}

func touchesPlace(touched []lower.Place, p lower.Place) bool {
	for _, t := range touched {
		if t.Conflicts(p) {
			return true
		}
	}
	return false
}

// unionSerials is the union of two sorted, duplicate-free sets: an operand itself
// where that operand is the union, else a fresh set, by one merge of the two.
func unionSerials(a, b []int64) []int64 {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if a[i] > b[j] {
			break
		}
		if a[i] == b[j] {
			j++
		}
		i++
	}
	if j == len(b) {
		return a
	}
	if len(a) == 0 || sameSerials(a, b) {
		return b
	}
	if a[len(a)-1] < b[0] {
		if len(b) == 1 {
			return appendSerial(a, b[0])
		}
		return concatSerials(a, b)
	}
	if b[len(b)-1] < a[0] {
		return concatSerials(b, a)
	}
	n, i, j := 0, 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] < b[j]:
			i++
		case a[i] > b[j]:
			j++
		default:
			i++
			j++
		}
		n++
	}
	n += len(a) - i + len(b) - j
	if n == len(a) {
		return a
	}
	if n == len(b) {
		return b
	}
	out := make([]int64, 0, n)
	i, j = 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] < b[j]:
			out = append(out, a[i])
			i++
		case a[i] > b[j]:
			out = append(out, b[j])
			j++
		default:
			out = append(out, a[i])
			i++
			j++
		}
	}
	out = append(out, a[i:]...)
	return append(out, b[j:]...)
}

// concatSerials is the union of two sets where every serial of a is below every
// serial of b.
func concatSerials(a, b []int64) []int64 {
	out := make([]int64, 0, len(a)+len(b))
	out = append(out, a...)
	return append(out, b...)
}

// appendSerial joins one serial above a set's own: in place by an atomic claim of
// the zero slot past the longest set of its array (no serial is 0), else afresh.
func appendSerial(a []int64, s int64) []int64 {
	if n := len(a); n < cap(a) {
		grown := a[:n+1]
		if atomic.CompareAndSwapInt64(&grown[n], 0, s) {
			return grown
		}
	}
	out := make([]int64, len(a)+1, 2*len(a)+2)
	copy(out, a)
	out[len(a)] = s
	return out
}

// sameSerials reports whether two sets are one set: the same serials in the
// same memory, or both empty.
func sameSerials(a, b []int64) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

// underControl runs what follows under the choice points the serials name — a
// guard read standing on them, a branch drawn among alternatives — until
// releaseControl of what it returns; every write made meanwhile stands on them too.
// A choice point already in control — an inner branch whose condition stands on
// the one it runs under — is not added again.
func (ctx *Context) underControl(serials []int64) int {
	n := len(ctx.controls)
	for _, s := range serials {
		if _, held := ctx.controlHeld[s]; held {
			continue
		}
		if ctx.controlHeld == nil {
			ctx.controlHeld = make(map[int64]struct{})
		}
		ctx.controlHeld[s] = struct{}{}
		ctx.controls = append(ctx.controls, s)
	}
	if len(ctx.controls) != n {
		ctx.controlSet = nil
	}
	return n
}

// releaseControl ends the control underControl returned n for.
func (ctx *Context) releaseControl(n int) {
	if n == len(ctx.controls) {
		return
	}
	for _, s := range ctx.controls[n:] {
		delete(ctx.controlHeld, s)
	}
	ctx.controls = ctx.controls[:n]
	ctx.controlSet = nil
}

func (ctx *Context) withTransitionChoices(serials []int64) int {
	n := len(ctx.activeTransitionChoices)
	ctx.activeTransitionChoices = append(ctx.activeTransitionChoices, serials...)
	return n
}

func (ctx *Context) releaseTransitionChoices(n int) {
	if n < len(ctx.activeTransitionChoices) {
		ctx.activeTransitionChoices = ctx.activeTransitionChoices[:n]
	}
}

// controlling is the set of choice points the move under way stands on by
// control, kept until the controls change.
func (ctx *Context) controlling() []int64 {
	if ctx.controlSet == nil && len(ctx.controls) > 0 {
		ctx.controlSet = slices.Clone(ctx.controls)
		slices.Sort(ctx.controlSet)
	}
	return ctx.controlSet
}

// standingOf is what a move with the footprint reads stands on: the control it
// runs under and the marks of every place it reads, every mark where the
// declarations do not decide the places and dynamicAll holds.
func (ctx *Context) standingOf(fp lower.Footprint, dynamicAll bool) []int64 {
	return ctx.readStanding(ctx.controlling(), fp, dynamicAll, nil)
}

func (ctx *Context) standingOfFor(self *Instance, fp lower.Footprint, dynamicAll bool) []int64 {
	return ctx.readStandingFor(self, ctx.controlling(), fp, dynamicAll, nil)
}

func (ctx *Context) readPlace(r lower.Place, via *symbols.Symbol) lower.Place {
	if via != nil && r.Via == nil && !r.Node.Named() && !r.Local {
		r.Via = via
	}
	return ctx.placeOf(r)
}

// readStanding unions onto deps the marks of every place the footprint reads,
// every mark where the declarations do not decide the places and dynamicAll holds.
func (ctx *Context) readStanding(deps []int64, fp lower.Footprint, dynamicAll bool, via *symbols.Symbol) []int64 {
	marks := &ctx.run.marks
	if fp.Dynamic && dynamicAll {
		return unionSerials(deps, marks.all())
	}
	for _, r := range fp.Reads {
		deps = unionSerials(deps, marks.of(ctx.readPlace(r, via), ctx.heldAlike))
	}
	return deps
}

func (ctx *Context) instanceOwnsFeature(inst *Instance, p lower.Place) bool {
	if inst == nil {
		return false
	}
	for _, fv := range inst.FeatureValues {
		if fv != nil && fv.Feature != nil && ctx.featureMatchesPlace(fv.Feature, p) {
			return true
		}
	}
	return false
}

func (ctx *Context) readStandingFor(inst *Instance, deps []int64, fp lower.Footprint, dynamicAll bool, via *symbols.Symbol) []int64 {
	if inst == nil {
		return ctx.readStanding(deps, fp, dynamicAll, via)
	}
	marks := &ctx.run.marks
	if fp.Dynamic && dynamicAll {
		for _, e := range marks.entries {
			for _, s := range e.by {
				owner := marks.seeds[s].owner
				if owner == nil || owner == inst || ctx.reachableFrom(inst, owner) || ctx.reachableFrom(owner, inst) {
					deps = unionSerials(deps, []int64{s})
				}
			}
		}
		return deps
	}
	for _, r := range fp.Reads {
		p := ctx.readPlace(r, via)
		var viaTargets []*Instance
		viaResolved := false
		if p.Via != nil {
			viaTargets, viaResolved = ctx.viaTargetsUnder(inst, p.Via)
		}
		ownsOwn := p.Via == nil && ctx.instanceOwnsFeature(inst, p)
		matchedObj := false
		for _, mark := range marks.objects.list {
			key, by := mark.key, mark.by
			if key.inst == nil || key.fv == nil || key.fv.Feature == nil {
				continue
			}
			if !ctx.featureMatchesPlace(key.fv.Feature, p) {
				continue
			}
			if p.Via != nil {
				if viaResolved {
					if !slices.Contains(viaTargets, key.inst) {
						continue
					}
				} else if objs, ok := ctx.liveOccurrences(p.Via); ok {
					if !slices.Contains(objs, key.inst) {
						continue
					}
				} else if !(key.inst == inst || ctx.reachableFrom(inst, key.inst) || ctx.reachableFrom(key.inst, inst)) {
					continue
				}
				deps = unionSerials(deps, by)
				matchedObj = true
				continue
			}
			if ownsOwn {
				if key.inst == inst {
					deps = unionSerials(deps, by)
					matchedObj = true
				}
				continue
			}
			if key.inst == inst || ctx.reachableFrom(key.inst, inst) || (p.Sym != nil && ctx.reachableFrom(inst, key.inst)) {
				deps = unionSerials(deps, by)
				matchedObj = true
			}
		}
		if matchedObj {
			continue
		}
		if p.Via != nil && viaResolved && len(viaTargets) == 0 {
			continue
		}
		for _, e := range marks.entries {
			if !e.place.Conflicts(p) || !ctx.heldAlike(e.place, p) {
				continue
			}
			if p.Via != nil && e.place.Via != nil && e.place.Via != p.Via && !ctx.partsKnownToShareObject(e.place.Via, p.Via) {
				continue
			}
			if ownsOwn && e.place.Via != nil {
				continue
			}
			for _, s := range e.by {
				if marks.hasWrittenPlace(s, e.place) {
					continue
				}
				owner := marks.seeds[s].owner
				if ownsOwn {
					if owner == nil || owner == inst {
						deps = unionSerials(deps, []int64{s})
					}
					continue
				}
				if owner == nil || owner == inst || ctx.reachableFrom(inst, owner) || ctx.reachableFrom(owner, inst) {
					deps = unionSerials(deps, []int64{s})
				}
			}
		}
	}
	return deps
}

// deriveMarks records what a feature valued by an expression stands on as its
// value is derived: the marks of the places the expression reads, as a write
// computed from them would. Deriving is a read, not a move, so it stands on no
// control; a derivation reading nothing order-dependent clears the mark, as a
// clean write does.
// For a feature of an object held via a feature, the expression's bare names
// are that object's own, held the same way.
func (ctx *Context) deriveMarks(inst *Instance, fv *FeatureValue, place lower.Place, scope *symbols.Scope, value ast.Node) {
	if place.Name == "" || value == nil {
		return
	}
	fp := ctx.model.expressionFootprint(scope, value)
	by := ctx.readStandingFor(inst, nil, fp, true, place.Via)
	if inst != nil && fv != nil {
		ctx.writeMarksFor([]lower.Place{place}, by, []featureMarkKey{{inst: inst, fv: fv}})
		return
	}
	ctx.writeMarks([]lower.Place{place}, by)
}

// placeOf is the place as the run holds it: a parameter of the action performed,
// which its footprint leaves to whichever node performs the action, is that node's pin.
func (ctx *Context) placeOf(p lower.Place) lower.Place {
	if !p.Node.Named() && ctx.performing.Named() && ctx.performingParams[p.Sym] {
		p.Node, p.Local = ctx.performing, true
	}
	return p
}

// performingNode runs what follows as the performance of node, none for a run of
// its own, until the function returned is called; params are the performed
// action's own parameters, the node's pins.
func (ctx *Context) performingNode(node lower.FlowNode, params map[*symbols.Symbol]bool) func() {
	savedNode, savedParams := ctx.performing, ctx.performingParams
	ctx.performing, ctx.performingParams = node, params
	return func() { ctx.performing, ctx.performingParams = savedNode, savedParams }
}

// propagateMarks records a move with the footprint made: what it wrote stands on
// what it read. A probe's preview is not a run.
func (ctx *Context) propagateMarks(self *Instance, fp lower.Footprint, dynamicAll bool, written []featureMarkKey) {
	if ctx.probes > 0 {
		return
	}
	if len(fp.Writes) == 0 {
		if fp.Dynamic && len(written) > 0 {
			by := ctx.standingOfFor(self, fp, dynamicAll)
			for _, key := range written {
				if key.fv != nil && key.fv.Feature != nil {
					ctx.run.marks.setObject(key, by)
				}
			}
		}
		return
	}
	ctx.writeMarksFor(fp.Writes, ctx.standingOfFor(self, fp, dynamicAll), written)
}

// writeMarks records writes of the places standing on the serials.
func (ctx *Context) writeMarks(places []lower.Place, by []int64) {
	ctx.writeMarksFor(places, by, nil)
}

func (ctx *Context) writeMarksFor(places []lower.Place, by []int64, written []featureMarkKey) {
	if ctx.probes > 0 {
		return
	}
	for _, w := range places {
		p := ctx.placeOf(w)
		kept := ctx.run.marks.rewriteWithActive(p, by, ctx.clock.now, ctx.activeTransitionChoices, ctx.rewriteAlikeFor(p))
		for _, key := range written {
			if key.fv != nil && key.fv.Feature != nil && ctx.featureMatchesPlace(key.fv.Feature, p) {
				ctx.run.marks.setObject(key, kept)
				for _, s := range kept {
					ctx.run.marks.recordWrittenPlace(s, p)
				}
			}
		}
	}
}

// acceptMarks records the places an accept bound from a message: they stand on
// what the message's payload stood on where it was sent, and on the control here.
func (ctx *Context) acceptMarks(places []lower.Place, dependence []int64) {
	ctx.writeMarks(places, unionSerials(ctx.controlling(), dependence))
}

// liveChoices is the serials of the run's unresolved choice points.
func (ctx *Context) liveChoices() map[int64]bool {
	live := make(map[int64]bool)
	for _, n := range ctx.run.notes {
		if c, ok := n.(ChoicePoint); ok && !c.Independent && c.serial != 0 {
			live[c.serial] = true
		}
	}
	return live
}

// commonReach is the nodes every one of the successions reaches: where a token
// stands past them, which succession it took no longer decides its path.
func commonReach(graph *lower.ActionGraph, successors []lower.ActionEdge) map[NodeRef]bool {
	var common map[NodeRef]bool
	for _, edge := range successors {
		reached := make(map[NodeRef]bool)
		work := []program.NodeID{edge.TargetID}
		for len(work) > 0 {
			n := work[len(work)-1]
			work = work[:len(work)-1]
			at := NodeRef{Graph: graph, ID: n}
			if reached[at] {
				continue
			}
			reached[at] = true
			for _, out := range graph.EdgesOf(n) {
				work = append(work, out.TargetID)
			}
		}
		if common == nil {
			common = reached
			continue
		}
		for n := range common {
			if !reached[n] {
				delete(common, n)
			}
		}
	}
	return common
}

func (ctx *Context) rewriteAlikeFor(target lower.Place) func(lower.Place, lower.Place) bool {
	var (
		computed bool
		targetID map[int64]bool
	)
	return func(p, q lower.Place) bool {
		if p.Via == q.Via {
			return true
		}
		if p.Via == nil || q.Via == nil {
			return false
		}
		if q.Via == target.Via {
			if !computed {
				computed = true
				targetID = ctx.materializedFeatureObjects(target.Via)
			}
			if len(targetID) == 0 {
				return false
			}
			return ctx.symbolSharesAnyObjectID(p.Via, targetID)
		}
		return ctx.partsKnownToShareObject(p.Via, q.Via)
	}
}

// heldAlike reports whether two places of one declaration may hold one value in
// this run: yes unless each is reached through a part and the two parts denote no
// object in common (`left.raw` beside `right.raw`; `twin = cell` denote one).
func (ctx *Context) heldAlike(p, q lower.Place) bool {
	if p.Via == nil || q.Via == nil || p.Via == q.Via {
		return true
	}
	return ctx.partsShareObject(p.Via, q.Via)
}

// partsShareObject reports whether the objects two features denote overlap, true
// where the run does not know what either denotes.
func (ctx *Context) partsShareObject(a, b *symbols.Symbol) bool {
	as, ok := ctx.liveOccurrences(a)
	if !ok {
		return true
	}
	bs, ok := ctx.liveOccurrences(b)
	if !ok {
		return true
	}
	for _, x := range as {
		for _, y := range bs {
			if x == y {
				return true
			}
		}
	}
	return false
}
