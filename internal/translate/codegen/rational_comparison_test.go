package codegen

import (
	"math"
	"math/big"
	"strings"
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

// A constant Real carries its exact value beside its binary64 only where the
// two differ, so a comparison against 1.0 or 0.5 stays on the binary64 path.
func TestBoundSourceOnlyWhereBinary64Rounds(t *testing.T) {
	for _, c := range []struct {
		lit  *big.Rat
		want string
	}{
		{big.NewRat(1, 1), ""},
		{big.NewRat(1, 2), ""},
		{big.NewRat(-3, 8), ""},
		{new(big.Rat), ""},
		{big.NewRat(1, 10), "1/10"},
		{big.NewRat(-1, 3), "-1/3"},
		{new(big.Rat).SetInt(new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 53), big.NewInt(1))), "9007199254740993"},
		{new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(400), nil)), "1" + strings.Repeat("0", 400)},
	} {
		value, _ := c.lit.Float64()
		got, ok := boundSource(RealLit{Value: value, Rat: c.lit})
		if got != c.want || ok != (c.want != "") {
			t.Errorf("boundSource(%s) = %q, %v, want %q", c.lit.RatString(), got, ok, c.want)
		}
	}
	if _, ok := boundSource(RealLit{Value: 0.1}); ok {
		t.Error("a computed Real has no exact source")
	}
}
