// Package mcp serves OpenSysML to coding agents over the Model Context
// Protocol: one server over a workspace root, its tools in three groups. The
// workspace group is the language server (diagnostics, navigation, editing,
// rendering), the runtime group is the one-shot service (evaluate, instantiate,
// execute, verify, query, convert), and the session group is named REPL sessions
// whose model and runs persist across calls.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	sysmlgrpc "github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/guard"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/catalog"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/lsptools"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/runtimetools"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/sessiontools"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/toolkit"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// Group names a set of tools a server registers together.
type Group = catalog.Group

// The groups a server can serve; see the catalog for the tools of each.
const (
	GroupLSP     = catalog.GroupLSP
	GroupRuntime = catalog.GroupRuntime
	GroupSession = catalog.GroupSession
)

// AllGroups is every group, the default selection.
var AllGroups = []Group{GroupLSP, GroupRuntime, GroupSession}

// ParseGroups reads a comma-separated group list as the -tools flag takes it;
// "all" and the empty string are every group.
func ParseGroups(spec string) ([]Group, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" || spec == "all" {
		return slices.Clone(AllGroups), nil
	}
	var groups []Group
	for _, name := range strings.Split(spec, ",") {
		g := Group(strings.TrimSpace(name))
		if !slices.Contains(AllGroups, g) {
			return nil, fmt.Errorf("unknown tool group %q; the groups are lsp, runtime and session", name)
		}
		if !slices.Contains(groups, g) {
			groups = append(groups, g)
		}
	}
	return groups, nil
}

// Config is what a server is built from.
type Config struct {
	// Root is the workspace folder the language server indexes.
	Root string
	// Groups are the tool groups to register; nil is every group, and a group
	// named twice is registered once.
	Groups []Group
	// Version is what the server reports as its version.
	Version string
	// Workspace is the language server's workspace, indexed at start; nil makes one
	// with NewWorkspace on the first workspace call.
	Workspace *model.Workspace
	// NewWorkspace makes the workspace of a further principal, configured as
	// Workspace is; nil makes a default one.
	NewWorkspace func() *model.Workspace
	// CacheSize bounds the runtime service's parsed-model cache; 0 is the
	// service's default of 100.
	CacheSize int
	// UserLibraryPath supplies shared user definitions to the runtime group.
	UserLibraryPath string
	// Records is the record cache the runtime service keeps the analysis of the
	// models it parses in; nil keeps none.
	Records *libs.Cache
	// UnavailableCapabilities are capabilities the runtime service deliberately
	// lacks, for conformance testing of a client's fallbacks; nil lacks none.
	UnavailableCapabilities []string
	// NewSession makes a REPL session for the session group.
	NewSession sessiontools.Factory
	// Logger, if set, receives the server's log of protocol activity.
	Logger *slog.Logger
	// Instructions is what the server tells a client about using it.
	Instructions string
}

// Server is an MCP server over the OpenSysML surfaces its groups need.
type Server struct {
	sdk      *sdk.Server
	logger   *slog.Logger
	served   map[string]catalog.Entry
	lsp      *lsptools.Host
	runtime  *sysmlgrpc.Service
	sessions *sessiontools.Manager

	cfg    Config
	groups []Group
	// requests is what ends a tools/call over HTTP whose client hung up.
	requests liveRequests
	// mu guards tenants: the protocol server, workspace and runtime models of each principal
	// other than the operator's, keyed by guard.Principal.ID and made on its first session.
	mu               sync.Mutex
	tenants          map[string]*tenant
	now              func() time.Time
	draftIdleTimeout time.Duration
	// closed is set by Close: a principal's server still being built then is closed, not held.
	closed bool
}

// tenant is one principal's protocol server over its own language server workspace and
// runtime models, so a document it opens or an object it builds is no other principal's.
type tenant struct {
	sdk *sdk.Server
	lsp *lsptools.Host
	// ready closes once the server is built or could not be, which leaves sdk nil.
	ready           chan struct{}
	lastUsed        atomic.Int64
	connectingUntil atomic.Int64
	pending         atomic.Int32
}

