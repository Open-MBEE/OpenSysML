// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/guard"
	"google.golang.org/protobuf/proto"
)

// tokenEnv is the environment variable the bearer token is read from when no
// flag names one.
const tokenEnv = "OPENSYSML_GRPC_TOKEN" // #nosec G101 -- a variable name, not a credential

// realm names this service in a WWW-Authenticate challenge.
const realm = "sysml-grpc"

// access is the door every call passes: the authenticators a call's credential
// must satisfy, when any is configured, and the log line each call leaves.
type access struct {
	chain guard.Chain
}

// admit classifies a call's Authorization value: the context to serve it in,
// carrying the principal it was authenticated as, or why it is refused.
func (a access) admit(ctx context.Context, authorization string) (context.Context, guard.Refusal) {
	if len(a.chain) == 0 {
		return ctx, guard.Accepted
	}
	principal, refusal := a.chain.Verify(ctx, authorization, nil)
	if refusal != guard.Accepted {
		return ctx, refusal
	}
	return guard.WithPrincipal(ctx, principal), guard.Accepted
}

// logCall writes the one line a call leaves: who called what over which
// protocol, how it ended, how long it took, and who it was authenticated as.
func logCall(ctx context.Context, protocol, peer, method, code string, dur time.Duration) {
	attrs := []any{
		"peer", peer,
		"method", method,
		"protocol", protocol,
		"code", code,
		"duration_ms", dur.Milliseconds(),
	}
	if principal, ok := guard.PrincipalFrom(ctx); ok {
		attrs = append(attrs, "authenticated", true, "subject", principal.Subject, "source", principal.Source)
	} else {
		attrs = append(attrs, "authenticated", false)
	}
	slog.Info("call", attrs...)
}

// logRefusal records a call turned away at the door and who knocked; what
// they presented is never written.
func logRefusal(protocol, peer, method string, refusal guard.Refusal, dur time.Duration) {
	slog.Warn("call refused: "+refusal.String(),
		"peer", peer,
		"method", method,
		"protocol", protocol,
		"code", codeFor(refusal).String(),
		"duration_ms", dur.Milliseconds(),
		"authenticated", false,
	)
}

// codeFor is the code a refusal is answered with, as its HTTP status says: 403 is
// permission denied, 503 unavailable (RFC 6750 § 3.1), the rest unauthenticated.
func codeFor(refusal guard.Refusal) connect.Code {
	switch refusal.HTTPStatus() {
	case http.StatusForbidden:
		return connect.CodePermissionDenied
	case http.StatusServiceUnavailable:
		return connect.CodeUnavailable
	}
	return connect.CodeUnauthenticated
}

// refused is the error a refused call is answered with: the code the wire
// contract reserves for it, carrying the RFC 6750 challenge.
func refused(refusal guard.Refusal) *connect.Error {
	err := connect.NewError(codeFor(refusal), errors.New(refusal.Message()))
	err.Meta().Set("WWW-Authenticate", refusal.Challenge(realm))
	return err
}

// codeOf names how a call ended: ok, or the code its error reaches the client
// with, which for a bare context error is canceled or deadline_exceeded.
func codeOf(err error) string {
	var coded *connect.Error
	switch {
	case err == nil:
		return "ok"
	case errors.As(err, &coded):
		return coded.Code().String()
	case errors.Is(err, context.Canceled):
		return connect.CodeCanceled.String()
	case errors.Is(err, context.DeadlineExceeded):
		return connect.CodeDeadlineExceeded.String()
	}
	return connect.CodeUnknown.String()
}

// gate is the access policy as a Connect request gate: it admits or refuses a
// call, unary or streaming, on its headers, before any of its body is read.
func (a access) gate(ctx context.Context, spec connect.Spec, peer connect.Peer, header http.Header) (context.Context, error) {
	start := time.Now()
	ctx, refusal := a.admit(ctx, header.Get("Authorization"))
	if refusal != guard.Accepted {
		logRefusal(peer.Protocol, peer.Addr, spec.Procedure, refusal, time.Since(start))
		return nil, refused(refusal)
	}
	return ctx, nil
}

// connectLog writes the line each admitted call leaves, on unary calls and on
// the streams reflection answers alike.
type connectLog struct{}

func (connectLog) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		start := time.Now()
		res, err := next(ctx, req)
		if err == nil {
			warnLargeJSON(req, res)
		}
		logCall(ctx, req.Peer().Protocol, req.Peer().Addr, req.Spec().Procedure, codeOf(err), time.Since(start))
		return res, err
	}
}

func (connectLog) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}

func (connectLog) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		start := time.Now()
		err := next(ctx, conn)
		logCall(ctx, conn.Peer().Protocol, conn.Peer().Addr, conn.Spec().Procedure, codeOf(err), time.Since(start))
		return err
	}
}

// warnLargeJSON notes a JSON answer large enough that protobuf would have
// been several times cheaper.
func warnLargeJSON(req connect.AnyRequest, res connect.AnyResponse) {
	if !strings.Contains(strings.ToLower(req.Header().Get("Content-Type")), "json") {
		return
	}
	message, ok := res.Any().(proto.Message)
	if !ok {
		return
	}
	if size := proto.Size(message); size >= 256*1024 {
		slog.Warn("large JSON response; a protobuf body is several times cheaper for large answers",
			"procedure", req.Spec().Procedure,
			"protobuf_size_bytes", size)
	}
}
