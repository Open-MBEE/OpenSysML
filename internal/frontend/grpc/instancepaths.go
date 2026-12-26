package grpc

import (
	"context"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/protoconv"
)

// maxInstancePaths bounds the paths InstancePaths lists for one object; past
// it the response says it is truncated.
const maxInstancePaths = 1000

// InstancePaths lists every root-relative path that reaches the object the
// request names, from each root the model's population holds, in traversal
// order (see runtime.Context.PathsTo).
func (s *Service) InstancePaths(ctx context.Context, req *pb.InstancePathsRequest) (*pb.InstancePathsResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.requireCapability(CapabilityInstancePaths); err != nil {
		return nil, err
	}
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound, msgModelNotFound, req.ModelHash)
	}
	object := req.GetObject()
	if object == nil {
		object = &pb.DocumentObject{}
	}
	held := s.reading(ctx, cached)
	defer held.lock(ctx)()
	target, _, err := held.resolve("object", object)
	if err != nil {
		return nil, err
	}

	labels := make(map[int64]string)
	for _, root := range held.roots() {
		labels[root.Object.ID] = root.Label
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	found, truncated, err := pathsFromRoots(ctx, held.rt, held.rootObjects(), target, protoconv.DefaultGraphBounds().Depth, maxInstancePaths)
	if err != nil {
		return nil, err
	}
	resp := &pb.InstancePathsResponse{Truncated: truncated, Generation: held.generation}
	for _, rp := range found {
		pbRoot := &pb.InstanceRoot{InstanceId: rp.root.ID}
		if label := labels[rp.root.ID]; label != "" && label[0] != '#' {
			pbRoot.SymbolId = label
		}
		resp.Paths = append(resp.Paths, &pb.InstancePath{
			Root:  pbRoot,
			Path:  runtime.PathText(rp.steps),
			Steps: protoconv.PathStepsToProto(rp.steps, cached.Index),
		})
	}
	return resp, nil
}

// rootPath is one path to an object, with the root it starts from.
type rootPath struct {
	root  *runtime.Instance
	steps []runtime.PathStep
}

// pathsFromRoots lists the paths to target from each root in turn, at most
// limit in all: once the limit is spent, a later root that still reaches the
// target makes the answer truncated rather than longer.
func pathsFromRoots(ctx context.Context, rt *runtime.Context, roots []*runtime.Instance, target *runtime.Instance, depth, limit int) ([]rootPath, bool, error) {
	var paths []rootPath
	truncated := false
	for _, root := range roots {
		remaining := limit - len(paths)
		if remaining <= 0 {
			more := rt.PathsTo(ctx, root, target, runtime.PathBounds{Depth: depth, Paths: 1})
			if more.Err != nil {
				return nil, false, more.Err
			}
			if len(more.Steps) > 0 || more.Truncated {
				truncated = true
				break
			}
			continue
		}
		found := rt.PathsTo(ctx, root, target, runtime.PathBounds{Depth: depth, Paths: remaining})
		if found.Err != nil {
			return nil, false, found.Err
		}
		truncated = truncated || found.Truncated
		for _, steps := range found.Steps {
			paths = append(paths, rootPath{root: root, steps: steps})
		}
	}
	return paths, truncated, nil
}
