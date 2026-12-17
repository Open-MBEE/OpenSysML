// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

package main

import (
	"bytes"
	"compress/gzip"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/protobuf/proto"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/api/proto/protoconnect"
	sysmlgrpc "github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/guard"
)

// countingBody counts the request bytes the handler under it reads.
type countingBody struct {
	io.ReadCloser
	read *atomic.Int64
}

func (b countingBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.read.Add(int64(n))
	return n, err
}

// boundedServer serves the Connect handler with the bound, behind testToken
// when guarded, and counts the request body bytes the handler itself reads.
func boundedServer(t *testing.T, maxRequestBytes int, guarded bool) (string, *atomic.Int64) {
	t.Helper()
	svc, err := sysmlgrpc.NewService(4, "test")
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(svc.Close)
	var chain guard.Chain
	if guarded {
		token, err := guard.New(testToken)
		if err != nil {
			t.Fatal(err)
		}
		chain = guard.Chain{guard.NewStaticToken(token)}
	}
	handler := connectHandler(svc, "test", nil, chain, maxRequestBytes)
	read := new(atomic.Int64)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = countingBody{r.Body, read}
		handler.ServeHTTP(w, r)
	}))
	srv.Config.Protocols = new(http.Protocols)
	srv.Config.Protocols.SetHTTP1(true)
	srv.Config.Protocols.SetUnencryptedHTTP2(true)
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.URL, read
}

// blankModel is a request to parse n spaces: an empty model of a chosen size.
func blankModel(n int) *pb.ParseFileRequest {
	return &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: strings.Repeat(" ", n)}}
}

// boundProtocols are the ways one handler is spoken to, each of which the bound
// must hold on.
var boundProtocols = []struct {
	name    string
	client  func() *http.Client
	options []connect.ClientOption
}{
	{"connect", func() *http.Client { return http.DefaultClient }, nil},
	{"connect-json", func() *http.Client { return http.DefaultClient }, []connect.ClientOption{connect.WithProtoJSON()}},
	{"grpc", h2cClient, []connect.ClientOption{connect.WithGRPC()}},
	{"grpc-web", func() *http.Client { return http.DefaultClient }, []connect.ClientOption{connect.WithGRPCWeb()}},
}

// A call refused for its credential is refused on its headers, on every
// protocol, so the service reads none of its 16 MiB body.
func TestGRPCRobustnessRequestBoundUnauthenticatedBodyUnread(t *testing.T) {
	url, read := boundedServer(t, defaultMaxRequestBytes, true)
	large := blankModel(16 << 20)
	for _, protocol := range boundProtocols {
		t.Run(protocol.name, func(t *testing.T) {
			read.Store(0)
			client := protoconnect.NewSysMLServiceClient(protocol.client(), url, protocol.options...)
			_, err := client.ParseFile(callContext(t), connect.NewRequest(large))
			if connect.CodeOf(err) != connect.CodeUnauthenticated {
				t.Fatalf("error = %v, want the unauthenticated code", err)
			}
			if got := read.Load(); got != 0 {
				t.Errorf("the handler read %d bytes of an unauthenticated request body, want 0", got)
			}
		})
	}
	t.Run("plain HTTP", func(t *testing.T) {
		read.Store(0)
		body := io.MultiReader(strings.NewReader(strings.Repeat(" ", 16<<20)), strings.NewReader("{}"))
		req, err := http.NewRequestWithContext(callContext(t), http.MethodPost, url+"/sysml.SysMLService/ParseFile", body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", res.StatusCode)
		}
		if got := read.Load(); got != 0 {
			t.Errorf("the handler read %d bytes of an unauthenticated request body, want 0", got)
		}
	})
}

