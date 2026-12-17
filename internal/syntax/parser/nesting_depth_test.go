package parser

import (
	"runtime/debug"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// nestingForms are the notations that nest without bound: each wraps its core
// in n repetitions of an opener and a closer.
var nestingForms = []struct {
	name                    string
	head, open, core, close string
	tail                    string
	// perLevel is how many nesting levels one repetition costs.
	perLevel int
}{
	{"parenthesized expression", "package P { attribute x = ", "(", "1", ")", "; }", 1},
	{"prefix operator", "package P { attribute x = ", "not ", "true", "", "; }", 1},
	{"sign operator", "package P { attribute x = ", "-", "1", "", "; }", 1},
	{"right-associative operator", "package P { attribute x = ", "1 ** ", "1", "", "; }", 1},
	{"conditional expression", "package P { attribute x = ", "if a ? 1 else ", "1", "", "; }", 1},
	{"index expression", "package P { attribute x = a", "#(a", "", ")", "; }", 1},
	{"invocation argument", "package P { attribute x = ", "f(", "1", ")", "; }", 1},
	{"constructor argument", "package P { attribute x = ", "new A(", "1", ")", "; }", 1},
	{"body expression", "package P { attribute x = a", "->f { in y; y", "", "}", "; }", 2},
	{"filter condition", "package P { filter ", "(", "1", ")", "; }", 1},
	{"package", "", "package P { ", "part x;", "} ", "", 1},
	{"definition", "package P { ", "part def B { ", "attribute x;", "} ", "}", 1},
	{"usage", "package P { ", "part b { ", "attribute x;", "} ", "}", 1},
	{"enumeration definition", "package P { ", "enum def E { ", "", "} ", "}", 1},
	{"metadata usage", "package P { ", "metadata M { ", "", "} ", "}", 1},
	{"connection usage", "package P { part p { ", "connect a to b { ", "", "} ", "} }", 1},
	{"action usage", "package P { action def A { ", "action a { ", "", "} ", "} }", 2},
	{"perform action", "package P { part p { ", "perform action a { ", "", "} ", "} }", 2},
	{"if action", "package P { action def A { ", "if c { ", "", "} ", "} }", 2},
	{"else-if chain", "package P { action def A { ", "if c { } else ", "{ }", "", " } }", 1},
	{"while loop", "package P { action def A { ", "while true { ", "", "} ", "} }", 2},
	{"state usage", "package P { state def S { ", "state s { ", "", "} ", "} }", 2},
	{"transition effect", "package P { state def S { ", "transition first a do action { ", "", "} ", "} }", 3},
	{"requirement usage", "package P { requirement def R { ", "requirement r { ", "", "} ", "} }", 1},
	{"constraint usage", "package P { constraint def C { ", "constraint c { ", "", "} ", "} }", 1},
	{"calculation usage", "package P { calc def C { ", "calc c { ", "", "} ", "} }", 1},
}

func nested(head, open, core, close, tail string, n int) string {
	return head + strings.Repeat(open, n) + core + strings.Repeat(close, n) + tail
}

// TestNegativeNestingDepth pins the nesting bound: input nested past it ends in
// one diagnostic instead of growing the stack until the process dies.
func TestNegativeNestingDepth(t *testing.T) {
	// A parse that outgrew this would be a fatal error, not a test failure.
	defer debug.SetMaxStack(debug.SetMaxStack(32 << 20))
	const hostile = 200_000
	for _, f := range nestingForms {
		t.Run(f.name, func(t *testing.T) {
			p := New(source.New("deep.sysml", []byte(nested(f.head, f.open, f.core, f.close, f.tail, hostile))))
			root := p.ParseFile()
			if root == nil {
				t.Fatal("ParseFile returned no tree")
			}
			var bound []Diagnostic
			for _, d := range p.Diagnostics {
				if d.Code == CodeNestingTooDeep {
					bound = append(bound, d)
				}
			}
			if len(bound) != 1 {
				t.Fatalf("want one %s diagnostic, got %d of %d diagnostics", CodeNestingTooDeep, len(bound), len(p.Diagnostics))
			}
			if last := p.Diagnostics[len(p.Diagnostics)-1]; last.Code != CodeNestingTooDeep {
				t.Errorf("a diagnostic follows the nesting bound: %q", last.Message)
			}
			if end := root.Span().End(); end > bound[0].Span.Offset {
				t.Errorf("tree ends at %d, past the bound reported at %d", end, bound[0].Span.Offset)
			}
		})
	}
}

// TestNestingDepthAdmitsDeepModels pins that nesting far beyond any real model,
// yet within the bound, reads as it did before the bound existed.
func TestNestingDepthAdmitsDeepModels(t *testing.T) {
	for _, f := range nestingForms {
		t.Run(f.name, func(t *testing.T) {
			text := nested(f.head, f.open, f.core, f.close, f.tail, MaxNestingDepth/f.perLevel-8)
			p := New(source.New("deep.sysml", []byte(text)))
			root := p.ParseFile()
			for _, d := range p.Diagnostics {
				if d.Code == CodeNestingTooDeep {
					t.Fatalf("nesting within the bound was refused at offset %d", d.Span.Offset)
				}
			}
			if end := root.Span().End(); end != len(strings.TrimRight(text, " ")) {
				t.Errorf("tree ends at %d of %d bytes", end, len(text))
			}
		})
	}
}

// TestNestingDepthExpressionEntry pins the bound on the expression entry point,
// which the REPL and the gRPC surface call without a file around it.
func TestNestingDepthExpressionEntry(t *testing.T) {
	defer debug.SetMaxStack(debug.SetMaxStack(32 << 20))
	p := New(source.New("expr", []byte(strings.Repeat("(", 200_000)+"1"+strings.Repeat(")", 200_000))))
	expr := p.ParseExpression()
	if expr == nil {
		t.Fatal("ParseExpression returned no node")
	}
	if len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != CodeNestingTooDeep {
		t.Fatalf("want the nesting diagnostic alone, got %d diagnostics", len(p.Diagnostics))
	}
	if !p.atEOF() || p.peekN(3).Kind != lexer.EOF {
		t.Error("the parse did not stop at the bound")
	}
	if _, ok := ParseOneExpression("expr", strings.Repeat("-", 200_000)+"1"); ok {
		t.Error("ParseOneExpression accepted an expression nested past the bound")
	}
}

// TestNestingDepthSurvivesBacktracking pins that the diagnostic outlives the
// restore of a speculative parse that hit the bound.
func TestNestingDepthSurvivesBacktracking(t *testing.T) {
	p := New(source.New("expr", []byte("a "+strings.Repeat("-", 2*MaxNestingDepth)+"1")))
	p.advance()
	cp := p.checkpoint()
	p.error(p.peek().Span, "speculative")
	if _, isErr := p.ParseExpression().(*ast.ErrorNode); isErr {
		t.Fatal("the outermost expression is not the node cut at the bound")
	}
	p.restore(cp)
	p.release()
	if len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != CodeNestingTooDeep {
		t.Fatalf("want the nesting diagnostic alone after restore, got %+v", p.Diagnostics)
	}
	p.ParseExpression()
	if len(p.Diagnostics) != 1 {
		t.Errorf("re-reading the cut input reported again: %d diagnostics", len(p.Diagnostics))
	}
}
