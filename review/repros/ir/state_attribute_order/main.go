//go:build review_repro

// Reproducer: keptAttributes deletes a redefined inherited attribute from the
// middle of the list and appends its replacement at the end, changing declaration
// order (and the order defaults are evaluated in).
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func main() {
	src := `
		package test {
			state def Base {
				attribute a default = 1;
				attribute b = a + 1;
			}
			state def Machine :> Base {
				attribute :>> a = 5;
				entry; then s;
				state s;
			}
		}
	`
	p := parser.New(source.New("test.sysml", []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		fmt.Println("parse diagnostics:", p.Diagnostics)
		os.Exit(2)
	}
	var decl *ast.Definition
	var walk func([]ast.Node)
	walk = func(ms []ast.Node) {
		for _, m := range ms {
			var n ast.Node = m
			if mem, ok := m.(*ast.Membership); ok {
				n = mem.Member
			}
			switch x := n.(type) {
			case *ast.Package:
				walk(x.Members)
			case *ast.Definition:
				if x.Kind == ast.DefState && x.Ident.Name == "Machine" {
					decl = x
				}
			}
		}
	}
	walk(root.Members)
	idx := symbols.NewIndexFromDoc("test.sysml", root)
	var find func(*symbols.Scope) *symbols.Scope
	find = func(s *symbols.Scope) *symbols.Scope {
		if s == nil {
			return nil
		}
		if c := s.ChildFor(decl); c != nil {
			return c
		}
		for _, child := range s.Children() {
			if c := find(child); c != nil {
				return c
			}
		}
		return nil
	}
	scope := find(idx.DocumentRoot("test.sysml"))
	g, err := lower.ToStateGraph(decl, scope)
	if err != nil {
		fmt.Println("ToStateGraph:", err)
		os.Exit(2)
	}
	var names []string
	for _, a := range g.Attributes {
		names = append(names, a.Name)
	}
	got := strings.Join(names, ",")
	fmt.Println("StateGraph.Attributes order:", got)
	if got != "a,b" {
		fmt.Println("FAIL: redefining inherited attribute a moved it after b; expected a,b")
		os.Exit(1)
	}
	fmt.Println("PASS: attribute order preserved")
}
