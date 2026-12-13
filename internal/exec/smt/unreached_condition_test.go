package smt

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
)

// A property is defined where the interpreter evaluates every condition it reaches. A
// constraint evaluates the assumptions of a body it denies
// though they bind no result, so one that cannot be evaluated fails the run. A body judged
// whole stops as its check does: at its first required condition that fails, and under a
// requirement at its first assumption that fails. One `assert not` denies is read to its
// end, so a division by zero after a required condition that fails still fails the run.
func TestEnginePropertyIsDefinedWhereTheInterpreterReachesIt(t *testing.T) {
	e := engine(t)
	d := indexed(t, "unreached.sysml", `package test {
	private import ScalarValues::*;
	action def Divided {
		attribute level : Integer = 5;
		attribute d : Integer = 0;
		constraint c { assert not constraint { assume constraint { 10 / d > 1 } level > 10 } }
		first start;
		action set { assign level := level + 0; }
		done;
		succession first start then set;
		succession first set then done;
	}
	action def Stopped {
		attribute z : Integer = 0;
		attribute level : Integer = 5;
		constraint cNot { assert not constraint { level > 10; 10 / z > 1 } }
		requirement rNot { require constraint { assert not constraint { level > 10; 10 / z > 1 } } }
		requirement aNot { require constraint { assert not constraint { assume constraint { z > 0 } 10 / z > 1 } } }
		first start;
		action set { assign level := level + 0; }
		done;
		succession first start then set;
		succession first set then done;
	}
	action def Optional {
		attribute opt : Integer[0..1];
		attribute level : Integer = 5;
		requirement two { require constraint { level > 10 implies opt > 1 } require constraint { level > 10 implies opt > 2 } }
		requirement assumed { assume constraint { level > 10 and opt > 1 } require constraint { level > 10 implies opt > 2 } }
		requirement body { require constraint { assert constraint g { level > 10 implies opt > 1; level > 10 implies opt > 2 } } }
		requirement nested { requirement s { require constraint { level > 10 implies opt > 1 } require constraint { level > 10 implies opt > 2 } } }
		first start;
		action set { assign level := level + 0; }
		done;
		succession first start then set;
		succession first set then done;
	}
}`)
	divided := answer(t, e, d, d.holds(t, "test::Divided", "test::Divided::c"), analysis.Budget{Depth: 3})
	expect(t, divided, analysis.ClaimViolated, analysis.Witnessed)
	// Two conditions that each skip their read of an optional input leave it free to be absent.
	for _, name := range []string{"two", "assumed", "body", "nested"} {
		result := answer(t, e, d, d.holds(t, "test::Optional", "test::Optional::"+name), analysis.Budget{Depth: 3})
		if result.Claim != analysis.ClaimHolds || result.Strength != analysis.Proved {
			t.Errorf("%s: answer %v/%v (%s), want holds/proved", name, result.Claim, result.Strength, result.Reason)
		}
	}
	for name, claim := range map[string]analysis.Claim{"cNot": analysis.ClaimViolated, "rNot": analysis.ClaimViolated, "aNot": analysis.ClaimViolated} {
		result := answer(t, e, d, d.holds(t, "test::Stopped", "test::Stopped::"+name), analysis.Budget{Depth: 3})
		if result.Claim != claim {
			t.Errorf("%s: answer %v/%v (%s), want %v", name, result.Claim, result.Strength, result.Reason, claim)
		}
	}
}
