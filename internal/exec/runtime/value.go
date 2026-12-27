package runtime

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ValueKind distinguishes runtime value types.
type ValueKind int

const (
	ValInvalid ValueKind = iota
	ValConst             // wraps semantics.Value (int/real/bool/infinity)
	ValNull
	ValString
	ValInstance
	ValSequence
	ValSet
	valExpr                     // wraps unevaluated AST node for delayed evaluation (e.g., BodyExpr for select/collect)
	ValQuantity                 // a magnitude and the measurement unit it is expressed in
	ValVariant                  // the variant selected for a variation, and the object it materializes
	ValEnumLiteral              // one literal of an enumeration definition, identified by itself
	ValComplex                  // one complex number, its real and imaginary parts together
	ValArray                    // a Collections::Array: its dimensions and its row-major elements
	ValVector                   // a NumericalVectorValue: the numbers of its one dimension
	ValVectorQuantity           // a VectorQuantityValue: a vector with a measurement unit per axis
	ValMeasurementRef           // a ScalarMeasurementReference: a unit by declaration and reduction
	ValTensorQuantity           // a TensorQuantityValue: an array of numbers with a measurement unit per component
	ValCoordinateFrame          // a VectorMeasurementReference: a frame's axes, or a measurement scale's one
	ValCoordinateTransformation // a CoordinateTransformation: a placement of one frame in another
	ValFunction                 // a calc as a value: its lowered shape closed over the environment it was read in
	ValMetaobject               // an element of the model as an instance of its reflective metaclass (`x meta T`)
	ValUndetermined             // a model-level result the model does not determine; see Undetermined

	// valueKindCount bounds the kinds; TestEveryValueKindIsDispatched walks them.
	valueKindCount
)

// unknownText stands for a value or reference that is absent where a name is rendered.
const unknownText = "<unknown>"

// unnamedText stands for an element that declares no name where a name is rendered.
const unnamedText = "<unnamed>"

// FormatValue renders a value with the notation used by user-facing runtime
// results and diagnostics.
func FormatValue(v Value) string {
	switch v.Kind {
	case ValConst:
		return semantics.FormatConst(v.Const)
	case ValNull:
		return "null"
	case ValString:
		return source.StringText(v.Str())
	case ValInstance:
		return fmt.Sprintf("instance(%d)", v.Instance)
	case ValSequence:
		seq := v.Sequence()
		if seq == nil {
			return "[]"
		}
		if seq.required != nil {
			return "[" + strings.Join(append(formatValueElements(seq.elements), formatRequired(seq)), ", ") + "]"
		}
		return "[" + strings.Join(formatValueElements(seq.Elements()), ", ") + "]"
	case ValSet:
		set := v.Set()
		if set == nil {
			return "Set{}"
		}
		parts := formatValueElements(set.Elements())
		return "Set{" + strings.Join(parts, ", ") + "}"
	case ValVariant:
		variant := v.Variant()
		if variant == nil {
			return "<unknown variant>"
		}
		if v.Instance != 0 {
			return fmt.Sprintf("%s (Instance ID: %d)", variant.Name, v.Instance)
		}
		return variant.Name
	case ValEnumLiteral:
		return v.LiteralText()
	case ValQuantity:
		q := v.Quantity()
		if q == nil {
			return unknownText
		}
		return q.TextWithMagnitude(semantics.FormatConst(q.Num))
	case ValComplex:
		return FormatComplex(v.Complex())
	case ValArray:
		if array := v.Array(); array != nil {
			return array.Format(FormatValue)
		}
	case ValVector:
		if vector := v.Vector(); vector != nil {
			return vector.format(semantics.FormatConst)
		}
	case ValVectorQuantity:
		if vector := v.VectorQuantity(); vector != nil {
			return vector.format(semantics.FormatConst)
		}
	case ValMeasurementRef:
		if ref := v.MeasurementRef(); ref != nil {
			return ref.String()
		}
	case ValTensorQuantity:
		if tensor := v.TensorQuantity(); tensor != nil {
			return tensor.format(semantics.FormatConst)
		}
	case ValCoordinateFrame:
		if frame := v.CoordinateFrame(); frame != nil {
			return frame.String()
		}
	case ValCoordinateTransformation:
		if transformation := v.CoordinateTransformation(); transformation != nil {
			return transformation.String()
		}
	case valExpr:
		return "<expression>"
	case ValFunction:
		return v.FunctionName()
	case ValMetaobject:
		return v.metaobjectText()
	case ValUndetermined:
		return UndeterminedText
	}
	// A kind without a rendering, or one whose payload is absent.
	return unknownText
}

