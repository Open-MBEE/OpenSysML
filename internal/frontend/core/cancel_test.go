// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/jsonrpc"
)

// A call whose caller is already gone does no work and answers the caller's
// status, Canceled or DeadlineExceeded, on every method.
func TestCallRefusesEndedContext(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	const sources = `{"documents":[{"name":"m.sysml","content":"package T { part def P; }"}]}`
	for method, params := range map[string]string{
		"ParseSources":   sources,
		"ParseFile":      `{"name":"m.sysml","content":"package T;"}`,
		"GetDiagnostics": `{"modelHash":"x"}`,
		"GetSymbol":      `{"modelHash":"x","symbolId":"T"}`,
	} {
		for _, tc := range []struct {
			ctx  context.Context
			code uint32
		}{{cancelled, jsonrpc.CodeCanceled}, {expired, jsonrpc.CodeDeadlineExceeded}} {
			result, err := c.Call(tc.ctx, method, []byte(params))
			var status *jsonrpc.Error
			if !errors.As(err, &status) || status.Code != tc.code {
				t.Errorf("%s on an ended context = %s, %v; want status code %d", method, result, err, tc.code)
			}
		}
	}
	if c.models.Len() != 0 {
		t.Errorf("a refused ParseSources still cached %d models", c.models.Len())
	}
	if _, err := c.Call(context.Background(), "ParseSources", []byte(sources)); err != nil {
		t.Errorf("ParseSources on a live context after the refused ones = %v", err)
	}
}
