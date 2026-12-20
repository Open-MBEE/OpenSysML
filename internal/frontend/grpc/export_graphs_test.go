package grpc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis/modelform"
)

func behaviorModel(t *testing.T, srv *Service) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("..", "..", "..", "conformance", "fixtures", "behavior.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := parseContent(t, srv, string(content))
	return parsed.ModelHash
}

func TestExportGraphsWritesTheCanonicalForm(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	closeAtEnd(t, srv)
	hash := behaviorModel(t, srv)

	for _, subject := range []string{"Test::race", "Test::Machine"} {
		resp, err := srv.ExportGraphs(context.Background(), &pb.ExportGraphsRequest{ModelHash: hash, Subject: subject})
		if err != nil {
			t.Fatalf("ExportGraphs %s: %v", subject, err)
		}
		if resp.Version != modelform.GraphsVersion || resp.Subject != subject {
			t.Errorf("%s: version %d subject %q, want %d and %q", subject, resp.Version, resp.Subject, modelform.GraphsVersion, subject)
		}
		if !strings.HasSuffix(resp.Content, "\n") || strings.HasSuffix(resp.Content, "\n\n") {
			t.Errorf("%s: content must end in exactly one newline: %q", subject, resp.Content[len(resp.Content)-3:])
		}
		var graphs modelform.Graphs
		if err := json.Unmarshal([]byte(resp.Content), &graphs); err != nil {
			t.Fatalf("%s: content is not graphs JSON: %v", subject, err)
		}
		if graphs.Version != modelform.GraphsVersion || graphs.Subject != subject {
			t.Errorf("%s: JSON says version %d subject %q", subject, graphs.Version, graphs.Subject)
		}
		switch subject {
		case "Test::race":
			if len(graphs.Actions) != 1 || len(graphs.States) != 0 {
				t.Errorf("%s: %d actions and %d states, want one action", subject, len(graphs.Actions), len(graphs.States))
			}
		case "Test::Machine":
			if len(graphs.Actions) != 0 || len(graphs.States) != 1 {
				t.Errorf("%s: %d actions and %d states, want one state machine", subject, len(graphs.Actions), len(graphs.States))
			}
		}
	}

	again, err := srv.ExportGraphs(context.Background(), &pb.ExportGraphsRequest{ModelHash: hash, Subject: "Test::race"})
	if err != nil {
		t.Fatal(err)
	}
	first, _ := srv.ExportGraphs(context.Background(), &pb.ExportGraphsRequest{ModelHash: hash, Subject: "Test::race"})
	if again.Content != first.Content {
		t.Error("two exports of one subject differ; the form must be deterministic")
	}
}

func TestExportGraphsRefusals(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	closeAtEnd(t, srv)
	hash := behaviorModel(t, srv)

	tests := []struct {
		name    string
		req     *pb.ExportGraphsRequest
		code    connect.Code
		message string
	}{
		{"unknown model", &pb.ExportGraphsRequest{ModelHash: "nope", Subject: "Test::race"}, connect.CodeNotFound, "nope"},
		{"no subject", &pb.ExportGraphsRequest{ModelHash: hash}, connect.CodeInvalidArgument, "subject is required"},
		{"unknown subject", &pb.ExportGraphsRequest{ModelHash: hash, Subject: "Test::Missing"}, connect.CodeNotFound, "symbol not found: Test::Missing"},
		{"not a behavior", &pb.ExportGraphsRequest{ModelHash: hash, Subject: "Test"}, connect.CodeInvalidArgument,
			"invalid_argument: no lowered graph for the package Test: the subject must be an action or a state machine"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := srv.ExportGraphs(context.Background(), test.req)
			if connect.CodeOf(err) != test.code {
				t.Fatalf("status = %s, want %s: %v", connect.CodeOf(err), test.code, err)
			}
			if err == nil || !strings.HasSuffix(err.Error(), test.message) {
				t.Errorf("error %v does not end in %q", err, test.message)
			}
		})
	}
}

