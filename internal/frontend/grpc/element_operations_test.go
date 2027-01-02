package grpc

import (
	"context"
	"slices"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

const elementOperationsModel = `
package EO {
    private import ScalarValues::*;
    part def Base { attribute mass : Real; protected attribute secret : Real; }
    part def Mid :> Base { attribute redefines mass; in attribute cmd : Integer; }
    part def Leaf :> Mid { part child : Base[2..*]; attribute n : Integer = 1 + 2; attribute k : Integer = 3; }
    package Lib { part def Widget; metadata def Tag; part def Tagged { @Tag; } }
    package Filtered { public import Lib::*; filter @Lib::Tag; }
    alias Short for Leaf;
    action def Drive { in speed : Real; action step1; }
    state def Modes { entry action init; state idle; }
}
`

// operationArg builds one argument: an element for an "@"-prefixed text, else the Go value.
func operationArg(name string, values ...any) *pb.ElementOperationArgument {
	out := &pb.ElementOperationArgument{Name: name}
	for _, value := range values {
		switch v := value.(type) {
		case *pb.ElementRef:
			out.Values = append(out.Values, &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_Element{Element: v}})
		case string:
			out.Values = append(out.Values, &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_StringValue{StringValue: v}})
		case bool:
			out.Values = append(out.Values, &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_BoolValue{BoolValue: v}})
		case int:
			out.Values = append(out.Values, &pb.ElementPropertyValue{Value: &pb.ElementPropertyValue_IntValue{IntValue: int64(v)}})
		}
	}
	return out
}

func named(name string) *pb.ElementRef { return &pb.ElementRef{QualifiedName: name} }

func (r *elementPropertiesReader) invoke(element, operation string, arguments ...*pb.ElementOperationArgument) *pb.InvokeElementOperationResponse {
	r.t.Helper()
	resp, err := r.srv.InvokeElementOperation(context.Background(), &pb.InvokeElementOperationRequest{
		ModelHash: r.hash, ElementId: element, Operation: operation, Arguments: arguments,
	})
	if err != nil {
		r.t.Fatalf("InvokeElementOperation(%s, %s): %v", element, operation, err)
	}
	return resp
}

// result is the answered result of an operation; a refusal fails the test.
func (r *elementPropertiesReader) result(element, operation string, arguments ...*pb.ElementOperationArgument) []*pb.ElementPropertyValue {
	r.t.Helper()
	resp := r.invoke(element, operation, arguments...)
	if resp.Error != "" || resp.Result.GetUnsupported() != "" {
		r.t.Fatalf("%s.%s: error %q, unsupported %q", element, operation, resp.Error, resp.Result.GetUnsupported())
	}
	return resp.Result.Values
}

func (r *elementPropertiesReader) flagResult(element, operation string, arguments ...*pb.ElementOperationArgument) bool {
	r.t.Helper()
	values := r.result(element, operation, arguments...)
	if len(values) != 1 {
		r.t.Fatalf("%s.%s: %d values, want one Boolean", element, operation, len(values))
	}
	return values[0].GetBoolValue()
}

// memberNames are the qualified names of the memberElements of the memberships an operation returned.
func (r *elementPropertiesReader) memberNames(memberships []*pb.ElementPropertyValue) []string {
	r.t.Helper()
	var names []string
	for _, membership := range memberships {
		member := r.property(membership.GetElement().GetId(), "memberElement")
		names = append(names, elementNames(member.Values)...)
	}
	return names
}