// FormatComplex renders a complex number as its parts read, `1.0 + 2.0i`, with
// the imaginary part's sign as the operator: `1.0 - 2.0i`.
func FormatComplex(z complex128) string {
	re, im := real(z), imag(z)
	sign := " + "
	if math.Signbit(im) {
		sign, im = " - ", -im
	}
	return semantics.FormatReal(re) + sign + semantics.FormatReal(im) + "i"
}

func formatValueElements(elements []Value) []string {
	parts := make([]string, len(elements))
	for i, element := range elements {
		parts[i] = FormatValue(element)
	}
	return parts
}

// String names the kind, so diagnostics quoting it read as more than an index.
func (k ValueKind) String() string {
	switch k {
	case ValConst:
		return "constant"
	case ValNull:
		return "null"
	case ValString:
		return "string"
	case ValInstance:
		return "instance"
	case ValSequence:
		return "sequence"
	case ValSet:
		return "set"
	case valExpr:
		return "expression"
	case ValQuantity:
		return "quantity"
	case ValVariant:
		return "variant"
	case ValEnumLiteral:
		return "enumeration literal"
	case ValComplex:
		return "complex number"
	case ValArray:
		return "array"
	case ValVector:
		return "vector"
	case ValVectorQuantity:
		return "vector quantity"
	case ValMeasurementRef:
		return "measurement reference"
	case ValTensorQuantity:
		return "tensor quantity"
	case ValCoordinateFrame:
		return "coordinate frame"
	case ValCoordinateTransformation:
		return "coordinate transformation"
	case ValFunction:
		return "function"
	case ValMetaobject:
		return "metaobject"
	case ValUndetermined:
		return "undetermined"
	default:
		return "invalid"
	}
}

// Value is a runtime-evaluable value. The scalar payload stays inline because
// arithmetic copies values through every evaluator frame; the rarer payloads
// share one slot so the struct stays at 64 bytes.
type Value struct {
	Kind     ValueKind
	Const    semantics.Value // ValConst: reuse static evaluator
	Instance int64           // ValInstance: instance ID; ValVariant: materialized object, 0 for none
	// ref holds the kind-specific payload of the remaining kinds: a string
	// (ValString), *Sequence, *Set, *exprValue (valExpr), *Quantity, a complex128
	// (ValComplex), *Array, *Vector, *VectorQuantity, *MeasurementRef, *TensorQuantity,
	// *functionValue (ValFunction), *metaobjectValue (ValMetaobject), *Undetermined, or
	// the *symbols.Symbol of a variant (ValVariant) or enumeration literal (ValEnumLiteral).
	// A scalar that is the value of an enumeration literal holds an *enumerated wrapping its payload.
	ref any
}

// enumerated is the payload of a scalar evaluated from a scalar-valued enumeration
// literal, which is of its enumeration; a scalar written bare carries none.
type enumerated struct {
	literal *symbols.Symbol
	payload any
}

// measured is the payload of a quantity held by a feature a quantity value type declares,
// which is of that type; one `[` constructs or an operator computes carries none.
type measured struct {
	kind *symbols.Symbol
	// reported is the type a unit system reports the quantity as where it is held as none.
	reported *symbols.Symbol
	quantity *Quantity
}

// payload is the kind-specific payload, unwrapped from an enumerated scalar or a measured quantity.
func (v Value) payload() any {
	switch ref := v.ref.(type) {
	case *enumerated:
		return ref.payload
	case *measured:
		return ref.quantity
	}
	return v.ref
}

// ofQuantityKind is the quantity v as a value of the quantity value type kind; v itself
// for any other value and for no kind.
func (v Value) ofQuantityKind(kind *symbols.Symbol) Value {
	if q := v.Quantity(); q != nil && kind != nil {
		v.ref = &measured{kind: kind, quantity: q}
	}
	return v
}

