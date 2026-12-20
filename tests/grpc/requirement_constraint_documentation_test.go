package grpc_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
)

// requirementConstraintDocModel is the model of issue 2876: a doc comment in the
// body of each constraint form a requirement owns, and a named comment beside it.
const requirementConstraintDocModel = `package P {
	requirement r {
		assume constraint c2 {
			doc /*other constraint text*/
		}
		require constraint r1 {
			doc /*required constraint text*/
			comment note /*a note on the required constraint*/
		}
		constraint c4 {
			doc /*plain constraint doc*/
			comment plain /*a note on the plain constraint*/
		}
	}
}`

// A requirement's assume and require constraints own their documentation as a
// plain constraint does: the query lists it and the constraint's properties name it.
func TestGRPCRequirementConstraintDocumentationIsServed(t *testing.T) {
	srv, err := grpc.NewService(4, "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	parsed, err := srv.ParseFile(ctx, &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: requirementConstraintDocModel}, Language: "sysml"})
	if err != nil || parsed.GetError() != "" {
		t.Fatalf("ParseFile: %v %s", err, parsed.GetError())
	}
	resp, err := srv.Query(ctx, &pb.QueryRequest{ModelHash: parsed.ModelHash, Query: &pb.Query{Select: []string{"owner", "documentation"}}})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	listed := map[string]*pb.QueryResultElement{}
	for _, element := range resp.Elements {
		listed[element.Id] = element
	}
	for constraint, body := range map[string]string{
		"P::r::c2": "other constraint text",
		"P::r::r1": "required constraint text",
		"P::r::c4": "plain constraint doc",
	} {
		doc := constraint + "::@0"
		if element := listed[doc]; element == nil || element.Type != "Documentation" || element.Properties["owner"] != constraint {
			t.Errorf("Query lists %s as %v, want a Documentation owned by %s", doc, element, constraint)
		}
		if got := listed[constraint].GetProperties()["documentation"]; got != body {
			t.Errorf("Query documentation of %s = %q, want %q", constraint, got, body)
		}
		docID := strings.ReplaceAll(constraint, "::", "__") + "___400"
		for _, property := range []string{"documentation", "ownedMember", "ownedElement"} {
			if refs := documentationRefs(t, srv, parsed.ModelHash, constraint, property); !slices.Equal(refs, []string{docID}) {
				t.Errorf("%s.%s names the Documentation elements %v, want [%s]", constraint, property, refs, docID)
			}
		}
	}
	// A named comment in the body is a member of its constraint the same way.
	for _, comment := range []string{"P::r::r1::note", "P::r::c4::plain"} {
		owner := comment[:strings.LastIndex(comment, "::")]
		if element := listed[comment]; element == nil || element.Type != "Comment" || element.Properties["owner"] != owner {
			t.Errorf("Query lists %s as %v, want a Comment owned by %s", comment, element, owner)
		}
	}
	if refs := documentationRefs(t, srv, parsed.ModelHash, "P::r", "documentation"); len(refs) != 0 {
		t.Errorf("P::r.documentation = %v, want none: the constraints own their documentation", refs)
	}
}

// documentationRefs is the element ids of the Documentation elements
// GetElementProperties answers for one property of an element.
func documentationRefs(t *testing.T, srv *grpc.Service, modelHash, elementID, property string) []string {
	t.Helper()
	resp, err := srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{ModelHash: modelHash, ElementId: elementID, Properties: []string{property}})
	if err != nil || resp.GetError() != "" {
		t.Fatalf("GetElementProperties(%s, %s): %v %s", elementID, property, err, resp.GetError())
	}
	var ids []string
	for _, prop := range resp.GetProperties() {
		if prop.GetUnsupported() != "" {
			t.Fatalf("GetElementProperties(%s, %s): unsupported: %s", elementID, property, prop.GetUnsupported())
		}
		for _, value := range prop.GetValues() {
			if ref := value.GetElement(); ref.GetMetaclass() == "Documentation" {
				ids = append(ids, ref.GetId())
			}
		}
	}
	return ids
}

