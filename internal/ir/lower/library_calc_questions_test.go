package lower

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// TestExprEntryUnitProductAndText pins what a quantity's bracket asks of its unit record: the
// unit as written, and the product the semantic layer reads from the syntax it was lowered from.
func TestExprEntryUnitProductAndText(t *testing.T) {
	_, scope, resolver := exprFixture(t)
	model := semantics.NewModel(resolver)
	for _, tc := range []struct{ src, text, failure string }{
		{"x", "x", ""},
		{"x / y", "x/y", ""},
		{"x * y ** 2", "x*y**2", ""},
		{"2", "2", "not a measurement unit expression: the number 2"},
		{"(1, 2)", "", "not a measurement unit expression: a sequence"},
	} {
		p := parser.New(source.New("<unit>", []byte(tc.src)))
		written := p.ParseExpression()
		if written == nil || len(p.Diagnostics) > 0 {
			t.Fatalf("parse %q: %v", tc.src, p.Diagnostics)
		}
		table, id := LowerExpr(written, scope, resolver)
		entry := table.Entry(id)
		if got := entry.UnitText(); got != tc.text {
			t.Errorf("%q: UnitText = %q, want %q", tc.src, got, tc.text)
		}
		product, err := entry.UnitProduct(model, scope)
		want, wantErr := model.UnitProductOfExpr(scope, written)
		if !reflect.DeepEqual(product, want) || (err == nil) != (wantErr == nil) {
			t.Errorf("%q: UnitProduct = %v, %v; the semantic layer answers %v, %v", tc.src, product, err, want, wantErr)
		}
		if tc.failure == "" {
			if err != nil {
				t.Errorf("%q: UnitProduct failed: %v", tc.src, err)
			}
			continue
		}
		if !errors.Is(err, semantics.ErrUnitExpr) || err.Error() != tc.failure {
			t.Errorf("%q: UnitProduct error = %v, want %q", tc.src, err, tc.failure)
		}
	}
	var none *ExprEntry
	if none.UnitText() != "" {
		t.Errorf("nil entry: UnitText = %q", none.UnitText())
	}
	if _, err := none.UnitProduct(model, scope); !errors.Is(err, semantics.ErrUnitExpr) {
		t.Errorf("nil entry: UnitProduct error = %v, want a unit expression error", err)
	}
}
