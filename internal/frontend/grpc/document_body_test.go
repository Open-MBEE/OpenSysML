package grpc

import (
	"context"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// ParseSources checks a document's prose body against the sources it was given:
// a body whose links resolve is clean, and one naming no element is reported there.
func TestParseSourcesChecksADocumentProseBody(t *testing.T) {
	srv := mustNewService(t, 10)
	defer srv.Close()
	const model = `package Demo {
	private import DocumentQueries::*;
	part def Telescope { part mount; }
	part telescope : Telescope;
	part def MassReport :> Document {
		:>> title = "Telescope Mass Report";
		rep language "markdown" /* The mount is at [](sysml:telescope.TARGET). */
	}
}`
	parse := func(target string) []*pb.Diagnostic {
		t.Helper()
		resp, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{
			Documents: inlineDocuments("report.sysml", strings.Replace(model, "TARGET", target, 1)),
		})
		if err != nil {
			t.Fatalf("ParseSources: %v", err)
		}
		return resp.Diagnostics
	}
	if diagnostics := parse("mount"); len(diagnostics) != 0 {
		t.Errorf("a body whose link resolves is reported: %s", diagnostics[0].Message)
	}
	diagnostics := parse("missing")
	if len(diagnostics) != 1 || diagnostics[0].Code == "document-plan-invalid-context" || !strings.Contains(diagnostics[0].Message, "missing") {
		t.Errorf("a body linking no element answered %v, want the one diagnostic naming the link", diagnostics)
	}
}

// An edit of a model holding a document's prose body is validated with the body
// read, so adding a member or renaming one the body links is not refused.
func TestApplyEditsKeepsADocumentProseBodyReadable(t *testing.T) {
	srv := mustNewService(t, 10)
	hash := mustParsedModel(t, srv, `package Demo {
	private import DocumentQueries::*;
	part def Telescope { part mount; }
	part telescope : Telescope;
	part def MassReport :> Document {
		:>> title = "Telescope Mass Report";
		rep language "markdown" /* The mount is at [](sysml:telescope.mount). */
	}
}
`)
	for name, op := range map[string]*pb.EditOperation{
		"add_member": addMemberOp("Demo::Telescope", "part", "tube"),
		"rename": {Operation: &pb.EditOperation_Rename{
			Rename: &pb.RenameEdit{Target: "Demo::Telescope", NewName: "Scope"},
		}},
	} {
		resp, err := srv.ApplyEdits(context.Background(), &pb.ApplyEditsRequest{ModelHash: hash, Operations: []*pb.EditOperation{op}})
		if err != nil {
			t.Fatalf("%s: ApplyEdits: %v", name, err)
		}
		if resp.Error != "" {
			t.Errorf("%s refused: %s", name, resp.Error)
		}
	}
}
