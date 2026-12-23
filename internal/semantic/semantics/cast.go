package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// TypeClassification is how far the types a value is of settle whether a target
// type classifies it, the question a CastExpression asks (KerML 1.1 §8.3.4.9).
type TypeClassification uint8

const (
	// ClassifiesNone is a target disjoint from every type the value is of, so no
	// value of those types is one of the target's.
	ClassifiesNone TypeClassification = iota
	// ClassifiesAll is a type of the value specializing the target, so every
	// value of that type is one of the target's.
	ClassifiesAll
	// ClassifiesSome is a target specializing a type of the value: some values of
	// that type are the target's and the value itself decides which.
	ClassifiesSome
)

// ClassifiesTypes reports how target classifies a value known to be of types.
func (m *Model) ClassifiesTypes(types []*symbols.Symbol, target *symbols.Symbol) TypeClassification {
	return m.classifiesTypes(types, target, nil)
}

// ClassifiesExact reports how target classifies a value exactly a typ, as a literal is. A target
// narrower than typ holds it only by composition: an intersection where every type it intersects
// holds it, a union where one it unions does, a difference where its first type does, and a
// subtype where such a supertype does (KerML 1.1 §8.4.3).
func (m *Model) ClassifiesExact(typ, target *symbols.Symbol) TypeClassification {
	verdict := m.ClassifiesTypes([]*symbols.Symbol{typ}, target)
	if verdict != ClassifiesNone && !m.ComposesExact(typ, target) {
		return ClassifiesNone
	}
	return verdict
}

// ComposesExact reports whether what composes target holds a value exactly a typ, where a
// type composed of nothing holds what the scalar it specializes does.
func (m *Model) ComposesExact(typ, target *symbols.Symbol) bool {
	read := exactRead{model: m, typ: typ, reading: map[*symbols.Symbol]bool{}, answered: map[*symbols.Symbol]exactHolding{}}
	return read.holds(target) == exactHeld
}

// IsComposed reports whether typ or a type it specializes unions, intersects or differences types.
func (m *Model) IsComposed(typ *symbols.Symbol) bool {
	for general := range m.eachSelfAndSupertype(typ) {
		if len(m.UnioningTypes(general))+len(m.IntersectingTypes(general))+len(m.DifferencingTypes(general)) > 0 {
			return true
		}
	}
	return false
}

// exactHolding is how a type answers for an exact value while the types composing it are read.
type exactHolding uint8

const (
	exactRefused exactHolding = iota
	exactHeld
	// exactReading is a type met again on the way to itself: it neither holds nor refuses.
	exactReading
)

// exactRead is one reading of ClassifiesExact for a value exactly a typ.
type exactRead struct {
	model *Model
	typ   *symbols.Symbol
	// reading holds the types on the way to the one being answered.
	reading map[*symbols.Symbol]bool
	// answered holds the answers that met no type being read, so a type shared by many is read once.
	answered map[*symbols.Symbol]exactHolding
	// met counts the types met again while being read.
	met int
}

// holds answers ClassifiesExact for one type. A supertype's union or difference that comes
// back to a type being read does not refuse: that type is what is being asked.
func (r *exactRead) holds(target *symbols.Symbol) exactHolding {
	if answer, ok := r.answered[target]; ok {
		return answer
	}
	if r.reading[target] {
		r.met++
		return exactReading
	}
	met := r.met
	r.reading[target] = true
	answer := r.composes(target)
	delete(r.reading, target)
	if r.met == met {
		r.answered[target] = answer
	}
	return answer
}

