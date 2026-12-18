package runtime

import (
	"strings"
	"testing"
)

// flowNodeFootprintModel forks to two writers of the enclosing feature v, a
// conflicting choice v then stands on, and runs body after them.
func flowNodeFootprintModel(body string) string {
	return `package test {
	private import ScalarValues::*;
	action outer {
		out attribute total : Integer = 0;
		out attribute v : Integer = 0;
		out attribute factor : Integer = 0;
		first start then split;
		fork split;
		first split then a;
		first split then b;
		action a { assign v := 1; assign factor := 1; }
		action b { assign v := 2; assign factor := 2; }
		first a then sync;
		first b then sync;
		join sync;
		first sync then run;
		action run { ` + body + ` }
		first run then done;
	}
}`
}

// flowNodeStatementsModel runs body beside an unrelated writer, so the checker
// interleaves the statements of body's block.
func flowNodeStatementsModel(body string) string {
	return `package test {
	private import ScalarValues::*;
	action outer {
		out attribute total : Integer = 0;
		out attribute other : Integer = 0;
		out attribute v : Integer = 0;
		first start then split;
		fork split;
		first split then a;
		first split then b;
		action a { ` + body + ` }
		action b { assign other := 2; }
		first a then sync;
		first b then sync;
		join sync;
		first sync then done;
	}
}`
}

// TestRuntimeRobustnessFlowNodeFootprint: a statement a block's flow runs in
// place beside the action nodes the block declares names their pins as theirs
// (KerML 7.3.2.6, 7.3.4.1: a feature.s values are those of its featuring type.s
// instances, here the node's performances), so a pin is not the enclosing
// feature of its name: it takes no order dependence from that feature and does
// not make two statements that commute an order the checker explores.
func TestRuntimeRobustnessFlowNodeFootprint(t *testing.T) {
	t.Parallel()
	t.Run("a_pin_named_as_an_enclosing_feature_is_not_that_feature", testFlowNodePinIsNotTheEnclosingFeature)
	t.Run("the_enclosing_feature_read_beside_the_pin_still_marks", testFlowNodeEnclosingFeatureStillMarks)
	t.Run("the_performing_nodes_own_pin_stays_its_own", testFlowNodePerformingNodePin)
	t.Run("statements_commuting_past_a_pin_are_one_order", testFlowNodeCommutingStatementsAreOneOrder)
	t.Run("statements_meeting_on_the_enclosing_feature_are_both_orders", testFlowNodeDependentStatementsAreBothOrders)
}

func runFlowNodeFootprint(t *testing.T, src string) *Context {
	t.Helper()
	m := parseExploreModel(t, src)
	ctx, err := m.fresh()
	if err != nil {
		t.Fatal(err)
	}
	exec, err := ctx.CreateActionExecutor(m.action(t, "outer"))
	if err != nil {
		t.Fatalf("CreateActionExecutor: %v", err)
	}
	if err := exec.RunToCompletion(); err != nil {
		t.Fatalf("RunToCompletion: %v", err)
	}
	if n := ctx.OrderDependent("v"); n != 2 {
		t.Fatalf("order-dependent v = %d choice points, want the 2 its writers race over", n)
	}
	return ctx
}

func testFlowNodePinIsNotTheEnclosingFeature(t *testing.T) {
	for name, body := range map[string]string{
		"loop":   `for i in 1..1 { action p { out v : Integer; assign v := 7; } assign total := p.v; }`,
		"branch": `if true { action p { out v : Integer; assign v := 7; } assign total := p.v; }`,
		"nested": `for i in 1..1 { if true { action p { out v : Integer; assign v := 7; } assign total := p.v; } }`,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := runFlowNodeFootprint(t, flowNodeFootprintModel(body))
			if n := ctx.OrderDependent("total"); n != 0 {
				t.Errorf("order-dependent total = %d choice points, want 0: it reads p's pin, 7 under every order", n)
			}
		})
	}
}

func testFlowNodeEnclosingFeatureStillMarks(t *testing.T) {
	body := `for i in 1..1 { action p { out v : Integer; assign v := 7; } assign total := p.v + v; }`
	ctx := runFlowNodeFootprint(t, flowNodeFootprintModel(body))
	if n := ctx.OrderDependent("total"); n != 2 {
		t.Errorf("order-dependent total = %d choice points, want the 2 the enclosing v stands on", n)
	}
}

// The node performed declares factor and a flow of its own, whose statement runs
// in place: factor is that node's pin, not the enclosing feature the fork races over.
func testFlowNodePerformingNodePin(t *testing.T) {
	body := `for i in 1..1 {
		action step {
			in factor = 10;
			assign total := i * factor;
			action inner { assign total := total + 1; }
		}
	}`
	ctx := runFlowNodeFootprint(t, flowNodeFootprintModel(body))
	if n := ctx.OrderDependent("factor"); n != 2 {
		t.Fatalf("order-dependent factor = %d choice points, want the 2 its writers race over", n)
	}
	if n := ctx.OrderDependent("total"); n != 0 {
		t.Errorf("order-dependent total = %d choice points, want 0: it reads step's own factor", n)
	}
}

func checkFlowNodeStatements(t *testing.T, body string) (reducedRun, full *CheckReport) {
	t.Helper()
	m := parseExploreModel(t, flowNodeStatementsModel(body))
	start := reductionCase{action: "outer"}.starter(t, m)
	reducedRun, full = checkStart(t, m, start, reduced()), checkStart(t, m, start, unreduced())
	if len(reducedRun.BoundsHit) != 0 || len(full.BoundsHit) != 0 {
		t.Fatalf("bounds hit: reduced %v, unreduced %v", reducedRun.BoundsHit, full.BoundsHit)
	}
	got, want := finalOutcomes(reducedRun), finalOutcomes(full)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("reduced finals:\n%s\nunreduced finals:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	return reducedRun, full
}

// `assign total := p.v` reads p's pin and `assign v := 10` writes the enclosing
// v: they commute, as they do where the pin has another name, so the checker
// makes the same moves for both spellings.
func testFlowNodeCommutingStatementsAreOneOrder(t *testing.T) {
	same, _ := checkFlowNodeStatements(t, `for i in 1..1 { action p { out v : Integer; assign v := 7; } assign total := p.v; assign v := 10; }`)
	apart, _ := checkFlowNodeStatements(t, `for i in 1..1 { action p { out w : Integer; assign w := 7; } assign total := p.w; assign v := 10; }`)
	if len(same.Finals) != 1 {
		t.Fatalf("finals = %v, want one", finalOutcomes(same))
	}
	if same.States != apart.States || same.Moves != apart.Moves {
		t.Errorf("pin named v: %d states, %d moves; pin named w: %d states, %d moves; want the same search",
			same.States, same.Moves, apart.States, apart.Moves)
	}
}

// `assign v := 10` and `assign total := p.v + v` meet on the enclosing v: both
// orders are explored and both finals found.
func testFlowNodeDependentStatementsAreBothOrders(t *testing.T) {
	report, _ := checkFlowNodeStatements(t, `for i in 1..1 { action p { out v : Integer; assign v := 7; } assign v := 10; assign total := p.v + v; }`)
	finals := strings.Join(finalOutcomes(report), "\n")
	if len(report.Finals) != 2 || !strings.Contains(finals, "total = 7;") || !strings.Contains(finals, "total = 17;") {
		t.Errorf("finals:\n%s\nwant total = 7 and total = 17", finals)
	}
}
