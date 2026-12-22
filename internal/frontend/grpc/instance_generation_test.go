package grpc

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/reflect/protoreflect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// twoWheelsModel holds two objects of one type, so a reloaded model can give
// the second the id the first had before.
const twoWheelsModel = `part def Wheel;
part left : Wheel;
part right : Wheel;`

// Every object a population holds is answered with its generation, nonzero and
// the same for all of them.
func TestInstantiate_AnswersThePopulationGeneration(t *testing.T) {
	srv := mustNewService(t, 10)
	hash, left := parseAndInstantiate(t, srv, twoWheelsModel, "left")
	generation := left.Instance.GetGeneration()
	if generation == 0 {
		t.Fatalf("Instantiate(left) answered generation 0, want the population's")
	}
	right, err := srv.Instantiate(context.Background(), &pb.InstantiateRequest{ModelHash: hash, SymbolId: "right"})
	if err != nil || right.Error != "" {
		t.Fatalf("Instantiate(right) = %v %s", err, right.GetError())
	}
	for _, inst := range append(left.Instances, right.Instances...) {
		if inst.Generation != generation {
			t.Errorf("object #%d answered generation %d, want %d", inst.Id, inst.Generation, generation)
		}
	}
	fetched, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: hash, Object: &pb.DocumentObject{InstanceId: left.Instance.Id, Generation: generation}})
	if err != nil || fetched.Instance.GetGeneration() != generation {
		t.Fatalf("GetInstance by its generation = %v, %v; want generation %d", fetched.GetInstance(), err, generation)
	}
	paths, err := srv.InstancePaths(context.Background(), &pb.InstancePathsRequest{ModelHash: hash, Object: &pb.DocumentObject{InstanceId: left.Instance.Id, Generation: generation}})
	if err != nil || paths.Generation != generation || len(paths.Paths) != 1 {
		t.Fatalf("InstancePaths by its generation = %v, %v; want one path in generation %d", paths, err, generation)
	}
}

// An object kept across an eviction and reload of the same source names a
// population that no longer exists: its id, now another object's, is refused
// rather than resolved to that object.
func TestHeldLookups_RefuseAReferenceFromAnEvictedPopulation(t *testing.T) {
	srv := mustNewService(t, 1)
	hash, left := parseAndInstantiate(t, srv, twoWheelsModel, "left")
	stale := &pb.DocumentObject{InstanceId: left.Instance.Id, Generation: left.Instance.Generation}

	mustParse(t, srv, "part def Other;")
	if _, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: hash, Object: stale}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("GetInstance after eviction = %v, want the model NOT_FOUND", err)
	}
	reloaded, right := parseAndInstantiate(t, srv, twoWheelsModel, "right")
	if reloaded != hash || right.Instance.Id != left.Instance.Id {
		t.Fatalf("reload answered %s #%d, want %s #%d: the fixture no longer reuses the id", reloaded, right.Instance.Id, hash, left.Instance.Id)
	}
	if right.Instance.Generation == 0 || right.Instance.Generation == left.Instance.Generation {
		t.Fatalf("reloaded population answered generation %d, want a nonzero one other than %d", right.Instance.Generation, left.Instance.Generation)
	}
	for _, object := range []*pb.DocumentObject{stale, {Path: "#" + strconv.FormatInt(stale.InstanceId, 10), Generation: stale.Generation}, {Path: "left", Generation: stale.Generation}} {
		_, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: hash, Object: object})
		wantStale(t, "GetInstance", object, err)
		_, err = srv.InstancePaths(context.Background(), &pb.InstancePathsRequest{ModelHash: hash, Object: object})
		wantStale(t, "InstancePaths", object, err)
	}
	// A reference without a generation names whatever the population holds now, as before.
	fetched, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: hash, Object: &pb.DocumentObject{InstanceId: stale.InstanceId}})
	if err != nil || fetched.Instance.GetTypeSymbolId() != right.Instance.TypeSymbolId {
		t.Fatalf("GetInstance by bare id = %v, %v; want the reloaded population's object", fetched.GetInstance(), err)
	}
}

