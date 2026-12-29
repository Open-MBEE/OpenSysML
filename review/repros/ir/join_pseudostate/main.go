//go:build review_repro

// Reproducer: checkJoins only scans transitions leaving states, so a join whose
// incoming transition leaves a choice/junction pseudostate is not validated when
// the graph is built and gets no JoinPlan; the runtime rejects it only later.
package main

import (
	"fmt"
	"os"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func main() {
	src := `
		package test {
			attribute def Go;
			state def Machine {
				entry; then work;
				state work parallel {
					state left { entry; then a; state a; }
					state right { entry; then b; state b; }
				}
				state rest;
				join sync;
				junction j;
				transition first work.left.a then j;
				transition first j then sync;
				transition first work.right.b accept Go then sync;
				transition first sync then rest;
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
	fmt.Printf("ToStateGraph error: %v\n", err)
	joinPlans := 0
	if g != nil {
		for _, id := range g.PseudoIDs() {
			if g.JoinPlanOf(id) != nil {
				joinPlans++
			}
		}
	}
	fmt.Printf("JoinPlans entries: %d\n", joinPlans)
	if err == nil && joinPlans == 0 {
		fmt.Println("FAIL: invalid join was accepted at lowering and has no JoinPlan")
		os.Exit(1)
	}
	fmt.Println("PASS: join was checked at lowering")
}
