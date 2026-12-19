// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

package combined

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/jsonrpc"
)

// TestParseSourcesRefusesAStatedKeep pins that sysml-wasm, which does not advertise
// parse_sources_keep, refuses a stated keep and retains nothing for the refused parse.
func TestParseSourcesRefusesAStatedKeep(t *testing.T) {
	server := newRetentionTestServer(t)
	hashes := parseRetentionModels(t, server, maxModels, 0)
	for _, keep := range []bool{false, true} {
		params := fmt.Sprintf(`{"documents":[{"name":"a.sysml","content":"package Transient;"},`+
			`{"name":"b.sysml","content":"package Other;"}],"keep":%t}`, keep)
		_, err := server.Call(context.Background(), "ParseSources", []byte(params))
		var callErr *jsonrpc.Error
		if !errors.As(err, &callErr) || callErr.Code != jsonrpc.CodeUnimplemented {
			t.Fatalf("ParseSources(keep=%t) error = %v, want Unimplemented", keep, err)
		}
		if !strings.Contains(callErr.Message, "parse_sources_keep") {
			t.Errorf("ParseSources(keep=%t) message = %q, want it to name parse_sources_keep", keep, callErr.Message)
		}
	}
	// The cache was full: a parse that had been kept would have evicted the oldest model.
	callRetentionMethod(t, server, "GetDiagnostics", hashes[0])
	callRetentionMethod(t, server, "Evaluate", hashes[0])
}
