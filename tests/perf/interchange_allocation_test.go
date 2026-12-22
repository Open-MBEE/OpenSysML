//go:build !race

package perf

import (
	"io"
	"runtime"
	"runtime/debug"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

func TestAPIJSONInterchangeBindingAllocationBudget(t *testing.T) {
	const bindings = 24
	graph, err := convert.ModelGraph(
		[]convert.Input{{Name: "chain.kerml", Data: interchangeBindingChain(bindings)}}, convert.Options{ID: export.IDUUID})
	if err != nil {
		t.Fatal(err)
	}
	options := export.APIJSONOptions{Interchange: true}
	// Keep the shared library and scratch pools warm for the measured write.
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	if err := export.WriteAPIJSONTo(io.Discard, graph, options); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if err := export.WriteAPIJSONTo(io.Discard, graph, options); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	perBinding := (after.TotalAlloc - before.TotalAlloc) / bindings
	t.Logf("interchange allocated %d bytes per binding", perBinding)
	if perBinding > 2_700_000 {
		t.Fatalf("interchange allocated %d bytes per binding; want at most 2700000", perBinding)
	}
}
