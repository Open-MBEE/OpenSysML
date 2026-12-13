package grpc

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/symbolfacts"
)

const quotedPositionalModel = `package 'HL Requirements' {
	part def A;
	part def B;
	part;
}`

const quotedPositionalOwnersModel = `package 'Quoted Owners' {
	part def A;
	part '@1' { attribute named; attribute; }
	part { part inner; part; }
	package 'it\'s' { part; }
	package 'a::b' { part; }
}`

func evaluateSubject(t *testing.T, srv *Service, hash, subject string) *pb.EvaluateResponse {
	t.Helper()
	resp, err := srv.Evaluate(context.Background(), &pb.EvaluateRequest{ModelHash: hash, Expression: "1", SubjectSymbolId: subject})
	if err != nil {
		t.Fatalf("Evaluate(subject %s): %v", subject, err)
	}
	return resp
}

// A positional id resolves in the notation-legal spelling of its owner ('HL Requirements'::@2)
// as it does in the recorded one, for an Evaluate subject and an ElementProperties element.
func TestQuotedPositionalIDResolves(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, quotedPositionalModel)
	r := &elementPropertiesReader{t: t, srv: srv, hash: hash}
	for _, id := range []string{"'HL Requirements'::@2", "HL Requirements::@2"} {
		if resp := evaluateSubject(t, srv, hash, id); resp.Error != "" || resp.Result.GetIntValue() != 1 {
			t.Errorf("Evaluate(subject %s) = %v, want 1", id, resp)
		}
		if resp := r.read(id, "name"); resp.Error != "" || resp.Element.GetMetaclass() != "PartUsage" || resp.Element.GetId() != r.read("HL Requirements::@2", "name").Element.GetId() {
			t.Errorf("ElementProperties(%s) = %v error %q, want the unnamed part", id, resp.Element, resp.Error)
		}
		if sym := getSymbol(t, srv, hash, id); sym.Kind != "partUsage" || sym.Name != "" {
			t.Errorf("GetSymbol(%s) = %s %q, want the unnamed part", id, sym.Kind, sym.Name)
		}
	}
	for _, id := range []string{"'HL Requirements'::@3", "'HL Requirements'::'@2'", "'HL Requirements::@2'"} {
		if resp := evaluateSubject(t, srv, hash, id); resp.Error == "" {
			t.Errorf("Evaluate(subject %s) resolved, want subject not found", id)
		}
	}
}

// Only owner names are unquoted: a member named '@1' stays apart from the unnamed member
// at that position, and an owner whose name needs escapes or holds `::` is still found.
func TestQuotedPositionalIDKeepsNamedMembersApart(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, quotedPositionalOwnersModel)
	for id, want := range map[string]string{
		"'Quoted Owners'::'@1'":        "Quoted Owners::'@1'",
		"'Quoted Owners'::'@1'::@1":    "Quoted Owners::'@1'::@1",
		"'Quoted Owners'::@2":          "Quoted Owners::@2",
		"'Quoted Owners'::@2::@1":      "Quoted Owners::@2::@1",
		`'Quoted Owners'::'it\'s'::@0`: "Quoted Owners::it's::@0",
		"'Quoted Owners'::'a::b'::@0":  "Quoted Owners::'a::b'::@0",
		"'Quoted Owners'::'@1'::named": "Quoted Owners::'@1'::named",
		"'Quoted Owners'::@2::inner":   "Quoted Owners::@2::inner",
		"Quoted Owners::'@1'::@1":      "Quoted Owners::'@1'::@1",
		"Quoted Owners::'a::b'::@0":    "Quoted Owners::'a::b'::@0",
		"'Quoted Owners'::A":           "Quoted Owners::A",
		"'Quoted Owners'::it's::@0":    "Quoted Owners::it's::@0",
	} {
		resp, err := srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: hash, SymbolId: id})
		if err != nil {
			t.Fatalf("GetSymbol(%s): %v", id, err)
		}
		if resp.Symbol.GetId() != want {
			t.Errorf("GetSymbol(%s) = %q (%s), want %q", id, resp.Symbol.GetId(), resp.Error, want)
		}
		if resp := evaluateSubject(t, srv, hash, id); resp.Error != "" {
			t.Errorf("Evaluate(subject %s): %s", id, resp.Error)
		}
	}
}

