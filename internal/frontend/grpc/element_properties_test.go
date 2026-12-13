package grpc

import (
	"context"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// elementPropertiesModel has a specialization with inherited features, a
// conjugated port, two unnamed connectors (chained and plain ends) and a
// bound expression.
const elementPropertiesModel = `
package EP {
    port def CmdPort {
        out attribute cmd : ScalarValues::Integer;
        in attribute ack : ScalarValues::Boolean;
    }
    part def Unit { port p : CmdPort; port q : ~CmdPort; }
    part def Pair :> Unit {
        part u1 : Unit;
        part u2 : Unit;
        connect u1.p to u2.q;
        connect u1 to u2;
        attribute x : ScalarValues::Real = 2.0 + 1.0;
    }
}
`

type elementPropertiesReader struct {
	// implied has every read include the implied relationships (include_implied).
	implied bool
	t       *testing.T
	srv     *Service
	hash    string
}

func parseForElementProperties(t *testing.T, content string) *elementPropertiesReader {
	t.Helper()
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	for _, d := range parsed.Diagnostics {
		if d.Severity == "error" {
			t.Fatalf("unexpected diagnostic: %s", d.Message)
		}
	}
	return &elementPropertiesReader{t: t, srv: srv, hash: parsed.ModelHash}
}

// parseForElementPropertiesWithErrors parses a model whose validation errors
// are the point: a reference the model does not resolve.
func parseForElementPropertiesWithErrors(t *testing.T, content string) *elementPropertiesReader {
	t.Helper()
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: content},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	return &elementPropertiesReader{t: t, srv: srv, hash: parsed.ModelHash}
}

func (r *elementPropertiesReader) read(element string, properties ...string) *pb.GetElementPropertiesResponse {
	r.t.Helper()
	resp, err := r.srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
		ModelHash: r.hash, ElementId: element, Properties: properties, IncludeImplied: r.implied,
	})
	if err != nil {
		r.t.Fatalf("GetElementProperties(%s, %v): %v", element, properties, err)
	}
	return resp
}

func (r *elementPropertiesReader) property(element, name string) *pb.ElementProperty {
	r.t.Helper()
	resp := r.read(element, name)
	if resp.Error != "" {
		r.t.Fatalf("GetElementProperties(%s, %s): %s", element, name, resp.Error)
	}
	if len(resp.Properties) != 1 || resp.Properties[0].Name != name {
		r.t.Fatalf("GetElementProperties(%s, %s) answered %v", element, name, resp.Properties)
	}
	return resp.Properties[0]
}

func elementNames(values []*pb.ElementPropertyValue) []string {
	var names []string
	for _, value := range values {
		if element := value.GetElement(); element != nil {
			names = append(names, element.QualifiedName)
		}
	}
	return names
}