// composes answers holds from what target and its supertypes are composed of.
func (r *exactRead) composes(target *symbols.Symbol) exactHolding {
	m := r.model
	// A scalar the type specializes holds what a feature typed by it does, and refuses the
	// rest whatever else composes the type.
	want, got := m.PrimTypeOf(target), m.PrimTypeOf(r.typ)
	scalar := want != PrimUnknown && got != PrimUnknown
	widens := scalar && PrimConforms(got, want)
	// A difference subtracting its own first type holds no value, nor does a type specializing it.
	for general := range m.eachSelfAndSupertype(target) {
		if m.SubtractsItsFirstType(general) {
			return exactRefused
		}
	}
	switch verdict := m.ClassifiesTypes([]*symbols.Symbol{r.typ}, target); {
	case verdict == ClassifiesAll && !m.IsComposed(target):
		return exactHeld
	case scalar && !widens, verdict == ClassifiesNone && !widens:
		return exactRefused
	}
	// reading is whether a type target intersects is itself being read, so target cannot answer.
	composed, reading := false, false
	for general := range m.eachSelfAndSupertype(target) {
		answer, composes := r.composedBy(general, general == target)
		switch answer {
		case exactRefused:
			return exactRefused
		case exactReading:
			reading = true
		}
		composed = composed || composes
	}
	if reading {
		return exactReading
	}
	if composed || widens {
		return exactHeld
	}
	return exactRefused
}

// composedBy answers for the types composing general, target itself (own) or a supertype of it: refused when one
// refuses the value, reading when a type target intersects is itself being read, and whether any composes general.
func (r *exactRead) composedBy(general *symbols.Symbol, own bool) (exactHolding, bool) {
	m := r.model
	answer := exactHeld
	intersects, differences := m.IntersectingTypes(general), m.DifferencingTypes(general)
	for _, operand := range intersects {
		switch r.holds(operand) {
		case exactRefused:
			return exactRefused, false
		case exactReading:
			if own {
				answer = exactReading
			}
		}
	}
	composed := len(intersects) > 0
	// A type a difference subtracts refuses the value when every value of the literal's type is its.
	for _, subtracted := range differences[min(1, len(differences)):] {
		if m.Classifies(subtracted, r.typ) {
			return exactRefused, false
		}
	}
	// Of a union's types one must hold the value; of a difference's, the first.
	for _, operands := range [][]*symbols.Symbol{m.UnioningTypes(general), differences[:min(1, len(differences))]} {
		if len(operands) == 0 {
			continue
		}
		switch held := r.oneHolds(operands); {
		case held == exactHeld:
			composed = true
		case held == exactRefused || own:
			return exactRefused, false
		}
	}
	return answer, composed
}

// oneHolds answers for types of which one must hold the value.
func (r *exactRead) oneHolds(operands []*symbols.Symbol) exactHolding {
	answer := exactRefused
	for _, operand := range operands {
		switch r.holds(operand) {
		case exactHeld:
			return exactHeld
		case exactReading:
			answer = exactReading
		}
	}
	return answer
}

// Classifies reports whether every value of typ is one of target's.
func (m *Model) Classifies(target, typ *symbols.Symbol) bool {
	return m.ClassifiesTypes([]*symbols.Symbol{typ}, target) == ClassifiesAll
}

// ClassifiesDeclared reports whether every value declared of typ is one of target's. A
// declared type does not place a value outside a type target subtracts, so a difference never does.
func (m *Model) ClassifiesDeclared(target, typ *symbols.Symbol) bool {
	return m != nil && m.classifiesDeclared(target, typ, nil)
}

// classifiesDeclared answers ClassifiesDeclared clause by clause: any type target unions and
// every type it intersects or is declared to specialize must classify typ; composing holds the targets being
// read, as classifiesComposed keeps it.
func (m *Model) classifiesDeclared(target, typ *symbols.Symbol, composing map[*symbols.Symbol]bool) bool {
	if target == nil || typ == nil {
		return false
	}
	if m.Conforms(typ, target) {
		return true
	}
	unions, intersects := m.UnioningTypes(target), m.IntersectingTypes(target)
	if len(unions)+len(intersects) == 0 || len(m.DifferencingTypes(target)) > 1 {
		return false
	}
	if throughSupertype, reading := composing[target]; reading {
		return throughSupertype
	}
	if composing == nil {
		composing = make(map[*symbols.Symbol]bool)
	}
	composing[target] = false
	defer delete(composing, target)
	classifies := func(operand *symbols.Symbol) bool { return m.classifiesDeclared(operand, typ, composing) }
	fails := func(operand *symbols.Symbol) bool { return !classifies(operand) }
	if (len(unions) > 0 && !slices.ContainsFunc(unions, classifies)) || slices.ContainsFunc(intersects, fails) {
		return false
	}
	defer ThroughSupertype(composing)()
	return !slices.ContainsFunc(m.DeclaredSupertypes(target), fails)
}

