package grpc

import (
	"context"
	"errors"
	"testing"
	"time"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// Every RPC in the service descriptor refuses a request whose context has
// already ended, with the error it ended with, before reading the request.
func TestEveryRPCRefusesEndedContext(t *testing.T) {
	srv := mustNewService(t, 10)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	for _, method := range pb.SysMLService_ServiceDesc.Methods {
		for _, ctx := range []context.Context{cancelled, expired} {
			res, err := method.Handler(srv, ctx, func(any) error { return nil }, nil)
			if !errors.Is(err, ctx.Err()) {
				t.Errorf("%s on an ended context = %v, %v; want %v", method.MethodName, res, err, ctx.Err())
			}
		}
	}
}
