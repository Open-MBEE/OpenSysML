package grpc

import (
	"context"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// An edit of a model holding a document's prose body is validated with the body
// read, so adding a member or renaming one the body links is not refused.
func TestApplyEditsKeepsADocumentProseBodyReadable(t *testing.T) {
	t.Parallel()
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