// classifiesTypes answers ClassifiesTypes; composing holds the composed targets
// being read, as classifiesComposed keeps it.
func (m *Model) classifiesTypes(
	types []*symbols.Symbol, target *symbols.Symbol, composing map[*symbols.Symbol]bool,
) TypeClassification {
	if m == nil || target == nil {
		return ClassifiesNone
	}
	verdict := ClassifiesNone
	for _, typ := range types {
		if typ == nil {
			continue
		}
		if m.unionOnlyByKind(typ, target) {
			verdict = ClassifiesSome
			continue
		}
		if m.Conforms(typ, target) {
			// A type subtracted somewhere in the target still excludes the value.
			if m.excludes(types, target, composing) {
				return ClassifiesNone
			}
			return ClassifiesAll
		}
		if m.Conforms(target, typ) || m.unionMemberClassifies(types, typ, target, composing) {
			verdict = ClassifiesSome
		}
	}
	composed, ok := m.classifiesComposed(types, target, composing)
	if !ok || composed == ClassifiesNone {
		return verdict
	}
	if composed == ClassifiesAll || verdict == ClassifiesNone {
		return composed
	}
	return verdict
}

// UnionMemberClassifies reports whether a value of all of types may be one of target's because one of them unions,
// directly or through the unions it unions, a type target conforms to: a `U unions A1, A2` may be an A1.
func (m *Model) UnionMemberClassifies(types []*symbols.Symbol, target *symbols.Symbol) bool {
	return m != nil && target != nil && slices.ContainsFunc(types, func(typ *symbols.Symbol) bool {
		return typ != nil && m.unionMemberClassifies(types, typ, target, nil)
	})
}

// RulesOut reports whether target holds no value of all of types: it subtracts, or is disjoint from, one of them.
func (m *Model) RulesOut(types []*symbols.Symbol, target *symbols.Symbol) bool {
	return m != nil && target != nil && (m.excludes(types, target, nil) || m.disjointFromAny(types, target, nil))
}

// unionMemberClassifies answers UnionMemberClassifies for typ, one of types: a target that subtracts or is disjoint
// from a type the value is of holds none of its values. composing is as classifiesComposed keeps it.
func (m *Model) unionMemberClassifies(
	types []*symbols.Symbol, typ, target *symbols.Symbol, composing map[*symbols.Symbol]bool,
) bool {
	return m.unionsSupertypeOf(typ, target, nil) && !m.excludes(types, target, composing) &&
		!m.disjointFromAny(types, target, nil)
}

// unionsSupertypeOf reports whether typ unions, directly or through the unions it unions, a type target conforms
// to; seen holds the unions already read.
func (m *Model) unionsSupertypeOf(typ, target *symbols.Symbol, seen map[*symbols.Symbol]bool) bool {
	for _, member := range m.UnioningTypes(typ) {
		if member == nil || seen[member] {
			continue
		}
		if seen == nil {
			seen = make(map[*symbols.Symbol]bool)
		}
		seen[member] = true
		if m.Conforms(target, member) || m.unionsSupertypeOf(member, target, seen) {
			return true
		}
	}
	return false
}

