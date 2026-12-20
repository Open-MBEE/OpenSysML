package grpc

import (
	"context"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
)

func TestUserLibraryVerificationAcceptsDocumentQualifiedObjectID(t *testing.T) {
	const library = `package Shared {
		action def Move;
		part def Vehicle {
			attribute speed : ScalarValues::Integer = 5;
			constraint moving { speed > 0 }
			perform action move : Move;
		}
	}`
	const doc = "project.sysml"
	srv := userLibraryService(t, "shared.sysml", library)
	hash := mustParsedSources(t, srv, doc, "part : Shared::Vehicle;")
	id := naming.Positional(naming.DocumentSegment(doc), 0)
	ctx := context.Background()
	t.Run("subject", func(t *testing.T) {
		resp, err := srv.VerifyConstraint(ctx, &pb.VerifyConstraintRequest{
			ModelHash: hash, SymbolId: "Shared::Vehicle::moving", SubjectSymbolId: id,
		})
		if err != nil || resp.GetError() != "" || !resp.GetVerdict().GetHolds() {
			t.Fatalf("VerifyConstraint: %v; %v", resp, err)
		}
	})
	t.Run("performer", func(t *testing.T) {
		resp := executeActionOn(t, srv, hash, "Shared::Move", id, nil, nil)
		if resp.GetError() != "" || resp.GetPerformerAttributes()["this.speed"].GetIntValue() != 5 {
			t.Fatalf("ExecuteAction: %v", resp)
		}
	})
}
