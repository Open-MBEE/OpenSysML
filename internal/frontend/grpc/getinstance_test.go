package grpc

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// getInstanceModel instantiates to more objects than one graph serializes:
// 600 leaves, each holding a core.
const getInstanceModel = `part def Core { attribute mass : ScalarValues::Integer = 7; }
part def Leaf { part core : Core; }
part graphRoot {
	part leaves : Leaf [600];
}`

// omittedLeaves is the ids `leaves` names that the graph does not hold, with
// the position of each among the feature's values, counted from 1.
func omittedLeaves(t *testing.T, resp *pb.InstantiateResponse) (ids []int64, positions []int) {
	t.Helper()
	held := map[int64]bool{}
	for _, inst := range resp.Instances {
		held[inst.Id] = true
	}
	for i, value := range resp.Instance.FeatureValues["leaves"].GetValues() {
		if id := value.GetInstanceId(); !held[id] {
			ids = append(ids, id)
			positions = append(positions, i+1)
		}
	}
	if len(ids) == 0 {
		t.Fatalf("the graph of %d instances omits no leaf", len(resp.Instances))
	}
	return ids, positions
}

// An object the Instantiate graph names but does not hold is fetched by its
// id, with the graph below it, and is the object Instantiate made.
func TestGetInstance_FetchesAnOmittedObjectByID(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash, resp := parseAndInstantiate(t, srv, getInstanceModel, "graphRoot")
	ids, _ := omittedLeaves(t, resp)
	for _, id := range []int64{ids[0], ids[len(ids)-1]} {
		got, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: hash, Object: &pb.DocumentObject{InstanceId: id}})
		if err != nil || got.Error != "" {
			t.Fatalf("GetInstance(%d): %v %s", id, err, got.GetError())
		}
		if got.Instance.GetId() != id || got.Instance.TypeSymbolId != "Leaf" || got.Instance.ReachedBy != nil {
			t.Fatalf("GetInstance(%d) answered %v", id, got.Instance)
		}
		if len(got.Instances) != 2 || got.Instances[0].Id != id {
			t.Fatalf("GetInstance(%d) answered %d instances", id, len(got.Instances))
		}
		core := got.Instances[1]
		if core.Id != got.Instance.FeatureValues["core"].GetValue().GetInstanceId() || core.GetReachedBy().GetPath() != "core" || core.GetReachedBy().GetInstanceId() != id {
			t.Errorf("core of %d = %v", id, core)
		}
		if mass := core.FeatureValues["mass"].GetValue().GetIntValue(); mass != 7 {
			t.Errorf("core of %d has mass %d, want 7", id, mass)
		}
	}
}

// The same object is fetched by its path from the root and by its `#id`
// label, and fetching makes no root and no second object.
func TestGetInstance_FetchesAnOmittedObjectByPath(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash, resp := parseAndInstantiate(t, srv, getInstanceModel, "graphRoot")
	ids, positions := omittedLeaves(t, resp)
	id, position := ids[len(ids)-1], positions[len(positions)-1]
	for _, path := range []string{fmt.Sprintf("graphRoot.leaves[%d]", position), fmt.Sprintf("#%d", id), fmt.Sprintf("#%d.leaves[%d]", resp.Instance.Id, position)} {
		for range 2 {
			got, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: hash, Object: &pb.DocumentObject{Path: path}})
			if err != nil || got.Error != "" {
				t.Fatalf("GetInstance(%s): %v %s", path, err, got.GetError())
			}
			if got.Instance.GetId() != id || len(got.Instances) != 2 {
				t.Errorf("GetInstance(%s) answered #%d with %d instances, want #%d with 2", path, got.Instance.GetId(), len(got.Instances), id)
			}
		}
	}
	core, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: hash, Object: &pb.DocumentObject{Path: fmt.Sprintf("graphRoot.leaves[%d].core", position)}})
	if err != nil || core.Instance.GetTypeSymbolId() != "Core" || len(core.Instances) != 1 {
		t.Errorf("the core by path: %v %v", err, core)
	}
	paths, err := srv.InstancePaths(context.Background(), &pb.InstancePathsRequest{ModelHash: hash, Object: &pb.DocumentObject{InstanceId: id}})
	if err != nil {
		t.Fatalf("InstancePaths: %v", err)
	}
	if got, want := strings.Join(pathTexts(paths), " "), fmt.Sprintf("graphRoot|leaves[%d]", position); got != want {
		t.Errorf("paths after fetching = %q, want %q", got, want)
	}
}

// A graph fetched from the root is the one Instantiate answered, cut at the
// same bound.
func TestGetInstance_OfARootIsTheInstantiateGraph(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash, resp := parseAndInstantiate(t, srv, getInstanceModel, "graphRoot")
	got, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: hash, Object: &pb.DocumentObject{Path: "graphRoot"}})
	if err != nil {
		t.Fatalf("GetInstance: %v", err)
	}
	if got.Instance.GetId() != resp.Instance.Id || len(got.Instances) != len(resp.Instances) {
		t.Fatalf("fetched #%d with %d instances, instantiated #%d with %d", got.Instance.GetId(), len(got.Instances), resp.Instance.Id, len(resp.Instances))
	}
	for i, inst := range got.Instances {
		if inst.Id != resp.Instances[i].Id || inst.GetReachedBy().GetPath() != resp.Instances[i].GetReachedBy().GetPath() {
			t.Fatalf("instance %d = #%d at %q, instantiated #%d at %q", i, inst.Id, inst.GetReachedBy().GetPath(), resp.Instances[i].Id, resp.Instances[i].GetReachedBy().GetPath())
		}
	}
}

// An object nothing holds is not found, an empty request is invalid, and a
// service without the capability refuses the call.
func TestGetInstance_Errors(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash, _ := parseAndInstantiate(t, srv, instancePathsModel, "Fuel::vehicle")
	cases := []struct {
		name   string
		hash   string
		object *pb.DocumentObject
		want   connect.Code
	}{
		{"unknown id", hash, &pb.DocumentObject{InstanceId: 999}, connect.CodeNotFound},
		{"unknown name", hash, &pb.DocumentObject{Path: "Fuel::nothing"}, connect.CodeNotFound},
		{"unknown path", hash, &pb.DocumentObject{Path: "Fuel::vehicle.nowhere"}, connect.CodeInvalidArgument},
		{"index past the values", hash, &pb.DocumentObject{Path: "Fuel::vehicle.wheels[3]"}, connect.CodeInvalidArgument},
		{"no object", hash, nil, connect.CodeInvalidArgument},
		{"unknown model", "nope", &pb.DocumentObject{InstanceId: 1}, connect.CodeNotFound},
	}
	for _, tc := range cases {
		_, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: tc.hash, Object: tc.object})
		if connect.CodeOf(err) != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
	_, err := mustNewServiceWithout(t, CapabilityInstanceFetch).GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: hash, Object: &pb.DocumentObject{InstanceId: 1}})
	if connect.CodeOf(err) != connect.CodeUnimplemented || !strings.Contains(err.Error(), CapabilityInstanceFetch) {
		t.Errorf("without the capability: %v", err)
	}
}

// A model with no instantiated object has nothing to fetch.
func TestGetInstance_BeforeInstantiateIsNotFound(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: getInstanceModel}})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	for _, object := range []*pb.DocumentObject{{InstanceId: 1}, {Path: "graphRoot"}, {Path: "graphRoot.leaves[1]"}} {
		if _, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: parsed.ModelHash, Object: object}); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("%v before Instantiate: %v", object, err)
		}
	}
}
