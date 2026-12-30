package wasm

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/combined"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/engine"
)

// TestLandingFlexoModel pins what the landing page's systems diagram reads through sysml-engine: no
// diagnostic, and OpenSysML wired to Flexo MMS and to a SysML v2 API server in the DOT it draws.
func TestLandingFlexoModel(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "docs", "assets", "opensysml-flexo.sysml"))
	if err != nil {
		t.Fatalf("reading the Flexo integration model: %v", err)
	}
	server, err := combined.New("landing-test")
	if err != nil {
		t.Fatalf("combined.New: %v", err)
	}
	call := func(method string, params any, into any) []byte {
		t.Helper()
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatalf("encoding %s params: %v", method, err)
		}
		body, err := server.Call(context.Background(), method, raw)
		if err != nil {
			t.Fatalf("%s refused: %v", method, err)
		}
		if err := json.Unmarshal(body, into); err != nil {
			t.Fatalf("decoding %s: %v\n%s", method, err, body)
		}
		return body
	}

	var parsed struct {
		ModelHash   string            `json:"modelHash"`
		Diagnostics []json.RawMessage `json:"diagnostics"`
	}
	call("ParseSources", map[string]any{"documents": []map[string]string{
		{"content": string(src), "name": "opensysml-flexo.sysml"},
	}}, &parsed)
	if len(parsed.Diagnostics) != 0 {
		t.Fatalf("the Flexo integration model has diagnostics: %s", parsed.Diagnostics)
	}

	var diagram engine.JRenderViewResponse
	renderBody := call("RenderView", map[string]any{
		"modelHash": parsed.ModelHash,
		"view":      "#interconnection:FlexoIntegration::system",
		"ports":     "minimal",
		"show":      []string{"edge-labels", "typings"},
		"form":      "dot",
		"direction": "LR",
	}, &diagram)
	if diagram.Kind != "interconnection" {
		t.Fatalf("Flexo diagram kind = %q, want interconnection", diagram.Kind)
	}
	if !strings.Contains(diagram.Text, "digraph {") || !strings.Contains(diagram.Text, "rankdir=LR") {
		t.Fatalf("Flexo diagram carries no left-to-right DOT form:\n%s", diagram.Text)
	}
	names := map[string]string{}
	var parts []string
	for _, node := range diagram.Nodes {
		names[node.ID] = node.Name
		if node.Kind == "part" {
			parts = append(parts, node.Name)
		}
	}
	sort.Strings(parts)
	wantParts := []string{
		"FlexoIntegration::system", "auth", "converter", "engine", "flexoMMS", "frontend",
		"layer1", "opensysml", "quadstore", "session", "syncState", "sysmlv2Api", "sysmlv2ApiServer",
	}
	if !reflect.DeepEqual(parts, wantParts) {
		t.Errorf("Flexo diagram parts: got %v, want %v", parts, wantParts)
	}
	// Each server is wired to OpenSysML by one interface, port to port.
	for label, want := range map[string]string{
		"sync":       "opensysml->flexoMMS",
		"repository": "opensysml->sysmlv2ApiServer",
	} {
		var between []string
		for _, edge := range diagram.Edges {
			if edge.Label == label {
				between = append(between, names[edge.From]+"->"+names[edge.To])
			}
		}
		if !reflect.DeepEqual(between, []string{want}) {
			t.Errorf("the %s interface is drawn as %v, want one wire %s", label, between, want)
		}
	}

	var built struct {
		Error string `json:"error"`
	}
	instantiateBody := call("Instantiate", map[string]string{"modelHash": parsed.ModelHash, "symbolId": "FlexoIntegration::system"}, &built)
	if built.Error != "" {
		t.Fatalf("Instantiate FlexoIntegration::system: %s", built.Error)
	}
	pinLandingFixture(t, "flexo.json", "TestLandingFlexoModel", parsed.ModelHash, renderBody, instantiateBody)
}
