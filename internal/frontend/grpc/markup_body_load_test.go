package grpc

import (
	"context"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

const markupBodyModel = `package Demo {
	private import DocumentQueries::*;
	part def Telescope { part mount; }
	part telescope : Telescope;
	part def MassReport :> Document {
		:>> title = "Telescope Mass Report";
		rep language "markdown" /* The mount is at [](sysml:telescope.%s). */
	}
}`

// TestParseFile_PlansMarkupBodies pins that loading a model plans its
// documents' prose bodies from the documents' text, as the CLI does: a sound
// body loads clean, and a body naming an element the model lacks is reported
// as that, not as a planner without its inputs.
func TestParseFile_PlansMarkupBodies(t *testing.T) {
	srv := mustNewService(t, 10)
	load := func(member string) []*pb.Diagnostic {
		t.Helper()
		parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
			Source: &pb.ParseFileRequest_Content{Content: strings.Replace(markupBodyModel, "%s", member, 1)},
		})
		if err != nil {
			t.Fatalf("ParseFile: %v", err)
		}
		return parsed.Diagnostics
	}
	if diagnostics := load("mount"); len(diagnostics) != 0 {
		t.Errorf("a sound body loaded with %v, want no diagnostics", diagnostics)
	}
	diagnostics := load("mirror")
	if len(diagnostics) != 1 || !strings.Contains(diagnostics[0].Message, "mirror") {
		t.Errorf("a body naming a missing element loaded with %v, want the one diagnostic naming it", diagnostics)
	}
}
