package parser

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A written chain is one FeatureChainExpression on its first name (KerML 8.2.5.8.2): the nodes
// the parser nests for `d.c.n` are its links, and a parenthesized source starts a chain of its own.
func TestFeatureChainLinksOfAWrittenChain(t *testing.T) {
	for _, c := range []struct {
		value  string
		source string
		links  string
	}{
		{"d.c", "d", "c"},
		{"d.c.n", "d", "c n"},
		{"d.c.n.m", "d", "c n m"},
		{"P::d.c.n", "P::d", "c n"},
		{"(d.c).n", "d.c", "n"},
		{"(d.c).n.m", "d.c", "n m"},
		{"((d.c)).n", "d.c", "n"},
		{"(d.c.n).m", "d.c.n", "m"},
		{"f(1).c.n", "f(1)", "c n"},
		{"d.c#(1).n", "d.c#(1)", "n"},
	} {
		src := "attribute x = " + c.value + ";"
		usage, ok := parseOneMember(t, src).(*ast.Usage)
		if !ok {
			t.Fatalf("%s: no usage", c.value)
		}
		chain, ok := usage.Value.(*ast.FeatureChainExpr)
		if !ok {
			t.Fatalf("%s: the value is a %T", c.value, usage.Value)
		}
		source, links := ast.FeatureChainLinks(chain)
		var names []string
		for _, link := range links {
			names = append(names, src[link.Span().Offset:link.Span().Offset+link.Span().Len])
		}
		span := source.Span()
		if got := src[span.Offset : span.Offset+span.Len]; got != c.source || strings.Join(names, " ") != c.links {
			t.Errorf("%s: source %q, links %v; want %q, %q", c.value, got, names, c.source, c.links)
		}
	}
}
