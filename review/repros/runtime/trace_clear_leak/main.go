//go:build review_repro

// Demonstrates that TraceRecorder.Clear only marks records printed and keeps
// every record (and the instances/values it references) in memory for the life
// of the recorder, which the REPL keeps for the whole session while tracing.
package main

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

func main() {
	tr := runtime.NewTraceRecorder()
	obj := &runtime.Instance{ID: 1}
	tr.RecordStateEntry(runtime.TraceOrigin{At: 1, Object: obj}, "s", "s", "", false)
	tr.Clear()
	fmt.Printf("after Clear: entries=%d records=%d retainedInstance=%v\n",
		len(tr.Entries()), len(tr.Records()), tr.Records()[0].Origin.Object == obj)
}
