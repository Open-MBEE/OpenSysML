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
	bad := 0
	for _, src := range []string{
		"package P { use case def U; use case u { include U } }",
		"package P { use case def U; use case def W; use case u { include U W; } }",
	} {
		p := parser.New(source.New("a.sysml", []byte(src)))
		root := p.ParseFile()
		fmt.Printf("src: %s\nerrors: %d %v\n%s\n", src, len(p.Diagnostics), p.Diagnostics, ast.Dump(root))
		if len(p.Diagnostics) != 0 {
			bad++
		}
	}
	if bad == 0 {
		fmt.Println("BUG REPRODUCED: malformed include accepted with no diagnostic")
	} else {
		fmt.Println("NOT REPRODUCED: diagnostics appeared")
		os.Exit(1)
	}
}
