package mcp

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/guard"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/catalog"
)

// TestPrincipalWorkspaceEvictsInactiveTenants checks that once principals close
// their MCP sessions, their workspaces are evicted least-recently-used when a
// new principal arrives past MaxPrincipalWorkspaces instead of locking the
// server permanently.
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
// with open sessions are not evicted when MaxPrincipalWorkspaces is reached,
// and that closing one immediately unblocks the next principal.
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
