// Package protoconv converts between the runtime's values and instances and the
// protobuf messages of the API, for every frontend that emits that shape.
package protoconv

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/exec/objref"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// BoundText renders a multiplicity bound; an unevaluable one renders empty.
func BoundText(b semantics.Bound) string {
	if !b.Known {
		return ""
	}
	if b.Infinite {
		return "*"
	}
	return strconv.FormatInt(b.Value, 10)
}

// ElementIdentities names the element a metaobject reflects on the wire by the
// id a client keeps for any element, and resolves such an id back in a model.
type ElementIdentities interface {
	// ElementIdentity is the id of sym: its qualified name, the positional id
	// of an unnamed member, or the element form's `@id`; "" for none.
	ElementIdentity(sym *symbols.Symbol) string
	// ResolveElement is every symbol of sem the id names, in the same forms.
	ResolveElement(id string, sem *semantics.Model) []*symbols.Symbol
}

// ValueToProto converts runtime.Value to protobuf Value. An enumeration literal
// is named by its declaration, which idx supplies the qualified name of.
func ValueToProto(val runtime.Value, idx *symbols.Index) *pb.Value {
	return ValueToProtoIn(nil, val, idx)
}

// ValueToProtoIn converts a value read from a live context, which is what tells
// an object holding no value from one with features: the former crosses as the
// unset arm, as every other surface reads it. rt may be nil for a value no
// context materialized. A metaobject names its element by qualified name alone.
func ValueToProtoIn(rt *runtime.Context, val runtime.Value, idx *symbols.Index) *pb.Value {
	return ValueToProtoWith(rt, val, idx, nil)
}

// ValueToProtoWith is ValueToProtoIn naming a metaobject's element as ids does,
// so an element with no qualified name crosses under the id a client can keep.
func ValueToProtoWith(rt *runtime.Context, val runtime.Value, idx *symbols.Index, ids ElementIdentities) *pb.Value {
	if rt != nil && rt.HoldsNoValue(val) {
		return &pb.Value{Kind: &pb.Value_Unset{Unset: true}}
	}
	if val.EnumerationLiteral() != nil {
		return enumLiteralValueToProto(val, idx)
	}
	// A computed quantity crosses in the unit system the context reports in.
	val = rt.Reported(val)
	switch val.Kind {
	case runtime.ValConst:
		// Map semantics.Value to protobuf based on type
		switch val.Const.Kind {
		case semantics.ValInt:
			if n, fits := val.Const.Int64(); fits {
				return &pb.Value{Kind: &pb.Value_IntValue{IntValue: n}}
			}
			return &pb.Value{Kind: &pb.Value_BigIntValue{BigIntValue: val.Const.FormatInt()}}
		case semantics.ValRational:
			if f, exact := val.Const.BinaryExact(); exact {
				return &pb.Value{Kind: &pb.Value_RealValue{RealValue: f}}
			}
			return &pb.Value{Kind: &pb.Value_RationalValue{RationalValue: RationalToProto(val.Const)}}
		case semantics.ValReal:
			return &pb.Value{Kind: &pb.Value_RealValue{RealValue: val.Const.Real}}
		case semantics.ValBool:
			return &pb.Value{Kind: &pb.Value_BoolValue{BoolValue: val.Const.Bool}}
		case semantics.ValInfinity:
			// The infinity arm is `*` alone; `-*` goes as the double it is.
			if val.Const.IsNegativeInfinity() {
				return &pb.Value{Kind: &pb.Value_RealValue{RealValue: math.Inf(-1)}}
			}
			return &pb.Value{Kind: &pb.Value_Infinity{Infinity: true}}
		default:
			return &pb.Value{Kind: &pb.Value_Null{Null: "unsupported const kind"}}
		}
	case runtime.ValString:
		return &pb.Value{Kind: &pb.Value_StringValue{StringValue: val.Str()}}
	case runtime.ValNull:
		return &pb.Value{Kind: &pb.Value_Null{Null: ""}}
	case runtime.ValInstance:
		return &pb.Value{Kind: &pb.Value_InstanceId{InstanceId: val.Instance}}
	case runtime.ValSequence:
		// Recursively convert sequence elements
		var pbElements []*pb.Value
		held, err := objref.CollectionElements(rt, val)
		if err != nil {
			return &pb.Value{Kind: &pb.Value_Null{Null: err.Error()}}
		}
		for _, elem := range held {
			pbElements = append(pbElements, ValueToProtoWith(rt, elem, idx, ids))
		}
		return &pb.Value{Kind: &pb.Value_Sequence{Sequence: &pb.ValueSequence{Elements: pbElements}}}
	case runtime.ValSet:
		return setToProto(rt, val, idx, ids)
	case runtime.ValVariant:
		// The wire Value has no variant form: the object a selected variant
		// materialized is reported by identity, a valueless selection as unsupported.
		if id, ok := val.Object(); ok {
			return &pb.Value{Kind: &pb.Value_InstanceId{InstanceId: id}}
		}
		return &pb.Value{Kind: &pb.Value_Null{Null: "unsupported: variant selection"}}
	case runtime.ValQuantity:
		pq := QuantityToProto(val.Quantity(), idx)
		if pq == nil {
			return &pb.Value{Kind: &pb.Value_Null{Null: "unsupported: quantity with a non-numeric magnitude"}}
		}
		pq.ValueType = QuantityValueTypeName(val.QuantityKind(), idx)
		return &pb.Value{Kind: &pb.Value_Quantity{Quantity: pq}}
	case runtime.ValEnumLiteral:
		return enumLiteralValueToProto(val, idx)
	case runtime.ValComplex:
		return &pb.Value{Kind: &pb.Value_Complex{Complex: ComplexToProto(val.Complex())}}
	case runtime.ValArray:
		return &pb.Value{Kind: &pb.Value_Array{Array: arrayToProto(rt, val.Array(), idx, ids)}}
	case runtime.ValVector:
		return &pb.Value{Kind: &pb.Value_Vector{Vector: vectorToProto(val.Vector())}}
	case runtime.ValVectorQuantity:
		pvq := vectorQuantityToProto(val.VectorQuantity(), idx)
		if pvq == nil {
			return &pb.Value{Kind: &pb.Value_Null{Null: "unsupported: vector quantity with a non-numeric component"}}
		}
		return &pb.Value{Kind: &pb.Value_VectorQuantity{VectorQuantity: pvq}}
	case runtime.ValMeasurementRef:
		return &pb.Value{Kind: &pb.Value_MeasurementRef{MeasurementRef: MeasurementRefToProto(val.MeasurementRef(), idx)}}
	case runtime.ValFunction:
		if val.FunctionClosesOverBody() {
			return &pb.Value{Kind: &pb.Value_Null{Null: "unsupported: function " + val.FunctionName() + " closing over a body's bindings"}}
		}
		return &pb.Value{Kind: &pb.Value_Function{Function: functionToProto(val, idx)}}
	case runtime.ValTensorQuantity:
		ptq := tensorQuantityToProto(val.TensorQuantity(), idx)
		if ptq == nil {
			return &pb.Value{Kind: &pb.Value_Null{Null: "unsupported: tensor quantity with a non-numeric component"}}
		}
		return &pb.Value{Kind: &pb.Value_TensorQuantity{TensorQuantity: ptq}}
	case runtime.ValMetaobject:
		meta := metaobjectToProto(val, idx, ids)
		if meta == nil {
			return &pb.Value{Kind: &pb.Value_Null{Null: UnsupportedUnidentifiedMetaobject}}
		}
		return &pb.Value{Kind: &pb.Value_Metaobject{Metaobject: meta}}
	case runtime.ValUndetermined:
		return &pb.Value{Kind: &pb.Value_Undetermined{Undetermined: undeterminedToProto(val.Undetermined())}}
	case runtime.ValCoordinateFrame, runtime.ValCoordinateTransformation:
		return coordinateValueToProto(rt, val, idx, ids)
	default:
		return &pb.Value{Kind: &pb.Value_Null{Null: "unsupported"}}
	}
}

// undeterminedToProto carries why a model-level result is open and how many
// values it would hold, the count's bounds as MultiplicityInfo spells them.
func undeterminedToProto(u *runtime.Undetermined) *pb.Undetermined {
	count := u.Count()
	return &pb.Undetermined{
		Reason: u.Reason(),
		Count:  &pb.MultiplicityInfo{Lower: BoundText(count.Lower), Upper: BoundText(count.Upper)},
	}
}

// functionToProto names a function by the calc declaration it is a value of and
// the object it closes over, if any.
func functionToProto(val runtime.Value, idx *symbols.Index) *pb.Function {
	fn := &pb.Function{CalcId: val.FunctionName()}
	if idx != nil && val.Function() != nil {
		fn.CalcId = idx.GetFQN(val.Function())
	}
	if self := val.FunctionSelf(); self != nil {
		fn.SelfId = self.ID
	}
	return fn
}

// enumLiteralValueToProto sends a value that is an enumeration literal — its
// identity alone, or a scalar the literal equals — through the enum_literal arm.
func enumLiteralValueToProto(val runtime.Value, idx *symbols.Index) *pb.Value {
	lit := enumLiteralToProto(val, idx)
	if lit == nil {
		return &pb.Value{Kind: &pb.Value_Null{Null: "unsupported: unresolved enumeration literal"}}
	}
	return &pb.Value{Kind: &pb.Value_EnumLiteral{EnumLiteral: lit}}
}

// UnsupportedUnidentifiedMetaobject is the null arm a metaobject crosses as
// when no id names its element: no qualified name, and ids gives it none.
const UnsupportedUnidentifiedMetaobject = UnsupportedNullPrefix + "metaobject of an element with no identity"

// metaobjectToProto names a metaobject by the element it reflects, which is its
// identity, and by that element's own metaclass; nil when either has no id.
func metaobjectToProto(val runtime.Value, idx *symbols.Index, ids ElementIdentities) *pb.Metaobject {
	element, metaclass := val.MetaobjectElement(), val.MetaobjectClass()
	if element == nil || metaclass == nil || !metaclass.Named() {
		return nil
	}
	elementID, metaclassID := ElementIdentity(element, idx, ids), metaclass.Name
	if idx != nil {
		metaclassID = idx.GetFQN(metaclass)
	}
	if elementID == "" {
		return nil
	}
	return &pb.Metaobject{ElementId: elementID, MetaclassId: metaclassID}
}

