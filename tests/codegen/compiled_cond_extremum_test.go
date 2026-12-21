package codegen_test

import (
	"strconv"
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
	}

	for _, target := range []codegen.Target{codegen.TargetC, codegen.TargetGo} {
		t.Run(string(target), func(t *testing.T) {
			for _, name := range []string{"ScaleByPow2Eq", "TextMaxTinyPow2"} {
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
		})
	}
}
