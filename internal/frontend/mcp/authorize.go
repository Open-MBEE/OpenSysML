package mcp

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/guard"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/catalog"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/toolkit"
)

// CodeInsufficientScope is the JSON-RPC error code of a tools/call refused for
// a scope the principal lacks.
const CodeInsufficientScope = toolkit.CodeInsufficientScope

// methodCallTool is the request the tools' scopes gate.
const methodCallTool = "tools/call"

// methodListTools is the request that answers every tool with its input schema.
const methodListTools = "tools/list"

// resourceScopes are the requests that hand out or watch a resource's text,
// each with the scope its caller needs, as the tools reading a document have.
var resourceScopes = map[string]catalog.Scope{
	"resources/read":        catalog.ScopeRead,
	"resources/subscribe":   catalog.ScopeRead,
	"resources/unsubscribe": catalog.ScopeRead,
}

// principalKey is the TokenInfo.Extra entry the transport stores the verified
// guard.Principal under, so a request's handlers read the whole principal.
const principalKey = "principal"

// remoteAddrHeader carries the connection's remote address, which the SDK does
// not hand a request's handlers, from the HTTP transport to the audit line.
const remoteAddrHeader = "Sysml-Mcp-Remote-Addr"

// stdioRemote is the remote address of a call made over stdin and stdout.
const stdioRemote = "stdio"

// TokenInfoFor is the SDK's record of a verified bearer token for p: its
// UserID is p.ID(), which binds an MCP session to the principal that opened it.
func TokenInfoFor(p guard.Principal) *auth.TokenInfo {
	return &auth.TokenInfo{Scopes: p.Scopes, Expiration: p.Expires, UserID: p.ID(), Extra: map[string]any{principalKey: p}}
}

// principalOf is the principal a request was accepted for: the one the HTTP
// transport verified, or the local principal when it authenticated nobody.
func principalOf(req sdk.Request) guard.Principal {
	extra := req.GetExtra()
	if extra == nil || extra.TokenInfo == nil {
		return toolkit.LocalPrincipal()
	}
	if p, ok := extra.TokenInfo.Extra[principalKey].(guard.Principal); ok {
		return p
	}
	// A token verified by other code: the SDK's record is all there is to go by.
	return guard.Principal{Subject: extra.TokenInfo.UserID, Scopes: extra.TokenInfo.Scopes, Expires: extra.TokenInfo.Expiration, Source: "bearer"}
}

// remoteOf is where a request came from: the address the HTTP transport
// stamped, or stdio when there was no HTTP request.
func remoteOf(req sdk.Request) string {
	extra := req.GetExtra()
	if extra == nil || extra.Header == nil {
		return stdioRemote
	}
	return extra.Header.Get(remoteAddrHeader)
}

// stampRemoteAddr records each request's remote address where the SDK hands it
// to the request's handlers, over anything the client sent under that name.
func stampRemoteAddr(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set(remoteAddrHeader, r.RemoteAddr)
		next.ServeHTTP(w, r)
	})
}

// integralArguments is the receiving middleware that gives every tool its integer
// arguments in integer form, however the client wrote them.
func integralArguments(next sdk.MethodHandler) sdk.MethodHandler {
	var (
		mu      sync.Mutex
		schemas map[string]*jsonschema.Schema
	)
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		if params, ok := req.GetParams().(*sdk.CallToolParamsRaw); ok && params != nil && method == methodCallTool {
			mu.Lock()
			if schemas == nil {
				schemas = inputSchemas(ctx, next, req)
			}
			schema := schemas[params.Name]
			mu.Unlock()
			arguments, err := toolkit.IntegralArguments(params.Arguments, schema)
			if err != nil {
				return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: err.Error()}}}, nil
			}
			params.Arguments = arguments
		}
		return next(ctx, method, req)
	}
}

// inputSchemas is the input schema of every tool the server behind next lists, by tool
// name; nil when the server does not answer its list.
func inputSchemas(ctx context.Context, next sdk.MethodHandler, req sdk.Request) map[string]*jsonschema.Schema {
	session, _ := req.GetSession().(*sdk.ServerSession)
	schemas := map[string]*jsonschema.Schema{}
	params := &sdk.ListToolsParams{}
	for {
		res, err := next(ctx, methodListTools, &sdk.ListToolsRequest{Session: session, Params: params})
		list, ok := res.(*sdk.ListToolsResult)
		if err != nil || !ok {
			return nil
		}
		for _, tool := range list.Tools {
			raw, err := json.Marshal(tool.InputSchema)
			if err != nil {
				return nil
			}
			schema := new(jsonschema.Schema)
			if err := json.Unmarshal(raw, schema); err != nil {
				return nil
			}
			schemas[tool.Name] = schema
		}
		if params.Cursor = list.NextCursor; params.Cursor == "" {
			return schemas
		}
	}
}

// authorize is the receiving middleware every request passes first: handlers see the caller's principal in
// ctx, a tools/call or resource request without its scope is refused, and every tools/call logged.
func (s *Server) authorize(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		p := principalOf(req)
		ctx = guard.WithPrincipal(ctx, p)
		if scope, gated := resourceScopes[method]; gated && !toolkit.HasScope(p, scope) {
			return nil, toolkit.InsufficientScope(method, scope)
		}
		if method != methodCallTool {
			return next(ctx, method, req)
		}
		params, _ := req.GetParams().(*sdk.CallToolParamsRaw)
		var tool string
		if params != nil {
			tool = params.Name
		}
		// A tool this server does not serve is the SDK's to answer (unknown tool).
		entry, served := s.served[tool]
		start := time.Now()
		var (
			res     sdk.Result
			err     error
			outcome = "ok"
		)
		switch {
		case served && !toolkit.HasScope(p, entry.Scope):
			err = toolkit.InsufficientScope(tool, entry.Scope)
		default:
			called, release := s.requests.bound(ctx, req)
			// A call already over is not started: a tool need not watch its context.
			if err = called.Err(); err == nil {
				res, err = next(called, method, req)
			}
			release()
		}
		scope := entry.Scope
		if refused, ok := toolkit.RefusedScope(err); ok {
			// A handler refuses too, for a command needing more than its tool's floor.
			outcome, scope = "refused", refused
		} else if err != nil || failed(res) {
			outcome = "error"
		}
		logger := s.logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.LogAttrs(ctx, slog.LevelInfo, "tools/call",
			slog.String("principal", p.Subject),
			slog.String("source", p.Source),
			slog.String("remote", remoteOf(req)),
			slog.String("tool", tool),
			slog.String("scope", string(scope)),
			slog.String("outcome", outcome),
			slog.Duration("duration", time.Since(start)),
		)
		return res, err
	}
}

// failed reports a tools/call the tool answered with an error result.
func failed(res sdk.Result) bool {
	r, ok := res.(*sdk.CallToolResult)
	return ok && r != nil && r.IsError
}
