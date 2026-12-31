//go:build review_repro

package repro

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
)

// TestManifestInvalidEnvNameDiagnosticIsNondeterministic: checkInvocation
// rejects invalid env variable names while ranging the inv.Env map, so which of
// two invalid names is reported changes from load to load.
func TestManifestInvalidEnvNameDiagnosticIsNondeterministic(t *testing.T) {
	dir := t.TempDir()
	entry := map[string]any{
		"toolName":   "T",
		"executable": "tool",
		"variables":  []string{"x"},
		"invocation": map[string]any{
			"args": []string{},
			"env":  map[string]string{"A=B": "1", "C=D": "2"},
		},
	}
	data, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "entry.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for i := 0; i < 500 && len(seen) < 2; i++ {
		_, err := analysis.LoadManifest(dir)
		if err == nil {
			t.Fatal("LoadManifest accepted invalid env names")
		}
		seen[err.Error()] = true
	}
	if len(seen) > 1 {
		t.Fatalf("nondeterministic manifest diagnostic (%d distinct errors): %v", len(seen), keys(seen))
	}
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
