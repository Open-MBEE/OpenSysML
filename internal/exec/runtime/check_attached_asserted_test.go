package runtime

import (
	"strings"
	"testing"
)

const attachedAssertedModel = `package test {
    private import ScalarValues::*;
    part def Cell { attribute v : Integer := 0; }
    part def Pair {
        part q : Cell;
        part r : Cell;
        exhibit state m {
            assert constraint inOrder { not (q.v == 1 and r.v == 1) }
            entry; then s;
            state s;
        }
        action setQ { first start; then action x { assign q.v := 1; } then action x2 { assign q.v := 2; } then done; }
        action setR { first start; then action y { assign r.v := 1; } then action y2 { assign r.v := 2; } then done; }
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

// The reduced search keeps the interleaving of two actions' writes that breaks a
// constraint the machine their object exhibits asserts.
func TestReducedSearchKeepsTheOrderBreakingAnAttachedAssertion(t *testing.T) {
	m := parseExploreModel(t, attachedAssertedModel)
	for _, order := range [][]string{{"setQ", "setR"}, {"setR", "setQ"}} {
		for name, opts := range map[string]CheckOptions{"reduced": reduced(), "unreduced": unreduced()} {
			report := checkStart(t, m, performedTogether(t, m, "Pair", order...), opts)
			if report.Verdict != CheckViolation {
				t.Fatalf("%s search starting %v: verdict %v, want a violation", name, order, report.Verdict)
			}
			if got := report.Violations[0].String(); !strings.Contains(got, "constraint inOrder") {
				t.Errorf("%s search starting %v: violation %q, want the asserted constraint", name, order, got)
			}
		}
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
