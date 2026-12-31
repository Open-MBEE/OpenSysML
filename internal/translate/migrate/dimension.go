package migrate

import (
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
)

// dimension is what the number an expression yields measures. A v1 value of a
// value type in a unit is a plain number understood in that unit, so v1 adds
// a mass and 5 as two numbers; v2 adds quantities, and a number beside one must
// be stated in its unit.
type dimension struct {
	// quantity names the quantity value the expression yields, "" for a plain number.
	quantity string
	// unit is the library unit its number is in, "" when the unit is not kept;
	// spelled refers to that unit from where the expression is written.
	unit, spelled string
	// derived marks a quantity no one library unit is known to state: a product,
	// a quotient or a function of quantities.
	derived bool
	// stated marks a derived quantity the expression itself writes in a unit,
	// `5 [SI::kg]`: a quantity for certain, where a quotient may be a number.
	stated bool
	// authored marks what is made of a number the body states in a unit: v2
	// syntax v1 never read, left to v2 to check.
	authored bool
	// untyped marks what a feature holds whose type does not say: one of no
	// type, or one redefining or subsetting features that measure differently.
	// It takes anything handed to it, and what is made of it is left as written.
	untyped bool
	// reduced is the unit the number is in over base units, where known: of a
	// quantity in a kept unit and of a product, quotient or whole power of such.
	reduced reduction
	// cancelled marks a number in no unit that units cancelling left, `m / n`:
	// as a branch it is not stated in the other branch's unit.
	cancelled bool
	// either is what each branch of a conditional yields, where they differ:
	// only the run decides which, so each is judged on its own.
	either []dimension
	// known is what the typed branches of a conditional yield, where another
	// branch holds what no type says: a binding still refuses one of another dimension.
	known []dimension
	// beyond marks a value of more branches than are followed, which is not written beside or into a measured one.
	beyond bool
	// present, where the value may be none, writes it with only its number stated in a unit.
	present func(in dimension) string
}

var (
	derivedDimension = dimension{derived: true}
	// unfollowed is a value of more branches than are followed.
	unfollowed = dimension{untyped: true, beyond: true}
)

const tooManyBranches = "its conditionals come to more than sixteen different units, which are not each checked"

// plain reports whether the expression yields a number in no unit.
func (d dimension) plain() bool { return d.quantity == "" && !d.derived }

// held names the dimension for a refusal.
func (d dimension) held() string {
	switch {
	case len(d.either) != 0:
		return "a value whose branches come to different units"
	case d.stated:
		return "a quantity the expression states in a unit"
	case d.derived && d.reduced.known:
		return "a value that comes to " + d.reduced.shown()
	case d.derived:
		return "a quantity no one library unit states"
	case d.quantity == "":
		return "a number in no unit"
	case d.unit == "":
		return d.quantity + " whose unit is not kept"
	}
	return d.quantity + " in " + d.unit
}

// branches are the dimensions d may be: its own, or one of each branch it is made of.
func (d dimension) branches() []dimension {
	if len(d.either) == 0 {
		return []dimension{d}
	}
	return d.either
}

// sameAs reports whether d and other are one dimension known to come to one unit.
func (d dimension) sameAs(other dimension) bool {
	l, r := d.reduction(), other.reduction()
	return d.is(other) && l.known == r.known && (!l.known || l.same(r) && l.sameDimension(r) && maps.Equal(l.ones, r.ones))
}

// maxBranches bounds the dimensions kept of nested conditionals; a value of more is not written beside a measured one.
const maxBranches = 16

// anyOf is the dimension of a value that is one of all: theirs where they agree.
func anyOf(all []dimension) dimension {
	var distinct []dimension
	authored := false
	for _, d := range all {
		if d.untyped {
			return dimension{untyped: true}
		}
		authored = authored || d.stated || d.authored
		if !slices.ContainsFunc(distinct, d.sameAs) {
			distinct = append(distinct, d)
		}
	}
	switch {
	case len(distinct) == 1:
		return distinct[0]
	case len(distinct) > maxBranches:
		return dimension{derived: true, authored: authored, beyond: true}
	}
	return dimension{derived: true, authored: authored, either: distinct}
}

// across is the dimension f makes of each pairing of what left and right may be.
func across(left, right dimension, f func(l, r dimension) dimension) dimension {
	var all []dimension
	for _, l := range left.branches() {
		for _, r := range right.branches() {
			all = append(all, f(l, r))
		}
	}
	return anyOf(all)
}

