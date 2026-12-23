package engine_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/engine"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/jsonrpc"
)

func TestRenderContextStatus(t *testing.T) {
	eng, err := engine.New()
	if err != nil {
		t.Fatal(err)
	}
	lanes, err := os.ReadFile(filepath.Join("..", "..", "ir", "view", "testdata", "action-swimlanes.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	request, err := json.Marshal(map[string]any{
		"documents": []map[string]string{
			{"name": "lanes.sysml", "content": string(lanes)},
			{"name": "report.sysml", "content": evaluatorPropertyDocumentModel},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := eng.Call(t.Context(), "ParseSources", request)
	if err != nil {
		t.Fatal(err)
	}
	var parsed engine.JParseSourcesResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatal(err)
	}
	for _, method := range []struct {
		name string
		args map[string]string
	}{
		{"RenderView", map[string]string{"view": "SwimLanes::performedView", "form": "dot", "lines": "splines"}},
		{"RenderDocument", map[string]string{"documentId": "Observatory::PointingReport"}},
	} {
		t.Run(method.name, func(t *testing.T) {
			method.args["modelHash"] = parsed.ModelHash
			params, err := json.Marshal(method.args)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := eng.Call(t.Context(), method.name, params); err != nil {
				t.Fatalf("live call failed: %v", err)
			}
			for _, tc := range []struct {
				name string
				code uint32
			}{
				{"canceled", jsonrpc.CodeCanceled},
				{"deadline", jsonrpc.CodeDeadlineExceeded},
			} {
				t.Run(tc.name, func(t *testing.T) {
					var ctx context.Context
					var cancel context.CancelFunc
					if tc.code == jsonrpc.CodeCanceled {
						ctx, cancel = context.WithCancel(t.Context())
						cancel()
					} else {
						ctx, cancel = context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
						defer cancel()
					}
					body, err := eng.Call(ctx, method.name, params)
					var envelope struct{ Error *jsonrpc.Error }
					if err := json.Unmarshal([]byte(jsonrpc.Envelope(body, err)), &envelope); err != nil {
						t.Fatal(err)
					}
					if envelope.Error == nil || envelope.Error.Code != tc.code {
						t.Fatalf("envelope = %s, want code %d", jsonrpc.Envelope(body, err), tc.code)
					}
				})
			}
		})
	}
}
