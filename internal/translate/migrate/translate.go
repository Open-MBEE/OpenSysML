package migrate

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
)

// This file reads opaque bodies where they stand in the model: it answers the
// translator's names from the swimlane, the behavior and the owning classifier,
// and turns a translation into the lines and report notes the writers emit.

// clockRead is the v2 expression reading the simulation clock: the current time
// of the occurrence's local clock, which every executor advances together.
const clockRead = "localClock.currentTime"

// bodyScope answers the names of one opaque body read at scope: a node or edge
// of an activity, a behavior, a constraint or a property's owner.
type bodyScope struct {
	m       *migration
	scope   *sysmlv1.Element
	lane    *lane
	clash   string // why no lane applies, when partitions of different dimensions hold the scope
	viaLane bool   // a name resolved against the lane's object
	clock   string // the clock variable the body reads and who names it; "" when it does not
	probe   bool   // an analysis asks what the names resolve to: nothing is spelled or recorded
	units   string // the first place of the body whose units are not checked; "" when all are
}

func (s *bodyScope) unchecked(note string) {
	if s.units == "" {
		s.units = note
	}
}

// bodyScope makes the scope an opaque body read at scope is translated in.
func (m *migration) bodyScope(scope *sysmlv1.Element) *bodyScope {
	l, clash := m.laneAt(scope)
	return &bodyScope{m: m, scope: scope, lane: l, clash: clash}
}

// laneAt is the partition e, a node, edge or pin of an activity, or something
// one owns, resolves names against; nil outside every partition, or with why
// none applies when partitions of different dimensions hold it.
func (m *migration) laneAt(e *sysmlv1.Element) (*lane, string) {
	ls, act := m.lanesAround(e)
	for cur := e; ls != nil && cur != act; cur = cur.Parent {
		h, role := ls.holder(m, cur)
		if l := ls.pick(h); l != nil {
			return l, ""
		}
		subject := "it"
		if role != "" {
			subject = "its " + role + " " + describe(h)
		}
		if why := ls.clashNote(h, subject); why != "" {
			return nil, why
		}
	}
	return nil, ""
}

// useLane records that a name at e resolved through lane l, the lane laneAt found.
func (m *migration) useLane(e *sysmlv1.Element, l *lane) {
	ls, act := m.lanesAround(e)
	for cur := e; ls != nil && cur != act; cur = cur.Parent {
		if ls.laneOf(m, cur) == l {
			ls.use(cur, l)
			return
		}
	}
	l.used = true
}

// lanesAround is the partition index of the activity e is inside, with the
// activity; nil when e is in none or is the activity itself.
func (m *migration) lanesAround(e *sysmlv1.Element) (*lanes, *sysmlv1.Element) {
	for cur := e; cur != nil; cur = cur.Parent {
		if cur.Type == "Activity" {
			if cur == e {
				return nil, nil
			}
			return m.lanesOf(cur), cur
		}
	}
	return nil, nil
}

// feature resolves a dotted name: `this` and the names of the lane's object
// first, then what the scope sees, each further step a feature of the last.
// The result is plural once any object the name reads through is, and a
// write through a collection is refused: it would reach several objects.
func (s *bodyScope) strictMigration() bool { return s.m.strict }

