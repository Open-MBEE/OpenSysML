// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

package stdiorpc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// stuckService never answers GetServerInfo, whatever its context does, and
// reports the context it was called under.
type stuckService struct {
	heldService
	called chan context.Context
}

func (s *stuckService) GetServerInfo(ctx context.Context, _ *pb.ServerInfoRequest) (*pb.ServerInfoResponse, error) {
	s.called <- ctx
	<-s.release
	return &pb.ServerInfoResponse{}, nil
}

// Serve returns its context's error when the context ends with the input still
// open, whether it is waiting for a frame or for a call that ignores its context.
func TestServeReturnsWhenContextEnds(t *testing.T) {
	t.Run("waiting for a frame", func(t *testing.T) {
		inR, inW := io.Pipe()
		defer inW.Close()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- NewServer(&heldService{}).Serve(ctx, inR, io.Discard) }()
		cancel()
		if err := served(t, done); !errors.Is(err, context.Canceled) {
			t.Fatalf("Serve = %v, want context.Canceled", err)
		}
	})
	t.Run("waiting for a call", func(t *testing.T) {
		svc := &stuckService{heldService: heldService{release: make(chan struct{})}, called: make(chan context.Context, 1)}
		defer close(svc.release)
		inR, inW := io.Pipe()
		defer inW.Close()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- NewServer(svc).Serve(ctx, inR, io.Discard) }()
		if _, err := io.WriteString(inW, infoFrame(1)); err != nil {
			t.Fatal(err)
		}
		callCtx := <-svc.called
		cancel()
		if err := served(t, done); !errors.Is(err, context.Canceled) {
			t.Fatalf("Serve = %v, want context.Canceled", err)
		}
		if callCtx.Err() == nil {
			t.Error("the call in flight was not cancelled")
		}
	})
}

// A call that fails with its context's error is answered under that status,
// a deadline apart from a cancellation.
func TestContextErrorKeepsItsStatus(t *testing.T) {
	for err, want := range map[error]connect.Code{
		context.Canceled:         connect.CodeCanceled,
		context.DeadlineExceeded: connect.CodeDeadlineExceeded,
	} {
		if code, _ := errorParts(fmt.Errorf("evaluate: %w", err)); code != uint32(want) {
			t.Errorf("errorParts(%v) = %d, want %d", err, code, want)
		}
	}
}