// branched is the dimension of a conditional's branches, of which the run takes
// one: a number beside a quantity a type states is stated in its unit, as v1
// read both as numbers; branches that differ otherwise are each kept.
func branched(left, right dimension) (result dimension, stateLeft, stateRight bool) {
	if left.beyond || right.beyond {
		return unfollowed, false, false
	}
	if left.untyped || right.untyped {
		var known []dimension
		for _, side := range []dimension{left, right} {
			if side.untyped {
				known = append(known, side.known...)
			} else {
				known = append(known, side.branches()...)
			}
		}
		if known = distinctOf(known); len(known) > maxBranches {
			return unfollowed, false, false
		}
		return dimension{untyped: true, known: known}, false, false
	}
	states := func(plain, measured dimension) bool {
		return plain.plain() && !plain.cancelled && len(measured.either) == 0 &&
			measured.quantity != "" && !measured.derived && measured.unit != ""
	}
	switch {
	case states(left, right):
		return right, true, false
	case states(right, left):
		return left, false, true
	}
	return anyOf(append(left.branches(), right.branches()...)), false, false
}

// alike is the dimension of two values an operator takes as numbers of one
// unit: the sides of a sum, a difference, a comparison. state says which plain
// side is to be stated in the other's unit, and why is the refusal when v2
// would not read the two as v1 does; each branch of a conditional is read on its own.
func alike(left, right dimension) (result dimension, stateLeft, stateRight bool, why string) {
	if left.beyond || right.beyond {
		return dimension{}, false, false, tooManyBranches
	}
	if left.untyped || right.untyped {
		return alikeKnown(left, right)
	}
	if len(left.either) == 0 && len(right.either) == 0 {
		return alikeOne(left, right)
	}
	var all, lefts []dimension
	var unstated []int
	stated, plainOnly := 0, true
	for _, l := range left.branches() {
		for _, r := range right.branches() {
			d, sl, sr, why := alikeOne(l, r)
			if why != "" {
				return dimension{}, false, false, why
			}
			if sl || sr {
				stated++
				stateLeft, stateRight = sl, sr
				// Of a unit of dimension one only the coherent one reads a plain number as v1 does, `1` as 1 rad.
				plainOnly = plainOnly && d.reduction().known && d.reduction().same(plainReduction)
				unstated = append(unstated, len(all))
				lefts = append(lefts, l)
			}
			all = append(all, d)
		}
	}
	switch {
	case stated == 0 || stated == len(all) && anyOf(all).unit != "":
		return anyOf(all), stateLeft && stated != 0, stateRight && stated != 0, ""
	case plainOnly:
		// v2 adds a number in no unit and a quantity of dimension one as they are, to what the left one is.
		for i, at := range unstated {
			if all[at] = lefts[i]; lefts[i].plain() {
				all[at] = dimension{cancelled: true}
			}
		}
		return anyOf(all), false, false, ""
	}
	return dimension{}, false, false, "a number in no unit stands beside " + anyOf(append(left.branches(), right.branches()...)).held() + ", so no one unit states it"
}

// alikeOne is alike of two values that are each of one dimension.
// knownOf is what is known of the branches of d: all of them, or those with a stated type.
func knownOf(d dimension) []dimension {
	if d.untyped {
		return d.known
	}
	return d.branches()
}

// acrossKnown is what f makes of each known branch of left and of right, in a value of no stated type.
func acrossKnown(left, right dimension, f func(l, r dimension) dimension) dimension {
	result := dimension{untyped: true}
	for _, l := range knownOf(left) {
		for _, r := range knownOf(right) {
			result.known = append(result.known, f(l, r).branches()...)
		}
		if result.known = distinctOf(result.known); len(result.known) > maxBranches {
			return unfollowed
		}
	}
	return result
}

// distinctOf is all without the dimensions that repeat an earlier one.
func distinctOf(all []dimension) []dimension {
	var distinct []dimension
	for _, d := range all {
		if !slices.ContainsFunc(distinct, d.sameAs) {
			distinct = append(distinct, d)
		}
	}
	return distinct
}

// alikeKnown sets a value with a branch of no stated type beside another: the
// branches that are known are each read beside the other side as the run takes one.
func alikeKnown(left, right dimension) (result dimension, stateLeft, stateRight bool, why string) {
	result = dimension{untyped: true}
	for _, l := range knownOf(left) {
		for _, r := range knownOf(right) {
			d, sl, sr, why := alikeOne(l, r)
			measured := l
			if l.plain() {
				measured = r
			}
			one := measured.reduction()
			switch {
			case l.plain() != r.plain() && (sl || sr) && one.known && one.same(plainReduction):
				// v2 adds a number in no unit and a quantity in the coherent unit of dimension one as they are, to what the left one is.
				if d = l; l.plain() {
					d = dimension{cancelled: true}
				}
			case l.plain() != r.plain() && why != "" && one.known && one.term.Dimensionless():
				d = measured
			case why != "":
				return dimension{}, false, false, why
			case sl || sr:
				return dimension{}, false, false, "a number in no unit stands beside " + measured.held() + " on one branch and a value of no stated type on another, so no one unit states it"
			}
			result.known = append(result.known, d.branches()...)
		}
		if result.known = distinctOf(result.known); len(result.known) > maxBranches {
			return dimension{}, false, false, tooManyBranches
		}
	}
	return result, false, false, ""
}

