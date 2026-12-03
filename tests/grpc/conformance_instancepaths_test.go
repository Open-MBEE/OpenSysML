package grpc_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
)

// instanceGraph is the graph Instantiate and GetInstance answer.
type instanceGraph interface {
	GetInstance() *pb.Instance
	GetInstances() []*pb.Instance
}

// checkReachPaths checks an instance graph says how each object was reached:
// the paths in graph order, and each holder the object before the last step
// of its path, holding it under the feature the path ends with.
func checkReachPaths(t *testing.T, resp instanceGraph, want []string) {
	t.Helper()
	root, instances := resp.GetInstance(), resp.GetInstances()
	byID := make(map[int64]*pb.Instance, len(instances))
	var got []string
	for _, inst := range instances {
		byID[inst.Id] = inst
		if inst.ReachedBy == nil {
			got = append(got, "")
			continue
		}
		got = append(got, inst.ReachedBy.Path)
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("reach paths = %q, want %q", got, want)
	}
	if root.GetReachedBy() != nil {
		t.Errorf("the root says it was reached by %v, want nothing", root.GetReachedBy())
	}
	for _, inst := range instances {
		reach := inst.ReachedBy
		if reach == nil {
			continue
		}
		holder, ok := byID[reach.InstanceId]
		if !ok {
			t.Errorf("%s: holder #%d is not in the graph", reach.Path, reach.InstanceId)
			continue
		}
		step := reach.FeatureName
		if reach.Index > 0 {
			step = fmt.Sprintf("%s[%d]", reach.FeatureName, reach.Index)
		}
		wantPath := step
		if holder.ReachedBy != nil {
			wantPath = holder.ReachedBy.Path + "." + step
		}
		if reach.Path != wantPath {
			t.Errorf("%s: the holder's path and the step make %q", reach.Path, wantPath)
		}
		if reach.FeatureSymbolId == "" {
			t.Errorf("%s: no feature symbol id", reach.Path)
		}
		fv, ok := holder.FeatureValues[reach.FeatureName]
		if !ok {
			t.Errorf("%s: holder #%d has no feature %q", reach.Path, holder.Id, reach.FeatureName)
			continue
		}
		held := fv.Value
		if reach.Index > 0 {
			if reach.Index > int32(len(fv.Values)) {
				t.Errorf("%s: holder's %q has %d values", reach.Path, reach.FeatureName, len(fv.Values))
				continue
			}
			held = fv.Values[reach.Index-1]
		}
		if held.GetInstanceId() != inst.Id {
			t.Errorf("%s: holder's %q holds %v, not #%d", reach.Path, step, held, inst.Id)
		}
	}
}

// runGetInstanceCase instantiates the case's roots, then fetches the object
// object_path names and checks its graph: the paths its objects were reached
// by from it, in graph order, and that fetching it by the id answered gives
// the same graph.
func runGetInstanceCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()
	instantiateAll(t, srv, ctx, modelHash, tc.Instantiate)
	resp, err := srv.GetInstance(ctx, &pb.GetInstanceRequest{
		ModelHash: modelHash,
		Object:    &pb.DocumentObject{Path: tc.ObjectPath},
	})
	if tc.ExpectedError != "" {
		if err == nil {
			t.Fatalf("GetInstance answered #%d, want an error containing %q", resp.GetInstance().GetId(), tc.ExpectedError)
		}
		if !strings.Contains(err.Error(), tc.ExpectedError) {
			t.Fatalf("error = %q, want it to contain %q", err.Error(), tc.ExpectedError)
		}
		return
	}
	if err != nil {
		t.Fatalf("GetInstance: %v", err)
	}
	if resp.Error != "" {
		t.Fatalf("GetInstance error: %s", resp.Error)
	}
	checkReachPaths(t, resp, tc.ExpectedReachPaths)
	byID, err := srv.GetInstance(ctx, &pb.GetInstanceRequest{
		ModelHash: modelHash,
		Object:    &pb.DocumentObject{InstanceId: resp.Instance.Id},
	})
	if err != nil {
		t.Fatalf("GetInstance by id #%d: %v", resp.Instance.Id, err)
	}
	if !proto.Equal(byID, resp) {
		t.Errorf("by id #%d the graph is\n%v\nby path %q it is\n%v", resp.Instance.Id, byID, tc.ObjectPath, resp)
	}
}

// runInstancePathsCase instantiates the case's roots, then asks for every
// path to the object object_path names and checks them in order, each as
// "<root>.<path>" (the root by the name it was instantiated as, or by "#<id>"
// once another object took the name; the root alone when the object is it).
func runInstancePathsCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()
	instantiateAll(t, srv, ctx, modelHash, tc.Instantiate)
	resp, err := srv.InstancePaths(ctx, &pb.InstancePathsRequest{
		ModelHash: modelHash,
		Object:    &pb.DocumentObject{Path: tc.ObjectPath},
	})
	if tc.ExpectedError != "" {
		if err == nil {
			t.Fatalf("InstancePaths answered %d paths, want an error containing %q", len(resp.Paths), tc.ExpectedError)
		}
		if !strings.Contains(err.Error(), tc.ExpectedError) {
			t.Fatalf("error = %q, want it to contain %q", err.Error(), tc.ExpectedError)
		}
		return
	}
	if err != nil {
		t.Fatalf("InstancePaths: %v", err)
	}
	if resp.Truncated {
		t.Errorf("the paths are truncated")
	}
	var got []string
	for _, path := range resp.Paths {
		root := path.Root.SymbolId
		if root == "" {
			root = fmt.Sprintf("#%d", path.Root.InstanceId)
		}
		if path.Path != "" {
			root += "." + path.Path
		}
		got = append(got, root)
		var steps []string
		for _, step := range path.Steps {
			name := step.FeatureName
			if step.Index > 0 {
				name = fmt.Sprintf("%s[%d]", name, step.Index)
			}
			steps = append(steps, name)
			if step.FeatureSymbolId == "" || step.InstanceId == 0 {
				t.Errorf("%s: step %q lacks its feature symbol id or object", root, name)
			}
		}
		if strings.Join(steps, ".") != path.Path {
			t.Errorf("%s: the steps spell %q", root, strings.Join(steps, "."))
		}
	}
	if strings.Join(got, "\n") != strings.Join(tc.ExpectedPaths, "\n") {
		t.Errorf("paths = %q, want %q", got, tc.ExpectedPaths)
	}
}
