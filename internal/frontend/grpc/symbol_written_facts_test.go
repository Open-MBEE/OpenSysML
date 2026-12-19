package grpc

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

const writtenFactsModel = `package P {
	private import ScalarValues::*;
	doc /* package doc */
	comment /* package comment */
	comment aboutD about D /* about D */
	rep inOCL language "ocl" /* self.x > 0 */
	metadata def M;
	part def <PD> D {
		doc locale "en_US" /* def doc */
		comment c1 /* def comment */
		attribute plain : Integer;
		attribute bound : Integer = 1;
		attribute dflt : Integer default 2;
		attribute init : Integer := 3;
		ref part r : D;
		part p : D;
	}
	individual part def Ind :> D;
	individual part ind : Ind;
	connection def C { end part a : D; end part b : D; }
	metadata m : M about D, C;
	part def Sub :> D;
	part def SubSub :> Sub;
	state def S { state s1; }
	part def Holder { exhibit state e : S; state u : S; }
	action def A { first start then done; }
}`

func symbolOf(t *testing.T, r *elementPropertiesReader, req *pb.GetSymbolRequest) *pb.SymbolInfo {
	t.Helper()
	req.ModelHash = r.hash
	resp, err := r.srv.GetSymbol(context.Background(), req)
	if err != nil {
		t.Fatalf("GetSymbol(%s): %v", req.SymbolId, err)
	}
	if resp.Error != "" || resp.Symbol == nil {
		t.Fatalf("GetSymbol(%s): error %q", req.SymbolId, resp.Error)
	}
	return resp.Symbol
}

func TestSymbolReportsWhatTheDeclarationWrites(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, writtenFactsModel)
	read := func(id string) *pb.SymbolInfo { return symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: id}) }

	d := read("P::D")
	if d.ShortName != "PD" || d.OwnerId != "P" || d.Metaclass != "PartDefinition" {
		t.Errorf("P::D short name, owner, metaclass = %q, %q, %q", d.ShortName, d.OwnerId, d.Metaclass)
	}
	if d.IsIndividual == nil || *d.IsIndividual || d.IsComposite != nil || d.IsEnd != nil || d.Value != nil {
		t.Errorf("P::D flags = individual %v composite %v end %v value %v", d.IsIndividual, d.IsComposite, d.IsEnd, d.Value)
	}
	if len(d.Documentation) != 1 || d.Documentation[0].Body != "def doc " || d.Documentation[0].Locale != "en_US" {
		t.Errorf("P::D documentation = %v", d.Documentation)
	}
	if len(d.Comments) != 1 || d.Comments[0].Body != "def comment " || d.Comments[0].Id != "P::D::c1" {
		t.Errorf("P::D comments = %v", d.Comments)
	}
	if d.Annotating || d.AllSupertypes != nil || d.Properties != nil {
		t.Errorf("P::D reports annotating %v, supertypes %v, properties %v unasked", d.Annotating, d.AllSupertypes, d.Properties)
	}

	p := read("P")
	if len(p.Comments) != 1 || p.Comments[0].Body != "package comment " {
		t.Errorf("P comments = %v, want the body comment and not the one about D", p.Comments)
	}
	if len(p.TextualRepresentations) != 1 || p.TextualRepresentations[0].Language != "ocl" || p.TextualRepresentations[0].Body != "self.x > 0 " {
		t.Errorf("P textual representations = %v", p.TextualRepresentations)
	}
	if p.OwnerId != "" || p.IsIndividual != nil {
		t.Errorf("P owner %q, individual %v", p.OwnerId, p.IsIndividual)
	}

	if about := read("P::aboutD"); !about.Annotating || !slices.Equal(about.AnnotatedElementIds, []string{"P::D"}) {
		t.Errorf("P::aboutD annotates %v (annotating %v)", about.AnnotatedElementIds, about.Annotating)
	}
	if c1 := read("P::D::c1"); !slices.Equal(c1.AnnotatedElementIds, []string{"P::D"}) {
		t.Errorf("P::D::c1 annotates %v", c1.AnnotatedElementIds)
	}
	if m := read("P::m"); !slices.Equal(m.AnnotatedElementIds, []string{"P::D", "P::C"}) {
		t.Errorf("P::m annotates %v", m.AnnotatedElementIds)
	}

	for id, want := range map[string]*pb.FeatureValueInfo{
		"P::D::plain": nil,
		"P::D::bound": {},
		"P::D::dflt":  {IsDefault: true},
		"P::D::init":  {IsInitial: true},
	} {
		got := read(id).Value
		if (got == nil) != (want == nil) || got != nil && (got.IsDefault != want.IsDefault || got.IsInitial != want.IsInitial) {
			t.Errorf("%s value = %v, want %v", id, got, want)
		}
		if got != nil {
			if expr := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: got.ExpressionId, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID}); expr.OwnerId != id {
				t.Errorf("%s value expression %s is owned by %q", id, got.ExpressionId, expr.OwnerId)
			}
		}
	}

	flag := func(b *bool) string {
		switch {
		case b == nil:
			return "unset"
		case *b:
			return "true"
		}
		return "false"
	}
	for id, want := range map[string][4]string{
		// individual, composite, reference, end
		"P::D::r": {"false", "false", "true", "false"},
		"P::D::p": {"false", "true", "false", "false"},
		// A usage a package owns has no owning type, so it is referential.
		"P::ind":     {"true", "false", "true", "false"},
		"P::Ind":     {"true", "unset", "unset", "unset"},
		"P::C::a":    {"false", "false", "true", "true"},
		"P::D::dflt": {"unset", "false", "true", "false"},
	} {
		s := read(id)
		if got := [4]string{flag(s.IsIndividual), flag(s.IsComposite), flag(s.IsReference), flag(s.IsEnd)}; got != want {
			t.Errorf("%s individual, composite, reference, end = %v, want %v", id, got, want)
		}
	}

	if e, u := read("P::Holder::e"), read("P::Holder::u"); e.Metaclass != "ExhibitStateUsage" || u.Metaclass != "StateUsage" {
		t.Errorf("metaclass of an exhibited state %q and a state usage %q", e.Metaclass, u.Metaclass)
	}
}