func containsAll(have []string, want ...string) bool {
	for _, w := range want {
		found := false
		for _, h := range have {
			if h == w {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func TestElementPropertiesReadsDerivedPropertiesBySpecName(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, elementPropertiesModel)

	inherited := r.property("EP::Pair", "inheritedFeature")
	if inherited.DefiningClass != "Type" || !inherited.Many || !inherited.Derived || inherited.Unsupported != "" {
		t.Errorf("inheritedFeature declared as %+v", inherited)
	}
	names := elementNames(inherited.Values)
	if !containsAll(names, "EP::Unit::p", "EP::Unit::q") {
		t.Errorf("EP::Pair.inheritedFeature = %v, want EP::Unit::p and EP::Unit::q among them", names)
	}
	library := false
	for _, value := range inherited.Values {
		if element := value.GetElement(); element != nil && strings.HasPrefix(element.QualifiedName, "Parts::") {
			library = true
		}
	}
	if !library {
		t.Errorf("EP::Pair.inheritedFeature names no Parts:: library feature: %v", names)
	}

	direction := r.property("EP::CmdPort::cmd", "direction")
	if len(direction.Values) != 1 || direction.Values[0].GetStringValue() != "out" || direction.Many {
		t.Errorf("EP::CmdPort::cmd.direction = %v", direction.Values)
	}
	composite := r.property("EP::Pair::u1", "isComposite")
	if len(composite.Values) != 1 || !composite.Values[0].GetBoolValue() {
		t.Errorf("EP::Pair::u1.isComposite = %v", composite.Values)
	}

	var valuation string
	for _, rel := range r.property("EP::Pair::x", "ownedRelationship").Values {
		if rel.GetElement().GetMetaclass() == "FeatureValue" {
			valuation = rel.GetElement().GetId()
		}
	}
	if valuation == "" {
		t.Fatalf("EP::Pair::x owns no FeatureValue")
	}
	value := r.property(valuation, "value")
	if len(value.Values) != 1 || value.Values[0].GetElement().GetMetaclass() != "OperatorExpression" {
		t.Fatalf("%s.value = %v", valuation, value.Values)
	}
	expression := value.Values[0].GetElement().GetId()
	if operator := r.property(expression, "operator"); len(operator.Values) != 1 || operator.Values[0].GetStringValue() != "+" {
		t.Errorf("%s.operator = %v", expression, operator.Values)
	}
}

func TestElementPropertiesAddressesUnnamedElementsByPositionAndFormID(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, elementPropertiesModel)
	everything := r.read("EP::Pair")
	if everything.Error != "" || everything.Element.GetMetaclass() != "PartDefinition" || everything.Element.GetQualifiedName() != "EP::Pair" {
		t.Fatalf("EP::Pair = %v (%s)", everything.Element, everything.Error)
	}
	if len(everything.Properties) < 10 {
		t.Errorf("an unselected read answers %d properties, want the element's whole form", len(everything.Properties))
	}
	var connectors []*pb.ElementRef
	for _, property := range everything.Properties {
		if property.Name != "ownedMember" {
			continue
		}
		for _, value := range property.Values {
			if value.GetElement().GetMetaclass() == "ConnectionUsage" {
				connectors = append(connectors, value.GetElement())
			}
		}
	}
	if len(connectors) != 2 {
		t.Fatalf("EP::Pair.ownedMember lists %d connectors, want 2", len(connectors))
	}
	chained, plain := connectors[0], connectors[1]
	if chained.QualifiedName != "" {
		t.Errorf("an unnamed connector is named %q", chained.QualifiedName)
	}
	ends := r.property(chained.Id, "connectorEnd")
	if len(ends.Values) != 2 {
		t.Fatalf("connectorEnd = %v", ends.Values)
	}
	end := ends.Values[0].GetElement().GetId()
	subsetting := r.property(end, "ownedReferenceSubsetting")
	if len(subsetting.Values) != 1 || subsetting.Values[0].GetElement().GetMetaclass() != "ReferenceSubsetting" {
		t.Fatalf("%s.ownedReferenceSubsetting = %v", end, subsetting.Values)
	}
	chain := r.property(subsetting.Values[0].GetElement().GetId(), "referencedFeature")
	if len(chain.Values) != 1 {
		t.Fatalf("referencedFeature = %v", chain.Values)
	}
	if segments := elementNames(r.property(chain.Values[0].GetElement().GetId(), "chainingFeature").Values); !containsAll(segments, "EP::Pair::u1", "EP::Unit::p") {
		t.Errorf("chainingFeature = %v, want EP::Pair::u1 then EP::Unit::p", segments)
	}
	related := r.property(plain.Id, "relatedFeature")
	if names := elementNames(related.Values); !containsAll(names, "EP::Pair::u1", "EP::Pair::u2") {
		t.Errorf("relatedFeature = %v, want EP::Pair::u1 and EP::Pair::u2", names)
	}
	if source := elementNames(r.property(plain.Id, "sourceFeature").Values); len(source) != 1 || source[0] != "EP::Pair::u1" {
		t.Errorf("sourceFeature = %v", source)
	}
	byPosition := r.read("EP::Pair::@3", "connectorEnd")
	if byPosition.Error != "" || byPosition.Element.GetId() != plain.Id {
		t.Errorf("the positional id answers %v (%s), want %s", byPosition.Element, byPosition.Error, plain.Id)
	}
}

// A library element a value references is readable by the id the value
// carries, and by its qualified name; what it answers is followable in turn.
func TestElementPropertiesFollowsReferencesIntoTheStandardLibrary(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, elementPropertiesModel)
	inherited := r.property("EP::Pair", "inheritedFeature")
	var ports *pb.ElementRef
	for _, value := range inherited.Values {
		if element := value.GetElement(); element != nil && element.QualifiedName == "Parts::Part::ownedPorts" {
			ports = element
		}
	}
	if ports == nil {
		t.Fatalf("EP::Pair.inheritedFeature names no Parts::Part::ownedPorts: %v", elementNames(inherited.Values))
	}
	byID := r.read(ports.Id, "owner", "type", "isAbstract")
	if byID.Error != "" {
		t.Fatalf("GetElementProperties(%s): %s", ports.Id, byID.Error)
	}
	if byID.Element.QualifiedName != "Parts::Part::ownedPorts" || byID.Element.Metaclass != "PortUsage" || byID.Element.Id != ports.Id {
		t.Errorf("library element read by id = %+v", byID.Element)
	}
	owner := byID.Properties[0]
	if len(owner.Values) != 1 || owner.Values[0].GetElement().GetQualifiedName() != "Parts::Part" {
		t.Errorf("Parts::Part::ownedPorts.owner = %+v", owner)
	}
	typed := byID.Properties[1]
	if len(typed.Values) != 1 || typed.Values[0].GetElement().GetQualifiedName() != "Ports::Port" {
		t.Errorf("Parts::Part::ownedPorts.type = %+v", typed)
	}
	if abstract := byID.Properties[2]; abstract.Unsupported != "" || len(abstract.Values) != 1 || !abstract.Values[0].GetBoolValue() {
		t.Errorf("Parts::Part::ownedPorts.isAbstract = %+v", abstract)
	}

	acrossDocuments := r.read(typed.Values[0].GetElement().Id, "name", "isAbstract")
	if acrossDocuments.Error != "" || acrossDocuments.Element.QualifiedName != "Ports::Port" ||
		acrossDocuments.Properties[0].Values[0].GetStringValue() != "Port" || !acrossDocuments.Properties[1].Values[0].GetBoolValue() {
		t.Errorf("a reference into another library document answers %+v", acrossDocuments)
	}
	byName := r.read("Parts::Part", "ownedFeature")
	if byName.Error != "" || byName.Element.Id != owner.Values[0].GetElement().Id || !containsAll(elementNames(byName.Properties[0].Values), "Parts::Part::ownedPorts") {
		t.Errorf("a library element read by qualified name answers %+v", byName)
	}
	if unknown := r.read("Parts::Nowhere", "name"); unknown.Error == "" || !strings.Contains(unknown.Error, "element not found") {
		t.Errorf("an unknown library name answers %v", unknown)
	}
}

func TestElementPropertiesReportsWhyAPropertyHasNoAnswer(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, elementPropertiesModel)

	undeclared := r.property("EP::Pair", "connectorEnd")
	if undeclared.DefiningClass != "" || !strings.Contains(undeclared.Unsupported, "PartDefinition declares no property connectorEnd") {
		t.Errorf("an undeclared property answers %+v", undeclared)
	}
	empty := r.property("EP::Pair", "ownedSubclassification")
	if empty.DefiningClass != "Classifier" || empty.Unsupported != "" || len(empty.Values) != 1 {
		t.Errorf("EP::Pair.ownedSubclassification = %+v", empty)
	}
	none := r.property("EP::Unit", "ownedSubclassification")
	if none.Unsupported != "" || len(none.Values) != 0 {
		t.Errorf("EP::Unit.ownedSubclassification = %+v, want declared and empty", none)
	}
	importing := parseForElementProperties(t, "package Q { private import ScalarValues::*; filter 1 + 1 == 2; part def A; }")
	perElement := importing.property("Q", "membership")
	if len(perElement.Values) != 0 || !strings.Contains(perElement.Unsupported, "Namespace::membership is not derived for this element") {
		t.Errorf("a property the evaluator could not derive for one element answers %+v", perElement)
	}
	if derived := importing.property("Q::A", "membership"); derived.Unsupported != "" || len(derived.Values) == 0 {
		t.Errorf("Q::A.membership = %+v, want derived", derived)
	}
	if typed := r.property("EP::CmdPort::cmd", "inheritedFeature"); typed.Unsupported != "" ||
		!containsAll(elementNames(typed.Values), "Base::DataValue::self") {
		t.Errorf("EP::CmdPort::cmd.inheritedFeature = %+v, want the features of its library type", typed)
	}
	if inherited := r.property("EP::Pair", "inheritedFeature"); inherited.Unsupported != "" || len(inherited.Values) == 0 {
		t.Errorf("EP::Pair.inheritedFeature = %+v, want derived", inherited)
	}
	cmdInherited := r.property("EP::CmdPort::cmd", "inheritedFeature")
	if cmdInherited.Unsupported != "" || len(cmdInherited.Values) == 0 {
		t.Errorf("EP::CmdPort::cmd.inheritedFeature = %+v, want the features its library type inherits", cmdInherited)
	}
	unresolved := parseForElementPropertiesWithErrors(t, "package EU { part def Lone { part broken : Missing; } }")
	brokenType := unresolved.property("EU::Lone::broken", "type")
	if len(brokenType.Values) != 0 || !strings.Contains(brokenType.Unsupported, "Feature::type is not derived for this element") {
		t.Errorf("a property the evaluator could not derive for one element answers %+v", brokenType)
	}
	omitted := r.property("EP::Pair", "ownedDisjoining")
	if omitted.Unsupported != "" && !strings.Contains(omitted.Unsupported, "not derived by OpenSysML") {
		t.Errorf("an omitted property answers %+v", omitted)
	}

	missing := r.read("EP::Nowhere", "name")
	if missing.Error == "" || !strings.Contains(missing.Error, "element not found") {
		t.Errorf("a missing element answers %v", missing)
	}
	if _, err := r.srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{ModelHash: r.hash}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("an empty element_id: %v", err)
	}
	if _, err := r.srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{ModelHash: "nope", ElementId: "EP"}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("an unknown model: %v", err)
	}
}

