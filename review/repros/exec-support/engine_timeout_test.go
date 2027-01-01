//go:build review_repro

// Package repro holds minimal reproducers for confirmed execution-support defects.
package repro

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// hangEngineScript is an external engine that completes the describe handshake
// and then, in the default mode, never answers covers; with REPRO_ANSWER_COVERS=1
// it answers covers but never answers run. It reads until EOF so it exits when
// the host exits.
const hangEngineScript = `#!/bin/sh
DESC='{"name":"hang","version":"1","protocol":1,"answers":["evaluate"],"authority":"observed"}'
COVERS='{"covers":true}'
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9][0-9]*\).*/\1/p')
  case "$line" in
    *'"method":"describe"'*) printf '{"jsonrpc":"2.0","id":%s,"result":%s}\n' "$id" "$DESC" ;;
    *'"method":"covers"'*)
      if [ "${REPRO_ANSWER_COVERS:-0}" = 1 ]; then
        printf '{"jsonrpc":"2.0","id":%s,"result":%s}\n' "$id" "$COVERS"
        if [ "${REPRO_READ_MODE:-}" = writeblock ]; then sleep 2; exit 0; fi
      fi ;;
    *'"method":"run"'*) ;;
  esac
done
`

// hangRegistry builds a temp manifest with the hanging engine and registers it.
func hangRegistry(t *testing.T) *analysis.Registry {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "hang-engine")
	if err := os.WriteFile(script, []byte(hangEngineScript), 0o755); err != nil {
		t.Fatal(err)
	}
	entry := map[string]any{
		"kind":      "engine",
		"name":      "hang",
		"version":   "1",
		"command":   []string{script},
		"protocol":  1,
		"answers":   []string{"evaluate"},
		"authority": "observed",
	}
	data, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hang.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(analysis.EnginesEnv, dir)
	externals, err := analysis.ExternalsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	r := analysis.NewRegistry()
	for _, e := range externals {
		if err := r.Register(e); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// simpleModel is a minimal analysis.Model able to export its sources to an engine.
func simpleModel(t *testing.T) *analysis.Model {
	t.Helper()
	return simpleModelWith(t, "package P { part def A; }")
}

func simpleModelWith(t *testing.T, text string) *analysis.Model {
	t.Helper()
	idx := symbols.NewIndex()
	path := filepath.Join(t.TempDir(), "model.sysml")
	sf := source.New(path, []byte(text))
	p := parser.New(sf)
	file := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		t.Fatalf("parse: %v", p.Diagnostics)
	}
	idx.AddDocument(path, file)
	semantics := func() (*runtime.Model, error) {
		resolver := resolve.New(idx)
		m := runtime.NewModel(passes.NewTypedModel(resolver), resolver)
		m.SetExpressionParser(lower.ExpressionReader(parser.ParseOneExpression, m.Resolver()))
		m.RegisterSource(sf)
		return m, nil
	}
	fresh := func(w *analysis.Worker) (*runtime.Context, error) {
		return runtime.NewContext(w.Model, 10000), nil
	}
	return &analysis.Model{Semantics: semantics, Fresh: fresh}
}

func evaluateQuestion() analysis.Question {
	return analysis.Question{
		Kind:    analysis.Evaluate,
		Subject: "P::A",
		Perform: func(*runtime.Context) (analysis.Answer, error) {
			return analysis.Answer{Claim: analysis.ClaimValue}, nil
		},
	}
}

// TestEngineCoversIgnoredPlanDeadline: OPENSYSML_TOOL_TIMEOUT and the plan's
// Budget.Deadline bound a round trip, but externalEngine.Covers passes
// context.Background to the session and never checks the deadline while the
// process is alive. The answer call hangs past both bounds.
func TestEngineCoversIgnoredPlanDeadline(t *testing.T) {
	t.Setenv(analysis.ToolTimeoutEnv, "200ms")
	t.Setenv("REPRO_ANSWER_COVERS", "0")
	r := hangRegistry(t)
	model := simpleModel(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = r.AnswerWith(context.Background(), model, evaluateQuestion(), analysis.Budget{
			Deadline: time.Now().Add(200 * time.Millisecond),
		}, analysis.Auto())
	}()
	select {
	case <-done:
		t.Fatal("Covers returned; the defect is not reproduced")
	case <-time.After(2 * time.Second):
		t.Fatal("HUNG: external engine Covers still blocked after 2s despite a 200ms plan deadline and 200ms OPENSYSML_TOOL_TIMEOUT")
	}
}

// TestEngineRunIgnoresToolTimeout: with no plan deadline, Run's message round
// trip is never bounded by OPENSYSML_TOOL_TIMEOUT (session.call has no timeout;
// the session timeout is only used for describe, cancel grace and close).
func TestEngineRunIgnoresToolTimeout(t *testing.T) {
	t.Setenv(analysis.ToolTimeoutEnv, "200ms")
	t.Setenv("REPRO_ANSWER_COVERS", "1")
	r := hangRegistry(t)
	model := simpleModel(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = r.AnswerWith(context.Background(), model, evaluateQuestion(), analysis.Budget{}, analysis.Auto())
	}()
	select {
	case <-done:
		t.Fatal("Run returned; the defect is not reproduced")
	case <-time.After(2 * time.Second):
		t.Fatal("HUNG: external engine Run still blocked after 2s despite a 200ms OPENSYSML_TOOL_TIMEOUT")
	}
}

// TestEngineBlockedWriteIgnoresCancellation: session.write writes the whole
// line to the engine's stdin synchronously with no deadline or ctx select. An
// engine that stops reading its stdin blocks the host inside Write, and the
// request context's deadline cannot interrupt it.
func TestEngineBlockedWriteIgnoresCancellation(t *testing.T) {
	t.Setenv(analysis.ToolTimeoutEnv, "200ms")
	t.Setenv("REPRO_ANSWER_COVERS", "1")
	t.Setenv("REPRO_READ_MODE", "writeblock")
	r := hangRegistry(t)
	// A source document larger than the operating system's pipe buffer.
	model := simpleModelWith(t, "package P { part def A; }\n"+strings.Repeat("// filler line to exceed the stdin pipe buffer\n", 4000))
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = r.AnswerWith(ctx, model, evaluateQuestion(), analysis.Budget{}, analysis.Auto())
	}()
	select {
	case <-done:
		t.Fatal("Run returned; the defect is not reproduced")
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("HUNG: external engine request blocked writing to stdin past the 200ms caller deadline")
	}
}
