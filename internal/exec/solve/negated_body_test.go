package solve

import "testing"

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
