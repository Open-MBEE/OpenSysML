//go:build review_repro

package workspace_repro

import (
	"fmt"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// DocumentNames and OpenNames are snapshots of maps, so callers that list
// workspace symbols (LSP workspace/symbol) or publish diagnostics get a fresh
// random rotation on every call. Both lists should be sorted for stable output.
func TestWorkspaceNamesHaveAStableOrder(t *testing.T) {
	ws := model.NewWorkspace()
	var want []string
	for i := 0; i < 6; i++ {
		name := fmt.Sprintf("f%d.sysml", i)
		ws.Open(name, []byte(fmt.Sprintf("package P%d;", i)), 1)
		want = append(want, name)
	}
	var openWant []string = append([]string(nil), want...)
	for i := 0; i < 100; i++ {
		if got := ws.DocumentNames(); !slices.Equal(got, want) {
			t.Fatalf("DocumentNames() = %v, want sorted %v (call %d)", got, want, i)
		}
		if got := ws.OpenNames(); !slices.Equal(got, openWant) {
			t.Fatalf("OpenNames() = %v, want sorted %v (call %d)", got, openWant, i)
		}
	}
}
