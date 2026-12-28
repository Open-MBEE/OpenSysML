package parser

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A parenthesized expression is its operand's node, so the comments on either
// side of the `(` are both that node's leading trivia, in source order.
func TestParenthesizedExpressionKeepsLeadingTrivia(t *testing.T) {
	for _, tc := range []struct {
		name, expr string
		want       []string
	}{
		{"after the paren", "( /* keep */ a )", []string{"/* keep */"}},
		{"before the paren", "/* out */ ( a )", []string{"/* out */"}},
		{"both sides", "/* out */ ( /* in */ a )", []string{"/* out */", "/* in */"}},
		{"nested parens", "( /* one */ ( /* two */ a ) )", []string{"/* one */", "/* two */"}},
		{"line comment", "( // note\n a )", []string{"// note\n"}},
		{"literal operand", "( /* keep */ 1 )", []string{"/* keep */"}},
		{"no trivia", "( a )", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package P { attribute x = " + tc.expr + "; attribute a; }"
			p := New(source.New("t.sysml", []byte(src)))
			root := p.ParseFile()
			if len(p.Diagnostics) > 0 {
				t.Fatalf("unexpected diagnostics: %v", p.Diagnostics)
			}
			pkg := root.Members[0].(*ast.Membership).Member.(*ast.Package)
			value := pkg.Members[0].(*ast.Membership).Member.(*ast.Usage).Value
			var got []string
			for _, tr := range value.LeadingTrivia() {
				got = append(got, src[tr.Span.Offset:tr.Span.End()])
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("leading trivia of %T = %q, want %q", value, got, tc.want)
			}
		})
	}
}