func (s *bodyScope) feature(path []string, write bool) (opaqueRef, *refusal) {
	m := s.m
	full := strings.Join(path, ".")
	a := s.featureAnchor(path, write)
	if a.refusal != nil {
		return opaqueRef{}, a.refusal
	}
	if a.res != nil {
		return *a.res, nil
	}
	expr, f, plural, carrier := a.expr, a.f, a.plural, a.carrier
	expr, f, plural, carrier, r := s.featureSteps(path, full, expr, f, plural, carrier)
	if r != nil {
		return opaqueRef{}, r
	}
	if path[0] == "this" && len(path) > 1 && !s.probe && m.selfContext(s.scope) == nil {
		// In a usage the object has no name: `this.f` spells bare — or through
		// the owning def where a nearer declaration shadows the name.
		expr = m.respellThis("this."+expr, s.scope)
	}
	if unreadableBounds(f) {
		return opaqueRef{}, boundsRefusal(f, full)
	}
	if dir, _ := parameterDirection(f); write && f.Type == "Parameter" && dir == "in" {
		return opaqueRef{}, &refusal{kind: refusedConstruct, token: full, why: "an in parameter is not assigned"}
	}
	if write && plural {
		return opaqueRef{}, &refusal{kind: refusedConstruct, token: full,
			why: carrier + " is a collection, so the assignment would write through several objects"}
	}
	if s.lane != nil && s.viaLane && !s.probe {
		m.useLane(s.scope, s.lane)
	}
	return opaqueRef{
		expr:     expr,
		dim:      m.dimensionOf(f, s.scope),
		scalar:   m.scalarBase(m.typedAs(f)),
		object:   m.nonScalar(m.typedAs(f)),
		plural:   plural || manyValued(f),
		optional: m.lacksValue(f),
		unset:    !plural && m.unsetFeature(f),
	}, nil
}

// unsetFeature reports whether f is a scalar property holding no value until
// assigned: one declaring neither a default nor that it admits none.
func (m *migration) unsetFeature(f *sysmlv1.Element) bool {
	return f.Type == "Property" && !manyValued(f) && !m.lacksValue(f) &&
		firstOwned(f, "defaultValue") == nil && m.scalarBase(m.typedAs(f)) != ""
}

// featureAnchor is what a dotted name's first step resolved to — the object and
// expression it reads — or the whole answer (res or refusal) when the name ends there.
type featureAnchor struct {
	expr    string
	f       *sysmlv1.Element
	plural  bool // whether the objects the name reads through are a collection
	carrier string
	res     *opaqueRef
	refusal *refusal
}

// featureAnchor resolves the first step of path: `this`, a pin, a lane feature or a
// member visible from the scope.
func (s *bodyScope) featureAnchor(path []string, write bool) featureAnchor {
	m := s.m
	full := strings.Join(path, ".")
	if path[0] == "this" {
		return s.thisAnchor(path, write)
	}
	if p, d := m.pinNamed(s.scope, path[0]); p != nil {
		if write && len(path) == 1 && d.dir == "in" {
			return featureAnchor{refusal: &refusal{kind: refusedConstruct, token: full, why: "an input pin is not assigned"}}
		}
		return featureAnchor{expr: writeName(d.name), f: p}
	}
	return s.scopeAnchor(path, write)
}

// thisAnchor resolves `this` to the lane's object when the lane represents one,
// else the context classifier.
func (s *bodyScope) thisAnchor(path []string, write bool) featureAnchor {
	m := s.m
	var a featureAnchor
	switch {
	case s.lane != nil && s.lane.expr != "" && s.lane.typ != nil:
		a.f, a.plural, a.carrier = s.lane.typ, s.lane.plural, s.lane.expr
		if !s.probe {
			a.expr = m.anchorExpr(s.lane.expr, s.scope)
		}
		s.viaLane = true
	case m.contextClassifier(s.scope) != nil:
		a.f = m.contextClassifier(s.scope)
		if !s.probe {
			a.expr = m.thisName(s.scope)
		}
		if c := m.selfContext(s.scope); c != nil {
			// `this` inside the def is the object its context parameter holds.
			a.f = c.classifier
		} else if len(path) > 1 {
			// Inside a usage of the object its features resolve bare: `this.f` is f.
			a.expr = ""
		}
	default:
		return featureAnchor{refusal: &refusal{kind: refusedContext, token: "this",
			why: "the body is in no classifier and its partition represents no object"}}
	}
	if len(path) == 1 {
		if write {
			return featureAnchor{refusal: &refusal{kind: refusedContext, token: "this", why: "the object itself is not assigned"}}
		}
		return featureAnchor{res: &opaqueRef{expr: a.expr, plural: a.plural}}
	}
	return a
}