// reportedAs is the quantity v reported as a value of the quantity value type kind. Only a
// unit system's report reads it: v is held as no type it was not held as before.
func (v Value) reportedAs(kind *symbols.Symbol) Value {
	if q := v.Quantity(); q != nil && kind != nil && v.QuantityKind() == nil {
		v.ref = &measured{reported: kind, quantity: q}
	}
	return v
}

// reportedKind is the quantity value type a unit system reports a quantity as: the type
// it is held as, else the type its declaration names.
func (v Value) reportedKind() *symbols.Symbol {
	if m, ok := v.ref.(*measured); ok && m.kind == nil {
		return m.reported
	}
	return v.QuantityKind()
}

// ErrNotAQuantityValueType reports a quantity said to be held as a type no quantity is held as.
var ErrNotAQuantityValueType = errors.New("not a quantity value type")

// QuantityHeldAs is the quantity v held as the quantity value type kind, as a feature typed by
// kind holds it; refused where kind is no such type or fixes another dimension than v's unit.
func QuantityHeldAs(sem *semantics.Model, v Value, kind *symbols.Symbol) (Value, error) {
	q := v.Quantity()
	if q == nil || !sem.IsQuantityValueType(kind) {
		return Value{}, fmt.Errorf("%w: %s", ErrNotAQuantityValueType, symbols.FQNOf(kind))
	}
	want, fixed := sem.DimensionOfType(kind)
	if got, ok := sem.DimensionOfUnit(q.Unit.Term); fixed && ok && !want.Term.Commensurable(got.Term) {
		return Value{}, fmt.Errorf("%w: %s is no %s (%s, not %s)", ErrTypeMismatch,
			FormatValue(v), symbols.FQNOf(kind), dimensionText(got), dimensionText(want))
	}
	return v.ofQuantityKind(kind), nil
}

// QuantityKind is the quantity value type a quantity was held as; nil for one that was
// held as none and for every other value.
func (v Value) QuantityKind() *symbols.Symbol {
	if m, ok := v.ref.(*measured); ok {
		return m.kind
	}
	return nil
}

// metaobjectValue is an element viewed as an instance of its reflective
// metaclass. Its identity is the element's: the metaclass only says what it is.
type metaobjectValue struct {
	element   *symbols.Symbol
	metaclass *symbols.Symbol
}

// NewMetaobject is the value `x meta T` yields for the element x names: that
// element as an instance of metaclass, the reflective metaclass of its declaration.
func NewMetaobject(element, metaclass *symbols.Symbol) Value {
	return Value{Kind: ValMetaobject, ref: &metaobjectValue{element: element, metaclass: metaclass}}
}

// MetaobjectElement is the element a ValMetaobject denotes; nil for every other kind.
func (v Value) MetaobjectElement() *symbols.Symbol {
	if m, ok := v.ref.(*metaobjectValue); ok && v.Kind == ValMetaobject {
		return m.element
	}
	return nil
}

// MetaobjectClass is the reflective metaclass a ValMetaobject is an instance of;
// nil for every other kind.
func (v Value) MetaobjectClass() *symbols.Symbol {
	if m, ok := v.ref.(*metaobjectValue); ok && v.Kind == ValMetaobject {
		return m.metaclass
	}
	return nil
}

// metaobjectText renders a metaobject as the element it denotes and the
// metaclass it is an instance of: `meta(Pkg::x : KerML::Feature)`.
func (v Value) metaobjectText() string {
	element, metaclass := v.MetaobjectElement(), v.MetaobjectClass()
	if element == nil {
		return "<unknown metaobject>"
	}
	return fmt.Sprintf("meta(%s : %s)", symbolQualifiedText(element), symbolQualifiedText(metaclass))
}

// symbolQualifiedText is a symbol's qualified name in its scope tree, else its own
// name, else unknownText. An unnamed symbol is `<unnamed>` under its owner's name.
func symbolQualifiedText(sym *symbols.Symbol) string {
	if sym == nil {
		return unknownText
	}
	if !sym.Named() {
		if sym.Implicit != nil {
			return symbolQualifiedText(sym.Implicit.Owner) + "::" + unnamedText
		}
		if sym.Expr != nil {
			return symbolQualifiedText(sym.Expr.Owner) + "::" + unnamedText
		}
		if sym.OwnerScope != nil && sym.OwnerScope.Owner() != nil {
			return symbolQualifiedText(sym.OwnerScope.Owner()) + "::" + unnamedText
		}
		return unnamedText
	}
	if fqn := symbols.FQNOf(sym); fqn != "" {
		return fqn
	}
	return sym.Name
}

