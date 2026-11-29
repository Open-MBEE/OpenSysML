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
