package opensysml

import (
	"fmt"
	"math/big"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/protoconv"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// The conversions from the wire types to the public ones. Every conversion
// copies: nothing a Client returns aliases engine state or a protobuf message,
// so the caller owns what it gets, in process or not.

func symbolFromProto(sym *pb.SymbolInfo) *Symbol {
	if sym == nil {
		return nil
	}
	out := &Symbol{
		ID:                        sym.Id,
		Name:                      sym.Name,
		Kind:                      sym.Kind,
		WithheldLibraryAttributes: int(sym.WithheldLibraryAttributes),
		WithheldLibraryMembers:    int(sym.WithheldLibraryMembers),
	}
	for _, member := range sym.Members {
		out.Members = append(out.Members, SymbolMember{
			ID:            member.Id,
			Name:          member.Name,
			Kind:          member.Kind,
			Inherited:     member.Inherited,
			InheritedFrom: member.InheritedFrom,
			Library:       member.Library,
		})
	}
	if len(sym.Metadata) > 0 {
		out.Metadata = make(map[string]string, len(sym.Metadata))
		for key, value := range sym.Metadata {
			out.Metadata[key] = value
		}
	}
	if len(sym.ChildIds) > 0 {
		out.ChildIDs = append([]string(nil), sym.ChildIds...)
	}
	if len(sym.AnnotatingMetadataIds) > 0 {
		out.AnnotatingMetadataIDs = append([]string(nil), sym.AnnotatingMetadataIds...)
	}
	writtenFactsFromProto(sym, out)
	out.Properties = elementPropertiesFromProto(sym.Properties)
	for _, super := range sym.AllSupertypes {
		out.AllSupertypes = append(out.AllSupertypes, TypeRef{ID: super.Id, Kind: super.Kind})
	}
	for _, attr := range sym.Attributes {
		out.Attributes = append(out.Attributes, Attribute{
			Name:  attr.Name,
			Type:  attr.Type,
			Value: valueFromProto(attr.Value),
			Unit:  attr.Unit,
		})
	}
	if sym.TypeInfo != nil {
		out.Type = &TypeInfo{
			Declared:              sym.TypeInfo.Declared,
			ResolvedID:            sym.TypeInfo.ResolvedId,
			ResolvedQualifiedName: sym.TypeInfo.ResolvedQualifiedName,
			ResolvedKind:          sym.TypeInfo.ResolvedKind,
			Primitive:             sym.TypeInfo.Primitive,
			PrimitiveSource:       sym.TypeInfo.PrimitiveSource,
			Quantity:              sym.TypeInfo.Quantity,
			Unit:                  sym.TypeInfo.Unit,
		}
		for _, ref := range sym.TypeInfo.Types {
			out.Type.Types = append(out.Type.Types, TypeRef{ID: ref.Id, Kind: ref.Kind})
		}
	}
	if sym.Multiplicity != nil {
		out.Multiplicity = &Multiplicity{Lower: sym.Multiplicity.Lower, Upper: sym.Multiplicity.Upper}
	}
	for _, spec := range sym.Specializations {
		out.Specializations = append(out.Specializations, Specialization{
			Kind:                spec.Kind,
			Declared:            spec.Declared,
			TargetID:            spec.TargetId,
			TargetQualifiedName: spec.TargetQualifiedName,
			TargetKind:          spec.TargetKind,
		})
	}
	return out
}

func diagnosticsFromProto(diags []*pb.Diagnostic) []Diagnostic {
	if len(diags) == 0 {
		return nil
	}
	out := make([]Diagnostic, 0, len(diags))
	for _, diag := range diags {
		converted := Diagnostic{
			Severity: diag.Severity, Message: diag.Message, Code: diag.Code, Span: diagnosticSpanFromProto(diag.Span),
		}
		if len(diag.Fixes) != 0 {
			fixes := make([]DiagnosticFix, 0, len(diag.Fixes))
			for _, fix := range diag.Fixes {
				item := DiagnosticFix{Title: fix.GetTitle(), Preferred: fix.GetPreferred()}
				for _, edit := range fix.GetEdits() {
					item.Edits = append(item.Edits, DiagnosticEdit{Span: diagnosticSpanFromProto(edit.GetSpan()), NewText: edit.GetNewText()})
				}
				fixes = append(fixes, item)
			}
			converted.fixes = &fixes
		}
		out = append(out, converted)
	}
	return out
}

func diagnosticSpanFromProto(span *pb.Span) *Span {
	if span == nil {
		return nil
	}
	return &Span{
		File:      span.File,
		StartLine: int(span.StartLine),
		StartCol:  int(span.StartCol),
		EndLine:   int(span.EndLine),
		EndCol:    int(span.EndCol),
	}
}

func valueFromProto(value *pb.Value) Value {
	if value == nil {
		return nil
	}
	switch kind := value.Kind.(type) {
	case *pb.Value_IntValue:
		return Int(kind.IntValue)
	case *pb.Value_BigIntValue:
		n, ok := new(big.Int).SetString(kind.BigIntValue, 10)
		if !ok {
			return Null("unsupported: a big integer that is not decimal")
		}
		return NewInteger(n)
	case *pb.Value_RationalValue:
		rational, ok := rationalFromProto(kind.RationalValue)
		if !ok {
			return Null("unsupported: a rational that is not in lowest terms")
		}
		return rational
	case *pb.Value_RealValue:
		return Real(kind.RealValue)
	case *pb.Value_Complex:
		return Complex(protoconv.ProtoToComplex(kind.Complex))
	case *pb.Value_BoolValue:
		return Bool(kind.BoolValue)
	case *pb.Value_StringValue:
		return String(kind.StringValue)
	case *pb.Value_InstanceId:
		return InstanceID(kind.InstanceId)
	case *pb.Value_Sequence:
		elements := make(Sequence, 0, len(kind.Sequence.GetElements()))
		for _, element := range kind.Sequence.GetElements() {
			elements = append(elements, valueFromProto(element))
		}
		return elements
	case *pb.Value_Null:
		return Null(kind.Null)
	case *pb.Value_Quantity:
		quantity, ok := quantityFromProto(kind.Quantity)
		if !ok {
			return Null("unsupported: quantity without a magnitude")
		}
		return quantity
	case *pb.Value_EnumLiteral:
		return EnumLiteral{
			LiteralID:     kind.EnumLiteral.GetLiteralId(),
			EnumerationID: kind.EnumLiteral.GetEnumerationId(),
			Name:          kind.EnumLiteral.GetName(),
			Value:         valueFromProto(kind.EnumLiteral.GetValue()),
		}
	case *pb.Value_Unset:
		return Unset{}
	case *pb.Value_Undetermined:
		return Undetermined{
			Reason:     kind.Undetermined.GetReason(),
			CountLower: kind.Undetermined.GetCount().GetLower(),
			CountUpper: kind.Undetermined.GetCount().GetUpper(),
		}
	case *pb.Value_CoordinateFrame:
		frame, ok := frameFromProto(kind.CoordinateFrame)
		if !ok {
			return Null("unsupported: coordinate frame with a part that cannot be read")
		}
		return frame
	case *pb.Value_CoordinateTransformation:
		transformation, ok := transformationFromProto(kind.CoordinateTransformation)
		if !ok {
			return Null("unsupported: coordinate transformation with a part that cannot be read")
		}
		return transformation
	case *pb.Value_Array:
		if err := protoconv.CheckArrayShape(kind.Array.GetDimensions(), len(kind.Array.GetElements())); err != nil {
			return Null("unsupported: " + err.Error())
		}
		out := Array{
			Dimensions: append([]int64(nil), kind.Array.GetDimensions()...),
			Elements:   make([]Value, 0, len(kind.Array.GetElements())),
		}
		for _, element := range kind.Array.GetElements() {
			out.Elements = append(out.Elements, valueFromProto(element))
		}
		return out
	case *pb.Value_Vector:
		out := make(Vector, 0, len(kind.Vector.GetComponents()))
		for _, component := range kind.Vector.GetComponents() {
			number, ok := valueFromProto(component).(Number)
			if !ok {
				return Null("unsupported: vector with a non-numeric component")
			}
			out = append(out, number)
		}
		return out
	case *pb.Value_VectorQuantity:
		if len(kind.VectorQuantity.GetComponents()) == 0 {
			return Null("unsupported: vector quantity without components")
		}
		out := make(VectorQuantity, 0, len(kind.VectorQuantity.GetComponents()))
		for _, component := range kind.VectorQuantity.GetComponents() {
			quantity, ok := quantityFromProto(component)
			if !ok {
				return Null("unsupported: vector quantity with a component without a magnitude")
			}
			out = append(out, quantity)
		}
		return out
	case *pb.Value_MeasurementRef:
		ref := kind.MeasurementRef
		if ref.GetUnit() == "" && ref.GetUnitTerm() == nil && ref.GetUnitId() == "" {
			return Null("unsupported: measurement reference naming no unit")
		}
		if ref.GetUnitTerm() == nil {
			return Null("unsupported: measurement reference without its reduction")
		}
		return MeasurementRef{Unit: ref.GetUnit(), Term: unitTermFromProto(ref.GetUnitTerm()), UnitID: ref.GetUnitId()}
	case *pb.Value_Function:
		if kind.Function.GetCalcId() == "" {
			return Null("unsupported: function naming no calc")
		}
		return Function{CalcID: kind.Function.GetCalcId(), Self: InstanceID(kind.Function.GetSelfId())}
	case *pb.Value_Set:
		out := make(Set, 0, len(kind.Set.GetElements()))
		for _, element := range kind.Set.GetElements() {
			member := valueFromProto(element)
			if out.Contains(member) {
				return Null(fmt.Sprintf("unsupported: set lists a member twice: %v", member))
			}
			out = append(out, member)
		}
		return out
	case *pb.Value_TensorQuantity:
		if err := protoconv.CheckTensorShape(kind.TensorQuantity.GetDimensions(), len(kind.TensorQuantity.GetComponents())); err != nil {
			return Null("unsupported: " + err.Error())
		}
		out := TensorQuantity{
			Dimensions: append([]int64(nil), kind.TensorQuantity.GetDimensions()...),
			Components: make([]Quantity, 0, len(kind.TensorQuantity.GetComponents())),
		}
		for _, component := range kind.TensorQuantity.GetComponents() {
			quantity, ok := quantityFromProto(component)
			if !ok {
				return Null("unsupported: tensor quantity with a component without a magnitude")
			}
			out.Components = append(out.Components, quantity)
		}
		return out
	case *pb.Value_Metaobject:
		if kind.Metaobject.GetElementId() == "" {
			return Null("unsupported: metaobject naming no element")
		}
		return Metaobject{ElementID: kind.Metaobject.GetElementId(), MetaclassID: kind.Metaobject.GetMetaclassId()}
	default:
		// A newer service's arm parses as an unknown field: no kind at all.
		return Null("unsupported: a value arm this client does not know")
	}
}

// valueToProto marshals a value a caller supplies. Unset is refused here, the
// way the service refuses it: it reports that a feature holds no value, which
// is something to read rather than to send.
func valueToProto(value Value) (*pb.Value, error) {
	switch v := value.(type) {
	case nil:
		return nil, nil
	case Int:
		return &pb.Value{Kind: &pb.Value_IntValue{IntValue: int64(v)}}, nil
	case BigInt:
		n := v.Int()
		if n.IsInt64() {
			return &pb.Value{Kind: &pb.Value_IntValue{IntValue: n.Int64()}}, nil
		}
		return &pb.Value{Kind: &pb.Value_BigIntValue{BigIntValue: n.String()}}, nil
	case Rational:
		return &pb.Value{Kind: &pb.Value_RationalValue{RationalValue: rationalToProto(v)}}, nil
	case Real:
		return &pb.Value{Kind: &pb.Value_RealValue{RealValue: float64(v)}}, nil
	case Complex:
		return &pb.Value{Kind: &pb.Value_Complex{Complex: protoconv.ComplexToProto(complex128(v))}}, nil
	case Bool:
		return &pb.Value{Kind: &pb.Value_BoolValue{BoolValue: bool(v)}}, nil
	case String:
		return &pb.Value{Kind: &pb.Value_StringValue{StringValue: string(v)}}, nil
	case InstanceID:
		return &pb.Value{Kind: &pb.Value_InstanceId{InstanceId: int64(v)}}, nil
	case Null:
		return &pb.Value{Kind: &pb.Value_Null{Null: string(v)}}, nil
	case Sequence:
		sequence := &pb.ValueSequence{Elements: make([]*pb.Value, 0, len(v))}
		for _, element := range v {
			sent, err := valueToProto(element)
			if err != nil {
				return nil, err
			}
			sequence.Elements = append(sequence.Elements, sent)
		}
		return &pb.Value{Kind: &pb.Value_Sequence{Sequence: sequence}}, nil
	case Quantity:
		sent, err := quantityToProto(v)
		if err != nil {
			return nil, err
		}
		return &pb.Value{Kind: &pb.Value_Quantity{Quantity: sent}}, nil
	case EnumLiteral:
		scalar, err := valueToProto(v.Value)
		if err != nil {
			return nil, err
		}
		return &pb.Value{Kind: &pb.Value_EnumLiteral{EnumLiteral: &pb.EnumLiteral{
			LiteralId:     v.LiteralID,
			EnumerationId: v.EnumerationID,
			Name:          v.Name,
			Value:         scalar,
		}}}, nil
	case Array:
		array := &pb.Array{
			Dimensions: append([]int64(nil), v.Dimensions...),
			Elements:   make([]*pb.Value, 0, len(v.Elements)),
		}
		for _, element := range v.Elements {
			sent, err := valueToProto(element)
			if err != nil {
				return nil, err
			}
			array.Elements = append(array.Elements, sent)
		}
		return &pb.Value{Kind: &pb.Value_Array{Array: array}}, nil
	case Vector:
		vector := &pb.Vector{Components: make([]*pb.Value, 0, len(v))}
		for _, component := range v {
			sent, err := valueToProto(component)
			if err != nil {
				return nil, err
			}
			vector.Components = append(vector.Components, sent)
		}
		return &pb.Value{Kind: &pb.Value_Vector{Vector: vector}}, nil
	case VectorQuantity:
		vq := &pb.VectorQuantity{Components: make([]*pb.Quantity, 0, len(v))}
		for _, component := range v {
			sent, err := quantityToProto(component)
			if err != nil {
				return nil, err
			}
			vq.Components = append(vq.Components, sent)
		}
		return &pb.Value{Kind: &pb.Value_VectorQuantity{VectorQuantity: vq}}, nil
	case MeasurementRef:
		return &pb.Value{Kind: &pb.Value_MeasurementRef{MeasurementRef: &pb.MeasurementRef{
			Unit:     v.Unit,
			UnitTerm: unitTermToProto(v.Term),
			UnitId:   v.UnitID,
		}}}, nil
	case Function:
		if v.CalcID == "" {
			return nil, &StatusError{Code: CodeInvalidArgument, Message: "a function names no calc"}
		}
		return &pb.Value{Kind: &pb.Value_Function{Function: &pb.Function{CalcId: v.CalcID, SelfId: int64(v.Self)}}}, nil
	case Set:
		if twice, ok := v.repeated(); ok {
			return nil, &StatusError{
				Code:    CodeInvalidArgument,
				Message: fmt.Sprintf("set lists a member twice: %v", twice),
			}
		}
		set := &pb.ValueSet{Elements: make([]*pb.Value, 0, len(v))}
		for _, element := range v {
			sent, err := valueToProto(element)
			if err != nil {
				return nil, err
			}
			set.Elements = append(set.Elements, sent)
		}
		return &pb.Value{Kind: &pb.Value_Set{Set: set}}, nil
	case TensorQuantity:
		if err := protoconv.CheckTensorShape(v.Dimensions, len(v.Components)); err != nil {
			return nil, &StatusError{Code: CodeInvalidArgument, Message: err.Error()}
		}
		tq := &pb.TensorQuantity{
			Dimensions: append([]int64(nil), v.Dimensions...),
			Components: make([]*pb.Quantity, 0, len(v.Components)),
		}
		for _, component := range v.Components {
			sent, err := quantityToProto(component)
			if err != nil {
				return nil, err
			}
			tq.Components = append(tq.Components, sent)
		}
		return &pb.Value{Kind: &pb.Value_TensorQuantity{TensorQuantity: tq}}, nil
	case Metaobject:
		if v.ElementID == "" {
			return nil, &StatusError{Code: CodeInvalidArgument, Message: "a metaobject names no element"}
		}
		return &pb.Value{Kind: &pb.Value_Metaobject{Metaobject: &pb.Metaobject{ElementId: v.ElementID, MetaclassId: v.MetaclassID}}}, nil
	case Unset:
		return nil, &StatusError{
			Code:    CodeInvalidArgument,
			Message: "unset is not a value a caller can supply",
		}
	case Undetermined:
		return nil, &StatusError{
			Code:    CodeInvalidArgument,
			Message: "undetermined is not a value a caller can supply",
		}
	case *CoordinateFrame:
		return nil, &StatusError{
			Code:    CodeInvalidArgument,
			Message: "a coordinate frame is not a value a caller can supply",
		}
	case *CoordinateTransformation:
		return nil, &StatusError{
			Code:    CodeInvalidArgument,
			Message: "a coordinate transformation is not a value a caller can supply",
		}
	default:
		return nil, &StatusError{Code: CodeInvalidArgument, Message: "unknown value kind"}
	}
}

// quantityToProto marshals a quantity, refusing one without a magnitude —
// the zero Quantity — which the service would reject.
func quantityToProto(quantity Quantity) (*pb.Quantity, error) {
	out := &pb.Quantity{Unit: quantity.Unit, ValueType: quantity.ValueType}
	switch magnitude := quantity.Magnitude.(type) {
	case Int:
		out.Magnitude = &pb.Quantity_IntMagnitude{IntMagnitude: int64(magnitude)}
	case BigInt:
		if n := magnitude.Int(); n.IsInt64() {
			out.Magnitude = &pb.Quantity_IntMagnitude{IntMagnitude: n.Int64()}
		} else {
			out.Magnitude = &pb.Quantity_BigIntMagnitude{BigIntMagnitude: n.String()}
		}
	case Rational:
		out.Magnitude = &pb.Quantity_RationalMagnitude{RationalMagnitude: rationalToProto(magnitude)}
	case Real:
		out.Magnitude = &pb.Quantity_RealMagnitude{RealMagnitude: float64(magnitude)}
	default:
		return nil, &StatusError{Code: CodeInvalidArgument, Message: fmt.Sprintf("quantity in %q carries no magnitude", quantity.Unit)}
	}
	out.UnitTerm = unitTermToProto(quantity.Term)
	return out, nil
}

func unitTermToProto(term *UnitTerm) *pb.UnitTerm {
	if term == nil {
		return nil
	}
	out := &pb.UnitTerm{ScaleNum: term.ScaleNum, ScaleDen: term.ScaleDen}
	for _, factor := range term.Factors {
		out.Factors = append(out.Factors, &pb.UnitFactor{UnitId: factor.UnitID, Exponent: factor.Exponent})
	}
	return out
}

func unitTermFromProto(term *pb.UnitTerm) *UnitTerm {
	if term == nil {
		return nil
	}
	out := &UnitTerm{ScaleNum: term.ScaleNum, ScaleDen: term.ScaleDen}
	for _, factor := range term.Factors {
		out.Factors = append(out.Factors, UnitFactor{UnitID: factor.UnitId, Exponent: factor.Exponent})
	}
	return out
}

// valuesFromProto converts a map of values, keeping the keys the service used.
func valuesFromProto(values map[string]*pb.Value) map[string]Value {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]Value, len(values))
	for name, value := range values {
		out[name] = valueFromProto(value)
	}
	return out
}