func (s *Server) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func extendDeadline(target *atomic.Int64, deadline int64) {
	for {
		cur := target.Load()
		if cur >= deadline || target.CompareAndSwap(cur, deadline) {
			return
		}
	}
}

func (t *tenant) decPending() {
	for {
		cur := t.pending.Load()
		if cur <= 0 || t.pending.CompareAndSwap(cur, cur-1) {
			return
		}
	}
}

func (t *tenant) touch(now func() time.Time) sdk.Middleware {
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			t.lastUsed.Store(now().UnixNano())
			if method == "initialize" || method == "server/discover" {
				t.decPending()
			}
			return next(ctx, method, req)
		}
	}
}

func (t *tenant) evictable(now int64, draftIdle time.Duration) bool {
	if t.sdk == nil {
		return false
	}
	if t.pending.Load() > 0 && now < t.connectingUntil.Load() {
		return false
	}
	for range t.sdk.Sessions() {
		return false
	}
	if t.lsp != nil && t.lsp.HasUnsavedDocuments() && draftIdle > 0 && now-t.lastUsed.Load() < int64(draftIdle) {
		return false
	}
	return true
}

// tenantConnectGrace protects an attaching session before initialize arrives.
const tenantConnectGrace = 30 * time.Second

// DefaultWorkspaceDraftIdleTimeout keeps disconnected unsaved open_document drafts before eviction.
const DefaultWorkspaceDraftIdleTimeout = sessiontools.DefaultSessionIdleTimeout

// MaxPrincipalWorkspaces bounds concurrent principal workspaces; inactive ones evict LRU.
const MaxPrincipalWorkspaces = 32

// New builds a server from cfg that loads no library and indexes nothing until a
// tool needs it: the first workspace call indexes the root, the first runtime
// call builds the library index, so a client that calls nothing holds neither.
func New(ctx context.Context, cfg Config) (*Server, error) {
	groups := cfg.Groups
	if groups == nil {
		groups = AllGroups
	}
	groups = slices.Compact(slices.Sorted(slices.Values(groups)))
	s := &Server{
		logger:           cfg.Logger,
		cfg:              cfg,
		groups:           groups,
		tenants:          map[string]*tenant{},
		now:              time.Now,
		draftIdleTimeout: DefaultWorkspaceDraftIdleTimeout,
	}
	s.served = map[string]catalog.Entry{}
	for _, e := range catalog.Entries(groups...) {
		s.served[e.Name] = e
	}

	for _, g := range groups {
		switch g {
		case GroupLSP:
		case GroupRuntime:
			size := cfg.CacheSize
			if size == 0 {
				size = 100
			}
			var svc *sysmlgrpc.Service
			var err error
			options := []sysmlgrpc.Option{sysmlgrpc.WithRecordCache(cfg.Records)}
			if cfg.UserLibraryPath != "" {
				options = append(options, sysmlgrpc.WithUserLibraryPath(cfg.UserLibraryPath))
			}
			if len(cfg.UnavailableCapabilities) == 0 {
				svc, err = sysmlgrpc.NewService(size, cfg.Version, options...)
			} else {
				svc, err = sysmlgrpc.NewServiceWithUnavailableCapabilitiesForTesting(size, cfg.Version, cfg.UnavailableCapabilities,
					options...)
			}
			if err != nil {
				s.Close(ctx)
				return nil, fmt.Errorf("starting the runtime service: %w", err)
			}
			s.runtime = svc
		case GroupSession:
			if cfg.NewSession == nil {
				s.Close(ctx)
				return nil, fmt.Errorf("the session group needs a session factory")
			}
			sessions, err := sessiontools.NewManager(cfg.Root, cfg.NewSession)
			if err != nil {
				s.Close(ctx)
				return nil, err
			}
			s.sessions = sessions
		default:
			s.Close(ctx)
			return nil, fmt.Errorf("unknown tool group %q", g)
		}
	}
	own, err := s.build(ctx, cfg.Workspace, s.runtime, nil)
	if err != nil {
		s.Close(ctx)
		return nil, err
	}
	s.sdk, s.lsp = own.sdk, own.lsp
	return s, nil
}

