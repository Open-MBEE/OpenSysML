package grpc

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

const elementEditSource = `package Demo {
	private import ScalarValues::*;
	// the vehicle
	part def Vehicle {
		attribute mass : Real = 1.0;
		part engine;
	}
	part car : Vehicle;
}`

func elementNamed(name string) *pb.EditElementRef {
	return &pb.EditElementRef{Ref: &pb.EditElementRef_QualifiedName{QualifiedName: name}}
}

func elementByID(id string) *pb.EditElementRef {
	return &pb.EditElementRef{Ref: &pb.EditElementRef_ElementId{ElementId: id}}
}

func createdAs(handle string) *pb.EditElementRef {
	return &pb.EditElementRef{Ref: &pb.EditElementRef_Created{Created: handle}}
}

func setChange(ref *pb.EditElementRef, property, value string) *pb.ElementChange {
	return &pb.ElementChange{Change: &pb.ElementChange_Set{Set: &pb.SetElementProperty{Element: ref, Property: property, Value: value}}}
}

func createChange(handle string, owner *pb.EditElementRef, member *pb.AddMemberEdit) *pb.ElementChange {
	return &pb.ElementChange{Change: &pb.ElementChange_Create{Create: &pb.CreateElement{Handle: handle, Owner: owner, Member: member}}}
}

func removeChange(ref *pb.EditElementRef) *pb.ElementChange {
	return &pb.ElementChange{Change: &pb.ElementChange_Remove{Remove: &pb.RemoveElement{Element: ref}}}
}

func editElements(t *testing.T, srv *Service, req *pb.EditElementsRequest) *pb.EditElementsResponse {
	t.Helper()
	resp, err := srv.EditElements(context.Background(), req)
	if err != nil {
		t.Fatalf("EditElements: %v", err)
	}
	return resp
}

func TestEditElementsCommitsSetCreateAndRemove(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, elementEditSource)
	resp := editElements(t, srv, &pb.EditElementsRequest{ModelHash: hash, Changes: []*pb.ElementChange{
		setChange(elementNamed("Demo::Vehicle::mass"), "value", "2.5"),
		createChange("wheel", elementNamed("Demo::Vehicle"), &pb.AddMemberEdit{Kind: "part", Name: "wheel", Multiplicity: "[4]"}),
		createChange("", createdAs("wheel"), &pb.AddMemberEdit{Kind: "attribute", Name: "radius", Type: "Real"}),
		setChange(createdAs("wheel"), "documentation", "A wheel."),
		removeChange(elementNamed("Demo::Vehicle::engine")),
	}})
	if resp.Error != "" {
		t.Fatalf("refused: %s (change %d)", resp.Error, resp.ChangeIndex)
	}
	for _, want := range []string{"attribute mass : Real = 2.5;", "part wheel [4]", "attribute radius : Real;", "A wheel.", "// the vehicle"} {
		if !strings.Contains(resp.Content, want) {
			t.Errorf("content lacks %q:\n%s", want, resp.Content)
		}
	}
	if strings.Contains(resp.Content, "engine") {
		t.Errorf("content keeps the removed engine:\n%s", resp.Content)
	}
	if len(resp.Created) != 2 || resp.Created[0].Handle != "wheel" || resp.Created[0].QualifiedName != "Demo::Vehicle::wheel" ||
		resp.Created[0].ElementId == "" || resp.Created[1].QualifiedName != "Demo::Vehicle::wheel::radius" {
		t.Errorf("created = %v; want wheel and its radius", resp.Created)
	}
	if len(resp.Removed) != 1 || resp.Removed[0] != "Demo::Vehicle::engine" {
		t.Errorf("removed = %v; want Demo::Vehicle::engine", resp.Removed)
	}
	changes := make(map[int32]bool)
	for _, e := range resp.TextEdits {
		changes[e.OperationIndex] = true
	}
	if len(changes) != 5 {
		t.Errorf("text edits name changes %v; want one or more for each of the 5", changes)
	}
	if resp.ModelHash == "" || resp.ModelHash == hash {
		t.Fatalf("model hash = %q; want the edited model's", resp.ModelHash)
	}
	// The edited model is cached: the created element is read, and edited again, under its id.
	sym, err := srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: resp.ModelHash, SymbolId: resp.Created[0].ElementId})
	if err != nil || sym.GetSymbol().GetName() != "wheel" {
		t.Fatalf("GetSymbol(%q) = %v, %v; want the created wheel", resp.Created[0].ElementId, sym, err)
	}
	next := editElements(t, srv, &pb.EditElementsRequest{ModelHash: resp.ModelHash, Changes: []*pb.ElementChange{
		setChange(elementByID(resp.Created[0].ElementId), "declaredName", "tire"),
	}})
	if next.Error != "" || !strings.Contains(next.Content, "part tire [4]") {
		t.Fatalf("rename by id: error %q, content:\n%s", next.Error, next.Content)
	}
}

