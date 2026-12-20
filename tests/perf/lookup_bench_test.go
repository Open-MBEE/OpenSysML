package perf

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/engine"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	_ "github.com/Open-MBEE/OpenSysML/internal/frontend/repl/replext/notation"
)

// lookedUp are the names the lookup benchmarks read: one the model declares, and the
// same element as a wildcard import brings it.
var lookedUp = []string{"Perf::Comp1", "Via::Comp1"}

// lookupModel is the synthetic model with a namespace importing it whole.
func lookupModel(tb testing.TB) string {
	return string(syntheticSource(tb)) + "\npackage Via { public import Perf::*; }\n"
}

func lookupSession(tb testing.TB, src string) *repl.Session {
	s := repl.NewSession()
	if res := s.Submit(src); len(res.Diagnostics) > 0 {
		tb.Fatalf("diag: %v", res.Diagnostics[0].Message)
	}
	return s
}

func printNames(tb testing.TB, s *repl.Session) {
	for _, name := range lookedUp {
		if _, err := s.Print(name); err != nil {
			tb.Fatalf("%%print %s: %v", name, err)
		}
	}
}

// BenchmarkREPLPrintCold times %print's first lookups in a session that has only loaded
// the model, so what a lookup derives on first use is counted.
func BenchmarkREPLPrintCold(b *testing.B) {
	src := lookupModel(b)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		s := lookupSession(b, src)
		b.StartTimer()
		printNames(b, s)
	}
}

// BenchmarkREPLPrintWarm times %print in a session that has looked the names up before.
func BenchmarkREPLPrintWarm(b *testing.B) {
	s := lookupSession(b, lookupModel(b))
	printNames(b, s)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		printNames(b, s)
	}
}

// parsedEngine returns an engine holding the lookup model, and the model's hash.
func parsedEngine(tb testing.TB, src string) (*engine.Engine, string) {
	eng, err := engine.New()
	if err != nil {
		tb.Fatal(err)
	}
	params, err := json.Marshal(map[string]any{
		"documents": []map[string]string{{"name": "perf.sysml", "content": src}},
	})
	if err != nil {
		tb.Fatal(err)
	}
	resp, err := eng.Call(context.Background(), "ParseSources", params)
	if err != nil {
		tb.Fatal(err)
	}
	var parsed engine.JParseSourcesResponse
	if err := json.Unmarshal(resp, &parsed); err != nil {
		tb.Fatal(err)
	}
	if parsed.ModelHash == "" {
		tb.Fatalf("ParseSources returned no model: %s", resp)
	}
	return eng, parsed.ModelHash
}

// instantiateNames has the engine look each name up and instantiate what it finds.
func instantiateNames(tb testing.TB, eng *engine.Engine, hash string) {
	for _, name := range lookedUp {
		params, err := json.Marshal(engine.JInstantiateRequest{ModelHash: hash, SymbolId: name})
		if err != nil {
			tb.Fatal(err)
		}
		resp, err := eng.Call(context.Background(), "Instantiate", params)
		if err != nil {
			tb.Fatal(err)
		}
		var made engine.JInstantiateResponse
		if err := json.Unmarshal(resp, &made); err != nil {
			tb.Fatal(err)
		}
		if made.Error != "" || made.Instance == nil {
			tb.Fatalf("Instantiate %s: %s", name, resp)
		}
	}
}

// BenchmarkEngineElementLookupCold times the engine's first element lookups in a model it
// has only parsed.
func BenchmarkEngineElementLookupCold(b *testing.B) {
	src := lookupModel(b)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		eng, hash := parsedEngine(b, src)
		b.StartTimer()
		instantiateNames(b, eng, hash)
	}
}

// BenchmarkEngineElementLookupWarm times the engine's element lookups in a model it has
// looked the names up in before.
func BenchmarkEngineElementLookupWarm(b *testing.B) {
	eng, hash := parsedEngine(b, lookupModel(b))
	instantiateNames(b, eng, hash)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		instantiateNames(b, eng, hash)
	}
}
