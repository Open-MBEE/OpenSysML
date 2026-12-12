package runtime

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

const assertedReduceModel = `package test {
    private import ScalarValues::*;
    action def ForkCross {
        attribute a : Integer := 0; attribute b : Integer := 0;
        assert constraint apart { not (a == 1 and b == 1) }
        first start; then fork fk; then p; then q;
        action p { first start; then action p1 { assign a := 1; } then action p2 { assign a := 0; } then done; } then j;
        action q { first start; then action q1 { assign b := 1; } then action q2 { assign b := 0; } then done; } then j;
        join j; then done;
    }
    action def ForkKept {
        attribute a : Integer := 0; attribute b : Integer := 0;
        assert constraint apart { not (a == 2 and b == 2) }
        first start; then fork fk; then p; then q;
        action p { first start; then action p1 { assign a := 1; } then action p2 { assign a := 0; } then done; } then j;
        action q { first start; then action q1 { assign b := 1; } then action q2 { assign b := 0; } then done; } then j;
        join j; then done;
    }
    action def ForkAside {
        attribute a : Integer := 0; attribute b : Integer := 0; attribute c : Integer := 0; attribute d : Integer := 0;
        assert constraint low { a < 9 }
        first start; then fork fk; then p; then q; then r; then s;
        action p { first start; then action x1 { assign a := 1; } then action x2 { assign a := 2; } then action x3 { assign a := 3; } then done; } then j;
        action q { first start; then action x1 { assign b := 1; } then action x2 { assign b := 2; } then action x3 { assign b := 3; } then done; } then j;
        action r { first start; then action x1 { assign c := 1; } then action x2 { assign c := 2; } then action x3 { assign c := 3; } then done; } then j;
        action s { first start; then action x1 { assign d := 1; } then action x2 { assign d := 2; } then action x3 { assign d := 3; } then done; } then j;
        join j; then done;
    }
    action def ForkDerived {
        attribute n : Integer := 0; attribute m : Integer := 0;
        attribute twice : Integer = n * 2;
        assert constraint ok { not (twice == 2 and m == 1) }
        first start; then fork fk; then p; then q;
        action p { first start; then action p1 { assign n := 1; } then action p2 { assign n := 2; } then done; } then j;
        action q { first start; then action q1 { assign m := 1; } then action q2 { assign m := 2; } then done; } then j;
        join j; then done;
    }
    calc def Dbl { in x : Integer; return : Integer = x * 2; }
    action def ForkCalled {
        attribute n : Integer := 0; attribute m : Integer := 0;
        assert constraint ok { not (Dbl(n) == 2 and m == 1) }
        first start; then fork fk; then p; then q;
        action p { first start; then action p1 { assign n := 1; } then action p2 { assign n := 2; } then done; } then j;
        action q { first start; then action q1 { assign m := 1; } then action q2 { assign m := 2; } then done; } then j;
        join j; then done;
    }
    action def Spin {
        attribute i : Integer := 0;
        assert constraint low { i >= 0 }
        first start;
        then action l { while i < 100000 { assign i := i + 1; } }
        then done;
    }
}
`

func assertedReduceStart(t *testing.T, m *exploreModel, action string) Starter {
	t.Helper()
	return invocationOf([]*symbols.Symbol{lookupOne(t, m.idx, "test::"+action)}, nil)
}

// A reduced search under an asserted constraint keeps each order of the moves writing
// what the constraint reads, directly or through a derived value or a calculation.
func TestReducedSearchKeepsTheOrdersAnAssertedConstraintReads(t *testing.T) {
	m := parseExploreModel(t, assertedReduceModel)
	for _, action := range []string{"ForkCross", "ForkDerived", "ForkCalled"} {
		for name, opts := range map[string]CheckOptions{"reduced": reduced(), "unreduced": unreduced()} {
			report := checkStart(t, m, assertedReduceStart(t, m, action), opts)
			if report.Verdict != CheckViolation {
				t.Fatalf("%s, %s search: %s, want the interleaving breaking the assertion", action, name, report.Status())
			}
			if got := report.Violations[0].String(); !strings.Contains(got, "assert constraint") {
				t.Errorf("%s, %s search: violation %q, want the asserted constraint", action, name, got)
			}
		}
	}
	for name, opts := range map[string]CheckOptions{"reduced": reduced(), "unreduced": unreduced()} {
		if report := checkStart(t, m, assertedReduceStart(t, m, "ForkKept"), opts); report.Verdict != CheckExhaustive {
			t.Errorf("ForkKept, %s search: %s, want no violation in any order", name, report.Status())
		}
	}
}

// Moves writing nothing an asserted constraint reads are not reordered for it: the
// reduced search makes fewer moves than the search of every order.
func TestReducedSearchLeavesMovesAnAssertedConstraintDoesNotReadUnordered(t *testing.T) {
	t.Parallel()
	m := parseExploreModel(t, assertedReduceModel)
	start := assertedReduceStart(t, m, "ForkAside")
	every, fewer := checkStart(t, m, start, unreduced()), checkStart(t, m, start, reduced())
	if every.Verdict != CheckExhaustive || fewer.Verdict != CheckExhaustive {
		t.Fatalf("unreduced %s, reduced %s, want both exhaustive", every.Status(), fewer.Status())
	}
	if 2*fewer.Moves > every.Moves {
		t.Errorf("reduced search made %d moves of the %d of every order, want under half", fewer.Moves, every.Moves)
	}
}

// A loop's iterations spend the step budget, so a check of a loop outrunning it
// answers within bounds and names the budget.
func TestCheckOfALoopStopsAtTheStepBudget(t *testing.T) {
	m := parseExploreModel(t, assertedReduceModel)
	limits := DefaultBudgets()
	limits.MaxSteps = 5000
	fresh := func() (*Context, error) {
		ctx, err := m.fresh()
		if err != nil {
			return nil, err
		}
		return ctx, ctx.SetBudgets(limits)
	}
	report, err := Check(context.Background(), fresh, assertedReduceStart(t, m, "Spin"), CheckBudget{}, reduced(), nil)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if report.Verdict != CheckWithinBounds || !slices.Contains(report.BoundsHit, BoundSteps) {
		t.Errorf("%s, bounds %v, want within bounds with %s hit", report.Status(), report.BoundsHit, BoundSteps)
	}
}

// The default step budget stops a check of a long loop while the records its passes
// keep still fit in memory: at 650,000 steps the search holds about 1.6GB.
func TestDefaultStepBudgetStopsALoopWithinMemory(t *testing.T) {
	if got := DefaultBudgets().MaxSteps; got > 650000 {
		t.Errorf("default step budget %d, want at most 650000", got)
	}
}