// instancesFromProto converts an instance graph.
func instancesFromProto(instances []*pb.Instance) []*Instance {
	if len(instances) == 0 {
		return nil
	}
	out := make([]*Instance, 0, len(instances))
	for _, instance := range instances {
		out = append(out, instanceFromProto(instance))
	}
	return out
}

// quantityFromProto is false for a quantity carrying no magnitude, which no
// number stands in for.
func quantityFromProto(quantity *pb.Quantity) (Quantity, bool) {
	out := Quantity{Unit: quantity.GetUnit(), ValueType: quantity.GetValueType()}
	switch magnitude := quantity.GetMagnitude().(type) {
	case *pb.Quantity_IntMagnitude:
		out.Magnitude = Int(magnitude.IntMagnitude)
	case *pb.Quantity_BigIntMagnitude:
		n, ok := new(big.Int).SetString(magnitude.BigIntMagnitude, 10)
		if !ok {
			return Quantity{}, false
		}
		out.Magnitude = NewInteger(n)
	case *pb.Quantity_RationalMagnitude:
		rational, ok := rationalFromProto(magnitude.RationalMagnitude)
		if !ok {
			return Quantity{}, false
		}
		out.Magnitude = rational
	case *pb.Quantity_RealMagnitude:
		out.Magnitude = Real(magnitude.RealMagnitude)
	default:
		return Quantity{}, false
	}
	out.Term = unitTermFromProto(quantity.GetUnitTerm())
	return out, true
}