func TestElementOperationsEvaluateTypeOperationsBySpecName(t *testing.T) {
	r := parseForElementProperties(t, elementOperationsModel)

	if !r.flagResult("EO::Leaf", "specializes", operationArg("supertype", named("EO::Base"))) {
		t.Error("Leaf.specializes(Base) = false")
	}
	if !r.flagResult("EO::Leaf", "specializes", operationArg("supertype", "EO::Base")) {
		t.Error("Leaf.specializes(\"EO::Base\") = false: a string names an element parameter's element")
	}
	if r.flagResult("EO::Base", "specializes", operationArg("supertype", named("EO::Leaf"))) {
		t.Error("Base.specializes(Leaf) = true")
	}
	supertypes := elementNames(r.result("EO::Leaf", "allSupertypes"))
	if !containsAll(supertypes, "EO::Leaf", "EO::Mid", "EO::Base") || supertypes[0] != "EO::Leaf" {
		t.Errorf("Leaf.allSupertypes() = %v", supertypes)
	}
	direct := elementNames(r.result("EO::Leaf", "supertypes", operationArg("excludeImplied", true)))
	if !slices.Equal(direct, []string{"EO::Mid"}) {
		t.Errorf("Leaf.supertypes(true) = %v", direct)
	}

	inherited := r.memberNames(r.result("EO::Leaf", "inheritedMemberships", operationArg("excludeImplied", true)))
	if !containsAll(inherited, "EO::Mid::mass", "EO::Mid::cmd", "EO::Base::secret") {
		t.Errorf("Leaf.inheritedMemberships() = %v", inherited)
	}
	if slices.Contains(inherited, "EO::Base::mass") {
		t.Errorf("Leaf.inheritedMemberships() keeps the redefined Base::mass: %v", inherited)
	}
	excluding := r.memberNames(r.result("EO::Leaf", "inheritedMemberships",
		operationArg("excludedTypes", named("EO::Base")), operationArg("excludeImplied", true)))
	if slices.Contains(excluding, "EO::Base::secret") || !slices.Contains(excluding, "EO::Mid::cmd") {
		t.Errorf("Leaf.inheritedMemberships(excludedTypes = Base) = %v", excluding)
	}

	direction := r.result("EO::Leaf", "directionOf", operationArg("feature", named("EO::Mid::cmd")))
	if len(direction) != 1 || direction[0].GetStringValue() != "in" {
		t.Errorf("Leaf.directionOf(cmd) = %v", direction)
	}
	if !r.flagResult("EO::Mid::mass", "redefines", operationArg("redefinedFeature", named("EO::Base::mass"))) {
		t.Error("Mid::mass.redefines(Base::mass) = false")
	}
	redefined := elementNames(r.result("EO::Mid::mass", "allRedefinedFeatures"))
	if !slices.Equal(redefined, []string{"EO::Mid::mass", "EO::Base::mass"}) {
		t.Errorf("Mid::mass.allRedefinedFeatures() = %v", redefined)
	}
}

func TestElementOperationsResolveNames(t *testing.T) {
	r := parseForElementProperties(t, elementOperationsModel)

	resolved := r.memberNames(r.result("EO::Leaf", "resolve", operationArg("qualifiedName", "Base::mass")))
	if !slices.Equal(resolved, []string{"EO::Base::mass"}) {
		t.Errorf("Leaf.resolve(Base::mass) = %v", resolved)
	}
	alias := r.memberNames(r.result("EO", "resolveVisible", operationArg("name", "Short")))
	if !slices.Equal(alias, []string{"EO::Leaf"}) {
		t.Errorf("EO.resolveVisible(Short) = %v", alias)
	}
	if got := r.result("EO", "resolveVisible", operationArg("name", "Real")); len(got) != 0 {
		t.Errorf("EO.resolveVisible(Real) resolves a private import: %v", got)
	}
	global := r.memberNames(r.result("EO::Leaf", "resolveGlobal", operationArg("qualifiedName", "ScalarValues::Real")))
	if !slices.Equal(global, []string{"ScalarValues::Real"}) {
		t.Errorf("resolveGlobal(ScalarValues::Real) = %v", global)
	}
	qualification := r.result("EO", "qualificationOf", operationArg("qualifiedName", "A::'b c'::D"))
	if len(qualification) != 1 || qualification[0].GetStringValue() != "A::'b c'" {
		t.Errorf("qualificationOf = %v", qualification)
	}
	name := r.result("EO", "unqualifiedNameOf", operationArg("qualifiedName", "A::'b c'"))
	if len(name) != 1 || name[0].GetStringValue() != "b c" {
		t.Errorf("unqualifiedNameOf = %v", name)
	}
	path := r.result("EO::Leaf::child", "path")
	if len(path) != 1 || path[0].GetStringValue() != "EO::Leaf::child" {
		t.Errorf("path = %v", path)
	}
}

