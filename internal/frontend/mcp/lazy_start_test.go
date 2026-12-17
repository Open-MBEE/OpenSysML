package mcp

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// countingWorkspaces is a Config.NewWorkspace that counts the workspaces it makes.
func countingWorkspaces(made *atomic.Int32) func() *model.Workspace {
	return func() *model.Workspace {
		made.Add(1)
		return model.NewWorkspace()
	}
}

// TestAnIdleServerMakesNoWorkspace checks a client that connects, lists the tools
// and the resources and calls a tool of another group loads no workspace, and that
// its first workspace call indexes the root.
func TestAnIdleServerMakesNoWorkspace(t *testing.T) {
	root := t.TempDir()
	writeModel(t, root, "a.sysml", "package A { part def P; }\n")
	var made atomic.Int32
	cs := connect(t, Config{Root: root, Version: "test", NewWorkspace: countingWorkspaces(&made)})
	ctx := context.Background()

	toolNames(t, cs)
	listed, err := cs.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	if res := call(t, cs, "session_list", map[string]any{}, nil); res.IsError {
		t.Fatalf("session_list failed: %+v", res.Content)
	}
	if res := call(t, cs, "tool_catalog", map[string]any{}, nil); res.IsError {
		t.Fatalf("tool_catalog failed: %+v", res.Content)
	}
	if n := made.Load(); n != 0 {
		t.Fatalf("%d workspaces made before any workspace call, want 0", n)
	}

	var info struct {
		Documents []string `json:"documents"`
	}
	if res := call(t, cs, "workspace_info", map[string]any{}, &info); res.IsError {
		t.Fatalf("workspace_info failed: %+v", res.Content)
	}
	if want := []string{filepath.Join(root, "a.sysml")}; !slices.Equal(info.Documents, want) {
		t.Errorf("documents on the first call = %v, want %v", info.Documents, want)
	}
	call(t, cs, "workspace_info", map[string]any{}, &info)
	if n := made.Load(); n != 1 {
		t.Errorf("%d workspaces made by two workspace calls, want 1", n)
	}

	// The resources listed before the workspace existed are the library it loaded.
	var names []string
	for _, r := range listed.Resources {
		names = append(names, r.Name)
	}
	want := model.NewWorkspace().LibraryNames()
	slices.Sort(names)
	slices.Sort(want)
	if len(want) == 0 || !slices.Equal(names, want) {
		t.Errorf("%d library resources listed, want the workspace's %d", len(names), len(want))
	}
}

// TestAResourceReadStartsTheWorkspace checks a library document read as the
// client's first request is served from a workspace made for it.
func TestAResourceReadStartsTheWorkspace(t *testing.T) {
	var made atomic.Int32
	cs := connect(t, Config{Root: t.TempDir(), Groups: []Group{GroupLSP}, Version: "test", NewWorkspace: countingWorkspaces(&made)})
	ctx := context.Background()
	listed, err := cs.ListResources(ctx, nil)
	if err != nil || len(listed.Resources) == 0 {
		t.Fatalf("ListResources: %d resources, %v", len(listed.Resources), err)
	}
	res, err := cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: listed.Resources[0].URI})
	if err != nil {
		t.Fatalf("reading %s: %v", listed.Resources[0].URI, err)
	}
	if len(res.Contents) != 1 || res.Contents[0].Text == "" {
		t.Errorf("%s read as %d contents", listed.Resources[0].URI, len(res.Contents))
	}
	if n := made.Load(); n != 1 {
		t.Errorf("%d workspaces made by a resource read, want 1", n)
	}
}

// TestConcurrentFirstCallsShareOneWorkspace checks first calls arriving together
// index the root once and are all answered from it.
func TestConcurrentFirstCallsShareOneWorkspace(t *testing.T) {
	root := t.TempDir()
	writeModel(t, root, "a.sysml", "package A { part def P; }\n")
	var made atomic.Int32
	cs := connect(t, Config{Root: root, Groups: []Group{GroupLSP}, Version: "test", NewWorkspace: countingWorkspaces(&made)})

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "workspace_info", Arguments: map[string]any{}})
			if err != nil || res.IsError {
				t.Errorf("workspace_info: %v, %+v", err, res)
			}
		})
	}
	wg.Wait()
	if n := made.Load(); n != 1 {
		t.Errorf("%d workspaces made by concurrent first calls, want 1", n)
	}
}

// TestAGivenWorkspaceIsIndexedAtStart checks Config.Workspace, which the caller
// has already loaded, is the one served and is indexed before New returns.
func TestAGivenWorkspaceIsIndexedAtStart(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	writeModel(t, root, "a.sysml", "package A { part def P; }\n")
	ws := model.NewWorkspace()
	srv, err := New(ctx, Config{Root: root, Groups: []Group{GroupLSP}, Version: "test", Workspace: ws})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close(ctx) })
	if srv.lsp.Workspace != ws {
		t.Error("the server holds a workspace other than the one given")
	}
	if ws.Document(filepath.Join(root, "a.sysml")) == nil {
		t.Error("the given workspace is not indexed once New returns")
	}
}
