// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/jsonrpc"
)

// TestParseSourcesRefusesAStatedKeep pins that sysml-engine, which keeps every model it
// parses, refuses a stated keep of either value and still answers an ordinary parse.
func TestParseSourcesRefusesAStatedKeep(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	const documents = `"documents":[{"name":"a.sysml","content":"package A;"}]`
	for _, keep := range []bool{false, true} {
		params := fmt.Sprintf(`{%s,"keep":%t}`, documents, keep)
		_, err := c.Call(context.Background(), "ParseSources", []byte(params))
		var callErr *jsonrpc.Error
		if !errors.As(err, &callErr) || callErr.Code != jsonrpc.CodeUnimplemented {
			t.Fatalf("ParseSources(keep=%t) error = %v, want Unimplemented", keep, err)
		}
		if !strings.Contains(callErr.Message, "parse_sources_keep") {
			t.Errorf("ParseSources(keep=%t) message = %q, want it to name parse_sources_keep", keep, callErr.Message)
		}
	}
	if _, err := c.Call(context.Background(), "ParseSources", []byte(`{`+documents+`}`)); err != nil {
		t.Fatalf("ParseSources without keep: %v", err)
	}
}
