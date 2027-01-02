package grpc

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/metamodel"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/translate/metaops"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// elementIDProperty is the property read to identify an element: every metaclass declares it.
const elementIDProperty = "elementId"

// InvokeElementOperation evaluates one operation the metamodel declares on an element, by its specification
// name, over the properties GetElementProperties reads (metaops), a library element's from its document's form.
func (s *Service) InvokeElementOperation(ctx context.Context, req *pb.InvokeElementOperationRequest) (*pb.InvokeElementOperationResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.requireCapability(CapabilityElementOperations); err != nil {
		return nil, err
	}
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound, msgModelNotFound, req.ModelHash)
	}
	if strings.TrimSpace(req.ElementId) == "" {
		return nil, statusError(connect.CodeInvalidArgument, "element_id is required")
	}
	if strings.TrimSpace(req.Operation) == "" {
		return nil, statusError(connect.CodeInvalidArgument, "operation is required")
	}
	named := map[string]bool{}
	for _, argument := range req.Arguments {
		if strings.TrimSpace(argument.GetName()) == "" || named[argument.GetName()] {
			return nil, statusErrorf(connect.CodeInvalidArgument, "argument %q is unnamed or given twice", argument.GetName())
		}
		named[argument.GetName()] = true
	}
	// The operations are specified over the whole model, its implied relationships included.
	reader := cached.impliedElementReader()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	resp := s.invokeElementOperation(ctx, reader, req)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	resp.ExcludedDocuments = reader.exclusions
	return resp, nil
}

func (s *Service) invokeElementOperation(ctx context.Context, reader *elementReader, req *pb.InvokeElementOperationRequest) *pb.InvokeElementOperationResponse {
	model := &operationModel{ctx: ctx, service: s, reader: reader}
	self, err := model.identify(req.ElementId, req.Lookup)
	if err != nil {
		return &pb.InvokeElementOperationResponse{Error: err.Error()}
	}
	resp := &pb.InvokeElementOperationResponse{Element: self, Result: &pb.ElementOperationResult{Name: req.Operation}}
	arguments := metaops.Arguments{}
	declared, _ := ontology.OperationOf(self.Metaclass, req.Operation)
	for _, argument := range req.Arguments {
		values := make([]metaops.Value, 0, len(argument.Values))
		for _, value := range argument.Values {
			converted, err := model.argument(value, takesElement(declared, argument.Name))
			if err != nil {
				resp.Error = fmt.Sprintf("argument %s: %v", argument.Name, err)
				return resp
			}
			values = append(values, converted)
		}
		arguments[argument.Name] = values
	}
	values, operation, err := metaops.Invoke(model, operationElement(self), req.Operation, arguments)
	resp.Result.DefiningClass = operation.DefiningClass
	resp.Result.Many = operation.Many
	if err != nil {
		resp.Result.Unsupported = err.Error()
		return resp
	}
	for _, value := range values {
		resp.Result.Values = append(resp.Result.Values, operationResultValue(value))
	}
	return resp
}

// operationModel reads the model an operation is evaluated over, each element by the id an answer carries.
type operationModel struct {
	ctx     context.Context
	service *Service
	reader  *elementReader
}

func (m *operationModel) read(id string, lookup pb.LookupKind, property string) *pb.GetElementPropertiesResponse {
	return m.service.elementProperties(m.reader, &pb.GetElementPropertiesRequest{
		ElementId: id, Lookup: lookup, Properties: []string{property},
	})
}

// identify finds the element a request names.
func (m *operationModel) identify(id string, lookup pb.LookupKind) (*pb.ElementRef, error) {
	resp := m.read(id, lookup, elementIDProperty)
	if resp.Error != "" {
		return nil, errors.New(resp.Error)
	}
	if resp.Element.GetId() == "" || resp.Element.GetMetaclass() == "" {
		return nil, fmt.Errorf("element not found: %s", id)
	}
	return resp.Element, nil
}

// Property reads one property of an element an answer named.
func (m *operationModel) Property(element metaops.Element, name string) ([]metaops.Value, error) {
	if err := m.ctx.Err(); err != nil {
		return nil, err
	}
	resp := m.read(element.ID, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID, name)
	if resp.Error != "" {
		return nil, errors.New(resp.Error)
	}
	if len(resp.Properties) != 1 {
		return nil, fmt.Errorf("%s has no answer", name)
	}
	property := resp.Properties[0]
	if property.Unsupported != "" {
		return nil, errors.New(property.Unsupported)
	}
	values := make([]metaops.Value, 0, len(property.Values))
	for _, value := range property.Values {
		values = append(values, operationValue(value))
	}
	return values, nil
}