func alikeOne(left, right dimension) (result dimension, stateLeft, stateRight bool, why string) {
	switch {
	case left.untyped || right.untyped:
		return dimension{untyped: true}, false, false, ""
	case left.plain() && right.plain():
		return dimension{cancelled: left.cancelled || right.cancelled}, false, false, ""
	case left.plain() || right.plain():
		measured := left
		if left.plain() {
			measured = right
		}
		if one := measured.reduced; (measured.stated || measured.authored) && one.known && one.term.Dimensionless() {
			// v2 adds a plain number to a quantity stated in a unit of dimension one, `1 [SI::rad] + 2`,
			// and the sum is what its left side is.
			if left.plain() {
				return dimension{cancelled: true}, false, false, ""
			}
			return made(one, measured), false, false, ""
		}
		if measured.derived || measured.unit == "" {
			return dimension{}, false, false, "a number in no unit stands beside " + measured.held() + ", so it has no unit to be stated in"
		}
		return measured, left.plain(), right.plain(), ""
	case left.derived || right.derived:
		if why := unlike(left, right); why != "" {
			return dimension{}, false, false, why
		}
		if left.stated || left.authored || right.stated || right.authored {
			// The body states the unit: v2 converts the sum, in the dimension known of either side.
			known := left.reduction()
			if !known.known {
				known = right.reduction()
			}
			return made(known, left, right), false, false, ""
		}
		if left.derived {
			return right, false, false, ""
		}
		return left, false, false, ""
	case left.quantity != right.quantity || left.unit != right.unit:
		return dimension{}, false, false, left.held() + " stands beside " + right.held() + ", which v1 reads as two plain numbers and v2 does not"
	}
	return left, false, false, ""
}

// scaled is the dimension of left op right for a multiplicative operator: a
// quantity times or over a plain number is still that quantity in its unit.
func scaled(op string, left, right dimension) dimension {
	if left.beyond || right.beyond {
		return unfollowed
	}
	if !left.untyped && !right.untyped && (len(left.either) != 0 || len(right.either) != 0) {
		return across(left, right, func(l, r dimension) dimension { return scaled(op, l, r) })
	}
	switch {
	case left.untyped || right.untyped:
		return acrossKnown(left, right, func(l, r dimension) dimension { return scaled(op, l, r) })
	case left.plain() && right.plain():
		return dimension{cancelled: left.cancelled || right.cancelled}
	case right.plain() && !left.derived && (op == "*" || op == "/"):
		return left
	case left.plain() && !right.derived && op == "*":
		return right
	}
	if op != "*" && op != "/" {
		return made(reduction{}, left, right)
	}
	sign := 1.0
	if op == "/" {
		sign = -1
	}
	return made(left.reduction().combined(right.reduction(), sign), left, right)
}

// made is the dimension of what an operator makes of quantities, which comes
// to r: a number in no unit where the units cancel, as v2 evaluates it.
func made(r reduction, of ...dimension) dimension {
	d := dimension{derived: true, reduced: r}
	for _, operand := range of {
		d.authored = d.authored || operand.stated || operand.authored
	}
	// Units the body states cancel at any scale, which v2 converts: `1 [SI::kg] / 1 [SI::g]` is 1000.
	if r.decided() && (r.same(plainReduction) || d.authored && r.sameDimension(plainReduction)) {
		return dimension{cancelled: true}
	}
	return d
}

// is reports whether d and other are one dimension; a unit has one reduction.
func (d dimension) is(other dimension) bool {
	return d.quantity == other.quantity && d.unit == other.unit && d.spelled == other.spelled &&
		d.derived == other.derived && d.stated == other.stated && d.authored == other.authored &&
		d.untyped == other.untyped
}

// reduction is the unit d's number is in, reduced over base units.
func (d dimension) reduction() reduction {
	if d.plain() {
		return plainReduction
	}
	return d.reduced
}

