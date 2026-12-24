package grpc

import (
	"fmt"
	"strings"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/protoconv"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/symbolfacts"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

func (s *Service) symbolToProtoWith(sym *symbols.Symbol, sc *symbolfacts.Context, opts symbolfacts.Options) *pb.SymbolInfo {
	return s.filterSymbolInfo(SymbolToProtoWith(sym, sc, opts))
}

func (s *Service) symbolInfoToProto(info *symbolfacts.Info, idx *symbols.Index) *pb.SymbolInfo {
	return s.filterSymbolInfo(infoToProto(info, idx))
}

func (s *Service) filterSymbolInfo(info *pb.SymbolInfo) *pb.SymbolInfo {
	if !s.capabilities.has(CapabilityTypeFacts) {
		info.TypeInfo = nil
		info.Multiplicity = nil
		info.Specializations = nil
	}
	if !s.capabilities.has(CapabilitySymbolMembers) {
		info.Members = nil
		info.WithheldLibraryMembers = 0
	}
	if !s.capabilities.has(CapabilitySymbolAnnotatingMetadata) {
		info.AnnotatingMetadataIds = nil
	}
	if !s.capabilities.has(CapabilitySymbolWrittenFacts) {
		info.ShortName, info.OwnerId, info.Metaclass = "", "", ""
		info.IsIndividual, info.IsComposite, info.IsReference, info.IsEnd = nil, nil, nil, nil
		info.Value, info.Documentation, info.Comments, info.TextualRepresentations = nil, nil, nil, nil
		info.AnnotatedElementIds, info.Annotating = nil, false
	}
	if !s.capabilities.has(CapabilitySymbolAttributes) {
		info.Attributes = nil
		info.WithheldLibraryAttributes = 0
		return info
	}
	for _, attribute := range info.Attributes {
		s.filterValueCapabilities(attribute.Value)
	}
	return info
}

// valueToProto converts a value of cached's model, naming a metaobject's
// element by the id the model's symbol context gives it.
func (s *Service) valueToProto(rt *runtime.Context, value runtime.Value, cached *CachedModel) *pb.Value {
	out := cached.valueToProto(rt, value)
	s.filterValueCapabilities(out)
	return out
}

func (s *Service) valuesToProto(rt *runtime.Context, values map[string]runtime.Value, cached *CachedModel) map[string]*pb.Value {
	out := make(map[string]*pb.Value, len(values))
	for name, value := range values {
		out[name] = s.valueToProto(rt, value, cached)
	}
	return out
}

func (s *Service) instanceGraphToProto(rt *runtime.Context, inst *runtime.Instance, cached *CachedModel) protoconv.InstanceGraph {
	graph := cached.instanceGraphToProto(rt, inst)
	// Objects of the held population answer its generation; a request's own answer none.
	if held, ok := s.heldObjects(cached); ok && held.rt == rt {
		for _, instance := range graph.All {
			instance.Generation = held.generation
		}
	}
	for _, instance := range graph.All {
		s.filterInstanceCapabilities(instance)
	}
	return graph
}

func (s *Service) filterInstanceCapabilities(instance *pb.Instance) {
	if instance == nil {
		return
	}
	if !s.capabilities.has(CapabilityInstancePaths) {
		instance.ReachedBy = nil
	}
	if !s.capabilities.has(CapabilityFeatureValues) {
		instance.FeatureValues = nil
		return
	}
	for _, feature := range instance.FeatureValues {
		if !s.capabilities.has(CapabilityOrderDependence) {
			feature.OrderDependent = 0
		}
		s.filterValueCapabilities(feature.Value)
		for _, value := range feature.Values {
			s.filterValueCapabilities(value)
		}
	}
}

func (s *Service) filterDiagnosticCapabilities(diags []*pb.Diagnostic) []*pb.Diagnostic {
	if !s.capabilities.has(CapabilityDiagnosticCodes) {
		for _, diag := range diags {
			diag.Code = ""
		}
	}
	if !s.capabilities.has(CapabilityOrderDependence) {
		for _, diag := range diags {
			diag.OrderDependent, diag.Independent = nil, false
		}
	}
	return diags
}

func (s *Service) filterValueCapabilities(value *pb.Value) {
	if value == nil {
		return
	}
	if !s.capabilities.has(CapabilityBigIntValues) && protoconv.ValueHoldsBigInt(value) ||
		!s.capabilities.has(CapabilityRationalValues) && protoconv.ValueHoldsRational(value) {
		value.Kind = protoconv.UnsupportedShown(displayValue(value))
		return
	}
	switch kind := value.GetKind().(type) {
	case *pb.Value_Sequence:
		for _, element := range kind.Sequence.GetElements() {
			s.filterValueCapabilities(element)
		}
	case *pb.Value_Array, *pb.Value_Vector, *pb.Value_VectorQuantity:
		if !s.capabilities.has(CapabilityStructuredValues) {
			value.Kind = protoconv.UnsupportedShown(displayValue(value))
			return
		}
		for _, nested := range protoconv.NestedValues(value) {
			s.filterValueCapabilities(nested)
		}
	case *pb.Value_Set:
		s.filterSetCapabilities(value)
	case *pb.Value_CoordinateFrame, *pb.Value_CoordinateTransformation:
		s.filterCoordinateCapabilities(value)
	default:
		s.filterLeafCapabilities(value)
	}
}

// filterSetCapabilities replaces a set the client cannot take, or one holding an
// element it cannot, with the rendering it can.
func (s *Service) filterSetCapabilities(value *pb.Value) {
	shown := displayValue(value)
	if !s.capabilities.has(CapabilitySetValues) {
		value.Kind = protoconv.UnsupportedShown(shown)
		return
	}
	for _, nested := range protoconv.NestedValues(value) {
		s.filterValueCapabilities(nested)
		if reason, ok := protoconv.UnsupportedReason(nested); ok {
			value.Kind = protoconv.UnsupportedSet(shown, reason).Kind
			return
		}
	}
}

// filterCoordinateCapabilities replaces a frame or transformation the client
// cannot take, or one holding a vector it cannot, with the rendering it can.
func (s *Service) filterCoordinateCapabilities(value *pb.Value) {
	shown := protoconv.UnsupportedShown(displayValue(value))
	if !s.capabilities.has(CapabilityCoordinateFrameValues) {
		value.Kind = shown
		return
	}
	for _, nested := range protoconv.NestedValues(value) {
		s.filterValueCapabilities(nested)
		if reason, ok := protoconv.UnsupportedReason(nested); ok {
			value.Kind = &pb.Value_Null{Null: shown.Null + " holding " + reason}
			return
		}
	}
}

// filterLeafCapabilities replaces a value with nothing nested in it that the
// client's capabilities leave out.
func (s *Service) filterLeafCapabilities(value *pb.Value) {
	switch kind := value.GetKind().(type) {
	case *pb.Value_EnumLiteral:
		if !s.capabilities.has(CapabilityEnumValues) {
			value.Kind = &pb.Value_Null{Null: "unsupported: enumeration literal"}
		}
	case *pb.Value_Unset:
		if !s.capabilities.has(CapabilityUnsetValue) {
			value.Kind = &pb.Value_Null{Null: "unsupported: unset value"}
		}
	case *pb.Value_Complex:
		if !s.capabilities.has(CapabilityComplexValues) {
			value.Kind = &pb.Value_Null{Null: "unsupported: complex number " + runtime.FormatComplex(protoconv.ProtoToComplex(kind.Complex))}
		}
	case *pb.Value_MeasurementRef:
		if !s.capabilities.has(CapabilityMeasurementRefs) {
			value.Kind = protoconv.UnsupportedShown(displayValue(value))
		}
	case *pb.Value_Function:
		if !s.capabilities.has(CapabilityFunctionValues) {
			value.Kind = &pb.Value_Null{Null: protoconv.UnsupportedNullPrefix + runtime.ValFunction.String() + " " + kind.Function.GetCalcId()}
		}
	case *pb.Value_Infinity:
		if !s.capabilities.has(CapabilityInfinityValue) {
			value.Kind = &pb.Value_Null{Null: "unsupported: unbounded value *"}
		}
	case *pb.Value_TensorQuantity:
		if !s.capabilities.has(CapabilityTensorValues) {
			value.Kind = protoconv.UnsupportedShown(displayValue(value))
		}
	case *pb.Value_Metaobject:
		if !s.capabilities.has(CapabilityMetaobjectValues) {
			value.Kind = &pb.Value_Null{Null: protoconv.UnsupportedNullPrefix + runtime.ValMetaobject.String() + " " +
				kind.Metaobject.GetElementId() + " : " + kind.Metaobject.GetMetaclassId()}
		}
	case *pb.Value_Undetermined:
		if !s.capabilities.has(CapabilityUndeterminedValue) {
			value.Kind = &pb.Value_Null{Null: protoconv.UnsupportedNullPrefix + runtime.UndeterminedText + ": " + kind.Undetermined.GetReason()}
		}
	}
}

// displayValue reads a wire value back for rendering only, needing no model:
// a quantity keeps the unit text it was sent under, a literal its name.
func displayValue(pv *pb.Value) runtime.Value {
	switch k := pv.GetKind().(type) {
	case *pb.Value_Sequence:
		seq := runtime.NewSequence()
		for _, elem := range k.Sequence.GetElements() {
			seq.Append(displayValue(elem))
		}
		return runtime.NewSequenceValue(seq)
	case *pb.Value_Quantity:
		return displayQuantity(k.Quantity)
	case *pb.Value_EnumLiteral:
		return runtime.NewStringValue(k.EnumLiteral.GetName())
	case *pb.Value_Array:
		elements := make([]runtime.Value, 0, len(k.Array.GetElements()))
		for _, elem := range k.Array.GetElements() {
			elements = append(elements, displayValue(elem))
		}
		return runtime.NewArrayValue(k.Array.GetDimensions(), elements)
	case *pb.Value_Vector:
		components := make([]semantics.Value, 0, len(k.Vector.GetComponents()))
		for _, comp := range k.Vector.GetComponents() {
			components = append(components, displayValue(comp).Const)
		}
		return runtime.NewVectorValue(components)
	case *pb.Value_VectorQuantity:
		num := make([]semantics.Value, 0, len(k.VectorQuantity.GetComponents()))
		units := make([]runtime.Unit, 0, len(k.VectorQuantity.GetComponents()))
		for _, comp := range k.VectorQuantity.GetComponents() {
			q := displayQuantity(comp).Quantity()
			num = append(num, q.Num)
			units = append(units, q.Unit)
		}
		return runtime.NewVectorQuantityValue(num, units)
	case *pb.Value_MeasurementRef:
		return runtime.NewMeasurementRefValue(displayUnit(k.MeasurementRef))
	case *pb.Value_Set:
		set := runtime.NewSet()
		for _, elem := range k.Set.GetElements() {
			set.Add(displayValue(elem))
		}
		return runtime.NewSetValue(set)
	case *pb.Value_TensorQuantity:
		num := make([]semantics.Value, 0, len(k.TensorQuantity.GetComponents()))
		units := make([]runtime.Unit, 0, len(k.TensorQuantity.GetComponents()))
		for _, comp := range k.TensorQuantity.GetComponents() {
			q := displayQuantity(comp).Quantity()
			num = append(num, q.Num)
			units = append(units, q.Unit)
		}
		return runtime.NewTensorQuantityValue(k.TensorQuantity.GetDimensions(), num, units)
	case *pb.Value_Metaobject:
		return runtime.NewMetaobject(&symbols.Symbol{Name: k.Metaobject.GetElementId()}, &symbols.Symbol{Name: k.Metaobject.GetMetaclassId()})
	case *pb.Value_CoordinateFrame:
		return runtime.NewCoordinateFrameValue(displayFrame(k.CoordinateFrame))
	case *pb.Value_CoordinateTransformation:
		t := k.CoordinateTransformation
		return runtime.NewCoordinateTransformationValue(&runtime.CoordinateTransformation{
			Decl:   &symbols.Symbol{Name: t.GetName()},
			Source: displayFrame(t.GetSource()),
			Target: displayFrame(t.GetTarget()),
		})
	default:
		return protoconv.ProtoToScalar(pv)
	}
}

// displayFrame is a frame for rendering only: its name over the units sent.
func displayFrame(pf *pb.CoordinateFrame) *runtime.CoordinateFrame {
	if pf == nil {
		return nil
	}
	frame := &runtime.CoordinateFrame{Text: pf.GetName(), Dimensions: pf.GetDimensions()}
	for _, axis := range pf.GetAxes() {
		frame.Axes = append(frame.Axes, displayUnit(axis))
	}
	if scale := pf.GetScale(); scale != nil {
		frame.Scale = &runtime.MeasurementScale{Unit: displayUnit(scale.GetUnit())}
	}
	return frame
}

// displayUnit is a unit for rendering only, under the text it was sent with.
func displayUnit(ref *pb.MeasurementRef) runtime.Unit {
	text := ref.GetUnit()
	if text == "" {
		text = describeUnitTerm(ref.GetUnitTerm())
	}
	return runtime.Unit{Text: text, Product: semantics.NamedUnitProduct(nil, text, false)}
}

// displayQuantity is a quantity for rendering only, its unit the text sent or,
// under no text, its reduction spelled from the wire.
func displayQuantity(pq *pb.Quantity) runtime.Value {
	var num semantics.Value
	switch m := pq.GetMagnitude().(type) {
	case *pb.Quantity_IntMagnitude:
		num = semantics.IntValue(m.IntMagnitude)
	case *pb.Quantity_BigIntMagnitude:
		if big, err := protoconv.ProtoToBigInteger(m.BigIntMagnitude); err == nil {
			num = big
		}
	case *pb.Quantity_RationalMagnitude:
		if rational, err := protoconv.ProtoToRational(m.RationalMagnitude); err == nil {
			num = rational
		}
	case *pb.Quantity_RealMagnitude:
		num = semantics.Value{Kind: semantics.ValReal, Real: m.RealMagnitude}
	}
	text := pq.GetUnit()
	if text == "" {
		text = describeUnitTerm(pq.GetUnitTerm())
	}
	return runtime.NewQuantityValue(&runtime.Quantity{Num: num, Unit: runtime.Unit{Text: text}})
}

// describeUnitTerm renders a unit's reduction as "1000/3600·SI::m·SI::s^-1",
// leaving a scale of one and an exponent of one implicit.
func describeUnitTerm(term *pb.UnitTerm) string {
	if term == nil {
		return "absent"
	}
	var parts []string
	if term.GetScaleNum() != term.GetScaleDen() {
		parts = append(parts, semantics.FormatScaleTerm(term.GetScaleNum())+"/"+semantics.FormatScaleTerm(term.GetScaleDen()))
	}
	for _, factor := range term.GetFactors() {
		if factor.GetExponent() == 1 {
			parts = append(parts, factor.GetUnitId())
			continue
		}
		parts = append(parts, fmt.Sprintf("%s^%g", factor.GetUnitId(), factor.GetExponent()))
	}
	if len(parts) == 0 {
		return "1"
	}
	return strings.Join(parts, "·")
}
