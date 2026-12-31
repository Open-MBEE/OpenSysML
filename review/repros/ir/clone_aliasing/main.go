//go:build review_repro

// Reproducer: view.Rendering.Clone is documented as a deep copy but leaves
// several exported slices and maps shared with the original.
package main

import (
	"fmt"
	"os"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

func main() {
	orig := &view.Rendering{
		Kind: view.KindTree,
		Roots: []*view.Node{{
			ID:            "n0",
			Typings:       []string{"Pkg::Type"},
			InheritedFrom: []view.Origin{{Doc: "a.sysml"}},
		}},
		Shown:    view.Shown{view.ElementKeywords: true},
		Lanes:    []view.Lane{{ID: "lane", Spans: []view.Span{{State: "idle"}}}},
		Included: []view.Origin{{Doc: "a.sysml"}},
	}
	clone := orig.Clone()

	clone.Roots[0].Typings[0] = "Mutated"
	clone.Roots[0].InheritedFrom[0].Doc = "mutated.sysml"
	clone.Shown[view.ElementKeywords] = false
	clone.Lanes[0].Spans[0].State = "busy"
	clone.Included[0].Doc = "mutated.sysml"

	failed := false
	report := func(name string, shared bool) {
		fmt.Printf("%-28s shared=%v\n", name, shared)
		if shared {
			failed = true
		}
	}
	report("Node.Typings", orig.Roots[0].Typings[0] == "Mutated")
	report("Node.InheritedFrom", orig.Roots[0].InheritedFrom[0].Doc == "mutated.sysml")
	report("Rendering.Shown", !orig.Shown[view.ElementKeywords])
	report("Rendering.Lanes", orig.Lanes[0].Spans[0].State == "busy")
	report("Rendering.Included", orig.Included[0].Doc == "mutated.sysml")
	if failed {
		fmt.Println("FAIL: Clone left mutable state shared with the original")
		os.Exit(1)
	}
	fmt.Println("PASS: Clone is a deep copy")
}