// ElementIdentity is the id a metaobject of sym crosses under: what ids gives
// it, else its qualified name in idx; "" when it has neither.
func ElementIdentity(sym *symbols.Symbol, idx *symbols.Index, ids ElementIdentities) string {
	if ids != nil {
		return ids.ElementIdentity(sym)
	}
	if sym == nil || !sym.Named() {
		return ""
	}
	if idx != nil {
		return idx.GetFQN(sym)
	}
	return sym.Name
}

// enumLiteralToProto names a literal by the declaration it is, which is its
// identity, and by the enumeration declaring it, carrying the scalar a valued
// literal equals. Nil for an unresolved literal.
func enumLiteralToProto(val runtime.Value, idx *symbols.Index) *pb.EnumLiteral {
	sym := val.EnumerationLiteral()
	if sym == nil {
		return nil
	}
	lit := &pb.EnumLiteral{
		LiteralId: idx.GetFQN(sym),
		Name:      runtime.NewEnumLiteral(sym).LiteralText(),
	}
	if enum := semantics.EnumerationOwning(sym); enum != nil {
		lit.EnumerationId = idx.GetFQN(enum)
	}
	if val.Kind != runtime.ValEnumLiteral {
		lit.Value = ValueToProto(val.Scalar(), idx)
	}
	return lit
}

// ComplexToProto marshals a complex number as its rectangular parts.
func ComplexToProto(z complex128) *pb.Complex {
	return &pb.Complex{Real: real(z), Imaginary: imag(z)}
}

// ProtoToComplex is the complex number a Complex message carries; an empty
// message is zero, as every proto3 default is.
func ProtoToComplex(pc *pb.Complex) complex128 {
	return complex(pc.GetReal(), pc.GetImaginary())
}

// arrayToProto marshals an array as its dimensions and its row-major elements,
// each converted as any value is.
func arrayToProto(rt *runtime.Context, a *runtime.Array, idx *symbols.Index, ids ElementIdentities) *pb.Array {
	pa := &pb.Array{Dimensions: slices.Clone(a.Dimensions)}
	for _, elem := range a.Elements {
		pa.Elements = append(pa.Elements, ValueToProtoWith(rt, elem, idx, ids))
	}
	return pa
}

// setToProto marshals a set's distinct elements in canonical order, each
// converted as any value is. A member with no wire form withholds the whole
// set: sent as nulls, two such members would read as one repeated.
func setToProto(rt *runtime.Context, val runtime.Value, idx *symbols.Index, ids ElementIdentities) *pb.Value {
	ps := &pb.ValueSet{}
	if s := val.Set(); s != nil {
		for _, elem := range s.Elements() {
			pv := ValueToProtoWith(rt, elem, idx, ids)
			if reason, ok := UnsupportedReason(pv); ok {
				return UnsupportedSet(val, reason)
			}
			ps.Elements = append(ps.Elements, pv)
		}
	}
	return &pb.Value{Kind: &pb.Value_Set{Set: ps}}
}

// UnsupportedNullPrefix opens the non-empty null arm a value without a wire
// form crosses as; the reason follows it.
const UnsupportedNullPrefix = "unsupported: "

// UnsupportedShown is the null arm a value of a kind the wire has no arm for
// crosses as, naming the kind and the value as the REPL shows it.
func UnsupportedShown(shown runtime.Value) *pb.Value_Null {
	return &pb.Value_Null{Null: UnsupportedNullPrefix + shown.Kind.String() + " " + runtime.FormatValue(shown)}
}

// UnsupportedReason reads the non-empty null arm a value without a wire form
// crosses as; the SysML `null` is the empty one.
func UnsupportedReason(pv *pb.Value) (string, bool) {
	if null, ok := pv.GetKind().(*pb.Value_Null); ok && null.Null != "" {
		return strings.TrimPrefix(null.Null, UnsupportedNullPrefix), true
	}
	return "", false
}

// UnsupportedSet is the null arm a set holding a member without a wire form
// crosses as, naming the set and the member's reason.
func UnsupportedSet(shown runtime.Value, reason string) *pb.Value {
	return &pb.Value{Kind: &pb.Value_Null{Null: UnsupportedNullPrefix + runtime.ValSet.String() + " " + runtime.FormatValue(shown) + " holding " + reason}}
}

// tensorQuantityToProto marshals a tensor as its dimensions and one Quantity
// per row-major component; nil if a component's magnitude is not a number.
func tensorQuantityToProto(tq *runtime.TensorQuantity, idx *symbols.Index) *pb.TensorQuantity {
	if tq == nil {
		return nil
	}
	ptq := &pb.TensorQuantity{Dimensions: slices.Clone(tq.Dimensions)}
	for i := range tq.Num {
		pq := QuantityToProto(&runtime.Quantity{Num: tq.Num[i], Unit: tq.Units[i]}, idx)
		if pq == nil {
			return nil
		}
		ptq.Components = append(ptq.Components, pq)
	}
	return ptq
}

// vectorToProto marshals a vector's components, Integer and Real kept apart.
func vectorToProto(v *runtime.Vector) *pb.Vector {
	pv := &pb.Vector{}
	for _, elem := range v.Elements {
		pv.Components = append(pv.Components, ValueToProto(runtime.Value{Kind: runtime.ValConst, Const: elem}, nil))
	}
	return pv
}

// vectorQuantityToProto marshals a vector quantity as one Quantity per axis;
// nil if a component's magnitude is not a number.
func vectorQuantityToProto(vq *runtime.VectorQuantity, idx *symbols.Index) *pb.VectorQuantity {
	pvq := &pb.VectorQuantity{}
	for i := range vq.Num {
		pq := QuantityToProto(&runtime.Quantity{Num: vq.Num[i], Unit: vq.Units[i]}, idx)
		if pq == nil {
			return nil
		}
		pvq.Components = append(pvq.Components, pq)
	}
	return pvq
}

// MeasurementRefToProto marshals a bare reference: the unit as written, what it
// reduces to, and the one declaration it names when it names one.
func MeasurementRefToProto(ref *runtime.MeasurementRef, idx *symbols.Index) *pb.MeasurementRef {
	pm := &pb.MeasurementRef{Unit: ref.Unit.Text, UnitTerm: UnitTermToProto(ref.Unit.Term, idx)}
	if decl := ref.Declaration(); decl != nil {
		pm.UnitId = identity.ReportedID(idx, decl)
	}
	return pm
}

// QuantityValueTypeName names the quantity value type a quantity is held as, by the
// qualified name a client sends back; empty for one held as none or as an unnamed type.
func QuantityValueTypeName(kind *symbols.Symbol, idx *symbols.Index) string {
	if kind == nil || idx == nil || !kind.Named() {
		return ""
	}
	return idx.GetFQN(kind)
}

// QuantityToProto marshals a quantity: the magnitude in the unit written, plus
// what that unit reduces to. Reports nil for a magnitude that is not a number.
func QuantityToProto(q *runtime.Quantity, idx *symbols.Index) *pb.Quantity {
	if q == nil {
		return nil
	}
	pq := &pb.Quantity{Unit: q.Unit.Text, UnitTerm: UnitTermToProto(q.Unit.Term, idx)}
	switch q.Num.Kind {
	case semantics.ValInt:
		if n, fits := q.Num.Int64(); fits {
			pq.Magnitude = &pb.Quantity_IntMagnitude{IntMagnitude: n}
		} else {
			pq.Magnitude = &pb.Quantity_BigIntMagnitude{BigIntMagnitude: q.Num.FormatInt()}
		}
	case semantics.ValRational:
		if f, exact := q.Num.BinaryExact(); exact {
			pq.Magnitude = &pb.Quantity_RealMagnitude{RealMagnitude: f}
		} else {
			pq.Magnitude = &pb.Quantity_RationalMagnitude{RationalMagnitude: RationalToProto(q.Num)}
		}
	case semantics.ValReal:
		pq.Magnitude = &pb.Quantity_RealMagnitude{RealMagnitude: q.Num.Real}
	default:
		return nil
	}
	return pq
}

// RationalToProto marshals an exact Rational no binary64 holds exactly.
func RationalToProto(v semantics.Value) *pb.Rational {
	return &pb.Rational{Numerator: v.RatNumer().FormatInt(), Denominator: v.RatDenom().FormatInt()}
}

// ProtoToRational reads a Rational in lowest terms over a positive denominator,
// one a double holds exactly included: a client sends every exact Rational so.
func ProtoToRational(pr *pb.Rational) (semantics.Value, error) {
	v, ok := semantics.LowestTermsRational(pr.GetNumerator(), pr.GetDenominator())
	if !ok {
		return semantics.Value{}, fmt.Errorf("%w: %q/%q", ErrRationalNotLowestTerms, pr.GetNumerator(), pr.GetDenominator())
	}
	return v, nil
}

// UnitTermToProto marshals a unit's reduction to base units, naming each base
// unit by qualified name: a symbol pointer means nothing to another process.
func UnitTermToProto(term semantics.UnitTerm, idx *symbols.Index) *pb.UnitTerm {
	pt := &pb.UnitTerm{ScaleNum: term.Scale.Num, ScaleDen: term.Scale.Den}
	for _, f := range term.Factors {
		pt.Factors = append(pt.Factors, &pb.UnitFactor{
			UnitId:   identity.ReportedID(idx, f.Unit),
			Exponent: f.Exponent,
		})
	}
	return pt
}

