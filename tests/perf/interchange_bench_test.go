package perf

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

func interchangeBindingChain(n int) []byte {
	var src strings.Builder
	src.WriteString("package P {\n\texpr x { y }\n\texpr y { x }\n\tfeature a0 = x + y;\n\tfeature a1 = a0 + x;\n")
	for i := 2; i <= n; i++ {
		fmt.Fprintf(&src, "\tfeature a%d = a%d + a%d;\n", i, i-1, i-2)
	}
	src.WriteString("}\n")
	return []byte(src.String())
}

// BenchmarkAPIJSONInterchangeCycleBindingChain writes the interchange form of a chain of n
// bindings, each reading the two before it, fed by two expressions that read each other: the
// time must grow linearly with n. The graph is built outside the timer. A write costs
// about 6 ms a binding, so the sizes are ones a benchmark run finishes: at 1600 and 3200
// bindings one write took over half a minute and the run was never completed.
func BenchmarkAPIJSONInterchangeCycleBindingChain(b *testing.B) {
	for _, n := range []int{100, 200} {
		model := interchangeBindingChain(n)
		b.Run(fmt.Sprintf("bindings=%d", n), func(b *testing.B) {
			graph, err := convert.ModelGraph(
				[]convert.Input{{Name: "chain.kerml", Data: model}}, convert.Options{ID: export.IDUUID})
			if err != nil {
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
