package solve

import (
	"errors"
	"strings"
	"testing"
)

// A negated body inside a constraint denies what the body requires, its assumptions binding no
// result there, as the evaluator judges it: a level failing both is a witness, and a required
// condition no level fails leaves none. Inside a requirement it denies the implication, so a
// witness satisfies every assumption.
func TestNegatedBodyReadsAssumptionsAsItsSubjectDoes(t *testing.T) {
	solver := requireSolver(t)
	const src = `
		package test {
			private import ScalarValues::Integer;
			constraint def Low { attribute level : Integer = 5;
				assert not constraint { assume constraint { level > 100 } level > 10 } }
			constraint def Mid { attribute level : Integer = 50;
				assert not constraint { assume constraint { level > 100 } level > 10 or level < 20 } }
			constraint def Named { attribute level : Integer = 5;
				assert not constraint guarded { assume constraint { level > 100 } level > 10 } }
			requirement def ReqLow { attribute level : Integer = 5;
				require constraint { assert not constraint { assume constraint { level > 100 } level > 10 } } }
			requirement def ReqHigh { attribute level : Integer = 500;
				require constraint { assert not constraint { assume constraint { level > 100 } level > 1000 } } }
		}
	`
	for name, want := range map[string]Status{"Low": StatusSat, "Mid": StatusUnsat, "Named": StatusSat} {
		solved(t, solver, constraintQuery(t, src, "test::"+name), want)
	}
	for name, want := range map[string]Status{"ReqLow": StatusUnsat, "ReqHigh": StatusSat} {
		ctx, idx := fixture(t, "<test>", src)
		sym := symbolNamed(t, idx, "test::"+name)
		q, err := Requirement(ctx, sym, sym.OwnerScope)
		if err != nil {
			t.Fatalf("translate %s: %v", name, err)
		}
		solved(t, solver, q, want)
	}
}

// A requirement's conditions as one expression are the verdict the evaluator reaches: its
// assumptions imply what it requires, whether it states them itself or a plain asserted body
// does, and its denial is the negation of that implication.
func TestRequirementConditionsExpressionIsTheImplication(t *testing.T) {
	ctx, idx := fixture(t, "<test>", `
		package test {
			private import ScalarValues::Integer;
			part def Rig {
				attribute level : Integer;
				requirement top { assume constraint { level > 100 } require constraint { level > 10 } }
				requirement body { require constraint { assert constraint { assume constraint { level > 100 } level > 10 } } }
				requirement named { require constraint { assert constraint g { assume constraint { level > 100 } level > 10 } } }
				assert not requirement denied { assume constraint { level > 100 } require constraint { level > 10 } }
				requirement unassumed { require constraint { level > 10 } }
			}
		}
	`)
	for name, want := range map[string]string{
		"top":       "(or (not (> |test::Rig::level| 100)) (> |test::Rig::level| 10))",
		"body":      "(or (not (> |test::Rig::level| 100)) (> |test::Rig::level| 10))",
		"named":     "(or (not (> |test::Rig::level| 100)) (> |test::Rig::level| 10))",
		"denied":    "(not (or (not (> |test::Rig::level| 100)) (> |test::Rig::level| 10)))",
		"unassumed": "(> |test::Rig::level| 10)",
	} {
		sym := symbolNamed(t, idx, "test::Rig::"+name)
		x, err := NewTranslator(ctx, subjectOf(sym, "requirement", false))
		if err != nil {
			t.Fatalf("%s: translator: %v", name, err)
		}
		expr, err := x.Conditions(ctx.ConditionsOf(sym, sym.OwnerScope))
		if err != nil {
			t.Fatalf("%s: conditions: %v", name, err)
		}
		if got := writeTerm(expr.Term); got != want {
			t.Errorf("%s: the claim is %s, want %s", name, got, want)
		}
	}
}

// A requirement a part asserts is read as a requirement whatever states it, so a body it
// denies is the implication there too: with the assumption false the body holds vacuously,
// its denial fails and no object of the part satisfies what it asserts.
func TestCarriedRequirementReadsItsBodiesAsARequirement(t *testing.T) {
	solver := requireSolver(t)
	ctx, idx := fixture(t, "<test>", `
		package test {
			private import ScalarValues::Integer;
			part def Excused { attribute level : Integer = 5;
				assert requirement { require constraint { assert not constraint { assume constraint { level > 100 } level > 10 } } } }
			part def Denied { attribute level : Integer = 500;
				assert requirement { require constraint { assert not constraint { assume constraint { level > 100 } level > 1000 } } } }
			part def Constrained { attribute level : Integer = 5;
				assert constraint { assert not constraint { assume constraint { level > 100 } level > 10 } } }
		}
	`)
	for name, want := range map[string]Status{"Excused": StatusUnsat, "Denied": StatusSat, "Constrained": StatusSat} {
		sym := symbolNamed(t, idx, "test::"+name)
		q, err := AssertedWith(ctx, sym, sym.OwnerScope, declaredPins(t, ctx, idx, "test::"+name))
		if err != nil {
			t.Fatalf("translate %s: %v", name, err)
		}
		solved(t, solver, q, want)
	}
}

// A subrequirement an assumption excuses never evaluates what it requires, so a division
// there may go unevaluated: asserting its divisor non-zero over the whole query would prove
// the requirement unsatisfiable where the evaluator holds it, and the translation refuses.
func TestExcusedSubrequirementDivisionIsRefused(t *testing.T) {
	const src = `
		package test {
			private import ScalarValues::Integer;
			requirement def Nested { attribute z : Integer = 0;
				requirement s { assume constraint { z > 0 } require constraint { 10 / z > 1 } } }
			requirement def Beside { attribute z : Integer = 0; attribute level : Integer = 5;
				require constraint { level > 1 }
				requirement s { assume constraint { z > 0 } require constraint { 10 / z > 1 } } }
		}
	`
	for _, name := range []string{"Nested", "Beside"} {
		ctx, idx := fixture(t, "<test>", src)
		sym := symbolNamed(t, idx, "test::"+name)
		_, err := Requirement(ctx, sym, sym.OwnerScope)
		var refused *NotTranslatableError
		if !errors.As(err, &refused) || !strings.Contains(refused.Construct, "computed divisor") {
			t.Errorf("%s: translated with %v, want the computed divisor refused", name, err)
		}
	}
}
