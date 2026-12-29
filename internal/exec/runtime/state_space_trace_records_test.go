package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A dynamics leaves a typed record of the state it holds at each sample, the start included:
// an event recorder keeps no printed line, so the records are all a client has of the path.
func TestStateSpaceTraceRecordsEachSample(t *testing.T) {
	const fixture = "state_space_euler_first_order.sysml"
	src, err := os.ReadFile(filepath.Join("testdata", "conformance", fixture))
	if err != nil {
		t.Fatal(err)
	}
	idx, _, ctx := buildRuntimeWithLibraries(t, fixture, parseAndBuild(t, string(src)))
	trace := NewEventRecorder(0)
	ctx.SetTrace(trace)
	sym := findSymbolByName(idx.DocumentRoot(fixture), "decay", ast.DefAction)
	exec, err := ctx.CreateActionExecutor(sym)
	if err != nil {
		t.Fatal(err)
	}
	if err := exec.RunToCompletion(); err != nil {
		t.Fatal(err)
	}

	var samples []TraceRecord
	for _, r := range trace.Records() {
		if r.Kind == TraceLine {
			t.Fatalf("an event recorder kept the printed line %q", r.Text())
		}
		if r.Kind == TraceAssign {
			samples = append(samples, r)
		}
	}
	// 2 s in steps of 0.1 s: the start and twenty steps.
	if len(samples) != 21 {
		t.Fatalf("%d samples recorded, want 21", len(samples))
	}
	for i, r := range samples {
		if r.Feature != "stateSpace" || r.State != "decay" || r.Origin.Behavior != sym {
			t.Fatalf("sample %d = %+v, want decay's stateSpace", i, r)
		}
		if want := 0.1 * float64(i); r.Origin.At < want-1e-9 || r.Origin.At > want+1e-9 {
			t.Errorf("sample %d made at t=%v, want t=%v", i, r.Origin.At, want)
		}
		if !strings.HasPrefix(r.Text(), "assign stateSpace = ") {
			t.Errorf("sample %d reads %q", i, r.Text())
		}
	}
	if got, want := FormatValue(samples[0].Value), FormatValue(exec.Results()["stateSpace"]); got == want {
		t.Errorf("the first sample holds the final state %s; each record must keep its own", got)
	}
	last := samples[len(samples)-1].Value
	if got, want := FormatValue(last), FormatValue(exec.Results()["stateSpace"]); got != want {
		t.Errorf("the last sample holds %s, the run ended holding %s", got, want)
	}
}
