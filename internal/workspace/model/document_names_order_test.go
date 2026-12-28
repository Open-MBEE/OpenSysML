package model_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// DocumentNames and OpenNames are snapshots of maps, sorted, so a caller listing
// workspace symbols or publishing diagnostics gets one order on every call.
func TestWorkspaceNamesHaveAStableOrder(t *testing.T) {
	ws := model.NewWorkspace()
	var want []string
	for i := 0; i < 6; i++ {
		name := fmt.Sprintf("f%d.sysml", i)
		ws.Open(name, []byte(fmt.Sprintf("package P%d;", i)), 1)
		want = append(want, name)
	}
	openWant := slices.Clone(want)
	for i := 0; i < 100; i++ {
		if got := ws.DocumentNames(); !slices.Equal(got, want) {
			t.Fatalf("DocumentNames() = %v, want sorted %v (call %d)", got, want, i)
		}
		if got := ws.OpenNames(); !slices.Equal(got, openWant) {
			t.Fatalf("OpenNames() = %v, want sorted %v (call %d)", got, openWant, i)
		}
	}
}
