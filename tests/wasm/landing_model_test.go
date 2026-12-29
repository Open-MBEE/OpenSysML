package wasm

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

var updateLanding = flag.Bool("update-landing", false, "rewrite the landing snapshots under editors/vscode/src/landing")

type landingFixture struct {
	Hash      string          `json:"hash"`
	Render    json.RawMessage `json:"render"`
	Instances json.RawMessage `json:"instances"`
}

// pinLandingFixture pins the snapshot a scene paints before the module loads, under
// editors/vscode/src/landing/<name>: the ParseSources hash, the RenderView answer and the
// Instantiate instances exactly as the module sent them. -update-landing rewrites it.
func pinLandingFixture(t *testing.T, name, test, hash string, render, instantiate []byte) {
	t.Helper()
	var response struct {
		Instances json.RawMessage `json:"instances"`
	}
	if err := json.Unmarshal(instantiate, &response); err != nil {
		t.Fatalf("decoding Instantiate fixture data: %v\n%s", err, instantiate)
	}
	fixture := landingFixture{
		Hash:      hash,
		Render:    json.RawMessage(render),
		Instances: response.Instances,
	}
	path := filepath.Join("..", "..", "editors", "vscode", "src", "landing", name)
	rerun := fmt.Sprintf("run go test -count=1 ./tests/wasm -run '^%s$' -update-landing", test)
	if *updateLanding {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("creating landing fixture directory: %v", err)
		}
		data, err := json.MarshalIndent(fixture, "", "  ")
		if err != nil {
			t.Fatalf("encoding landing fixture: %v", err)
		}
		if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
			t.Fatalf("writing landing fixture: %v", err)
		}
		t.Logf("updated %s", path)
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v; %s", path, err, rerun)
	}
	var want landingFixture
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatalf("decoding %s: %v", path, err)
	}
	var gotRender, wantRender, gotInstances, wantInstances any
	if err := json.Unmarshal(fixture.Render, &gotRender); err != nil {
		t.Fatalf("decoding current RenderView result: %v", err)
	}
	if err := json.Unmarshal(want.Render, &wantRender); err != nil {
		t.Fatalf("decoding fixture RenderView result: %v", err)
	}
	if err := json.Unmarshal(fixture.Instances, &gotInstances); err != nil {
		t.Fatalf("decoding current Instantiate instances: %v", err)
	}
	if err := json.Unmarshal(want.Instances, &wantInstances); err != nil {
		t.Fatalf("decoding fixture Instantiate instances: %v", err)
	}
	if fixture.Hash != want.Hash || !reflect.DeepEqual(gotRender, wantRender) || !reflect.DeepEqual(gotInstances, wantInstances) {
		t.Fatalf("%s is stale; %s", path, rerun)
	}
}
