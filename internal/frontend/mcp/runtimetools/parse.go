package runtimetools

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/toolkit"
)

// ParseInput names the documents to parse as one model.
type ParseInput struct {
	Paths             []string `json:"paths,omitempty" jsonschema:"model files to parse as one model, absolute or relative to the workspace root; a name declared in one resolves in the others"`
	Sources           []Source `json:"sources,omitempty" jsonschema:"documents given inline, parsed with paths as one model"`
	StrictConformance bool     `json:"strictConformance,omitempty" jsonschema:"judge the documents as conforming SysML v2: notation no pinned production admits is an error rather than a warning"`
	BaseModelHash     string   `json:"baseModelHash,omitempty" jsonschema:"the modelHash of an earlier parse of these documents; the answer's affected then lists the documents whose results may differ from it"`
	Keep              *bool    `json:"keep,omitempty" jsonschema:"false answers a transient model of several documents without keeping it in the service's cache, so it cannot evict a model the caller holds; needs parse_sources_keep, and a parse of one document refuses it"`
}

// SymbolInput names one element of a model.
type SymbolInput struct {
	ModelInput
	SymbolID              string   `json:"symbolId" jsonschema:"the element's qualified name, as Demo::Vehicle::mass"`
	IncludeLibraryMembers bool     `json:"includeLibraryMembers,omitempty" jsonschema:"list the members inherited from standard-library content too, which are otherwise withheld and counted"`
	ResolveName           bool     `json:"resolveName,omitempty" jsonschema:"resolve symbolId as a qualified name from the root namespace as the notation does: through imports, an alias answered by the element it names, a member not visible from outside its namespace not found; otherwise symbolId is an id the service reported"`
	Lookup                string   `json:"lookup,omitempty" jsonschema:"what symbolId is, stated rather than guessed: LOOKUP_KIND_QUALIFIED_NAME reads it only as a qualified name, LOOKUP_KIND_ELEMENT_ID only as an id an answer reported (a childIds or members entry, a positional id as Owner::@3, an unnamed connector end's id); empty reads a name first, then an id; resolveName is ignored once it is stated"`
	MemberOf              string   `json:"memberOf,omitempty" jsonschema:"the type the element is read as a feature of, as Demo::Vehicle::fuelPort: the direction reported is then the one relative to that type, which a conjugated port typing reverses"`
	Properties            []string `json:"properties,omitempty" jsonschema:"metamodel properties to derive for the element by specification name, as sourceFeature or ownedMember: each is answered in the symbol's properties, and none is derived unless named"`
	IncludeImplied        bool     `json:"includeImplied,omitempty" jsonschema:"derive the named properties over the model with its implied relationships included"`
	AllSupertypes         bool     `json:"allSupertypes,omitempty" jsonschema:"list every direct and indirect supertype of the element in allSupertypes"`
}

// ElementPropertiesInput names an element and the metamodel properties to read.
type ElementPropertiesInput struct {
	ModelInput
	ElementID      string   `json:"elementId" jsonschema:"the element: a qualified name (Demo::Vehicle::mass), the positional id of an unnamed member (Demo::Vehicle::@2), or the id an earlier answer's element value carried, a standard-library element's included"`
	Properties     []string `json:"properties,omitempty" jsonschema:"the properties to read by their KerML/SysML specification names, as inheritedFeature, connectorEnd, isComposite; empty reads every property the element carries"`
	Lookup         string   `json:"lookup,omitempty" jsonschema:"what elementId is, stated rather than guessed: LOOKUP_KIND_QUALIFIED_NAME reads it only as a qualified name, LOOKUP_KIND_ELEMENT_ID only as an id an answer reported (a childIds or members entry, a positional id as Owner::@3, an unnamed connector end's id); empty reads a name first, then an id"`
	IncludeImplied bool     `json:"includeImplied,omitempty" jsonschema:"read the model with its implied relationships included (KerML isImpliedIncluded), so an element owns the relationships the semantic constraints imply, such as the reference of a succession's unwritten source end; false leaves every one out"`
}

// ElementOperationInput names an element, an operation of its metaclass and the arguments.
type ElementOperationInput struct {
	ModelInput
	ElementID string                   `json:"elementId" jsonschema:"the element the operation is invoked on, named as element_properties names one"`
	Operation string                   `json:"operation" jsonschema:"the operation's KerML/SysML specification name, as specializes, inheritedMemberships, allSupertypes, resolve, directionOf, isSubactionUsage"`
	Arguments []OperationArgumentInput `json:"arguments,omitempty" jsonschema:"the arguments by parameter name; an omitted element, string or enumeration parameter is null and an omitted collection empty, a Boolean or Integer parameter must be given"`
	Lookup    string                   `json:"lookup,omitempty" jsonschema:"what elementId is, as element_properties reads lookup"`
}

