package corpus

import (
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// apiJSONReadBackHeapFactor bounds the heap a read-back may hold as a multiple of its
// document: about 3 now, 12.9 when the reader held every parsed value and a graph copy.
const apiJSONReadBackHeapFactor = 5

// apiJSONWriteHeapFactor bounds the heap a conversion to the interchange form may
// hold as a multiple of the document it returns: about 3.3 now.
const apiJSONWriteHeapFactor = 5

// fanOutModel is a model whose interchange form is large for its source, as examples/self-model's is:
// definitions each inherit the valued features of one base, so it holds expressions too.
func fanOutModel(definitions, features int) []byte {
	var model strings.Builder
	model.WriteString("package FanOut {\n\tpart def Base {\n")
	for i := range features {
		fmt.Fprintf(&model, "\t\tattribute a%d = %d + 1;\n", i, i)
	}
	model.WriteString("\t}\n")
	for i := range definitions {
		fmt.Fprintf(&model, "\tpart def D%d :> Base;\n", i)
	}
	model.WriteString("}\n")
	return []byte(model.String())
}

// liveHeapPeak runs work, collecting continuously, and reports the most heap that
// stayed reachable during it beyond what was reachable before.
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

// TestAPIJSONReadBackMemory guards the memory an interchange document reads back in:
// proportionate to the document. Not parallel: the heap it measures is the process's.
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

// TestAPIJSONWriteMemory guards the memory an interchange document is written in.
// Not parallel: the heap it measures is the process's.
func TestAPIJSONWriteMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("measures the heap of a multi-megabyte conversion")
	}
	options := convert.Options{Interchange: true}
	// A first conversion loads what every later one shares.
	if _, err := convert.ConvertModel([]convert.Input{{Name: "small.sysml", Data: fanOutModel(1, 1)}}, convert.FormatAPIJSON, options); err != nil {
		t.Fatal(err)
	}
	inputs := []convert.Input{{Name: "fanout.sysml", Data: fanOutModel(200, 200)}}
	var document []byte
	var writeErr error
	peak := liveHeapPeak(func() {
		document, writeErr = convert.ConvertModel(inputs, convert.FormatAPIJSON, options)
	})
	if writeErr != nil {
		t.Fatal(writeErr)
	}
	if cap(document) != len(document) {
		t.Errorf("the %d byte document is returned in %d bytes of storage", len(document), cap(document))
	}
	t.Logf("wrote %d bytes holding %d at peak, %.1f times the document", len(document), peak, float64(peak)/float64(len(document)))
	if limit := uint64(apiJSONWriteHeapFactor * len(document)); peak > limit {
		t.Errorf("writing a %d byte document held %d bytes at peak, over %d times its size (%d): the writer copies the document as it grows",
			len(document), peak, apiJSONWriteHeapFactor, limit)
	}
}