func TestElementOperationsEvaluateSysMLOperations(t *testing.T) {
	r := parseForElementProperties(t, elementOperationsModel)

	if !r.flagResult("EO::Drive::step1", "isSubactionUsage") {
		t.Error("step1.isSubactionUsage() = false")
	}
	if r.flagResult("EO::Modes::init", "isSubactionUsage") {
		t.Error("an entry action is a subaction")
	}
	if !r.flagResult("EO::Modes::idle", "isSubstateUsage", operationArg("isParallel", false)) {
		t.Error("idle.isSubstateUsage(false) = false")
	}
	if r.flagResult("EO::Modes::idle", "isSubstateUsage", operationArg("isParallel", true)) {
		t.Error("idle.isSubstateUsage(true) = true")
	}
	// The implied relationships are part of the model the operations read.
	if !r.flagResult("EO::Leaf::child", "specializesFromLibrary", operationArg("libraryTypeName", "Parts::parts")) {
		t.Error("child.specializesFromLibrary(Parts::parts) = false")
	}
	if !r.flagResult("EO::Base", "specializesFromLibrary", operationArg("libraryTypeName", "Parts::Part")) {
		t.Error("Base.specializesFromLibrary(Parts::Part) = false")
	}
}

func TestElementOperationsRefuseWhatHasNoAnswer(t *testing.T) {
	r := parseForElementProperties(t, elementOperationsModel)

	cases := []struct {
		name, element, operation, want string
		arguments                      []*pb.ElementOperationArgument
	}{
		{"undeclared", "EO::Base", "isSubactionUsage", "PartDefinition declares no operation isSubactionUsage", nil},
		{"unknown parameter", "EO::Base", "allSupertypes", "has no parameter depth", []*pb.ElementOperationArgument{operationArg("depth", 1)}},
		{"missing Boolean", "EO::Base", "supertypes", "excludeImplied (Boolean) is required", nil},
		{"wrong kind", "EO::Base", "supertypes", "excludeImplied takes Boolean", []*pb.ElementOperationArgument{operationArg("excludeImplied", "yes")}},
		{"wrong metaclass", "EO::Base", "directionOf", "feature takes Feature, got a PartDefinition",
			[]*pb.ElementOperationArgument{operationArg("feature", named("EO::Mid"))}},
		{"bad literal", "EO", "membershipsOfVisibility", `visibility takes VisibilityKind`,
			[]*pb.ElementOperationArgument{operationArg("visibility", "hidden")}},
		{"bad name", "EO", "resolve", "is not a qualified name", []*pb.ElementOperationArgument{operationArg("qualifiedName", "A::")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := r.invoke(tc.element, tc.operation, tc.arguments...)
			if resp.Error != "" || !strings.Contains(resp.Result.GetUnsupported(), tc.want) || len(resp.Result.Values) != 0 {
				t.Fatalf("error %q, unsupported %q, values %v; want unsupported holding %q",
					resp.Error, resp.Result.GetUnsupported(), resp.Result.Values, tc.want)
			}
		})
	}

	if resp := r.invoke("EO::Nope", "allSupertypes"); !strings.Contains(resp.Error, "element not found") {
		t.Errorf("unknown element: error %q", resp.Error)
	}
	resp := r.invoke("EO::Leaf", "specializes", operationArg("supertype", named("EO::Nope")))
	if !strings.Contains(resp.Error, "argument supertype: element not found") {
		t.Errorf("unknown argument element: error %q", resp.Error)
	}
	if _, err := r.srv.InvokeElementOperation(context.Background(), &pb.InvokeElementOperationRequest{ModelHash: r.hash, ElementId: "EO"}); err == nil {
		t.Error("a request without an operation was accepted")
	}
	if _, err := r.srv.InvokeElementOperation(context.Background(), &pb.InvokeElementOperationRequest{ModelHash: "nope", ElementId: "EO", Operation: "path"}); err == nil {
		t.Error("an unknown model was accepted")
	}
}

// ownedOfKind is the first owned member of element whose metaclass is one of the given.
func (r *elementPropertiesReader) ownedOfKind(element string, metaclasses ...string) string {
	r.t.Helper()
	for _, value := range r.property(element, "ownedMember").Values {
		if member := value.GetElement(); slices.Contains(metaclasses, member.GetMetaclass()) {
			return member.Id
		}
	}
	r.t.Fatalf("%s owns no %v", element, metaclasses)
	return ""
}