// OperationArgumentInput is one parameter's value; exactly one of the value lists is given.
type OperationArgumentInput struct {
	Name     string   `json:"name" jsonschema:"the parameter's specification name, as supertype, excludedTypes, excludeImplied"`
	Elements []string `json:"elements,omitempty" jsonschema:"element values, each a qualified name or the id an earlier answer's element value carried"`
	Strings  []string `json:"strings,omitempty" jsonschema:"String values, or enumeration literals as public, in, out"`
	Booleans []bool   `json:"booleans,omitempty" jsonschema:"Boolean values"`
	Integers []int64  `json:"integers,omitempty" jsonschema:"Integer values; an unbounded upper bound (*) is -1"`
}

func operationArguments(in []OperationArgumentInput) []*pb.ElementOperationArgument {
	out := make([]*pb.ElementOperationArgument, 0, len(in))
	for _, argument := range in {
		values := make([]*pb.ElementPropertyValue, 0, len(argument.Elements)+len(argument.Strings)+len(argument.Booleans)+len(argument.Integers))
		for _, id := range argument.Elements {
			values = append(values, &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_Element{Element: &pb.ElementRef{Id: id}}})
		}
		for _, text := range argument.Strings {
			values = append(values, &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_StringValue{StringValue: text}})
		}
		for _, flag := range argument.Booleans {
			values = append(values, &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_BoolValue{BoolValue: flag}})
		}
		for _, number := range argument.Integers {
			values = append(values, &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_IntValue{IntValue: number}})
		}
		out = append(out, &pb.ElementOperationArgument{Name: argument.Name, Values: values})
	}
	return out
}

func elementOperationText(resp *pb.InvokeElementOperationResponse) string {
	if resp.GetError() != "" {
		return errorText(resp.GetError())
	}
	element, result := resp.GetElement(), resp.GetResult()
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s (%s)\n", element.GetMetaclass(), element.GetQualifiedName(), element.GetId())
	if result.GetUnsupported() != "" {
		fmt.Fprintf(&b, "%s(): unsupported: %s\n", result.GetName(), result.GetUnsupported())
		return b.String()
	}
	values := make([]string, 0, len(result.GetValues()))
	for _, value := range result.GetValues() {
		values = append(values, elementPropertyValueText(value))
	}
	fmt.Fprintf(&b, "%s() = %s\n", result.GetName(), strings.Join(values, ", "))
	return b.String()
}

// lookupKind reads a tool's lookup argument, spelled as protojson spells LookupKind.
func lookupKind(lookup string) (pb.LookupKind, error) {
	if lookup == "" {
		return pb.LookupKind_LOOKUP_KIND_UNSPECIFIED, nil
	}
	kind, ok := pb.LookupKind_value[lookup]
	if !ok {
		return 0, argumentError("unknown lookup %q: give LOOKUP_KIND_QUALIFIED_NAME or LOOKUP_KIND_ELEMENT_ID", lookup)
	}
	return pb.LookupKind(kind), nil
}

