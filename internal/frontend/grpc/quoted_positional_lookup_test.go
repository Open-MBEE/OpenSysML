package grpc

import (
	"context"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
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
