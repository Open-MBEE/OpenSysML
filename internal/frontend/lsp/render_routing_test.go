//go:build !sysml_lsp_core

package lsp

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

var updatePanelRouting = flag.Bool("update-panel-routing", false, "rewrite the renderings the diagram panel's routing test lays out")

// TestRenderPanelRoutingFixture pins what the diagram panel receives for the renderings its
// routing test lays out: diagrams whose nested members have edges that leave their owners.
// The webview's test counts the edges its router leaves unrouted in each and the ones that
// cross a header, so the panel is measured against the renderings the server writes.
func TestRenderPanelRoutingFixture(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "..", "editors", "vscode", "src", "webview", "testdata")
	views := filepath.Join("..", "..", "ir", "view", "testdata")
	fixture := map[string]*RenderResult{}
	for _, rendering := range []struct{ name, model, view string }{
		{"collapsed-ports mixed", filepath.Join(dir, "collapsed-ports.sysml"), "#mixed"},
		{"depth-interconnection mixed", filepath.Join(views, "depth-interconnection.sysml"), "#mixed"},
		{"mixed-memberships memberships", filepath.Join(views, "mixed-memberships.sysml"), "MixedMemberships::memberships"},
		{"header-crossing tree", filepath.Join(dir, "header-crossing.sysml"), "#tree"},
		{"exposed-members tree", filepath.Join(dir, "exposed-members.sysml"), "#tree"},
		{"owner-bindings mixed", filepath.Join(views, "interconnection-constraints.sysml"), "ParametricViews::mixedView"},
	} {
		src, err := os.ReadFile(rendering.model)
		if err != nil {
			t.Fatalf("reading the model: %v", err)
		}
		// A fixed path keeps the origins the fixture pins independent of the checkout.
		s, docURI := renderServer(t, "/"+filepath.Base(rendering.model), string(src))
		result := render(t, s, docURI, rendering.view)
		if len(result.Nodes) == 0 || len(result.Edges) == 0 {
			t.Fatalf("%s: %d node(s) and %d edge(s), want a drawing with both", rendering.name, len(result.Nodes), len(result.Edges))
		}
		fixture[rendering.name] = result
	}

	path := filepath.Join(dir, "routing.json")
	data, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		t.Fatalf("encoding the fixture: %v", err)
	}
	data = append(data, '\n')
	const rerun = "go test -count=1 ./internal/frontend/lsp -run '^TestRenderPanelRoutingFixture$' -update-panel-routing"
	if *updatePanelRouting {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}
		t.Logf("updated %s", path)
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v; run %s", path, err, rerun)
	}
	var got, saved any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("decoding the current rendering: %v", err)
	}
	if err := json.Unmarshal(want, &saved); err != nil {
		t.Fatalf("decoding %s: %v", path, err)
	}
	if !reflect.DeepEqual(got, saved) {
		t.Fatalf("%s is stale; run %s", path, rerun)
	}
}