// scopeAnchor resolves the first step of path to a lane feature, the simulation
// clock, or a member visible from the scope.
func (s *bodyScope) scopeAnchor(path []string, write bool) featureAnchor {
	m := s.m
	name := path[0]
	f, viaLane, hidden := s.lookup(name)
	if viaLane {
		s.viaLane = true
		a := featureAnchor{f: f, plural: s.lane.plural, carrier: s.lane.expr}
		if !s.probe {
			a.expr = joinDot(m.anchorExpr(s.lane.expr, s.scope), writeName(m.nameOf(f)))
		}
		return a
	}
	// The clock variable is the tool's global; any feature of that name shadows it.
	if by, clock := m.clockNames()[name]; clock && f == nil && hidden == nil && len(path) == 1 {
		if write {
			return featureAnchor{refusal: &refusal{kind: refusedConstruct, token: name, why: "the simulation clock is read, never assigned"}}
		}
		s.clock = name + ", " + by
		return featureAnchor{res: &opaqueRef{expr: clockRead, scalar: "Real"}}
	}
	switch {
	case f == nil && hidden != nil:
		return featureAnchor{refusal: &refusal{kind: refusedName, token: name,
			why: "it is private to " + qualifiedName(hidden.Parent)}}
	case f == nil:
		return featureAnchor{refusal: &refusal{kind: refusedName, token: name,
			why:     joinNotes("nothing visible from "+qualifiedName(seeingScope(s.scope))+" is called "+name, s.clash),
			unknown: s.clash == "" && !m.laneKnows(s.lane, name)}}
	case f.Role != "variable" && f.Type != "Property" && f.Type != "Port" && f.Type != "Parameter":
		return featureAnchor{refusal: &refusal{kind: refusedName, token: name,
			why: "it is " + kindOf(f) + " " + qualifiedName(f) + ", not a feature a body reads"}}
	}
	expr := writeName(m.nameOf(f))
	if f.Role == "variable" {
		if n, ok := m.nodeNames[f]; ok {
			expr = writeName(n)
		}
	}
	if s.probe {
		return featureAnchor{expr: expr, f: f}
	}
	if m.ownedByClassifier(f, s.scope) {
		expr = m.ownerPrefix(s.scope) + expr
	} else if c := m.selfContext(s.scope); c != nil {
		// A member of the object the def's context parameter is reads through it.
		if members, _ := m.membersOf(c.classifier, memberAny); members[name] == f {
			expr = m.contextSpelling(c, s.scope) + "." + expr
		}
	}
	return featureAnchor{expr: expr, f: f}
}

// lookup resolves a bare name at the scope to what a body reads by it: a
// feature of the lane's object when the lane has one so named, else the
// member the scope sees; hidden is the private member of the name that it
// does not see.
func (s *bodyScope) lookup(name string) (f *sysmlv1.Element, viaLane bool, hidden *sysmlv1.Element) {
	if lf := s.m.laneFeature(s.lane, name); lf != nil {
		return lf, true, nil
	}
	visible, hid := s.m.visibleFrom(s.scope)
	return visible[name], false, hid[name]
}

// readsFeatureOf reports whether a bare name at the scope reads the object of
// classifier c or a feature of it, resolved as a body's names are: `this` is
// the object of the classifier the scope is in; a pin of the scope's node bears
// the name first; a name the lane resolves reads the lane's object, which is
// that object or one of its parts; else the name reads the member the scope
// sees, when that is a feature of c.
func (s *bodyScope) readsFeatureOf(name string, c *sysmlv1.Element) bool {
	if name == "this" {
		return s.m.contextClassifier(s.scope) == c
	}
	if s.m.pinCalled(s.scope, name) != nil {
		return false
	}
	f, viaLane, _ := s.lookup(name)
	if f == nil || (f.Type != "Property" && f.Type != "Port") {
		return false
	}
	if viaLane {
		return s.m.contextClassifier(s.scope) == c
	}
	return s.m.hasFeature(c, f)
}

