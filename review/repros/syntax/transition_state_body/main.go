//go:build review_repro

package main

import (
	"fmt"
	"os"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func parse(src string) (*parser.Parser, *ast.RootNamespace) {
	p := parser.New(source.New("a.sysml", []byte(src)))
	return p, p.ParseFile()
}

func stateMembers(root *ast.RootNamespace) []ast.Node {
	var out []ast.Node
	ast.Inspect(root, func(n ast.Node) bool {
		if len(out) > 0 {
			return false
		}
		switch d := n.(type) {
		case *ast.Definition:
			if d.Kind == ast.DefState {
				out = d.Members
				return false
			}
		case *ast.Usage:
			if d.Kind == ast.UsageState {
				out = d.Members
				return false
			}
		}
		return true
	})
	return out
}

func transitionKind(member ast.Node) string {
	switch m := member.(type) {
	case *ast.TransitionMember:
		return fmt.Sprintf("bare TransitionMember(name=%q)", m.Name)
	case *ast.Membership:
		if _, ok := m.Member.(*ast.TransitionMember); ok {
			return "Membership{TransitionMember}"
		}
	}
	return fmt.Sprintf("%T", member)
}

func main() {
	stateTyped := "package P { state def S { transition t : Signalling; } }"
	actionTyped := "package P { action def A { transition t : Signalling; } }"
	prefixed := "package P { metadata def M; state def S { state a; state b; #M transition first a then b; } }"
	unnamed := "package P { state def S { state a; state b; transition first a then b; } }"
	quoted := "package P { state def S { state a; state b; transition 'tr' first a then b; } }"
	plain := "package P { state def S { state a; state b; transition tr first a then b; } }"

	p1, _ := parse(stateTyped)
	fmt.Printf("%s\n  errors=%d %v\n", stateTyped, len(p1.Diagnostics), p1.Diagnostics)
	p2, _ := parse(actionTyped)
	fmt.Printf("%s\n  errors=%d %v\n", actionTyped, len(p2.Diagnostics), p2.Diagnostics)
	p3, _ := parse(prefixed)
	fmt.Printf("%s\n  errors=%d %v\n", prefixed, len(p3.Diagnostics), p3.Diagnostics)

	_, rUnnamed := parse(unnamed)
	_, rQuoted := parse(quoted)
	_, rPlain := parse(plain)
	var kindUnnamed, kindQuoted, kindPlain string
	for _, m := range stateMembers(rUnnamed) {
		if k := transitionKind(m); k != "*ast.SubstateMember" {
			kindUnnamed = k
		}
	}
	for _, m := range stateMembers(rQuoted) {
		if k := transitionKind(m); k != "*ast.SubstateMember" {
			kindQuoted = k
		}
	}
	for _, m := range stateMembers(rPlain) {
		if k := transitionKind(m); k != "*ast.SubstateMember" {
			kindPlain = k
		}
	}
	fmt.Printf("transition AST shapes: unnamed=%s quoted=%s plain=%s\n", kindUnnamed, kindQuoted, kindPlain)

	stateRejects := len(p1.Diagnostics) > 0
	actionAccepts := len(p2.Diagnostics) == 0
	prefixedRejected := len(p3.Diagnostics) > 0
	shapeInconsistent := kindQuoted != kindPlain
	if stateRejects && actionAccepts && prefixedRejected && shapeInconsistent {
		fmt.Println("BUG REPRODUCED: state-body transition dispatch diverges from parseBodyMember")
	} else {
		fmt.Println("NOT REPRODUCED")
		os.Exit(1)
	}
}
