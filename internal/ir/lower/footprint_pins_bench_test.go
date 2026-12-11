package lower

import (
	"fmt"
	"strings"
	"testing"
)

// chainOfUnconnectedPins is a flow of count chained actions, each with two input
// pins that no binding and no object flow supplies.
func chainOfUnconnectedPins(count int) string {
	var body strings.Builder
	body.WriteString("first start then a0;\n")
	for i := range count {
		fmt.Fprintf(&body, "action a%d { in x : Integer; in y : Integer; }\n", i)
		if i > 0 {
			fmt.Fprintf(&body, "first a%d then a%d;\n", i-1, i)
		}
	}
	return "private import ScalarValues::*;\naction def Chain {\n" + body.String() + "}\n"
}

// BenchmarkFootprintsOfUnconnectedPins times the footprints of a flow that states
// no object flow: asking whether a pin is connected must not walk the flow's nodes.
func BenchmarkFootprintsOfUnconnectedPins(b *testing.B) {
	for _, count := range []int{400, 1600, 6400} {
		decl, scope, _ := inheritedActionDecl(b, chainOfUnconnectedPins(count), "Chain")
		b.Run(fmt.Sprintf("actions=%d", count), func(b *testing.B) {
			for b.Loop() {
				b.StopTimer()
				graph, err := ToActionGraph(decl, scope)
				if err != nil {
					b.Fatalf("lower Chain: %v", err)
				}
				b.StartTimer()
				if _, ok := graph.FootprintOf(graph.InitialID()); !ok {
					b.Fatal("the initial node has no footprint")
				}
			}
		})
	}
}
