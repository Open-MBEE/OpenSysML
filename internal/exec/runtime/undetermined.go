package runtime

import (
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// UndeterminedText is how every surface spells a result the model does not
// determine: a model-level read of a valueless or open-count feature, or over one.
const UndeterminedText = "<undetermined>"

// Undetermined is the payload of a ValUndetermined value: what the model does fix
// about a result it leaves open — the count its values conform to, the values it certainly holds.
type Undetermined struct {
	reason    string
	count     semantics.Range
	known     []Value
	positions []Value           // the leading positions the model fixes, see fixedPositions
	feature   *symbols.Symbol   // the feature read, whose members a chain resolves against
	causes    []*symbols.Symbol // the valueless features the result is open for, carried through operations
	within    *semantics.Range  // the integers a size is among, nil for any other result
}

// counting is u read as holding count values: the same open read, of the count the model fixes.
func (u *Undetermined) counting(count semantics.Range) Value {
	counted := *u
	counted.count, counted.known, counted.positions = count, nil, nil
	return Value{Kind: ValUndetermined, ref: &counted}
}

// Feature is the feature the result is the read of, nil for a computed result.
func (u *Undetermined) Feature() *symbols.Symbol {
	if u == nil {
		return nil
	}
	return u.feature
}

// Unset is the feature nothing gives a value to that the result is open for — read
// directly or through the operations computing from it — nil where the count alone is open.
func (u *Undetermined) Unset() *symbols.Symbol {
	if u == nil || len(u.causes) == 0 {
		return nil
	}
	return u.causes[0]
}

// Unsets lists every feature with no value the result is open for, in the order the
// evaluation met them; empty when it is open only for a count the model leaves open.
func (u *Undetermined) Unsets() []*symbols.Symbol {
	if u == nil {
		return nil
	}
	return u.causes
}

// unsetsAmong lists, once each, the valueless features the undetermined values among
// vals are open for: an operation over them is open for every one.
func unsetsAmong(vals ...Value) []*symbols.Symbol {
	var causes []*symbols.Symbol
	for _, v := range vals {
		for _, cause := range v.Undetermined().Unsets() {
			if !slices.Contains(causes, cause) {
				causes = append(causes, cause)
			}
		}
	}
	return causes
}

// Reason names why the result is undetermined, phrased for a diagnostic.
func (u *Undetermined) Reason() string {
	if u == nil {
		return ""
	}
	return u.reason
}

// Count is the multiplicity the undetermined values conform to.
func (u *Undetermined) Count() semantics.Range {
	if u == nil {
		return openRange()
	}
	return u.count
}

// knownValues lists the values the result certainly contains.
func (u *Undetermined) knownValues() []Value {
	if u == nil {
		return nil
	}
	return u.known
}

// fixedPositions lists the leading positions the model fixes, in order: a determined value
// fills one, an undetermined one holding an exact count fills that many. Nil fixes none.
func (u *Undetermined) fixedPositions() []Value {
	if u == nil {
		return nil
	}
	return u.positions
}

// positional reports whether fixedPositions are every value u holds.
func (u *Undetermined) positional() bool {
	n, exact := u.Count().Exactly()
	return exact && spanOf(u.fixedPositions()...) == n
}

// spanOf is how many positions entries of fixedPositions fill.
func spanOf(entries ...Value) int64 {
	var n int64
	for _, entry := range entries {
		if u := entry.Undetermined(); u != nil {
			count, _ := u.Count().Exactly()
			n += count
		} else {
			n++
		}
	}
	return n
}

// positionAt is the value at 1-based index among entries of fixedPositions: the determined
// value there, or one unknown value of the open entry; false past them.
func positionAt(entries []Value, index int64) (Value, bool) {
	for _, entry := range entries {
		n := spanOf(entry)
		if index <= n {
			if entry.Kind == ValUndetermined {
				return unknownElementOf(entry), true
			}
			return entry, true
		}
		index -= n
	}
	return Value{}, false
}

// positionsBetween is the entries of fixedPositions from position start through end, an
// open entry cut to the positions of it that lie within.
func positionsBetween(entries []Value, start, end int64) []Value {
	var between []Value
	pos := int64(1)
	for _, entry := range entries {
		n := spanOf(entry)
		lo, hi := max(start, pos), min(end, pos+n-1)
		switch {
		case lo > hi:
		case hi-lo+1 == n:
			between = append(between, entry)
		default:
			u := entry.Undetermined()
			between = append(between, undeterminedFeatureValue(u.Reason(), semantics.CountRange(hi-lo+1), u.feature))
		}
		pos += n
	}
	return between
}

// NewUndeterminedValue is an undetermined result of count values, for reason.
func NewUndeterminedValue(reason string, count semantics.Range) Value {
	return Value{Kind: ValUndetermined, ref: &Undetermined{reason: reason, count: count}}
}

// undeterminedFeatureValue is the undetermined read of feature sym, of count values.
func undeterminedFeatureValue(reason string, count semantics.Range, sym *symbols.Symbol) Value {
	return Value{Kind: ValUndetermined, ref: &Undetermined{reason: reason, count: count, feature: sym}}
}

// unsetFeatureValue is the undetermined read of feature sym, which nothing gives a value to.
func unsetFeatureValue(spelled string, count semantics.Range, sym *symbols.Symbol) Value {
	return Value{Kind: ValUndetermined, ref: &Undetermined{reason: noValueReason(spelled), count: count, feature: sym, causes: []*symbols.Symbol{sym}}}
}

// chainThroughUndetermined reads parts from an undetermined feature read: unresolved
// when its type declares no such member, else undetermined over all it may hold,
// certainly holding what the chain reads from the values it certainly holds.
func (ec *EvalContext) chainThroughUndetermined(value Value, parts []ast.NameSegment, from string) (Value, error) {
	u := value.Undetermined()
	if u == nil || u.feature == nil {
		return Value{}, &memberOfValueError{member: parts[0].Text, from: from, value: value}
	}
	cur, count := u.feature, u.unknownCount()
	for _, part := range parts {
		next, ok := ec.ctx.declaredMember(cur, part.Text)
		if !ok {
			return Value{}, fmt.Errorf("%w: %s has no member %s", ErrUnresolvedReference, cur.Name, part.Text)
		}
		count = count.Times(ec.ctx.featureMultiplicity(next, ec.ctx.findOwnerType(next)))
		cur = next
	}
	var known []Value
	for _, elem := range u.knownValues() {
		val, err := ec.chainMemberValue(elem, parts, from)
		if err != nil {
			return Value{}, err
		}
		contributed := knownElementsOf(val)
		if err := ec.ctx.chargeElements(int64(len(contributed))); err != nil {
			return Value{}, err
		}
		count = count.Plus(countOf(val))
		known = append(known, contributed...)
	}
	return Value{Kind: ValUndetermined, ref: &Undetermined{reason: u.reason, count: count, known: known, feature: cur, causes: u.causes}}, nil
}

// unknownCount is the count of the values u holds beyond those it certainly holds.
func (u *Undetermined) unknownCount() semantics.Range {
	count, held := u.Count(), int64(len(u.knownValues()))
	if count.Lower.Known && !count.Lower.Infinite {
		count.Lower.Value = max(0, count.Lower.Value-held)
	}
	if count.Upper.Known && !count.Upper.Infinite {
		count.Upper.Value = max(0, count.Upper.Value-held)
	}
	return count
}

// Undetermined returns the payload of a ValUndetermined value, nil for any other.
func (v Value) Undetermined() *Undetermined {
	if v.Kind != ValUndetermined {
		return nil
	}
	u, _ := v.ref.(*Undetermined)
	return u
}

// undeterminedIn returns the first undetermined value among vals, ok when there is one.
func undeterminedIn(vals ...Value) (Value, bool) {
	for _, v := range vals {
		if v.Kind == ValUndetermined {
			return v, true
		}
	}
	return Value{}, false
}

// openRange is the multiplicity that fixes nothing, `[0..*]`.
func openRange() semantics.Range {
	return semantics.Range{
		Lower: semantics.Bound{Value: 0, Known: true},
		Upper: semantics.Bound{Infinite: true, Known: true},
	}
}

// optionalRange is the multiplicity of at most one value, `[0..1]`.
func optionalRange() semantics.Range {
	return semantics.Range{
		Lower: semantics.Bound{Value: 0, Known: true},
		Upper: semantics.Bound{Value: 1, Known: true},
	}
}

// undeterminedResult is the result of an operation over an undetermined operand:
// one value, or possibly none when such an operand may itself be empty.
func undeterminedResult(operands ...Value) Value {
	first, _ := undeterminedIn(operands...)
	count := semantics.CountRange(1)
	for _, v := range operands {
		if u := v.Undetermined(); u != nil && !guaranteesOne(u.Count()) {
			count = optionalRange()
		}
	}
	return Value{Kind: ValUndetermined, ref: &Undetermined{reason: first.Undetermined().Reason(), count: count, causes: unsetsAmong(operands...)}}
}

// undeterminedOne is an undetermined result of exactly one value, whatever the
// operands' counts: the answer of a function that always answers, unknown here.
func undeterminedOne(operands ...Value) Value {
	return undeterminedOf(semantics.CountRange(1), operands...)
}

// undeterminedOf is an undetermined result carrying count, for the reason of the
// first undetermined operand.
func undeterminedOf(count semantics.Range, operands ...Value) Value {
	first, _ := undeterminedIn(operands...)
	return Value{Kind: ValUndetermined, ref: &Undetermined{reason: first.Undetermined().Reason(), count: count, causes: unsetsAmong(operands...)}}
}

// undeterminedElements is a sequence some element of which is undetermined: its
// count adds up the elements', it certainly holds the determined ones, and it fixes
// the leading positions they do.
func undeterminedElements(elements []Value) Value {
	first, _ := undeterminedIn(elements...)
	count := semantics.CountRange(0)
	var known []Value
	for _, elem := range elements {
		count = count.Plus(countOf(elem))
		known = append(known, knownElementsOf(elem)...)
	}
	return Value{Kind: ValUndetermined, ref: &Undetermined{
		reason: first.Undetermined().Reason(), count: count, known: known, positions: fixedPrefixOf(elements...),
		causes: unsetsAmong(elements...),
	}}
}

// fixedPrefixOf lists the leading positions vals fix in sequence, as fixedPositions holds
// them: every position of each value up to the first that fixes only some, then those.
func fixedPrefixOf(vals ...Value) []Value {
	var positions []Value
	for _, val := range vals {
		fixed, whole := fixedPositionsOf(val)
		positions = append(positions, fixed...)
		if !whole {
			break
		}
	}
	return positions
}

// fixedPositionsOf lists the leading positions val fixes, as fixedPositions holds them, and
// whether they are every value it holds: all of a determined value, an open value of
// exact count as one entry, else those an open value carries.
func fixedPositionsOf(val Value) ([]Value, bool) {
	u := val.Undetermined()
	if u == nil {
		return elementsOf(val), true
	}
	if u.fixedPositions() == nil && len(u.knownValues()) == 0 {
		if _, exact := u.Count().Exactly(); exact {
			return []Value{val}, true
		}
	}
	return u.fixedPositions(), u.positional()
}

// sequenceOfPositions is the sequence of entries of fixedPositions: determined where every
// one is, else undetermined fixing the leading positions they do.
func (ec *EvalContext) sequenceOfPositions(entries []Value, sources ...Value) (Value, error) {
	if _, open := undeterminedIn(entries...); open {
		return undeterminedElements(entries), nil
	}
	return ec.sequenceFrom(entries, sources...)
}

// undeterminedFiltered is a filter's result over source when the test is open for
// some elements or source may hold unknown ones it keeps: certainly kept, possibly
// each of the open, and fromUnknown of the unknown.
func undeterminedFiltered(source Value, kept, open []Value, fromUnknown semantics.Range) Value {
	operands := append([]Value{source}, open...)
	first, _ := undeterminedIn(operands...)
	count := semantics.CountRange(int64(len(kept))).
		Plus(semantics.Range{Lower: semantics.Bound{Known: true}, Upper: semantics.Bound{Value: int64(len(open)), Known: true}}).
		Plus(fromUnknown)
	return Value{Kind: ValUndetermined, ref: &Undetermined{
		reason: first.Undetermined().Reason(), count: count, known: kept, causes: unsetsAmong(operands...),
	}}
}

// undeterminedCollected is a mapping's result over source when an answer is open or
// source holds unknown elements: the answers' counts plus those mapped from the unknown.
func undeterminedCollected(source Value, answers []Value, fromUnknown semantics.Range) Value {
	operands := append([]Value{source}, answers...)
	first, _ := undeterminedIn(operands...)
	count := fromUnknown
	var known []Value
	for _, answer := range answers {
		count = count.Plus(countOf(answer))
		known = append(known, knownElementsOf(answer)...)
	}
	return Value{Kind: ValUndetermined, ref: &Undetermined{
		reason: first.Undetermined().Reason(), count: count, known: known, causes: unsetsAmong(operands...),
	}}
}

// mayHoldUnknown reports whether val may hold a value beyond those it certainly holds.
func mayHoldUnknown(val Value) bool {
	upper := unknownCountOf(val).Upper
	return !upper.Known || upper.Infinite || upper.Value > 0
}

// unknownElementOf is one value of source beyond those it certainly holds, standing
// for any of them: undetermined, a member of the feature source reads where it reads one.
func unknownElementOf(source Value) Value {
	u := source.Undetermined()
	return undeterminedFeatureValue(u.Reason(), semantics.CountRange(1), u.feature)
}

// unknownCountOf is the count of the values of val beyond those it certainly holds.
func unknownCountOf(val Value) semantics.Range {
	count, held := countOf(val), int64(len(knownElementsOf(val)))
	count.Lower, count.Upper = lessBound(count.Lower, held), lessBound(count.Upper, held)
	return count
}

// lessBound is the finite bound b with n fewer values, at least none.
func lessBound(b semantics.Bound, n int64) semantics.Bound {
	if b.Known && !b.Infinite {
		b.Value = max(b.Value-n, 0)
	}
	return b
}

// undeterminedAware lists the built-ins that decide over an undetermined argument
// themselves, from the count the model gives or another argument; the operator
// forms and the scalar numeric functions register themselves here.
var undeterminedAware = map[string]bool{
	"ControlFunctions::if":        true,
	"ControlFunctions::??":        true,
	"ControlFunctions::and":       true,
	"ControlFunctions::or":        true,
	"ControlFunctions::implies":   true,
	"ControlFunctions::forAll":    true,
	"ControlFunctions::exists":    true,
	"ControlFunctions::allTrue":   true,
	"ControlFunctions::anyTrue":   true,
	"ControlFunctions::select":    true,
	"ControlFunctions::reject":    true,
	"ControlFunctions::selectOne": true,
	"ControlFunctions::collect":   true,
	"SequenceFunctions::size":     true,
	"SequenceFunctions::isEmpty":  true,
	"SequenceFunctions::notEmpty": true,
	"SequenceFunctions::includes": true,
	"SequenceFunctions::excludes": true,
	"SequenceFunctions::#":        true,
	"BaseFunctions::#":            true,
	"BaseFunctions::,":            true,
	// These validate the arguments the model determines before leaving the result open.
	"SequenceFunctions::includingAt": true,
	"SequenceFunctions::subsequence": true,
	"SequenceFunctions::excludingAt": true,
	"StringFunctions::Substring":     true,
	// These answer from the positions an open sequence fixes.
	"SequenceFunctions::head": true,
	"SequenceFunctions::tail": true,
	"SequenceFunctions::last": true,
}

// undeterminedInvocation applies a function to an open argument its parameter may take:
// undetermined, of the result's declared count, unless the function decides open arguments.
func (ctx *Context) undeterminedInvocation(name string, args []Value) (Value, bool, error) {
	if _, open := undeterminedIn(args...); !open {
		return Value{}, false, nil
	}
	if err := ctx.openArgumentsOf(name, args); err != nil {
		return Value{}, true, err
	}
	if undeterminedAware[name] {
		return Value{}, false, nil
	}
	val, open := ctx.openInvocation(name, args...)
	return val, open, nil
}

// openArgumentsOf rejects an open argument to the library function name whose declared
// type or count admits no value the parameter's type and multiplicity admit.
func (ctx *Context) openArgumentsOf(name string, args []Value) error {
	fn := ctx.librarySymbol(name)
	if fn == nil {
		return nil
	}
	shape, err := ctx.calcInterfaceOf(fn)
	if err != nil {
		return nil
	}
	for i, arg := range args {
		if arg.Kind != ValUndetermined || i >= len(shape.Params) || shape.paramDecls[i].Target == nil {
			continue
		}
		param, target := shape.Params[i], shape.paramDecls[i].Target
		if !ctx.openValueMayBe(arg, target.typ) {
			return fmt.Errorf("%w: function %s parameter %q requires a %s value, got %s",
				ErrTypeMismatch, writtenName(name), param.Name, target.typ.Name, ctx.describeOpenOperand(arg))
		}
		if msg := ctx.writeCountRefusal(target, &arg); msg != "" {
			return fmt.Errorf("%w: function %s parameter %q: %s",
				ErrMultiplicityViolation, writtenName(name), param.Name, msg)
		}
	}
	return nil
}

// openInvocation is the result of applying the function name to args when one of them
// is open: undetermined, of the count the library declares for the result.
func (ctx *Context) openInvocation(name string, args ...Value) (Value, bool) {
	if _, open := undeterminedIn(args...); !open {
		return Value{}, false
	}
	return undeterminedOf(ctx.libraryResultCount(name), args...), true
}

// fixedArg reads an argument the model determines through read; an open one is unread.
func fixedArg(val Value, read func(Value) (int64, error)) (n int64, fixed bool, err error) {
	if val.Kind == ValUndetermined {
		return 0, false, nil
	}
	n, err = read(val)
	return n, err == nil, err
}

// libraryResultCount is the multiplicity the library declares for the result of
// the function fqn; `[0..*]` where the library is not loaded or declares none.
func (ctx *Context) libraryResultCount(fqn string) semantics.Range {
	fn := ctx.librarySymbol(fqn)
	if fn == nil {
		return openRange()
	}
	shape, err := ctx.calcInterfaceOf(fn)
	if err != nil {
		return openRange()
	}
	if at := shape.ResultOutputIndex(); at >= 0 && shape.outputDecls[at].Target != nil {
		return shape.outputDecls[at].Target.mult
	}
	return openRange()
}

// countOf is the multiplicity the values of val conform to: exact for a
// determined value, the bounds carried for an undetermined one.
func countOf(val Value) semantics.Range {
	if u := val.Undetermined(); u != nil {
		return u.Count()
	}
	return semantics.CountRange(elementCount(&val))
}

// heldCountOf is countOf without materializing a scalar's one-element sequence.
func heldCountOf(val *Value) semantics.Range {
	if u := val.Undetermined(); u != nil {
		return u.Count()
	}
	return semantics.CountRange(elementCount(val))
}

// declaredCountRefusal says why the bounds of an undetermined value a standalone
// feature declares contradict its multiplicity; a determined value's count is read as
// declared, except for an object usage, whose value is the objects it denotes for the run.
func (ctx *Context) declaredCountRefusal(sym *symbols.Symbol, value *Value) string {
	if value.Undetermined() == nil && !namespaceObjectUsage(sym) {
		return ""
	}
	return ctx.featureMultiplicity(sym, nil).HeldViolation(heldCountOf(value))
}

// knownElementsOf lists the elements val certainly holds: all of a determined
// value, those an undetermined one carries.
func knownElementsOf(val Value) []Value {
	if u := val.Undetermined(); u != nil {
		return u.knownValues()
	}
	return elementsOf(val)
}

// certainlyNonEmpty reports whether the values of val number at least one.
func certainlyNonEmpty(val Value) bool {
	return guaranteesOne(countOf(val))
}

// guaranteesOne reports whether count admits no fewer than one value.
func guaranteesOne(count semantics.Range) bool {
	lower := count.Lower
	return lower.Known && (lower.Infinite || lower.Value >= 1)
}

// nonEmptyCount is count restricted to holding at least one value.
func nonEmptyCount(count semantics.Range) semantics.Range {
	if !guaranteesOne(count) {
		count.Lower = semantics.Bound{Value: 1, Known: true}
	}
	return count
}

// certainlyEmpty reports whether the values of val number exactly zero.
func certainlyEmpty(val Value) bool {
	n, ok := countOf(val).Exactly()
	return ok && n == 0
}

// modelReads reports whether reading a feature of inst asserts only what the model
// states: an evaluation that is no performance — a model-level expression, or the
// value a member binds on any object — reading an object only the model stands
// behind. A running behavior reads what its objects hold.
func (ec *EvalContext) modelReads(inst *Instance) bool {
	return ec.readsModel() && ec.ctx.readThrough(rootObject(inst))
}

// readsModel reports an evaluation that is no performance: an expression outside a
// behavior body, or the body of a calc such an expression invokes.
func (ec *EvalContext) readsModel() bool {
	return (!ec.inBehaviorBody || ec.modelRead) && !ec.hasPerformanceFrame()
}

// memberFeatureValue reads the named feature value of inst: through the model,
// stopping short of making up a collection's lower bound, or as the object holds it.
func (ec *EvalContext) memberFeatureValue(inst *Instance, name string) (*FeatureValue, *openPopulation, error) {
	if ec.modelReads(inst) {
		return inst.openFeatureValue(ec.ctx, name)
	}
	fv, err := inst.GetFeatureValue(ec.ctx, name)
	return fv, nil, err
}

// openFeatureRead is the undetermined read of an unset or open-count feature of an object only the
// model stands behind, or of a feature holding runs no object stands for; not ok elsewhere.
func (ec *EvalContext) openFeatureRead(inst *Instance, fv *FeatureValue, open *openPopulation, from, name string) (Value, bool) {
	feature := fv.Feature
	if feature == nil || feature.Symbol == nil {
		return Value{}, false
	}
	spelled := name
	if from != "" {
		spelled = from + "." + name
	}
	// A parameter is bound when its behavior is invoked (SysML v2 §7.17.2, KerML §7.4.7), so one
	// nothing has invoked is unbound whatever its multiplicity, on an instance as at model level.
	if ec.ctx.unboundParameter(fv) {
		return unsetFeatureValue(spelled, feature.Multiplicity, feature.Symbol), true
	}
	if val, ok := ec.unheldRunsRead(inst, fv, open, spelled); ok {
		return val, true
	}
	if !ec.modelReads(inst) {
		return Value{}, false
	}
	if open != nil && open.Stopped {
		return openCollectionValue(spelled, feature, open), true
	}
	// A feature of exactly no values holds none, whatever its value expression reads.
	if n, exact := feature.Multiplicity.Exactly(); exact && n == 0 {
		if typed, ok := ec.ctx.emptyOfSymbol(feature.Symbol); ok {
			return typed, true
		}
		return sequenceOf(nil), true
	}
	if ec.ctx.holdsOnlyUnset(fv) {
		return unsetFeatureValue(spelled, feature.Multiplicity, feature.Symbol), true
	}
	// A required feature nothing gave a value to is as open as an unset attribute.
	if lower := feature.Multiplicity.Lower; !fv.Written && fv.HeldValue().Kind == ValInvalid &&
		lower.Known && !lower.Infinite && lower.Value > 0 {
		return unsetFeatureValue(spelled, feature.Multiplicity, feature.Symbol), true
	}
	if unset, ok := ec.ctx.boundToUnset(inst, fv); ok {
		return unset, true
	}
	if !fv.Assumed && (fv.Materialized || fv.HeldValue().Kind != ValInvalid) {
		return Value{}, false
	}
	if _, exact := feature.Multiplicity.Exactly(); exact {
		return Value{}, false
	}
	// A collection the model values with nothing holds nothing: a lower bound of 0
	// is met by none, a higher one by nothing.
	if feature.Multiplicity.Lower.Known && fewestOf(feature.Multiplicity) == 0 {
		// A library scalar reads null, as its instance (`new P1().middleTimeSlice`) does.
		if feature.Scalar() && ec.ctx.libraryDeclared(feature.Symbol) {
			return nullValue(), true
		}
		if typed, ok := ec.ctx.emptyOfSymbol(feature.Symbol); ok {
			return typed, true
		}
		return sequenceOf(nil), true
	}
	return undeterminedFeatureValue(openCountReason(spelled, feature.Multiplicity), feature.Multiplicity, feature.Symbol), true
}

// openCollectionValue is the model-level value of a collection of open count: undetermined,
// certainly holding what its subsetters contribute, of a count no fewer than those hold.
func openCollectionValue(spelled string, feature *EffectiveFeature, open *openPopulation) Value {
	mult := feature.Multiplicity
	count := mult
	if fewest := max(int64(len(open.Contributed)), open.AtLeast); fewest > fewestOf(count) {
		count.Lower = semantics.Bound{Value: fewest, Known: true}
	}
	var positions []Value
	if open.Fixed > 0 {
		positions = open.Contributed[:open.Fixed]
	}
	return Value{Kind: ValUndetermined, ref: &Undetermined{
		reason: openCountReason(spelled, mult), count: count, known: open.Contributed, feature: feature.Symbol, positions: positions,
	}}
}

// holdsOnlyUnset reports a materialized feature value every element of which is
// unset: an object of a value type standing in for a value nothing gave.
func (ctx *Context) holdsOnlyUnset(fv *FeatureValue) bool {
	held := fv.HeldValue()
	if held.Kind == ValInvalid || requiredTail(held) != nil {
		return false
	}
	elements := elementsOf(held)
	if len(elements) == 0 {
		return false
	}
	for _, elem := range elements {
		if !ctx.HoldsNoValue(elem) {
			return false
		}
	}
	return true
}

// rootObject is the object holding inst, transitively, that no other holds.
func rootObject(inst *Instance) *Instance {
	for inst.owner != nil {
		inst = inst.owner
	}
	return inst
}

// noValueReason phrases a model-level read of a feature nothing gives a value to.
func noValueReason(feature string) string {
	return fmt.Sprintf("%s has no value in the model", feature)
}

// unboundParameter reports whether fv is a behavior parameter nothing has given a
// value to: not written or bound by a run, with no default, holding nothing of its own.
func (ctx *Context) unboundParameter(fv *FeatureValue) bool {
	sym := fv.Feature.Symbol
	if !semantics.IsBehaviorParameter(sym) || fv.Written || fv.BindingDerived || ctx.extractDefaultValue(sym) != nil {
		return false
	}
	held := fv.HeldValue()
	if held.Kind == ValInvalid || (held.Kind == ValSequence && held.Sequence().Size() == 0 && requiredTail(held) == nil) {
		return true
	}
	// Unset values a lower bound alone has it hold are none given: bounds that differ fix no count (KerML 1.0 §7.4.12).
	_, fixed := fv.Feature.Multiplicity.Exactly()
	return !fixed && fv.Assumed && held.Kind == ValSequence && ctx.holdsOnlyUnset(fv)
}

// openCountReason phrases a model-level read of a feature whose multiplicity the
// model leaves open.
func openCountReason(feature string, count semantics.Range) string {
	return fmt.Sprintf("%s has multiplicity %s, which fixes no count", feature, count.Text())
}

// boundToUnset is the model-level value of a feature holding nothing that a binding identifies whole with a
// required feature nothing gives a value to: that one's, as a feature stating it reads.
func (ctx *Context) boundToUnset(inst *Instance, fv *FeatureValue) (Value, bool) {
	if fv.Feature == nil || fv.Written || fv.Feature.statesValue() {
		return Value{}, false
	}
	for _, bound := range ctx.boundSiblings(inst, fv.Feature.Name) {
		other := inst.FeatureValues[bound]
		if other == nil || other.Feature == nil || other.Feature.Symbol == nil || other.Written || other.Feature.statesValue() ||
			other.HeldValue().Kind != ValInvalid || fewestOf(other.Feature.Multiplicity) == 0 ||
			ctx.CompositeTypeOf(other.Feature) != nil || ctx.holdsData(other.Feature) {
			continue
		}
		if held := fv.HeldValue(); elementCount(&held) != 0 {
			break
		}
		return unsetFeatureValue(bound, other.Feature.Multiplicity, other.Feature.Symbol), true
	}
	return Value{}, false
}