func TestElementPropertiesRefusesUnreadableNotation(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: "package Broken { part def A { ; }"},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	resp, err := srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{ModelHash: parsed.ModelHash, ElementId: "Broken"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Error == "" {
		t.Errorf("a model the parser could not read whole answers %v", resp.Properties)
	}
}

func TestElementPropertiesCapabilityIsAdvertised(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	info, err := srv.GetServerInfo(context.Background(), &pb.ServerInfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, capability := range info.Capabilities {
		if capability == CapabilityElementProperties {
			found = true
		}
	}
	if !found {
		t.Errorf("capabilities %v lack %q", info.Capabilities, CapabilityElementProperties)
	}
}

// libraryMembersModel inherits, through Parts::Part, library members no name
// catalogues: documentation, invariants and connectors of Occurrences::Occurrence,
// the declared range of Parts::parts.
const libraryMembersModel = `
package P {
    part def Unit;
    part def V { part x : Unit; }
    part a : V;
}
`

// Every id an answer carries is accepted back: each inherited membership of
// P::a reads, and its memberElement reads, the unnamed library members included.
func TestElementPropertiesReadsBackEveryIdAnAnswerCarries(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, libraryMembersModel)
	memberships := r.property("P::a", "inheritedMembership")
	unnamedMembers := 0
	for _, value := range memberships.Values {
		membership := value.GetElement()
		read := r.read(membership.Id, "memberElement")
		if read.Error != "" {
			t.Errorf("inheritedMembership %s (%s) does not read back: %s", membership.Id, membership.Metaclass, read.Error)
			continue
		}
		if read.Element.Id != membership.Id || read.Element.Metaclass != membership.Metaclass {
			t.Errorf("inheritedMembership %s reads back as %+v", membership.Id, read.Element)
		}
		members := read.Properties[0].Values
		if len(members) != 1 || members[0].GetElement() == nil {
			t.Errorf("%s.memberElement = %+v", membership.Id, read.Properties[0])
			continue
		}
		member := r.read(members[0].GetElement().Id, "owner")
		if member.Error != "" {
			t.Errorf("memberElement %s of %s does not read back: %s", members[0].GetElement().Id, membership.Id, member.Error)
			continue
		}
		if member.Element.QualifiedName == "" {
			unnamedMembers++
		}
	}
	if unnamedMembers < 18 {
		t.Errorf("P::a inherits %d memberships of unnamed library members, want the Pilot's 18 features and more", unnamedMembers)
	}
	for _, value := range r.property("P::a", "inheritedFeature").Values {
		feature := value.GetElement()
		if read := r.read(feature.Id, "name"); read.Error != "" {
			t.Errorf("inheritedFeature %s (%s) does not read back: %s", feature.Id, feature.Metaclass, read.Error)
		}
	}
}

