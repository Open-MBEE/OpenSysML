package grpc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// objectCalls are the object, property and migration RPCs a done context stops.
// Each answers a count of the fleet model's held objects, which a stopped call must leave as it was.
func objectCalls(t *testing.T, pkg string, target int64) []stoppableCall {
	t.Helper()
	xmi, err := os.ReadFile(filepath.Join("..", "..", "..", "tests", "migrate", "testdata", "xmi", "vehicle.xmi"))
	if err != nil {
		t.Fatal(err)
	}
	return []stoppableCall{
		{"Instantiate", 4, func(ctx context.Context, srv *Service, hash string) (proto.Message, error) {
			resp, err := srv.Instantiate(ctx, &pb.InstantiateRequest{ModelHash: hash, SymbolId: pkg + "::fleet"})
			if resp != nil && resp.Error != "" {
				return nil, errors.New(resp.Error)
			}
			return messageOrNil(resp), err
		}},
		{"InstancePaths", 3, func(ctx context.Context, srv *Service, hash string) (proto.Message, error) {
			resp, err := srv.InstancePaths(ctx, &pb.InstancePathsRequest{ModelHash: hash, Object: &pb.DocumentObject{InstanceId: target}})
			return messageOrNil(resp), err
		}},
		{"GetElementProperties", 3, func(ctx context.Context, srv *Service, hash string) (proto.Message, error) {
			resp, err := srv.GetElementProperties(ctx, &pb.GetElementPropertiesRequest{ModelHash: hash, ElementId: pkg + "::fleet"})
			if resp != nil && resp.Error != "" {
				return nil, errors.New(resp.Error)
			}
			return messageOrNil(resp), err
		}},
		{"Migrate", 8, func(ctx context.Context, srv *Service, _ string) (proto.Message, error) {
			resp, err := srv.Migrate(ctx, &pb.MigrateRequest{Source: &pb.MigrateRequest_Content{Content: xmi}, FromFormat: "xmi", ToFormat: "sysml"})
			if resp != nil && resp.Error != "" {
				return nil, errors.New(resp.Error)
			}
			return messageOrNil(resp), err
		}},
	}
}

// fleetWithObjects parses the fleet model and instantiates its fleet, answering
// the model and the id of an object the fleet holds.
func fleetWithObjects(t *testing.T, srv *Service, pkg string) (string, int64) {
	t.Helper()
	hash, resp := parseAndInstantiate(t, srv, cancellationFleet(pkg), pkg+"::fleet")
	if len(resp.Instances) < 2 {
		t.Fatalf("the fleet came back as %d objects, want its units too", len(resp.Instances))
	}
	return hash, resp.Instances[len(resp.Instances)-1].Id
}

func heldObjectCount(srv *Service, hash string) int {
	cached, _ := srv.cache.Get(hash)
	held := srv.objects(context.Background(), cached)
	defer held.lock(context.Background())()
	return held.rt.InstanceCount()
}

func TestObjectAndMigrateCallsStopAtEveryCheck(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 8)
	defer srv.Close()
	hash, target := fleetWithObjects(t, srv, "Fleet")
	for _, rpc := range objectCalls(t, "Fleet", target) {
		if _, err := rpc.call(context.Background(), srv, hash); err != nil {
			t.Fatalf("%s undisturbed: %v", rpc.name, err)
		}
		for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
			t.Run(rpc.name+"/"+cause.Error(), func(t *testing.T) {
				looks := -1
				for live := 0; live < 10_000 && looks < 0; live++ {
					before := heldObjectCount(srv, hash)
					ctx := cancelAfter(live, cause)
					resp, err := rpc.call(ctx, srv, hash)
					switch {
					case ctx.looks.Load() <= int64(live):
						if err != nil || resp == nil {
							t.Fatalf("a call whose context stayed live answered %v, %v", resp, err)
						}
						looks = live
					case err != cause:
						t.Fatalf("context done at look %d: error = %v, want %v itself", live+1, err, cause)
					case resp != nil:
						t.Fatalf("context done at look %d: a response came back with the error", live+1)
					case heldObjectCount(srv, hash) != before:
						t.Fatalf("context done at look %d: the model holds %d objects, %d before the call", live+1, heldObjectCount(srv, hash), before)
					}
				}
				if looks < rpc.looks {
					t.Errorf("the call looked at its context %d times, want at least %d", looks, rpc.looks)
				}
			})
		}
	}
}

func TestPreCancelledObjectAndMigrateCallsDoNoWork(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 8)
	defer srv.Close()
	hash, target := fleetWithObjects(t, srv, "Fleet")
	for _, rpc := range objectCalls(t, "Fleet", target) {
		before := heldObjectCount(srv, hash)
		ctx := cancelAfter(0, context.Canceled)
		resp, err := rpc.call(ctx, srv, hash)
		if !errors.Is(err, context.Canceled) || resp != nil {
			t.Errorf("%s: response %v, error %v", rpc.name, resp, err)
		}
		if looks := ctx.looks.Load(); looks != 1 {
			t.Errorf("%s: %d looks at a context done from the first, want 1", rpc.name, looks)
		}
		if after := heldObjectCount(srv, hash); after != before {
			t.Errorf("%s: the model holds %d objects, %d before the call", rpc.name, after, before)
		}
	}
}

// An Instantiate under a done context makes no object, and the next one still works.
func TestInstantiateUnderADoneContextKeepsNothing(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 8)
	defer srv.Close()
	hash, _ := fleetWithObjects(t, srv, "Fleet")
	before := heldObjectCount(srv, hash)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	resp, err := srv.Instantiate(ctx, &pb.InstantiateRequest{ModelHash: hash, SymbolId: "Fleet::fleet"})
	if err != context.Canceled || resp != nil {
		t.Fatalf("response %v, error %v; want context.Canceled itself", resp, err)
	}
	if after := heldObjectCount(srv, hash); after != before {
		t.Errorf("the model holds %d objects, %d before the call", after, before)
	}
	if resp, err := srv.Instantiate(context.Background(), &pb.InstantiateRequest{ModelHash: hash, SymbolId: "Fleet::fleet"}); err != nil || resp.Error != "" {
		t.Fatalf("an Instantiate after the stopped one: %v %s", err, resp.GetError())
	}
}

func TestCancelledObjectCallLeavesOtherModelsAlone(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 8)
	defer srv.Close()
	hash, target := fleetWithObjects(t, srv, "Fleet")
	other, otherTarget := fleetWithObjects(t, srv, "Other")
	calls := objectCalls(t, "Other", otherTarget)
	var wg sync.WaitGroup
	for i, rpc := range objectCalls(t, "Fleet", target) {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if resp, err := rpc.call(cancelAfter(1, context.Canceled), srv, hash); !errors.Is(err, context.Canceled) || resp != nil {
				t.Errorf("cancelled %s: response %v, error %v", rpc.name, resp, err)
			}
		}()
		go func() {
			defer wg.Done()
			if resp, err := calls[i].call(context.Background(), srv, other); err != nil || resp == nil {
				t.Errorf("undisturbed %s: %v, %v", rpc.name, resp, err)
			}
		}()
	}
	wg.Wait()
}