// powered is the dimension of base raised to exponent, a whole number where whole.
func powered(base, exponent dimension, power string, whole bool) dimension {
	if base.beyond || exponent.beyond {
		return unfollowed
	}
	if !base.untyped && !exponent.untyped && (len(base.either) != 0 || len(exponent.either) != 0) {
		return across(base, exponent, func(b, e dimension) dimension { return powered(b, e, power, whole) })
	}
	switch {
	case base.untyped || exponent.untyped:
		return acrossKnown(base, exponent, func(b, e dimension) dimension { return powered(b, e, power, whole) })
	case base.plain() && exponent.plain():
		return dimension{cancelled: base.cancelled}
	case !exponent.plain() || !whole:
		return made(reduction{}, base, exponent)
	}
	n, err := strconv.Atoi(power)
	if err != nil {
		return made(reduction{}, base)
	}
	return made(base.reduction().raised(n), base)
}

// unlike refuses two values an operator takes as numbers of one unit, one of
// them a product, a quotient or a power, where both are known to come to different units.
func unlike(left, right dimension) string {
	l, r := left.reduction(), right.reduction()
	switch {
	case !l.known || !r.known:
		return ""
	case !l.sameDimension(r):
		return left.held() + " stands beside " + right.held() + ", which v1 reads as two plain numbers and v2 does not"
	case left.stated || left.authored || right.stated || right.authored:
		return ""
	case !l.same(r):
		return left.held() + " stands beside " + right.held() + ", which v2 converts to one unit and v1 reads as they are"
	}
	return ""
}

// derivedInto refuses value, a product, a quotient or a power of quantities,
// where it is known to come to another unit than the one target is known to hold.
func derivedInto(token string, target dimension, value translated) *refusal {
	got, want := value.dim.reduced, target.reduction()
	switch {
	case !got.known || !want.known:
		return nil
	case !got.sameDimension(want):
		return &refusal{kind: refusedType, token: token,
			why: "the value comes to " + got.shown() + ", which is not " + wantedAs(target)}
	case target.plain() && len(got.ones) != 0:
		// What is left in a unit of dimension one v2 keeps a quantity, which a number is not.
		return &refusal{kind: refusedType, token: token,
			why: "the value comes to " + got.shown() + ", which v2 keeps a quantity and is not " + wantedAs(target)}
	case !got.decided() || value.dim.stated || value.dim.authored:
		return nil
	case !got.same(want):
		return &refusal{kind: refusedType, token: token,
			why: "the value comes to " + got.shown() + ", which v2 converts to " + wantedAs(target) +
				" and v1 hands over as it is"}
	}
	return nil
}

// undecided notes that a and b, taken as numbers of one unit, are not known to
// be; "" where they are, or where a type or the body's own unit leaves it to v2.
func undecided(token string, a, b dimension) string {
	if len(a.either) != 0 || len(b.either) != 0 {
		for _, x := range a.branches() {
			for _, y := range b.branches() {
				if note := undecided(token, x, y); note != "" {
					return note
				}
			}
		}
		return ""
	}
	made := a.derived && !a.stated || b.derived && !b.stated
	authored := a.stated || a.authored || b.stated || b.authored
	if !made || authored || a.untyped || b.untyped || a.reduction().decided() && b.reduction().decided() {
		return ""
	}
	return "the units at `" + token + "` are not checked: the migrator does not know the unit a function, a remainder, a power of quantities or a product of quantities of dimension one comes to"
}

// uncheckedNoter is a featureResolver keeping the notes of units not checked.
type uncheckedNoter interface {
	unchecked(note string)
}

// noteUndecided tells sc where the units of a and b at token are not decided.
func noteUndecided(sc featureResolver, token string, a, b dimension) {
	if n, ok := sc.(uncheckedNoter); ok {
		if note := undecided(token, a, b); note != "" {
			n.unchecked(note)
		}
	}
}

// wantedAs names target as what a binding wants, for a refusal.
func wantedAs(target dimension) string {
	if target.plain() {
		return "the number in no unit wanted"
	}
	return "the " + target.held() + " wanted"
}

// stated writes t, a plain number, as a quantity in d's unit.
func (t translated) stated(d dimension) translated {
	expr := inUnit(t.expr, d.spelled)
	if t.dim.present != nil {
		expr = t.dim.present(d)
	}
	return translated{expr: expr, scalar: t.scalar, plural: t.plural, atomic: true, dim: d}
}

// ordering reports whether op orders two numbers, where v2 reads a zero in no unit in the other side's unit.
func ordering(op string) bool {
	return op == "<" || op == "<=" || op == ">" || op == ">="
}

// bareZero reports whether expr is a literal zero in no unit.
func bareZero(expr string) bool {
	f, err := strconv.ParseFloat(expr, 64)
	return err == nil && f == 0
}

