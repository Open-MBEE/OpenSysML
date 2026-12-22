package grpc

import (
	"math"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/protoconv"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/symbolfacts"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// SymbolToProtoIn converts a Symbol to protobuf SymbolInfo in an existing
// conversion context.
func SymbolToProtoIn(sym *symbols.Symbol, sc *symbolfacts.Context) *pb.SymbolInfo {
	return infoToProto(symbolfacts.Of(sym, sc), sc.Index)
}

// SymbolToProtoWith is SymbolToProtoIn with the options selecting what else
// the facts report.
func SymbolToProtoWith(sym *symbols.Symbol, sc *symbolfacts.Context, opts symbolfacts.Options) *pb.SymbolInfo {
	return infoToProto(symbolfacts.OfWith(sym, sc, opts), sc.Index)
}

func infoToProto(info *symbolfacts.Info, idx *symbols.Index) *pb.SymbolInfo {
	if info == nil {
		return nil
	}
	out := &pb.SymbolInfo{
		Id:                        info.Id,
		Name:                      info.Name,
		Kind:                      info.Kind,
		Metadata:                  info.Metadata,
		ChildIds:                  info.ChildIds,
		WithheldLibraryAttributes: info.WithheldLibraryAttributes,
		WithheldLibraryMembers:    info.WithheldLibraryMembers,
		AnnotatingMetadataIds:     info.AnnotatingMetadataIds,
	}
	for _, member := range info.Members {
		out.Members = append(out.Members, &pb.MemberInfo{
			Id:            member.Id,
			Name:          member.Name,
			Kind:          member.Kind,
			Inherited:     member.Inherited,
			InheritedFrom: member.InheritedFrom,
			Library:       member.Library,
		})
	}
	if info.Attributes != nil {
		out.Attributes = make([]*pb.AttributeInfo, 0, len(info.Attributes))
	}
	if t := info.TypeInfo; t != nil {
		out.TypeInfo = &pb.TypeInfo{
			Declared:              t.Declared,
			ResolvedId:            t.ResolvedId,
			ResolvedQualifiedName: t.ResolvedQualifiedName,
			ResolvedKind:          t.ResolvedKind,
			Primitive:             t.Primitive,
			PrimitiveSource:       t.PrimitiveSource,
			Quantity:              t.Quantity,
			Unit:                  t.Unit,
		}
		for _, ref := range t.Types {
			out.TypeInfo.Types = append(out.TypeInfo.Types, &pb.TypeRef{Id: ref.Id, Kind: ref.Kind})
		}
	}
	if m := info.Multiplicity; m != nil {
		out.Multiplicity = &pb.MultiplicityInfo{Lower: m.Lower, Upper: m.Upper}
	}
	for _, spec := range info.Specializations {
		out.Specializations = append(out.Specializations, &pb.Specialization{
			Kind: spec.Kind, Declared: spec.Declared, TargetId: spec.TargetId, TargetKind: spec.TargetKind,
			TargetQualifiedName: spec.TargetQualifiedName,
		})
	}
	for _, attribute := range info.Attributes {
		a := &pb.AttributeInfo{Name: attribute.Name, Type: attribute.Type, Unit: attribute.Unit}
		if attribute.Value != nil {
			switch {
			case attribute.Value.String != nil:
				a.Value = &pb.Value{Kind: &pb.Value_StringValue{StringValue: *attribute.Value.String}}
			case attribute.Value.Const != nil:
				a.Value = protoconv.ValueToProto(runtime.Value{
					Kind: runtime.ValConst, Const: *attribute.Value.Const,
				}, idx)
			}
		}
		out.Attributes = append(out.Attributes, a)
	}
	writtenFactsToProto(info, out)
	for _, ref := range info.AllSupertypes {
		out.AllSupertypes = append(out.AllSupertypes, &pb.TypeRef{Id: ref.Id, Kind: ref.Kind})
	}
	return out
}

// writtenFactsToProto copies the facts the declaration writes of itself.
func writtenFactsToProto(info *symbolfacts.Info, out *pb.SymbolInfo) {
	out.ShortName, out.OwnerId, out.Metaclass = info.ShortName, info.OwnerId, info.Metaclass
	out.IsIndividual, out.IsComposite, out.IsReference, out.IsEnd = info.IsIndividual, info.IsComposite, info.IsReference, info.IsEnd
	if v := info.Value; v != nil {
		out.Value = &pb.FeatureValueInfo{IsDefault: v.IsDefault, IsInitial: v.IsInitial, ExpressionId: v.ExpressionId}
	}
	out.Documentation = annotationsToProto(info.Documentation)
	out.Comments = annotationsToProto(info.Comments)
	out.TextualRepresentations = annotationsToProto(info.TextualRepresentations)
	out.AnnotatedElementIds, out.Annotating = info.AnnotatedElementIds, info.Annotating
}

func annotationsToProto(annotations []*symbolfacts.Annotation) []*pb.AnnotationInfo {
	var out []*pb.AnnotationInfo
	for _, a := range annotations {
		out = append(out, &pb.AnnotationInfo{Id: a.Id, Body: a.Body, Locale: a.Locale, Language: a.Language})
	}
	return out
}

// int32Clamp narrows a line or column number to the proto's int32, saturating
// rather than wrapping: a position past 2^31 would otherwise be reported as a
// negative one.
func int32Clamp(n int) int32 {
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	if n < math.MinInt32 {
		return math.MinInt32
	}
	return int32(n)
}

func sourceSpanToProto(sf *source.SourceFile, span source.Span) *pb.Span {
	if sf == nil {
		return nil
	}
	li := sf.Lines()
	start := li.PosAt(span.Offset)
	end := li.PosAt(span.End())
	return &pb.Span{
		File:      sf.Name(),
		StartLine: int32Clamp(start.Line),
		StartCol:  int32Clamp(start.Col),
		EndLine:   int32Clamp(end.Line),
		EndCol:    int32Clamp(end.Col),
	}
}

// DiagnosticToProto converts a diag.Diagnostic to protobuf.
func DiagnosticToProto(diag diag.Diagnostic, sf *source.SourceFile) *pb.Diagnostic {
	return &pb.Diagnostic{
		Severity: diag.Severity.String(),
		Message:  diag.Message,
		Code:     diag.Code,
		Span:     sourceSpanToProto(sf, diag.Span),
		Fixes:    diagnosticFixesToProto(diag.Fixes, sf),
	}
}

func diagnosticFixesToProto(fixes []diag.Fix, sf *source.SourceFile) []*pb.DiagnosticFix {
	if sf == nil || len(fixes) == 0 {
		return nil
	}
	out := make([]*pb.DiagnosticFix, 0, len(fixes))
	content := sf.Bytes()
	for _, fix := range fixes {
		item := &pb.DiagnosticFix{Title: fix.Title, Preferred: fix.Preferred}
		for _, edit := range fix.Edits {
			span, text := edit.Render(content)
			item.Edits = append(item.Edits, &pb.DiagnosticEdit{Span: sourceSpanToProto(sf, span), NewText: text})
		}
		out = append(out, item)
	}
	return out
}

// RunNoteDiagnosticsToProto converts what a run noted about itself — its choice
// points and the guards it could not evaluate — to informational diagnostics,
// located in their model document; one outside the model carries no span.
func RunNoteDiagnosticsToProto(notes []runtime.RunNote, model *CachedModel) []*pb.Diagnostic {
	if len(notes) == 0 {
		return nil
	}
	pbDiags := make([]*pb.Diagnostic, 0, len(notes))
	for _, n := range notes {
		diag := n.Diagnostic()
		file, _ := n.Location()
		var out *pb.Diagnostic
		if sf := model.document(file); sf != nil {
			out = DiagnosticToProto(diag, sf)
		} else {
			out = &pb.Diagnostic{Severity: diag.Severity.String(), Message: diag.Message, Code: diag.Code}
		}
		if c, ok := n.(runtime.ChoicePoint); ok {
			out.Independent = c.Independent
			out.OrderDependent = append([]string(nil), c.Touches...)
		}
		pbDiags = append(pbDiags, out)
	}
	return pbDiags
}

// SyntaxDiagnosticCode is the code a parser error is reported under when the
// parser gave it none of its own.
const SyntaxDiagnosticCode = parser.CodeSyntax

// ParserDiagnosticToProto converts a parser error to protobuf.
func ParserDiagnosticToProto(diag parser.Diagnostic, sf *source.SourceFile) *pb.Diagnostic {
	return &pb.Diagnostic{
		Severity: "error", // Parser diagnostics are always errors
		Message:  diag.Message,
		Code:     diag.ErrorCode(),
		Span:     sourceSpanToProto(sf, diag.Span),
		Fixes:    diagnosticFixesToProto(diag.Fixes, sf),
	}
}
