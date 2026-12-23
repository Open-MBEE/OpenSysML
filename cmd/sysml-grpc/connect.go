// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"connectrpc.com/grpcreflect"
	"github.com/Open-MBEE/OpenSysML/api/proto/protoconnect"
	sysmlgrpc "github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/guard"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/guard/flags"
)

// Transports this binary can serve.
const (
	transportGRPC    = "grpc"
	transportConnect = "connect"
	transportStdio   = "stdio"
)

// defaultMaxRequestBytes is the request message bound when -max-request-bytes
// names none: what a client of this service accepts of a response by default.
const defaultMaxRequestBytes = 128 << 20

// envelopePrefixBytes is what gRPC and gRPC-Web put in front of a message on
// the wire: a flags byte and a four-byte length.
const envelopePrefixBytes = 5

// connectHandler builds the routes a Connect server answers: every RPC of
// SysMLService under /sysml.SysMLService/, gRPC server reflection, and the
// health endpoint that otherwise needs a port of its own. Every RPC passes the
// access policy; health alone is open to probes.
func connectHandler(svc *sysmlgrpc.Service, ver string, origins map[string]struct{}, chain guard.Chain, maxRequestBytes int) http.Handler {
	// A gate, so a call is refused on its headers, before its body is read.
	door := connect.WithHandlerOptions(
		connect.WithRequestGate(access{chain: chain}.gate),
		connect.WithInterceptors(connectLog{}),
		connect.WithReadMaxBytes(maxRequestBytes),
	)
	// Every RPC is unary, so the whole body may be bounded as its one message
	// is; a reflection stream has no total, only the bound on each message.
	mux := http.NewServeMux()
	path, service := protoconnect.NewSysMLServiceHandler(sysmlgrpc.NewConnectAdapter(svc), door)
	mux.Handle(path, http.MaxBytesHandler(service, int64(maxRequestBytes)+envelopePrefixBytes))

	// grpcurl and grpcui ask the reflection service for the schema, which
	// connect-go serves from a package of its own rather than in the handler.
	reflector := grpcreflect.NewStaticReflector(protoconnect.SysMLServiceName)
	mux.Handle(grpcreflect.NewHandlerV1(reflector, door))
	mux.Handle(grpcreflect.NewHandlerV1Alpha(reflector, door))

	// Health answers probes, which carry no token; it names the build and no more.
	mux.Handle("/health", healthHandler(ver))
	var handler http.Handler = grpcTrailersOnly(mux)
	if len(origins) == 0 {
		return handler
	}
	return corsMiddleware(handler, origins)
}

// grpcTrailersOnly promotes gRPC error responses that wrote no body into
// Trailers-Only HTTP/2 responses (a single HEADERS frame with END_STREAM
// carrying grpc-status and grpc-message). Without this, connect-go emits
// response HEADERS followed by HTTP/2 trailers via http.TrailerPrefix; when
// an early gate rejects before reading the request body, Go's HTTP/2 server
// closes the stream and answers any in-flight request DATA frame with
// RST_STREAM(STREAM_CLOSED), which can abort strict clients (such as .NET's
// SocketsHttpHandler) before they read the trailing grpc-status.
func grpcTrailersOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isGRPCContentType(r.Header.Get("Content-Type")) {
			next.ServeHTTP(w, r)
			return
		}
		tw := &grpcTrailersOnlyWriter{ResponseWriter: w}
		next.ServeHTTP(tw, r)
		if !tw.wroteHeader && !tw.wroteBody {
			tw.promoteTrailers()
		}
	})
}

func isGRPCContentType(ct string) bool {
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	ct = strings.TrimSpace(ct)
	return ct == "application/grpc" || strings.HasPrefix(ct, "application/grpc+")
}

type grpcTrailersOnlyWriter struct {
	http.ResponseWriter
	wroteHeader bool
	wroteBody   bool
}

func (w *grpcTrailersOnlyWriter) WriteHeader(code int) {
	w.wroteHeader = true
	w.ResponseWriter.WriteHeader(code)
}

func (w *grpcTrailersOnlyWriter) Write(p []byte) (int, error) {
	w.wroteHeader = true
	w.wroteBody = true
	return w.ResponseWriter.Write(p)
}

func (w *grpcTrailersOnlyWriter) Flush() {
	if !w.wroteHeader && !w.wroteBody && w.promoteTrailers() {
		// Let net/http end the stream on handler return so HTTP/2 emits a
		// single HEADERS(END_STREAM) frame rather than HEADERS + empty DATA.
		return
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		w.wroteHeader = true
		f.Flush()
	}
}

func (w *grpcTrailersOnlyWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *grpcTrailersOnlyWriter) promoteTrailers() bool {
	hdr := w.Header()
	hasStatus := false
	for k := range hdr {
		if strings.HasPrefix(k, http.TrailerPrefix) &&
			strings.EqualFold(strings.TrimPrefix(k, http.TrailerPrefix), "grpc-status") {
			hasStatus = true
			break
		}
	}
	if !hasStatus {
		return false
	}
	var keys []string
	for k := range hdr {
		if strings.HasPrefix(k, http.TrailerPrefix) {
			keys = append(keys, k)
		}
	}
	for _, k := range keys {
		vals := hdr[k]
		delete(hdr, k)
		name := strings.TrimPrefix(k, http.TrailerPrefix)
		for _, v := range vals {
			hdr.Add(name, v)
		}
	}
	return true
}

// certificateFiles names the PEM certificate and private key a server serves
// TLS with; with no certificate the server speaks cleartext.
type certificateFiles struct{ cert, key string }

func (c certificateFiles) set() bool { return c.cert != "" }

// serveConnect serves gRPC, gRPC-Web and the Connect protocol on one port until
// the context is cancelled. h2c carries HTTP/2 in cleartext, which is how an
// existing gRPC client reaches an address that offers no TLS.
func serveConnect(ctx context.Context, lis net.Listener, svc *sysmlgrpc.Service, ver string, origins map[string]struct{}, auth flags.Authenticators, certs certificateFiles, maxRequestBytes int) error {
	handler := connectHandler(svc, ver, origins, auth.Chain(), maxRequestBytes)
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	if certs.set() {
		srv.TLSConfig = &tls.Config{
			MinVersion: tls.VersionTLS12,
			NextProtos: []string{"h2", "http/1.1"},
		}
	} else {
		srv.Protocols = new(http.Protocols)
		srv.Protocols.SetHTTP1(true)
		srv.Protocols.SetUnencryptedHTTP2(true)
	}

	errs := make(chan error, 1)
	go func() {
		if certs.set() {
			slog.Info("Connect server listening",
				"addr", lis.Addr(), "protocols", "grpc, grpc-web, connect", "security", "TLS", "auth", auth.String())
			errs <- srv.ServeTLS(lis, certs.cert, certs.key)
			return
		}
		slog.Info("Connect server listening",
			"addr", lis.Addr(), "protocols", "grpc, grpc-web, connect", "security", "cleartext/h2c", "auth", auth.String())
		errs <- srv.Serve(lis)
	}()

	select {
	case err := <-errs:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}

	// ctx is already cancelled here, so shutdown runs on a copy that keeps its
	// values but not its cancellation.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("connect server shutdown: %w", err)
	}
	slog.Info("Connect server stopped")
	return nil
}