func TestEditElementsCheckChangesNothing(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, elementEditSource)
	changes := []*pb.ElementChange{
		setChange(elementNamed("Demo::Vehicle::mass"), "value", "3.0"),
		createChange("seat", elementNamed("Demo::Vehicle"), &pb.AddMemberEdit{Kind: "part", Name: "seat"}),
	}
	resp := editElements(t, srv, &pb.EditElementsRequest{ModelHash: hash, Check: true, Changes: changes})
	if resp.Error != "" {
		t.Fatalf("refused: %s", resp.Error)
	}
	if resp.ModelHash != "" || resp.Content != "" || len(resp.Documents) != 0 {
		t.Errorf("a check answered hash %q, content %q, %d documents; want none", resp.ModelHash, resp.Content, len(resp.Documents))
	}
	if len(resp.TextEdits) == 0 || len(resp.Created) != 1 || resp.Created[0].ElementId == "" {
		t.Errorf("a check reported text edits %v, created %v; want what a commit would", resp.TextEdits, resp.Created)
	}
	// The hash a commit of the same changes caches the edited model under.
	other := mustNewService(t, 10)
	committed := editElements(t, other, &pb.EditElementsRequest{ModelHash: mustParse(t, other, elementEditSource), Changes: changes})
	if committed.ModelHash == "" {
		t.Fatalf("the commit was refused: %s", committed.Error)
	}
	if _, ok := srv.cache.Peek(committed.ModelHash); ok {
		t.Error("a check cached the edited model")
	}
	if _, ok := other.cache.Peek(committed.ModelHash); !ok {
		t.Error("a commit did not cache the edited model")
	}
	cached, _ := srv.cache.Get(hash)
	if got := string(cached.Primary().Source.Bytes()); got != elementEditSource {
		t.Errorf("a check changed the cached model:\n%s", got)
	}
}

func TestEditElementsFollowsRenamesAndRemovals(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, elementEditSource)
	resp := editElements(t, srv, &pb.EditElementsRequest{ModelHash: hash, Changes: []*pb.ElementChange{
		setChange(elementNamed("Demo::Vehicle"), "declaredName", "Car"),
		// Still named as the parsed model names it.
		setChange(elementNamed("Demo::Vehicle::mass"), "value", "4.0"),
		createChange("door", elementNamed("Demo::Vehicle"), &pb.AddMemberEdit{Kind: "part", Name: "door"}),
		setChange(createdAs("door"), "declaredName", "hatch"),
		createChange("temp", createdAs("door"), &pb.AddMemberEdit{Kind: "part", Name: "temp"}),
		removeChange(createdAs("temp")),
	}})
	if resp.Error != "" {
		t.Fatalf("refused: %s (change %d)", resp.Error, resp.ChangeIndex)
	}
	for _, want := range []string{"part def Car {", "attribute mass : Real = 4.0;", "part hatch", "part car : Car;"} {
		if !strings.Contains(resp.Content, want) {
			t.Errorf("content lacks %q:\n%s", want, resp.Content)
		}
	}
	if strings.Contains(resp.Content, "temp") {
		t.Errorf("content keeps the element created and removed:\n%s", resp.Content)
	}
	if len(resp.Created) != 1 || resp.Created[0].Handle != "door" || resp.Created[0].QualifiedName != "Demo::Car::hatch" {
		t.Errorf("created = %v; want door as Demo::Car::hatch alone", resp.Created)
	}
	if len(resp.Removed) != 0 {
		t.Errorf("removed = %v; want none of the parsed model's", resp.Removed)
	}
}

