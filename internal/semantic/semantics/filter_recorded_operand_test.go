package semantics

import (
	"errors"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A feature read from a recorded library has no declaration to inspect, and is a feature
// all the same: `x @ T` judges it as it judges a parsed one.
func TestFilterJudgesARecordedOperandAsAParsedOne(t *testing.T) {
	const src = `package Lib {
		metadata def Safety;
		part q;
		part def D;
		part candidate { @Safety; }
	}`
	for _, tc := range []struct {
		condition string
		want      bool
		err       error
	}{
		{"Lib::q @ Lib::Safety", false, nil},
		{"Lib::q @@ SysML::PartUsage", true, nil},
		{"Lib::D @ Lib::Safety", false, ErrFilterUnevaluable},
	} {
		for i, fixture := range reflectiveFixtures(t, "recorded-operand.sysml", source.KindSysML, src) {
			p := parser.New(source.New("<condition>", []byte(tc.condition)))
			op, ok := p.ParseExpression().(*ast.OperatorExpr)
			if !ok || len(p.Diagnostics) != 0 {
				t.Fatalf("failed to parse %q: %v", tc.condition, p.Diagnostics)
			}
			filter := symbols.ElementFilter{Expr: op, Scope: fixture.root, Span: op.Span()}
			kept, err := fixture.model.EvalElementFilter(filter, relFixtureSymbol(t, fixture, "candidate"))
			if kept != tc.want || !errors.Is(err, tc.err) {
				t.Errorf("fixture %d (0 parsed, 1 recorded): %q = %v, %v; want %v, %v", i, tc.condition, kept, err, tc.want, tc.err)
			}
		}
	}
}

// A recorded feature that states its featuring type is no more evaluable than a parsed one.
func TestFilterRefusesARecordedOperandFeaturedByAType(t *testing.T) {
	const src = `package Lib {
		metaclass Safety;
		classifier T;
		feature q featured by T;
		feature candidate { @Safety; }
	}`
	for i, fixture := range reflectiveFixtures(t, "recorded-featured.kerml", source.KindKerML, src) {
		p := parser.New(source.New("<condition>", []byte("Lib::q @ Lib::Safety")))
		op, ok := p.ParseExpression().(*ast.OperatorExpr)
		if !ok || len(p.Diagnostics) != 0 {
			t.Fatalf("failed to parse the condition: %v", p.Diagnostics)
		}
		filter := symbols.ElementFilter{Expr: op, Scope: fixture.root, Span: op.Span()}
		if _, err := fixture.model.EvalElementFilter(filter, relFixtureSymbol(t, fixture, "candidate")); !errors.Is(err, ErrFilterUnevaluable) {
			t.Errorf("fixture %d (0 parsed, 1 recorded): err = %v; want %v", i, err, ErrFilterUnevaluable)
		}
	}
}