// namesRead lists the first step of every name the translator resolves reading
// body as the writer does — as the statements of an action, else as one
// expression — a local the body declares being none. ok is false when the
// translator does not read the body through: final then tells whether it
// refused the body for good, the writer keeping it as a comment, or the writer
// reads the body as v2 syntax instead, the language being none it translates.
func (s *bodyScope) namesRead(body, lang string, statements bool) (names []string, ok, final bool) {
	d := dialectOf(lang)
	if d == dialectNone || statements && !d.script() {
		return nil, false, false
	}
	r := &nameReads{s: s}
	var err *refusal
	if statements {
		_, _, err = translateStatements(body, lang, r)
	} else {
		_, err = translateExpr(body, lang, r, wanted{})
	}
	if err != nil {
		return nil, false, err.final(lang)
	}
	return r.names, true, false
}

// nameReads answers a body's names as the scope does, listing the first step
// of each; a pin of the scope's node, declared only when the node is written,
// answers as a value of no known type.
type nameReads struct {
	s     *bodyScope
	names []string
}

func (r *nameReads) strictMigration() bool { return r.s.strictMigration() }

func (r *nameReads) feature(path []string, write bool) (opaqueRef, *refusal) {
	if r.s.m.pinCalled(r.s.scope, path[0]) != nil {
		return opaqueRef{expr: strings.Join(path, ".")}, nil
	}
	r.names = append(r.names, path[0])
	return r.s.feature(path, write)
}

func (r *nameReads) shadows(name string) bool { return r.s.shadows(name) }

// shadows reports whether a declaration of name in the body would shadow a
// feature the scope reads by it, spelling nothing.
func (s *bodyScope) shadows(name string) bool {
	probe := *s
	probe.probe = true
	_, err := probe.feature([]string{name}, false)
	return err == nil
}

// featureSteps resolves each further step of path as a feature of the last object,
// tracking whether the name reads through a collection.
func (s *bodyScope) featureSteps(path []string, full, expr string, f *sysmlv1.Element, plural bool, carrier string) (string, *sysmlv1.Element, bool, string, *refusal) {
	m := s.m
	for _, step := range path[1:] {
		if unreadableBounds(f) {
			return expr, f, plural, carrier, boundsRefusal(f, full)
		}
		if !plural && manyValued(f) {
			plural, carrier = true, expr
		}
		typ := m.typedAs(f)
		if typ == nil {
			return expr, f, plural, carrier, &refusal{kind: refusedName, token: full,
				why: qualifiedName(f) + " has no type, so no feature " + step}
		}
		visible, hidden := m.membersOf(typ, memberAny)
		next := visible[step]
		switch {
		case next == nil && hidden[step] != nil:
			return expr, f, plural, carrier, &refusal{kind: refusedName, token: full,
				why: step + " is private to " + qualifiedName(hidden[step].Parent)}
		case next == nil:
			return expr, f, plural, carrier, &refusal{kind: refusedName, token: full,
				why: qualifiedName(f) + " has no feature " + step}
		case next.Type != "Property" && next.Type != "Port":
			return expr, f, plural, carrier, &refusal{kind: refusedName, token: full,
				why: step + " is " + kindOf(next) + ", not a feature a body reads"}
		}
		if expr != "" {
			expr += "."
		}
		expr += writeName(m.nameOf(next))
		f = next
	}
	return expr, f, plural, carrier, nil
}

// manyValued reports whether feature f is known to hold other than exactly one value.
func manyValued(f *sysmlv1.Element) bool {
	_, upper, ok := bounds(f)
	return ok && upper != 1
}

// unreadableBounds reports whether a multiplicity bound of f is not a literal
// number, so whether f holds one value or several cannot be told.
func unreadableBounds(f *sysmlv1.Element) bool {
	_, _, ok := bounds(f)
	return !ok
}

// boundsRefusal refuses a name read through f, whose multiplicity is unreadable.
func boundsRefusal(f *sysmlv1.Element, token string) *refusal {
	return &refusal{kind: refusedConstruct, token: token, why: boundsNote(f)}
}

