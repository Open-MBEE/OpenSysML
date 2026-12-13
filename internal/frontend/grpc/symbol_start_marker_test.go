package grpc

import (
	"slices"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// A `first step;` marker naming an inherited action is a Membership of it and hides none:
// the body's Symbol lists the marker and the action it inherits.
func TestSymbolListsTheInheritedActionAStartMarkerNames(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package P {
	action def Base { action step; }
	action def Derived :> Base { first step; }
}`)
	kinds := map[string]string{}
	for _, member := range symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "P::Derived"}).Members {
		kinds[member.Id] = member.Kind
	}
	if kinds["P::Derived::@0"] != "relationship" || kinds["P::Base::step"] != "actionUsage" {
		t.Errorf("Derived members = %v, want the marker P::Derived::@0 and the inherited action P::Base::step", kinds)
	}
}

// A `first a;` marker beside the action `a` it starts at is its own element: the action answers under
// `P::A::a`, the marker under its position, and neither id reads the other.
func TestSymbolOfAStartMarkerIsNotTheActionItNames(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package P {
	action def A { action a; first a; action b; first a then b; }
}`)
	kinds := map[string]string{}
	for _, member := range symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "P::A"}).Members {
		if _, twice := kinds[member.Id]; twice {
			t.Errorf("A lists the id %s twice", member.Id)
		}
		kinds[member.Id] = member.Kind
	}
	if kinds["P::A::a"] != "actionUsage" || kinds["P::A::@1"] != "relationship" {
		t.Errorf("A members = %v, want the action P::A::a and the marker P::A::@1", kinds)
	}
	for _, lookup := range []pb.LookupKind{pb.LookupKind_LOOKUP_KIND_UNSPECIFIED, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID, pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME} {
		action := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "P::A::a", Lookup: lookup})
		if action.Id != "P::A::a" || action.Metaclass != "ActionUsage" {
			t.Errorf("P::A::a (%v) = %s, a %s, want the ActionUsage P::A::a", lookup, action.Id, action.Metaclass)
		}
		if resp := r.readAs("P::A::a", lookup, "owner"); resp.Error != "" || resp.Element.GetMetaclass() != "ActionUsage" {
			t.Errorf("element P::A::a (%v) = %v, want the ActionUsage", lookup, resp)
		}
	}
	for _, lookup := range []pb.LookupKind{pb.LookupKind_LOOKUP_KIND_UNSPECIFIED, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID} {
		marker := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "P::A::@1", Lookup: lookup, Properties: []string{"memberElement", "owningRelatedElement"}})
		// A owns the Membership directly, so it has no owner (KerML 8.3.2.1 deriveElementOwner).
		if marker.Id != "P::A::@1" || marker.Metaclass != "Membership" || marker.OwnerId != "" {
			t.Errorf("P::A::@1 (%v) = %s, a %s with owner %q, want the Membership P::A::@1 without an owner", lookup, marker.Id, marker.Metaclass, marker.OwnerId)
		}
		if related := marker.Properties[1].Values; len(related) != 1 || related[0].GetElement().GetQualifiedName() != "P::A" {
			t.Errorf("P::A::@1 (%v) owningRelatedElement = %v, want P::A", lookup, related)
		}
		if member := marker.Properties[0].Values; len(member) != 1 || member[0].GetElement().GetQualifiedName() != "P::A::a" {
			t.Errorf("P::A::@1 (%v) memberElement = %v, want P::A::a", lookup, member)
		}
		resp := r.readAs("P::A::@1", lookup, "memberElement")
		if resp.Error != "" || resp.Element.GetMetaclass() != "Membership" {
			t.Errorf("element P::A::@1 (%v) = %v, want the Membership", lookup, resp)
		}
	}
}

