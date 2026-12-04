// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// TestFunctionClosingOverABodyHasNoJSONForm pins which calcs read as functions cross as the
// calc they name: one whose body names nothing of the run it is declared in does, written
// there or inherited; one naming an input of that run is an unsupported null.
func TestFunctionClosingOverABodyHasNoJSONForm(t *testing.T) {
	const model = `package F {
  private import ScalarValues::*;
  calc def Unary { in v : Real[1]; return : Real; }
  calc def Twice { in k : Real[1]; calc inner :> Unary { in :>> v; return : Real = v * 2.0; } return : Unary = inner; }
  calc twice : Twice;
  calc def Host {
    in k : Real[1];
    calc pure :> Unary { in :>> v; return : Real = v * 2.0; }
    calc reads :> Unary { in :>> v; return : Real = v + k; }
  }
  calc def SubPure :> Host { calc t :> pure; return : Unary = t; }
  calc subPure : SubPure;
  calc def SubReads :> Host { calc t :> reads; return : Unary = t; }
  calc subReads : SubReads;
}`
	c, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	content := model
	params, _ := json.Marshal(JParseSourcesRequest{Documents: []*JSourceDocument{{Name: "f.sysml", Content: &content}}})
	raw, err := c.Call(ctx, "ParseSources", params)
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	var parsed JParseSourcesResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("ParseSources response: %v", err)
	}
	for _, row := range []struct{ expr, calc, unsupported string }{
		{"F::twice(3.0)", "F::Twice::inner", ""},
		{"F::subPure(3.0)", "F::SubPure::t", ""},
		{"F::subReads(3.0)", "", "unsupported: function F::SubReads::t"},
	} {
		params, _ := json.Marshal(JEvaluateRequest{ModelHash: parsed.ModelHash, Expression: row.expr})
		raw, err := c.Call(ctx, "Evaluate", params)
		if err != nil {
			t.Fatalf("Evaluate(%s): %v", row.expr, err)
		}
		want := row.unsupported
		if row.calc != "" {
			want = `"function":{"calcId":"` + row.calc + `"}`
		}
		if got := string(raw); !strings.Contains(got, want) {
			t.Errorf("Evaluate(%s) = %s, want it to hold %s", row.expr, got, want)
		}
	}
}