func boundsNote(f *sysmlv1.Element) string {
	return "the multiplicity of " + qualifiedName(f) + " is not written in numbers, so whether it holds one value cannot be told"
}

// wantedOf is what a value of feature f must be: of the type f holds, and one value
// unless f is known to hold several (an unreadable multiplicity is written as one value).
func (m *migration) wantedOf(f *sysmlv1.Element) wanted {
	t := m.typedAs(f)
	if t == nil {
		t = m.inheritedType(f)
	}
	held, known := m.measureHeld(f)
	if in := m.inherited(f); t == nil && known && len(in.types) > 1 {
		t = in.types[0] // each of them a number of the one quantity in the one unit
	}
	return wanted{scalar: m.scalarBase(t), object: m.nonScalar(t), single: !manyValued(f), holder: featureHolds}.measuredAs(held)
}

// measureHeld is the measure of what f holds: of its type, of the one type it
// redefines or subsets, or the one quantity in one unit the several types it
// redefines or subsets all measure. known is false where no type says, they
// differ, or they are several of no unit, which nothing shows to be alike.
func (m *migration) measureHeld(f *sysmlv1.Element) (held measure, known bool) {
	if t := m.typedAs(f); t != nil {
		return m.measureOf(t), true
	}
	if f.Type != "Property" && f.Type != "Port" {
		return measure{}, false
	}
	in := m.inherited(f)
	if len(in.types) == 0 || in.depth > inheritedDepth {
		return measure{}, false
	}
	held = m.measureOf(in.types[0])
	if len(in.types) > 1 && held.unit == "" {
		return measure{}, false
	}
	for _, t := range in.types[1:] {
		if ms := m.measureOf(t); ms.value != held.value || ms.unit != held.unit {
			return measure{}, false
		}
	}
	return held, true
}

// inheritedDepth caps the redefinitions and subsettings read between an untyped
// property and the typed features it takes its type from.
const inheritedDepth = 1000

// inheritance is the types an untyped property reaches through what it redefines or
// subsets, nearest first, and how many of those lie on the longest way to one.
type inheritance struct {
	types []*sysmlv1.Element
	depth int
}

func (in *inheritance) take(from inheritance) {
	for _, t := range from.types {
		if !slices.Contains(in.types, t) {
			in.types = append(in.types, t)
		}
	}
	in.depth = max(in.depth, from.depth+1)
}

// inherited reads f's inheritance once: each property on the way is answered from
// what it redefines or subsets, and remembered, so a chain costs its length.
func (m *migration) inherited(f *sysmlv1.Element) inheritance {
	if got, ok := m.inheritances[f]; ok {
		return got
	}
	if m.inheritances == nil {
		m.inheritances = map[*sysmlv1.Element]inheritance{}
	}
	type step struct {
		at   *sysmlv1.Element
		next []*sysmlv1.Element
		got  inheritance
		cut  bool
	}
	path := []step{{at: f, next: m.inheritsFrom(f)}}
	open := map[*sysmlv1.Element]bool{f: true}
	for {
		top := &path[len(path)-1]
		if len(top.next) == 0 {
			done := *top
			path = path[:len(path)-1]
			delete(open, done.at)
			// What a cycle cut short is the whole answer only for the property asked about.
			if !done.cut || len(path) == 0 {
				m.inheritances[done.at] = done.got
			}
			if len(path) == 0 {
				return done.got
			}
			under := &path[len(path)-1]
			under.got.take(done.got)
			under.cut = under.cut || done.cut
			continue
		}
		r := top.next[0]
		top.next = top.next[1:]
		if open[r] {
			top.cut = true
		} else if typ := m.model.Ref(r, "type"); typ != nil {
			top.got.take(inheritance{types: []*sysmlv1.Element{typ}})
		} else if got, ok := m.inheritances[r]; ok {
			top.got.take(got)
		} else {
			open[r] = true
			path = append(path, step{at: r, next: m.inheritsFrom(r)})
		}
	}
}