// NewComplex is the value of one complex number. One with a zero imaginary part
// is the Real its real part is, as 4 / 2 is the Integer 2: equal to it, and
// classified as it is.
func NewComplex(z complex128) Value {
	return Value{Kind: ValComplex, ref: z}
}

// NewStringValue is the value of a string.
func NewStringValue(s string) Value {
	return Value{Kind: ValString, ref: s}
}

// NewSequenceValue wraps an ordered collection. A nil sequence is the empty one.
func NewSequenceValue(seq *Sequence) Value {
	return Value{Kind: ValSequence, ref: seq}
}

// NewSetValue wraps a unique collection. A nil set is the empty one.
func NewSetValue(set *Set) Value {
	return Value{Kind: ValSet, ref: set}
}

// exprValue is a deferred expression closed over the environment it was
// written in; a nil env evaluates it where it is applied.
type exprValue struct {
	node ast.Node
	env  *EvalContext
}

// newExprValue defers evaluation of an expression, closing over env: the
// bindings and scope in force where it was written.
func newExprValue(node ast.Node, env *EvalContext) Value {
	return Value{Kind: valExpr, ref: &exprValue{node: node, env: env}}
}

// NewQuantityValue wraps a magnitude expressed in a measurement unit.
func NewQuantityValue(q *Quantity) Value {
	return Value{Kind: ValQuantity, ref: q}
}

// newVariantValue is the variant a variation was bound to, with the object it
// materialized (0 when it materializes none).
func newVariantValue(variant *symbols.Symbol, instance int64) Value {
	return Value{Kind: ValVariant, ref: variant, Instance: instance}
}

// NewEnumLiteral is the value an enumeration literal that declares no value of
// its own evaluates to: the identity of that literal.
func NewEnumLiteral(sym *symbols.Symbol) Value {
	return Value{Kind: ValEnumLiteral, ref: sym}
}

// ofLiteral is v as the value of a scalar-valued enumeration literal: equal to
// and computing as the scalar, and of the literal's enumeration.
func (v Value) ofLiteral(sym *symbols.Symbol) Value {
	if !isScalar(v) {
		return v
	}
	v.ref = &enumerated{literal: sym, payload: v.payload()}
	return v
}

// EnumeratedValue is scalar as the value of the enumeration literal sym: what
// `high = 3` evaluates to, rebuilt from a wire form that carries both.
func EnumeratedValue(sym *symbols.Symbol, scalar Value) Value {
	return scalar.ofLiteral(sym)
}

// Scalar is v shorn of any enumeration literal identity: the bare scalar a
// scalar-valued literal equals, or v itself for any other value.
func (v Value) Scalar() Value {
	if e, ok := v.ref.(*enumerated); ok {
		v.ref = e.payload
	}
	return v
}

// EnumerationLiteral is the literal a value is: a ValEnumLiteral itself, or
// the literal a scalar was evaluated from. Nil for a value that is no literal.
func (v Value) EnumerationLiteral() *symbols.Symbol {
	if v.Kind == ValEnumLiteral {
		return v.Literal()
	}
	if e, ok := v.ref.(*enumerated); ok {
		return e.literal
	}
	return nil
}

// Str is the text of a ValString; "" for every other kind.
// isBool reports whether v is a boolean constant.
func (v Value) isBool() bool {
	return v.Kind == ValConst && v.Const.Kind == semantics.ValBool
}

func (v Value) Str() string {
	if v.Kind != ValString {
		return ""
	}
	s, _ := v.payload().(string)
	return s
}

// Sequence is the collection of a ValSequence; nil for every other kind.
func (v Value) Sequence() *Sequence {
	if v.Kind != ValSequence {
		return nil
	}
	seq, _ := v.ref.(*Sequence)
	return seq
}

