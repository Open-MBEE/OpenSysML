//go:build review_repro

package repro

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis/record"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// TestRecordInoutErrorDiagnosticIsNondeterministic: buildFeatures iterates the
// companionOf map, so with two incompatible inout parameters the first error
// returned depends on map iteration order.
func TestRecordInoutErrorDiagnosticIsNondeterministic(t *testing.T) {
	intVal := runtime.Value{Kind: runtime.ValConst, Const: semantics.Value{Kind: semantics.ValInt, Int: 1}}
	strVal := runtime.NewStringValue("x")
	req := record.Request{
		Package:  "P",
		Case:     "C",
		CaseName: "C",
		Runs: []record.Run{{
			Inputs: []runtime.InputBinding{
				{Name: "a", Value: intVal},
				{Name: "b", Value: intVal},
			},
			Outputs: []runtime.CalcOutputValue{
				{Name: "a", Value: strVal},
				{Name: "b", Value: strVal},
			},
		}},
	}
	seen := map[string]bool{}
	for i := 0; i < 500 && len(seen) < 2; i++ {
		_, err := record.Generate(req)
		if err == nil {
			t.Fatal("Generate accepted incompatible inout members")
		}
		seen[err.Error()] = true
	}
	if len(seen) > 1 {
		t.Fatalf("nondeterministic record diagnostic (%d distinct errors): %v", len(seen), keys(seen))
	}
}
