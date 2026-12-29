package perf

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

func partsModel(n int) []byte {
	var src strings.Builder
	src.WriteString("package P {\n\tport def Plug { in item power; out item status; }\n\tpart def Unit { attribute mass; port plug : Plug; }\n")
	for i := range n {
		fmt.Fprintf(&src, "\tpart def Unit%d :> Unit { part inner : Unit; action run { in speed; out distance; } }\n\tpart unit%d : Unit%d { :>> mass = %d; }\n", i, i, i, i)
	}
	src.WriteString("}\n")
	return []byte(src.String())
}

// BenchmarkAPIJSONCompact writes the compact form of n part definitions and their usages, whole and
// with its derived properties left out. The graph is built outside the timer.
func BenchmarkAPIJSONCompact(b *testing.B) {
	for _, n := range []int{100, 400} {
		graph, err := convert.ModelGraph([]convert.Input{{Name: "parts.sysml", Data: partsModel(n)}}, convert.Options{})
		if err != nil {
			b.Fatal(err)
		}
		for _, omit := range []bool{false, true} {
			b.Run(fmt.Sprintf("parts=%d/omitDerived=%t", n, omit), func(b *testing.B) {
				b.ReportAllocs()
				for range b.N {
					if _, err := export.WriteAPIJSONCompact(graph, export.CompactAPIJSONOptions{OmitDerived: omit}); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
