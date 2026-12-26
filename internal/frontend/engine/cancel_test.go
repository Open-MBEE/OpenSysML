// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

const cancelModel = `package T {
	part def P { attribute a = 7; }
	action def Run { first one; action one; first one then done; }
	state def Lamp { entry; then off; state off; }
}`

func parseCancelModel(t *testing.T, e *Engine) string {
	t.Helper()
	request, err := json.Marshal(map[string]any{
		"documents": []map[string]string{{"name": "m.sysml", "content": cancelModel}},
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := e.Call(context.Background(), "ParseSources", request)
	if err != nil {
		t.Fatal(err)
	}
	var parsed JParseSourcesResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatal(err)
	}
	return parsed.ModelHash
}

// A call whose caller is already gone does no work and answers the caller's
// status, Canceled or DeadlineExceeded, on every method.
func TestCallRefusesEndedContext(t *testing.T) {
	e, err := New()
	if err != nil {
		t.Fatal(err)
	}
	hash := parseCancelModel(t, e)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	requests := map[string]string{
		"ParseSources":   `{"documents":[{"name":"n.sysml","content":"package N;"}]}`,
		"Evaluate":       `{"modelHash":"` + hash + `","expression":"T::P::a"}`,
		"Instantiate":    `{"modelHash":"` + hash + `","symbolId":"T::P"}`,
		"ExecuteAction":  `{"modelHash":"` + hash + `","actionSymbolId":"T::Run"}`,
		"ExecuteState":   `{"modelHash":"` + hash + `","stateSymbolId":"T::Lamp"}`,
		"RenderView":     `{"modelHash":"` + hash + `","targetId":"T"}`,
		"RenderDocument": `{"modelHash":"` + hash + `","documentId":"T::P"}`,
	}
	for method, params := range requests {
		for _, tc := range []struct {
			ctx  context.Context
			code uint32
		}{{cancelled, codeCanceled}, {expired, codeDeadlineExceeded}} {
			result, err := e.Call(tc.ctx, method, []byte(params))
			var status *Error
			if !errors.As(err, &status) || status.Code != tc.code {
				t.Errorf("%s on an ended context = %s, %v; want status code %d", method, result, err, tc.code)
			}
		}
	}
	if _, err := e.Call(context.Background(), "Evaluate", []byte(requests["Evaluate"])); err != nil {
		t.Errorf("Evaluate on a live context after the refused ones = %v", err)
	}
}

// A caller that leaves during a call interrupts the run under way: the runtime
// context made for the call fails its next step with ErrInterrupted.
func TestRuntimeInterruptedWhenContextEnds(t *testing.T) {
	e, err := New()
	if err != nil {
		t.Fatal(err)
	}
	cached, ok := e.get(parseCancelModel(t, e))
	if !ok {
		t.Fatal("parsed model is not cached")
	}
	action := cached.lookupElement("T::Run")
	if len(action) == 0 {
		t.Fatal("T::Run not found")
	}
	ctx, cancel := context.WithCancel(context.Background())
	rt, release := e.newRuntime(ctx, cached)
	defer release()
	if _, _, err := rt.ExecuteActionWithEvents(action[0], nil, nil, nil); err != nil {
		t.Fatalf("run on a live context = %v", err)
	}
	cancel()
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, _, err := rt.ExecuteActionWithEvents(action[0], nil, nil, nil)
		if errors.Is(err, runtime.ErrInterrupted) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("run after the context ended = %v, want ErrInterrupted", err)
		}
		time.Sleep(time.Millisecond)
	}
}