// Set is the collection of a ValSet; nil for every other kind.
func (v Value) Set() *Set {
	if v.Kind != ValSet {
		return nil
	}
	set, _ := v.ref.(*Set)
	return set
}

// expr is the deferred expression of a valExpr; nil for every other kind.
func (v Value) expr() ast.Node {
	if v.Kind != valExpr {
		return nil
	}
	if closure, ok := v.ref.(*exprValue); ok {
		return closure.node
	}
	return nil
}

// exprEnv is the environment a valExpr closes over, or in where it closes over
// none. Tracing is the applying context's: a body applied later is recorded
// as the evaluation reaching it is, not as its creation was.
func (v Value) exprEnv(in *EvalContext) *EvalContext {
	closure, ok := v.ref.(*exprValue)
	if !ok || v.Kind != valExpr || closure.env == nil {
		return in
	}
	if closure.env.trace == in.trace {
		return closure.env
	}
	env := *closure.env
	env.trace = in.trace
	return &env
}

// exprScope is the scope a valExpr closes over, or in where it closes over none.
func (v Value) exprScope(in *symbols.Scope) *symbols.Scope {
	closure, ok := v.ref.(*exprValue)
	if !ok || v.Kind != valExpr || closure.env == nil {
		return in
	}
	return closure.env.scope
}

// Quantity is the payload of a ValQuantity; nil for every other kind.
func (v Value) Quantity() *Quantity {
	if v.Kind != ValQuantity {
		return nil
	}
	q, _ := v.payload().(*Quantity)
	return q
}

// Array is the payload of a ValArray; nil for every other kind.
func (v Value) Array() *Array {
	if v.Kind != ValArray {
		return nil
	}
	a, _ := v.ref.(*Array)
	return a
}

// Vector is the payload of a ValVector; nil for every other kind.
func (v Value) Vector() *Vector {
	if v.Kind != ValVector {
		return nil
	}
	vec, _ := v.ref.(*Vector)
	return vec
}

// VectorQuantity is the payload of a ValVectorQuantity; nil for every other kind.
func (v Value) VectorQuantity() *VectorQuantity {
	if v.Kind != ValVectorQuantity {
		return nil
	}
	vq, _ := v.ref.(*VectorQuantity)
	return vq
}

// MeasurementRef is the payload of a ValMeasurementRef; nil for every other kind.
func (v Value) MeasurementRef() *MeasurementRef {
	if v.Kind != ValMeasurementRef {
		return nil
	}
	ref, _ := v.ref.(*MeasurementRef)
	return ref
}

// TensorQuantity is the payload of a ValTensorQuantity; nil for every other kind.
func (v Value) TensorQuantity() *TensorQuantity {
	if v.Kind != ValTensorQuantity {
		return nil
	}
	tq, _ := v.ref.(*TensorQuantity)
	return tq
}

// CoordinateFrame is the payload of a ValCoordinateFrame; nil for every other kind.
func (v Value) CoordinateFrame() *CoordinateFrame {
	if v.Kind != ValCoordinateFrame {
		return nil
	}
	frame, _ := v.ref.(*CoordinateFrame)
	return frame
}

// CoordinateTransformation is the payload of a ValCoordinateTransformation; nil
// for every other kind.
func (v Value) CoordinateTransformation() *CoordinateTransformation {
	if v.Kind != ValCoordinateTransformation {
		return nil
	}
	t, _ := v.ref.(*CoordinateTransformation)
	return t
}

// Complex is the number a ValComplex is; 0 for every other kind.
func (v Value) Complex() complex128 {
	if v.Kind != ValComplex {
		return 0
	}
	z, _ := v.payload().(complex128)
	return z
}

// Variant is the variant a ValVariant was bound to; nil for every other kind.
func (v Value) Variant() *symbols.Symbol {
	if v.Kind != ValVariant {
		return nil
	}
	sym, _ := v.ref.(*symbols.Symbol)
	return sym
}

// Literal is the enumeration literal a ValEnumLiteral is: a literal is its own
// identity, so two values are the same literal exactly when they name the same
// declaration. Nil for every other kind.
func (v Value) Literal() *symbols.Symbol {
	if v.Kind != ValEnumLiteral {
		return nil
	}
	sym, _ := v.ref.(*symbols.Symbol)
	return sym
}

