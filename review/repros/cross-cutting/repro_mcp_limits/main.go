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
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/sessiontools"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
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

func connect(endpoint, token string) (*sdk.ClientSession, error) {
	c := sdk.NewClient(&sdk.Implementation{Name: "repro", Version: "0"}, nil)
	transport := &sdk.StreamableClientTransport{Endpoint: endpoint, HTTPClient: &http.Client{Transport: bearer(token)}}
	return c.Connect(context.Background(), transport, nil)
}

func main() {
	root, err := os.MkdirTemp("", "mcp-limits-repro-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(root)
	if err := os.WriteFile(filepath.Join(root, "empty.sysml"), []byte("package P;"), 0o600); err != nil {
		panic(err)
	}

	// Part 1: session manager has no count/idle bound.
	mgr, err := sessiontools.NewManager(root, func() (*repl.Session, error) { return repl.NewSession(), nil })
	if err != nil {
		panic(err)
	}
	const n = 128
	for i := 0; i < n; i++ {
		if _, err := mgr.OpenIn("owner", fmt.Sprintf("session-%d", i), ""); err != nil {
			fmt.Printf("session %d refused at %d: %v\n", i, i, err)
			break
		}
	}
	opened := len(mgr.Names("owner"))
	fmt.Printf("opened %d named REPL sessions for one owner with no refusal (no count or idle bound)\n", opened)

	// Part 2: 32-principal workspace bound is never released after clients close.
	auth := principals{}
	for i := 0; i <= 32; i++ {
		auth[fmt.Sprintf("user%d-key", i)] = guard.Principal{
			Subject: fmt.Sprintf("user%d", i), Source: "api-key",
			Scopes: []string{string(catalog.ScopeRead)},
		}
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
			Root: root, Groups: []mcp.Group{mcp.GroupLSP}, Version: "repro",
			Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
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
	for i := 0; i < 32; i++ {
		token := fmt.Sprintf("user%d-key", i)
		cs, err := connect(endpoint, token)
		if err != nil {
			fmt.Printf("connecting principal %d failed: %v\n", i, err)
			break
		}
		_ = cs.Close() // session ends, but the tenant workspace is never evicted
	}
	// A fresh 33rd principal is refused even though every earlier client closed.
	cs, err := connect(endpoint, "user32-key")
	if err == nil {
		_ = cs.Close()
		fmt.Println("unexpected: 33rd principal was served")
	} else {
		fmt.Printf("33rd principal after all 32 closed: %v\n", strings.Split(err.Error(), "\n")[0])
	}
	if opened > 32 || err != nil {
		fmt.Println("BUG: session manager has no bound, and the 32-principal workspace map is never released/evicted")
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
		}
		os.Exit(1)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
}