// disjointFromAny reports whether no value of target is of one of types: target, or a type it intersects, is
// disjoint from it, or every type target unions is; read holds the answer for each target read, false while reading.
func (m *Model) disjointFromAny(types []*symbols.Symbol, target *symbols.Symbol, read map[*symbols.Symbol]bool) bool {
	if answer, ok := read[target]; ok || target == nil {
		return answer
	}
	if slices.ContainsFunc(types, func(typ *symbols.Symbol) bool { return m.Disjoint(target, typ) }) {
		return true
	}
	if read == nil {
		read = make(map[*symbols.Symbol]bool)
	}
	read[target] = false
	disjoint := func(operand *symbols.Symbol) bool { return m.disjointFromAny(types, operand, read) }
	joint := func(operand *symbols.Symbol) bool { return !disjoint(operand) }
	unions := m.UnioningTypes(target)
	read[target] = slices.ContainsFunc(m.IntersectingTypes(target), disjoint) ||
		(len(unions) > 0 && !slices.ContainsFunc(unions, joint))
	return read[target]
}

// unionOnlyByKind reports whether a union conforms to target only through the base its kind implies, which
// a member of another kind is not of: `datatype SA unions A, String` holds an A, no DataValue (KerML 1.1 §8.4.4.2).
func (m *Model) unionOnlyByKind(typ, target *symbols.Symbol) bool {
	if len(m.UnioningTypes(typ)) == 0 || symbols.KeyOf(typ) == symbols.KeyOf(target) || m.IsTopType(target) {
		return false
	}
	return m.Conforms(typ, target) && !m.unionConforms(typ, target, nil) &&
		!slices.ContainsFunc(m.DeclaredSupertypes(typ), func(general *symbols.Symbol) bool {
			return m.Conforms(general, target)
		})
}

// classifiesComposed reads a target composed of other types — a union, an
// intersection or a difference (KerML 1.0 §8.3.3) — as those types classify: the
// values of a union are those of any of its types, of an intersection those of
// every type, of a difference those of the first that are none of the rest.
//
// composing holds the targets being read, so a composition naming itself does not recur. A
// target met again through its own operands adds no value; one met again through a supertype
// (true) holds, since the specialization only restates what the composition already says
// (`class Vehicle unions Car, Boat; class Car :> Vehicle unions Sedan, SUV`).
func (m *Model) classifiesComposed(
	types []*symbols.Symbol, target *symbols.Symbol, composing map[*symbols.Symbol]bool,
) (TypeClassification, bool) {
	unions, intersects, differences := m.UnioningTypes(target),
		m.IntersectingTypes(target), m.DifferencingTypes(target)
	if len(unions)+len(intersects)+len(differences) == 0 {
		return ClassifiesNone, false
	}
	if throughSupertype, reading := composing[target]; reading {
		if throughSupertype {
			return ClassifiesAll, true
		}
		return ClassifiesNone, false
	}
	if composing == nil {
		composing = make(map[*symbols.Symbol]bool)
	}
	composing[target] = false
	defer delete(composing, target)

	// Every composition of a type constrains its values, so all of them must hold.
	constraints := make([]TypeClassification, 0, 3)
	if len(unions) > 0 {
		constraints = append(constraints, classifiesAny(m.classifiesEach(types, unions, composing)))
	}
	if len(intersects) > 0 {
		constraints = append(constraints, classifiesAll(m.classifiesEach(types, intersects, composing)))
	}
	if len(differences) > 0 {
		constraints = append(constraints, classifiesExcept(m.classifiesEach(types, differences, composing)))
	}
	// A composed type is still one of every type it is declared to specialize (KerML 1.1
	// §8.4.3); the base its kind implies says nothing of the types it composes.
	if generals := m.DeclaredSupertypes(target); len(generals) > 0 {
		defer ThroughSupertype(composing)()
		constraints = append(constraints, classifiesAll(m.classifiesEach(types, generals, composing)))
	}
	return classifiesAll(constraints), true
}

