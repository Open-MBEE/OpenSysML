//go:build review_repro

package main

import (
	"fmt"
	"os"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

func main() {
	a := &ast.Definition{
		Kind:          ast.DefPart,
		Keyword:       "part",
		HasDefKeyword: true,
		IsConstant:    true,
		IsEvent:       true,
		Visibility:    ast.VisibilityPublic,
		Ident:         ast.Identification{Name: "D"},
	}
	b := &ast.Definition{
		Kind:          ast.DefPart,
		Keyword:       "",
		HasDefKeyword: false,
		IsConstant:    false,
		IsEvent:       false,
		Visibility:    ast.VisibilityPrivate,
		Ident:         ast.Identification{Name: "D"},
	}
	da, db := ast.Dump(a), ast.Dump(b)
	fmt.Printf("a: Visibility=%v IsConstant=%v IsEvent=%v HasDefKeyword=%v Keyword=%q\n",
		a.Visibility, a.IsConstant, a.IsEvent, a.HasDefKeyword, a.Keyword)
	fmt.Printf("b: Visibility=%v IsConstant=%v IsEvent=%v HasDefKeyword=%v Keyword=%q\n",
		b.Visibility, b.IsConstant, b.IsEvent, b.HasDefKeyword, b.Keyword)
	fmt.Printf("Dump(a) = %q\nDump(b) = %q\nequal = %v\n", da, db, da == db)
	if da == db {
		fmt.Println("BUG REPRODUCED: ast.Dump omits fields that differ between the two definitions")
	} else {
		fmt.Println("NOT REPRODUCED")
		os.Exit(1)
	}
}
