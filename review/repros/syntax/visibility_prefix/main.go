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
	cases := []string{
		"package P { part def D; public private part x : D; }",
		"package P { part def D; ref public part x : D; }",
		"package P { public private part def D; }",
		"package P { part def D { public private attribute x; } }",
	}
	accepted := 0
	for _, src := range cases {
		p := parser.New(source.New("a.sysml", []byte(src)))
		root := p.ParseFile()
		fmt.Printf("src: %s\nerrors: %d %v\n", src, len(p.Diagnostics), p.Diagnostics)
		ast.Inspect(root, func(n ast.Node) bool {
			switch d := n.(type) {
			case *ast.Definition:
				fmt.Printf("  def %q visibility=%v\n", d.Ident.Name, d.Visibility)
			case *ast.Usage:
				if d.Ident.Name == "x" {
					fmt.Printf("  usage %q visibility=%v\n", d.Ident.Name, d.Visibility)
				}
			}
			return true
		})
		if len(p.Diagnostics) == 0 {
			accepted++
		}
	}
	fmt.Printf("accepted without diagnostic: %d/%d\n", accepted, len(cases))
	if accepted == len(cases) {
		fmt.Println("BUG REPRODUCED: misplaced/duplicate visibility accepted with no diagnostic")
	} else {
		fmt.Println("NOT REPRODUCED")
		os.Exit(1)
	}
}