var (
	// ErrQuantityNeedsIndex reports a quantity converted from the wire without
	// the model's symbols, which its base units can only be resolved against.
	ErrQuantityNeedsIndex = errors.New("a quantity needs the model's symbols to be converted from the wire")

	// ErrUnknownBaseUnit reports a base unit the model does not declare, so no
	// unit can be rebuilt from the reduction naming it.
	ErrUnknownBaseUnit = errors.New("unknown base unit")

	// ErrNotAMeasurementUnit reports a reduction naming a symbol that is not a
	// measurement unit, which nothing is measured in.
	ErrNotAMeasurementUnit = errors.New("not a measurement unit")

	// ErrScaleNotAFactor reports a reduction composing a measurement scale with
	// other factors, a scale or a power: a point on a scale is no unit to compose.
	ErrScaleNotAFactor = errors.New("measurement scale is not a unit factor")

	// ErrUnitScaleUnusable reports a unit reduction whose scale is zero, undefined
	// or not finite, which no magnitude can be converted through.
	ErrUnitScaleUnusable = errors.New("unit scale is not a usable ratio")

	// ErrUnitExponentUnusable reports a unit factor raised to a power that is not
	// a finite number, which measures no dimension.
	ErrUnitExponentUnusable = errors.New("unit exponent is not a finite number")

	// ErrUnitNotReduced reports a named unit sent without its reduction, over
	// which alone commensurability is decided.
	ErrUnitNotReduced = errors.New("unit carries no reduction to base units")

	// ErrUnitTextMismatch reports a unit whose text names units that do not
	// reduce to the unit_term sent with it, so the two describe different units.
	ErrUnitTextMismatch = errors.New("unit as written does not reduce to its unit_term")
	// ErrUnsetNotAccepted reports the unset arm arriving as an input. It reports
	// that a feature value holds no value, which is something to read, not to supply.
	ErrUnsetNotAccepted = errors.New("unset is not a value a caller can supply")
	// ErrUndeterminedNotAccepted reports the undetermined arm arriving as an input.
	// It reports that the model fixes no answer, which is something to read, not to supply.
	ErrUndeterminedNotAccepted = errors.New("undetermined is not a value a caller can supply")

	// ErrInfinityNotAsserted reports the infinity arm arriving as false. The arm
	// is the unbounded value itself, so false states no value at all.
	ErrInfinityNotAsserted = errors.New("the infinity arm states no value unless it is true")

	// ErrArrayDimensionNotPositive reports an array sent with a dimension of no
	// extent, which Collections::Array declares as dimensions: Positive.
	ErrArrayDimensionNotPositive = errors.New("array dimension is not positive")

	// ErrArrayShapeMismatch reports an array whose elements do not fill its
	// dimensions, so no row-major reading of them has that shape.
	ErrArrayShapeMismatch = errors.New("array elements do not fill its dimensions")

	// ErrVectorComponentNotNumeric reports a vector component sent as something
	// other than an Integer or a Real, which a numerical vector has none of.
	ErrVectorComponentNotNumeric = errors.New("vector component is not a number")

	// ErrBigIntegerNotDecimal reports a big_int_value or big_int_magnitude
	// that is not canonical decimal: an optional `-`, no `+`, no leading zero.
	ErrBigIntegerNotDecimal = errors.New("big Integer is not decimal")

	// ErrRationalNotLowestTerms reports a rational_value or rational_magnitude
	// that is not in lowest terms over a positive denominator, each canonical decimal.
	ErrRationalNotLowestTerms = errors.New("rational is not in lowest terms over a positive denominator")

	// ErrVectorQuantityEmpty reports a vector quantity of no components, whose
	// num is Number[1..*].
	ErrVectorQuantityEmpty = errors.New("vector quantity has no components")

	// ErrMeasurementRefNeedsIndex reports a measurement reference converted from
	// the wire without the model's symbols, which its units resolve against.
	ErrMeasurementRefNeedsIndex = errors.New("a measurement reference needs the model's symbols to be converted from the wire")

	// ErrMeasurementRefEmpty reports a measurement reference sent with no unit
	// text, no reduction and no declaration: nothing it could refer to.
	ErrMeasurementRefEmpty = errors.New("measurement reference names no unit")

	// ErrUnknownMeasurementUnit reports a unit_id the model does not declare
	// uniquely, so no reference can name the declaration.
	ErrUnknownMeasurementUnit = errors.New("unknown measurement unit")

	// ErrUnitIDMismatch reports a unit_id whose declaration the unit text sent
	// with it does not spell, so the two name different units.
	ErrUnitIDMismatch = errors.New("unit as written does not spell unit_id")

	// ErrFunctionNeedsRuntime reports a Function read with no runtime to bind
	// its calc in: only a runtime can turn a calc's name into a callable value.
	ErrFunctionNeedsRuntime = errors.New("function needs a runtime to bind its calc")

	// ErrFunctionUnbound reports a Function naming no calc of the model read as
	// a function, or an object the runtime does not hold.
	ErrFunctionUnbound = errors.New("function names no calc of this model")

	// ErrMetaobjectUnbound reports a Metaobject naming no element of the model,
	// or one no reflective metaclass of the model's libraries classifies.
	ErrMetaobjectUnbound = errors.New("metaobject names no element of this model")

	// ErrMetaobjectAmbiguous reports a Metaobject whose element_id names more than
	// one element of the model, so it identifies none of them.
	ErrMetaobjectAmbiguous = errors.New("metaobject names more than one element of this model")

	// ErrMetaclassMismatch reports a Metaobject sent with a metaclass_id other
	// than the one the model classifies its element by.
	ErrMetaclassMismatch = errors.New("metaclass_id is not the element's metaclass")

	// ErrSetElementRepeated reports a set sent with an element twice, which a
	// set holds once; a sender meaning both meant a sequence.
	ErrSetElementRepeated = errors.New("set element is repeated")

	// ErrTensorDimensionNotPositive reports a tensor sent with a dimension of no
	// extent, which its TensorMeasurementReference declares as Positive.
	ErrTensorDimensionNotPositive = errors.New("tensor dimension is not positive")

	// ErrTensorShapeMismatch reports a tensor whose components do not fill its
	// dimensions, so no row-major reading of them has that shape.
	ErrTensorShapeMismatch = errors.New("tensor components do not fill its dimensions")

	// ErrTensorComponentMissing reports a tensor component sent as an empty
	// message, which carries no quantity.
	ErrTensorComponentMissing = errors.New("tensor component carries no quantity")
)

// ValueCarriesSet reports whether a value, or any value nested in it, is a
// ValueSet: the kind set_values governs.
func ValueCarriesSet(pv *pb.Value) bool {
	return valueCarries(pv, func(v *pb.Value) bool {
		_, ok := v.GetKind().(*pb.Value_Set)
		return ok
	})
}

// ValueCarriesTensor reports whether a value, or any value nested in it, is a
// TensorQuantity: the kind tensor_values governs.
func ValueCarriesTensor(pv *pb.Value) bool {
	return valueCarries(pv, func(v *pb.Value) bool {
		_, ok := v.GetKind().(*pb.Value_TensorQuantity)
		return ok
	})
}

// ValueCarriesMeasurementRef reports whether a value, or any value nested in
// it, is a MeasurementRef: the kind measurement_refs governs.
func ValueCarriesMeasurementRef(pv *pb.Value) bool {
	return valueCarries(pv, func(v *pb.Value) bool {
		_, ok := v.GetKind().(*pb.Value_MeasurementRef)
		return ok
	})
}

// ValueCarriesFunction reports whether a value, or any value nested in it, is a
// Function: the kind function_values governs.
func ValueCarriesFunction(pv *pb.Value) bool {
	return valueCarries(pv, func(v *pb.Value) bool {
		_, ok := v.GetKind().(*pb.Value_Function)
		return ok
	})
}

// ValueCarriesMetaobject reports whether a value, or any value nested in it, is
// a Metaobject: the kind metaobject_values governs.
func ValueCarriesMetaobject(pv *pb.Value) bool {
	return valueCarries(pv, func(v *pb.Value) bool {
		_, ok := v.GetKind().(*pb.Value_Metaobject)
		return ok
	})
}

// ValueCarriesInfinity reports whether a value, or any value nested in it, is
// the unbounded value: the kind infinity_value governs.
func ValueCarriesInfinity(pv *pb.Value) bool {
	return valueCarries(pv, func(v *pb.Value) bool {
		_, ok := v.GetKind().(*pb.Value_Infinity)
		return ok
	})
}

// ValueCarriesBigInt reports whether a value, or any value nested in it, holds
// an Integer beyond int64: the arms the big_int_values capability governs.
func ValueCarriesBigInt(pv *pb.Value) bool {
	return valueCarries(pv, ValueHoldsBigInt)
}

// ValueHoldsBigInt reports whether a value is itself an Integer beyond int64 or
// carries one as a vector component or a quantity magnitude, its own or a
// component's; a collection's elements are values of their own, which it
// leaves to the caller.
func ValueHoldsBigInt(pv *pb.Value) bool {
	switch k := pv.GetKind().(type) {
	case *pb.Value_BigIntValue:
		return true
	case *pb.Value_Vector:
		return slices.ContainsFunc(k.Vector.GetComponents(), isBigIntValue)
	case *pb.Value_Quantity:
		return quantityHoldsBigInt(k.Quantity)
	case *pb.Value_VectorQuantity:
		return slices.ContainsFunc(k.VectorQuantity.GetComponents(), quantityHoldsBigInt)
	case *pb.Value_TensorQuantity:
		return slices.ContainsFunc(k.TensorQuantity.GetComponents(), quantityHoldsBigInt)
	case *pb.Value_EnumLiteral:
		return k.EnumLiteral.GetValue() != nil && ValueCarriesBigInt(k.EnumLiteral.GetValue())
	case *pb.Value_CoordinateFrame, *pb.Value_CoordinateTransformation:
		_, quantities := coordinateParts(pv)
		return slices.ContainsFunc(quantities, quantityHoldsBigInt)
	}
	return false
}

// DocumentValueHoldsBigInt reports whether a document value is an Integer
// beyond int64, a quantity whose magnitude is one, or an event row whose time is.
func DocumentValueHoldsBigInt(dv *pb.DocumentValue) bool {
	switch k := dv.GetKind().(type) {
	case *pb.DocumentValue_BigIntValue:
		return true
	case *pb.DocumentValue_Quantity:
		return quantityHoldsBigInt(k.Quantity)
	case *pb.DocumentValue_Event:
		return DocumentValueHoldsBigInt(k.Event.GetTime())
	}
	return false
}

func isBigIntValue(pv *pb.Value) bool {
	_, ok := pv.GetKind().(*pb.Value_BigIntValue)
	return ok
}

func quantityHoldsBigInt(q *pb.Quantity) bool {
	_, ok := q.GetMagnitude().(*pb.Quantity_BigIntMagnitude)
	return ok
}

// ValueCarriesRational reports whether a value, or any value nested in it, holds
// an exact Rational: the arms the rational_values capability governs.
func ValueCarriesRational(pv *pb.Value) bool {
	return valueCarries(pv, ValueHoldsRational)
}