// flowEndsModel declares a flow and a message whose ends and payload the `of`,
// `from` and `to` clauses state without declaring features for them.
const flowEndsModel = `package P {
	item def Sig;
	part def Tank { out item fuelOut : Sig; }
	part def Engine { in item fuelIn : Sig; }
	part def V {
		part tank : Tank;
		part engine : Engine;
		flow f1 of Sig from tank.fuelOut to engine.fuelIn;
		message msg of Sig from tank to engine;
	}
}`

func TestElementPropertiesAnswerFlowAndMessageEnds(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, flowEndsModel)
	metaclasses := func(property *pb.ElementProperty) []string {
		var out []string
		for _, value := range property.Values {
			element := value.GetElement()
			if element.Id == "" {
				t.Errorf("%s lists an element without an id: %+v", property.Name, element)
			}
			out = append(out, element.Metaclass)
		}
		return out
	}
	for _, tc := range []struct {
		element, property string
		want              []string
	}{
		{"P::V::f1", "ownedFeature", []string{"PayloadFeature", "FlowEnd", "FlowEnd"}},
		{"P::V::f1", "connectorEnd", []string{"FlowEnd", "FlowEnd"}},
		{"P::V::f1", "flowEnd", []string{"FlowEnd", "FlowEnd"}},
		// A flow end references the occurrence its name's prefix reaches; its flow
		// feature redefines the item the last segment names.
		{"P::V::f1", "relatedFeature", []string{"PartUsage", "PartUsage"}},
		{"P::V::f1", "sourceFeature", []string{"PartUsage"}},
		{"P::V::f1", "targetFeature", []string{"PartUsage"}},
		{"P::V::msg", "ownedFeature", []string{"PayloadFeature", "EventOccurrenceUsage", "EventOccurrenceUsage"}},
		// A message's event ends are parameters, not ends: its connector ends stay
		// the library's source and target (SysML.xtext MessageEventMember).
		{"P::V::msg", "connectorEnd", []string{"OccurrenceUsage", "OccurrenceUsage"}},
	} {
		property := r.property(tc.element, tc.property)
		if property.Unsupported != "" {
			t.Errorf("%s.%s: %s", tc.element, tc.property, property.Unsupported)
			continue
		}
		if got := metaclasses(property); !slices.Equal(got, tc.want) {
			t.Errorf("%s.%s = %v, want %v", tc.element, tc.property, got, tc.want)
		}
	}
	for _, value := range r.property("P::V::f1", "connectorEnd").Values {
		end := value.GetElement()
		read := r.read(end.Id, "isEnd", "owner")
		if read.Error != "" {
			t.Errorf("flow end %s does not read back: %s", end.Id, read.Error)
			continue
		}
		if isEnd := read.Properties[0].Values; len(isEnd) != 1 || !isEnd[0].GetBoolValue() {
			t.Errorf("%s.isEnd = %+v, want true", end.Id, read.Properties[0])
		}
		if owner := read.Properties[1].Values; len(owner) != 1 || owner[0].GetElement().GetQualifiedName() != "P::V::f1" {
			t.Errorf("%s.owner = %+v, want P::V::f1", end.Id, read.Properties[1])
		}
	}
}

