package runtime

import (
	"context"
	"slices"
	"strings"
	"testing"
)

const attachedAssertedModel = `package test {
    private import ScalarValues::*;
    part def Forked {
        attribute q : Integer := 0;
        attribute r : Integer := 0;
        exhibit state m {
            assert constraint inOrder { not (q == 0 and r == 2) }
            entry; then s;
            state s;
        }
        action go {
            first start;
            then fork f;
            then a1;
            then b1;
            action a1 { assign q := 1; }
            then action a2 { assign q := 2; }
            then j;
            action b1 { assign r := 1; }
            then action b2 { assign r := 2; }
            then j;
            join j;
            then done;
        }
    }
    part def Kept {
        attribute q : Integer := 0;
        attribute r : Integer := 0;
        exhibit state m {
            assert constraint grown { q >= 0 and r >= 0 }
            entry; then s;
            state s;
        }
        action go {
            first start;
            then fork f;
            then a1;
            then b1;
            action a1 { assign q := 1; }
            then action a2 { assign q := 2; }
            then j;
            action b1 { assign r := 1; }
            then action b2 { assign r := 2; }
            then j;
            join j;
            then done;
        }
    }
    part def Watched {
        attribute n : Integer := 0;
        perform action watch { assert constraint small { n < 3 } first start; then done; }
        action move { first start; then action x { assign n := 9; } then done; }
    }
}
`

// performedTogether starts the actions performed by one fresh instance of the part.
func performedTogether(t *testing.T, m *exploreModel, part string, actions ...string) Starter {
	t.Helper()
	partSym := lookupOne(t, m.idx, "test::"+part)
	return func(ctx *Context) (*Invocation, error) {
		self, err := ctx.Instantiate(partSym)
		if err != nil {
			return nil, err
		}
		inv := &Invocation{}
		for _, name := range actions {
			exec, err := ctx.CreateActionExecutorFor(lookupOne(t, m.idx, "test::"+part+"::"+name), self)
			if err != nil {
				inv.Release()
				return nil, err
			}
			inv.Actions = append(inv.Actions, exec)
		}
		return inv, nil
	}
}

// An action an object performed asserts over its own performance only: once it has
// completed, a later action of the object may break what it asserted.
func TestCompletedActionNoLongerAsserts(t *testing.T) {
	m := parseExploreModel(t, attachedAssertedModel)
	report := checkStart(t, m, performedTogether(t, m, "Watched", "move"), reduced())
	if report.Verdict == CheckViolation {
		t.Fatalf("violations %v, want none: the asserting performance ended before the write", report.Violations)
	}
}

// The reduced search keeps the order of a fork's branches that breaks a constraint the
// machine the performing object exhibits asserts over what the branches write.
func TestReducedSearchKeepsTheBranchOrderBreakingAnAttachedAssertion(t *testing.T) {
	m := parseExploreModel(t, attachedAssertedModel)
	for name, opts := range map[string]CheckOptions{"reduced": reduced(), "unreduced": unreduced()} {
		report := checkStart(t, m, performedTogether(t, m, "Forked", "go"), opts)
		if report.Verdict != CheckViolation {
			t.Fatalf("%s search: verdict %v, want a violation", name, report.Verdict)
		}
		if got := report.Violations[0].String(); !strings.Contains(got, "constraint inOrder") {
			t.Errorf("%s search: violation %q, want the asserted constraint", name, got)
		}
	}
}

// The search of every order under an attached assertion is capped by the budgets a check
// already has: cut short by one, it answers within bounds and names it, never a proof.
func TestSearchUnderAnAttachedAssertionStopsAtItsBudgets(t *testing.T) {
	m := parseExploreModel(t, attachedAssertedModel)
	start := performedTogether(t, m, "Kept", "go")
	if whole := checkStart(t, m, start, reduced()); whole.Verdict != CheckExhaustive || len(whole.BoundsHit) != 0 {
		t.Fatalf("unbounded: %s, bounds %v, want every order searched and no violation", whole.Status(), whole.BoundsHit)
	}
	limits := DefaultBudgets()
	limits.MaxActionSteps = 4
	stepped := func() (*Context, error) {
		ctx, err := m.fresh()
		if err != nil {
			return nil, err
		}
		return ctx, ctx.SetBudgets(limits)
	}
	cases := []struct {
		bound  string
		fresh  func() (*Context, error)
		budget CheckBudget
	}{
		{"states", m.fresh, CheckBudget{States: 3}},
		{"depth", m.fresh, CheckBudget{Depth: 2}},
		{BoundActionSteps, stepped, CheckBudget{}},
	}
	for _, c := range cases {
		report, err := Check(context.Background(), c.fresh, start, c.budget, reduced(), nil)
		if err != nil {
			t.Fatalf("%s: %v", c.bound, err)
		}
		if report.Verdict != CheckWithinBounds || !slices.Contains(report.BoundsHit, c.bound) {
			t.Errorf("%s: %s, bounds %v, want within bounds with %s hit", c.bound, report.Status(), report.BoundsHit, c.bound)
		}
	}
}