func instanceFromProto(inst *pb.Instance) *Instance {
	if inst == nil {
		return nil
	}
	out := &Instance{ID: inst.Id, TypeSymbolID: inst.TypeSymbolId, Generation: inst.Generation}
	if len(inst.FeatureValues) > 0 {
		out.FeatureValues = make(map[string]FeatureValue, len(inst.FeatureValues))
		for name, fv := range inst.FeatureValues {
			converted := FeatureValue{
				FeatureName:  fv.FeatureName,
				Value:        valueFromProto(fv.Value),
				Materialized: fv.Materialized,
				Error:        fv.Error,
			}
			for _, value := range fv.Values {
				converted.Values = append(converted.Values, valueFromProto(value))
			}
			out.FeatureValues[name] = converted
		}
	}
	if reach := inst.ReachedBy; reach != nil {
		out.ReachedBy = &Reach{
			InstanceID:      reach.InstanceId,
			FeatureName:     reach.FeatureName,
			FeatureSymbolID: reach.FeatureSymbolId,
			Index:           int(reach.Index),
			Path:            reach.Path,
		}
	}
	return out
}

// instantiationFromProto is an instance graph as the client answers it.
func instantiationFromProto(root *pb.Instance, all []*pb.Instance, diagnostics []*pb.Diagnostic) *Instantiation {
	instances := make([]*Instance, 0, len(all))
	for _, inst := range all {
		instances = append(instances, instanceFromProto(inst))
	}
	return &Instantiation{
		Root:        instanceFromProto(root),
		Instances:   instances,
		Diagnostics: diagnosticsFromProto(diagnostics),
	}
}

