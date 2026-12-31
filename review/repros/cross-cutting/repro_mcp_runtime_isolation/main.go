//go:build review_repro

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/guard"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/catalog"
)

type principals map[string]guard.Principal

func (a principals) Verify(_ context.Context, authorization string, _ *http.Request) (guard.Principal, guard.Refusal) {
	token, refusal := guard.Bearer(authorization)
	if refusal != guard.Accepted {
		return guard.Principal{}, refusal
	}
	p, ok := a[token]
	if !ok {
		return guard.Principal{}, guard.Mismatch
	}
	return p, guard.Accepted
}

func (principals) Metadata() guard.ResourceMetadata { return guard.ResourceMetadata{} }

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func resultText(res *sdk.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if t, ok := c.(*sdk.TextContent); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String()
}

func connect(endpoint, token string) (*sdk.ClientSession, error) {
	c := sdk.NewClient(&sdk.Implementation{Name: "repro", Version: "0"}, nil)
	transport := &sdk.StreamableClientTransport{Endpoint: endpoint, HTTPClient: &http.Client{Transport: bearer(token)}}
	return c.Connect(context.Background(), transport, nil)
}

func main() {
	root, err := os.MkdirTemp("", "mcp-isolation-repro-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(root)
	model := "package Demo { private import ScalarValues::*; part def Vehicle { attribute mass : Real = 1200.0; } part sedan : Vehicle; }\n"
	if err := os.WriteFile(filepath.Join(root, "demo.sysml"), []byte(model), 0o600); err != nil {
		panic(err)
	}
	auth := principals{
		"alice-key": {Subject: "alice", Name: "alice", Source: "api-key", Scopes: []string{string(catalog.ScopeRead), string(catalog.ScopeExecute)}},
		"bob-key":   {Subject: "bob", Name: "bob", Source: "api-key", Scopes: []string{string(catalog.ScopeRead), string(catalog.ScopeExecute)}},
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- mcp.ServeHTTP(ctx, mcp.Config{
			Root:    root,
			Groups:  []mcp.Group{mcp.GroupLSP, mcp.GroupRuntime},
			Version: "repro",
			Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		}, mcp.HTTPConfig{
			Listener: lis,
			Token:    mcp.BearerToken{Authenticator: auth},
			Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		})
	}()
	base := "http://" + lis.Addr().String()
	deadline := time.Now().Add(30 * time.Second)
	for {
		resp, err := http.Get(base + mcp.ReadyPath)
		if err == nil && resp.StatusCode == http.StatusOK {
			resp.Body.Close()
			break
		}
		if err != nil && time.Now().After(deadline) {
			fmt.Fprintf(os.Stderr, "server not ready: %v\n", err)
			os.Exit(2)
		}
		if resp != nil {
			resp.Body.Close()
		}
		if time.Now().After(deadline) {
			fmt.Fprintln(os.Stderr, "server did not become ready")
			os.Exit(2)
		}
		time.Sleep(50 * time.Millisecond)
	}
	endpoint := base + mcp.HTTPPath
	alice, err := connect(endpoint, "alice-key")
	if err != nil {
		fmt.Fprintf(os.Stderr, "alice connect: %v\n", err)
		os.Exit(2)
	}
	defer alice.Close()
	bob, err := connect(endpoint, "bob-key")
	if err != nil {
		fmt.Fprintf(os.Stderr, "bob connect: %v\n", err)
		os.Exit(2)
	}
	defer bob.Close()

	res, err := alice.CallTool(context.Background(), &sdk.CallToolParams{Name: "instantiate", Arguments: map[string]any{
		"paths": []string{"demo.sysml"}, "symbolId": "Demo::sedan",
	}})
	if err != nil || res.IsError {
		fmt.Fprintf(os.Stderr, "alice instantiate failed: err=%v result=%s\n", err, resultText(res))
		os.Exit(2)
	}
	fmt.Printf("alice instantiate: %s\n", strings.Split(strings.TrimSpace(resultText(res)), "\n")[0])

	res, err = bob.CallTool(context.Background(), &sdk.CallToolParams{Name: "instance_paths", Arguments: map[string]any{
		"paths": []string{"demo.sysml"}, "object": map[string]any{"path": "Demo::sedan"},
	}})
	if err != nil {
		fmt.Fprintf(os.Stderr, "bob instance_paths call: %v\n", err)
		os.Exit(2)
	}
	if !res.IsError {
		fmt.Printf("bob instance_paths (never instantiated) saw:\n%s\n", resultText(res))
		fmt.Println("BUG: two authenticated MCP principals share the runtime Service's held objects (cross-tenant state leak)")
		os.Exit(1)
	}
	fmt.Printf("bob refused as expected: %s\n", resultText(res))
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
}