// ThroughSupertype marks every target being read as met again through a supertype from
// here on, and returns the call that takes the marks back.
func ThroughSupertype(reading map[*symbols.Symbol]bool) func() {
	var marked []*symbols.Symbol
	for target, through := range reading {
		if !through {
			reading[target] = true
			marked = append(marked, target)
		}
	}
	return func() {
		for _, target := range marked {
			reading[target] = false
		}
	}
}

// excludes reports whether target or a type it is one of the values of subtracts a
// type the value is of: a difference subtracts it, an intersection or a
// specialization is of a type that does, a union is of nothing else. reading holds
// the targets being read so a cycle terminates.
func (m *Model) excludes(
	types []*symbols.Symbol, target *symbols.Symbol, reading map[*symbols.Symbol]bool,
) bool {
	return m != nil && m.excludesRead(types, target, reading, &exclusions{settled: make(map[*symbols.Symbol]bool)})
}

// exclusions is one reading of excludes: the targets it has settled, so a type many paths reach is read once,
// and whether the reading under way was cut short at a target still being read, which leaves a target found
// to exclude nothing unsettled.
type exclusions struct {
	settled map[*symbols.Symbol]bool
	cut     bool
}

func (m *Model) excludesRead(
	types []*symbols.Symbol, target *symbols.Symbol, reading map[*symbols.Symbol]bool, read *exclusions,
) bool {
	if target == nil {
		return false
	}
	if settled, ok := read.settled[target]; ok {
		return settled
	}
	if _, met := reading[target]; met {
		read.cut = true
		return false
	}
	if !m.subtracts(target) {
		return false
	}
	if reading == nil {
		reading = make(map[*symbols.Symbol]bool)
	}
	reading[target] = false
	excluded := m.excludesThrough(types, target, reading, read)
	delete(reading, target)
	if excluded || !read.cut {
		read.settled[target] = excluded
	}
	return excluded
}

// excludesThrough answers excludes for a target being read, clause by clause.
func (m *Model) excludesThrough(
	types []*symbols.Symbol, target *symbols.Symbol, reading map[*symbols.Symbol]bool, read *exclusions,
) bool {
	differences := m.DifferencingTypes(target)
	for _, subtracted := range differences[min(1, len(differences)):] {
		if m.classifiesTypes(types, subtracted, reading) == ClassifiesAll {
			return true
		}
	}
	for _, group := range [][]*symbols.Symbol{m.DirectSupertypes(target), m.IntersectingTypes(target)} {
		for _, super := range group {
			if m.excludesRead(types, super, reading, read) {
				return true
			}
		}
	}
	unions := m.UnioningTypes(target)
	for _, operand := range unions {
		if !m.excludesRead(types, operand, reading, read) {
			return false
		}
	}
	return len(unions) > 0
}

// subtracts reports whether target, or a supertype, intersection or union operand excludes
// reads through, is a difference subtracting a type; memoized once the closure is settled.
func (m *Model) subtracts(target *symbols.Symbol) bool {
	defer m.own(target).LeaveDoc()
	if cached, ok := m.subtracting[target]; ok {
		return cached
	}
	m.resolver.Enter()
	visited := map[*symbols.Symbol]bool{target: true}
	queue := []*symbols.Symbol{target}
	found, provisional := false, false
	for len(queue) > 0 && !found {
		cur := queue[0]
		queue = queue[1:]
		found = len(m.DifferencingTypes(cur)) > 1
		supers := m.DirectSupertypes(cur)
		provisional = provisional || m.supersUnstable(cur)
		for _, group := range [][]*symbols.Symbol{supers, m.IntersectingTypes(cur), m.UnioningTypes(cur)} {
			for _, next := range group {
				if next != nil && !visited[next] {
					visited[next] = true
					queue = append(queue, next)
				}
			}
		}
	}
	if m.resolver.Leave() && !provisional {
		journal(m, m.subtracting, target, target.Decl)
		m.subtracting[target] = found
	}
	return found
}

