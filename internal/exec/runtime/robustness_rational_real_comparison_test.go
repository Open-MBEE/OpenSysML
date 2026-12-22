package runtime

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// TestRuntimeRobustnessRationalRealComparison checks nonfinite operands,
// set membership and binary64 accumulation under a limited budget.
func TestRuntimeRobustnessRationalRealComparison(t *testing.T) {
	t.Run("against_nan", testRationalAgainstNaN)
	t.Run("against_the_infinities", testRationalAgainstTheInfinities)
	t.Run("beyond_the_binary64_range", testRationalBeyondTheBinary64Range)
	t.Run("set_membership", testRationalRealSetMembership)
	t.Run("real_accumulation_under_a_lowered_budget", testRealAccumulationUnderALoweredBudget)
}

const rationalRealComparisonSrc = `
	package test {
		private import ScalarValues::*;
		calc tenth { in r; return : Boolean[6] ordered nonunique = (0.1 == r, 0.1 != r, 0.1 < r, 0.1 <= r, 0.1 > r, 0.1 >= r); }
		calc huge { in r; return : Boolean[6] ordered nonunique = (1.0e400 == r, 1.0e400 != r, 1.0e400 < r, 1.0e400 <= r, 1.0e400 > r, 1.0e400 >= r); }
		calc tiny { in r; return : Boolean[6] ordered nonunique = (-1.0e400 == r, -1.0e400 != r, -1.0e400 < r, -1.0e400 <= r, -1.0e400 > r, -1.0e400 >= r); }
	}
`

// compareRationalWithReal invokes the named calc of rationalRealComparisonSrc on r
// and returns its six comparisons: ==, !=, <, <=, >, >=.
func compareRationalWithReal(t *testing.T, calc string, r float64) [6]bool {
	t.Helper()
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, rationalRealComparisonSrc))
	root := idx.DocumentRoot("<test>")
	sym := findSymbolByName(root, calc, ast.DefCalc)
	if sym == nil {
		t.Fatalf("%s calc not found", calc)
	}
	got, err := ctx.InvokeCalc(sym, []Value{realConst(r)}, root)
	if err != nil {
		t.Fatalf("%s(%v): %v", calc, r, err)
	}
	elements := elementsOf(got)
	if len(elements) != 6 {
		t.Fatalf("%s(%v) = %s; want six Booleans", calc, r, FormatValue(got))
	}
	var out [6]bool
	for i, e := range elements {
		if e.Kind != ValConst || e.Const.Kind != semantics.ValBool {
			t.Fatalf("%s(%v)[%d] = %s; want a Boolean", calc, r, i, FormatValue(e))
		}
		out[i] = e.Const.Bool
	}
	return out
}

// A Real feature admits no NaN, but an untyped parameter holds one: a Rational
// meets it as a Real does, unequal and neither above nor below it.
func testRationalAgainstNaN(t *testing.T) {
	for _, calc := range []string{"tenth", "huge", "tiny"} {
		if got, want := compareRationalWithReal(t, calc, math.NaN()), [6]bool{false, true, false, false, false, false}; got != want {
			t.Errorf("%s against NaN = %v; want %v", calc, got, want)
		}
	}
}

// A finite Rational lies strictly between the infinities.
func testRationalAgainstTheInfinities(t *testing.T) {
	if got, want := compareRationalWithReal(t, "tenth", math.Inf(1)), [6]bool{false, true, true, true, false, false}; got != want {
		t.Errorf("0.1 against +Inf = %v; want %v", got, want)
	}
	if got, want := compareRationalWithReal(t, "tenth", math.Inf(-1)), [6]bool{false, true, false, false, true, true}; got != want {
		t.Errorf("0.1 against -Inf = %v; want %v", got, want)
	}
}

// Even a Rational beyond the binary64 range remains finite.
func testRationalBeyondTheBinary64Range(t *testing.T) {
	cases := []struct {
		calc string
		r    float64
		want [6]bool
	}{
		{"huge", math.MaxFloat64, [6]bool{false, true, false, false, true, true}},
		{"huge", math.Inf(1), [6]bool{false, true, true, true, false, false}},
		{"huge", math.Inf(-1), [6]bool{false, true, false, false, true, true}},
		{"tiny", -math.MaxFloat64, [6]bool{false, true, true, true, false, false}},
		{"tiny", math.Inf(-1), [6]bool{false, true, false, false, true, true}},
	}
	for _, c := range cases {
		if got := compareRationalWithReal(t, c.calc, c.r); got != c.want {
			t.Errorf("%s against %v = %v; want %v", c.calc, c.r, got, c.want)
		}
	}
}

