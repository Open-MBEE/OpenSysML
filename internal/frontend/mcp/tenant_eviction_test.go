package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/guard"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/catalog"
)

// TestPrincipalWorkspaceEvictsInactiveTenants checks that closed principals are
// evicted LRU when a new principal arrives past MaxPrincipalWorkspaces.
func TestPrincipalWorkspaceEvictsInactiveTenants(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "model.sysml"), []byte("package M;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	keys := tokens{}
	for i := range MaxPrincipalWorkspaces + 2 {
		keys[fmt.Sprintf("key-%d", i)] = guard.Principal{
			Subject: fmt.Sprintf("user-%d", i),
			Source:  "api-key",
			Scopes:  []string{string(catalog.ScopeRead)},
		}
	}
	var logs bytes.Buffer
	endpoint, stop := serveHTTPWith(t, Config{Root: root, Groups: []Group{GroupLSP}, Version: "test"}, &logs, "127.0.0.1:0", BearerToken{Authenticator: keys})
	defer stop()

	// Connect and close MaxPrincipalWorkspaces distinct principals.
	for i := range MaxPrincipalWorkspaces {
		cs := connectAs(t, endpoint, fmt.Sprintf("key-%d", i))
		if err := cs.Close(); err != nil {
			t.Fatalf("close user-%d: %v", i, err)
		}
	}

	// A fresh principal past the bound succeeds by evicting an inactive tenant.
	cs := connectAs(t, endpoint, fmt.Sprintf("key-%d", MaxPrincipalWorkspaces))
	defer func() { _ = cs.Close() }()
	got, err := readWorkspace(cs, "model.sysml")
	if err != nil {
		t.Fatalf("user-%d readWorkspace after eviction: %v", MaxPrincipalWorkspaces, err)
	}
	if got != "package M;\n" {
		t.Errorf("readWorkspace = %q, want %q", got, "package M;\n")
	}
}

// TestPrincipalWorkspaceRefusesWhenAllTenantsActive checks that live principals
// are not evicted at the bound and closing one unblocks the next principal.
func TestPrincipalWorkspaceRefusesWhenAllTenantsActive(t *testing.T) {
	root := t.TempDir()
	keys := tokens{}
	for i := range MaxPrincipalWorkspaces + 1 {
		keys[fmt.Sprintf("key-%d", i)] = guard.Principal{
			Subject: fmt.Sprintf("active-%d", i),
			Source:  "api-key",
			Scopes:  []string{string(catalog.ScopeRead)},
		}
	}
	var logs bytes.Buffer
	endpoint, stop := serveHTTPWith(t, Config{Root: root, Groups: []Group{GroupLSP}, Version: "test"}, &logs, "127.0.0.1:0", BearerToken{Authenticator: keys})
	defer stop()

	open := make([]*sdk.ClientSession, 0, MaxPrincipalWorkspaces)
	for i := range MaxPrincipalWorkspaces {
		open = append(open, connectAs(t, endpoint, fmt.Sprintf("key-%d", i)))
	}
	t.Cleanup(func() {
		for _, cs := range open {
			_ = cs.Close()
		}
	})

	// All slots hold live sessions, so the next principal must be refused.
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil)
	_, err := client.Connect(context.Background(), &sdk.StreamableClientTransport{
		Endpoint:   endpoint,
		HTTPClient: &http.Client{Transport: bearer(fmt.Sprintf("key-%d", MaxPrincipalWorkspaces))},
	}, nil)
	if err == nil {
		t.Fatal("connected past MaxPrincipalWorkspaces while every tenant had a live session")
	}

	// Closing one live session frees its tenant for eviction.
	if err := open[0].Close(); err != nil {
		t.Fatalf("close active-0: %v", err)
	}
	cs := connectAs(t, endpoint, fmt.Sprintf("key-%d", MaxPrincipalWorkspaces))
	_ = cs.Close()
}

