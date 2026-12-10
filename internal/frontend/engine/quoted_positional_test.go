// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

package engine

import (
	"context"
	"encoding/json"
	"testing"
)

// TestEvaluateSubjectPositionalID pins that Evaluate reads a positional subject id as the
// service does: the owner in its notation-legal or its recorded spelling, a member declared
// '@N' apart from the unnamed member at that position.
func TestEvaluateSubjectPositionalID(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	documents, err := json.Marshal(map[string]any{"documents": []map[string]string{{"name": "a.sysml", "content": `package 'HL Requirements' {
	part def A;
	part '@1' { attribute; }
	part { attribute mass = 7; }
	package 'it\'s' { part { attribute mass = 9; } }
	package 'Named Like' { part '@1' { attribute mass = 3; } part { attribute mass = 4; } }
}
package A { package B { part '@0' { attribute mass = 5; } } }
package 'A::B' { part { attribute mass = 6; } }`}}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.Call(ctx, "ParseSources", documents)
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	var parsed struct {
		ModelHash string `json:"modelHash"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil || parsed.ModelHash == "" {
		t.Fatalf("ParseSources = %s (%v), want a model hash", out, err)
	}
	evaluate := func(subject, expression string) JEvaluateResponse {
		t.Helper()
		params, err := json.Marshal(&JEvaluateRequest{ModelHash: parsed.ModelHash, Expression: expression, SubjectSymbolId: subject})
		if err != nil {
			t.Fatal(err)
		}
		out, err := c.Call(ctx, "Evaluate", params)
		if err != nil {
			t.Fatalf("Evaluate(subject %s): %v", subject, err)
		}
		var resp JEvaluateResponse
		if err := json.Unmarshal(out, &resp); err != nil {
			t.Fatalf("Evaluate(subject %s) = %s: %v", subject, out, err)
		}
		return resp
	}
	for subject, want := range map[string]I64{
		"'HL Requirements'::@2":          7,
		"HL Requirements::@2":            7,
		`'HL Requirements'::'it\'s'::@0`: 9,
		"HL Requirements::it's::@0":      9,
		// A member declared '@1' answers to @1 before the unnamed member at that position, however its owners are spelled.
		"HL Requirements::Named Like::@1":       3,
		"'HL Requirements'::'Named Like'::@1":   3,
		"'HL Requirements'::'Named Like'::'@1'": 3,
		// A quoted owner holding `::` is one name, not the path of that spelling.
		"A::B::@0":   5,
		"'A::B'::@0": 6,
	} {
		resp := evaluate(subject, "mass")
		if resp.Error != "" || resp.Result == nil || resp.Result.IntValue == nil || *resp.Result.IntValue != want {
			t.Errorf("Evaluate(subject %s, mass) = %+v error %q, want %d", subject, resp.Result, resp.Error, want)
		}
	}
	for _, subject := range []string{"'HL Requirements'::'@1'", "'HL Requirements'::'@1'::@0", "HL Requirements::'@1'::@0"} {
		if resp := evaluate(subject, "1"); resp.Error != "" {
			t.Errorf("Evaluate(subject %s): %s", subject, resp.Error)
		}
	}
	for _, subject := range []string{"'HL Requirements'::@3", "'HL Requirements'::'@2'", "'HL Requirements::@2'", "'HL Requirements'::'@1'::@1"} {
		if resp := evaluate(subject, "1"); resp.Error != "subject not found: "+subject {
			t.Errorf("Evaluate(subject %s) error = %q, want subject not found", subject, resp.Error)
		}
	}
}