// A bound Real denotes its source fraction. A computed Real denotes the
// exact binary fraction it holds, even when both have the same bits.
func testRationalRealSetMembership(t *testing.T) {
	third := rationalConst(t, 1, 3)
	nearest := rationalConst(t, 6004799503160661, 18014398509481984)
	tenth := rationalConst(t, 1, 10)
	s := NewSet()
	s.Add(tenth)
	bound, err := semantics.RealOf(tenth.Const)
	if err != nil {
		t.Fatal(err)
	}
	s.Add(ConstValue(bound.Pack().Unpack()))
	if s.Size() != 1 || !s.Contains(ConstValue(bound)) || !s.Contains(tenth) {
		t.Error("a Real bound to 1/10 must share its member")
	}
	s.Add(realConst(0.1))
	if s.Size() != 2 || !s.Contains(realConst(0.1)) || !s.Contains(tenth) {
		t.Error("the binary64 approximation and exact 1/10 must remain distinct")
	}
	s = NewSet()
	s.Add(third)
	s.Add(nearest)
	if s.Size() != 2 {
		t.Errorf("{1/3, %s} has %d members; want two", FormatValue(nearest), s.Size())
	}
	if !s.Contains(realConst(1.0 / 3.0)) {
		t.Error("a computed Real 1/3 must match its exact binary fraction")
	}
}

// A Real feature holds each step's sum as a double, so ten thousand steps of
// an exact 0.01 stay fast under the smallest budget and never reach it.
func testRealAccumulationUnderALoweredBudget(t *testing.T) {
	src := `
		package test {
			private import ScalarValues::*;
			action accumulate {
				out attribute total : Real = 0.0;
				first start;
				then action sum {
					for i in 1..10000 {
						assign total := total + 0.01;
					}
				}
				then done;
			}
		}
	`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	budgets := DefaultBudgets()
	budgets.MaxIntegerBits = MinMaxIntegerBits
	if err := ctx.SetBudgets(budgets); err != nil {
		t.Fatal(err)
	}
	sym := findSymbolByName(idx.DocumentRoot("<test>"), "accumulate", ast.DefAction)
	if sym == nil {
		t.Fatal("accumulate action not found")
	}
	start := time.Now()
	out, err := ctx.ExecuteAction(sym)
	if errors.Is(err, semantics.ErrRationalSizeLimit) {
		t.Fatalf("a Real accumulation reached the Rational size budget: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	total := out["total"]
	if total.Kind != ValConst || total.Const.Kind != semantics.ValReal {
		t.Fatalf("total = %s; want a Real", FormatValue(total))
	}
	if math.Abs(total.Const.Real-100) > 1e-9 || total.Const.Real == 100 {
		t.Errorf("total = %v; want the binary64 sum near 100", total.Const.Real)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("ten thousand Real steps took %v", elapsed)
	}
}

func rationalConst(t *testing.T, num, den int64) Value {
	t.Helper()
	r, ok := semantics.FracValue(num, den)
	if !ok {
		t.Fatalf("%d/%d is not a Rational", num, den)
	}
	return Value{Kind: ValConst, Const: r}
}

func TestSetMixedNumericIdentity(t *testing.T) {
	ctx, idx := libraryModelContext(t, `package test {
		private import ScalarValues::*;
		private import Collections::*;
		private import SequenceFunctions::*;
		attribute a = 1 / 3;
		attribute b = (1.0 ** 0.5) / 3.0;
		attribute c = 0.3333333333333333;
		attribute r : Real = a;
		attribute t : Real = c;
		calc id { in n : Real; return : Real = n; }
		attribute copy : Set { :>> elements = (id(r)); }
		attribute x : Set { :>> elements = (a); }
		attribute y : Set { :>> elements = (b); }
		attribute bound : Set { :>> elements = (r); }
		attribute both : Set { :>> elements = (r,t); }
		attribute left : Set { :>> elements = (a,b,c); }
		attribute right : Set { :>> elements = (b,a,c); }
	}`)
	pkg, ok := idx.DocumentRoot("<test>").LookupLocal("test")
	if !ok {
		t.Fatal("package test not found")
	}
	for _, expr := range []string{
		"r == a and t == c and r != t",
		"c < b and b < a and a != c",
		"RealFunctions::re(r) == a and -(-r) == a",
		"RealFunctions::ToRational(r) == a",
		"RationalFunctions::rat(RationalFunctions::numer(r), RationalFunctions::denom(r)) == a",
		"RationalFunctions::'=='(a,r) and not RealFunctions::'=='(a,c)",
		"RealFunctions::'>'(r,t) and RealFunctions::'>'(9007199254740993,9007199254740992)",
		"bound.elements == x.elements",
		"copy.elements == x.elements",
		"bound.elements->includes(a) and not bound.elements->includes(c)",
		"both.elements->size() == 2",
		"x.elements != y.elements",
		"not y.elements->includes(c)",
		"left.elements == right.elements",
		"left.elements->size() == 3",
	} {
		if got := mustEvalIn(t, ctx, pkg.Scope, expr); got.Kind != ValConst || got.Const.Kind != semantics.ValBool || !got.Const.Bool {
			t.Errorf("%s = %s, want true", expr, FormatValue(got))
		}
	}
}
