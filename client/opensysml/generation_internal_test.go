package opensysml

import (
	"context"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// generationCaller answers held lookups in one population and records the
// generation each request named.
type generationCaller struct {
	oldCaller
	named []int64
}

func (g *generationCaller) getInstance(_ context.Context, req *pb.GetInstanceRequest) (*pb.GetInstanceResponse, error) {
	g.named = append(g.named, req.GetObject().GetGeneration())
	root := &pb.Instance{Id: req.GetObject().GetInstanceId(), TypeSymbolId: "Garage::Car", Generation: 7}
	return &pb.GetInstanceResponse{Instance: root, Instances: []*pb.Instance{root}}, nil
}

func (g *generationCaller) instancePaths(_ context.Context, req *pb.InstancePathsRequest) (*pb.InstancePathsResponse, error) {
	g.named = append(g.named, req.GetObject().GetGeneration())
	return &pb.InstancePathsResponse{Generation: 7}, nil
}

// A held object's generation is decoded from the answer and sent with a
// reference to it, so the service can refuse it once that population is gone.
func TestHeldLookupsCarryTheGeneration(t *testing.T) {
	g := &generationCaller{oldCaller: oldCaller{t: t, capabilities: []string{CapabilityInstanceFetch, CapabilityInstancePaths, CapabilityFeatureValues}}}
	c := &client{caller: g}
	model := &Model{Hash: "h"}
	fetched, err := c.GetInstance(context.Background(), model, ObjectRef{InstanceID: 2, Generation: 7})
	if err != nil || fetched.Root.Generation != 7 || fetched.Instances[0].Generation != 7 {
		t.Fatalf("GetInstance = %+v, %v; want generation 7 decoded", fetched, err)
	}
	paths, err := c.InstancePaths(context.Background(), model, ObjectRef{InstanceID: fetched.Root.ID, Generation: fetched.Root.Generation})
	if err != nil || paths.Generation != 7 {
		t.Fatalf("InstancePaths = %+v, %v; want generation 7 decoded", paths, err)
	}
	if len(g.named) != 2 || g.named[0] != 7 || g.named[1] != 7 {
		t.Fatalf("requests named generations %v, want [7 7]", g.named)
	}
}