// inheritsFrom is the written features f redefines, then those it subsets.
func (m *migration) inheritsFrom(f *sysmlv1.Element) []*sysmlv1.Element {
	var out []*sysmlv1.Element
	for _, role := range []string{"redefinedProperty", "subsettedProperty"} {
		for _, r := range m.model.Refs(f, role) {
			if m.written(r) && !(role == "redefinedProperty" && r.Parent == f.Parent) && !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
	}
	return out
}

// inheritedType is the one type an untyped property holds by the redefinitions and
// subsettings written for it: none when they disagree or lie too deep.
func (m *migration) inheritedType(f *sysmlv1.Element) *sysmlv1.Element {
	if f.Type != "Property" && f.Type != "Port" {
		return nil
	}
	if in := m.inherited(f); len(in.types) == 1 && in.depth <= inheritedDepth {
		return in.types[0]
	}
	return nil
}

// mixedTypesNote says why a value of untyped f is written without the type of what f
// redefines or subsets: those are of different types, or too far away; "" otherwise.
func (m *migration) mixedTypesNote(f *sysmlv1.Element) string {
	if m.typedAs(f) != nil || (f.Type != "Property" && f.Type != "Port") {
		return ""
	}
	in := m.inherited(f)
	if in.depth > inheritedDepth && len(in.types) > 0 {
		return describe(f) + " has no type of its own and more than " + strconv.Itoa(inheritedDepth) +
			" redefinitions or subsettings lie between it and a typed feature, so its value is written as it stands, without a unit"
	}
	if _, known := m.measureHeld(f); len(in.types) < 2 || known {
		return "" // of one type, or of several that measure one quantity in one unit
	}
	names := make([]string, len(in.types))
	for i, t := range in.types {
		names[i] = qualifiedName(t)
	}
	sort.Strings(names)
	return describe(f) + " has no type of its own and what it redefines or subsets is of different types (" +
		strings.Join(names, ", ") + "), so its value is written as it stands, in the unit of none of them"
}

// nonScalar names t, then every type generalizing it, when its values are
// known to be no scalar: an enumeration, a block or another classifier, or a
// value type whose every base is one such.
func (m *migration) nonScalar(t *sysmlv1.Element) []string {
	type known struct {
		names []string
		ok    bool
	}
	memo := map[*sysmlv1.Element]known{}
	var types func(*sysmlv1.Element) ([]string, bool)
	types = func(t *sysmlv1.Element) ([]string, bool) {
		if t == nil || t.IsProxy() || m.scalarBase(t) != "" {
			return nil, false
		}
		if k, seen := memo[t]; seen {
			return k.names, k.ok
		}
		memo[t] = known{}
		cat, _ := m.classify(t)
		switch cat {
		case catNone, catLibrary, catUnmapped:
			return nil, false
		}
		names := []string{m.v2Name(t)}
		for _, g := range t.Owned("generalization") {
			general, ok := types(m.model.Ref(g, "general"))
			if !ok && cat == catAttributeDef {
				return nil, false
			}
			names = append(names, general...)
		}
		memo[t] = known{names, true}
		return names, true
	}
	names, _ := types(t)
	return names
}

// typedAs is the classifier typing f: a pin's as declared, else its own type;
// for anything but a feature or pin, f itself, whose members are its own.
func (m *migration) typedAs(f *sysmlv1.Element) *sysmlv1.Element {
	if d, ok := m.pins[f]; ok {
		return d.typ
	}
	switch f.Type {
	case "Property", "Port", "Parameter", "InputPin", "OutputPin", "ValuePin", "ActionInputPin":
		return m.model.Ref(f, "type")
	}
	return f
}

// note says how the body's names were read, for the report entry of what it became.
func (s *bodyScope) note(lang string) string {
	note := ""
	if lang != "" {
		note = "the " + lang + " body is translated to v2"
	}
	if s.viaLane && s.lane != nil {
		note = joinNotes(note, "names resolve against "+strings.TrimPrefix(s.lane.note, "the partition represents "))
	}
	if s.clock != "" {
		note = joinNotes(note, "the clock variable "+s.clock+", reads the local clock")
	}
	return joinNotes(note, s.units)
}

// noted records on scope's report entry how a body read there was translated,
// unless scope is a classifier or package, whose entry is not about the body.
func (m *migration) noted(scope *sysmlv1.Element, note string) {
	m.notedAs(scope, Mapped, note)
}

// notedAs is noted with the verdict the body's translation earns.
func (m *migration) notedAs(scope *sysmlv1.Element, v Verdict, note string) {
	if note == "" || m.contextClassifier(scope) == scope {
		return
	}
	switch scope.Type {
	case "Package", "Model", "Profile":
		return
	}
	m.add(scope, v, "", note)
}

// translatedExpr translates an opaque body as one expression read at scope
// yielding what want asks for; the note is for the report and the refusal is
// returned when the body has no v2 form, with the v2 text checked to parse. A
// body the translator refuses is kept as a comment, so the context parameters
// spelling it marked used are unmarked again.
func (m *migration) translatedExpr(body, lang string, scope *sysmlv1.Element, want wanted) (expr, note string, err *refusal) {
	s := m.bodyScope(scope)
	marked := len(m.marked)
	expr, err = m.translateIn(body, lang, s, want.spelledAt(m, scope))
	if err != nil {
		m.unmark(marked)
		return "", "", err
	}
	return expr, s.note(lang), nil
}

// translateIn translates body as one expression whose names sc answers, with
// the v2 text checked to parse.
func (m *migration) translateIn(body, lang string, sc featureResolver, want wanted) (string, *refusal) {
	t, err := translateExpr(body, lang, sc, want)
	if err != nil {
		return "", err
	}
	return checkedExpr(body, want, t)
}

// translateTreeIn is translateIn for a lowered Expression tree's script text,
// the only body read admitting the KerML connectives xor and implies.
func (m *migration) translateTreeIn(body string, sc featureResolver, want wanted) (string, *refusal) {
	t, err := translateTreeExpr(body, sc, want)
	if err != nil {
		return "", err
	}
	return checkedExpr(body, want, t)
}

// checkedExpr spells t for want's scalar and checks the v2 text parses.
func checkedExpr(body string, want wanted, t translated) (string, *refusal) {
	expr := spellFor(want.scalar, t)
	if _, ok := parseExpr(expr); !ok {
		return "", &refusal{kind: refusedSyntax, token: body, why: "its translation " + strconv.Quote(expr) + " is not v2 expression syntax"}
	}
	return expr, nil
}

// translatedStatements translates an opaque body as the statements of an action
// body read at scope, each checked to parse; otherwise notes the assignments made
// only when a value read admitting none holds one and the console prints left out.
// As translatedExpr does, it unmarks what a refused body spelled.
func (m *migration) translatedStatements(body, lang string, scope *sysmlv1.Element) (lines []string, note, otherwise string, err *refusal) {
	s := m.bodyScope(scope)
	marked := len(m.marked)
	lines, notes, err := translateStatements(body, lang, s)
	if err == nil {
		for _, line := range lines {
			if !parseStatement(line) {
				err = &refusal{kind: refusedSyntax, token: body, why: "its translation " + strconv.Quote(line) + " is not v2 syntax"}
				break
			}
		}
	}
	if err != nil {
		m.unmark(marked)
		return nil, "", "", err
	}
	if note = s.note(lang); note == "" {
		note = "the body is translated to v2"
	}
	return lines, note, strings.Join(notes, "; "), nil
}

func durationBody(text string) (body string, scale float64, bare bool) {
	body = strings.TrimSpace(durationVariable.ReplaceAllString(strings.TrimSpace(text), ""))
	scale, bare = durationUnits[""], true
	if i := strings.LastIndexAny(body, " \t"); i >= 0 {
		if s, known := durationUnits[strings.ToLower(body[i+1:])]; known {
			body, scale, bare = strings.TrimSpace(body[:i]), s, false
		}
	}
	return body, scale, bare
}

// symbolicDuration reads a duration written as an expression, optionally
// followed by a time unit (`ditSetup s`, `t * 2 min`; none is milliseconds), as seconds read at scope.
func (m *migration) symbolicDuration(text, lang string, scope *sysmlv1.Element) (expr string, ok bool, note string) {
	body, scale, bare := durationBody(text)
	if body == "" {
		return "", false, "the duration has no expression"
	}
	expr, ok, note = m.behaviorExprAs(body, lang, scope, oneOf("Real", "the duration takes"))
	if !ok {
		return "", false, note
	}
	if scale != 1 {
		if strings.ContainsAny(expr, " (") {
			expr = "(" + expr + ")"
		}
		expr += " * " + realLiteral(scale)
	}
	note = "the duration " + strconv.Quote(strings.TrimSpace(text)) + " is read as the expression " + expr + ", in seconds"
	if bare {
		note += "; the expression" + bareDurationNote
	}
	return expr, true, note
}

// inSeconds writes expr as one quantity in seconds: `[SI::s]` binds to the primary
// before it, so a compound expression is parenthesized first.
func inSeconds(expr string) string {
	return inUnit(expr, "SI::s")
}

// parseStatement reports whether line parses, without diagnostics, as one
// member of an action body.
func parseStatement(line string) bool {
	src := source.New("probe.sysml", []byte("action def Probe { "+line+" }"))
	p := parser.New(src)
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 || len(root.Members) != 1 {
		return false
	}
	mem, ok := root.Members[0].(*ast.Membership)
	if !ok {
		return false
	}
	def, ok := mem.Member.(*ast.Definition)
	return ok && len(def.Members) == 1
}

// defaultClockName is what the simulation toolkit calls the clock variable
// when no configuration renames it.
const defaultClockName = "simtime"

// clockNames maps each name a SimulationConfig gives the clock variable to who
// names it, for the report. The simulation profile calls it simtime unless a
// configuration says otherwise; a document without the profile has no clock variable.
func (m *migration) clockNames() map[string]string {
	if m.clocks != nil {
		return m.clocks
	}
	m.clocks = map[string]string{}
	configs, profiled := m.simulationConfigs()
	for name, by := range clockNamers(configs) {
		if len(by) == 1 {
			m.clocks[name] = "named by the configuration " + qualifiedName(by[0])
		} else {
			m.clocks[name] = "named by " + strconv.Itoa(len(by)) + " simulation configurations"
		}
	}
	if profiled && len(m.clocks) == 0 {
		m.clocks[defaultClockName] = "the simulation profile's default name"
	}
	return m.clocks
}

// simulationConfigs lists the elements carrying a simulation configuration,
// and whether any element applies the simulation profile at all.
func (m *migration) simulationConfigs() (configs []*sysmlv1.Element, profiled bool) {
	var walk func(e *sysmlv1.Element)
	walk = func(e *sysmlv1.Element) {
		for _, s := range e.Stereotypes {
			switch {
			case isSimulationConfig(s):
				profiled = true
				configs = append(configs, e)
			case isSimulationProfile(s.Namespace):
				profiled = true
			}
		}
		for _, c := range e.Children {
			walk(c)
		}
	}
	for _, r := range m.model.Roots {
		walk(r)
	}
	sort.Slice(configs, func(i, j int) bool { return configs[i].ID < configs[j].ID })
	return configs, profiled
}

// clockNamers tallies which configurations name each clock variable.
func clockNamers(configs []*sysmlv1.Element) map[string][]*sysmlv1.Element {
	namers := map[string][]*sysmlv1.Element{}
	for _, e := range configs {
		for _, s := range e.Stereotypes {
			if !isSimulationConfig(s) {
				continue
			}
			name := strings.TrimSpace(s.Tag("timeVariableName"))
			if name == "" {
				name = defaultClockName
			}
			if !slices.Contains(namers[name], e) {
				namers[name] = append(namers[name], e)
			}
		}
	}
	return namers
}
