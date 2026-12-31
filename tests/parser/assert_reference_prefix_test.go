package parser_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A typed asserted reference keeps every usage prefix written ahead of `assert`
// (SysML v2 8.2.2.20.2, AssertConstraintUsage's OccurrenceUsagePrefix).
func TestAssertedReferenceKeepsUsagePrefixes(t *testing.T) {
	for _, tc := range []struct {
		prefix string
		set    func(*ast.Usage) bool
	}{
		{"derived", func(u *ast.Usage) bool { return u.IsDerived }},
		{"constant", func(u *ast.Usage) bool { return u.IsConstant }},
		{"variation", func(u *ast.Usage) bool { return u.IsVariation }},
		{"individual", func(u *ast.Usage) bool { return u.IsIndividual }},
		{"snapshot", func(u *ast.Usage) bool { return u.Portion == ast.PortionSnapshot }},
		{"timeslice", func(u *ast.Usage) bool { return u.Portion == ast.PortionTimeslice }},
		{"ordered", func(u *ast.Usage) bool { return u.IsOrdered }},
		{"nonunique", func(u *ast.Usage) bool { return u.IsNonunique }},
	} {
		t.Run(tc.prefix, func(t *testing.T) {
			src := "package P { constraint def C; constraint c : C; part def D { " + tc.prefix + " assert c : C; } }"
			p := parser.New(source.New("prefix.sysml", []byte(src)))
			file := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("diagnostics = %v, want none", p.Diagnostics)
			}
			var asserted *ast.Usage
			ast.Inspect(file, func(n ast.Node) bool {
				if u, ok := n.(*ast.Usage); ok && u.Keyword == "assert" {
					asserted = u
				}
				return true
			})
			switch {
			case asserted == nil:
				t.Fatal("no asserted usage parsed")
			case len(asserted.Relationships) != 2 || asserted.Relationships[0].Kind != ast.RelReferences:
				t.Fatalf("asserted usage has %d relationships, want a reference typed by C", len(asserted.Relationships))
			case !tc.set(asserted):
				t.Errorf("`%s` is not recorded on the asserted reference", tc.prefix)
			}
		})
	}
}