func TestEditElementsRefusalsChangeNothing(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		changes []*pb.ElementChange
		failure pb.EditFailure
		index   int32
		message string
	}{
		{"unknown element", []*pb.ElementChange{
			setChange(elementNamed("Demo::Vehicle::mass"), "value", "2.0"),
			setChange(elementNamed("Demo::Vehicle::nope"), "value", "2.0"),
		}, pb.EditFailure_EDIT_FAILURE_UNKNOWN_TARGET, 1, "Demo::Vehicle::nope"},
		{"referenced removal", []*pb.ElementChange{
			setChange(elementNamed("Demo::Vehicle::mass"), "value", "2.0"),
			removeChange(elementNamed("Demo::Vehicle")),
		}, pb.EditFailure_EDIT_FAILURE_DELETE_REFERENCED, 1, ""},
		{"removed earlier", []*pb.ElementChange{
			removeChange(elementNamed("Demo::Vehicle::engine")),
			setChange(elementNamed("Demo::Vehicle::engine"), "declaredName", "motor"),
		}, pb.EditFailure_EDIT_FAILURE_UNKNOWN_TARGET, 1, "removed by an earlier change"},
		{"removed owner", []*pb.ElementChange{
			createChange("a", elementNamed("Demo"), &pb.AddMemberEdit{Kind: "part", Name: "a"}),
			createChange("b", createdAs("a"), &pb.AddMemberEdit{Kind: "part", Name: "b"}),
			removeChange(createdAs("a")),
			setChange(createdAs("b"), "declaredName", "c"),
		}, pb.EditFailure_EDIT_FAILURE_UNKNOWN_TARGET, 3, "removed by an earlier change"},
		{"unparsable value", []*pb.ElementChange{
			setChange(elementNamed("Demo::Vehicle::mass"), "value", "1 +"),
		}, pb.EditFailure_EDIT_FAILURE_INVALID_VALUE, 0, ""},
		{"unresolved type", []*pb.ElementChange{
			createChange("", elementNamed("Demo"), &pb.AddMemberEdit{Kind: "part", Name: "ghost", Type: "Missing"}),
		}, pb.EditFailure_EDIT_FAILURE_RESULT_INVALID, -1, ""},
		{"name taken", []*pb.ElementChange{
			createChange("", elementNamed("Demo"), &pb.AddMemberEdit{Kind: "part", Name: "car"}),
		}, pb.EditFailure_EDIT_FAILURE_MEMBER_NAME_TAKEN, 0, ""},
		{"library element", []*pb.ElementChange{
			setChange(elementNamed("ScalarValues::Real"), "declaredName", "Number"),
		}, pb.EditFailure_EDIT_FAILURE_UNKNOWN_TARGET, 0, "not in a document of this model"},
		{"unnamed created", []*pb.ElementChange{
			createChange("r", elementNamed("Demo::car"), &pb.AddMemberEdit{Kind: "attribute", Redefines: []string{"mass"}, Value: "2.0"}),
			setChange(createdAs("r"), "value", "3.0"),
		}, pb.EditFailure_EDIT_FAILURE_NOT_NAMED, 1, "declares no name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := mustNewService(t, 10)
			hash := mustParse(t, srv, elementEditSource)
			resp := editElements(t, srv, &pb.EditElementsRequest{ModelHash: hash, Changes: tc.changes})
			if resp.Error == "" {
				t.Fatalf("committed:\n%s", resp.Content)
			}
			if resp.Failure != tc.failure || !strings.Contains(resp.Error, tc.message) {
				t.Errorf("failure %v, error %q; want %v mentioning %q", resp.Failure, resp.Error, tc.failure, tc.message)
			}
			if tc.index != -1 && resp.ChangeIndex != tc.index {
				t.Errorf("change index = %d; want %d", resp.ChangeIndex, tc.index)
			}
			if resp.ModelHash != "" || resp.Content != "" || len(resp.Documents) != 0 || len(resp.TextEdits) != 0 || len(resp.Created) != 0 || len(resp.Removed) != 0 {
				t.Errorf("a refusal answered a report: %v", resp)
			}
			cached, _ := srv.cache.Get(hash)
			if got := string(cached.Primary().Source.Bytes()); got != elementEditSource {
				t.Errorf("a refusal changed the cached model:\n%s", got)
			}
		})
	}
}