// A `first start;` marker names the inherited Actions::Action::start, so `P::A::start` reads that action
// by name and is no element id; the marker answers under its position.
func TestSymbolOfAStartMarkerNamingAnInheritedActionReadsThatAction(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package P {
	action def A { first start; action b; }
}`)
	for _, lookup := range []pb.LookupKind{pb.LookupKind_LOOKUP_KIND_UNSPECIFIED, pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME} {
		if s := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "P::A::start", Lookup: lookup}); s.Id != "Actions::Action::start" || s.Kind != "actionUsage" {
			t.Errorf("P::A::start (%v) = %s, a %s, want the action Actions::Action::start", lookup, s.Id, s.Kind)
		}
		if resp := r.readAs("P::A::start", lookup, "owner"); resp.Error != "" || resp.Element.GetQualifiedName() != "Actions::Action::start" {
			t.Errorf("element P::A::start (%v) = %v, want Actions::Action::start", lookup, resp)
		}
	}
	resp, err := r.srv.GetSymbol(t.Context(), &pb.GetSymbolRequest{ModelHash: r.hash, SymbolId: "P::A::start", Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID})
	if err != nil || resp.Error != "symbol not found: P::A::start" {
		t.Errorf("P::A::start by element id = %v, %v, want symbol not found", resp, err)
	}
	if resp := r.readAs("P::A::start", pb.LookupKind_LOOKUP_KIND_ELEMENT_ID, "owner"); resp.Error != "element not found: P::A::start" {
		t.Errorf("element P::A::start by element id = %v, want element not found", resp)
	}
	s := symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "P::A::@0", Properties: []string{"owningRelatedElement"}})
	related := s.Properties[0].Values
	if s.Metaclass != "Membership" || s.OwnerId != "" || len(related) != 1 || related[0].GetElement().GetQualifiedName() != "P::A" {
		t.Errorf("P::A::@0 = a %s with owner %q and owningRelatedElement %v, want the Membership P::A owns directly", s.Metaclass, s.OwnerId, related)
	}
}

// The name of an inherited `first a;` marker reads the member as the type asked has it: a type that
// redefines that member under another name has no member of the name, as without a marker.
func TestSymbolOfAnInheritedStartMarkerNameReadsWhatTheTypeInherits(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ model, id, want string }{
		{`action def Base { action a; } action def Mid :> Base { first a; } action def D :> Mid { action b :>> Base::a; }`, "P::D::a", ""},
		{`action def Base { action a; } action def Mid :> Base { first a; } action def D :> Mid { action b :>> Base::a; }`, "P::Mid::a", "P::Base::a"},
		{`action def Base { action a; } action def Mid :> Base { first a; } action def D :> Mid { action a :>> Base::a; }`, "P::D::a", "P::D::a"},
		{`action def Base { action a; } action def Mid :> Base { first a; } action def D :> Mid { action c; }`, "P::D::a", "P::Base::a"},
		{`action def Base { action a; first a; } action def D :> Base { action b :>> a; }`, "P::D::a", ""},
		{`action def Mid { first start; } action def D :> Mid { action s :>> Actions::Action::start; }`, "P::D::start", ""},
		{`action def Mid { first start; } action def D :> Mid { action s :>> Actions::Action::start; }`, "P::Mid::start", "Actions::Action::start"},
	} {
		r := parseForElementProperties(t, "package P { "+c.model+" }")
		for _, lookup := range []pb.LookupKind{pb.LookupKind_LOOKUP_KIND_UNSPECIFIED, pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME} {
			resp, err := r.srv.GetSymbol(t.Context(), &pb.GetSymbolRequest{ModelHash: r.hash, SymbolId: c.id, Lookup: lookup})
			if err != nil {
				t.Fatalf("GetSymbol(%s): %v", c.id, err)
			}
			if got := resp.GetSymbol().GetId(); got != c.want || (c.want == "") != (resp.Error == "symbol not found: "+c.id) {
				t.Errorf("%s\n\t%s (%v) = %q, error %q, want %q", c.model, c.id, lookup, got, resp.Error, c.want)
			}
			element := r.readAs(c.id, lookup, "owner")
			if got := element.GetElement().GetQualifiedName(); got != c.want || (c.want == "") != (element.Error == "element not found: "+c.id) {
				t.Errorf("%s\n\telement %s (%v) = %q, error %q, want %q", c.model, c.id, lookup, got, element.Error, c.want)
			}
		}
	}
}

// An alias for the name a start marker bears, or an import of it, names the member the marker
// starts at as the namespace named has it, not the marker Membership.
func TestSymbolOfAnAliasForAStartMarkerNameReadsTheMember(t *testing.T) {
	t.Parallel()
	const inherited = `action def Base { action a; } action def Mid :> Base { first a; } `
	wantQualifiedSymbols(t, []namedSymbol{
		{`action def A { first start; } alias ent for A::start;`, "P::ent", "Actions::Action::start"},
		{`action def A { first start; alias inner for start; }`, "P::A::inner", "Actions::Action::start"},
		{`action def A { action a; first a; } alias e for A::a;`, "P::e", "P::A::a"},
		{inherited + `alias e for Mid::a;`, "P::e", "P::Base::a"},
		{inherited + `action def D :> Mid { action c; } alias e for D::a;`, "P::e", "P::Base::a"},
		{inherited + `action def D :> Mid { action a :>> Base::a; } alias e for D::a;`, "P::e", "P::D::a"},
		{`action def Mid { first start; } action def D :> Mid { action c; } alias e for D::start;`, "P::e", "Actions::Action::start"},
		{inherited + `package Q { public import Mid::a; }`, "P::Q::a", "P::Base::a"},
		{`action def Mid { first start; } package Q { public import Mid::start; }`, "P::Q::start", "Actions::Action::start"},
	})
}

// An unqualified redefinition or subsetting of the name an inherited start marker bears targets
// the member the marker starts at, so the model is valid and reads as without the marker.
func TestSymbolOfARedefinitionOfAnInheritedStartMarkerName(t *testing.T) {
	t.Parallel()
	const inherited = `action def Base { action a; } action def Mid :> Base { first a; } `
	wantQualifiedSymbols(t, []namedSymbol{
		{inherited + `action def D :> Mid { action b :>> a; }`, "P::D::a", ""},
		{inherited + `action def D :> Mid { action b :>> a; }`, "P::D::b", "P::D::b"},
		{inherited + `action def D :> Mid { action a :>> a; }`, "P::D::a", "P::D::a"},
		{inherited + `action def D :> Mid { action b :> a; }`, "P::D::a", "P::Base::a"},
	})
}

type namedSymbol struct{ model, id, want string }

// wantQualifiedSymbols reads each id by qualified name in its model, wrapped in package P and
// free of diagnostics; an empty want is a symbol not found.
func wantQualifiedSymbols(t *testing.T, cases []namedSymbol) {
	t.Helper()
	for _, c := range cases {
		r := parseForElementProperties(t, "package P { "+c.model+" }")
		resp, err := r.srv.GetSymbol(t.Context(), &pb.GetSymbolRequest{ModelHash: r.hash, SymbolId: c.id, Lookup: pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME})
		if err != nil {
			t.Fatalf("GetSymbol(%s): %v", c.id, err)
		}
		if got := resp.GetSymbol().GetId(); got != c.want || (c.want == "") != (resp.Error == "symbol not found: "+c.id) {
			t.Errorf("%s\n\t%s = %q, error %q, want %q", c.model, c.id, got, resp.Error, c.want)
		}
	}
}

func (r *elementPropertiesReader) readAs(element string, lookup pb.LookupKind, properties ...string) *pb.GetElementPropertiesResponse {
	r.t.Helper()
	resp, err := r.srv.GetElementProperties(r.t.Context(), &pb.GetElementPropertiesRequest{
		ModelHash: r.hash, ElementId: element, Lookup: lookup, Properties: properties,
	})
	if err != nil {
		r.t.Fatalf("GetElementProperties(%s, %v): %v", element, lookup, err)
	}
	return resp
}

// A subtype repeating the start marker its general has starts at the same member: the name
// reads that member through every marker, as the type asked has it.
func TestSymbolOfARepeatedStartMarkerNameReadsTheMember(t *testing.T) {
	t.Parallel()
	const (
		inherited = `action def Base { action a; } action def Mid :> Base { first a; } `
		starts    = `action def Mid { first start; } action def D :> Mid { first start; } `
	)
	wantQualifiedSymbols(t, []namedSymbol{
		{starts, "P::D::start", "Actions::Action::start"},
		{starts, "P::Mid::start", "Actions::Action::start"},
		{starts + `action def E :> D { first start; }`, "P::E::start", "Actions::Action::start"},
		{starts + `action def E :> D { action c; }`, "P::E::start", "Actions::Action::start"},
		{inherited + `action def Mid2 :> Mid { first a; }`, "P::Mid2::a", "P::Base::a"},
		{inherited + `action def Mid2 :> Mid { first a; } action def E :> Mid2 { first a; }`, "P::E::a", "P::Base::a"},
		{inherited + `action def Mid2 :> Mid { first a; } action def E :> Mid2 { action c; }`, "P::E::a", "P::Base::a"},
		{starts + `alias e for D::start;`, "P::e", "Actions::Action::start"},
		{inherited + `action def Mid2 :> Mid { first a; } alias e for Mid2::a;`, "P::e", "P::Base::a"},
		{inherited + `action def Mid2 :> Mid { first a; } package Q { public import Mid2::a; }`, "P::Q::a", "P::Base::a"},
		{inherited + `action def Mid2 :> Mid { first a; } action def E :> Mid2 { action b :>> a; }`, "P::E::a", ""},
		{inherited + `action def Mid2 :> Mid { first a; } action def E :> Mid2 { action b :>> a; }`, "P::E::b", "P::E::b"},
		{inherited + `action def Mid2 :> Mid { first a; action b :>> a; }`, "P::Mid2::a", ""},
		{inherited + `action def Mid2 :> Mid { first a; action b :>> a; }`, "P::Mid2::b", "P::Mid2::b"},
		{inherited + `action def Mid2 :> Mid { first a; } action def E :> Mid2 { action a :>> a; }`, "P::E::a", "P::E::a"},
	})
	for _, c := range []namedSymbol{
		{starts, "P::D::start", "Actions::Action::start"},
		{inherited + `action def Mid2 :> Mid { first a; }`, "P::Mid2::a", "P::Base::a"},
	} {
		r := parseForElementProperties(t, "package P { "+c.model+" }")
		for _, lookup := range []pb.LookupKind{pb.LookupKind_LOOKUP_KIND_UNSPECIFIED, pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME} {
			if got := r.readAs(c.id, lookup, "owner").GetElement().GetQualifiedName(); got != c.want {
				t.Errorf("element %s (%v) = %q, want %q", c.id, lookup, got, c.want)
			}
		}
	}
}

// A marker repeated down a chain of subtypes or in a usage's body, and a name re-exported by
// further imports, read the member the first marker starts at.
func TestSymbolOfAStartMarkerNameRepeatedOrReexportedReadsTheMember(t *testing.T) {
	t.Parallel()
	const model = `action def Base { action a; } action def Mid :> Base { first a; } action def Mid2 :> Mid { first a; }
		action def Mid3 :> Mid2 { first a; } action def Mid4 :> Mid3 { action c; }
		action def MS { first start; } action def MS2 :> MS { first start; } action def MS3 :> MS2 { first start; }
		action u : Mid { first a; } action us : MS { first start; } action u2 : Mid2 { first a; }
		package Q { public import Mid::a; public import MS::start; }
		package Q2 { public import Q::a; public import Q::start; }
		package Q3 { public import Q2::*; }
		package QU { public import u::a; public import us::start; }
		package QM { public import Mid3::a; public import MS3::start; }`
	wantQualifiedSymbols(t, []namedSymbol{
		{model, "P::Mid3::a", "P::Base::a"},
		{model, "P::Mid4::a", "P::Base::a"},
		{model, "P::u::a", "P::Base::a"},
		{model, "P::u2::a", "P::Base::a"},
		{model, "P::Q::a", "P::Base::a"},
		{model, "P::Q2::a", "P::Base::a"},
		{model, "P::Q3::a", "P::Base::a"},
		{model, "P::QU::a", "P::Base::a"},
		{model, "P::QM::a", "P::Base::a"},
		{model, "P::MS2::start", "Actions::Action::start"},
		{model, "P::MS3::start", "Actions::Action::start"},
		{model, "P::us::start", "Actions::Action::start"},
		{model, "P::Q::start", "Actions::Action::start"},
		{model, "P::Q2::start", "Actions::Action::start"},
		{model, "P::Q3::start", "Actions::Action::start"},
		{model, "P::QU::start", "Actions::Action::start"},
		{model, "P::QM::start", "Actions::Action::start"},
	})
}

// An alias for a start marker's name in a type that redefined the started member under another
// name targets nothing, and reads as any alias whose target is unresolved.
func TestSymbolOfAnAliasForARedefinedStartMarkerNameIsUnresolved(t *testing.T) {
	t.Parallel()
	const inherited = `action def Base { action a; } action def Mid :> Base { first a; } `
	for _, c := range []struct{ model, target string }{
		{inherited + `action def D :> Mid { action c; } alias e for D::nothing;`, "D::nothing"},
		{inherited + `action def D :> Mid { action b :>> Base::a; } alias e for D::a;`, "D::a"},
		{inherited + `action def D :> Mid { action b :>> a; } alias e for D::a;`, "D::a"},
		{`action def Mid { first start; } action def D :> Mid { action s :>> Actions::Action::start; } alias e for D::start;`, "D::start"},
		{inherited + `action def D :> Mid { action b :>> a; } package Q { alias e for D::a; }`, "D::a"},
	} {
		srv := mustNewService(t, 10)
		parsed, err := srv.ParseFile(t.Context(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: "package P { " + c.model + " }"}})
		if err != nil {
			t.Fatalf("ParseFile: %v", err)
		}
		var errors []string
		for _, d := range parsed.Diagnostics {
			if d.Severity == "error" {
				errors = append(errors, d.Message)
			}
		}
		if want := "unresolved reference: " + c.target; !slices.Equal(errors, []string{want}) {
			t.Errorf("%s\n\terrors = %q, want only %q", c.model, errors, want)
		}
		id := "P::e"
		if strings.Contains(c.model, "package Q") {
			id = "P::Q::e"
		}
		r := &elementPropertiesReader{t: t, srv: srv, hash: parsed.ModelHash}
		// Read by no lookup kind, an alias is its own Membership whatever it names.
		if own, err := srv.GetSymbol(t.Context(), &pb.GetSymbolRequest{ModelHash: parsed.ModelHash, SymbolId: id}); err != nil || own.GetSymbol().GetId() != id {
			t.Errorf("%s\n\tsymbol %s = %q, error %q %v, want the alias Membership", c.model, id, own.GetSymbol().GetId(), own.GetError(), err)
		}
		resp, err := srv.GetSymbol(t.Context(), &pb.GetSymbolRequest{ModelHash: parsed.ModelHash, SymbolId: id, Lookup: pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME})
		if err != nil {
			t.Fatalf("GetSymbol(%s): %v", id, err)
		}
		if resp.GetSymbol() != nil || resp.Error != "symbol not found: "+id {
			t.Errorf("%s\n\t%s = %q, error %q, want symbol not found", c.model, id, resp.GetSymbol().GetId(), resp.Error)
		}
		if got := r.readAs(id, pb.LookupKind_LOOKUP_KIND_UNSPECIFIED, "owner").GetElement(); got.GetQualifiedName() != id || got.GetMetaclass() != "Membership" {
			t.Errorf("%s\n\telement %s = %q (%s), want the alias Membership", c.model, id, got.GetQualifiedName(), got.GetMetaclass())
		}
	}
}

// maskedStartMarkerModels are bodies of D in which the name of a start marker reaches no member:
// D redefined the started member under another name. ordinary is the same body with no marker.
var maskedStartMarkerModels = []struct{ name, outer, ordinary, marked, want string }{
	{
		"a", `action a; action def Base { action a; } action def Mid :> Base { first a; } `,
		`action def D :> Base { action b :>> Base::a; `, `action def D :> Mid { action b :>> Base::a; `, "P::a",
	},
	{
		"a", `action a; action def Base { action a; } `,
		`action def D :> Base { action b :>> Base::a; `, `action def D :> Base { first a; action b :>> Base::a; `, "P::a",
	},
	{
		"start", `action start; action def Mid { first start; } `,
		`action def D { action s :>> Actions::Action::start; `, `action def D :> Mid { action s :>> Actions::Action::start; `, "P::start",
	},
	{
		"start", `action start; `,
		`action def D { action s :>> Actions::Action::start; `, `action def D { first start; action s :>> Actions::Action::start; `, "P::start",
	},
}

// parseWithoutErrors parses package P holding body and fails on any error diagnostic.
func parseWithoutErrors(t *testing.T, body string) *elementPropertiesReader {
	t.Helper()
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(t.Context(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: "package P { " + body + " }"}})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	for _, d := range parsed.Diagnostics {
		if d.Severity == "error" {
			t.Errorf("%s\n\terror %q, want none", body, d.Message)
		}
	}
	return &elementPropertiesReader{t: t, srv: srv, hash: parsed.ModelHash}
}

// A start marker whose started member the type redefined away binds no name there, so an alias
// target written in that type goes on to the enclosing namespace, as past any masked member.
func TestSymbolOfAnAliasPastAMaskedStartMarkerNameReadsTheOuterMember(t *testing.T) {
	t.Parallel()
	for _, c := range maskedStartMarkerModels {
		for _, body := range []string{c.ordinary, c.marked} {
			model := c.outer + body + `alias e for ` + c.name + `; }`
			r := parseWithoutErrors(t, model)
			resp, err := r.srv.GetSymbol(t.Context(), &pb.GetSymbolRequest{ModelHash: r.hash, SymbolId: "P::D::e", Lookup: pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME})
			if err != nil {
				t.Fatalf("GetSymbol: %v", err)
			}
			if got := resp.GetSymbol().GetId(); got != c.want {
				t.Errorf("%s\n\tP::D::e = %q, error %q, want %q", model, got, resp.GetError(), c.want)
			}
		}
	}
}

// The same holds for a subsetting target written in that type.
func TestSymbolOfASubsettingPastAMaskedStartMarkerNameReadsTheOuterMember(t *testing.T) {
	t.Parallel()
	for _, c := range maskedStartMarkerModels {
		for _, body := range []string{c.ordinary, c.marked} {
			model := c.outer + body + `action c :> ` + c.name + `; }`
			r := parseWithoutErrors(t, model)
			if got := r.subsetted("P::D::c"); !slices.Equal(got, []string{c.want}) {
				t.Errorf("%s\n\tP::D::c subsets %q, want %q", model, got, c.want)
			}
		}
	}
}

// A subsetting or redefinition target naming a start marker by a qualified name reads the member
// it starts at as the type named has it, as an alias target does.
func TestSymbolOfAQualifiedSubsettingOfAStartMarkerNameReadsTheMember(t *testing.T) {
	t.Parallel()
	const inherited = `action def Base { action a; } action def Mid :> Base { first a; } `
	for _, c := range []struct{ body, element, relationship, end, want string }{
		{inherited + `action def D :> Mid { action c :> Mid::a; }`, "P::D::c", "ownedSubsetting", "subsettedFeature", "P::Base::a"},
		{inherited + `action def D :> Mid { action c :>> Mid::a; }`, "P::D::c", "ownedRedefinition", "redefinedFeature", "P::Base::a"},
		{`action a; ` + inherited + `action def D :> Mid { action b :>> Base::a; action n { action c :> a; } }`, "P::D::n::c", "ownedSubsetting", "subsettedFeature", "P::a"},
	} {
		r := parseWithoutErrors(t, c.body)
		var got []string
		for _, relationship := range r.property(c.element, c.relationship).GetValues() {
			for _, end := range r.property(relationship.GetElement().GetId(), c.end).GetValues() {
				got = append(got, end.GetElement().GetQualifiedName())
			}
		}
		if !slices.Equal(got, []string{c.want}) {
			t.Errorf("%s\n\t%s %s %q, want %q", c.body, c.element, c.end, got, c.want)
		}
	}

	srv := mustNewService(t, 10)
	masked := `package P { ` + inherited + `action def D :> Mid { action b :>> Base::a; action c :> D::a; } }`
	parsed, err := srv.ParseFile(t.Context(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: masked}})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	var errors []string
	for _, d := range parsed.Diagnostics {
		if d.Severity == "error" {
			errors = append(errors, d.Message)
		}
	}
	if !slices.Equal(errors, []string{"unresolved reference: D::a"}) {
		t.Errorf("%s\n\terrors = %q, want only the unresolved D::a", masked, errors)
	}
}

// A type that redefined away the action its start marker starts still has the member of that
// name another general contributes: the name reads that member, as it does with no marker.
func TestSymbolOfANamePastAMaskedStartMarkerReadsTheOtherGeneralsMember(t *testing.T) {
	t.Parallel()
	const other = `action def Base { action a; } action def Mid :> Base { first a; } action def Other { action a; } `
	const otherStart = `action def MidS { first start; } action def OtherS { action start; } `
	for _, c := range []struct{ body, want string }{
		{`action a; ` + other + `action def D :> Base, Other { action b :>> Base::a; `, "P::Other::a"},
		{`action a; ` + other + `action def D :> Mid, Other { action b :>> Base::a; `, "P::Other::a"},
		{`action a; ` + other + `action def D :> Other, Mid { action b :>> Base::a; `, "P::Other::a"},
		{`action a; ` + other + `action def D :> Base, Other { first a; action b :>> Base::a; `, "P::Other::a"},
		{other + `action def D :> Mid, Other { action b :>> Base::a; `, "P::Other::a"},
		{`action a; ` + other + `action def D :> Mid, Other { action b :>> Base::a; action b2 :>> Other::a; `, "P::a"},
		{`action start; ` + otherStart + `action def D :> OtherS { action s :>> Actions::Action::start; `, "P::OtherS::start"},
		{`action start; ` + otherStart + `action def D :> MidS, OtherS { action s :>> Actions::Action::start; `, "P::OtherS::start"},
	} {
		model := c.body + `alias e for ` + c.want[strings.LastIndex(c.want, "::")+2:] + `; action c :> ` + c.want[strings.LastIndex(c.want, "::")+2:] + `; }`
		r := parseWithoutErrors(t, model)
		resp, err := r.srv.GetSymbol(t.Context(), &pb.GetSymbolRequest{
			ModelHash: r.hash, SymbolId: "P::D::e", Lookup: pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME,
		})
		if err != nil {
			t.Fatalf("GetSymbol: %v", err)
		}
		if got := resp.GetSymbol().GetId(); got != c.want {
			t.Errorf("%s\n\tP::D::e = %q, error %q, want %q", model, got, resp.GetError(), c.want)
		}
		if got := r.subsetted("P::D::c"); !slices.Equal(got, []string{c.want}) {
			t.Errorf("%s\n\tP::D::c subsets %q, want %q", model, got, c.want)
		}
	}
}

// A name found only among the features nested in a redefined feature reads a start marker there
// as the member it starts at, as that feature has it.
func TestSymbolOfAnAliasForAStartMarkerNameNestedInARedefinedFeature(t *testing.T) {
	t.Parallel()
	const redefining = `action def D :> T { action x :>> y { alias e for a; } }`
	for _, c := range []struct{ nested, want string }{
		{`action z : Base;`, "P::Base::a"},
		{`action z : Base { first a; }`, "P::Base::a"},
		{`action z : Base { action b :>> Base::a; }`, ""},
		{`action z : Base { first a; action b :>> Base::a; }`, ""},
	} {
		model := `package P { action def Base { action a; } action def T { action y { ` + c.nested + ` } } ` + redefining + ` }`
		srv := mustNewService(t, 10)
		parsed, err := srv.ParseFile(t.Context(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: model}})
		if err != nil {
			t.Fatalf("ParseFile: %v", err)
		}
		unresolved := false
		for _, d := range parsed.Diagnostics {
			unresolved = unresolved || strings.HasPrefix(d.Message, "unresolved reference: a")
		}
		// Asked first, as a plain dangling alias is: it answers with its own Membership.
		resp, err := srv.GetSymbol(t.Context(), &pb.GetSymbolRequest{
			ModelHash: parsed.ModelHash, SymbolId: "P::D::x::e", Lookup: pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME,
		})
		if err != nil {
			t.Fatalf("GetSymbol: %v", err)
		}
		want := c.want
		if want == "" {
			want = "P::D::x::e"
		}
		if got := resp.GetSymbol().GetId(); got != want || unresolved != (c.want == "") {
			t.Errorf("%s\n\tP::D::x::e = %q, unresolved %v, want %q", model, got, unresolved, want)
		}
	}
}

// subsetted is the qualified names of the features the element's owned subsettings subset.
func (r *elementPropertiesReader) subsetted(element string) []string {
	var out []string
	for _, subsetting := range r.property(element, "ownedSubsetting").GetValues() {
		for _, subsetted := range r.property(subsetting.GetElement().GetId(), "subsettedFeature").GetValues() {
			out = append(out, subsetted.GetElement().GetQualifiedName())
		}
	}
	return out
}

// parseReadingUnresolved parses package P holding body and returns its unresolved-reference diagnostics.
func parseReadingUnresolved(t *testing.T, body string) (*elementPropertiesReader, []string) {
	t.Helper()
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(t.Context(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: "package P { " + body + " }"}})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	var unresolved []string
	for _, d := range parsed.Diagnostics {
		if strings.HasPrefix(d.Message, "unresolved reference") {
			unresolved = append(unresolved, d.Message)
		}
	}
	return &elementPropertiesReader{t: t, srv: srv, hash: parsed.ModelHash}, unresolved
}

// qualifiedSymbol is the id qualified-name GetSymbol answers for name, "" where it answers none.
func (r *elementPropertiesReader) qualifiedSymbol(name string) string {
	r.t.Helper()
	resp, err := r.srv.GetSymbol(r.t.Context(), &pb.GetSymbolRequest{
		ModelHash: r.hash, SymbolId: name, Lookup: pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME,
	})
	if err != nil {
		r.t.Fatalf("GetSymbol: %v", err)
	}
	return resp.GetSymbol().GetId()
}

// A nested feature whose start marker starts at nothing it has holds no member of that name, so
// the search under a redefined feature goes on to the next feature that has one.
func TestSymbolOfAnAliasPastAMaskedStartMarkerNestedInARedefinedFeature(t *testing.T) {
	t.Parallel()
	const base = `action def Base { action a; } `
	const masked = `action z : Base { first a; action b :>> Base::a; } `
	for _, c := range []struct{ body, alias, want string }{
		{`action def T { action y { action z : Base { action b :>> Base::a; } action w { action a; } } } action def D :> T { action x :>> y { alias e for a; } }`, "P::D::x::e", "P::T::y::w::a"},
		{`action def T { action y { ` + masked + `action w { action a; } } } action def D :> T { action x :>> y { alias e for a; } }`, "P::D::x::e", "P::T::y::w::a"},
		{`action def T { action y { action w { action a; } ` + masked + `} } action def D :> T { action x :>> y { alias e for a; } }`, "P::D::x::e", "P::T::y::w::a"},
		{`action def T { action y { action z : Base { first a; } action w { action a; } } } action def D :> T { action x :>> y { alias e for a; } }`, "P::D::x::e", "P::Base::a"},
		{`action def T { action y { ` + masked + `} action y2 { action w { action a; } } } action def D :> T { action x :>> y, y2 { alias e for a; } }`, "P::D::x::e", "P::T::y2::w::a"},
		{`action def T { action y { action k { ` + masked + `} action w { action a; } } } action def D :> T { action x :>> y { action x2 :>> k { alias e for a; } } }`, "P::D::x::x2::e", "P::T::y::w::a"},
	} {
		r, unresolved := parseReadingUnresolved(t, base+c.body)
		if got := r.qualifiedSymbol(c.alias); got != c.want || len(unresolved) > 0 {
			t.Errorf("%s\n\t%s = %q, unresolved %q, want %q and none", c.body, c.alias, got, unresolved, c.want)
		}
	}
}

// A qualified alias or subsetting target naming a start marker whose started member the type
// redefined away reads the member another general of the type contributes under that name.
func TestSymbolOfAQualifiedNamePastAMaskedStartMarkerReadsTheOtherGeneralsMember(t *testing.T) {
	t.Parallel()
	const other = `action def Base { action a; } action def Mid :> Base { first a; } action def Other { action a; } `
	const otherStart = `action def MidS { first start; } action def OtherS { action start; } `
	for _, c := range []struct{ body, want string }{
		{other + `action def D :> Base, Other { action b :>> Base::a; }`, "P::Other::a"},
		{other + `action def D :> Mid, Other { action b :>> Base::a; }`, "P::Other::a"},
		{other + `action def D :> Other, Mid { action b :>> Base::a; }`, "P::Other::a"},
		{other + `action def D :> Base, Other { first a; action b :>> Base::a; }`, "P::Other::a"},
		{other + `action def D :> Mid, Other { }`, "P::Base::a"},
		{otherStart + `action def D :> OtherS { action s :>> Actions::Action::start; }`, "P::OtherS::start"},
		{otherStart + `action def D :> MidS, OtherS { action s :>> Actions::Action::start; }`, "P::OtherS::start"},
	} {
		name := `D::` + c.want[strings.LastIndex(c.want, "::")+2:]
		model := c.body + ` alias e for ` + name + `; action c :> ` + name + `; action r :>> ` + name + `; ref action q :> ` + name + `;`
		r, unresolved := parseReadingUnresolved(t, model)
		if got := r.qualifiedSymbol("P::e"); got != c.want || len(unresolved) > 0 {
			t.Errorf("%s\n\tP::e = %q, unresolved %q, want %q and none", model, got, unresolved, c.want)
		}
		for _, feature := range []string{"P::c", "P::r", "P::q"} {
			if got := r.subsetted(feature); !slices.Equal(got, []string{c.want}) {
				t.Errorf("%s\n\t%s subsets %q, want %q", model, feature, got, c.want)
			}
		}
	}
}

// The qualified name of a start marker whose started member the type redefined away reads the
// member another general of the type contributes under that name, as with no marker there.
func TestSymbolOfAMaskedStartMarkerNameReadsTheOtherGeneralsMember(t *testing.T) {
	t.Parallel()
	r := parseWithoutErrors(t, `
    action def Base { action a; }
    action def Mid :> Base { first a; }
    action def Other { action a; }
    action def Plain :> Base, Other { action b :>> Base::a; }
    action def D1 :> Mid, Other { action b :>> Base::a; }
    action def D2 :> Other, Mid { action b :>> Base::a; }
    action def D3 :> Base, Other { first a; action b :>> Base::a; }
    action def D4 :> Mid { action b :>> Base::a; }
    action def MidS { first start; }
    action def OtherS { action start; }
    action def PlainS :> OtherS { action s :>> Actions::Action::start; }
    action def DS :> MidS, OtherS { action s :>> Actions::Action::start; }
`)
	for _, c := range [][2]string{
		{"P::Plain::a", "P::Other::a"},
		{"P::D1::a", "P::Other::a"},
		{"P::D2::a", "P::Other::a"},
		{"P::D3::a", "P::Other::a"},
		{"P::D4::a", ""},
		{"P::PlainS::start", "P::OtherS::start"},
		{"P::DS::start", "P::OtherS::start"},
	} {
		if got := r.qualifiedSymbol(c[0]); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
}

// A masked start marker a type inherits through one general leaves the member another general
// contributes under that name, whichever general is written first.
func TestSymbolOfAMaskedStartMarkerNameInheritedOneLevelDownReadsTheOtherGeneralsMember(t *testing.T) {
	t.Parallel()
	const base = `action def Base { action a; } action def Mid :> Base { first a; } action def Other { action a; } `
	for _, d := range []string{
		`action def D :> Base { action b :>> Base::a; }`,
		`action def D :> Mid { action b :>> Base::a; }`,
		`action def D :> Base { first a; action b :>> Base::a; }`,
	} {
		model := base + d + ` action def I1 :> D, Other { } action def I2 :> Other, D { }
			alias e1 for I1::a; alias e2 for I2::a;
			action c1 :> I1::a; action c2 :> I2::a; ref action q1 :> I1::a; action r1 :>> I1::a;`
		r, unresolved := parseReadingUnresolved(t, model)
		if len(unresolved) > 0 {
			t.Errorf("%s\n\tunresolved %q, want none", d, unresolved)
		}
		for _, name := range []string{"P::I1::a", "P::I2::a", "P::e1", "P::e2"} {
			if got := r.qualifiedSymbol(name); got != "P::Other::a" {
				t.Errorf("%s\n\t%s = %q, want P::Other::a", d, name, got)
			}
		}
		for _, feature := range []string{"P::c1", "P::c2", "P::q1", "P::r1"} {
			if got := r.subsetted(feature); !slices.Equal(got, []string{"P::Other::a"}) {
				t.Errorf("%s\n\t%s subsets %q, want P::Other::a", d, feature, got)
			}
		}
	}
}