func (g *group) registerParse(s *mcp.Server) {
	toolkit.AddTool(s, &mcp.Tool{
		Name: "parse",
		Description: "Parse SysML v2 / KerML documents as one model and return its modelHash, the root namespace of each document and " +
			"every diagnostic (the ParseSources RPC). Parsing is content-addressed: the same documents give the same modelHash, and the " +
			"hash is what every other runtime tool takes as modelHash, so parse once and pass the hash, or give those tools the same " +
			"paths/sources and they parse implicitly. A model is only readable when no diagnostic has severity error. The result is the " +
			"ParseSourcesResponse as protojson writes it; the text lists each root and the diagnostics as the CLI prints them. " +
			"With keep:false the answer for several documents is transient and leaves the service's cached models untouched; " +
			"a model of one document is always kept, so keep is refused for one.",
		Annotations: toolkit.ReadOnly("Parse model"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ParseInput) (*mcp.CallToolResult, Result, error) {
		if len(in.Paths)+len(in.Sources) == 0 {
			return nil, nil, argumentError("paths and/or sources must name at least one document")
		}
		resp, err := g.parse(ctx, ModelInput{Paths: in.Paths, Sources: in.Sources, StrictConformance: in.StrictConformance}, in.BaseModelHash, in.Keep)
		if err != nil {
			return nil, nil, err
		}
		var b strings.Builder
		fmt.Fprintf(&b, "model %s\n", resp.GetModelHash())
		for i, root := range resp.GetRoots() {
			fmt.Fprintf(&b, "document %d declares: %s\n", i+1, strings.Join(root.GetChildIds(), ", "))
		}
		errors := 0
		for _, d := range resp.GetDiagnostics() {
			if d.GetSeverity() == "error" {
				errors++
			}
		}
		fmt.Fprintf(&b, "%d diagnostics, %d errors\n", len(resp.GetDiagnostics()), errors)
		b.WriteString(diagnosticsText(resp.GetDiagnostics()))
		if len(resp.GetAffected()) > 0 {
			fmt.Fprintf(&b, "affected since %s: %s\n", in.BaseModelHash, strings.Join(resp.GetAffected(), ", "))
		}
		return answer(resp, model{}, b.String())
	})

	toolkit.AddTool(s, &mcp.Tool{
		Name: "symbol",
		Description: "Describe one element of a parsed model by qualified name or, with lookup, by a reported id (the GetSymbol RPC): its kind, metadata, children, " +
			"members (own, then inherited with the type each comes from; standard-library ones withheld unless asked for), " +
			"attributes with their declared values, static type facts, multiplicity and specializations. An unknown name answers with " +
			"`error` set rather than failing. The result is the SymbolResponse as protojson writes it.",
		Annotations: toolkit.ReadOnly("Describe symbol"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SymbolInput) (*mcp.CallToolResult, Result, error) {
		m, err := g.resolve(ctx, in.ModelInput)
		if err != nil {
			return nil, nil, err
		}
		lookup, err := lookupKind(in.Lookup)
		if err != nil {
			return nil, nil, err
		}
		resp, err := g.svc.GetSymbol(ctx, &pb.GetSymbolRequest{
			ModelHash: m.hash, SymbolId: in.SymbolID, IncludeLibraryMembers: in.IncludeLibraryMembers,
			ResolveName: in.ResolveName, Lookup: lookup, MemberOf: in.MemberOf,
			Properties: in.Properties, IncludeImplied: in.IncludeImplied, AllSupertypes: in.AllSupertypes,
		})
		if err != nil {
			return nil, nil, toolError(err)
		}
		return answer(resp, m, symbolText(resp))
	})

	toolkit.AddTool(s, &mcp.Tool{
		Name: "element_properties",
		Description: "Read the metamodel properties of one element of a parsed model by their KerML/SysML specification names — " +
			"inheritedFeature, connectorEnd, relatedFeature, directedFeature, isComposite, a feature's value… — as the model's API " +
			"element form (convert to api-json) spells them (the GetElementProperties RPC). The element is named by qualified name, by " +
			"the positional id of an unnamed member (Owner::@2) or by the id an earlier answer's element value carried, which walks the " +
			"model and into the standard library; empty properties reads every property the element carries. A property the metaclass " +
			"does not declare, or OpenSysML does not derive for the element, answers `unsupported` with the reason. An unknown element " +
			"answers with `error` set rather than failing. " +
			"includeImplied reads the model with its implied relationships included (KerML isImpliedIncluded), as convert's include-implied form writes it. " +
			"A document with a syntax error, one the element form cannot write, or one declaring an element an earlier document declares, " +
			"is left out and listed in `excludedDocuments`; only its own elements answer its error. The result is the GetElementPropertiesResponse as protojson writes it.",
		Annotations: toolkit.ReadOnly("Read element properties"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ElementPropertiesInput) (*mcp.CallToolResult, Result, error) {
		m, err := g.resolve(ctx, in.ModelInput)
		if err != nil {
			return nil, nil, err
		}
		lookup, err := lookupKind(in.Lookup)
		if err != nil {
			return nil, nil, err
		}
		resp, err := g.svc.GetElementProperties(ctx, &pb.GetElementPropertiesRequest{
			ModelHash: m.hash, ElementId: in.ElementID, Properties: in.Properties, Lookup: lookup,
			IncludeImplied: in.IncludeImplied,
		})
		if err != nil {
			return nil, nil, toolError(err)
		}
		return answer(resp, m, elementPropertiesText(resp))
	})

	toolkit.AddTool(s, &mcp.Tool{
		Name: "element_operation",
		Description: "Evaluate one operation the KerML/SysML metamodel declares on an element of a parsed model, by its specification " +
			"name — specializes, allSupertypes, inheritedMemberships, visibleMemberships, resolve, directionOf, redefines, " +
			"isSubactionUsage… — by the body the specification gives it, over the properties element_properties reads with the " +
			"implied relationships included (the " +
			"InvokeElementOperation RPC). Arguments are given by parameter name; an element argument is a qualified name or an id an " +
			"earlier answer carried. An operation the metaclass does not declare, arguments that do not fit its parameters, or an " +
			"evaluation OpenSysML has no faithful answer for (and why) answer `unsupported` in the result; an unknown element answers " +
			"with `error` set rather than failing. The result is the InvokeElementOperationResponse as protojson writes it.",
		Annotations: toolkit.ReadOnly("Evaluate an element operation"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ElementOperationInput) (*mcp.CallToolResult, Result, error) {
		m, err := g.resolve(ctx, in.ModelInput)
		if err != nil {
			return nil, nil, err
		}
		lookup, err := lookupKind(in.Lookup)
		if err != nil {
			return nil, nil, err
		}
		resp, err := g.svc.InvokeElementOperation(ctx, &pb.InvokeElementOperationRequest{
			ModelHash: m.hash, ElementId: in.ElementID, Operation: in.Operation, Arguments: operationArguments(in.Arguments),
			Lookup: lookup,
		})
		if err != nil {
			return nil, nil, toolError(err)
		}
		return answer(resp, m, elementOperationText(resp))
	})
}

func elementPropertiesText(resp *pb.GetElementPropertiesResponse) string {
	if resp.GetError() != "" {
		return errorText(resp.GetError())
	}
	var b strings.Builder
	element := resp.GetElement()
	fmt.Fprintf(&b, "%s %s (%s)\n", element.GetMetaclass(), element.GetQualifiedName(), element.GetId())
	for _, property := range resp.GetProperties() {
		if property.GetUnsupported() != "" {
			fmt.Fprintf(&b, "%s: unsupported: %s\n", property.GetName(), property.GetUnsupported())
			continue
		}
		values := make([]string, 0, len(property.GetValues()))
		for _, value := range property.GetValues() {
			values = append(values, elementPropertyValueText(value))
		}
		fmt.Fprintf(&b, "%s = %s\n", property.GetName(), strings.Join(values, ", "))
	}
	return b.String()
}

func elementPropertyValueText(value *pb.ElementPropertyValue) string {
	switch v := value.GetValue().(type) {
	case *pb.ElementPropertyValue_Element:
		if v.Element.GetQualifiedName() != "" {
			return v.Element.GetQualifiedName()
		}
		return v.Element.GetId()
	case *pb.ElementPropertyValue_StringValue:
		return strconv.Quote(v.StringValue)
	case *pb.ElementPropertyValue_BoolValue:
		return strconv.FormatBool(v.BoolValue)
	case *pb.ElementPropertyValue_IntValue:
		return strconv.FormatInt(v.IntValue, 10)
	case *pb.ElementPropertyValue_RealValue:
		return strconv.FormatFloat(v.RealValue, 'g', -1, 64)
	case *pb.ElementPropertyValue_Number:
		return v.Number
	}
	return "null"
}

func symbolText(resp *pb.SymbolResponse) string {
	if resp.GetError() != "" {
		return errorText(resp.GetError())
	}
	sym := resp.GetSymbol()
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", sym.GetKind(), sym.GetId())
	if meta := sym.GetMetadata(); len(meta) > 0 {
		keys := slices.Sorted(maps.Keys(meta))
		for i, k := range keys {
			keys[i] = k + "=" + meta[k]
		}
		fmt.Fprintf(&b, "metadata: %s\n", strings.Join(keys, ", "))
	}
	if ti := sym.GetTypeInfo(); ti != nil && ti.GetDeclared() != "" {
		fmt.Fprintf(&b, "type: %s", ti.GetDeclared())
		if resolved := cmp.Or(ti.GetResolvedQualifiedName(), ti.GetResolvedId()); resolved != "" && resolved != ti.GetDeclared() {
			fmt.Fprintf(&b, " (%s)", resolved)
		}
		b.WriteByte('\n')
	}
	for _, sp := range sym.GetSpecializations() {
		fmt.Fprintf(&b, "%s %s\n", sp.GetKind(), cmp.Or(sp.GetTargetQualifiedName(), sp.GetTargetId()))
	}
	for _, a := range sym.GetAttributes() {
		if a.GetValue() != nil {
			fmt.Fprintf(&b, "attribute %s = %s\n", a.GetName(), valueText(a.GetValue()))
		} else {
			fmt.Fprintf(&b, "attribute %s\n", a.GetName())
		}
	}
	if len(sym.GetChildIds()) > 0 {
		fmt.Fprintf(&b, "children: %s\n", strings.Join(sym.GetChildIds(), ", "))
	}
	for _, m := range sym.GetMembers() {
		if m.GetInherited() {
			fmt.Fprintf(&b, "inherited %s %s from %s\n", m.GetKind(), m.GetId(), m.GetInheritedFrom())
		}
	}
	if n := sym.GetWithheldLibraryAttributes(); n > 0 {
		fmt.Fprintf(&b, "%d library-inherited attributes withheld\n", n)
	}
	if n := sym.GetWithheldLibraryMembers(); n > 0 {
		fmt.Fprintf(&b, "%d library-inherited members withheld\n", n)
	}
	return b.String()
}