// ResolveGlobal resolves a qualified name from the root namespaces to the Membership naming the element.
func (m *operationModel) ResolveGlobal(qualifiedName string) (metaops.Element, bool, error) {
	if err := m.ctx.Err(); err != nil {
		return metaops.Element{}, false, err
	}
	resp := m.read(qualifiedName, pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME, "owningMembership")
	if resp.Error != "" || resp.Element.GetId() == "" {
		return metaops.Element{}, false, nil
	}
	element := operationElement(resp.Element)
	if ontology.IsAncestorOrSelf(element.Metaclass, "Membership") {
		// An alias answers as its own Membership.
		return element, true, nil
	}
	if len(resp.Properties) != 1 || resp.Properties[0].Unsupported != "" {
		return metaops.Element{}, false, fmt.Errorf("the membership of %s is not derived", qualifiedName)
	}
	for _, value := range resp.Properties[0].Values {
		if membership := value.GetElement(); membership != nil {
			return operationElement(membership), true, nil
		}
	}
	return metaops.Element{}, false, fmt.Errorf("%s has no owning membership", qualifiedName)
}

// MeetsConditions checks filter conditions as the model's own import filtering evaluates them.
func (m *operationModel) MeetsConditions(element metaops.Element, conditions []metaops.Element) (bool, error) {
	if err := m.ctx.Err(); err != nil {
		return false, err
	}
	held := make([]*symbols.Symbol, 0, len(conditions)+1)
	for _, named := range append([]metaops.Element{element}, conditions...) {
		sym, ok := m.reader.lookupID(named.ID)
		if !ok {
			return false, fmt.Errorf("%s is not an element the model's own documents hold", named.ID)
		}
		held = append(held, sym)
	}
	defer m.reader.lockAddressing()()
	elements := make([]metamodel.Element, len(held))
	for i, sym := range held {
		elements[i] = m.reader.structure.ElementFor(sym)
	}
	met, ok := m.reader.evaluator.IncludeAsMember(elements[0], elements[1:])
	if !ok {
		return false, errors.New("a condition has no model-level value")
	}
	return met, nil
}

// takesElement reports whether the operation's parameter of that name is typed by a metaclass.
func takesElement(operation ontology.Operation, parameter string) bool {
	for _, declared := range operation.Parameters {
		if declared.Name == parameter {
			_, class := ontology.LookupClass(declared.Type)
			return class
		}
	}
	return false
}

// argument reads a request's argument value; an element is identified as the model holds it, and a
// string given for an element parameter names the element.
func (m *operationModel) argument(value *pb.ElementPropertyValue, element bool) (metaops.Value, error) {
	ref := value.GetElement()
	if _, named := value.GetValue().(*pb.ElementPropertyValue_StringValue); named && element {
		ref = &pb.ElementRef{Id: value.GetStringValue()}
	}
	if ref == nil {
		return operationValue(value), nil
	}
	id, lookup := ref.Id, pb.LookupKind_LOOKUP_KIND_UNSPECIFIED
	if id == "" {
		id, lookup = ref.QualifiedName, pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME
	}
	if strings.TrimSpace(id) == "" {
		return metaops.Value{}, errors.New("an element value names neither an id nor a qualified name")
	}
	held, err := m.identify(id, lookup)
	if err != nil {
		return metaops.Value{}, err
	}
	return metaops.Value{Kind: metaops.ElementKind, Element: operationElement(held)}, nil
}

func operationElement(ref *pb.ElementRef) metaops.Element {
	return metaops.Element{ID: ref.GetId(), Metaclass: ref.GetMetaclass(), QualifiedName: ref.GetQualifiedName()}
}

func operationValue(value *pb.ElementPropertyValue) metaops.Value {
	switch v := value.GetValue().(type) {
	case *pb.ElementPropertyValue_Element:
		return metaops.Value{Kind: metaops.ElementKind, Element: operationElement(v.Element)}
	case *pb.ElementPropertyValue_BoolValue:
		return metaops.Value{Kind: metaops.BooleanKind, Boolean: v.BoolValue}
	case *pb.ElementPropertyValue_IntValue:
		return metaops.Value{Kind: metaops.IntegerKind, Integer: v.IntValue}
	case *pb.ElementPropertyValue_RealValue:
		return metaops.Value{Kind: metaops.RealKind, Real: v.RealValue}
	case *pb.ElementPropertyValue_Number:
		return metaops.Value{Kind: metaops.StringKind, String: v.Number}
	}
	return metaops.Value{Kind: metaops.StringKind, String: value.GetStringValue()}
}

func operationResultValue(value metaops.Value) *pb.ElementPropertyValue {
	switch value.Kind {
	case metaops.ElementKind:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_Element{Element: &pb.ElementRef{
			Id: value.Element.ID, QualifiedName: value.Element.QualifiedName, Metaclass: value.Element.Metaclass,
		}}}
	case metaops.BooleanKind:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_BoolValue{BoolValue: value.Boolean}}
	case metaops.IntegerKind:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_IntValue{IntValue: value.Integer}}
	case metaops.RealKind:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_RealValue{RealValue: value.Real}}
	}
	return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_StringValue{StringValue: value.String}}
}
