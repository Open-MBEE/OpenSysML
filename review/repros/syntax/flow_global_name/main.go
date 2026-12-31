//go:build review_repro

package main

import (
	"fmt"
	"os"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func main() {
	src := "package P { part a; part b; flow $::P::a to $::P::b; }"
	p := parser.New(source.New("a.sysml", []byte(src)))
	root := p.ParseFile()
	fmt.Printf("src: %s\nerrors: %d %v\n%s\n", src, len(p.Diagnostics), p.Diagnostics, ast.Dump(root))
	if len(p.Diagnostics) > 0 {
		fmt.Println("BUG REPRODUCED: global-name flow shorthand rejected")
	} else {
		fmt.Println("NOT REPRODUCED")
		os.Exit(1)
	}
}
