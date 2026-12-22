package codegen_test

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	"github.com/Open-MBEE/OpenSysML/internal/translate/codegen"
)

func TestCompiledCondExtremumOperands(t *testing.T) {
	s := repl.NewSession()
	s.Submit(`package Compiled {
		private import ScalarValues::*;
		private import RealFunctions::*;

		calc def FloorMaxCondHalf { in x : Integer; return : Integer = floor(NumericalFunctions::max(if x > 0 ? (x % 100) * 0.5 else 0.3, 0.1)); }
		calc def FloorMaxRevCondHalf { in x : Integer; return : Integer = floor(NumericalFunctions::max(0.1, if x > 0 ? (x % 100) * 0.5 else 0.3)); }
		calc def FloorMinCondHalf { in x : Integer; return : Integer = floor(NumericalFunctions::min(if x > 0 ? (x % 100) * 0.5 else 0.3, 0.1)); }
		calc def FloorMinRevCondHalf { in x : Integer; return : Integer = floor(NumericalFunctions::min(0.1, if x > 0 ? (x % 100) * 0.5 else 0.3)); }
		calc def RoundMaxCondHalf { in x : Integer; return : Integer = round(NumericalFunctions::max(if x > 0 ? (x % 100) * 0.5 else 0.3, 0.1)); }
		calc def RoundMinRevCondHalf { in x : Integer; return : Integer = round(NumericalFunctions::min(0.1, if x > 0 ? (x % 100) * 0.5 else 0.3)); }
		calc def TextMaxCondHalf { in x : Integer; return : String = BaseFunctions::ToString(NumericalFunctions::max(if x > 0 ? (x % 100) * 0.5 else 0.3, 0.1)); }
		calc def RealTextMinRevCondHalf { in x : Integer; return : String = RealFunctions::ToString(NumericalFunctions::min(0.1, if x > 0 ? (x % 100) * 0.5 else 0.3)); }

		calc def FloorMaxNegCondHalf { in x : Integer; return : Integer = floor(NumericalFunctions::max(if x < 0 ? (x % 100) * 0.5 else -0.3, -0.1)); }
		calc def RoundMinNegCondHalf { in x : Integer; return : Integer = round(NumericalFunctions::min(-0.1, if x < 0 ? (x % 100) * 0.5 else -0.3)); }

		calc def TextMaxRealCond { in x : Real; return : String = BaseFunctions::ToString(NumericalFunctions::max(if x > 0.0 ? x else 0.0, 0.3)); }
		calc def TextMaxRevRealCond { in x : Real; return : String = BaseFunctions::ToString(NumericalFunctions::max(0.3, if x > 0.0 ? x else 0.0)); }
		calc def TextMinRealCond { in x : Real; return : String = BaseFunctions::ToString(NumericalFunctions::min(if x > 0.0 ? x else 0.0, 0.3)); }
		calc def FloorMaxRealCond { in x : Real; return : Integer = floor(NumericalFunctions::max(if x > 0.0 ? x else 0.0, 0.3)); }
		calc def RoundMinRevRealCond { in x : Real; return : Integer = round(NumericalFunctions::min(0.3, if x > 0.0 ? x else 0.0)); }

		calc def FloorNestedMaxCond { in x : Integer; return : Integer = floor(NumericalFunctions::max(if x > 0 ? (if x > 2 ? (x % 100) * 0.5 else 0.7) else 0.3, 0.1)); }
		calc def RoundTwoCondMax { in x : Integer; return : Integer = round(NumericalFunctions::max(if x > 0 ? (x % 100) * 0.5 else 0.3, if x > 1 ? 0.1 else 0.9)); }
		calc def TextNestedRealCond { in x : Real; return : String = BaseFunctions::ToString(NumericalFunctions::max(if x > 1.0 ? (if x > 2.0 ? x else 0.5) else 0.0, 0.3)); }

		calc def FloorMaxSubTinyTwice { in x : Integer; return : Integer = floor(NumericalFunctions::max(x, 0.3) - 0.000000000000000055511151231257827021181583404541015625 - 0.000000000000000055511151231257827021181583404541015625); }
		calc def RoundMaxSubTinyTwice { in x : Integer; return : Integer = round(NumericalFunctions::max(x, 0.3) - 0.000000000000000055511151231257827021181583404541015625 - 0.000000000000000055511151231257827021181583404541015625); }
		calc def CondFloorMaxSubTinyTwice { in x : Integer; return : Integer = floor(if x > 0 ? NumericalFunctions::max(x, 0.3) - 0.000000000000000055511151231257827021181583404541015625 - 0.000000000000000055511151231257827021181583404541015625 else 0.3); }
		calc def FloorMaxSubTinyThrice { in x : Integer; return : Integer = floor(NumericalFunctions::max(x, 0.3) - 0.000000000000000055511151231257827021181583404541015625 - 0.000000000000000055511151231257827021181583404541015625 - 0.000000000000000055511151231257827021181583404541015625); }
		calc def TextMaxHalfAt53 { in x : Integer; return : String = RealFunctions::ToString(NumericalFunctions::max(x * 0.5, 0.1)); }
		calc def ScaleByPow2Eq { in x : Integer; return : Boolean = (x * 18014398509481984.0) == 162259276829213363391578010288128.0; }
		calc def TextMaxTinyPow2 { in x : Integer; return : String = RealFunctions::ToString(NumericalFunctions::max((x % 100) * 0.000000000000000055511151231257827021181583404541015625, 0.0000000000000000001)); }
		calc def TextMaxQuarter { in x : Integer; return : String = RealFunctions::ToString(NumericalFunctions::max(x * 0.25, 0.1)); }
		calc def BaseTextMinRevQuarter { in x : Integer; return : String = BaseFunctions::ToString(NumericalFunctions::min(0.1, x * 0.25)); }
		calc def MaxQuarter { in x : Integer; return : Real = NumericalFunctions::max(x * 0.25, 0.3); }
		calc def MaxEighth { in x : Integer; return : Real = NumericalFunctions::max(x * 0.125, 0.3); }
		calc def MaxNegQuarter { in x : Integer; return : Real = NumericalFunctions::max(x * -0.25, 0.3); }
		calc def MaxDouble { in x : Integer; return : Real = NumericalFunctions::max(x * 2.0, 0.3); }
		calc def MaxQuad { in x : Integer; return : Real = NumericalFunctions::max(x * 4.0, 0.3); }
		calc def MaxZero { in x : Integer; return : Real = NumericalFunctions::max(x * 0.0, 0.3); }
		calc def MaxThreeQuarters { in x : Integer; return : Real = NumericalFunctions::max(x * 0.75, 0.3); }
		calc def FloorMaxLargeInt { in x : Integer; return : Integer = floor(NumericalFunctions::max(x, 0.3)); }
		calc def RoundMaxLargeInt { in x : Integer; return : Integer = round(NumericalFunctions::max(x, 0.3)); }
		calc def FloorMaxCancelQuarter { in x : Integer; return : Integer = floor(NumericalFunctions::max(x, 0.3) + 0.75 - 0.75); }
		calc def FloorMaxCancelTiny { in x : Integer; return : Integer = floor(NumericalFunctions::max(x, 0.3) - 0.000000000000000055511151231257827021181583404541015625 + 0.000000000000000055511151231257827021181583404541015625); }
		calc def TextMaxCancelTiny { in x : Integer; return : String = RealFunctions::ToString(NumericalFunctions::max(x, 0.3) - 0.000000000000000055511151231257827021181583404541015625 + 0.000000000000000055511151231257827021181583404541015625); }
		calc def FloorDoubleNegSubTiny { in x : Integer; return : Integer = floor(0.0 - (0.0 - (NumericalFunctions::max(x, 0.3) - 0.000000000000000055511151231257827021181583404541015625))); }
		calc def MaxMul075At53Eq { in x : Integer; return : Boolean = NumericalFunctions::max(x * 0.75, 6755399441055743.1) == 6755399441055743.1; }
		calc def GuardedRecipText { in x : Integer; return : String = RealFunctions::ToString(if x != 0 ? x ** -1 else 0.0); }
		calc def BaseGuardedRecipText { in x : Integer; return : String = BaseFunctions::ToString(if x != 0 ? x ** -2 else 0.0); }
		calc def RecipText { in x : Integer; return : String = RealFunctions::ToString(x ** -1); }
		calc def MinScaledDouble { in x : Integer; return : Real = NumericalFunctions::min(0.3, x * 2.0); }
		calc def MinRevScaledDouble { in x : Integer; return : Real = NumericalFunctions::min(2.0 * x, 0.3); }
		calc def MaxScaledDouble { in x : Integer; return : Real = NumericalFunctions::max(0.3, x * 2.0); }
		calc def MinScaledQuad { in x : Integer; return : Real = NumericalFunctions::min(0.3, x * 4.0); }
		calc def MaxScaledQuad { in x : Integer; return : Real = NumericalFunctions::max(4.0 * x, 0.3); }
		calc def FloorMaxSubBigLit { in x : Integer; return : Integer = floor(NumericalFunctions::max(x, 0.3) - 9223372036854775808.0); }
		calc def FloorBigLitSubMax { in x : Integer; return : Integer = floor(9223372036854775808.0 - NumericalFunctions::max(x, 0.3)); }
		calc def RoundMaxSubBigLit { in x : Integer; return : Integer = round(NumericalFunctions::max(x, 0.3) - 9223372036854775808.0); }
		calc def FloorXSubBigLit { in x : Integer; return : Integer = floor(x - 9223372036854775808.0); }
		calc def FloorMaxCancelBigLit { in x : Integer; return : Integer = floor(NumericalFunctions::max(x, 0.3) + 9223372036854775808.0 - 9223372036854775808.0); }
		calc def FloorMinScaledBigInt { in x : Integer; return : Integer = floor(NumericalFunctions::min((x % 100) * 0.25, 9223372036854775808)); }
		calc def FloorMinRevBigIntScaled { in x : Integer; return : Integer = floor(NumericalFunctions::min(9223372036854775808, (x % 100) * 0.25)); }
		calc def FloorMaxScaledNegBigInt { in x : Integer; return : Integer = floor(NumericalFunctions::max((x % 100) * 0.25, -9223372036854775808)); }
		calc def FloorMinScaledX { in x : Integer; return : Integer = floor(NumericalFunctions::min((x % 100) * 0.25, x)); }
		calc def ScaledDoubleEqHalf { in x : Integer; return : Boolean = x * 2.0 == 4503599627370496.5; }
		calc def HalfEqScaledDouble { in x : Integer; return : Boolean = 4503599627370496.5 == 2.0 * x; }
		calc def ScaledQuadLtHalf { in x : Integer; return : Boolean = x * 4.0 < 4503599627370496.5; }
		calc def MaxScaledDoubleEqHalf { in x : Integer; return : Boolean = NumericalFunctions::max(x * 2.0, 0.5) == 4503599627370496.5; }
	}`)

	cases := []compiledCase{
		{"FloorMaxCondHalf", []string{"3"}},
		{"FloorMaxCondHalf", []string{"-3"}},
		{"FloorMaxRevCondHalf", []string{"3"}},
		{"FloorMinCondHalf", []string{"3"}},
		{"FloorMinRevCondHalf", []string{"-3"}},
		{"RoundMaxCondHalf", []string{"3"}},
		{"RoundMinRevCondHalf", []string{"3"}},
		{"TextMaxCondHalf", []string{"3"}},
		{"RealTextMinRevCondHalf", []string{"3"}},
		{"FloorMaxNegCondHalf", []string{"-3"}},
		{"RoundMinNegCondHalf", []string{"-3"}},
		{"TextMaxRealCond", []string{"2"}},
		{"TextMaxRealCond", []string{"2.0"}},
		{"TextMaxRealCond", []string{"-2"}},
		{"TextMaxRevRealCond", []string{"2"}},
		{"TextMinRealCond", []string{"2"}},
		{"FloorMaxRealCond", []string{"2"}},
		{"RoundMinRevRealCond", []string{"-2"}},
		{"FloorNestedMaxCond", []string{"3"}},
		{"FloorNestedMaxCond", []string{"1"}},
		{"FloorNestedMaxCond", []string{"-1"}},
		{"RoundTwoCondMax", []string{"3"}},
		{"RoundTwoCondMax", []string{"0"}},
		{"TextNestedRealCond", []string{"3"}},
		{"TextNestedRealCond", []string{"0"}},
		{"FloorMaxSubTinyTwice", []string{"2"}},
		{"FloorMaxSubTinyTwice", []string{"0"}},
		{"RoundMaxSubTinyTwice", []string{"2"}},
		{"CondFloorMaxSubTinyTwice", []string{"2"}},
		{"CondFloorMaxSubTinyTwice", []string{"0"}},
		{"FloorMaxSubTinyThrice", []string{"2"}},
		{"TextMaxHalfAt53", []string{"9007199254740991"}},
		{"TextMaxTinyPow2", []string{"0"}},
		{"TextMaxTinyPow2", []string{"-3"}},
		{"TextMaxQuarter", []string{"3"}},
		{"TextMaxQuarter", []string{"0"}},
		{"TextMaxQuarter", []string{"-3"}},
		{"BaseTextMinRevQuarter", []string{"3"}},
		{"BaseTextMinRevQuarter", []string{"-3"}},
		{"MaxQuarter", []string{"3"}},
		{"MaxEighth", []string{"3"}},
		{"MaxNegQuarter", []string{"-3"}},
		{"MaxDouble", []string{"3"}},
		{"MaxQuad", []string{"3"}},
		{"MaxZero", []string{"3"}},
		{"MaxThreeQuarters", []string{"3"}},
		{"FloorMaxLargeInt", []string{"115792089237316195423570985008687907853269984665640564039457584007913129639936"}},
		{"RoundMaxLargeInt", []string{"115792089237316195423570985008687907853269984665640564039457584007913129639936"}},
		{"FloorMaxCancelQuarter", []string{"2"}},
		{"FloorMaxCancelTiny", []string{"2"}},
		{"FloorDoubleNegSubTiny", []string{"2"}},
		{"FloorDoubleNegSubTiny", []string{"0"}},
		{"GuardedRecipText", []string{"2"}},
		{"GuardedRecipText", []string{"0"}},
		{"BaseGuardedRecipText", []string{"2"}},
		{"BaseGuardedRecipText", []string{"0"}},
		{"RecipText", []string{"2"}},
		{"MinScaledDouble", []string{"9007199254740992"}},
		{"MinRevScaledDouble", []string{"9007199254740992"}},
		{"MaxScaledDouble", []string{"9007199254740992"}},
		{"MinScaledQuad", []string{"9007199254740992"}},
		{"MaxScaledQuad", []string{"9007199254740992"}},
		{"FloorMaxSubBigLit", []string{"9223372036854775808"}},
		{"FloorMaxSubBigLit", []string{"0"}},
		{"FloorBigLitSubMax", []string{"9223372036854775808"}},
		{"RoundMaxSubBigLit", []string{"9223372036854775808"}},
		{"FloorXSubBigLit", []string{"9223372036854775808"}},
		{"FloorMinScaledBigInt", []string{"0"}},
		{"FloorMinScaledBigInt", []string{"9223372036854775808"}},
		{"FloorMinRevBigIntScaled", []string{"9223372036854775808"}},
		{"FloorMaxScaledNegBigInt", []string{"0"}},
		{"FloorMaxScaledNegBigInt", []string{"9223372036854775808"}},
		{"FloorMinScaledX", []string{"9223372036854775808"}},
	}

	for _, target := range []codegen.Target{codegen.TargetC, codegen.TargetGo} {
		t.Run(string(target), func(t *testing.T) {
			for _, name := range []string{"ScaleByPow2Eq", "TextMaxCancelTiny", "MaxMul075At53Eq", "ScaledDoubleEqHalf", "HalfEqScaledDouble", "ScaledQuadLtHalf", "MaxScaledDoubleEqHalf"} {
				if _, err := compileCalc(s, "Compiled::"+name, target); err == nil {
					t.Errorf("%s compiled, want compile-time refusal", name)
				}
			}
			for _, tc := range cases {
				exe, _ := fixtureCalc(t, s, tc.calc, target)
				want, wantErr := interpreted(t, s, tc)
				got, gotErr := compiledRun(t, exe, tc)
				if wantErr != "" {
					t.Fatalf("%v: interpreter failure %s", tc, wantErr)
				}
				if gotErr != "" || got != want {
					t.Errorf("%v: got (%q, %q), want %q", tc, got, gotErr, want)
				}
			}
			for _, sc := range []compiledCase{
				{"FloorMaxCondHalf", []string{"3"}},
				{"FloorMaxRevCondHalf", []string{"3"}},
				{"TextMaxRealCond", []string{"2"}},
				{"FloorNestedMaxCond", []string{"3"}},
				{"RoundTwoCondMax", []string{"3"}},
				{"FloorMaxSubTinyTwice", []string{"2"}},
				{"RoundMaxSubTinyTwice", []string{"2"}},
				{"CondFloorMaxSubTinyTwice", []string{"2"}},
				{"FloorMaxSubTinyThrice", []string{"2"}},
				{"TextMaxQuarter", []string{"3"}},
				{"FloorMaxLargeInt", []string{"115792089237316195423570985008687907853269984665640564039457584007913129639936"}},
				{"FloorDoubleNegSubTiny", []string{"2"}},
			} {
				exe, _ := fixtureCalc(t, s, sc.calc, target)
				steps, ok := stepsTaken(t, s, sc, 1<<20)
				if !ok {
					t.Fatalf("%v: stepsTaken failed", sc)
				}
				for _, budget := range []int64{steps, steps - 1} {
					budgets := runtime.DefaultBudgets()
					budgets.MaxSteps = budget
					if err := s.SetBudgets(budgets); err != nil {
						t.Fatal(err)
					}
					t.Setenv(runtime.MaxStepsEnvVar, strconv.FormatInt(budget, 10))
					wantV, wantE := interpreted(t, s, sc)
					gotV, gotE := compiledRun(t, exe, sc)
					if gotV != wantV || gotE != wantE {
						t.Errorf("%v with %d steps: compiled = (%q, %q), interpreted = (%q, %q)", sc, budget, gotV, gotE, wantV, wantE)
					}
				}
				if err := s.SetBudgets(runtime.DefaultBudgets()); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv(runtime.MaxStepsEnvVar, strconv.FormatInt(runtime.DefaultBudgets().MaxSteps, 10))
			for _, bc := range []struct {
				calc, arg, bits string
			}{
				{"FloorMaxCancelQuarter", "2305843009213693952", "64"},
				{"FloorMaxCancelTiny", "115792089237316195423570985008687907853269984665640564039457584007913129639936", "310"},
				{"FloorMaxSubBigLit", "9223372036854775808", "64"},
				{"FloorMaxSubBigLit", "0", "64"},
				{"FloorBigLitSubMax", "9223372036854775808", "64"},
				{"RoundMaxSubBigLit", "9223372036854775808", "64"},
				{"FloorXSubBigLit", "9223372036854775808", "64"},
				{"FloorMaxCancelBigLit", "0", "64"},
				{"FloorMaxCancelBigLit", "9223372036854775808", "64"},
			} {
				exe, _ := fixtureCalc(t, s, bc.calc, target)
				cmd := exec.Command(exe, bc.arg)
				cmd.Env = append(os.Environ(), "OPENSYSML_MAX_INTEGER_BITS="+bc.bits)
				out, err := cmd.CombinedOutput()
				if err == nil || !strings.Contains(string(out), "rational size limit exceeded") {
					t.Errorf("%s(%s) with %s bits: err=%v out=%q, want rational size limit exceeded", bc.calc, bc.arg, bc.bits, err, out)
				}
			}
		})
	}
}
