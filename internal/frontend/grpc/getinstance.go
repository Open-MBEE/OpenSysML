package grpc

import (
	"context"
	"sync/atomic"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// GetInstance answers the graph of an object the model's population already
// holds, serialized from that object under the bounds Instantiate uses.
func (s *Service) GetInstance(ctx context.Context, req *pb.GetInstanceRequest) (*pb.GetInstanceResponse, error) {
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
	held := s.objects(cached)
	defer held.lock(ctx)()
	target, _, err := held.resolve("object", object)
	if err != nil {
		return nil, err
	}

	// Reading the graph makes the objects it holds lazily; a caller that goes away stops that.
	var gone atomic.Bool
	defer context.AfterFunc(ctx, func() { gone.Store(true) })()
	held.rt.SetInterrupt(&gone)
	defer held.rt.SetInterrupt(nil)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	graph := s.instanceGraphToProto(held.rt, target, cached)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, err := range graph.Errors {
		if status := held.exhausted(err); status != nil {
			return nil, status
		}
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