func instancePathsFromProto(resp *pb.InstancePathsResponse) *InstancePaths {
	out := &InstancePaths{Truncated: resp.Truncated, Generation: resp.Generation}
	for _, path := range resp.Paths {
		converted := InstancePath{
			RootInstanceID: path.GetRoot().GetInstanceId(),
			RootSymbolID:   path.GetRoot().GetSymbolId(),
			Path:           path.Path,
		}
		for _, step := range path.Steps {
			converted.Steps = append(converted.Steps, PathStep{
				FeatureName:     step.FeatureName,
				FeatureSymbolID: step.FeatureSymbolId,
				Index:           int(step.Index),
				InstanceID:      step.InstanceId,
			})
		}
		out.Paths = append(out.Paths, converted)
	}
	return out
}

func migrationFromProto(resp *pb.MigrateResponse) *Migration {
	out := &Migration{
		Content:            resp.Content,
		From:               Format(resp.FromFormat),
		To:                 Format(resp.ToFormat),
		Experimental:       experimentalOf(resp.Stability, true),
		ExperimentalNotice: resp.ExperimentalNotice,
		Report:             migrationReportFromProto(resp.Report),
		Results:            resp.Results,
	}
	if len(resp.Files) > 0 {
		out.Files = make(map[string][]byte, len(resp.Files))
		for _, file := range resp.Files {
			out.Files[file.Path] = append([]byte(nil), file.Content...)
		}
	}
	return out
}