// measuredAlike states the plain one of two operands of op in the other's unit.
func measuredAlike(op string, left, right translated) (translated, translated, dimension, *refusal) {
	d, stateLeft, stateRight, why := alike(left.dim, right.dim)
	if why != "" && ordering(op) && (bareZero(left.expr) || bareZero(right.expr)) {
		return left, right, dimension{}, nil
	}
	if why != "" {
		return left, right, d, &refusal{kind: refusedType, token: op, why: why}
	}
	if stateLeft {
		left = left.stated(d)
	}
	if stateRight {
		right = right.stated(d)
	}
	return left, right, d, nil
}

// measuredInto states value as what target holds: a plain number in the
// target's unit, a quantity only where the target is that quantity in that unit.
func measuredInto(token string, target dimension, value translated) (translated, *refusal) {
	if value.dim.beyond && !target.untyped {
		return value, &refusal{kind: refusedType, token: token, why: tooManyBranches}
	}
	if value.dim.untyped && !target.untyped {
		for _, branch := range value.dim.known {
			one := value
			one.dim = branch
			into, refused := measuredIntoOne(token, target, one)
			if refused != nil {
				return value, refused
			}
			if into.expr != value.expr {
				return value, &refusal{kind: refusedType, token: token, why: "one branch of the value is a number in no unit, which is not " + wantedAs(target)}
			}
		}
		return value, nil
	}
	if len(value.dim.either) == 0 {
		return measuredIntoOne(token, target, value)
	}
	stated := 0
	for _, branch := range value.dim.either {
		one := value
		one.dim = branch
		into, refused := measuredIntoOne(token, target, one)
		if refused != nil {
			return value, refused
		}
		if into.expr != value.expr {
			stated++
		}
	}
	if stated != 0 {
		return value, &refusal{kind: refusedType, token: token, why: "one branch of the value is a number in no unit, which is not " + wantedAs(target)}
	}
	return value, nil
}

// measuredIntoOne is measuredInto of a value of one dimension.
func measuredIntoOne(token string, target dimension, value translated) (translated, *refusal) {
	switch {
	case target.untyped, value.dim.untyped, target.plain() && value.dim.plain():
		return value, nil
	case target.plain() && value.dim.stated:
		return value, &refusal{kind: refusedType, token: token, why: value.dim.held() + " is not the number in no unit wanted"}
	case target.derived:
		return value, nil
	case value.dim.derived:
		if refused := derivedInto(token, target, value); refused != nil {
			return value, refused
		}
		return value, nil
	case target.plain():
		return value, &refusal{kind: refusedType, token: token, why: value.dim.held() + " is not the number in no unit wanted"}
	case value.dim.plain() && target.unit == "":
		return value, &refusal{kind: refusedType, token: token,
			why: "the number " + value.expr + notValueOf + target.quantity + " without a unit, and the unit of its type is not kept"}
	case value.dim.plain():
		return value.stated(target), nil
	case value.dim.quantity != target.quantity || value.dim.unit != target.unit:
		return value, &refusal{kind: refusedType, token: token, why: value.dim.held() + " is not the " + target.held() + " wanted, and v1 hands over its number alone"}
	}
	return value, nil
}

// dimension is the quantity w wants, plain when it wants none.
func (w wanted) dimension() dimension {
	return dimension{quantity: w.quantity, unit: w.unit, spelled: w.unitRef, reduced: w.reduced}
}

// measured reports whether w says what the number wanted measures: a quantity,
// or a number in no unit. A wanted value of no known numeric type says neither.
func (w wanted) measured() bool { return w.quantity != "" || isNumeric(w.scalar) }

// dimensionOf is the dimension of what feature f holds, its unit referred to from scope.
func (m *migration) dimensionOf(f, scope *sysmlv1.Element) dimension {
	held, known := m.measureHeld(f)
	if !known {
		return dimension{untyped: true}
	}
	return wanted{}.measuredAs(held).spelledAt(m, scope).dimension()
}

// v2Measures reads the dimensions of an expression already in v2 syntax, whose
// names are refs read at scope, and collects the edits stating its plain numbers.
type v2Measures struct {
	text  string
	dims  map[int]dimension // by the offset of a name's first step
	edits []textEdit
	why   string
	note  string // the first place whose units are not decided
	// unit is the reduction of a library unit the text states a number in.
	unit func(spelled string) reduction
}

type textEdit struct {
	at   int
	text string
}

// measuredV2 writes text, v2 expression syntax whose names are refs, with each
// number v1 adds to or compares with a quantity stated in that quantity's unit,
// and the whole stated as what want asks for; why refuses an expression v2
// would not read as v1 does.
func (m *migration) measuredV2(text string, refs []reference, scope *sysmlv1.Element, want wanted) (written, why, note string) {
	text, d, why, note := m.measuredV2Operands(text, refs, scope)
	if kind, _ := exprLiteral(text); why != "" || kind != "" || !want.measured() {
		return text, why, note // a literal is stated in the wanted unit where its spelling is checked
	}
	target := want.spelledAt(m, scope).dimension()
	stated, refused := measuredInto(text, target, translated{expr: text, dim: d})
	if refused != nil {
		return text, refused.why, ""
	}
	if note == "" {
		note = undecided(text, target, d)
	}
	return stated.expr, "", note
}