// build is a protocol server with the groups' tools registered over the server's
// sessions, the runtime service given and a language server of its own: over ws,
// indexed now, or with none given over a workspace made on the first workspace call.
func (s *Server) build(ctx context.Context, ws *model.Workspace, runtime *sysmlgrpc.Service, onRequest sdk.Middleware) (*tenant, error) {
	t := &tenant{sdk: sdk.NewServer(&sdk.Implementation{
		Name:       "sysml-mcp",
		Title:      "OpenSysML",
		Version:    s.cfg.Version,
		WebsiteURL: "https://github.com/Open-MBEE/OpenSysML",
	}, &sdk.ServerOptions{Logger: s.cfg.Logger, Instructions: s.cfg.Instructions})}
	if onRequest != nil {
		t.sdk.AddReceivingMiddleware(onRequest, s.authorize, integralArguments)
	} else {
		t.sdk.AddReceivingMiddleware(s.authorize, integralArguments)
	}
	for _, g := range s.groups {
		switch g {
		case GroupLSP:
			var host *lsptools.Host
			var err error
			if ws != nil {
				host, err = lsptools.NewHost(ctx, s.cfg.Root, ws, s.cfg.Version)
			} else {
				host, err = lsptools.OpenHost(s.cfg.Root, s.newWorkspace, s.cfg.Version)
			}
			if err != nil {
				return nil, err
			}
			t.lsp = host
			lsptools.Register(t.sdk, host)
		case GroupRuntime:
			if err := runtimetools.Register(t.sdk, runtime, s.cfg.Root); err != nil {
				t.close(ctx)
				return nil, err
			}
		case GroupSession:
			sessiontools.Register(t.sdk, s.sessions)
		}
	}
	registerCatalog(t.sdk, s.groups)
	return t, nil
}

// newWorkspace is a workspace configured as the one the server started over.
func (s *Server) newWorkspace() *model.Workspace {
	if s.cfg.NewWorkspace != nil {
		return s.cfg.NewWorkspace()
	}
	return model.NewWorkspace()
}

func (t *tenant) close(ctx context.Context) {
	if t.lsp != nil {
		_ = t.lsp.Close(ctx)
	}
}

// operates reports whether p is the operator's own principal, served by the server built
// at start: the local caller, or the static token's holder; one transport has only one.
func operates(p guard.Principal) bool {
	return p.Source == toolkit.LocalSource || p.Source == guard.SourceStaticToken
}