func migrationReportFromProto(report *pb.MigrationReport) *MigrationReport {
	if report == nil {
		return nil
	}
	out := &MigrationReport{
		Source:       report.Source,
		Exporter:     report.Exporter,
		Summary:      report.Summary,
		Mapped:       int(report.Mapped),
		Approximated: int(report.Approximated),
		Unmapped:     int(report.Unmapped),
		Skipped:      int(report.Skipped),
		Text:         report.Text,
	}
	if len(report.Entries) > 0 {
		out.Entries = make([]MigrationEntry, 0, len(report.Entries))
		for _, entry := range report.Entries {
			out.Entries = append(out.Entries, MigrationEntry{
				ID:      entry.Id,
				Kind:    entry.Kind,
				Name:    entry.Name,
				Target:  entry.Target,
				Verdict: entry.Verdict,
				Note:    entry.Note,
			})
		}
	}
	return out
}

// rationalToProto marshals a Rational in lowest terms.
func rationalToProto(q Rational) *pb.Rational {
	r := q.Rat()
	return &pb.Rational{Numerator: r.Num().String(), Denominator: r.Denom().String()}
}

// rationalFromProto is false for a Rational not in lowest terms or one a double
// holds exactly, which a service never sends.
func rationalFromProto(pr *pb.Rational) (Rational, bool) {
	v, ok := semantics.CanonicalRational(pr.GetNumerator(), pr.GetDenominator())
	if !ok {
		return Rational{}, false
	}
	return Rational{r: v.Rat()}, true
}