// What Symbol reports as written is what GetElementProperties derives, for every element a walk of child_ids reaches.
func TestSymbolWrittenFactsAgreeWithElementProperties(t *testing.T) {
	t.Parallel()
	seen, compared := compareWrittenFacts(t, parseForElementProperties(t, writtenFactsModel), "P")
	if seen < 40 || compared < 150 {
		t.Errorf("walk reached %d elements and compared %d facts, want the whole model", seen, compared)
	}
}

// A `first x;` marker is the Membership of the member it names (SysML.xtext InitialNodeMember), here the
// inherited Actions::Action::start, which its body owns directly, so with no owner; `first x then y;` is a SuccessionAsUsage.
func TestSymbolReadsAStartMarkerAsElementPropertiesDoes(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package F1 {
	action def Descend { first start; action burn; first start then burn; then action coast; }
}`)
	if seen, compared := compareWrittenFacts(t, r, "F1"); seen < 6 || compared < 15 {
		t.Errorf("walk reached %d elements and compared %d facts, want the whole model", seen, compared)
	}
	for id, owner := range map[string]string{"F1::Descend::@0": "F1::Descend"} {
		s := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: id, Properties: []string{"owner", "owningRelatedElement", "memberElement"}})
		if s.Kind != "relationship" || s.Metaclass != "Membership" || s.OwnerId != "" {
			t.Errorf("%s: kind %q, metaclass %q with owner %q, want a relationship that is a Membership without an owner", id, s.Kind, s.Metaclass, s.OwnerId)
		}
		if stated := s.Properties[0].Values; len(stated) != 0 {
			t.Errorf("%s: owner = %v, want none without an owningRelationship", id, stated)
		}
		if s.IsIndividual != nil || s.IsComposite != nil || s.IsReference != nil || s.IsEnd != nil {
			t.Errorf("%s: a Membership reports feature flags: %v", id, s)
		}
		if member := s.Properties[2].Values; len(member) != 1 || member[0].GetElement().GetQualifiedName() != "Actions::Action::start" {
			t.Errorf("%s: memberElement = %v, want Actions::Action::start", id, member)
		}
		if related := s.Properties[1].Values; len(related) != 1 || related[0].GetElement().GetQualifiedName() != owner {
			t.Errorf("%s: owningRelatedElement = %v, want %s", id, related, owner)
		}
	}
	descend := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "F1::Descend"})
	successions := 0
	if len(descend.Attributes) != 0 {
		t.Errorf("Descend lists attributes %v, want none: a start marker is no attribute", descend.Attributes)
	}
	for _, member := range descend.Members {
		if member.Id == "F1::Descend::@0" && member.Kind != "relationship" {
			t.Errorf("Descend lists its start marker as %q, want relationship", member.Kind)
		}
		if member.Kind != "successionAsUsage" {
			continue
		}
		successions++
		if s := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: member.Id}); s.Metaclass != "SuccessionAsUsage" || s.OwnerId != "F1::Descend" {
			t.Errorf("%s: metaclass %q owned by %q, want a SuccessionAsUsage owned by F1::Descend", member.Id, s.Metaclass, s.OwnerId)
		}
	}
	if successions != 2 {
		t.Errorf("Descend lists %d successions, want 2", successions)
	}
}

// compareWrittenFacts walks root's children, checking each Symbol's written facts against the element
// properties read of the same id; it returns the elements reached and the facts compared.
func compareWrittenFacts(t *testing.T, r *elementPropertiesReader, root string) (seen, compared int) {
	t.Helper()
	names := []string{"owner", "shortName", "isIndividual", "isComposite", "isReference", "isEnd"}
	flag := func(b *bool) string {
		if b == nil {
			return ""
		}
		return strconv.FormatBool(*b)
	}
	var walk func(id string)
	walk = func(id string) {
		s := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: id, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID, Properties: names})
		seen++
		resp, err := r.srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
			ModelHash: r.hash, ElementId: id, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID, Properties: names})
		if err != nil {
			t.Fatalf("GetElementProperties(%s): %v", id, err)
		}
		if resp.Error == "" {
			if resp.Element.Metaclass != s.Metaclass {
				t.Errorf("%s: Symbol metaclass %q, element properties %q", id, s.Metaclass, resp.Element.Metaclass)
			}
			written := []string{s.OwnerId, s.ShortName, flag(s.IsIndividual), flag(s.IsComposite), flag(s.IsReference), flag(s.IsEnd)}
			for i, property := range resp.Properties {
				if property.String() != s.Properties[i].String() {
					t.Errorf("%s: Symbol derives %v, element properties %v", id, s.Properties[i], property)
				}
				if property.Unsupported != "" {
					if written[i] != "" {
						t.Errorf("%s: Symbol writes %s = %q, which its metaclass %s does not declare", id, property.Name, written[i], resp.Element.Metaclass)
					}
					continue
				}
				derived := ""
				if len(property.Values) == 1 {
					value := property.Values[0]
					switch {
					case value.GetElement() != nil:
						derived = value.GetElement().GetId()
						// The two answers may spell one element differently, so compare the ids both resolve to.
						if written[i] != "" {
							written[i] = symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: written[i], Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID}).Id
							derived = symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: derived, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID}).Id
						}
					case property.Name == "shortName":
						derived = value.GetStringValue()
					default:
						derived = strconv.FormatBool(value.GetBoolValue())
					}
				}
				if property.Name == "owner" && id == root && written[i] == "" {
					// The document's root namespace owns P, an element Symbol does not read.
					continue
				}
				compared++
				if written[i] != derived {
					t.Errorf("%s: Symbol writes %s = %q, element properties derive %q", id, property.Name, written[i], derived)
				}
			}
		}
		for _, child := range s.ChildIds {
			walk(child)
		}
	}
	walk(root)
	return seen, compared
}

func TestSymbolDerivesOnlyWhatTheRequestNames(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, writtenFactsModel)
	a := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "P::A", Properties: []string{"ownedMember"}})
	if len(a.Properties) != 1 || len(a.Properties[0].Values) != 1 {
		t.Fatalf("P::A ownedMember = %v", a.Properties)
	}
	if derived := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "P::D::c1", Properties: []string{"body"}}).Properties[0]; derived.Values[0].GetStringValue() != "def comment " {
		t.Errorf("the derived body %v is not the one comments reports", derived)
	}
	// The unnamed succession is addressed by the id the derived read reports.
	succession := a.Properties[0].Values[0].GetElement()
	s := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: succession.Id, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID,
		Properties: []string{"sourceFeature", "targetFeature", "relatedFeature", "noSuchProperty"}})
	if len(s.Properties) != 4 {
		t.Fatalf("succession properties = %v", s.Properties)
	}
	want, err := r.srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{ModelHash: r.hash, ElementId: succession.Id,
		Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID, Properties: []string{"sourceFeature", "targetFeature", "relatedFeature", "noSuchProperty"}})
	if err != nil || want.Error != "" {
		t.Fatalf("GetElementProperties: %v %q", err, want.GetError())
	}
	for i, property := range s.Properties {
		if property.String() != want.Properties[i].String() {
			t.Errorf("property %s = %v, GetElementProperties answers %v", property.Name, property, want.Properties[i])
		}
	}
	if len(s.Properties[0].Values) != 1 || s.Properties[3].Unsupported == "" {
		t.Errorf("sourceFeature %v, noSuchProperty %v", s.Properties[0], s.Properties[3])
	}

	sub := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "P::SubSub", AllSupertypes: true})
	var supers []string
	for _, super := range sub.AllSupertypes {
		supers = append(supers, super.Id)
	}
	if len(supers) < 3 || supers[0] != "P::Sub" || supers[1] != "P::D" || !slices.Contains(supers, "Parts::Part") {
		t.Errorf("P::SubSub all supertypes = %v", supers)
	}

	if _, err := r.srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: r.hash, SymbolId: "P::A", Properties: []string{" "}}); err == nil {
		t.Error("an empty property name is accepted")
	}
	lib := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "Parts::Part", Properties: []string{"isAbstract"}})
	if len(lib.Properties) != 1 || lib.Properties[0].Unsupported != "" || len(lib.Properties[0].Values) != 1 {
		t.Errorf("a library element's isAbstract = %v", lib.Properties)
	}
}

func TestSymbolWithholdsTheNewFactsWithoutTheirCapabilities(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, writtenFactsModel)
	old, err := NewServiceWithUnavailableCapabilitiesForTesting(10, "test", []string{CapabilitySymbolWrittenFacts, CapabilitySymbolDerivedReads})
	if err != nil {
		t.Fatal(err)
	}
	old.cache = r.srv.cache
	resp, err := old.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: r.hash, SymbolId: "P::D::dflt", Properties: []string{"owner"}, AllSupertypes: true})
	if err != nil || resp.Error != "" {
		t.Fatalf("GetSymbol: %v %q", err, resp.GetError())
	}
	s := resp.Symbol
	if s.ShortName != "" || s.OwnerId != "" || s.Metaclass != "" || s.IsComposite != nil || s.Value != nil || s.Properties != nil || s.AllSupertypes != nil {
		t.Errorf("a service without the capabilities reports %v", s)
	}
}

const expressionReadModel = `package E {
	private import ScalarValues::*;
	part def Engine { attribute power : Integer; }
	part def V {
		attribute a : Integer = 2;
		attribute sum : Integer = a + 3;
		part engine : Engine = new Engine(power = 5);
	}
	action def Act { in x : Integer; }
	action def Run { action step : Act { in x = 7; } }
}`

// TestSymbolReachesExpressionStructureByNamedReads walks a value's expression tree with Symbol
// alone: value.expression_id names the root, and each node's named reads name its operands.
func TestSymbolReachesExpressionStructureByNamedReads(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, expressionReadModel)
	node := func(id string, names ...string) *pb.SymbolInfo {
		t.Helper()
		return symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: id, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID, Properties: names})
	}
	elements := func(sym *pb.SymbolInfo, name string) []*pb.ElementRef {
		t.Helper()
		for _, property := range sym.Properties {
			if property.Name != name {
				continue
			}
			if property.Unsupported != "" {
				t.Fatalf("%s of %s: %s", name, sym.Id, property.Unsupported)
			}
			var refs []*pb.ElementRef
			for _, value := range property.Values {
				refs = append(refs, value.GetElement())
			}
			return refs
		}
		t.Fatalf("%s was not answered for %s", name, sym.Id)
		return nil
	}

	sum := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "E::V::sum"})
	if sum.Value == nil || sum.Value.ExpressionId == "" {
		t.Fatalf("E::V::sum value = %v", sum.Value)
	}
	plus := node(sum.Value.ExpressionId, "operator", "argument")
	if plus.Metaclass != "OperatorExpression" || plus.Properties[0].Values[0].GetStringValue() != "+" {
		t.Fatalf("root is %s with operator %v", plus.Metaclass, plus.Properties[0])
	}
	operands := elements(plus, "argument")
	if len(operands) != 2 {
		t.Fatalf("operands = %v", operands)
	}
	left := node(operands[0].Id, "referent")
	if referent := elements(left, "referent"); left.Metaclass != "FeatureReferenceExpression" || len(referent) != 1 || referent[0].QualifiedName != "E::V::a" {
		t.Errorf("left operand is %s referring to %v", left.Metaclass, referent)
	}
	right := node(operands[1].Id, "value")
	if right.Metaclass != "LiteralInteger" || right.Properties[0].Values[0].GetIntValue() != 3 {
		t.Errorf("right operand is %s with value %v", right.Metaclass, right.Properties[0])
	}

	engine := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "E::V::engine"})
	if engine.Value == nil || engine.Value.ExpressionId == "" {
		t.Fatalf("E::V::engine value = %v", engine.Value)
	}
	constructor := node(engine.Value.ExpressionId, "instantiatedType", "argument")
	if instantiated := elements(constructor, "instantiatedType"); constructor.Metaclass != "ConstructorExpression" ||
		len(instantiated) != 1 || instantiated[0].QualifiedName != "E::Engine" {
		t.Errorf("constructor is %s instantiating %v", constructor.Metaclass, instantiated)
	}
	if arguments := elements(constructor, "argument"); len(arguments) != 1 {
		t.Errorf("constructor arguments = %v", arguments)
	}

	// An action's argument is the value bound to its parameter.
	x := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "E::Run::step::x"})
	if x.Value == nil || x.Value.ExpressionId == "" || x.Value.IsDefault {
		t.Fatalf("E::Run::step::x value = %v", x.Value)
	}
	if seven := node(x.Value.ExpressionId, "value"); seven.Metaclass != "LiteralInteger" || seven.Properties[0].Values[0].GetIntValue() != 7 {
		t.Errorf("argument is %s with value %v", seven.Metaclass, seven.Properties[0])
	}
}

// A comment whose `about` names its owner is the owner's; an alias owns no annotation of its target's.
func TestSymbolOwnedAnnotationsAreItsOwn(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package Q {
	part def T { doc /* t doc */ }
	alias U for T;
	package Inner {
		comment self about Inner /* about inner */
		comment other about T /* about t */
		comment plain /* plain */
	}
}`)
	ids := func(annotations []*pb.AnnotationInfo) []string {
		var out []string
		for _, a := range annotations {
			out = append(out, a.Id)
		}
		return out
	}
	inner := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "Q::Inner"})
	if got, want := ids(inner.Comments), []string{"Q::Inner::self", "Q::Inner::plain"}; !slices.Equal(got, want) {
		t.Errorf("Q::Inner comments = %v, want %v", got, want)
	}
	if doc := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "Q::T"}).Documentation; len(doc) != 1 {
		t.Errorf("Q::T documentation = %v, want its one doc", doc)
	}
	for _, child := range symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "Q"}).ChildIds {
		alias := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: child, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID})
		if alias.Kind == "alias" && len(alias.Documentation) != 0 {
			t.Errorf("alias %s documentation = %v, want none", alias.Id, alias.Documentation)
		}
	}
}

