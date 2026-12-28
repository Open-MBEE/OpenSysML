package ast

import (
	"strings"
	"testing"
)

func TestDumpLiteral(t *testing.T) {
	got := Dump(&LiteralInteger{Value: "42"})
	want := `(LiteralInteger value="42")`
	if strings.TrimSpace(got) != want {
		t.Fatalf("Dump = %q, want %q", got, want)
	}
}

func TestDumpOperatorExprNested(t *testing.T) {
	e := &OperatorExpr{
		Operator: OpAdd,
		Operands: []Node{
			&LiteralInteger{Value: "1"},
			&OperatorExpr{Operator: OpMul, Operands: []Node{
				&LiteralInteger{Value: "2"},
				&LiteralInteger{Value: "3"},
			}},
		},
	}
	want := strings.Join([]string{
		`(OperatorExpr operator="+"`,
		`  (LiteralInteger value="1")`,
		`  (OperatorExpr operator="*"`,
		`    (LiteralInteger value="2")`,
		`    (LiteralInteger value="3")))`,
	}, "\n")
	if got := strings.TrimSpace(Dump(e)); got != want {
		t.Fatalf("Dump =\n%s\nwant\n%s", got, want)
	}
}

func TestDumpQualifiedName(t *testing.T) {
	qn := &QualifiedName{Parts: []NameSegment{{Text: "A"}, {Text: "B"}}}
	got := strings.TrimSpace(Dump(&FeatureReference{Name: qn}))
	want := `(FeatureReference name="A::B")`
	if got != want {
		t.Fatalf("Dump = %q, want %q", got, want)
	}
}

// Two definitions that differ in one field the parser sets must not dump alike,
// or a golden AST cannot tell them apart.
func TestDumpDefinitionShowsEveryDeclarationField(t *testing.T) {
	base := func() *Definition {
		return &Definition{Kind: DefPart, Keyword: "part", HasDefKeyword: true, Ident: Identification{Name: "D"}}
	}
	plain := Dump(base())
	if want := `(Definition kind="part" abstract=false variation=false name="D")`; plain != want {
		t.Fatalf("Dump = %q, want %q", plain, want)
	}
	for _, tc := range []struct {
		name string
		set  func(*Definition)
		want string
	}{
		{"visibility", func(d *Definition) { d.Visibility = VisibilityPrivate }, ` visibility="private"`},
		{"constant", func(d *Definition) { d.IsConstant = true }, ` constant=true`},
		{"event", func(d *Definition) { d.IsEvent = true }, ` event=true`},
		{"no def keyword", func(d *Definition) { d.HasDefKeyword = false }, ` def=false`},
		{"keyword", func(d *Definition) { d.Keyword = "block" }, ` keyword="block"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := base()
			tc.set(d)
			got := Dump(d)
			if got == plain {
				t.Fatalf("Dump does not show the field: %q", got)
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("Dump = %q, want it to hold %q", got, tc.want)
			}
		})
	}
}
