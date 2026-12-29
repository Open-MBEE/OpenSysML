//go:build review_repro

package main

import (
	"fmt"
	"os"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func main() {
	src := "package P { state def S { state a; state b; transition <t> tr first a then b; } }"
	p := parser.New(source.New("a.sysml", []byte(src)))
	p.ParseFile()
	fmt.Printf("src: %s\nerrors: %d %v\n", src, len(p.Diagnostics), p.Diagnostics)
	if len(p.Diagnostics) > 0 {
		fmt.Println("BUG REPRODUCED: transition short name rejected")
	} else {
		os.Exit(1)
	}
}