// serverFor is the protocol server for p's new session: with the workspace or runtime group, one
// per authenticated principal, made on first use; nil when it cannot be built or the bound is met.
func (s *Server) serverFor(ctx context.Context, p guard.Principal) *sdk.Server {
	if (s.lsp == nil && s.runtime == nil) || operates(p) {
		return s.sdk
	}
	logger := s.logger
	if logger == nil {
		logger = slog.Default()
	}
	now := s.clock()
	nowNano := now.UnixNano()
	graceNano := now.Add(tenantConnectGrace).UnixNano()
	var evicted *tenant
	var evictID string
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	t, held := s.tenants[p.ID()]
	if !held {
		if len(s.tenants) >= MaxPrincipalWorkspaces {
			evictID, evicted = s.leastRecentEvictable(nowNano)
			if evicted == nil {
				s.mu.Unlock()
				logger.Warn("refusing a session: all principal workspaces are active or hold recent unsaved drafts", "principal", p.Subject, "source", p.Source, "bound", MaxPrincipalWorkspaces)
				return nil
			}
			delete(s.tenants, evictID)
		}
		t = &tenant{ready: make(chan struct{})}
		t.lastUsed.Store(nowNano)
		t.pending.Store(1)
		t.connectingUntil.Store(graceNano)
		s.tenants[p.ID()] = t
	} else {
		t.lastUsed.Store(nowNano)
		t.pending.Add(1)
		extendDeadline(&t.connectingUntil, graceNano)
	}
	s.mu.Unlock()
	if evicted != nil {
		if s.sessions != nil {
			s.sessions.ForgetExpired(evictID)
		}
		evicted.close(context.WithoutCancel(ctx))
	}
	if held {
		return t.awaitBuilt(ctx)
	}
	// The build runs outside the lock, under the request.
	built, err := s.buildFor(ctx, t.touch(s.clock))
	if err == nil && ctx.Err() != nil {
		built.close(context.WithoutCancel(ctx))
		err = ctx.Err()
	}
	s.mu.Lock()
	if err == nil && s.closed {
		built.close(context.WithoutCancel(ctx))
		err = errors.New("the server is closed")
	}
	if err != nil {
		if s.tenants[p.ID()] == t {
			delete(s.tenants, p.ID())
		}
	} else {
		t.sdk, t.lsp = built.sdk, built.lsp
	}
	s.mu.Unlock()
	close(t.ready)
	if err != nil {
		logger.Error("refusing a session: the principal's server could not be built", "principal", p.Subject, "source", p.Source, "error", err)
		return nil
	}
	return t.sdk
}

// leastRecentEvictable is the evictable tenant used longest ago and its id, or nil; the caller holds s.mu.
func (s *Server) leastRecentEvictable(nowNano int64) (string, *tenant) {
	var evictID string
	var evicted *tenant
	var oldest int64
	for id, cand := range s.tenants {
		if !cand.evictable(nowNano, s.draftIdleTimeout) {
			continue
		}
		used := cand.lastUsed.Load()
		if evicted == nil || used < oldest {
			evictID, evicted, oldest = id, cand, used
		}
	}
	return evictID, evicted
}

// awaitBuilt waits for another request's build of the tenant and gives its server, or nil where none came.
func (t *tenant) awaitBuilt(ctx context.Context) *sdk.Server {
	select {
	case <-t.ready:
	case <-ctx.Done():
		t.decPending()
		return nil
	}
	if t.sdk == nil {
		t.decPending()
	}
	return t.sdk
}

// buildFor is build for a further principal: a workspace of its own, made on its
// first workspace call, and runtime models no other principal reads.
func (s *Server) buildFor(ctx context.Context, onRequest sdk.Middleware) (*tenant, error) {
	runtime := s.runtime
	if runtime != nil {
		var err error
		if runtime, err = runtime.Isolated(); err != nil {
			return nil, err
		}
	}
	return s.build(ctx, nil, runtime, onRequest)
}

// protocolServers are the protocol servers built so far: the operator's, then
// each other principal's.
func (s *Server) protocolServers() []*sdk.Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	servers := []*sdk.Server{s.sdk}
	for _, t := range s.tenants {
		if t.sdk != nil {
			servers = append(servers, t.sdk)
		}
	}
	return servers
}

// Run serves one client over t until the client ends the session or ctx is
// cancelled; ServeHTTP serves many over a listener.
func (s *Server) Run(ctx context.Context, t sdk.Transport) error {
	return s.sdk.Run(ctx, t)
}

// Close releases what the groups hold: the language server session, the
// runtime service and every REPL session.
func (s *Server) Close(ctx context.Context) {
	if s.sessions != nil {
		s.sessions.CloseAll()
	}
	if s.runtime != nil {
		s.runtime.Close()
	}
	if s.lsp != nil {
		_ = s.lsp.Close(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for id, t := range s.tenants {
		t.close(ctx)
		delete(s.tenants, id)
	}
}