func wantStale(t *testing.T, rpc string, object *pb.DocumentObject, err error) {
	t.Helper()
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "stale object reference") {
		t.Errorf("%s(%v) = %v, want FAILED_PRECONDITION naming a stale object reference", rpc, object, err)
	}
}

// Objects a request makes and drops belong to no population.
func TestValidateInstance_AnswersTransientObjectsWithoutAGeneration(t *testing.T) {
	srv := mustNewService(t, 10)
	hash, _ := parseAndInstantiate(t, srv, twoWheelsModel, "left")
	resp, err := srv.ValidateInstance(context.Background(), &pb.ValidateInstanceRequest{ModelHash: hash, SymbolId: "right"})
	if err != nil {
		t.Fatalf("ValidateInstance: %v", err)
	}
	for _, inst := range resp.Instances {
		if inst.Generation != 0 {
			t.Errorf("validation object #%d answered generation %d, want 0", inst.Id, inst.Generation)
		}
	}
}

// At the held-objects bound, where fetching an object's graph fails, its paths
// are still listed by id and generation: the service checks the generation
// itself, so a typed lookup needs no fetch to prove which object it names.
func TestInstancePaths_ByGenerationAtTheHeldBound(t *testing.T) {
	unbounded := mustNewService(t, 10)
	hash, _ := parseAndInstantiate(t, unbounded, nestedLeavesModel, "graphRoot")
	t.Setenv(HeldObjectsEnvVar, strconv.Itoa(heldCount(t, unbounded, hash)+5))
	srv := mustNewService(t, 10)
	hash, resp := parseAndInstantiate(t, srv, nestedLeavesModel, "graphRoot")
	ids, _ := omittedLeaves(t, resp)
	object := &pb.DocumentObject{InstanceId: ids[0], Generation: resp.Instance.Generation}
	if _, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: hash, Object: object}); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("GetInstance(%v) = %v, want RESOURCE_EXHAUSTED: the fixture no longer reaches the bound", object, err)
	}
	paths, err := srv.InstancePaths(context.Background(), &pb.InstancePathsRequest{ModelHash: hash, Object: object})
	if err != nil || len(paths.Paths) == 0 || paths.Generation != resp.Instance.Generation {
		t.Fatalf("InstancePaths(%v) = %v, %v; want its paths in generation %d", object, paths, err, resp.Instance.Generation)
	}
}

// An object a query answers carries its population's generation, as Instantiate
// answers it, so binding it again after a reload is refused rather than resolved.
func TestRunDocumentQuery_AnswersObjectsWithTheirGeneration(t *testing.T) {
	const model = `package Fleet {
	private import DocumentQueries::*;
	private import KerML::Root::Element;
	part def Wheel;
	part left : Wheel;
	calc def Self :> Query { in root : Element; Project(source = root, properties = ("qualifiedName")) }
}`
	srv := mustNewService(t, 10)
	hash, left := parseAndInstantiate(t, srv, model, "Fleet::left")
	resp, err := srv.RunDocumentQuery(context.Background(), &pb.RunDocumentQueryRequest{
		ModelHash: hash, QueryId: "Fleet::Self", Bindings: []*pb.DocumentQueryBinding{binding("root", objectByPath("Fleet::left"))},
	})
	if err != nil {
		t.Fatalf("RunDocumentQuery(Objects): %v", err)
	}
	var objects []*pb.DocumentObject
	collectObjects(resp.ProtoReflect(), &objects)
	if len(objects) == 0 {
		t.Fatalf("Objects answered no object: %v", resp)
	}
	for _, object := range objects {
		if object.Generation != left.Instance.Generation {
			t.Errorf("object %v answered generation %d, want %d", object, object.Generation, left.Instance.Generation)
		}
	}
}

func collectObjects(msg protoreflect.Message, into *[]*pb.DocumentObject) {
	if object, ok := msg.Interface().(*pb.DocumentObject); ok {
		*into = append(*into, object)
	}
	msg.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsList() && fd.Message() != nil:
			for i := 0; i < v.List().Len(); i++ {
				collectObjects(v.List().Get(i).Message(), into)
			}
		case !fd.IsList() && !fd.IsMap() && fd.Message() != nil:
			collectObjects(v.Message(), into)
		}
		return true
	})
}