// A member declared '@1' answers to @1 before the unnamed member at that position, however
// the owner is spelled.
func TestQuotedPositionalIDReadsADeclaredNameFirst(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, "package 'Named Like' { part '@1' { attribute mass = 3; } part { attribute mass = 4; } }")
	for _, id := range []string{"Named Like::@1", "'Named Like'::@1", "'Named Like'::'@1'"} {
		resp, err := srv.Evaluate(context.Background(), &pb.EvaluateRequest{ModelHash: hash, Expression: "mass", SubjectSymbolId: id})
		if err != nil {
			t.Fatalf("Evaluate(subject %s): %v", id, err)
		}
		if resp.Error != "" || resp.Result.GetIntValue() != 3 {
			t.Errorf("Evaluate(subject %s, mass) = %v error %q, want 3", id, resp.Result, resp.Error)
		}
	}
	// A quoted owner holding `::` is one name, not the path of that spelling.
	hash = mustParse(t, srv, "package A { package B { part '@0' { attribute mass = 5; } } }\npackage 'A::B' { part { attribute mass = 6; } }")
	for id, want := range map[string]int64{"A::B::@0": 5, "'A::B'::@0": 6} {
		resp, err := srv.Evaluate(context.Background(), &pb.EvaluateRequest{ModelHash: hash, Expression: "mass", SubjectSymbolId: id})
		if err != nil {
			t.Fatalf("Evaluate(subject %s): %v", id, err)
		}
		if resp.Error != "" || resp.Result.GetIntValue() != want {
			t.Errorf("Evaluate(subject %s, mass) = %v error %q, want %d", id, resp.Result, resp.Error, want)
		}
	}
}

const quotedPositionalQueryModel = `package 'HL Requirements' {
	part def A;
	part { part inner; }
}
package Q {
	private import DocumentQueries::*;
	private import KerML::Root::Element;

	calc def Members :> Query {
		in root : Element;
		Project(source = Descendants(source = root, maxDepth = 1), properties = ("name"))
	}
}`

// A read that states an element id takes it exactly as reported. The quoted spelling of an
// owner is refused there, and the refusal names the id the element is reported under.
func TestQuotedPositionalIDReadAsAnElementIDNamesTheRecordedSpelling(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, quotedPositionalQueryModel)
	const quoted, recorded = "'HL Requirements'::@1", "HL Requirements::@1"
	wantError := func(what, got string) {
		t.Helper()
		if !strings.Contains(got, quoted+": the element is reported under the id "+recorded) {
			t.Errorf("%s error = %q, want it to name the recorded spelling %s", what, got, recorded)
		}
	}

	sym, err := srv.GetSymbol(ctx, &pb.GetSymbolRequest{ModelHash: hash, SymbolId: quoted, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID})
	if err != nil {
		t.Fatalf("GetSymbol: %v", err)
	}
	wantError("GetSymbol(element id)", sym.Error)
	member, err := srv.GetSymbol(ctx, &pb.GetSymbolRequest{ModelHash: hash, SymbolId: "HL Requirements::A", MemberOf: quoted})
	if err != nil {
		t.Fatalf("GetSymbol(member_of): %v", err)
	}
	wantError("GetSymbol(member_of)", member.Error)
	props, err := srv.GetElementProperties(ctx, &pb.GetElementPropertiesRequest{ModelHash: hash, ElementId: quoted, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID})
	if err != nil {
		t.Fatalf("GetElementProperties: %v", err)
	}
	wantError("GetElementProperties(element id)", props.Error)

	run := func(id string) error {
		_, err := srv.RunDocumentQuery(ctx, &pb.RunDocumentQueryRequest{
			ModelHash: hash, QueryId: "Q::Members",
			Bindings: []*pb.DocumentQueryBinding{binding("root", element(id))},
		})
		return err
	}
	if err := run(recorded); err != nil {
		t.Errorf("RunDocumentQuery(root = %s): %v", recorded, err)
	}
	err = run(quoted)
	var unrecorded *symbolfacts.UnrecordedIDError
	if connect.CodeOf(err) != connect.CodeInvalidArgument || !errors.As(err, &unrecorded) || unrecorded.Recorded != recorded {
		t.Errorf("RunDocumentQuery(root = %s) = %v, want INVALID_ARGUMENT naming the recorded spelling %s", quoted, err, recorded)
	}
	// An id no element is reported under in either spelling is the plain refusal.
	if err := run("'HL Requirements'::@9"); connect.CodeOf(err) != connect.CodeInvalidArgument || errors.As(err, &unrecorded) {
		t.Errorf("RunDocumentQuery(root = 'HL Requirements'::@9) = %v, want the plain INVALID_ARGUMENT", err)
	}
}