// A subject asked for by another spelling than the refusal writes (an id at any
// depth, a short name, an inherited member's name) keeps that spelling in front.
func TestExportGraphsRefusalKeepsTheRequestedID(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	closeAtEnd(t, srv)
	parsed, _ := parseContent(t, srv, `package P {
		part def <C> Car { part wheel; }
		alias Auto for Car;
		part def Sub :> Car;
		part def A { part : A { part x { part : A { part y; } } } }
		part def B { part { part { part 'a::b'; } } }
	}`)
	const reason = ": the subject must be an action or a state machine"
	tests := []struct{ subject, want string }{
		{"P::Car", "no lowered graph for the part definition P::Car"},
		{"P::C", "P::C: no lowered graph for the part definition P::Car"},
		{"P::Auto", "no lowered graph for the alias P::Auto"},
		{"P::Sub::wheel", "P::Sub::wheel: no lowered graph for the part usage P::Car::wheel"},
		{"P::A::@0", "P::A::@0: no lowered graph for the unnamed part usage of P::A"},
		{"P::A::@0::x", "P::A::@0::x: no lowered graph for the part usage x of an unnamed part usage of P::A"},
		{"P::A::@0::x::@0", "P::A::@0::x::@0: no lowered graph for the unnamed part usage of the part usage x of an unnamed part usage of P::A"},
		{"P::A::@0::x::@0::y", "P::A::@0::x::@0::y: no lowered graph for the part usage y of an unnamed part usage of the part usage x of an unnamed part usage of P::A"},
		{"P::B::@0::@0", "P::B::@0::@0: no lowered graph for the unnamed part usage of an unnamed part usage of P::B"},
		{"P::B::@0::@0::'a::b'", "P::B::@0::@0::'a::b': no lowered graph for the part usage 'a::b' of an unnamed part usage of an unnamed part usage of P::B"},
	}
	for _, test := range tests {
		_, err := srv.ExportGraphs(context.Background(), &pb.ExportGraphsRequest{ModelHash: parsed.ModelHash, Subject: test.subject})
		if want := "invalid_argument: " + test.want + reason; err == nil || err.Error() != want {
			t.Errorf("%s: error = %v, want %s", test.subject, err, want)
		}
	}
}

// A state without a body and a transition are refused in words, like on the CLI.
func TestExportGraphsRefusesAVertexOrAnEdgeOfAMachine(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	closeAtEnd(t, srv)
	parsed, _ := parseContent(t, srv, `package P {
		state def Machine { state off; state on; transition off_on first off then on; }
		part def Sig;
		part p;
		action def Notify { send new Sig() to p { action inner; } }
	}`)
	for subject, want := range map[string]string{
		"P::Machine::off":    "invalid_argument: no lowered graph for the state usage P::Machine::off: a state declared without a body is a vertex of its owner's graph",
		"P::Machine::off_on": "invalid_argument: no lowered graph for the action usage P::Machine::off_on: a transition is an edge of its owner's graph",
		"P::Notify::@0":      "invalid_argument: P::Notify::@0: no lowered graph for the unnamed action usage of P::Notify: it is lowered as part of its owner's graph",
	} {
		_, err := srv.ExportGraphs(context.Background(), &pb.ExportGraphsRequest{ModelHash: parsed.ModelHash, Subject: subject})
		if err == nil || err.Error() != want {
			t.Errorf("%s: error = %v, want %s", subject, err, want)
		}
	}
}

// A name the model declares twice denotes no one behavior, so neither graph
// is exported for it; a name of the model's shadows the library's.
func TestExportGraphsRefusesAnAmbiguousSubject(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	closeAtEnd(t, srv)
	parsed, _ := parseContent(t, srv, `package P {
    action Run { action a; }
    action Run { action b; }
    action Base { action c; }
}
`)
	_, err := srv.ExportGraphs(context.Background(), &pb.ExportGraphsRequest{ModelHash: parsed.ModelHash, Subject: "P::Run"})
	if connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "P::Run is ambiguous") {
		t.Fatalf("ambiguous subject: status %s: %v", connect.CodeOf(err), err)
	}
	resp, err := srv.ExportGraphs(context.Background(), &pb.ExportGraphsRequest{ModelHash: parsed.ModelHash, Subject: "P::Base"})
	if err != nil {
		t.Fatalf("P::Base: %v", err)
	}
	if resp.Subject != "P::Base" {
		t.Errorf("subject = %q", resp.Subject)
	}
}