// ValueHoldsRational reports whether a value is itself an exact Rational or
// carries one as a vector component or a quantity magnitude, its own or a
// component's; a collection's elements are left to the caller.
func ValueHoldsRational(pv *pb.Value) bool {
	switch k := pv.GetKind().(type) {
	case *pb.Value_RationalValue:
		return true
	case *pb.Value_Vector:
		return slices.ContainsFunc(k.Vector.GetComponents(), isRationalValue)
	case *pb.Value_Quantity:
		return quantityHoldsRational(k.Quantity)
	case *pb.Value_VectorQuantity:
		return slices.ContainsFunc(k.VectorQuantity.GetComponents(), quantityHoldsRational)
	case *pb.Value_TensorQuantity:
		return slices.ContainsFunc(k.TensorQuantity.GetComponents(), quantityHoldsRational)
	case *pb.Value_EnumLiteral:
		return k.EnumLiteral.GetValue() != nil && ValueCarriesRational(k.EnumLiteral.GetValue())
	case *pb.Value_CoordinateFrame, *pb.Value_CoordinateTransformation:
		_, quantities := coordinateParts(pv)
		return slices.ContainsFunc(quantities, quantityHoldsRational)
	}
	return false
}

// DocumentValueHoldsRational reports whether a document value is an exact
// Rational, a quantity whose magnitude is one, or an event row whose time is.
func DocumentValueHoldsRational(dv *pb.DocumentValue) bool {
	switch k := dv.GetKind().(type) {
	case *pb.DocumentValue_RationalValue:
		return true
	case *pb.DocumentValue_Quantity:
		return quantityHoldsRational(k.Quantity)
	case *pb.DocumentValue_Event:
		return DocumentValueHoldsRational(k.Event.GetTime())
	}
	return false
}

// RationalsAsReals rewrites in place each rational arm of pv, nested ones
// included, that a double holds exactly as that double: the form a service
// without rational_values reads. A Rational no double holds is left as it is.
func RationalsAsReals(pv *pb.Value) {
	switch k := pv.GetKind().(type) {
	case *pb.Value_RationalValue:
		if f, ok := binaryRational(k.RationalValue); ok {
			pv.Kind = &pb.Value_RealValue{RealValue: f}
		}
	case *pb.Value_Quantity:
		quantityRationalAsReal(k.Quantity)
	case *pb.Value_VectorQuantity:
		for _, q := range k.VectorQuantity.GetComponents() {
			quantityRationalAsReal(q)
		}
	case *pb.Value_TensorQuantity:
		for _, q := range k.TensorQuantity.GetComponents() {
			quantityRationalAsReal(q)
		}
	case *pb.Value_EnumLiteral:
		RationalsAsReals(k.EnumLiteral.GetValue())
	case *pb.Value_CoordinateFrame, *pb.Value_CoordinateTransformation:
		_, quantities := coordinateParts(pv)
		for _, q := range quantities {
			quantityRationalAsReal(q)
		}
	}
	for _, nested := range NestedValues(pv) {
		RationalsAsReals(nested)
	}
}

// DocumentRationalAsReal is RationalsAsReals for a document value.
func DocumentRationalAsReal(dv *pb.DocumentValue) {
	switch k := dv.GetKind().(type) {
	case *pb.DocumentValue_RationalValue:
		if f, ok := binaryRational(k.RationalValue); ok {
			dv.Kind = &pb.DocumentValue_RealValue{RealValue: f}
		}
	case *pb.DocumentValue_Quantity:
		quantityRationalAsReal(k.Quantity)
	case *pb.DocumentValue_Event:
		DocumentRationalAsReal(k.Event.GetTime())
	}
}

func quantityRationalAsReal(q *pb.Quantity) {
	if m, ok := q.GetMagnitude().(*pb.Quantity_RationalMagnitude); ok {
		if f, ok := binaryRational(m.RationalMagnitude); ok {
			q.Magnitude = &pb.Quantity_RealMagnitude{RealMagnitude: f}
		}
	}
}

// binaryRational is the double a lowest-terms Rational is exactly, if any.
func binaryRational(pr *pb.Rational) (float64, bool) {
	v, ok := semantics.LowestTermsRational(pr.GetNumerator(), pr.GetDenominator())
	if !ok {
		return 0, false
	}
	return v.BinaryExact()
}

func isRationalValue(pv *pb.Value) bool {
	_, ok := pv.GetKind().(*pb.Value_RationalValue)
	return ok
}

func quantityHoldsRational(q *pb.Quantity) bool {
	_, ok := q.GetMagnitude().(*pb.Quantity_RationalMagnitude)
	return ok
}

// ValueCarriesComplex reports whether a value, or any value nested in it, is a
// Complex: the kind the complex_values capability governs.
func ValueCarriesComplex(pv *pb.Value) bool {
	return valueCarries(pv, func(v *pb.Value) bool {
		_, ok := v.GetKind().(*pb.Value_Complex)
		return ok
	})
}

// ValueCarriesStructured reports whether a value, or any value nested in it, is
// an Array, a Vector or a VectorQuantity: the kinds structured_values governs.
func ValueCarriesStructured(pv *pb.Value) bool {
	return valueCarries(pv, func(v *pb.Value) bool {
		switch v.GetKind().(type) {
		case *pb.Value_Array, *pb.Value_Vector, *pb.Value_VectorQuantity:
			return true
		}
		return false
	})
}

// valueCarries reports whether is holds of pv or of any value nested in it.
func valueCarries(pv *pb.Value, is func(*pb.Value) bool) bool {
	if is(pv) {
		return true
	}
	for _, nested := range NestedValues(pv) {
		if valueCarries(nested, is) {
			return true
		}
	}
	return false
}

// NestedValues lists the Values a value holds directly: the members of a sequence, set,
// array or vector, and the origins, directions and translations of a frame or transformation.
func NestedValues(pv *pb.Value) []*pb.Value {
	switch k := pv.GetKind().(type) {
	case *pb.Value_Sequence:
		return k.Sequence.GetElements()
	case *pb.Value_Set:
		return k.Set.GetElements()
	case *pb.Value_Array:
		return k.Array.GetElements()
	case *pb.Value_Vector:
		return k.Vector.GetComponents()
	case *pb.Value_CoordinateFrame, *pb.Value_CoordinateTransformation:
		values, _ := coordinateParts(pv)
		return values
	}
	return nil
}

// ProtoToValueIn converts a protobuf Value to a runtime.Value in the model idx
// and sem describe, resolving a quantity's base units against them. Inverse of
// ValueToProto. A function, which only a runtime can bind, is refused: read
// one with ProtoToRuntimeValue.
func ProtoToValueIn(pv *pb.Value, idx *symbols.Index, sem *semantics.Model) (runtime.Value, error) {
	return ProtoToRuntimeValue(nil, pv, idx, sem)
}

// ProtoToRuntimeValue is ProtoToValueIn for a value bound for the runtime rt,
// which is what a function's calc is bound in and its object looked up in;
// rt may be nil for a value naming no function. A metaobject's element is
// resolved by qualified name alone.
func ProtoToRuntimeValue(rt *runtime.Context, pv *pb.Value, idx *symbols.Index, sem *semantics.Model) (runtime.Value, error) {
	return ProtoToRuntimeValueWith(rt, pv, idx, sem, nil)
}

// ProtoToRuntimeValueWith is ProtoToRuntimeValue resolving a metaobject's
// element as ids does, in every form ValueToProtoWith names one.
func ProtoToRuntimeValueWith(rt *runtime.Context, pv *pb.Value, idx *symbols.Index, sem *semantics.Model, ids ElementIdentities) (runtime.Value, error) {
	if pv == nil {
		return runtime.Value{Kind: runtime.ValNull}, nil
	}
	switch k := pv.GetKind().(type) {
	case *pb.Value_Unset:
		return runtime.Value{}, ErrUnsetNotAccepted
	case *pb.Value_Undetermined:
		return runtime.Value{}, ErrUndeterminedNotAccepted
	case *pb.Value_CoordinateFrame:
		return runtime.Value{}, ErrCoordinateFrameNotAccepted
	case *pb.Value_CoordinateTransformation:
		return runtime.Value{}, ErrCoordinateTransformationNotAccepted
	case *pb.Value_Quantity:
		return ProtoToQuantity(k.Quantity, idx, sem)
	case *pb.Value_EnumLiteral:
		return enumLiteralFromProto(rt, k.EnumLiteral, idx, sem)
	case *pb.Value_Function:
		return functionFromProto(rt, k.Function, idx)
	case *pb.Value_Metaobject:
		return metaobjectFromProto(k.Metaobject, idx, sem, ids)
	case *pb.Value_Sequence:
		seq := runtime.NewSequence()
		if k.Sequence != nil {
			for _, elem := range k.Sequence.Elements {
				val, err := ProtoToRuntimeValueWith(rt, elem, idx, sem, ids)
				if err != nil {
					return runtime.Value{}, err
				}
				seq.Append(val)
			}
		}
		return runtime.NewSequenceValue(seq), nil
	case *pb.Value_Set:
		return protoToSet(rt, k.Set, idx, sem, ids)
	case *pb.Value_TensorQuantity:
		return protoToTensorQuantity(k.TensorQuantity, idx, sem)
	case *pb.Value_Array:
		return protoToArray(rt, k.Array, idx, sem, ids)
	case *pb.Value_Vector:
		return protoToVector(k.Vector)
	case *pb.Value_VectorQuantity:
		return protoToVectorQuantity(k.VectorQuantity, idx, sem)
	case *pb.Value_MeasurementRef:
		return ProtoToMeasurementRef(k.MeasurementRef, idx, sem)
	case *pb.Value_Infinity:
		if !k.Infinity {
			return runtime.Value{}, ErrInfinityNotAsserted
		}
		return ProtoToScalar(pv), nil
	case *pb.Value_BigIntValue:
		num, err := ProtoToBigInteger(k.BigIntValue)
		if err != nil {
			return runtime.Value{}, err
		}
		return runtime.Value{Kind: runtime.ValConst, Const: num}, nil
	case *pb.Value_RationalValue:
		num, err := ProtoToRational(k.RationalValue)
		if err != nil {
			return runtime.Value{}, err
		}
		return runtime.Value{Kind: runtime.ValConst, Const: num}, nil
	default:
		return ProtoToScalar(pv), nil
	}
}

