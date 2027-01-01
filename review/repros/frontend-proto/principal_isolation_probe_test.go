//go:build review_repro

package repro

import (
	"context"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/guard"
)

// The guard layer places the authenticated principal in ctx for handlers to key
// per-caller state by. The gRPC Service ignores it: two principals parsing the
// same content share the cached model and one can read the other's held object.
func TestPrincipalsShareCacheAndHeldObjects(t *testing.T) {
	srv, err := grpc.NewService(8, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	alice := guard.WithPrincipal(context.Background(), guard.Principal{Subject: "alice", Source: "test"})
	bob := guard.WithPrincipal(context.Background(), guard.Principal{Subject: "bob", Source: "test"})
	const model = "package P { part def A; part car : A; }"
	a, err := srv.ParseFile(alice, &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: model}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := srv.ParseFile(bob, &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: model}})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("alice hash=%s bob hash=%s", a.ModelHash, b.ModelHash)
	if a.ModelHash != b.ModelHash {
		t.Log("principals have distinct cache keys; no isolation finding")
		return
	}
	inst, err := srv.Instantiate(alice, &pb.InstantiateRequest{ModelHash: a.ModelHash, SymbolId: "P::car"})
	if err != nil || inst.GetError() != "" {
		t.Fatalf("alice Instantiate: %v %v", err, inst)
	}
	paths, err := srv.InstancePaths(bob, &pb.InstancePathsRequest{
		ModelHash: b.ModelHash,
		Object:    &pb.DocumentObject{InstanceId: inst.GetInstance().GetId()},
	})
	if err != nil || paths.GetError() != "" {
		t.Fatalf("bob InstancePaths: %v %v", err, paths)
	}
	if len(paths.GetPaths()) > 0 {
		t.Errorf("bob read alice's held object #%d via shared cached model: paths=%v", inst.GetInstance().GetId(), paths.GetPaths())
	}
}
