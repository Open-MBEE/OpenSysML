package corpus

import (
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// apiJSONReadBackHeapFactor bounds the heap a read-back may hold beyond the
// document it reads, as a multiple of that document's size. The model below
// reads back holding about 3.3 times its document: the graph of the document
// and, for a moment, what the graph is rewritten through. Holding every parsed
// value of the document, a second copy of the graph and a set of its triples
// beside those, as the reader once did, came to 12.9 times.
const apiJSONReadBackHeapFactor = 5

// fanOutModel is a model whose interchange form is large for its source the
// way examples/self-model is: every one of definitions specializes one base of
// features features, so each repeats the base's members as inherited ones.
func fanOutModel(definitions, features int) []byte {
	var model strings.Builder
	model.WriteString("package FanOut {\n\tpart def Base {\n")
	for i := range features {
		fmt.Fprintf(&model, "\t\tattribute a%d;\n", i)
	}
	model.WriteString("\t}\n")
	for i := range definitions {
		fmt.Fprintf(&model, "\tpart def D%d :> Base;\n", i)
	}
	model.WriteString("}\n")
	return []byte(model.String())
}

// liveHeapPeak runs work and reports the most heap that stayed reachable
// during it beyond what was reachable before: it collects continuously, so
// what it reads is what the work holds and not what it has yet to free.
func liveHeapPeak(work func()) uint64 {
	live := func() uint64 {
		runtime.GC()
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		return stats.HeapAlloc
	}
	before := live()
	var peak atomic.Uint64
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if now := live(); now > peak.Load() {
				peak.Store(now)
			}
		}
	}()
	work()
	close(stop)
	<-stopped
	if peak.Load() < before {
		return 0
	}
	return peak.Load() - before
}

// TestAPIJSONReadBackMemory guards the memory a project's interchange form
// reads back in: proportionate to the document, whatever the model's shape.
// It is not parallel, for the heap it measures is the process's.
func TestAPIJSONReadBackMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("measures the heap of a multi-megabyte read-back")
	}
	inputs := []convert.Input{{Name: "fanout.sysml", Data: fanOutModel(200, 200)}}
	document, err := convert.ConvertModel(inputs, convert.FormatAPIJSON, convert.Options{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(document) < 100*len(inputs[0].Data) {
		t.Fatalf("the interchange form is %d bytes for %d of source: the model no longer fans out", len(document), len(inputs[0].Data))
	}
	// A first read-back loads what every later one shares (the library
	// snapshot, the ontology), so the measured one holds only its own.
	small, err := convert.ConvertModel([]convert.Input{{Name: "small.sysml", Data: fanOutModel(1, 1)}}, convert.FormatAPIJSON, convert.Options{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := convert.ModelNotation("small.json", small, convert.FormatAPIJSON, nil); err != nil {
		t.Fatal(err)
	}
	var readErr error
	peak := liveHeapPeak(func() {
		_, _, readErr = convert.ModelNotation("fanout.json", document, convert.FormatAPIJSON, nil)
	})
	if readErr != nil {
		t.Fatal(readErr)
	}
	t.Logf("read back %d bytes holding %d at peak, %.1f times the document", len(document), peak, float64(peak)/float64(len(document)))
	if limit := uint64(apiJSONReadBackHeapFactor * len(document)); peak > limit {
		t.Errorf("reading back a %d byte document held %d bytes at peak, over %d times its size (%d): the reader copies the document or its graph again",
			len(document), peak, apiJSONReadBackHeapFactor, limit)
	}
}