// functionFromProto binds a function to the calc its calc_id names in rt's
// model, read as a value in its own scope. Objects live only within the call that
// created them, so a self_id names none of this call's: it is refused rather
// than matched to whichever object this call happened to number the same.
func functionFromProto(rt *runtime.Context, fn *pb.Function, idx *symbols.Index) (runtime.Value, error) {
	if fn == nil || fn.GetCalcId() == "" {
		return runtime.Value{}, fmt.Errorf("%w: calc_id is empty", ErrFunctionUnbound)
	}
	if rt == nil || idx == nil {
		return runtime.Value{}, fmt.Errorf("%w: function %s", ErrFunctionNeedsRuntime, fn.GetCalcId())
	}
	if fn.GetSelfId() != 0 {
		return runtime.Value{}, fmt.Errorf(
			"%w: %s: self_id %d names no object of this call: an object lives only within the response that created it",
			ErrFunctionUnbound, fn.GetCalcId(), fn.GetSelfId())
	}
	for _, sym := range idx.LookupReported(fn.GetCalcId()) {
		val, isFunction, err := rt.FunctionValue(sym)
		if !isFunction {
			continue
		}
		if err != nil {
			return runtime.Value{}, fmt.Errorf("%w: %s: %v", ErrFunctionUnbound, fn.GetCalcId(), err)
		}
		return val, nil
	}
	return runtime.Value{}, fmt.Errorf("%w: %s is not a calc", ErrFunctionUnbound, fn.GetCalcId())
}

// metaobjectFromProto binds a metaobject to the one element its element_id
// names, reflected on as the metaclass the model classifies it by. A name two
// declarations share identifies neither, and a metaclass_id naming another
// metaclass is refused rather than read as a cast.
func metaobjectFromProto(meta *pb.Metaobject, idx *symbols.Index, sem *semantics.Model, ids ElementIdentities) (runtime.Value, error) {
	if meta == nil || meta.GetElementId() == "" {
		return runtime.Value{}, fmt.Errorf("%w: element_id is empty", ErrMetaobjectUnbound)
	}
	if idx == nil || sem == nil {
		return runtime.Value{}, fmt.Errorf("%w: metaobject %s: no model to resolve it against", ErrMetaobjectUnbound, meta.GetElementId())
	}
	var element, metaclass *symbols.Symbol
	for _, sym := range ResolveElement(meta.GetElementId(), idx, sem, ids) {
		mc := sem.MetaclassOf(sym)
		if mc == nil || sym == element {
			continue
		}
		if element != nil {
			return runtime.Value{}, fmt.Errorf("%w: %s", ErrMetaobjectAmbiguous, meta.GetElementId())
		}
		element, metaclass = sym, mc
	}
	if element == nil {
		return runtime.Value{}, fmt.Errorf("%w: %s", ErrMetaobjectUnbound, meta.GetElementId())
	}
	if meta.GetMetaclassId() != "" && meta.GetMetaclassId() != idx.GetFQN(metaclass) {
		return runtime.Value{}, fmt.Errorf("%w: %s is classified by %s, not %s",
			ErrMetaclassMismatch, meta.GetElementId(), idx.GetFQN(metaclass), meta.GetMetaclassId())
	}
	return runtime.NewMetaobject(element, metaclass), nil
}

// ResolveElement is every symbol of sem the id of a metaobject's element names:
// as ids reads one, else the declarations of that qualified name in idx.
func ResolveElement(id string, idx *symbols.Index, sem *semantics.Model, ids ElementIdentities) []*symbols.Symbol {
	if ids != nil {
		return ids.ResolveElement(id, sem)
	}
	return idx.LookupReported(id)
}

// protoToSet rebuilds a set from elements sent in any order, refusing one sent
// twice rather than reading the two as one.
func protoToSet(rt *runtime.Context, ps *pb.ValueSet, idx *symbols.Index, sem *semantics.Model, ids ElementIdentities) (runtime.Value, error) {
	set := runtime.NewSetIn(rt)
	for i, elem := range ps.GetElements() {
		val, err := ProtoToRuntimeValueWith(rt, elem, idx, sem, ids)
		if err != nil {
			return runtime.Value{}, err
		}
		if set.Contains(val) {
			return runtime.Value{}, fmt.Errorf("%w: element %d, %s", ErrSetElementRepeated, i+1, runtime.FormatValue(val))
		}
		set.Add(val)
	}
	return runtime.NewSetValue(set), nil
}

// protoToTensorQuantity rebuilds a tensor of any rank, refusing a shape its
// components do not fill, each component read exactly as a scalar Quantity is.
func protoToTensorQuantity(ptq *pb.TensorQuantity, idx *symbols.Index, sem *semantics.Model) (runtime.Value, error) {
	dimensions := slices.Clone(ptq.GetDimensions())
	if err := CheckTensorShape(dimensions, len(ptq.GetComponents())); err != nil {
		return runtime.Value{}, err
	}
	num := make([]semantics.Value, 0, len(ptq.GetComponents()))
	units := make([]runtime.Unit, 0, len(ptq.GetComponents()))
	for i, comp := range ptq.GetComponents() {
		if comp == nil {
			return runtime.Value{}, fmt.Errorf("%w: component %d", ErrTensorComponentMissing, i+1)
		}
		val, err := ProtoToQuantity(comp, idx, sem)
		if err != nil {
			return runtime.Value{}, fmt.Errorf("component %d: %w", i+1, err)
		}
		q := val.Quantity()
		num = append(num, q.Num)
		units = append(units, q.Unit)
	}
	return runtime.NewTensorQuantityValue(dimensions, num, units), nil
}

// protoToArray rebuilds an array, refusing a shape its elements do not fill
// rather than reading them under some other shape.
func protoToArray(rt *runtime.Context, pa *pb.Array, idx *symbols.Index, sem *semantics.Model, ids ElementIdentities) (runtime.Value, error) {
	dimensions := slices.Clone(pa.GetDimensions())
	if err := CheckArrayShape(dimensions, len(pa.GetElements())); err != nil {
		return runtime.Value{}, err
	}
	elements := make([]runtime.Value, 0, len(pa.GetElements()))
	for _, elem := range pa.GetElements() {
		val, err := ProtoToRuntimeValueWith(rt, elem, idx, sem, ids)
		if err != nil {
			return runtime.Value{}, err
		}
		elements = append(elements, val)
	}
	return runtime.NewArrayValue(dimensions, elements), nil
}

// CheckArrayShape reports whether count elements fill dimensions in row-major
// order: every dimension positive and their product (one for rank 0) count.
func CheckArrayShape(dimensions []int64, count int) error {
	return checkShape(dimensions, count, ErrArrayDimensionNotPositive, ErrArrayShapeMismatch)
}

// CheckTensorShape is CheckArrayShape for a tensor's components, reported as
// the tensor errors.
func CheckTensorShape(dimensions []int64, count int) error {
	return checkShape(dimensions, count, ErrTensorDimensionNotPositive, ErrTensorShapeMismatch)
}

func checkShape(dimensions []int64, count int, notPositive, mismatch error) error {
	size := int64(1)
	for i, d := range dimensions {
		if d < 1 {
			return fmt.Errorf("%w: dimension %d is %d", notPositive, i+1, d)
		}
		if size > math.MaxInt64/d {
			return fmt.Errorf("%w: flattenedSize of dimensions %v is beyond the addressable range", mismatch, dimensions)
		}
		size *= d
	}
	if size != int64(count) {
		return fmt.Errorf("%w: %d elements under dimensions %v (flattenedSize %d)",
			mismatch, count, dimensions, size)
	}
	return nil
}

// protoToVector rebuilds a vector from components that are each an Integer or
// a Real, refusing any other arm rather than reading it as a number.
func protoToVector(pv *pb.Vector) (runtime.Value, error) {
	components := make([]semantics.Value, 0, len(pv.GetComponents()))
	for i, comp := range pv.GetComponents() {
		num, err := protoToNumber(comp)
		if err != nil {
			return runtime.Value{}, fmt.Errorf("%w: component %d", err, i+1)
		}
		components = append(components, num)
	}
	return runtime.NewVectorValue(components), nil
}

// protoToNumber is the Integer or Real a value holds; any other arm is an error.
func protoToNumber(pv *pb.Value) (semantics.Value, error) {
	switch k := pv.GetKind().(type) {
	case *pb.Value_IntValue:
		return semantics.IntValue(k.IntValue), nil
	case *pb.Value_BigIntValue:
		return ProtoToBigInteger(k.BigIntValue)
	case *pb.Value_RationalValue:
		return ProtoToRational(k.RationalValue)
	case *pb.Value_RealValue:
		return semantics.Value{Kind: semantics.ValReal, Real: k.RealValue}, nil
	}
	return semantics.Value{}, ErrVectorComponentNotNumeric
}

// protoToVectorQuantity rebuilds a vector quantity axis by axis, each
// component read exactly as a scalar Quantity is.
func protoToVectorQuantity(pvq *pb.VectorQuantity, idx *symbols.Index, sem *semantics.Model) (runtime.Value, error) {
	if len(pvq.GetComponents()) == 0 {
		return runtime.Value{}, ErrVectorQuantityEmpty
	}
	num := make([]semantics.Value, 0, len(pvq.GetComponents()))
	units := make([]runtime.Unit, 0, len(pvq.GetComponents()))
	for i, comp := range pvq.GetComponents() {
		if comp == nil {
			return runtime.Value{}, fmt.Errorf("%w: component %d carries no quantity", ErrVectorComponentNotNumeric, i+1)
		}
		val, err := ProtoToQuantity(comp, idx, sem)
		if err != nil {
			return runtime.Value{}, fmt.Errorf("component %d: %w", i+1, err)
		}
		q := val.Quantity()
		num = append(num, q.Num)
		units = append(units, q.Unit)
	}
	return runtime.NewVectorQuantityValue(num, units), nil
}

