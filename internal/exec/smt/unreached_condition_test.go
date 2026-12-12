package smt

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
)

// A property is defined where the interpreter evaluates every condition it reaches. A
// requirement's check stops at the first assumption that fails, so an input only a later
// assumption reads may be absent; a constraint evaluates the assumptions of a body it denies
// though they bind no result, so one that cannot be evaluated fails the run. A body judged
// whole stops as its check does, denied or not: at its first required condition that fails,
// and under a requirement at its first assumption that fails.
func TestEnginePropertyIsDefinedWhereTheInterpreterReachesIt(t *testing.T) {
	e := engine(t)
	d := indexed(t, "unreached.sysml", `package test {
	private import ScalarValues::*;
	action def Skipped {
		in missing : Integer[0..1];
		attribute level : Integer = 5;
		requirement r { assume constraint { level > 100 } assume constraint { missing > 1 } require constraint { level > 10 } }
		first start;
		action set { assign level := level + 0; }
		done;
		succession first start then set;
		succession first set then done;
	}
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
}`)
	skipped := answer(t, e, d, d.holds(t, "test::Skipped", "test::Skipped::r"), analysis.Budget{Depth: 3})
	expect(t, skipped, analysis.ClaimHolds, analysis.Proved)
	divided := answer(t, e, d, d.holds(t, "test::Divided", "test::Divided::c"), analysis.Budget{Depth: 3})
	expect(t, divided, analysis.ClaimViolated, analysis.Witnessed)
	for name, claim := range map[string]analysis.Claim{"cNot": analysis.ClaimHolds, "rNot": analysis.ClaimHolds, "aNot": analysis.ClaimViolated} {
		result := answer(t, e, d, d.holds(t, "test::Stopped", "test::Stopped::"+name), analysis.Budget{Depth: 3})
		if result.Claim != claim {
			t.Errorf("%s: answer %v/%v (%s), want %v", name, result.Claim, result.Strength, result.Reason, claim)
		}
	}
}