// TestPrincipalWorkspacePendingConnectSurvivesSiblingTraffic checks that a
// sibling session's requests and close do not clear a pending connect's grace.
func TestPrincipalWorkspacePendingConnectSurvivesSiblingTraffic(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "model.sysml"), []byte("package M;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	srv, err := New(ctx, Config{Root: root, Groups: []Group{GroupLSP}, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close(ctx)

	principal := func(i int) guard.Principal {
		return guard.Principal{
			Subject: fmt.Sprintf("race-%d", i),
			Source:  "api-key",
			Scopes:  []string{string(catalog.ScopeRead), string(catalog.ScopeWrite)},
		}
	}
	connectInMem := func(sdkSrv *sdk.Server) (*sdk.ClientSession, func() error) {
		t.Helper()
		ct, st := sdk.NewInMemoryTransports()
		ss, err := sdkSrv.Connect(ctx, st, nil)
		if err != nil {
			t.Fatalf("server connect: %v", err)
		}
		client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil)
		cs, err := client.Connect(ctx, ct, nil)
		if err != nil {
			t.Fatalf("client connect: %v", err)
		}
		return cs, func() error {
			err := cs.Close()
			_ = ss.Wait()
			return err
		}
	}

	// Open S1 for p0 and 31 active sessions for p1..p31 to fill all 32 slots.
	p0 := principal(0)
	sdk0 := srv.serverFor(ctx, p0)
	if sdk0 == nil {
		t.Fatal("p0 serverFor returned nil")
	}
	s1, closeS1 := connectInMem(sdk0)

	others := make([]func() error, 0, MaxPrincipalWorkspaces-1)
	for i := 1; i < MaxPrincipalWorkspaces; i++ {
		sdkI := srv.serverFor(ctx, principal(i))
		if sdkI == nil {
			t.Fatalf("p%d serverFor returned nil", i)
		}
		_, closeI := connectInMem(sdkI)
		others = append(others, closeI)
	}
	t.Cleanup(func() {
		for _, closeFn := range others {
			_ = closeFn()
		}
	})

	// S2 calls serverFor for p0 while S1 sends ListTools and closes.
	sdk0ForS2 := srv.serverFor(ctx, p0)
	if sdk0ForS2 != sdk0 {
		t.Fatal("p0 second serverFor returned a different server")
	}
	if _, err := s1.ListTools(ctx, &sdk.ListToolsParams{}); err != nil {
		t.Fatalf("S1 ListTools: %v", err)
	}
	if err := closeS1(); err != nil {
		t.Fatalf("S1 close: %v", err)
	}

	// p32 must not evict p0 while S2 has not completed initialize.
	if got := srv.serverFor(ctx, principal(MaxPrincipalWorkspaces)); got != nil {
		t.Fatal("p32 evicted p0 while S2 was still attaching")
	}

	// S2 completes attachment and uses open_document on its live workspace.
	s2, closeS2 := connectInMem(sdk0ForS2)
	defer func() { _ = closeS2() }()
	res, err := s2.CallTool(ctx, &sdk.CallToolParams{
		Name:      "open_document",
		Arguments: map[string]any{"path": "model.sysml", "text": "package Draft;\n"},
	})
	if err != nil {
		t.Fatalf("S2 open_document call: %v", err)
	}
	if res.IsError {
		t.Fatalf("S2 open_document returned tool error: %+v", res.Content)
	}
}