// classifiesEach classifies types by each of a composition's operands in order.
func (m *Model) classifiesEach(
	types, operands []*symbols.Symbol, composing map[*symbols.Symbol]bool,
) []TypeClassification {
	out := make([]TypeClassification, 0, len(operands))
	for _, operand := range operands {
		out = append(out, m.classifiesTypes(types, operand, composing))
	}
	return out
}

// classifiesAny is how a union of the classified types classifies: a value one of
// them classifies is one of the union's.
func classifiesAny(verdicts []TypeClassification) TypeClassification {
	out := ClassifiesNone
	for _, v := range verdicts {
		if v == ClassifiesAll {
			return ClassifiesAll
		}
		if v == ClassifiesSome {
			out = ClassifiesSome
		}
	}
	return out
}

// classifiesAll is how an intersection of the classified types classifies: only a
// value every one of them classifies is one of the intersection's.
func classifiesAll(verdicts []TypeClassification) TypeClassification {
	out := ClassifiesAll
	for _, v := range verdicts {
		if v == ClassifiesNone {
			return ClassifiesNone
		}
		if v == ClassifiesSome {
			out = ClassifiesSome
		}
	}
	return out
}

// classifiesExcept is how a difference of the classified types classifies: a value
// of the first that none of the rest classifies.
func classifiesExcept(verdicts []TypeClassification) TypeClassification {
	if len(verdicts) == 0 || verdicts[0] == ClassifiesNone {
		return ClassifiesNone
	}
	out := verdicts[0]
	for _, v := range verdicts[1:] {
		if v == ClassifiesAll {
			return ClassifiesNone
		}
		if v == ClassifiesSome {
			out = ClassifiesSome
		}
	}
	return out
}

// MayShareValues reports whether a cast from a value of typ to target can select
// anything: either type classifies values of the other, or one is composed of a
// type that does — a value of `Wheeled unions Car, Truck` may well be a Car.
func (m *Model) MayShareValues(target, typ *symbols.Symbol) bool {
	return m.mayShareValues(target, typ, nil)
}

func (m *Model) mayShareValues(
	target, typ *symbols.Symbol, reading map[[2]*symbols.Symbol]bool,
) bool {
	if m == nil || target == nil || typ == nil || reading[[2]*symbols.Symbol{target, typ}] {
		return false
	}
	if m.ClassifiesTypes([]*symbols.Symbol{typ}, target) != ClassifiesNone {
		return true
	}
	if reading == nil {
		reading = make(map[[2]*symbols.Symbol]bool)
	}
	pair := [2]*symbols.Symbol{target, typ}
	reading[pair] = true
	defer delete(reading, pair)
	for _, kind := range []ast.RelationshipKind{ast.RelUnions, ast.RelIntersects} {
		for _, operand := range m.composedOperands(typ, kind) {
			if m.mayShareValues(target, operand, reading) {
				return true
			}
		}
		// A type composed of one the source relates to may hold its values too.
		for _, operand := range m.composedOperands(target, kind) {
			if m.mayShareValues(operand, typ, reading) {
				return true
			}
		}
	}
	if subtracted := m.DifferencingTypes(target); len(subtracted) > 0 {
		if m.mayShareValues(subtracted[0], typ, reading) {
			return true
		}
	}
	return m.differenceMayShareValues(target, m.DifferencingTypes(typ), reading)
}

// differenceMayShareValues reads a source difference: only the first type's values
// are its own, and none of them is a value of the types it subtracts.
func (m *Model) differenceMayShareValues(
	target *symbols.Symbol, operands []*symbols.Symbol, reading map[[2]*symbols.Symbol]bool,
) bool {
	if len(operands) == 0 || !m.mayShareValues(target, operands[0], reading) {
		return false
	}
	for _, subtracted := range operands[1:] {
		if m.Classifies(subtracted, target) {
			return false
		}
	}
	return true
}