// ProtoToQuantity rebuilds a quantity from the wire: the magnitude as sent, in
// the unit as written — read as the product of the named units it composes, so
// an operation over it cancels and merges them — over the base units idx
// resolves its reduction to.
func ProtoToQuantity(pq *pb.Quantity, idx *symbols.Index, sem *semantics.Model) (runtime.Value, error) {
	if pq == nil {
		return runtime.Value{Kind: runtime.ValNull}, nil
	}
	if (idx == nil || sem == nil) && len(pq.GetUnitTerm().GetFactors()) > 0 {
		return runtime.Value{}, fmt.Errorf("%w: %s", ErrQuantityNeedsIndex, pq.GetUnit())
	}
	if pq.GetUnitTerm() == nil && pq.GetUnit() != "" {
		return runtime.Value{}, fmt.Errorf("%w: %s", ErrUnitNotReduced, pq.GetUnit())
	}
	term, err := protoToUnitTerm(pq.GetUnitTerm(), idx, sem)
	if err != nil {
		return runtime.Value{}, err
	}

	var num semantics.Value
	switch m := pq.GetMagnitude().(type) {
	case *pb.Quantity_IntMagnitude:
		num = semantics.IntValue(m.IntMagnitude)
	case *pb.Quantity_BigIntMagnitude:
		num, err = ProtoToBigInteger(m.BigIntMagnitude)
		if err != nil {
			return runtime.Value{}, fmt.Errorf("quantity in %q: %w", pq.GetUnit(), err)
		}
	case *pb.Quantity_RationalMagnitude:
		num, err = ProtoToRational(m.RationalMagnitude)
		if err != nil {
			return runtime.Value{}, fmt.Errorf("quantity in %q: %w", pq.GetUnit(), err)
		}
	case *pb.Quantity_RealMagnitude:
		num = semantics.Value{Kind: semantics.ValReal, Real: m.RealMagnitude}
	default:
		return runtime.Value{}, fmt.Errorf("quantity in %q carries no magnitude", pq.GetUnit())
	}

	product, term, err := unitProductOfText(pq.GetUnit(), term, idx, sem)
	if err != nil {
		return runtime.Value{}, err
	}
	text := pq.GetUnit()
	if text == "" && !product.IsEmpty() {
		text = product.String()
	}
	unit := runtime.Unit{Text: text, Product: product, Term: term}
	val := runtime.NewQuantityValue(&runtime.Quantity{Num: num, Unit: unit})
	if pq.GetValueType() == "" {
		return val, nil
	}
	if idx == nil || sem == nil {
		return runtime.Value{}, fmt.Errorf("%w: %s", ErrQuantityNeedsIndex, pq.GetValueType())
	}
	matches := idx.LookupReported(pq.GetValueType())
	if len(matches) != 1 {
		return runtime.Value{}, fmt.Errorf("%w: %s", runtime.ErrNotAQuantityValueType, pq.GetValueType())
	}
	return runtime.QuantityHeldAs(sem, val, matches[0])
}

// ProtoToMeasurementRef rebuilds a bare reference from the wire: by the
// declaration unit_id names, checked against the unit text and reduction sent
// with it, or else by the unit text read exactly as a Quantity's is.
func ProtoToMeasurementRef(pm *pb.MeasurementRef, idx *symbols.Index, sem *semantics.Model) (runtime.Value, error) {
	if pm.GetUnit() == "" && pm.GetUnitTerm() == nil && pm.GetUnitId() == "" {
		return runtime.Value{}, ErrMeasurementRefEmpty
	}
	if (idx == nil || sem == nil) && (len(pm.GetUnitTerm().GetFactors()) > 0 || pm.GetUnitId() != "") {
		return runtime.Value{}, fmt.Errorf("%w: %s", ErrMeasurementRefNeedsIndex, pm.GetUnit())
	}
	if pm.GetUnitTerm() == nil {
		return runtime.Value{}, fmt.Errorf("%w: %s", ErrUnitNotReduced, cmp.Or(pm.GetUnit(), pm.GetUnitId()))
	}
	term, err := protoToUnitTerm(pm.GetUnitTerm(), idx, sem)
	if err != nil {
		return runtime.Value{}, err
	}
	if pm.GetUnitId() != "" {
		return declaredMeasurementRef(pm.GetUnitId(), pm.GetUnit(), term, idx, sem)
	}
	product, term, err := unitProductOfText(pm.GetUnit(), term, idx, sem)
	if err != nil {
		return runtime.Value{}, err
	}
	text := pm.GetUnit()
	if text == "" && !product.IsEmpty() {
		text = product.String()
	}
	return runtime.NewMeasurementRefValue(runtime.Unit{Text: text, Product: product, Term: term}), nil
}

// declaredMeasurementRef is the reference to the unit declaration id names, refused
// unless it is a measurement unit reducing to term that text, if any, spells.
func declaredMeasurementRef(id, text string, term semantics.UnitTerm, idx *symbols.Index, sem *semantics.Model) (runtime.Value, error) {
	matches := identity.ReportedElements(idx, id)
	if len(matches) != 1 {
		return runtime.Value{}, fmt.Errorf("%w: %s", ErrUnknownMeasurementUnit, id)
	}
	unit, ok := sem.MeasurementUnitOf(matches[0])
	if !ok {
		return runtime.Value{}, fmt.Errorf("%w: %s", ErrNotAMeasurementUnit, id)
	}
	declared, err := sem.UnitTermOf(unit)
	if err != nil {
		return runtime.Value{}, fmt.Errorf("%w: %s: %w", ErrUnitNotReduced, id, err)
	}
	if !reducesTo(declared, term) {
		return runtime.Value{}, fmt.Errorf("%w: %s reduces to %s, unit_term is %s", ErrUnitTextMismatch, id, declared, term)
	}
	if text != "" && !textSpellsUnit(text, unit, idx, sem) {
		return runtime.Value{}, fmt.Errorf("%w: %s is not %s", ErrUnitIDMismatch, text, id)
	}
	return runtime.DeclaredMeasurementRef(sem, unit, text, declared), nil
}

// textSpellsUnit reports whether unit text is one name for the declaration unit:
// its symbol or name (`km`, `kilometre`), or a qualified name resolving to it.
func textSpellsUnit(text string, unit *symbols.Symbol, idx *symbols.Index, sem *semantics.Model) bool {
	p := parser.New(source.New("<unit>", []byte(text)))
	expr := p.ParseExpression()
	if expr == nil || len(p.Diagnostics) > 0 || p.Offset() != len(text) {
		return false
	}
	spellings := []string{source.NameText(unit.Name)}
	if unit.ShortName != "" {
		spellings = append(spellings, source.NameText(unit.ShortName))
	}
	product, err := sem.UnitProductOfExprBy(expr, func(qn *ast.QualifiedName) (*symbols.Symbol, bool) {
		if len(qn.Parts) == 1 {
			return unit, slices.Contains(spellings, source.NameText(qn.Parts[0].Text))
		}
		matches := idx.LookupQualified(qn.Text())
		if len(matches) != 1 {
			return nil, false
		}
		sym, ok := sem.MeasurementUnitOf(matches[0])
		return unit, ok && sym == unit
	})
	if err != nil || len(product.Powers) != 1 {
		return false
	}
	return product.Powers[0].Unit == unit && product.Powers[0].Exponent == 1
}

// unitProductOfText reads unit text as a product of the model's units that reduces
// to term; a short name is the one unit so named that fits. Text that does not read
// so keeps the factors it can name, the rest opaque (see partialUnitProduct); text
// that is no unit expression is one opaque unit. The reduction returned is the
// model's where the text is read in full, else term as sent.
func unitProductOfText(text string, term semantics.UnitTerm, idx *symbols.Index, sem *semantics.Model) (semantics.UnitProduct, semantics.UnitTerm, error) {
	if text == "" {
		return unnamedUnitProduct(term), term, nil
	}
	opaque := semantics.OpaqueUnitProduct(text, term)
	if idx == nil || sem == nil {
		return opaque, term, nil
	}
	p := parser.New(source.New("<unit>", []byte(text)))
	expr := p.ParseExpression()
	if expr == nil || len(p.Diagnostics) > 0 || p.Offset() != len(text) {
		return opaque, term, nil
	}
	unitAt := func(fqn string) (*symbols.Symbol, bool) {
		matches := idx.LookupQualified(fqn)
		if len(matches) != 1 {
			return nil, false
		}
		return measurementRefOf(matches[0], sem)
	}
	var short []*ast.QualifiedName
	product, err := sem.UnitProductOfExprBy(expr, func(qn *ast.QualifiedName) (*symbols.Symbol, bool) {
		if sym, ok := unitAt(qn.Text()); ok {
			return sym, true
		}
		if len(qn.Parts) == 1 && !slices.Contains(short, qn) {
			short = append(short, qn)
		}
		return nil, false
	})
	if err != nil {
		return opaque, term, nil
	}
	if len(short) == 0 {
		implied, ok := impliedTerm(product, sem)
		if !ok {
			return partialUnitProduct(expr, opaque, term, unitAt, idx, sem), term, nil
		}
		if !reducesTo(implied, term) {
			return semantics.UnitProduct{}, semantics.UnitTerm{}, fmt.Errorf("%w: %s reduces to %s, unit_term is %s",
				ErrUnitTextMismatch, text, implied, term)
		}
		return product, implied, nil
	}

	readings := shortUnitReadings(short, idx, sem)
	var matches []shortUnitReading
	for _, reading := range readings {
		product, err := sem.UnitProductOfExprBy(expr, func(qn *ast.QualifiedName) (*symbols.Symbol, bool) {
			if sym, ok := unitAt(qn.Text()); ok {
				return sym, true
			}
			sym, ok := reading.units[qn]
			return sym, ok
		})
		if err != nil {
			continue
		}
		implied, ok := impliedTerm(product, sem)
		if !ok || !reducesTo(implied, term) {
			continue
		}
		// Two readings of one product, `m*m` as A::m·B::m and as B::m·A::m, are one reading.
		if slices.ContainsFunc(matches, func(m shortUnitReading) bool { return m.product.Equal(product) }) {
			continue
		}
		reading.product, reading.term = product, implied
		matches = append(matches, reading)
	}
	if len(matches) > 1 {
		matches = slices.DeleteFunc(matches, func(r shortUnitReading) bool {
			return !r.besideBaseUnits(term)
		})
	}
	if len(matches) != 1 {
		return partialUnitProduct(expr, opaque, term, unitAt, idx, sem), term, nil
	}
	return matches[0].product, matches[0].term, nil
}

