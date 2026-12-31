//go:build review_repro

// Demonstrates that a choice/guard mark from an action behavior performed by an
// object is attached to the object's state-machine timeline lane: the mark's
// TraceOrigin.Behavior is the action symbol (with no lane of its own), so
// runtrace.timeline falls back to laneForObject and picks the first lane for the
// object, even though that lane belongs to a different behavior.
package main

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtrace"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

func main() {
	machine := &symbols.Symbol{Name: "Machine"}
	action := &symbols.Symbol{Name: "Action"}
	obj := &runtime.Instance{ID: 1}
	tr := runtime.NewTraceRecorder()
	tr.RecordStateEntry(runtime.TraceOrigin{At: 1, Object: obj, Behavior: machine}, "s", "s", "", false)
	tr.RecordNote(runtime.TraceOrigin{At: 2, Object: obj, Behavior: action}, runtime.UnevaluableGuard{
		Where: "decision", Alternative: "1->left", Reason: "division by zero",
	})
	r := runtrace.Timeline(tr, runtrace.Options{Until: 3})
	fmt.Printf("lanes=%d marks=%d\n", len(r.Lanes), len(r.Lanes[0].Marks))
	for _, m := range r.Lanes[0].Marks {
		fmt.Printf("state-machine lane '%s' carries %s mark: %q\n", r.Lanes[0].Name, m.Kind, m.Text)
	}
}