// TestPrincipalWorkspaceRetainsUnsavedDraftsUntilIdleTimeout checks that a
// disconnected tenant with unsaved drafts is kept for 30m before eviction.
func TestPrincipalWorkspaceRetainsUnsavedDraftsUntilIdleTimeout(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "model.sysml"), []byte("package Disk;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	srv, err := New(ctx, Config{Root: root, Groups: []Group{GroupLSP}, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close(ctx)

	var mu sync.Mutex
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	srv.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	}
	advance := func(d time.Duration) {
		mu.Lock()
		clock = clock.Add(d)
		mu.Unlock()
	}

	principal := func(i int) guard.Principal {
		return guard.Principal{
			Subject: fmt.Sprintf("draft-%d", i),
			Source:  "api-key",
			Scopes:  []string{string(catalog.ScopeRead), string(catalog.ScopeWrite)},
		}
	}
	connectInMem := func(sdkSrv *sdk.Server) (*sdk.ClientSession, func() error) {
		t.Helper()
		ct, st := sdk.NewInMemoryTransports()
		ss, err := sdkSrv.Connect(ctx, st, nil)
		if err != nil {
			t.Fatalf("server connect: %v", err)
		}
		client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil)
		cs, err := client.Connect(ctx, ct, nil)
		if err != nil {
			t.Fatalf("client connect: %v", err)
		}
		return cs, func() error {
			err := cs.Close()
			_ = ss.Wait()
			return err
		}
	}

	// user-0 opens an unsaved draft over Disk and disconnects.
	p0 := principal(0)
	cs0, close0 := connectInMem(srv.serverFor(ctx, p0))
	res, err := cs0.CallTool(ctx, &sdk.CallToolParams{
		Name:      "open_document",
		Arguments: map[string]any{"path": "model.sysml", "text": "package Draft;\n"},
	})
	if err != nil || res.IsError {
		t.Fatalf("user-0 open_document: err=%v res=%+v", err, res)
	}
	if err := close0(); err != nil {
		t.Fatalf("close user-0: %v", err)
	}

	// Fill the remaining 31 slots with active principals.
	others := make([]func() error, 0, MaxPrincipalWorkspaces-1)
	for i := 1; i < MaxPrincipalWorkspaces; i++ {
		sdkI := srv.serverFor(ctx, principal(i))
		if sdkI == nil {
			t.Fatalf("p%d serverFor returned nil", i)
		}
		_, closeI := connectInMem(sdkI)
		others = append(others, closeI)
	}
	t.Cleanup(func() {
		for _, closeFn := range others {
			_ = closeFn()
		}
	})

	// Before 30m idle, user-0's unsaved draft protects it, so p32 is refused.
	if got := srv.serverFor(ctx, principal(MaxPrincipalWorkspaces)); got != nil {
		t.Fatal("evicted disconnected tenant with unsaved draft before idle timeout")
	}

	// Reconnecting before 30m still sees Draft rather than Disk.
	cs0Again, close0Again := connectInMem(srv.serverFor(ctx, p0))
	symRes, err := cs0Again.CallTool(ctx, &sdk.CallToolParams{
		Name:      "document_symbols",
		Arguments: map[string]any{"path": "model.sysml"},
	})
	if err != nil || symRes.IsError {
		t.Fatalf("document_symbols after reconnect: err=%v res=%+v", err, symRes)
	}
	raw, _ := json.Marshal(symRes.Content)
	if !strings.Contains(string(raw), "Draft") {
		t.Fatalf("reconnected tenant lost unsaved draft: %s", string(raw))
	}
	if err := close0Again(); err != nil {
		t.Fatalf("close user-0 reconnect: %v", err)
	}

	// After 30m+1s idle, user-0 becomes evictable and p32 succeeds.
	advance(DefaultWorkspaceDraftIdleTimeout + time.Second)
	sdk32 := srv.serverFor(ctx, principal(MaxPrincipalWorkspaces))
	if sdk32 == nil {
		t.Fatal("p32 refused after user-0 exceeded draft idle timeout")
	}
	_, close32 := connectInMem(sdk32)
	_ = close32()
}

// TestPrincipalWorkspaceEvictsCleanOpenDocument checks that an open_document
// buffer matching disk does not block eviction of a disconnected tenant.
func TestPrincipalWorkspaceEvictsCleanOpenDocument(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "model.sysml"), []byte("package Disk;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	srv, err := New(ctx, Config{Root: root, Groups: []Group{GroupLSP}, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close(ctx)

	principal := func(i int) guard.Principal {
		return guard.Principal{
			Subject: fmt.Sprintf("clean-%d", i),
			Source:  "api-key",
			Scopes:  []string{string(catalog.ScopeRead), string(catalog.ScopeWrite)},
		}
	}
	connectInMem := func(sdkSrv *sdk.Server) (*sdk.ClientSession, func() error) {
		t.Helper()
		ct, st := sdk.NewInMemoryTransports()
		ss, err := sdkSrv.Connect(ctx, st, nil)
		if err != nil {
			t.Fatalf("server connect: %v", err)
		}
		client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil)
		cs, err := client.Connect(ctx, ct, nil)
		if err != nil {
			t.Fatalf("client connect: %v", err)
		}
		return cs, func() error {
			err := cs.Close()
			_ = ss.Wait()
			return err
		}
	}

	// user-0 opens model.sysml with the exact on-disk text and disconnects.
	cs0, close0 := connectInMem(srv.serverFor(ctx, principal(0)))
	res, err := cs0.CallTool(ctx, &sdk.CallToolParams{
		Name:      "open_document",
		Arguments: map[string]any{"path": "model.sysml", "text": "package Disk;\n"},
	})
	if err != nil || res.IsError {
		t.Fatalf("open_document: err=%v res=%+v", err, res)
	}
	if err := close0(); err != nil {
		t.Fatalf("close user-0: %v", err)
	}

	others := make([]func() error, 0, MaxPrincipalWorkspaces-1)
	for i := 1; i < MaxPrincipalWorkspaces; i++ {
		_, closeI := connectInMem(srv.serverFor(ctx, principal(i)))
		others = append(others, closeI)
	}
	t.Cleanup(func() {
		for _, closeFn := range others {
			_ = closeFn()
		}
	})

	// Clean open buffer has no unsaved edits, so p32 can evict user-0 immediately.
	sdk32 := srv.serverFor(ctx, principal(MaxPrincipalWorkspaces))
	if sdk32 == nil {
		t.Fatal("p32 refused even though user-0 only held a clean open buffer")
	}
	_, close32 := connectInMem(sdk32)
	_ = close32()
}