func TestEditElementsArgumentFaults(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, elementEditSource)
	cases := []struct {
		name string
		req  *pb.EditElementsRequest
		code connect.Code
		want string
	}{
		{"no hash", &pb.EditElementsRequest{Changes: []*pb.ElementChange{removeChange(elementNamed("Demo::car"))}}, connect.CodeInvalidArgument, "model_hash"},
		{"no changes", &pb.EditElementsRequest{ModelHash: hash}, connect.CodeInvalidArgument, "changes is required"},
		{"empty change", &pb.EditElementsRequest{ModelHash: hash, Changes: []*pb.ElementChange{{}}}, connect.CodeInvalidArgument, "states no change"},
		{"unset property", &pb.EditElementsRequest{ModelHash: hash, Changes: []*pb.ElementChange{setChange(elementNamed("Demo::car"), "isAbstract", "true")}}, connect.CodeInvalidArgument, "declaredName, value and documentation"},
		{"no element", &pb.EditElementsRequest{ModelHash: hash, Changes: []*pb.ElementChange{removeChange(nil)}}, connect.CodeInvalidArgument, "remove.element is required"},
		{"unknown handle", &pb.EditElementsRequest{ModelHash: hash, Changes: []*pb.ElementChange{removeChange(createdAs("x"))}}, connect.CodeInvalidArgument, "not the handle"},
		{"handle twice", &pb.EditElementsRequest{ModelHash: hash, Changes: []*pb.ElementChange{
			createChange("x", elementNamed("Demo"), &pb.AddMemberEdit{Kind: "part", Name: "a"}),
			createChange("x", elementNamed("Demo"), &pb.AddMemberEdit{Kind: "part", Name: "b"}),
		}}, connect.CodeInvalidArgument, "already the handle"},
		{"member owner", &pb.EditElementsRequest{ModelHash: hash, Changes: []*pb.ElementChange{
			createChange("", elementNamed("Demo"), &pb.AddMemberEdit{Owner: "Demo", Kind: "part", Name: "a"}),
		}}, connect.CodeInvalidArgument, "member.owner must be unset"},
		{"no member", &pb.EditElementsRequest{ModelHash: hash, Changes: []*pb.ElementChange{createChange("", elementNamed("Demo"), nil)}}, connect.CodeInvalidArgument, "member is required"},
		{"uncached", &pb.EditElementsRequest{ModelHash: "gone", Changes: []*pb.ElementChange{removeChange(elementNamed("Demo::car"))}}, connect.CodeNotFound, "no longer cached"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := srv.EditElements(context.Background(), tc.req)
			if connect.CodeOf(err) != tc.code || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v; want %v mentioning %q", err, tc.code, tc.want)
			}
		})
	}
}

func TestEditElementsAcrossDocuments(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParsedSources(t, srv,
		"defs.sysml", "package Defs {\n\tpart def Wheel;\n}\n",
		"use.sysml", "package Use {\n\tpart w : Defs::Wheel;\n}\n")
	changes := []*pb.ElementChange{
		setChange(elementNamed("Defs::Wheel"), "declaredName", "Tire"),
		createChange("spare", elementNamed("Use"), &pb.AddMemberEdit{Kind: "part", Name: "spare", Type: "Defs::Tire"}),
		{Change: &pb.ElementChange_Create{Create: &pb.CreateElement{Document: "defs.sysml", Member: &pb.AddMemberEdit{Kind: "package", Name: "More"}}}},
	}
	if _, err := srv.EditElements(context.Background(), &pb.EditElementsRequest{ModelHash: hash, Changes: changes}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("without accept_documents: %v; want FailedPrecondition", err)
	}
	resp := editElements(t, srv, &pb.EditElementsRequest{ModelHash: hash, AcceptDocuments: true, Changes: changes})
	if resp.Error != "" {
		t.Fatalf("refused: %s (change %d)", resp.Error, resp.ChangeIndex)
	}
	if resp.Content != "" || len(resp.Documents) != 2 {
		t.Fatalf("content %q, %d documents; want the two edited documents alone", resp.Content, len(resp.Documents))
	}
	byName := map[string]string{}
	for _, doc := range resp.Documents {
		byName[doc.Name] = doc.Content
	}
	if defs := byName["defs.sysml"]; !strings.Contains(defs, "part def Tire;") || !strings.Contains(defs, "package More") {
		t.Errorf("defs.sysml:\n%s", defs)
	}
	if use := byName["use.sysml"]; !strings.Contains(use, "part w : Defs::Tire;") || !strings.Contains(use, "part spare : Defs::Tire;") {
		t.Errorf("use.sysml:\n%s", use)
	}
	rootless := []*pb.ElementChange{{Change: &pb.ElementChange_Create{Create: &pb.CreateElement{Member: &pb.AddMemberEdit{Kind: "package", Name: "P"}}}}}
	if _, err := srv.EditElements(context.Background(), &pb.EditElementsRequest{ModelHash: hash, AcceptDocuments: true, Changes: rootless}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a root element without a document: %v; want InvalidArgument", err)
	}
}

