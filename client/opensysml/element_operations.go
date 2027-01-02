package opensysml

import (
	"context"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// OperationArgument is the value of one parameter of a metamodel operation, by the
// parameter's specification name ("supertype", "excludeImplied").
type OperationArgument struct {
	Name   string
	Values []PropertyValue
}

// ElementArgument names elements as an argument: each a qualified name or the id an
// answer's ElementRef carried.
func ElementArgument(name string, elements ...string) OperationArgument {
	argument := OperationArgument{Name: name}
	for _, element := range elements {
		argument.Values = append(argument.Values, PropertyValue{Element: &ElementRef{ID: element}})
	}
	return argument
}

// BoolArgument is a Boolean argument.
func BoolArgument(name string, value bool) OperationArgument {
	return OperationArgument{Name: name, Values: []PropertyValue{{Bool: &value}}}
}

// StringArgument is a String argument, or an enumeration literal ("public", "in").
func StringArgument(name, value string) OperationArgument {
	return OperationArgument{Name: name, Values: []PropertyValue{{String: &value}}}
}

// IntArgument is an Integer argument; an unbounded upper bound (*) is -1.
func IntArgument(name string, value int64) OperationArgument {
	return OperationArgument{Name: name, Values: []PropertyValue{{Int: &value}}}
}

// OperationResult is what InvokeOperation answered for one element.
type OperationResult struct {
	Element ElementRef
	// Name is the operation's specification name ("inheritedMemberships").
	Name string
	// DefiningClass is the metaclass declaring the operation ("Type"); empty when
	// the element's metaclass declares no such operation.
	DefiningClass string
	// Many is whether the operation returns a collection.
	Many bool
	// Values are the returned values in order; none for an empty collection or null.
	Values []PropertyValue
	// Unsupported says why there is no answer: the metaclass declares no such
	// operation, the arguments do not fit its parameters, or OpenSysML cannot
	// evaluate it for the element. Empty for an operation that is answered.
	Unsupported string
	// ExcludedDocuments are the model's documents the answer leaves out, each with why.
	ExcludedDocuments []ExcludedDocument
}

// Elements are the element references among the returned values, in order.
func (r *OperationResult) Elements() []ElementRef {
	if r == nil {
		return nil
	}
	var out []ElementRef
	for _, value := range r.Values {
		if value.Element != nil {
			out = append(out, *value.Element)
		}
	}
	return out
}

// Bool is the returned Boolean; ok is false when the operation returned none.
func (r *OperationResult) Bool() (value, ok bool) {
	if r == nil || len(r.Values) != 1 || r.Values[0].Bool == nil {
		return false, false
	}
	return *r.Values[0].Bool, true
}

func (c *client) InvokeOperation(ctx context.Context, model *Model, element, operation string, arguments ...OperationArgument) (*OperationResult, error) {
	hash, done, err := c.call(model)
	if err != nil {
		return nil, err
	}
	defer done()
	if err := c.requireCapabilities(ctx, CapabilityElementOperations); err != nil {
		return nil, err
	}
	req := &pb.InvokeElementOperationRequest{ModelHash: hash, ElementId: element, Operation: operation}
	for _, argument := range arguments {
		values := make([]*pb.ElementPropertyValue, 0, len(argument.Values))
		for _, value := range argument.Values {
			values = append(values, propertyValueToProto(value))
		}
		req.Arguments = append(req.Arguments, &pb.ElementOperationArgument{Name: argument.Name, Values: values})
	}
	resp, err := c.caller.invokeElementOperation(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, &FailureError{Op: "InvokeOperation", Message: resp.Error}
	}
	result := resp.GetResult()
	out := &OperationResult{
		Element: elementRefFromProto(resp.Element), Name: result.GetName(), DefiningClass: result.GetDefiningClass(),
		Many: result.GetMany(), Unsupported: result.GetUnsupported(),
	}
	for _, value := range result.GetValues() {
		out.Values = append(out.Values, propertyValueFromProto(value))
	}
	for _, excluded := range resp.ExcludedDocuments {
		out.ExcludedDocuments = append(out.ExcludedDocuments, ExcludedDocument{Document: excluded.Document, Error: excluded.Error})
	}
	return out, nil
}

func propertyValueToProto(value PropertyValue) *pb.ElementPropertyValue {
	switch {
	case value.Element != nil:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_Element{Element: &pb.ElementRef{
			Id: value.Element.ID, QualifiedName: value.Element.QualifiedName, Metaclass: value.Element.Metaclass,
		}}}
	case value.Bool != nil:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_BoolValue{BoolValue: *value.Bool}}
	case value.Int != nil:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_IntValue{IntValue: *value.Int}}
	case value.Real != nil:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_RealValue{RealValue: *value.Real}}
	case value.Number != nil:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_Number{Number: *value.Number}}
	case value.String != nil:
		return &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_StringValue{StringValue: *value.String}}
	}
	return &pb.ElementPropertyValue{}
}
