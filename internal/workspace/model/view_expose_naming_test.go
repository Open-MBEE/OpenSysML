package model

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// renderedViewsOver is a package of n views, each exposing the whole package
// through a filter and naming its rendering by reference.
func renderedViewsOver(n int) string {
	var b strings.Builder
	b.WriteString(`package P {
    private import Views::*;
    part def Machine;
    requirement def Level1 {
        requirement def Level1_1 { requirement def L111; requirement r111; }
        requirement def Level1_2;
        requirement r1;
        part def Inner;
    }
    part def Outer { part def In2; part p; }
`)
	for i := range n {
		kind, rendering := "Requirement", "asTreeDiagram"
		if i%2 == 1 {
			rendering = "asInterconnectionDiagram"
		}
		if i%3 == 2 {
			kind = "Part"
		}
		fmt.Fprintf(&b, "    view v%d { expose P::**[@SysML::%sDefinition]; expose P::**[@SysML::%sUsage]; render Views::%s; }\n",
			i, kind, kind, rendering)
	}
	b.WriteString("}\n")
	return b.String()
}

// recordingAllocations loads src into a workspace that records it, as a plain
// `sysml file` does, and returns what that allocated.
func recordingAllocations(t *testing.T, src string) uint64 {
	t.Helper()
	cache, err := libs.NewCacheIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const name = "views.sysml"
	ws := NewWorkspace(WithRecordCache(cache))
	ws.OpenAll([]Input{{Name: name, Content: []byte(src), Version: 1}})
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	diags := ws.DiagnosticsAll([]string{name})
	runtime.ReadMemStats(&after)
	for _, d := range diags[0] {
		t.Fatalf("unexpected diagnostic: %v", d)
	}
	return after.Mallocs - before.Mallocs
}

// Each view's `render` takes its name from the rendering it references, which
// is resolved through the view's own filtered recursive exposes; those walk the
// sibling views, whose renderings are named the same way. Every such naming
// waits on the reference being resolved, so none was kept and each walk named
// every sibling anew: factorial in the views. Nine of them ran out of memory.
func TestRenderedViewsExposingOnePackageLoadInBoundedWork(t *testing.T) {
	// Fail on the growth before attempting the size that never finished: four
	// views allocated 360 times what two did.
	two, four := recordingAllocations(t, renderedViewsOver(2)), recordingAllocations(t, renderedViewsOver(4))
	if four > 8*two {
		t.Fatalf("loading 4 views allocated %d objects, over 8 times the %d of 2 views", four, two)
	}
	if nine := recordingAllocations(t, renderedViewsOver(9)); nine > 20*two {
		t.Fatalf("loading 9 views allocated %d objects, over 20 times the %d of 2 views", nine, two)
	}
}