// A named constraint asserted in a constraint body is a feature of that constraint:
// it is addressed by name, and it owns the documentation and features of its body.
func TestGRPCNestedAssertedConstraintOwnsItsDocumentation(t *testing.T) {
	srv, err := grpc.NewService(4, "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const model = `package P {
	constraint outer {
		assert constraint named {
			doc /*nested constraint text*/
			attribute x = 1;
			x > 0
		}
		assert not constraint denied { false }
	}
}`
	parsed, err := srv.ParseFile(ctx, &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: model}, Language: "sysml"})
	if err != nil || parsed.GetError() != "" {
		t.Fatalf("ParseFile: %v %s", err, parsed.GetError())
	}
	resp, err := srv.Query(ctx, &pb.QueryRequest{ModelHash: parsed.ModelHash, Query: &pb.Query{Select: []string{"owner", "documentation"}}})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	listed := map[string]*pb.QueryResultElement{}
	for _, element := range resp.Elements {
		listed[element.Id] = element
	}
	const nested = "P::outer::named"
	if element := listed[nested]; element == nil || element.Properties["owner"] != "P::outer" ||
		element.Properties["documentation"] != "nested constraint text" {
		t.Errorf("Query lists %s as %v, want a constraint of P::outer with its documentation", nested, element)
	}
	for id, negated := range map[string]bool{nested: false, "P::outer::denied": true} {
		props, err := srv.GetElementProperties(ctx, &pb.GetElementPropertiesRequest{ModelHash: parsed.ModelHash, ElementId: id, Properties: []string{"isNegated"}})
		if err != nil || props.GetError() != "" {
			t.Fatalf("GetElementProperties(%s): %v %s", id, err, props.GetError())
		}
		if got := props.GetElement().GetMetaclass(); got != "AssertConstraintUsage" {
			t.Errorf("%s is a %s, want an AssertConstraintUsage", id, got)
		}
		if values := props.GetProperties()[0].GetValues(); len(values) != 1 || values[0].GetBoolValue() != negated {
			t.Errorf("%s.isNegated = %v, want %v", id, values, negated)
		}
	}
	for id, metaclass := range map[string]string{nested + "::@0": "Documentation", nested + "::x": "AttributeUsage"} {
		if element := listed[id]; element == nil || element.Type != metaclass || element.Properties["owner"] != nested {
			t.Errorf("Query lists %s as %v, want a %s owned by %s", id, element, metaclass, nested)
		}
	}
	for _, property := range []string{"documentation", "ownedMember", "ownedElement"} {
		if refs := documentationRefs(t, srv, parsed.ModelHash, nested, property); !slices.Equal(refs, []string{"P__outer__named___400"}) {
			t.Errorf("%s.%s names the Documentation elements %v, want [P__outer__named___400]", nested, property, refs)
		}
	}
}

// A constraint asserted by name is verified on its own, its `not` denying its body,
// and its closing condition is its result expression.
func TestGRPCNestedAssertedConstraintIsVerifiedAndReflected(t *testing.T) {
	srv, err := grpc.NewService(4, "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const model = `package P {
	constraint outer {
		assert constraint named {
			attribute x = 1;
			x > 0
		}
		assert not constraint denied { false }
	}
	constraint failing {
		assert constraint broken { 1 > 2 }
	}
}`
	parsed, err := srv.ParseFile(ctx, &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: model}, Language: "sysml"})
	if err != nil || parsed.GetError() != "" {
		t.Fatalf("ParseFile: %v %s", err, parsed.GetError())
	}
	for id, want := range map[string]string{
		"P::outer::named": "holds", "P::outer::denied": "holds", "P::outer": "holds",
		"P::failing::broken": "violated", "P::failing": "violated",
	} {
		resp, err := srv.VerifyConstraint(ctx, &pb.VerifyConstraintRequest{ModelHash: parsed.ModelHash, SymbolId: id, Question: "evaluate"})
		if err != nil || resp.GetError() != "" {
			t.Fatalf("VerifyConstraint(%s): %v %s", id, err, resp.GetError())
		}
		if verdict := resp.GetVerdict(); verdict.GetError() != "" || verdict.GetStatus() != want {
			t.Errorf("%s is %q (%s), want %q", id, verdict.GetStatus(), verdict.GetError(), want)
		}
	}
	props, err := srv.GetElementProperties(ctx, &pb.GetElementPropertiesRequest{ModelHash: parsed.ModelHash, ElementId: "P::outer::named", Properties: []string{"ownedRelationship"}})
	if err != nil || props.GetError() != "" {
		t.Fatalf("GetElementProperties: %v %s", err, props.GetError())
	}
	var memberships []string
	for _, value := range props.GetProperties()[0].GetValues() {
		memberships = append(memberships, value.GetElement().GetMetaclass())
	}
	if want := []string{"FeatureMembership", "ResultExpressionMembership"}; !slices.Equal(memberships, want) {
		t.Errorf("P::outer::named.ownedRelationship = %v, want %v", memberships, want)
	}
}