// A relationship a derived read answers, implied ones included, reads again as a symbol under the id it was answered with.
func TestSymbolReopensTheRelationshipsItsPropertiesAnswer(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package P {
	action def Shorthand { action a1; action a2; first a1; then a2; }
}`)
	implied := *r
	implied.implied = true
	read := func(id string, names ...string) *pb.SymbolInfo {
		return symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: id, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID, IncludeImplied: true, Properties: names})
	}
	reopened, impliedOnes := 0, 0
	for _, succession := range successionsUnder(&implied, "P::Shorthand") {
		for _, end := range propertyElementIDs(implied.property(succession, "connectorEnd").Values) {
			for _, id := range propertyElementIDs(read(end, "ownedRelationship").Properties[0].Values) {
				relationship := read(id, "isImplied", "owningRelatedElement")
				related := propertyElementIDs(relationship.Properties[1].Values)
				// The end owns the relationship directly, so it reopens with no owner (KerML 8.3.2.1 deriveElementOwner).
				if relationship.Id != id || relationship.OwnerId != "" || !slices.Equal(related, []string{end}) {
					t.Errorf("%s reopened as %q with owner %q and owningRelatedElement %v, want itself, no owner, related to %s",
						id, relationship.Id, relationship.OwnerId, related, end)
				}
				reopened++
				if values := relationship.Properties[0].Values; len(values) == 1 && values[0].GetBoolValue() {
					impliedOnes++
				}
			}
		}
	}
	if reopened == 0 || impliedOnes == 0 {
		t.Errorf("reopened %d relationships, %d implied; want some of each", reopened, impliedOnes)
	}
	// Read as a qualified name, a relationship id names nothing, with properties or without.
	named, err := r.srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: r.hash, SymbolId: "P__Shorthand___403_pend0_impliedreference0",
		Lookup: pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME, IncludeImplied: true, Properties: []string{"isImplied"}})
	if err != nil || named.Error == "" {
		t.Errorf("a relationship id read as a qualified name: error %q, %v; want symbol not found", named.GetError(), err)
	}
	// Without a derived read asked for, a relationship id names no symbol, as before.
	resp, err := r.srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: r.hash, SymbolId: "P__Shorthand___403_pend0_impliedreference0", Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID})
	if err != nil || resp.Error == "" {
		t.Errorf("a relationship id without properties: error %q, %v; want symbol not found", resp.GetError(), err)
	}
}

// A request stating no lookup kind reads its string name first, then as an id, so it reopens every id a
// derived read answered: relationships written and implied, and the unnamed elements they own.
func TestSymbolReopensWhatItAnswersWithoutALookupKind(t *testing.T) {
	t.Parallel()
	const model = `package P {
	action def Shorthand { action a1; action a2; first a1; then a2; }
	part def D { attribute m = 1; part d : D [1..2]; }
}`
	owned := []string{"ownedRelationship", "ownedElement", "connectorEnd"}
	for _, service := range []struct {
		name    string
		without []string
	}{
		{name: "every capability"},
		{name: "no lookup kind capability", without: []string{CapabilitySymbolLookupKind}},
	} {
		r := parseForElementProperties(t, model)
		if service.without != nil {
			r.srv = mustNewServiceWithout(t, service.without...)
			parsed, err := r.srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: model}})
			if err != nil {
				t.Fatalf("ParseFile: %v", err)
			}
			r.hash = parsed.ModelHash
		}
		for _, resolveName := range []bool{true, false} {
			seen, queue := map[string]bool{"P": true}, []string{"P"}
			metaclasses := map[string]int{}
			implied := 0
			for len(queue) > 0 {
				id := queue[0]
				queue = queue[1:]
				resp, err := r.srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: r.hash, SymbolId: id, ResolveName: resolveName,
					IncludeImplied: true, Properties: owned})
				if err != nil || resp.Error != "" || resp.Symbol == nil {
					t.Errorf("%s, resolve_name %v: %s reopened as %q, error %q, %v", service.name, resolveName, id, resp.GetSymbol().GetId(), resp.GetError(), err)
					continue
				}
				metaclasses[resp.Symbol.Metaclass]++
				if strings.Contains(id, "implied") {
					implied++
				}
				for _, property := range resp.Symbol.Properties {
					for _, next := range propertyElementIDs(property.Values) {
						if !seen[next] {
							seen[next] = true
							queue = append(queue, next)
						}
					}
				}
			}
			for _, metaclass := range []string{"SuccessionAsUsage", "Feature", "MultiplicityRange", "OwningMembership", "FeatureMembership", "FeatureValue", "LiteralInteger"} {
				if metaclasses[metaclass] == 0 {
					t.Errorf("%s, resolve_name %v: the walk reopened no %s: %v", service.name, resolveName, metaclass, metaclasses)
				}
			}
			if implied == 0 {
				t.Errorf("%s, resolve_name %v: the walk reopened no implied relationship", service.name, resolveName)
			}
		}
		// Stated as a qualified name, a relationship id names nothing; a service without the capability
		// ignores the stated kind and reads the string as it reads one stating none.
		const relationship = "P__Shorthand___403_pend0_impliedreference0"
		named, err := r.srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: r.hash, SymbolId: relationship,
			Lookup: pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME, ResolveName: true, IncludeImplied: true, Properties: []string{"isImplied"}})
		if rejected := named.GetError() != ""; err != nil || rejected != (service.without == nil) {
			t.Errorf("%s: %s read as a qualified name: error %q, %v", service.name, relationship, named.GetError(), err)
		}
	}
}