// LiteralText renders an enumeration literal as it is written, qualified by the
// enumeration it is a literal of: `Color::red`.
func (v Value) LiteralText() string {
	lit := v.Literal()
	if lit == nil {
		return "<unknown enumeration literal>"
	}
	if enum := semantics.EnumerationOwning(lit); enum != nil {
		return enum.Name + "::" + lit.Name
	}
	return lit.Name
}

// Object returns the object a value denotes: an instance, or the object a
// selected variant materialized.
func (v Value) Object() (int64, bool) {
	switch v.Kind {
	case ValInstance:
		return v.Instance, true
	case ValVariant:
		return v.Instance, v.Instance != 0
	default:
		return 0, false
	}
}

// Sequence is an ordered collection (slice-backed). One read empty from a
// quantity-typed declaration remembers the unit its elements would measure in.
// One a lower bound filled may end in required members not yet made (required.go).
type Sequence struct {
	elements    []Value
	elementUnit *Unit
	required    *requiredMembers
	// shaped: the one-element shape one value is held in, charged when a feature holds it.
	shaped bool
}

// NewSequence creates an empty Sequence.
func NewSequence() *Sequence {
	return &Sequence{elements: make([]Value, 0)}
}

// newEmptySequenceOf is the empty sequence of quantities measured in unit, which
// types the identity an aggregate of it yields.
func newEmptySequenceOf(unit Unit) Value {
	return NewSequenceValue(&Sequence{elements: make([]Value, 0), elementUnit: &unit})
}

// emptyElementUnit is the unit an empty sequence's elements are declared in; false for
// a sequence holding elements or read from no quantity-typed declaration.
func (s *Sequence) emptyElementUnit() (Unit, bool) {
	if s == nil || s.elementUnit == nil || s.Size() != 0 {
		return Unit{}, false
	}
	return *s.elementUnit, true
}

// Append adds a value to the end of the sequence.
func (s *Sequence) Append(val Value) {
	if s.required != nil {
		s.elements, s.required = s.Elements(), nil
	}
	s.elements = append(s.elements, val)
}

// At returns the element at the given index (0-based).
func (s *Sequence) At(index int) (Value, error) {
	if index < 0 || index >= s.Size() {
		return Value{}, fmt.Errorf("%w: index %d is outside 0..%d", ErrIndexOutOfRange, index, s.Size()-1)
	}
	if index < len(s.elements) {
		return s.elements[index], nil
	}
	return s.required.at(int64(index - len(s.elements))), nil
}

// Size returns the number of elements.
func (s *Sequence) Size() int {
	if s.required != nil {
		return len(s.elements) + int(s.required.count)
	}
	return len(s.elements)
}

// Elements returns the elements in order (for iteration); the members of a
// required tail are named by their reserved identities, made or not.
func (s *Sequence) Elements() []Value {
	if s.required == nil {
		return s.elements
	}
	out := make([]Value, len(s.elements), s.Size())
	copy(out, s.elements)
	for i := int64(0); i < s.required.count; i++ {
		out = append(out, s.required.at(i))
	}
	return out
}

// Set is a unique collection backed by hash buckets and exact comparisons. A set
// has no inherent order, but enumerating one has to answer in some order, and
// the one it answers in is the canonical order (see canonicalLess): equal sets
// enumerate alike, whatever order their elements were added in.
type Set struct {
	elements map[valueKey][]Value
	order    []Value  // insertion order, the tie-break canonical order falls back to
	sorted   []Value  // canonical order, built on the first read after an Add
	ctx      *Context // judges membership; nil compares values with no context
	// shaped: the one-element shape one value is held in, charged when a feature holds it.
	shaped bool
}

// NewSet creates an empty Set whose membership needs no context.
func NewSet() *Set {
	return NewSetIn(nil)
}

// NewSetIn creates an empty Set judging membership in ctx: a point on a scale is
// the member its magnitude on the reference is. A nil ctx judges with no context.
func NewSetIn(ctx *Context) *Set {
	return &Set{elements: make(map[valueKey][]Value), ctx: ctx}
}