// writtenFactsFromProto copies the facts the declaration writes of itself.
func writtenFactsFromProto(sym *pb.SymbolInfo, out *Symbol) {
	out.ShortName, out.OwnerID, out.Metaclass = sym.ShortName, sym.OwnerId, sym.Metaclass
	out.IsIndividual, out.IsComposite = copyBool(sym.IsIndividual), copyBool(sym.IsComposite)
	out.IsReference, out.IsEnd = copyBool(sym.IsReference), copyBool(sym.IsEnd)
	if v := sym.Value; v != nil {
		out.Value = &DeclaredValue{IsDefault: v.IsDefault, IsInitial: v.IsInitial, ExpressionID: v.ExpressionId}
	}
	out.Documentation = annotationsFromProto(sym.Documentation)
	out.Comments = annotationsFromProto(sym.Comments)
	out.TextualRepresentations = annotationsFromProto(sym.TextualRepresentations)
	out.AnnotatedElementIDs = append([]string(nil), sym.AnnotatedElementIds...)
	out.Annotating = sym.Annotating
}

func copyBool(b *bool) *bool {
	if b == nil {
		return nil
	}
	v := *b
	return &v
}

func annotationsFromProto(annotations []*pb.AnnotationInfo) []Annotation {
	var out []Annotation
	for _, a := range annotations {
		out = append(out, Annotation{ID: a.Id, Body: a.Body, Locale: a.Locale, Language: a.Language})
	}
	return out
}
