//go:build review_repro

package perfrepros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// cycleBindingModel is the model of tests/perf/interchange_bench_test.go at a
// smaller size, so the cost per binding can be observed without minutes of run time.
func cycleBindingModel(n int) []byte {
	var src strings.Builder
	src.WriteString("package P {\n\texpr x { y }\n\texpr y { x }\n\tfeature a0 = x + y;\n\tfeature a1 = a0 + x;\n")
	for i := 2; i <= n; i++ {
		fmt.Fprintf(&src, "\tfeature a%d = a%d + a%d;\n", i, i-1, i-2)
	}
	src.WriteString("}\n")
	return []byte(src.String())
}

func BenchmarkAPIJSONInterchangeCycleBindingChain(b *testing.B) {
	for _, n := range []int{50, 100, 200} {
		model := cycleBindingModel(n)
		b.Run(fmt.Sprintf("bindings=%d", n), func(b *testing.B) {
			graph, err := convert.ModelGraph(
				[]convert.Input{{Name: "chain.kerml", Data: model}}, convert.Options{ID: export.IDUUID})
			if err != nil {
				b.Fatal(err)
			}
			// One warm-up write loads process-wide library state before the timed run.
			if _, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true}); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				document, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true})
				if err != nil {
					b.Fatal(err)
				}
				if len(document) == 0 {
					b.Fatal("empty document")
				}
			}
		})
	}
}

func independentFeatureModel(n int) []byte {
	var src strings.Builder
	src.WriteString("package P {\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&src, "\tfeature a%d = 1;\n", i)
	}
	src.WriteString("}\n")
	return []byte(src.String())
}

// BenchmarkAPIJSONInterchangeIndependentFeatures shows the fixed cost per
// element even with no cycle or binding chain at all.
func BenchmarkAPIJSONInterchangeIndependentFeatures(b *testing.B) {
	for _, n := range []int{1, 10, 50} {
		model := independentFeatureModel(n)
		b.Run(fmt.Sprintf("features=%d", n), func(b *testing.B) {
			graph, err := convert.ModelGraph(
				[]convert.Input{{Name: "m.kerml", Data: model}}, convert.Options{ID: export.IDUUID})
			if err != nil {
				b.Fatal(err)
			}
			if _, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true}); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				document, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true})
				if err != nil {
					b.Fatal(err)
				}
				if len(document) == 0 {
					b.Fatal("empty document")
				}
			}
		})
	}
}