// measuredV2Operands is measuredV2 before the whole is stated as what is
// wanted: the text with its operands stated, and the dimension it yields.
func (m *migration) measuredV2Operands(text string, refs []reference, scope *sysmlv1.Element) (written string, d dimension, why, note string) {
	root, ok := parseExpr(text)
	if !ok {
		return text, dimension{}, "", ""
	}
	v := &v2Measures{text: text, dims: map[int]dimension{}, unit: m.reductionOf}
	visible, _ := m.visibleFrom(scope)
	for _, r := range refs {
		if e, _, missing := m.resolve(r, visible, nil); missing == "" && e != nil && (e.Type == "Property" || e.Type == "Port" || e.Type == "Parameter") {
			v.dims[r.start] = m.dimensionOf(e, scope)
		}
	}
	d = v.walk(root)
	if v.why != "" {
		return text, d, v.why, ""
	}
	if _, absent := root.(*ast.NullExpr); absent || mayBeNone(root) {
		operands := v.edits
		d.present = func(in dimension) string {
			v.edits = append([]textEdit(nil), operands...)
			v.state(root, in)
			return v.edited()
		}
	}
	return v.edited(), d, "", v.note
}

// edited is the text with its edits made.
func (v *v2Measures) edited() string {
	text := v.text
	sort.SliceStable(v.edits, func(i, j int) bool { return v.edits[i].at > v.edits[j].at })
	for _, e := range v.edits {
		text = text[:e.at] + e.text + text[e.at:]
	}
	return text
}

// mayBeNone reports whether n is a conditional or a fallback some run of which yields no value.
func mayBeNone(n ast.Node) bool {
	none := func(n ast.Node) bool {
		_, absent := n.(*ast.NullExpr)
		return absent || mayBeNone(n)
	}
	e, ok := n.(*ast.OperatorExpr)
	switch {
	case !ok:
		return false
	case e.Operator == ast.OpConditional && len(e.Operands) == 3:
		return none(e.Operands[1]) || none(e.Operands[2])
	case e.Operator == ast.OpNullCoalesce && len(e.Operands) == 2:
		return none(e.Operands[0]) && none(e.Operands[1])
	}
	return false
}

// measuredV2Assigned states the right-hand side of a v2 assignment `target op
// rhs` as what the target holds; rhs is "" for `++` and `--`, whose 1 it returns.
// whole says it returns all that is assigned, `target * (rhs)`, not the right-hand side.
func (m *migration) measuredV2Assigned(a v2Assignment, scope *sysmlv1.Element) (written, why, note string, whole bool) {
	target := m.dimensionOf(a.feature, scope)
	value := translated{expr: "1", atomic: true}
	if a.rhs != "" {
		text, d, why, operands := m.measuredV2Operands(a.rhs, a.refs, scope)
		if why != "" {
			return "", why, "", false
		}
		value, note = translated{expr: text, dim: d}, operands
	}
	switch a.op {
	case "*=", "/=", "%=":
		switch {
		case target.untyped || value.dim.plain():
			return value.expr, "", note, false
		case target.plain():
			return "", "the number " + a.name + " is scaled by " + value.dim.held(), "", false
		case value.dim.stated || value.dim.authored:
			return "", a.name + ", " + target.held() + ", is scaled by " + value.dim.held() + ", which is no longer that quantity", "", false
		}
		// A quantity scaled by a quantity is read as the product it assigns.
		whole = true
		value = translated{expr: writeName(a.name) + " " + a.op[:1] + " (" + value.expr + ")", dim: scaled(a.op[:1], target, value.dim)}
	}
	stated, refused := measuredInto(a.name+" "+a.op, target, value)
	if refused != nil {
		return "", refused.why, "", false
	}
	if note == "" {
		note = undecided(a.name+" "+a.op, target, value.dim)
	}
	return stated.expr, "", note, whole
}

// span is the text n covers.
func (v *v2Measures) span(n ast.Node) (start, end int) {
	s := n.Span()
	return s.Offset - len(exprProbePrefix), s.End() - len(exprProbePrefix)
}