// partialUnitProduct reads a unit text name by name — a qualified name or a short name
// one unit bears is that unit, any other an opaque factor — so the units read still cancel.
// Text whose every name reads, yet contradicts term, is opaque as a whole.
func partialUnitProduct(
	expr ast.Node,
	opaque semantics.UnitProduct,
	term semantics.UnitTerm,
	unitAt func(string) (*symbols.Symbol, bool),
	idx *symbols.Index,
	sem *semantics.Model,
) semantics.UnitProduct {
	unreadNames := map[string]int{}
	product, err := sem.UnitProductOfExprBy(expr, func(qn *ast.QualifiedName) (*symbols.Symbol, bool) {
		if sym, ok := unitAt(qn.Text()); ok {
			return sym, true
		}
		if len(qn.Parts) == 1 {
			if units := unitsNamed(qn.Text(), idx, sem); len(units) == 1 {
				return units[0], true
			}
		}
		unreadNames[qn.Text()]++
		return nil, false
	})
	if err != nil {
		return opaque
	}
	// One unread name written twice is two units the text cannot tell apart.
	for _, n := range unreadNames {
		if n > 1 {
			return opaque
		}
	}
	known := semantics.UnitTerm{Scale: semantics.UnitScale(1)}
	var unread []int
	for i, f := range product.Powers {
		if f.Unit == nil {
			unread = append(unread, i)
			continue
		}
		// A scale composed with anything is text no reduction is; nothing of it is read.
		if sem.IsMeasurementScale(f.Unit) {
			return opaque
		}
		factor, err := sem.UnitTermOf(f.Unit)
		if err != nil {
			return opaque
		}
		known = known.Times(factor.Pow(f.Exponent))
	}
	if len(unread) == 0 {
		return opaque
	}
	// A lone opaque factor is what term leaves once the units read are taken out.
	if len(unread) == 1 {
		f := &product.Powers[unread[0]]
		reduces := term.DividedBy(known).Pow(1 / f.Exponent)
		f.DimensionOne, f.Reduces = reduces.Dimensionless(), &reduces
	}
	return product
}

// shortUnitReading is one assignment of a unit text's short names, occurrence by
// occurrence, to units: `m*m` may name two units both written m.
type shortUnitReading struct {
	units   map[*ast.QualifiedName]*symbols.Symbol
	product semantics.UnitProduct
	term    semantics.UnitTerm
}

// besideBaseUnits reports whether every unit read is declared beside a base unit of term.
func (r shortUnitReading) besideBaseUnits(term semantics.UnitTerm) bool {
	namespaces := baseUnitNamespaces(term)
	for _, sym := range r.units {
		if !slices.Contains(namespaces, namespaceOf(sym)) {
			return false
		}
	}
	return true
}

// maxShortUnitReadings bounds the readings tried for one unit text.
const maxShortUnitReadings = 1024

// shortUnitReadings enumerates, in a fixed order, every assignment of the short
// name occurrences to units so named; none if a name has no unit or there are too many.
func shortUnitReadings(names []*ast.QualifiedName, idx *symbols.Index, sem *semantics.Model) []shortUnitReading {
	candidates := make([][]*symbols.Symbol, len(names))
	total := 1
	for i, qn := range names {
		candidates[i] = unitsNamed(qn.Text(), idx, sem)
		total *= len(candidates[i])
		if total == 0 || total > maxShortUnitReadings {
			return nil
		}
	}
	readings := make([]shortUnitReading, 0, total)
	for k := range total {
		units := make(map[*ast.QualifiedName]*symbols.Symbol, len(names))
		rem := k
		for i, qn := range names {
			units[qn] = candidates[i][rem%len(candidates[i])]
			rem /= len(candidates[i])
		}
		readings = append(readings, shortUnitReading{units: units})
	}
	return readings
}

// unitsNamed lists, once each in qualified-name order, the units and measurement
// scales under a short name.
func unitsNamed(name string, idx *symbols.Index, sem *semantics.Model) []*symbols.Symbol {
	var units []*symbols.Symbol
	for _, fqn := range idx.FQNsEndingIn(name, math.MaxInt) {
		for _, sym := range idx.LookupReported(fqn) {
			if unit, ok := measurementRefOf(sym, sem); ok && !slices.Contains(units, unit) {
				units = append(units, unit)
			}
		}
	}
	return units
}

// measurementRefOf is the measurement unit or scale sym names; false for anything else.
func measurementRefOf(sym *symbols.Symbol, sem *semantics.Model) (*symbols.Symbol, bool) {
	if unit, ok := sem.MeasurementUnitOf(sym); ok {
		return unit, true
	}
	if sem.IsMeasurementScale(sym) {
		return sym, true
	}
	return nil, false
}

// termOfMeasurementRef reduces a unit to base units, and a measurement scale to
// itself: a point on it is commensurable with nothing but another point on it.
func termOfMeasurementRef(sym *symbols.Symbol, sem *semantics.Model) (semantics.UnitTerm, error) {
	if sem.IsMeasurementScale(sym) {
		return semantics.UnitTerm{Scale: semantics.UnitScale(1), Factors: []semantics.UnitFactor{{Unit: sym, Exponent: 1}}}, nil
	}
	return sem.UnitTermOf(sym)
}

// impliedTerm reduces a product of resolved units; false if one is unresolved or unreducible.
func impliedTerm(product semantics.UnitProduct, sem *semantics.Model) (semantics.UnitTerm, bool) {
	implied := semantics.UnitTerm{Scale: semantics.UnitScale(1)}
	for _, f := range product.Powers {
		if f.Unit == nil {
			return semantics.UnitTerm{}, false
		}
		factor, err := termOfMeasurementRef(f.Unit, sem)
		if err != nil {
			return semantics.UnitTerm{}, false
		}
		implied = implied.Times(factor.Pow(f.Exponent))
	}
	return implied, true
}

// reducesTo reports whether two reductions are one unit: commensurable at one scale.
func reducesTo(implied, term semantics.UnitTerm) bool {
	return implied.Commensurable(term) && sameScale(implied.Scale, term.Scale)
}

// namespaceOf is the qualified name of the namespace declaring sym, or "" for a root.
func namespaceOf(sym *symbols.Symbol) string {
	if sym.OwnerScope == nil || sym.OwnerScope.Owner() == nil {
		return ""
	}
	return symbols.FQNOf(sym.OwnerScope.Owner())
}

// baseUnitNamespaces lists, in factor order and once each, the namespaces
// declaring the base units a reduction is over.
func baseUnitNamespaces(term semantics.UnitTerm) []string {
	var out []string
	for _, f := range term.Factors {
		if f.Unit == nil {
			continue
		}
		if ns := namespaceOf(f.Unit); ns != "" && !slices.Contains(out, ns) {
			out = append(out, ns)
		}
	}
	return out
}

// unnamedUnitProduct is the unit of a quantity sent under no text: its base units
// at scale one, else the reduction as one opaque unit that names no dimension-one unit.
func unnamedUnitProduct(term semantics.UnitTerm) semantics.UnitProduct {
	if !sameScale(term.Scale, semantics.UnitScale(1)) {
		product := semantics.OpaqueUnitProduct(term.String(), term)
		product.Powers[0].DimensionOne = false
		return product
	}
	product := semantics.UnitProduct{}
	for _, f := range term.Factors {
		name := source.QualifiedNameText(symbols.FQNOf(f.Unit))
		product = product.Times(semantics.NamedUnitProduct(f.Unit, name, false).Pow(f.Exponent))
	}
	return product
}

// scaleTolerance is the relative difference two orders of composing one scale's
// factors can round to: a fraction of an ulp per multiplication, over at most dozens.
const scaleTolerance = 64 * 0x1p-52

// sameScale reports whether two scale ratios agree to within the rounding of
// composing them; a ratio further off is another scale, not noise.
func sameScale(a, b semantics.Scale) bool {
	return math.Abs(semantics.ConvertMagnitude(1, a, b)-1) <= scaleTolerance
}

// protoToUnitTerm rebuilds a unit's reduction, normalized so a term sent in any
// factor order is commensurable with the same unit derived in the model. A name
// the model does not declare uniquely as a measurement unit is an error, not a
// factor over whatever symbol it happened to resolve to.
func protoToUnitTerm(pt *pb.UnitTerm, idx *symbols.Index, sem *semantics.Model) (semantics.UnitTerm, error) {
	if pt == nil {
		// A magnitude sent under no unit at all: dimension one.
		return semantics.UnitTerm{Scale: semantics.UnitScale(1)}, nil
	}
	scale := semantics.Scale{Num: pt.GetScaleNum(), Den: pt.GetScaleDen()}
	if scale.IsZero() || !finite(scale.Num) || !finite(scale.Den) {
		return semantics.UnitTerm{}, fmt.Errorf("%w: %g/%g", ErrUnitScaleUnusable, scale.Num, scale.Den)
	}
	term := semantics.UnitTerm{Scale: scale}
	var pointOn *symbols.Symbol
	for _, f := range pt.GetFactors() {
		// An empty name is a lookup of the document root, so it is rejected here
		// rather than resolved to a symbol that measures nothing.
		if f.GetUnitId() == "" {
			return semantics.UnitTerm{}, fmt.Errorf("%w: unit factor names no unit", ErrUnknownBaseUnit)
		}
		matches := identity.ReportedElements(idx, f.GetUnitId())
		if len(matches) != 1 {
			return semantics.UnitTerm{}, fmt.Errorf("%w: %s", ErrUnknownBaseUnit, f.GetUnitId())
		}
		unit, ok := sem.MeasurementUnitOf(matches[0])
		if !ok {
			// A point on a measurement scale reduces to the scale alone.
			if !sem.IsMeasurementScale(matches[0]) {
				return semantics.UnitTerm{}, fmt.Errorf("%w: %s", ErrNotAMeasurementUnit, f.GetUnitId())
			}
			unit, pointOn = matches[0], matches[0]
		}
		term.Factors = append(term.Factors, semantics.UnitFactor{
			Unit:     unit,
			Exponent: f.GetExponent(),
		})
	}
	// Checked after normalization: repeated factors sum their exponents, and
	// finite powers can overflow in that sum.
	term = term.Normalized()
	for _, f := range term.Factors {
		if !finite(f.Exponent) {
			return semantics.UnitTerm{}, fmt.Errorf("%w: %s**%g", ErrUnitExponentUnusable, identity.ReportedID(idx, f.Unit), f.Exponent)
		}
	}
	if pointOn != nil {
		if _, ok := sem.MeasurementScaleOf(term); !ok {
			return semantics.UnitTerm{}, fmt.Errorf("%w: %s in %s", ErrScaleNotAFactor, symbols.FQNOf(pointOn), term)
		}
	}
	return term, nil
}