func TestEditElementsReplacesDocumentationAndRepeatedValues(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, "package P {\n\tprivate import ScalarValues::*;\n\tpart def A {\n\t\tdoc /* old */\n\t\tattribute mass : Real = 1.0;\n\t}\n}")
	resp := editElements(t, srv, &pb.EditElementsRequest{ModelHash: hash, Changes: []*pb.ElementChange{
		setChange(elementNamed("P::A"), "documentation", "new"),
		setChange(elementNamed("P::A::mass"), "value", "2.5"),
		setChange(elementNamed("P::A::mass"), "value", "3.5"),
		setChange(elementNamed("P::A::mass"), "declaredName", "m"),
		setChange(elementNamed("P::A::mass"), "value", "4.5"),
		setChange(elementNamed("P::A::mass"), "value", "5.5"),
	}})
	if resp.Error != "" {
		t.Fatalf("refused: %s (change %d)", resp.Error, resp.ChangeIndex)
	}
	if !strings.Contains(resp.Content, "new") || strings.Contains(resp.Content, "old") || !strings.Contains(resp.Content, "attribute m : Real = 5.5;") {
		t.Errorf("content:\n%s", resp.Content)
	}
	twice := editElements(t, srv, &pb.EditElementsRequest{ModelHash: hash, Check: true, Changes: []*pb.ElementChange{
		setChange(elementNamed("P::A::mass"), "value", "2.5"),
		setChange(elementNamed("P::A::mass"), "value", "3.5"),
	}})
	if twice.Error != "" {
		t.Fatalf("a value set twice is refused: %s (change %d)", twice.Error, twice.ChangeIndex)
	}
}

func TestEditElementsReportsOnlyTheElementsItLeft(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, elementEditSource)
	resp := editElements(t, srv, &pb.EditElementsRequest{ModelHash: hash, Changes: []*pb.ElementChange{
		createChange("", elementNamed("Demo::car"), &pb.AddMemberEdit{Kind: "attribute", Redefines: []string{"Vehicle::mass"}}),
		removeChange(elementNamed("Demo::car")),
	}})
	if resp.Error != "" || len(resp.Created) != 0 {
		t.Fatalf("error %q, created %v; want no created element: its owner was removed", resp.Error, resp.Created)
	}
	hash = mustParse(t, srv, "package P {\n\taction def Run;\n\taction run : Run;\n\tpart def A;\n}")
	resp = editElements(t, srv, &pb.EditElementsRequest{ModelHash: hash, Changes: []*pb.ElementChange{
		createChange("p", elementNamed("P::A"), &pb.AddMemberEdit{Kind: "perform", Name: "P::run"}),
	}})
	if resp.Error != "" || !strings.Contains(resp.Content, "perform P::run;") {
		t.Fatalf("error %q, content:\n%s", resp.Error, resp.Content)
	}
	if len(resp.Created) != 1 || resp.Created[0].Handle != "p" || resp.Created[0].QualifiedName != "" || resp.Created[0].ElementId != "" {
		t.Errorf("created = %v; want the handle alone: a performed reference declares no name", resp.Created)
	}
}