// state edits the plain number n into a quantity in d's unit.
func (v *v2Measures) state(n ast.Node, d dimension) {
	if _, absent := n.(*ast.NullExpr); absent {
		return
	}
	if e, ok := n.(*ast.OperatorExpr); ok && mayBeNone(n) {
		// Each side that is a value is stated on its own: no value takes no unit.
		for _, side := range e.Operands[len(e.Operands)-2:] {
			v.state(side, d)
		}
		return
	}
	start, end := v.span(n)
	switch n.(type) {
	case *ast.LiteralInteger, *ast.LiteralReal:
		v.edits = append(v.edits, textEdit{end, " [" + d.spelled + "]"})
	default:
		// The closing edit is listed first: of two edits at one offset the later listed is applied first.
		v.edits = append(v.edits, textEdit{end, ") [" + d.spelled + "]"}, textEdit{start, "("})
	}
}

// bareZero reports whether n is a literal zero in no unit, signed or not.
func (v *v2Measures) bareZero(n ast.Node) bool {
	n = signless(n)
	switch n.(type) {
	case *ast.LiteralInteger, *ast.LiteralReal:
		start, end := v.span(n)
		return bareZero(v.text[start:end])
	}
	return false
}

// alike reads two operands taken as numbers of one unit, ordered where an ordering operator compares them.
func (v *v2Measures) alike(left, right ast.Node, ordered bool) dimension {
	l, r := v.walk(left), v.walk(right)
	if _, absent := left.(*ast.NullExpr); absent {
		return r // no value is no number to state in a unit
	}
	if _, absent := right.(*ast.NullExpr); absent {
		return l
	}
	d, stateLeft, stateRight, why := alike(l, r)
	if why != "" && ordered && (v.bareZero(left) || v.bareZero(right)) {
		return dimension{}
	}
	if why != "" && v.why == "" {
		v.why = why
	}
	if v.note == "" {
		start, _ := v.span(left)
		_, end := v.span(right)
		v.note = undecided(v.text[start:end], l, r)
	}
	if stateLeft {
		v.state(left, d)
	}
	if stateRight {
		v.state(right, d)
	}
	return d
}

// oneOf is the dimension of a value that is yes or no as the run takes one.
func (v *v2Measures) oneOf(yes, no ast.Node) dimension {
	y, n := v.walk(yes), v.walk(no)
	if _, absent := yes.(*ast.NullExpr); absent {
		return n // no value is no number to state in a unit
	}
	if _, absent := no.(*ast.NullExpr); absent {
		return y
	}
	d, stateYes, stateNo := branched(y, n)
	if stateYes {
		v.state(yes, d)
	}
	if stateNo {
		v.state(no, d)
	}
	return d
}

// signless is n without the signs written before it.
func signless(n ast.Node) ast.Node {
	for {
		e, ok := n.(*ast.OperatorExpr)
		if !ok || len(e.Operands) != 1 || e.Operator != ast.OpNeg && e.Operator != ast.OpPos {
			return n
		}
		n = e.Operands[0]
	}
}

// walk is the dimension of n.
func (v *v2Measures) walk(n ast.Node) dimension {
	switch e := n.(type) {
	case *ast.FeatureReference, *ast.FeatureChainExpr:
		start, _ := v.span(n)
		return v.dims[start]
	case *ast.OperatorExpr:
		return v.operator(e)
	case *ast.IndexExpr:
		if e.Bracket {
			start, end := v.span(e.Index)
			return dimension{derived: true, stated: true, reduced: v.unit(strings.TrimSpace(v.text[start:end]))}
		}
		v.walk(e.Index)
		return v.walk(e.Operand) // one of a collection is what the collection holds
	case *ast.InvocationExpr:
		measured, unknown := false, false
		read := func(n ast.Node) {
			d := v.walk(n)
			measured, unknown = measured || !d.plain(), unknown || d.untyped
		}
		for _, a := range e.Args {
			read(a)
		}
		for _, a := range e.NamedArgs {
			read(a.Value)
		}
		if e.Operand != nil {
			read(e.Operand)
		}
		if e.Type != nil && countsOrTests[e.Type.Text()] {
			return dimension{} // a count or a truth value, whatever the collection holds
		}
		if measured {
			return derivedDimension
		}
		if unknown {
			return dimension{untyped: true}
		}
	case *ast.SequenceExpr:
		d, same := v.allOf(e.Elements)
		if same {
			return d // of plain numbers alone it is plain, whatever they are counted from
		}
		return derivedDimension
	case *ast.CollectExpr, *ast.SelectExpr, *ast.BodyExpr, *ast.ConstructorExpr:
		if v.readsQuantity(n) {
			return derivedDimension // not read: what it yields is left as written
		}
	}
	return dimension{}
}

