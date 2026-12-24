// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/api/proto/protoconnect"
	sysmlgrpc "github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/guard"
)

// lockedLog is a log sink a test reads while the server still writes to it.
type lockedLog struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

// untilEnded admits every call, but only once the call's own context has
// ended, so the handler runs on a context the transport cancelled or expired.
type untilEnded struct{ held chan struct{} }

func (u untilEnded) Verify(ctx context.Context, _ string, _ *http.Request) (guard.Principal, guard.Refusal) {
	u.held <- struct{}{}
	<-ctx.Done()
	return guard.Principal{Subject: "held", Source: "test"}, guard.Accepted
}

func (untilEnded) Metadata() guard.ResourceMetadata { return guard.ResourceMetadata{} }

// endedCallServers starts the native gRPC server and the Connect server over
// one service whose door holds each call until its context ends.
func endedCallServers(t *testing.T) (native, connectURL string, door untilEnded, logs *lockedLog, modelHash string) {
	t.Helper()
	logs = &lockedLog{}
	original := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(original) })

	svc, err := sysmlgrpc.NewService(4, "test")
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(svc.Close)
	parsed, err := svc.ParseSources(t.Context(), &pb.ParseSourcesRequest{Documents: []*pb.SourceDocument{{
		Name: "test.sysml", Source: &pb.SourceDocument_Content{Content: connectTestModel},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	door = untilEnded{held: make(chan struct{}, 1)}
	chain := guard.Chain{door}

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	grpcServer := grpc.NewServer(grpc.ChainUnaryInterceptor(unaryAccessInterceptor(access{chain: chain}), statusInterceptor()))
	pb.RegisterSysMLServiceServer(grpcServer, svc)
	go func() { _ = grpcServer.Serve(lis) }()
	t.Cleanup(grpcServer.Stop)

	// The request is read whole before the door holds the call, as it has been
	// by the time a handler runs; a reset stream's body is otherwise lost.
	served := connectHandler(svc, "test", nil, chain, defaultMaxRequestBytes)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		served.ServeHTTP(w, r)
	}))
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	return lis.Addr().String(), srv.URL, door, logs, parsed.ModelHash
}

// endCall asks for a call the transport ends while the door holds it: by a
// timeout only the server keeps, or by the client cancelling once it is held.
func endCall(t *testing.T, code connect.Code, held <-chan struct{}, header http.Header) context.Context {
	t.Helper()
	if code == connect.CodeDeadlineExceeded {
		header.Set("Connect-Timeout-Ms", "100")
		return t.Context()
	}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() {
		<-held
		cancel()
	}()
	return ctx
}

// waitLogLine waits for the line a call leaves once its handler returns, which
// is after its client has already given up.
func waitLogLine(t *testing.T, logs *lockedLog, fragments ...string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		for _, line := range strings.Split(logs.String(), "\n") {
			found := true
			for _, f := range fragments {
				found = found && strings.Contains(line, f)
			}
			if found {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no log line carries all of %q:\n%s", fragments, logs.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestGRPCRobustnessAccessLogEndedCall: a call its client cancels or lets
// expire over a real connection is logged by that code, not as unknown.
func TestGRPCRobustnessAccessLogEndedCall(t *testing.T) {
	native, connectURL, door, logs, modelHash := endedCallServers(t)
	grpcClient := protoconnect.NewSysMLServiceClient(h2cClient(), "http://"+native, connect.WithGRPC())
	connectClient := protoconnect.NewSysMLServiceClient(h2cClient(), connectURL)
	// grpc-go resets an expired stream itself, so which of the two endings its
	// handler sees is a race; TestAccessLogCodes holds that case.
	for _, test := range []struct {
		protocol string
		client   protoconnect.SysMLServiceClient
		code     connect.Code
	}{
		{transportGRPC, grpcClient, connect.CodeCanceled},
		{transportConnect, connectClient, connect.CodeCanceled},
		{transportConnect, connectClient, connect.CodeDeadlineExceeded},
	} {
		t.Run(test.protocol+"/"+test.code.String(), func(t *testing.T) {
			request := connect.NewRequest(&pb.RenderViewRequest{ModelHash: modelHash, View: "#tree", Form: "dot"})
			_, err := test.client.RenderView(endCall(t, test.code, door.held, request.Header()), request)
			if got := connect.CodeOf(err); got != test.code {
				t.Fatalf("RenderView = %v (code %s), want %s", err, got, test.code)
			}
			waitLogLine(t, logs, "level=INFO", "msg=call", "method=/sysml.SysMLService/RenderView",
				"protocol="+test.protocol+" ", "code="+test.code.String()+" ", "subject=held")
		})
	}
}

// TestAccessLogCodes: both transports name an ended context by its code, bare
// or wrapped, and keep the code an error already carries.
func TestAccessLogCodes(t *testing.T) {
	for _, test := range []struct {
		err           error
		connect, grpc string
	}{
		{nil, "ok", "ok"},
		{context.Canceled, "canceled", "canceled"},
		{context.DeadlineExceeded, "deadline_exceeded", "deadline_exceeded"},
		{fmt.Errorf("render: %w", context.Canceled), "canceled", "canceled"},
		{fmt.Errorf("render: %w", context.DeadlineExceeded), "deadline_exceeded", "deadline_exceeded"},
		{connect.NewError(connect.CodeNotFound, context.Canceled), "not_found", "not_found"},
		{status.Error(codes.DeadlineExceeded, "late"), "unknown", "deadline_exceeded"},
		{status.Error(codes.Internal, context.Canceled.Error()), "unknown", "internal"},
		{errors.New("boom"), "unknown", "unknown"},
	} {
		if got := codeOf(test.err); got != test.connect {
			t.Errorf("codeOf(%v) = %s, want %s", test.err, got, test.connect)
		}
		if got := grpcCodeOf(test.err); got != test.grpc {
			t.Errorf("grpcCodeOf(%v) = %s, want %s", test.err, got, test.grpc)
		}
	}
}
