package lsp

import (
	"bufio"
	"context"
	"net"
	"slices"
	"testing"
	"time"

	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// watchedFilesSession runs a server on a pipe and completes the handshake with
// the given client capabilities, returning the client end of the pipe.
func watchedFilesSession(t *testing.T, capabilities map[string]any) (net.Conn, *bufio.Reader) {
	t.Helper()
	client, server := net.Pipe()
	t.Cleanup(func() { _ = client.Close() })
	go func() { _ = NewServer(model.NewWorkspace()).Run(context.Background(), server) }()
	if err := client.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatalf("SetDeadline: %v", err)
	}
	r := bufio.NewReader(client)
	if err := writeMessage(client, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": protocol.MethodInitialize,
		"params": map[string]any{"capabilities": capabilities},
	}); err != nil {
		t.Fatalf("write initialize: %v", err)
	}
	readUntil(t, r, func(msg map[string]any) bool { return msg["id"] == float64(1) })
	if err := writeMessage(client, map[string]any{"jsonrpc": "2.0", "method": protocol.MethodInitialized, "params": map[string]any{}}); err != nil {
		t.Fatalf("write initialized: %v", err)
	}
	return client, r
}

// readUntil reads messages until match accepts one, which it returns.
func readUntil(t *testing.T, r *bufio.Reader, match func(map[string]any) bool) map[string]any {
	t.Helper()
	for {
		if msg := readMessage(t, r); match(msg) {
			return msg
		}
	}
}

func isMethod(method string) func(map[string]any) bool {
	return func(msg map[string]any) bool { return msg["method"] == method }
}

// registeredGlobs returns the glob patterns of a client/registerCapability
// request that registers workspace/didChangeWatchedFiles.
func registeredGlobs(t *testing.T, msg map[string]any) []string {
	t.Helper()
	params, _ := msg["params"].(map[string]any)
	registrations, _ := params["registrations"].([]any)
	if len(registrations) != 1 {
		t.Fatalf("registrations = %v, want one", registrations)
	}
	registration, _ := registrations[0].(map[string]any)
	if registration["method"] != protocol.MethodWorkspaceDidChangeWatchedFiles {
		t.Fatalf("registered method = %v, want %s", registration["method"], protocol.MethodWorkspaceDidChangeWatchedFiles)
	}
	options, _ := registration["registerOptions"].(map[string]any)
	watchers, _ := options["watchers"].([]any)
	var globs []string
	for _, w := range watchers {
		watcher, _ := w.(map[string]any)
		glob, _ := watcher["globPattern"].(string)
		globs = append(globs, glob)
	}
	return globs
}

var dynamicWatchedFiles = map[string]any{
	"workspace": map[string]any{"didChangeWatchedFiles": map[string]any{"dynamicRegistration": true}},
}

// A client that watches files on request is asked to watch every file kind
// DidChangeWatchedFiles reindexes, so changes made outside the editor reach it.
func TestInitializedRegistersWatchedFiles(t *testing.T) {
	_, r := watchedFilesSession(t, dynamicWatchedFiles)
	msg := readUntil(t, r, isMethod(protocol.MethodClientRegisterCapability))
	want := []string{"**/*.sysml", "**/*.kerml", "**/*.kpar", "**/.project.json"}
	if globs := registeredGlobs(t, msg); !slices.Equal(globs, want) {
		t.Errorf("registered globs = %v, want %v", globs, want)
	}
}

// A client that did not advertise dynamic registration is sent none, as the
// protocol forbids registering what the client cannot accept; nor is one that
// watches the files itself, which would report every change twice.
func TestInitializedRegistersNothingTheClientCannotOrNeedNotAccept(t *testing.T) {
	for name, capabilities := range map[string]map[string]any{
		"absent": {},
		"false":  {"workspace": map[string]any{"didChangeWatchedFiles": map[string]any{"dynamicRegistration": false}}},
		"client watches": {
			"workspace":    dynamicWatchedFiles["workspace"],
			"experimental": map[string]any{WatchesFilesCapability: true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			client, r := watchedFilesSession(t, capabilities)
			if err := writeMessage(client, map[string]any{"jsonrpc": "2.0", "id": 2, "method": protocol.MethodShutdown}); err != nil {
				t.Fatalf("write shutdown: %v", err)
			}
			readUntil(t, r, func(msg map[string]any) bool {
				if msg["method"] == protocol.MethodClientRegisterCapability {
					t.Fatalf("server sent %v", msg)
				}
				return msg["id"] == float64(2)
			})
		})
	}
}

// A client that refuses the registration leaves the session serving, with the
// refusal logged.
func TestInitializedLogsARefusedRegistration(t *testing.T) {
	client, r := watchedFilesSession(t, dynamicWatchedFiles)
	msg := readUntil(t, r, isMethod(protocol.MethodClientRegisterCapability))
	if err := writeMessage(client, map[string]any{
		"jsonrpc": "2.0", "id": msg["id"],
		"error": map[string]any{"code": -32601, "message": "refused"},
	}); err != nil {
		t.Fatalf("write refusal: %v", err)
	}
	logged := readUntil(t, r, isMethod(protocol.MethodWindowLogMessage))
	params, _ := logged["params"].(map[string]any)
	if params["type"] != float64(protocol.MessageTypeWarning) {
		t.Errorf("refusal logged as %v, want a warning", logged)
	}
	if err := writeMessage(client, map[string]any{"jsonrpc": "2.0", "id": 2, "method": protocol.MethodShutdown}); err != nil {
		t.Fatalf("write shutdown: %v", err)
	}
	readUntil(t, r, func(msg map[string]any) bool { return msg["id"] == float64(2) })
}
