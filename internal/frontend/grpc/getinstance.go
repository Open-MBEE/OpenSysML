package grpc

import (
	"context"
	"errors"
	"sync/atomic"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/protoconv"
)

// GetInstance answers the graph of an object the model's population already
// holds, serialized from that object under the bounds Instantiate uses.
func (s *Service) GetInstance(ctx context.Context, req *pb.GetInstanceRequest) (*pb.GetInstanceResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.requireCapability(CapabilityInstanceFetch); err != nil {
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

	// Reading the graph makes the objects it holds lazily; a caller that goes away stops that.
	var gone atomic.Bool
	defer context.AfterFunc(ctx, func() { gone.Store(true) })()
	held.rt.SetInterrupt(&gone)
	defer held.rt.SetInterrupt(nil)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var (
		target *runtime.Instance
		graph  protoconv.InstanceGraph
	)
	// A fetch that fails holds none of the objects it made, so the bound keeps its room.
	err := held.rt.ReadWhole(func() (err error) {
		if target, _, err = held.resolve("object", object); err != nil {
			return err
		}
		graph = s.instanceGraphToProto(held.rt, target, cached)
		for _, err := range graph.Errors {
			if errors.Is(err, runtime.ErrInstanceLimitExceeded) {
				return err
			}
		}
		return ctx.Err()
	})
	if err != nil {
		if stopped := ctx.Err(); stopped != nil {
			return nil, stopped
		}
		// Counted again now the objects are released, however the bound was met.
		if errors.Is(err, runtime.ErrInstanceLimitExceeded) || connect.CodeOf(err) == connect.CodeResourceExhausted {
			return nil, held.exhausted(runtime.ErrInstanceLimitExceeded)
		}
		return nil, err
	}
	// A fetched graph cut short says so, as an Instantiate graph does.
	diagnostics := RunNoteDiagnosticsToProto(held.rt.StartFailureNotes(target), cached)
	if s.capabilities.has(CapabilityGraphCutoffWarnings) {
		diagnostics = append(diagnostics, graph.CutoffDiagnostics(nil)...)
	}
	return &pb.GetInstanceResponse{
		Instance:    graph.Root,
		Instances:   graph.All,
		Diagnostics: diagnostics,
	}, nil
}
