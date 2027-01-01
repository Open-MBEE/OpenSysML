package wasm

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/combined"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/engine"
)

// TestLandingBucketModel pins what the landing page's first scene reads from the bucket demo
// through sysml-engine: no diagnostic, and the two runs of fill it plots from their traces.
func TestLandingBucketModel(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "examples", "bucket-demo", "bucket.sysml"))
	if err != nil {
		t.Fatalf("reading the bucket model: %v", err)
	}
	server, err := combined.New("landing-test")
	if err != nil {
		t.Fatalf("combined.New: %v", err)
	}
	call := func(method string, params, into any) []byte {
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
		{"content": string(src), "name": "bucket.sysml"},
	}}, &parsed)
	// The scene's point: reading the model finds nothing wrong with it.
	if len(parsed.Diagnostics) != 0 {
		t.Fatalf("the bucket model has diagnostics: %s", parsed.Diagnostics)
	}

	var diagram engine.JRenderViewResponse
	renderBody := call("RenderView", map[string]any{
		"modelHash": parsed.ModelHash,
		"view":      "#interconnection:BucketDemo::bucket",
		"ports":     "minimal",
		"show":      []string{"typings", "keywords"},
	}, &diagram)
	if diagram.Kind != "interconnection" || len(diagram.Nodes) == 0 || diagram.Nodes[0].Name != "BucketDemo::bucket" {
		t.Fatalf("bucket rendering = %s of %d nodes, want the bucket's interconnection", diagram.Kind, len(diagram.Nodes))
	}
	var built struct {
		Error string `json:"error"`
	}
	instantiateBody := call("Instantiate", map[string]string{"modelHash": parsed.ModelHash, "symbolId": "BucketDemo::bucket"}, &built)
	if built.Error != "" {
		t.Fatalf("Instantiate BucketDemo::bucket: %s", built.Error)
	}
	pinLandingFixture(t, "bucket.json", "TestLandingBucketModel", parsed.ModelHash, renderBody, instantiateBody)

	type quantity struct {
		RealMagnitude float64 `json:"realMagnitude"`
		Unit          string  `json:"unit"`
	}
	type record struct {
		Kind    string `json:"kind"`
		State   string `json:"state"`
		Feature string `json:"feature"`
		Time    struct {
			Quantity *quantity `json:"quantity"`
		} `json:"time"`
		Value struct {
			VectorQuantity struct {
				Components []quantity `json:"components"`
			} `json:"vectorQuantity"`
		} `json:"value"`
	}
	for _, tc := range []struct {
		performer   string
		wantSamples int
		wantFinal   float64
		wantLast    float64
		wantError   string
	}{
		// 3 L/s in: the volume passes the 10 L capacity inside the step that ends at t = 7.5 s.
		{"BucketDemo::bucket", 16, 7.5, 10.15973, "satisfaction satisfy neverOverflows: require condition evaluated to false"},
		// 2 L/s in: the volume levels off below the capacity and the run completes.
		{"BucketDemo::gentleBucket", 41, 20, 7.94610, ""},
	} {
		var ran struct {
			Error     string   `json:"error"`
			FinalTime float64  `json:"finalTime"`
			Trace     []record `json:"trace"`
		}
		call("ExecuteAction", map[string]any{
			"modelHash": parsed.ModelHash, "actionSymbolId": "BucketDemo::Bucket::fill",
			"performerSymbolId": tc.performer, "trace": true,
		}, &ran)
		if (tc.wantError == "") != (ran.Error == "") || !strings.Contains(ran.Error, tc.wantError) {
			t.Errorf("%s: error %q, want one containing %q", tc.performer, ran.Error, tc.wantError)
		}
		if ran.FinalTime != tc.wantFinal {
			t.Errorf("%s: the run ended at t=%g, want t=%g", tc.performer, ran.FinalTime, tc.wantFinal)
		}
		var samples []record
		for _, rec := range ran.Trace {
			if rec.Kind == "assign" && rec.Feature == "stateSpace" {
				samples = append(samples, rec)
			}
		}
		if len(samples) != tc.wantSamples {
			t.Fatalf("%s: %d stateSpace samples, want %d", tc.performer, len(samples), tc.wantSamples)
		}
		for i, sample := range samples {
			components := sample.Value.VectorQuantity.Components
			if sample.State != "fill" || len(components) != 1 || components[0].Unit != "L" {
				t.Fatalf("%s: sample %d = %+v, want fill's one volume in litres", tc.performer, i, sample)
			}
			if sample.Time.Quantity == nil || sample.Time.Quantity.Unit != "s" || sample.Time.Quantity.RealMagnitude != 0.5*float64(i) {
				t.Errorf("%s: sample %d timed %+v, want t=%g s", tc.performer, i, sample.Time.Quantity, 0.5*float64(i))
			}
			over := components[0].RealMagnitude > 10
			if last := i == len(samples)-1; over != (last && tc.wantError != "") {
				t.Errorf("%s: sample %d holds %g L, over capacity %t", tc.performer, i, components[0].RealMagnitude, over)
			}
		}
		if last := samples[len(samples)-1].Value.VectorQuantity.Components[0].RealMagnitude; math.Abs(last-tc.wantLast) > 1e-5 {
			t.Errorf("%s: the last sample holds %g L, want %g L", tc.performer, last, tc.wantLast)
		}
	}
}
