package codegen

import (
	"math"
	"math/big"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

func TestBinary64AgainstRational(t *testing.T) {
	fc := new(funcCompiler)
	for _, r := range []*big.Rat{big.NewRat(1, 3), big.NewRat(1, 10), big.NewRat(-1, 3), big.NewRat(1, 2)} {
		d, _ := r.Float64()
		for _, x := range []float64{math.Nextafter(d, math.Inf(-1)), d, math.Nextafter(d, math.Inf(1))} {
			for _, op := range []ast.OperatorKind{ast.OpEq, ast.OpNeq, ast.OpLt, ast.OpLe, ast.OpGt, ast.OpGe} {
				want := compares(op, new(big.Rat).SetFloat64(x).Cmp(r))
				var got bool
				switch e := fc.againstRational(op, RealLit{Value: x}, 0, r).(type) {
				case BoolLit:
					got = e.Value
				case Binary:
					got = compares(e.Op, new(big.Rat).SetFloat64(x).Cmp(new(big.Rat).SetFloat64(e.R.(RealLit).Value)))
				default:
					t.Fatalf("unexpected comparison %T", e)
				}
				if got != want {
					t.Errorf("%v %v %s = %v, want %v", x, op, r, got, want)
				}
			}
		}
	}
}
