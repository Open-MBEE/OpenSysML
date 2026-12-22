package codegen_test

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	"github.com/Open-MBEE/OpenSysML/internal/translate/codegen"
)

// Vary the winner, operand order and projection independently of the size
// budget. A rounded product may cross an integer or half-integer boundary.
func TestCompiledExtremumBudget(t *testing.T) {
	var src strings.Builder
	src.WriteString("package Compiled { private import ScalarValues::*; private import RealFunctions::*;\n")
	type budgetExpr struct{ result, expr string }
	exprs := []budgetExpr{
		// At x = 2 the product and the selected decimal compare equal in
		// binary64. The minimum rounds to 0 and the maximum must round to 1.
		{"Integer", "round(NumericalFunctions::max(x * 0.25, if x <= 0 ? 0.5 else 0.49999999999999999))"},
		{"Integer", "round(NumericalFunctions::max(x * 0.25, if x >= 0 ? 0.5 else 0.3))"},
		{"Integer", "floor(-NumericalFunctions::max(x * 0.75, if x > 0 ? 0.99999999999999999 else 0.5))"},
		{"Boolean", "NumericalFunctions::min(x * 4.0, if x > 0 ? (4294967296.0 * 4294967296.0) else 0.3) > 2.5"},
		{"Boolean", "NumericalFunctions::min(x * 4.0, if x > 0 ? ((4294967296.0 * 4294967296.0) / 4294967296.0) else 0.3) > 2.5"},
		{"Integer", "floor(NumericalFunctions::min(x * 0.25, if x > 0 ? 0.99999999999999999 else 0.5))"},
		{"Integer", "floor(NumericalFunctions::min(if x > 0 ? 0.99999999999999999 else 0.5, x * 0.25))"},
		{"Integer", "round(NumericalFunctions::min(if x <= 0 ? 0.5 else 0.49999999999999999, x * 0.25))"},
		{"Integer", "round(NumericalFunctions::min(x * 0.25, if x <= 0 ? 0.5 else 0.49999999999999999))"},
		{"Boolean", "NumericalFunctions::max(x * 4.0, 0.3) > (0.00000095367431640625 / 0.00000095367431640625)"},
		{"Boolean", "(0.00000095367431640625 / 0.00000095367431640625) < NumericalFunctions::max(x * 4.0, 0.3)"},
		{"Integer", "floor(NumericalFunctions::max(x * 4.0, 0.3) * (0.00000095367431640625 / 0.00000095367431640625))"},
		{"Integer", "floor((0.00000095367431640625 / 0.00000095367431640625) * NumericalFunctions::max(x * 4.0, 0.3))"},
		{"Boolean", "NumericalFunctions::max(x * 4.0, 0.3) > 4.1"},
		{"Boolean", "NumericalFunctions::max(x * 4.0, 0.3) > 2.5"},
		{"Boolean", "4.1 < NumericalFunctions::max(x * 4.0, 0.3)"},
		{"Integer", "floor(NumericalFunctions::max(x * 4.0, 0.3) * 2.0)"},
		{"String", "RealFunctions::ToString(NumericalFunctions::max(x * 4.0, 0.3))"},
		{"Integer", "floor(-NumericalFunctions::max(x * 4.0, 0.3))"},
		{"Integer", "floor(NumericalFunctions::max(x * 4.0, 0.3) + 1.0)"},
		{"Integer", "floor(NumericalFunctions::max(0.000000000000000055511151231257827021181583404541015625 * (x % 0), 0.3))"},
		{"Integer", "floor(NumericalFunctions::max((x % 0) * 0.000000000000000055511151231257827021181583404541015625, 0.3))"},
		{"Integer", "floor(NumericalFunctions::min(x * 0.25, if x >= 0 ? 0.99999999999999999 else -0.1))"},
		{"Integer", "round(-(NumericalFunctions::max(x * 0.25, 0.49999999999999999)))"},
		{"Integer", "floor(NumericalFunctions::max(x * 0.25, 0.99999999999999999))"},
		{"Integer", "round(NumericalFunctions::max(0.49999999999999999, 0.25 * x))"},
		{"Integer", "floor(NumericalFunctions::min(-1.00000000000000001, x * 0.75))"},
		{"Integer", "round(NumericalFunctions::min(0.75 * x, 1.49999999999999999))"},
		{"Integer", "floor(NumericalFunctions::max(x, 0.3) - 0.000000000000000055511151231257827021181583404541015625 + 0.000000000000000055511151231257827021181583404541015625)"},
		{"String", "BaseFunctions::ToString(NumericalFunctions::max(x * 0.25, 0.1))"},
		{"String", "RealFunctions::ToString(NumericalFunctions::min(0.1, 0.75 * x))"},
		{"Integer", "floor(NumericalFunctions::max(x * 0.75, 0.1))"},
		{"Integer", "round(NumericalFunctions::min(0.1, x * 0.75))"},
		{"Integer", "floor(NumericalFunctions::max(x * 4.0, 0.3))"},
		{"Integer", "floor(NumericalFunctions::min(x * 0.125, 0.1))"},
	}
	// Each of these source alternatives becomes two winner branches.
	// Cross the expansion limit in both argument orders.
	for _, leaves := range []int{8, 9, 16} {
		bound := "0.49999999999999999"
		for j := leaves - 1; j > 0; j-- {
			bound = fmt.Sprintf("if x < %d ? %d.5 else %s", j, j-1, bound)
		}
		for _, operands := range []string{bound + ", x * 0.25", "x * 0.25, " + bound} {
			exprs = append(exprs, budgetExpr{"Integer", "round(NumericalFunctions::min(" + operands + "))"})
		}
	}
	for i, tc := range exprs {
		fmt.Fprintf(&src, "calc def ExtBudget%d { in x : Integer; return : %s = %s; }\n", i, tc.result, tc.expr)
	}
	s := repl.NewSession()
	src.WriteString("calc def CompareScale { in x : Integer; return : Boolean = NumericalFunctions::max(x * 4.0, 0.3) > 0.0000000000000000001; }")
	src.WriteString("calc def CheckedRight { in x : Integer; return : Boolean = NumericalFunctions::max(x * 4.0, 0.3) > 0.00000095367431640625; }")
	src.WriteString("calc def CheckedLeft { in x : Integer; return : Boolean = 0.00000095367431640625 < NumericalFunctions::max(x * 4.0, 0.3); }")
	s.Submit(src.String() + "}")
	for _, target := range []codegen.Target{codegen.TargetC, codegen.TargetGo} {
		t.Run(string(target), func(t *testing.T) {
			for _, name := range []string{"CompareScale", "CheckedRight", "CheckedLeft"} {
				if _, err := compileCalc(s, "Compiled::"+name, target); err == nil {
					t.Errorf("%s dropped the decimal size check", name)
				}
			}
			for i, e := range exprs {
				name := fmt.Sprintf("ExtBudget%d", i)
				t.Run(name, func(t *testing.T) {
					exe, _ := fixtureCalc(t, s, name, target)
					for _, x := range []string{"-3", "0", "1", "2", "3", "7", "8", "15", "9007199254740989", "9007199254740991", "-9007199254740991", "2305843009213693952", "-2305843009213693952", new(big.Int).Lsh(big.NewInt(1), 256).String()} {
						for _, bits := range []int64{64, 67, 1024} {
							if bits < 257 && len(x) > 21 {
								continue
							}
							b := runtime.DefaultBudgets()
							b.MaxIntegerBits = bits
							if err := s.SetBudgets(b); err != nil {
								t.Fatal(err)
							}
							t.Setenv(runtime.MaxIntegerBitsEnvVar, strconv.FormatInt(bits, 10))
							c := compiledCase{name, []string{x}}
							w, we := interpreted(t, s, c)
							g, ge := compiledRun(t, exe, c)
							if w != g || we != ge {
								t.Errorf("%s x=%s budget=%d: got (%q,%q), want (%q,%q)", e.expr, x, bits, g, ge, w, we)
							}
						}
					}
				})
			}
		})
	}
}