// A message over the bound is refused resource-exhausted on every protocol
// without being read past it; one exactly at the bound is served.
func TestGRPCRobustnessRequestBoundOversized(t *testing.T) {
	const limit = 64 << 10
	url, read := boundedServer(t, limit, false)
	// The blank model whose protobuf encoding is exactly limit bytes long.
	atLimit := blankModel(limit - (proto.Size(blankModel(limit)) - limit))
	if size := proto.Size(atLimit); size != limit {
		t.Fatalf("the at-limit message is %d bytes, want %d", size, limit)
	}
	over := blankModel(len(atLimit.GetContent()) + 1)

	for _, protocol := range boundProtocols {
		client := protoconnect.NewSysMLServiceClient(protocol.client(), url, protocol.options...)
		t.Run(protocol.name+"/over", func(t *testing.T) {
			read.Store(0)
			message := over
			if protocol.name == "connect-json" {
				message = blankModel(limit)
			}
			_, err := client.ParseFile(callContext(t), connect.NewRequest(message))
			if connect.CodeOf(err) != connect.CodeResourceExhausted {
				t.Fatalf("error = %v, want the resource-exhausted code", err)
			}
			// One byte past the wire bound is what tells an oversized body
			// from one that ends exactly at it.
			if got := read.Load(); got > limit+envelopePrefixBytes+1 {
				t.Errorf("the handler read %d bytes of a request bounded at %d", got, limit)
			}
		})
		if protocol.name == "connect-json" {
			continue // its encoding of the same message is not the protobuf size
		}
		t.Run(protocol.name+"/at the bound", func(t *testing.T) {
			if _, err := client.ParseFile(callContext(t), connect.NewRequest(atLimit)); err != nil {
				t.Fatalf("a message of exactly the bound was refused: %v", err)
			}
		})
	}
}

// The bound is on the message, not on the bytes that carry it: a small gzip
// body that inflates past the bound is refused.
func TestGRPCRobustnessRequestBoundCompressed(t *testing.T) {
	const limit = 64 << 10
	url, _ := boundedServer(t, limit, false)
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	if _, err := zw.Write(append(bytes.Repeat([]byte(" "), 8<<20), "{}"...)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if packed.Len() >= limit {
		t.Fatalf("the compressed body is %d bytes, which the wire bound alone would refuse", packed.Len())
	}
	req, err := http.NewRequestWithContext(callContext(t), http.MethodPost, url+"/sysml.SysMLService/ParseFile", &packed)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusTooManyRequests || !strings.Contains(string(body), `"code":"resource_exhausted"`) {
		t.Errorf("status = %d, body = %s; want 429 with the resource_exhausted code", res.StatusCode, body)
	}
}

// The bound is on each message, so a reflection stream whose messages each fit
// is served however many it carries.
func TestGRPCRobustnessRequestBoundReflectionStream(t *testing.T) {
	const limit = 64
	url, read := boundedServer(t, limit, false)
	reflector := grpc_reflection_v1.NewServerReflectionClient(dialConn(t, strings.TrimPrefix(url, "http://")))
	stream, err := reflector.ServerReflectionInfo(callContext(t))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 4 * limit {
		if err := stream.Send(&grpc_reflection_v1.ServerReflectionRequest{
			MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_ListServices{},
		}); err != nil {
			t.Fatalf("send %d: %v", i, err)
		}
		if _, err := stream.Recv(); err != nil {
			t.Fatalf("answer %d: %v", i, err)
		}
	}
	if got := read.Load(); got <= limit {
		t.Fatalf("the stream carried %d bytes, which never passed the bound of %d", got, limit)
	}
}

// The bound is the Connect transport's, so naming it
// for another transport, or with no room for a message, is refused.
func TestMaxRequestBytesFlag(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
		want string
	}{
		{"default", nil, ""},
		{"connect", []string{"-max-request-bytes", "1024"}, ""},
		{"zero", []string{"-max-request-bytes", "0"}, "at least one byte"},
		{"negative", []string{"-max-request-bytes", "-1"}, "at least one byte"},
		{"grpc", []string{"-transport", "grpc", "-max-request-bytes", "1024"}, "not for -transport grpc"},
		{"stdio", []string{"-transport", "stdio", "-max-request-bytes", "1024"}, "not for -transport stdio"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fs := flag.NewFlagSet(grpcCommand, flag.ContinueOnError)
			opts := registerFlags(fs)
			if err := fs.Parse(test.args); err != nil {
				t.Fatal(err)
			}
			got := maxRequestBytesRefusal(fs, opts)
			if (test.want == "") != (got == "") || !strings.Contains(got, test.want) {
				t.Errorf("refusal = %q, want it to contain %q", got, test.want)
			}
		})
	}
	if opts := registerFlags(flag.NewFlagSet(grpcCommand, flag.ContinueOnError)); opts.maxRequestBytes != defaultMaxRequestBytes {
		t.Errorf("default bound = %d, want %d", opts.maxRequestBytes, defaultMaxRequestBytes)
	}
}