// finite reports whether a wire double is a number a unit term can carry.
func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

// enumLiteralFromProto resolves a literal against the model, since a literal is
// the declaration it names: one the model does not declare has no identity here.
// The model says what a valued literal equals; the wire's value is consulted
// only when no runtime is at hand to evaluate the declaration.
func enumLiteralFromProto(rt *runtime.Context, lit *pb.EnumLiteral, idx *symbols.Index, sem *semantics.Model) (runtime.Value, error) {
	if lit == nil || lit.GetLiteralId() == "" {
		return runtime.Value{}, fmt.Errorf("enumeration literal: literal_id names no declaration")
	}
	if idx == nil {
		return runtime.Value{}, fmt.Errorf("enumeration literal %s: no model to resolve it against", lit.GetLiteralId())
	}
	for _, sym := range idx.LookupReported(lit.GetLiteralId()) {
		if semantics.EnumerationOwning(sym) == nil {
			continue
		}
		if rt != nil {
			val, _, err := rt.EnumerationLiteralValue(sym)
			return val, err
		}
		if lit.GetValue() == nil {
			return runtime.NewEnumLiteral(sym), nil
		}
		scalar, err := ProtoToValueIn(lit.GetValue(), idx, sem)
		if err != nil {
			return runtime.Value{}, fmt.Errorf("enumeration literal %s: %w", lit.GetLiteralId(), err)
		}
		return runtime.EnumeratedValue(sym, scalar), nil
	}
	return runtime.Value{}, fmt.Errorf("%s is not an enumeration literal of this model", lit.GetLiteralId())
}

// ProtoToBigInteger reads the canonical decimal a big_int_value or big_int_magnitude
// carries; one within int64 reads as the int64 Integer it equals.
func ProtoToBigInteger(text string) (semantics.Value, error) {
	num, ok := semantics.ParseCanonicalInteger(text)
	if !ok {
		return semantics.Value{}, fmt.Errorf("%w: %q", ErrBigIntegerNotDecimal, text)
	}
	return num, nil
}

// ProtoToScalar converts the arms of Value that name no symbol and hold no
// nested value.
func ProtoToScalar(pv *pb.Value) runtime.Value {
	switch k := pv.GetKind().(type) {
	case *pb.Value_IntValue:
		return runtime.Value{Kind: runtime.ValConst, Const: semantics.IntValue(k.IntValue)}
	case *pb.Value_BigIntValue:
		num, err := ProtoToBigInteger(k.BigIntValue)
		if err != nil {
			return runtime.Value{Kind: runtime.ValNull}
		}
		return runtime.Value{Kind: runtime.ValConst, Const: num}
	case *pb.Value_RationalValue:
		num, err := ProtoToRational(k.RationalValue)
		if err != nil {
			return runtime.Value{Kind: runtime.ValNull}
		}
		return runtime.Value{Kind: runtime.ValConst, Const: num}
	case *pb.Value_RealValue:
		return runtime.Value{Kind: runtime.ValConst, Const: semantics.ExtendedReal(k.RealValue)}
	case *pb.Value_BoolValue:
		return runtime.Value{Kind: runtime.ValConst, Const: semantics.Value{Kind: semantics.ValBool, Bool: k.BoolValue}}
	case *pb.Value_StringValue:
		return runtime.NewStringValue(k.StringValue)
	case *pb.Value_InstanceId:
		return runtime.Value{Kind: runtime.ValInstance, Instance: k.InstanceId}
	case *pb.Value_Null:
		return runtime.Value{Kind: runtime.ValNull}
	case *pb.Value_Complex:
		return runtime.NewComplex(ProtoToComplex(k.Complex))
	case *pb.Value_Infinity:
		if !k.Infinity {
			return runtime.Value{Kind: runtime.ValNull}
		}
		return runtime.Value{Kind: runtime.ValConst, Const: semantics.Value{Kind: semantics.ValInfinity}}
	default:
		return runtime.Value{Kind: runtime.ValNull}
	}
}

const (
	// maxGraphDepth bounds how deep Instantiate expands nested objects.
	maxGraphDepth = 8
	// maxGraphInstances caps how many instances one response serializes.
	maxGraphInstances = 1000
)

// GraphBounds is how far InstanceGraphToProtoWithin expands an object graph:
// nested objects to Depth, and Instances objects in all.
type GraphBounds struct {
	Depth     int
	Instances int
}

// DefaultGraphBounds are the bounds the service serializes an instance graph under.
func DefaultGraphBounds() GraphBounds {
	return GraphBounds{Depth: maxGraphDepth, Instances: maxGraphInstances}
}

// InstanceGraph is an object graph serialized by InstanceGraphToProtoWithin.
type InstanceGraph struct {
	Root *pb.Instance
	All  []*pb.Instance // the root first
	// Truncated reports that the instance bound cut the graph short.
	Truncated bool
	// Reached is the traversal All was serialized from; its Cutoffs are the
	// objects a feature value in All names by id that All does not hold.
	Reached runtime.Reached
	bounds  GraphBounds
	// Errors are the typed failures behind every FeatureValue.Error in All.
	Errors []error
}

// InstanceGraphToProtoWithin converts inst and every instance reachable from it, root first,
// in the order the runtime's traversal reaches them (see runtime.Context.Traverse):
// depth-first, features in name order, each object once, stopping at bounds and at a
// type already on the path; an unexpanded child stays a bare id. Each instance says how
// the traversal reached it.
func InstanceGraphToProtoWithin(rt *runtime.Context, inst *runtime.Instance, idx *symbols.Index, bounds GraphBounds, ids ElementIdentities) InstanceGraph {
	defer rt.PreserveRun()()
	var g InstanceGraph
	// Traverse reads every feature value through GetFeatureValue, which is what
	// lazily materializes the children it descends into, in traversal order.
	reached := rt.Traverse(inst, runtime.TraversalBounds{Depth: bounds.Depth, Objects: bounds.Instances})
	g.Truncated, g.Reached, g.bounds = reached.Truncated, reached, bounds
	for _, reach := range reached.Reaches {
		pbInst := instanceToProto(rt, reach.Object, idx, ids, func(err error) { g.Errors = append(g.Errors, err) })
		pbInst.ReachedBy = ReachToProto(reach, idx)
		g.All = append(g.All, pbInst)
	}
	g.Root = g.All[0]
	return g
}

// CutoffDiagnostics are the warnings of a graph cut short, one per reason
// (runtime.Reached.CutoffNotes), each ending with hint's text.
func (g InstanceGraph) CutoffDiagnostics(hint func(runtime.CutoffReason) string) []*pb.Diagnostic {
	var out []*pb.Diagnostic
	notes := g.Reached.CutoffNotes(runtime.TraversalBounds{Depth: g.bounds.Depth, Objects: g.bounds.Instances}, hint)
	for _, note := range notes {
		out = append(out, &pb.Diagnostic{Severity: "warning", Code: note.Code, Message: note.Message})
	}
	return out
}

// ReachToProto converts how a traversal reached an object; nil for the root,
// which nothing holds.
func ReachToProto(reach runtime.Reach, idx *symbols.Index) *pb.InstanceReach {
	if reach.Holder == nil {
		return nil
	}
	return &pb.InstanceReach{
		InstanceId:      reach.Holder.ID,
		FeatureName:     reach.Feature.Name,
		FeatureSymbolId: idx.GetFQN(reach.Feature.Symbol),
		Index:           indexToProto(reach.Index),
		Path:            reach.Path(),
	}
}

// indexToProto saturates a position within a feature at the int32 bound rather
// than wrapping.
func indexToProto(index int) int32 {
	if index > math.MaxInt32 {
		return math.MaxInt32
	}
	if index < 0 {
		return 0
	}
	return int32(index)
}

// PathStepsToProto converts the steps of a root-relative object path.
func PathStepsToProto(steps []runtime.PathStep, idx *symbols.Index) []*pb.InstancePathStep {
	out := make([]*pb.InstancePathStep, 0, len(steps))
	for _, step := range steps {
		out = append(out, &pb.InstancePathStep{
			FeatureName:     step.Feature.Name,
			FeatureSymbolId: idx.GetFQN(step.Feature.Symbol),
			Index:           indexToProto(step.Index),
			InstanceId:      step.Object.ID,
		})
	}
	return out
}

// instanceToProto converts runtime.Instance to protobuf Instance, reading features in name
// order through GetFeatureValue and handing each unreadable value's typed error to failed.
func instanceToProto(rt *runtime.Context, inst *runtime.Instance, idx *symbols.Index, ids ElementIdentities, failed func(error)) *pb.Instance {
	pbValues := make(map[string]*pb.FeatureValue)

	for _, name := range slices.Sorted(maps.Keys(inst.FeatureValues)) {
		fv, err := inst.GetFeatureValue(rt, name)
		if err != nil {
			failed(err)
			pbValues[name] = &pb.FeatureValue{
				FeatureName: name,
				Error:       err.Error(),
			}
			continue
		}

		pbValue := &pb.FeatureValue{
			FeatureName:    name,
			Materialized:   fv.Materialized,
			OrderDependent: int32(rt.OrderDependentFeature(inst, fv)), // #nosec G115 -- choice points per run are bounded by the depth budget
		}

		// Check multiplicity to determine single- vs multi-valued
		if fv.Feature.Scalar() {
			// Single-valued. An unmaterialized one holds no value; marshalling it
			// anyway would report the empty value as an unsupported null. A
			// materialized one holding nothing is unset, as every surface reads it.
			switch {
			case !fv.Materialized:
			case fv.Value.Kind == runtime.ValInvalid:
				pbValue.Value = &pb.Value{Kind: &pb.Value_Unset{Unset: true}}
			default:
				pbValue.Value = ValueToProtoWith(rt, fv.Value, idx, ids)
			}
		} else {
			elements, err := objref.CollectionElements(rt, fv.Values)
			if err != nil {
				failed(err)
				pbValue.Error = err.Error()
			}
			for _, elem := range elements {
				pbValue.Values = append(pbValue.Values, ValueToProtoWith(rt, elem, idx, ids))
			}
		}

		pbValues[name] = pbValue
	}

	return &pb.Instance{
		Id:            inst.ID,
		TypeSymbolId:  idx.GetFQN(inst.Type),
		FeatureValues: pbValues,
	}
}