func TestElementOperationsEvaluateExpressionsAndFilters(t *testing.T) {
	r := parseForElementProperties(t, elementOperationsModel)

	literal := r.ownedOfKind("EO::Leaf::k", "LiteralInteger")
	if !r.flagResult(literal, "modelLevelEvaluable") {
		t.Error("a literal is not model-level evaluable")
	}
	value := r.result(literal, "evaluate", operationArg("target", named("EO::Leaf")))
	if len(value) != 1 || value[0].GetElement().GetId() != literal {
		t.Errorf("literal.evaluate() = %v, want the literal itself", value)
	}
	sum := r.ownedOfKind("EO::Leaf::n", "OperatorExpression")
	if function := elementNames(r.result(sum, "instantiatedType")); !slices.Equal(function, []string{"DataFunctions::'+'"}) {
		t.Errorf("(1 + 2).instantiatedType() = %v", function)
	}
	refused := r.invoke(sum, "evaluate", operationArg("target", named("EO::Leaf")))
	if !strings.Contains(refused.Result.GetUnsupported(), "is not evaluated") || len(refused.Result.Values) != 0 {
		t.Errorf("(1 + 2).evaluate(): unsupported %q, values %v", refused.Result.GetUnsupported(), refused.Result.Values)
	}

	multiplicity := r.ownedOfKind("EO::Leaf::child", "MultiplicityRange")
	if !r.flagResult(multiplicity, "hasBounds", operationArg("lower", 2), operationArg("upper", -1)) {
		t.Error("[2..*].hasBounds(2, *) = false")
	}
	if r.flagResult(multiplicity, "hasBounds", operationArg("lower", 1), operationArg("upper", -1)) {
		t.Error("[2..*].hasBounds(1, *) = true")
	}

	if !r.flagResult("EO::Filtered", "includeAsMember", operationArg("element", named("EO::Lib::Tagged"))) {
		t.Error("Filtered.includeAsMember(Tagged) = false")
	}
	if r.flagResult("EO::Filtered", "includeAsMember", operationArg("element", named("EO::Lib::Widget"))) {
		t.Error("Filtered.includeAsMember(Widget) = true")
	}
	imported := r.memberNames(r.result("EO::Filtered", "importedMemberships"))
	if !slices.Equal(imported, []string{"EO::Lib::Tagged"}) {
		t.Errorf("Filtered.importedMemberships() = %v", imported)
	}
	// The operation answers what the derived property does.
	derived := r.memberNames(r.property("EO::Filtered", "importedMembership").Values)
	if !slices.Equal(imported, derived) {
		t.Errorf("importedMemberships() = %v, importedMembership = %v", imported, derived)
	}
}

// TestElementOperationsAgreeWithDerivedProperties pins the operations against the properties the
// specification derives from them, on definitions: a usage also inherits the multiplicity
// memberships of the library features it subsets, which the derived property leaves out.
func TestElementOperationsAgreeWithDerivedProperties(t *testing.T) {
	r := parseForElementProperties(t, elementOperationsModel)
	r.implied = true
	ids := func(values []*pb.ElementPropertyValue) []string {
		out := make([]string, 0, len(values))
		for _, value := range values {
			out = append(out, value.GetElement().GetId())
		}
		slices.Sort(out)
		return out
	}
	for _, element := range []string{"EO::Leaf", "EO::Mid", "EO::Drive"} {
		inherited := ids(r.result(element, "inheritedMemberships", operationArg("excludeImplied", false)))
		derived := ids(r.property(element, "inheritedMembership").Values)
		if !slices.Equal(inherited, derived) {
			t.Errorf("%s.inheritedMemberships() has %d memberships, inheritedMembership %d", element, len(inherited), len(derived))
			for _, id := range inherited {
				if !slices.Contains(derived, id) {
					t.Logf("only the operation: %s %v", id, elementNames(r.read(id, "memberElement").GetProperties()[0].GetValues()))
				}
			}
			for _, id := range derived {
				if !slices.Contains(inherited, id) {
					t.Logf("only the property: %s", id)
				}
			}
		}
	}
}
