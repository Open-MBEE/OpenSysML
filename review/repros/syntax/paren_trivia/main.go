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
	src := "package P { attribute x = ( /* keep */ a ); attribute a; }"
	p := parser.New(source.New("a.sysml", []byte(src)))
	root := p.ParseFile()
	pkg := root.Members[0].(*ast.Membership).Member.(*ast.Package)
	u := pkg.Members[0].(*ast.Membership).Member.(*ast.Usage)
	fmt.Printf("src: %s\nexpression: %T leadingTrivia=%v\n", src, u.Value, u.Value.LeadingTrivia())
	if len(u.Value.LeadingTrivia()) == 0 {
		fmt.Println("BUG REPRODUCED: trivia between '(' and the expression was dropped")
	} else {
		fmt.Println("NOT REPRODUCED")
		os.Exit(1)
	}
}
