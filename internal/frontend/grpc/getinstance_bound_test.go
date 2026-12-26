package grpc

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// nestedLeavesModel puts nine objects under each leaf, so one fetch makes several.
const nestedLeavesModel = `part def Pin;
part def Bit { part pin : Pin; }
part def Core { part bits : Bit [4]; }
part def Leaf { part core : Core; }
part graphRoot {
	part leaves : Leaf [600];
}
part def Spare { part pins : Pin [4]; }
part spare : Spare;`

// heldCount is how many objects the service holds for the model.
func heldCount(t *testing.T, srv *Service, hash string) int {
	t.Helper()
	cached, ok := srv.cache.Get(hash)
	if !ok {
		t.Fatalf("model %s is not cached", hash)
	}
	return srv.objects(context.Background(), cached).rt.InstanceCount()
}

// A fetch that runs into the held-objects bound keeps none of the objects it
// made on the way, so the room left is still there for what fits.
func TestGetInstance_PastTheHeldBoundHoldsNothingMore(t *testing.T) {
	// The bound leaves room for five objects past the graph; a leaf's fetch makes nine.
	unbounded := mustNewService(t, 10)
	hash, _ := parseAndInstantiate(t, unbounded, nestedLeavesModel, "graphRoot")
	t.Setenv(HeldObjectsEnvVar, strconv.Itoa(heldCount(t, unbounded, hash)+5))
	srv := mustNewService(t, 10)
	hash, resp := parseAndInstantiate(t, srv, nestedLeavesModel, "graphRoot")
	ids, positions := omittedLeaves(t, resp)
	before := heldCount(t, srv, hash)
	for _, object := range []*pb.DocumentObject{
		{InstanceId: ids[0]},
		{Path: "graphRoot.leaves[" + strconv.Itoa(positions[1]) + "]"},
		{Path: "graphRoot.leaves[" + strconv.Itoa(positions[2]) + "].core.bits[4].pin"},
		{InstanceId: ids[3]},
		{InstanceId: ids[4]},
	} {
		_, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: hash, Object: object})
		if connect.CodeOf(err) != connect.CodeResourceExhausted || !strings.Contains(err.Error(), "holds "+strconv.Itoa(before)+" objects") {
			t.Errorf("GetInstance(%v) = %v, want RESOURCE_EXHAUSTED naming the %d objects held", object, err, before)
		}
		if after := heldCount(t, srv, hash); after != before {
			t.Fatalf("a failed GetInstance(%v) left %d objects held, want the %d before it", object, after, before)
		}
	}
	// The room the failed fetches left is still there for an instantiation needing it.
	spare, err := srv.Instantiate(context.Background(), &pb.InstantiateRequest{ModelHash: hash, SymbolId: "spare"})
	if err != nil || spare.Error != "" || len(spare.Instances) != 5 {
		t.Fatalf("Instantiate(spare) = %d instances, %v %s; want its 5", len(spare.GetInstances()), err, spare.GetError())
	}
}

// An id reserved for an object the bound leaves no room to make is refused for
// the bound, as its path is, not reported as an id no object has.
func TestGetInstance_ReservedIDAtTheHeldBoundIsExhausted(t *testing.T) {
	const model = "part def Leaf;\npart graphRoot { part leaves : Leaf [1100]; }"
	t.Setenv(HeldObjectsEnvVar, "1001")
	srv := mustNewService(t, 10)
	hash, resp := parseAndInstantiate(t, srv, model, "graphRoot")
	ids, positions := omittedLeaves(t, resp)
	last := len(ids) - 1
	for _, object := range []*pb.DocumentObject{
		{InstanceId: ids[last]},
		{Path: "#" + strconv.FormatInt(ids[last], 10)},
		{Path: "graphRoot.leaves[" + strconv.Itoa(positions[last]) + "]"},
	} {
		_, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: hash, Object: object})
		if connect.CodeOf(err) != connect.CodeResourceExhausted || !strings.Contains(err.Error(), HeldObjectsEnvVar) {
			t.Errorf("GetInstance(%v) = %v, want RESOURCE_EXHAUSTED naming %s", object, err, HeldObjectsEnvVar)
		}
	}
	// An id past every reservation is still an id no object has.
	_, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: hash, Object: &pb.DocumentObject{InstanceId: ids[last] + 1}})
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("GetInstance past the reserved ids = %v, want NOT_FOUND", err)
	}
}