// Add inserts a value into the set (deduplicates by exact value equality).
func (s *Set) Add(val Value) {
	key := s.ctx.valueKey(val)
	bucket := s.elements[key]
	for _, elem := range bucket {
		if s.ctx.valueEqual(elem, val) {
			return
		}
	}
	s.elements[key] = append(bucket, val)
	s.order = append(s.order, val)
	s.sorted = nil
}

// Contains checks if the value is in the set.
func (s *Set) Contains(val Value) bool {
	for _, elem := range s.elements[s.ctx.valueKey(val)] {
		if s.ctx.valueEqual(elem, val) {
			return true
		}
	}
	return false
}

// Size returns the number of unique elements.
func (s *Set) Size() int {
	if s == nil {
		return 0
	}
	return len(s.order)
}

// Elements returns all elements in canonical order.
func (s *Set) Elements() []Value {
	if s.sorted == nil && len(s.order) > 0 {
		s.sorted = append([]Value(nil), s.order...)
		sort.SliceStable(s.sorted, func(i, j int) bool { return s.ctx.canonicalCompare(s.sorted[i], s.sorted[j]) < 0 })
	}
	return append([]Value(nil), s.sorted...)
}

// Equal holds when the sets have the same members, in whatever order.
func (s *Set) Equal(other *Set) bool {
	if s == nil {
		return other.Size() == 0
	}
	return s.ctx.setsEqual(s, other)
}

// setsEqual holds when the sets have the same members in the context. A set
// bucketed under another context may store two elements the context makes one,
// so members are counted as the context tells them apart, not as stored.
func (ctx *Context) setsEqual(s, other *Set) bool {
	if s == nil || other == nil {
		return s.Size() == 0 && other.Size() == 0
	}
	if s.ctx == ctx && other.ctx == ctx {
		return s.Size() == other.Size() && ctx.membersWithin(s, other)
	}
	return ctx.membersWithin(s, other) && ctx.membersWithin(other, s)
}

// membersWithin holds when every member of s is one of other in the context.
func (ctx *Context) membersWithin(s, other *Set) bool {
	for _, elem := range s.order {
		if !ctx.contains(other, elem) {
			return false
		}
	}
	return true
}

// contains is Set.Contains judged in the context rather than the set's own.
// A set bucketed under another context is scanned, since its keys may differ.
func (ctx *Context) contains(s *Set, val Value) bool {
	if s.ctx != ctx {
		for _, elem := range s.order {
			if ctx.valueEqual(elem, val) {
				return true
			}
		}
		return false
	}
	for _, elem := range s.elements[ctx.valueKey(val)] {
		if ctx.valueEqual(elem, val) {
			return true
		}
	}
	return false
}

// setOf builds a set value holding the distinct elements, judged with no context.
func setOf(elements []Value) Value {
	return (*Context)(nil).setOf(elements)
}

// setOf builds a set value holding the elements distinct in the context.
func (ctx *Context) setOf(elements []Value) Value {
	set := NewSetIn(ctx)
	for _, elem := range elements {
		set.Add(elem)
	}
	return NewSetValue(set)
}

// MagnitudeValue is the number a value is as written, Integer or Real, a
// quantity's magnitude included, and whether it is one.
func MagnitudeValue(value Value) (semantics.Value, bool) {
	n, _, ok := Magnitude(value)
	return n, ok
}

// Magnitude is MagnitudeValue with the quantity's unit ("" for a bare number); a
// one-element sequence is read as its element, so its unit is the element's.
func Magnitude(value Value) (semantics.Value, string, bool) {
	value = soleElement(value)
	n, ok := magnitudeOf(value)
	if !ok {
		return semantics.Value{}, "", false
	}
	if q := value.Quantity(); q != nil {
		return n, q.Unit.String(), true
	}
	return n, "", true
}

func magnitudeOf(value Value) (semantics.Value, bool) {
	switch value.Kind {
	case ValConst:
		return value.Const, value.Const.IsNumeric()
	case ValQuantity:
		if q := value.Quantity(); q != nil && q.Num.IsNumeric() {
			return q.Num, true
		}
	}
	return semantics.Value{}, false
}

// Sole is the one value a one-element sequence or set holds, or v itself for
// any other value: what a consumer taking one value reads from a held result.
func (v Value) Sole() Value {
	return soleElement(v)
}
