//go:build review_repro

package main

import (
	"fmt"
	"os"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func main() {
	bad := 0
	for _, src := range []string{
		"package P { part def D; ref derived part x : D; }",
		"package P { part def D { constant derived attribute x; } }",
		"package P { action def A { in ref derived p : T; } }", // control: rejected
	} {
		p := parser.New(source.New("a.sysml", []byte(src)))
		p.ParseFile()
		fmt.Printf("src: %s\nerrors: %d %v\n", src, len(p.Diagnostics), p.Diagnostics)
		if len(p.Diagnostics) == 0 {
			bad++
		}
	}
	if bad == 2 {
		fmt.Println("BUG REPRODUCED: out-of-order feature prefixes rejected on parameters but accepted on ordinary usages")
	} else {
		fmt.Println("NOT REPRODUCED")
		os.Exit(1)
	}
}