// An executable must not defer unsupported arithmetic to the input that
// selects the scaled winner. Exercise both positions of that winner.
func TestScaledExtremumRefusal(t *testing.T) {
	var src strings.Builder
	src.WriteString("package Compiled { private import ScalarValues::*; private import RealFunctions::*;\n")
	var names []string
	for _, op := range []string{"min", "max"} {
		for _, tc := range []struct{ scale, expr, result string }{
			{"0.25", "%s > 2.5", "Boolean"},
			{"0.25", "2.5 < %s", "Boolean"},
			{"0.25", "%s == 1.75", "Boolean"},
			{"0.25", "%s + 0.5", "Real"},
			{"0.25", "%s * 2.0", "Real"},
			{"0.25", "floor(%s + 1.0)", "Integer"},
			{"4.0", "%s + 0.5", "Real"},
			{"4.0", "0.5 + %s", "Real"},
			{"4.0", "%s * 0.25", "Real"},
		} {
			name := fmt.Sprintf("ScaledRefusal%d", len(names))
			names = append(names, name)
			winner := fmt.Sprintf("NumericalFunctions::%s(x * %s, 0.3)", op, tc.scale)
			fmt.Fprintf(&src, "calc def %s { in x : Integer; return : %s = %s; }\n", name, tc.result, fmt.Sprintf(tc.expr, winner))
		}
	}
	s := repl.NewSession()
	s.Submit(src.String() + "}")
	for _, name := range names {
		if _, failure := interpreted(t, s, compiledCase{name, []string{"7"}}); failure != "" {
			t.Fatalf("%s: %s", name, failure)
		}
		for _, target := range []codegen.Target{codegen.TargetC, codegen.TargetGo} {
			if _, err := compileCalc(s, "Compiled::"+name, target); !errors.Is(err, codegen.ErrUnsupported) {
				t.Errorf("%s %s: expected compile-time refusal, got %v", target, name, err)
			}
		}
	}
}