// A feature has its own types and those of the features it subsets or redefines
// (KerML 1.1 §8.3.3.3.4 deriveFeatureType), read directly and as a member of a usage.
func TestElementPropertiesFeatureTypeJoinsOwnedAndInheritedTypings(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package P {
	part def T;
	part def V;
	part def W :> T;
	part def Owner {
		part q : T;
		part pBoth : V :> q;
		part pSub :> q;
		part pSpecific : W :> q;
		part inner { part leaf : W; }
		ref part pRef : V ::> q;
		part pChain : V :> inner.leaf;
	}
	part def SubOwner :> Owner {
		part pRedefining : V :>> q;
	}
	part owner : Owner;
	part subOwner : SubOwner;
}`)
	for _, tc := range []struct {
		element string
		want    []string
	}{
		{"P::Owner::pBoth", []string{"P::V", "P::T"}},
		{"P::Owner::pSub", []string{"P::T"}},
		{"P::Owner::pSpecific", []string{"P::W"}},
		{"P::Owner::pRef", []string{"P::V", "P::T"}},
		{"P::Owner::pChain", []string{"P::V", "P::W"}},
		{"P::SubOwner::pRedefining", []string{"P::V", "P::T"}},
	} {
		if got := elementNames(r.property(tc.element, "type").Values); !slices.Equal(got, tc.want) {
			t.Errorf("%s type = %v; want %v", tc.element, got, tc.want)
		}
		if got := elementNames(r.property(tc.element, "partDefinition").Values); !slices.Equal(got, tc.want) {
			t.Errorf("%s partDefinition = %v; want %v", tc.element, got, tc.want)
		}
	}
	for _, through := range []string{"P::owner", "P::subOwner"} {
		if features := elementNames(r.property(through, "feature").Values); !containsAll(features, "P::Owner::pBoth") {
			t.Errorf("%s feature = %v; want P::Owner::pBoth among them", through, features)
		}
	}
}