// allOf is the one dimension every element holds, where they agree: a quantity
// in one unit, a number in no unit, or what no type says where one element is such.
func (v *v2Measures) allOf(elements []ast.Node) (dimension, bool) {
	if len(elements) == 0 {
		return dimension{}, true
	}
	first := v.walk(elements[0])
	same, unknown := !first.derived, first.untyped
	for _, e := range elements[1:] {
		d := v.walk(e) // every element is read, for the numbers it states
		same, unknown = same && d.is(first), unknown || d.untyped
	}
	if unknown {
		return dimension{untyped: true}, true
	}
	return first, same
}

// countsOrTests are the SequenceFunctions the library declares to return a
// Natural or a Boolean: what they yield of a collection of quantities is no quantity.
var countsOrTests = map[string]bool{
	"SequenceFunctions::size": true, "SequenceFunctions::isEmpty": true, "SequenceFunctions::notEmpty": true,
	"SequenceFunctions::includes": true, "SequenceFunctions::includesOnly": true, "SequenceFunctions::excludes": true,
}

// readsQuantity reports whether n holds a name of a quantity or a number it
// states in a unit; an expression holding neither yields a number in no unit.
func (v *v2Measures) readsQuantity(n ast.Node) bool {
	start, end := v.span(n)
	for at, d := range v.dims {
		if at >= start && at < end && !d.plain() {
			return true
		}
	}
	stated := false
	ast.Inspect(n, func(c ast.Node) bool {
		if i, ok := c.(*ast.IndexExpr); ok && i.Bracket {
			stated = true
		}
		return !stated
	})
	return stated
}

func (v *v2Measures) operator(e *ast.OperatorExpr) dimension {
	binary := len(e.Operands) == 2
	v.noteMayBeNone(e)
	switch e.Operator {
	case ast.OpAdd, ast.OpSub:
		if binary {
			return v.alike(e.Operands[0], e.Operands[1], false)
		}
	case ast.OpNullCoalesce:
		if binary {
			// The run takes one side as it is: the fallback's unit converts nothing of the other.
			return v.oneOf(e.Operands[0], e.Operands[1])
		}
	case ast.OpLt, ast.OpGt, ast.OpLe, ast.OpGe, ast.OpEq, ast.OpNeq, ast.OpEqEqEq, ast.OpNeqEqEq:
		if binary {
			ordered := e.Operator == ast.OpLt || e.Operator == ast.OpGt || e.Operator == ast.OpLe || e.Operator == ast.OpGe
			v.alike(e.Operands[0], e.Operands[1], ordered)
			return dimension{}
		}
	case ast.OpMul, ast.OpDiv, ast.OpMod:
		if binary {
			op := map[ast.OperatorKind]string{ast.OpMul: "*", ast.OpDiv: "/", ast.OpMod: "%"}[e.Operator]
			return scaled(op, v.walk(e.Operands[0]), v.walk(e.Operands[1]))
		}
	case ast.OpPow:
		if binary {
			return v.power(e)
		}
	case ast.OpNeg, ast.OpPos:
		if len(e.Operands) == 1 {
			return v.walk(e.Operands[0])
		}
	case ast.OpConditional:
		if len(e.Operands) == 3 {
			v.walk(e.Operands[0])
			return v.oneOf(e.Operands[1], e.Operands[2])
		}
	}
	for _, o := range e.Operands {
		v.walk(o)
	}
	return dimension{}
}

// noteMayBeNone records the first operand of an arithmetic or ordering operator that may be no value.
func (v *v2Measures) noteMayBeNone(e *ast.OperatorExpr) {
	switch e.Operator {
	case ast.OpAdd, ast.OpSub, ast.OpMul, ast.OpDiv, ast.OpMod, ast.OpPow, ast.OpNeg, ast.OpPos, ast.OpLt, ast.OpGt, ast.OpLe, ast.OpGe:
		for _, o := range e.Operands {
			if mayBeNone(o) && v.why == "" {
				start, end := v.span(o)
				v.why = "`" + v.text[start:end] + "` may be no value, which v2 has no arithmetic and no order for, so the expression evaluates on one branch alone"
			}
		}
	}
}

// power is the dimension of a base raised to an exponent, exact when the exponent is a signed Integer literal.
func (v *v2Measures) power(e *ast.OperatorExpr) dimension {
	power, whole := "", false
	exponent := e.Operands[1]
	if neg, ok := exponent.(*ast.OperatorExpr); ok && (neg.Operator == ast.OpNeg || neg.Operator == ast.OpPos) && len(neg.Operands) == 1 {
		exponent = neg.Operands[0]
	}
	if _, ok := exponent.(*ast.LiteralInteger); ok {
		start, end := v.span(e.Operands[1])
		power, whole = strings.ReplaceAll(v.text[start:end], " ", ""), true
	}
	return powered(v.walk(e.Operands[0]), v.walk(e.Operands[1]), power, whole)
}
