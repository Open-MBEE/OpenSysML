package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// executionAllocs is what running the action named run in src costs in
// allocations once the model is warm.
func executionAllocs(t *testing.T, src string) float64 {
	t.Helper()
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	sym := findSymbolByName(idx.DocumentRoot("<test>"), "run", ast.DefAction)
	if sym == nil {
		t.Fatal("action run not found")
	}
	return testing.AllocsPerRun(10, func() {
		if _, err := ctx.ExecuteAction(sym); err != nil {
			t.Fatal(err)
		}
	})
}

// actionLoopPassAllocs is what one more pass of an action's `for` loop costs in
// allocations: the difference between runs of 2n and n passes, per pass. The
// total assigned is the loop's own action's where own is set, else its parent's.
func actionLoopPassAllocs(t *testing.T, n int, own bool) float64 {
	t.Helper()
	run := func(passes int) float64 {
		outer, inner := "attribute total : Integer = 0;", ""
		if own {
			outer, inner = inner, outer
		}
		return executionAllocs(t, fmt.Sprintf(`package T {
			private import ScalarValues::*;
			action run {
				%s
				first start;
				action iterate {
					%s
					for i in 1..%d {
						assign total := total + i;
					}
				}
				done;
				succession first start then iterate;
				succession first iterate then done;
			}
		}`, outer, inner, passes))
	}
	return (run(2*n) - run(n)) / float64(n)
}

// A pass of an action's loop assigns through a footprint stamped for the
// performance once, not re-stamped (two slices cloned) per pass: bound below.
func TestActionLoopPassDoesNotRestampStatementFootprint(t *testing.T) {
	const bound = 4.5
	for name, own := range map[string]bool{"parent's attribute": false, "own attribute": true} {
		t.Run(name, func(t *testing.T) {
			got := actionLoopPassAllocs(t, 200, own)
			t.Logf("one more pass allocates %.2f objects", got)
			if got > bound {
				t.Errorf("one more pass of the loop allocates %.2f objects, want at most %v", got, bound)
			}
		})
	}
}

// actionChainStepAllocs is what one more action in a chain of assigning actions
// costs in allocations: the difference between chains of 2n and n, per action.
func actionChainStepAllocs(t *testing.T, n int) float64 {
	t.Helper()
	run := func(length int) float64 {
		var actions, successions strings.Builder
		for i := 0; i < length; i++ {
			fmt.Fprintf(&actions, "action a%d { assign total := total + 1; }\n", i)
			if i > 0 {
				fmt.Fprintf(&successions, "succession first a%d then a%d;\n", i-1, i)
			}
		}
		return executionAllocs(t, fmt.Sprintf(`package T {
			private import ScalarValues::*;
			action run {
				attribute total : Integer = 0;
				first start;
				%s
				done;
				succession first start then a0;
				%s
				succession first a%d then done;
			}
		}`, actions.String(), successions.String(), length-1))
	}
	return (run(2*n) - run(n)) / float64(n)
}

// An action's body has its statement order and stamped footprint computed once
// per model, not once per executor: a chained action costs under the bound below.
func TestActionBodyOrderIsComputedOncePerModel(t *testing.T) {
	const bound = 74.0
	got := actionChainStepAllocs(t, 50)
	t.Logf("one more chained action allocates %.2f objects", got)
	if got > bound {
		t.Errorf("one more chained action allocates %.2f objects, want at most %v", got, bound)
	}
}

// stateEventAllocs is what one more event of a counting state machine costs in
// allocations: the difference between runs counting to 2n and to n, per event.
func stateEventAllocs(t *testing.T, n int) float64 {
	t.Helper()
	run := func(count int) float64 {
		src := fmt.Sprintf(`package T {
			private import ScalarValues::*;
			state def SM {
				attribute count : Integer = 0;
				entry; then s0;
				state s0;
				accept after 1 [SI::s] if count < %d then s1;
				accept after 1 [SI::s] if count >= %d then done;
				state s1 {
					entry assign count := count + 1;
				}
				accept after 1 [SI::s] then s0;
			}
		}`, count, count)
		idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
		sym := findSymbolByName(idx.DocumentRoot("<test>"), "SM", ast.DefState)
		if sym == nil {
			t.Fatal("state def SM not found")
		}
		return testing.AllocsPerRun(10, func() {
			exec, err := ctx.CreateStateExecutor(sym)
			if err != nil {
				t.Fatal(err)
			}
			for exec.State() == StateRunning && exec.HasPendingWork() {
				if err := exec.ProcessNextEvent(); err != nil {
					t.Fatal(err)
				}
			}
			if exec.State() != StateCompleted {
				t.Fatalf("state %v", exec.State())
			}
		})
	}
	return (run(2*n) - run(n)) / float64(2*n)
}

// A state's entry behavior has its statement order computed once per model, not
// on every entry: an event entering the state costs under the bound below.
func TestStateEntryOrderIsComputedOncePerModel(t *testing.T) {
	const bound = 128.0
	got := stateEventAllocs(t, 100)
	t.Logf("one more event allocates %.2f objects", got)
	if got > bound {
		t.Errorf("one more event allocates %.2f objects, want at most %v", got, bound)
	}
}

// Running an action again adds nothing to the model's order and stamped-footprint
// memos, an asserted constraint (a body of one Assert statement) included.
func TestRunningAnActionAgainGrowsNoStatementMemo(t *testing.T) {
	src := `package T {
		private import ScalarValues::*;
		action run {
			attribute total : Integer = 0;
			first start;
			action step {
				assert constraint { total >= 0 }
				assign total := total + 1;
			}
			done;
			succession first start then step;
			succession first step then done;
		}
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	sym := findSymbolByName(idx.DocumentRoot("<test>"), "run", ast.DefAction)
	if sym == nil {
		t.Fatal("action run not found")
	}
	var stamped int
	for run := 1; run <= 3; run++ {
		if _, err := ctx.ExecuteAction(sym); err != nil {
			t.Fatal(err)
		}
		if run == 1 {
			stamped = len(ctx.model.stamped)
			if stamped == 0 {
				t.Fatal("the assignment's footprint was not stamped")
			}
			continue
		}
		if len(ctx.model.stamped) != stamped {
			t.Fatalf("run %d grew the memo: %d stamped (was %d)", run, len(ctx.model.stamped), stamped)
		}
	}
}

// A step that states the body of the behavior it names is lowered once per model: the
// objects performing it share its flow, which holds the orders of its statement lists.
func TestPerformedStepStatingItsBodyIsLoweredOncePerModel(t *testing.T) {
	model, resolver, root := parseAndBuildLibraryModel(t, `
		private import ScalarValues::*;
		action def Tick;
		part def Counter {
			perform action tick : Tick {
				attribute total : Integer = 0;
				attribute seen : Integer = 0;
				action step {
					assign total := total + 1;
					assign seen := seen + 1;
				}
				first start; then step; then done;
			}
		}
	`)
	ctx := NewContext(typedModel(model, resolver), 10000)
	counter := resolveSymbol(t, root, "Counter")
	var flows int
	for run := 1; run <= 3; run++ {
		inst := mustInstantiate(t, ctx, counter)
		if behavior, ok := inst.behavior("tick"); !ok || behavior.Action == nil {
			t.Fatalf("object %d performs no tick action, behaviors: %v", run, inst.Behaviors())
		}
		if run == 1 {
			if flows = len(ctx.model.nodeFlows); flows != 1 {
				t.Fatalf("the first object lowered %d step flows, want 1", flows)
			}
			continue
		}
		if len(ctx.model.nodeFlows) != flows {
			t.Fatalf("object %d grew the memo: %d step flows (was %d)", run, len(ctx.model.nodeFlows), flows)
		}
	}
}

// An action's flow orders the statement lists a node's performance runs (the body's, the
// branch taken, the loop's), once each, and not the list of a branch no run takes.
func TestActionStatementListsAreOrderedByTheirFlow(t *testing.T) {
	src := `package T {
		private import ScalarValues::*;
		action run {
			attribute total : Integer = 0;
			attribute seen : Integer = 0;
			first start;
			action step {
				assign total := total + 1;
				assign seen := seen + 1;
				if total > 0 {
					assign seen := seen + 1;
					assign total := total + 1;
				} else {
					assign seen := 0;
					assign total := 0;
				}
				while seen < 5 {
					assign seen := seen + 1;
					assign total := total + 1;
				}
			}
			done;
			succession first start then step;
			succession first step then done;
		}
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	sym := oneSymbol(t, idx, "T::run")
	graph, err := ctx.model.actionGraph(sym)
	if err != nil {
		t.Fatal(err)
	}
	for run := 1; run <= 2; run++ {
		if _, err := ctx.ExecuteAction(sym); err != nil {
			t.Fatal(err)
		}
		if held := graph.HostedOrders(); held != 3 {
			t.Fatalf("after run %d the flow has ordered %d statement lists, want the body's, the branch taken and the loop's", run, held)
		}
	}
	var step program.NodeID
	for _, id := range graph.NodeIDs() {
		if ActionNodeName(graph.DeclOf(id)) == "step" {
			step = id
		}
	}
	body := graph.BodyOf(step)
	if len(body) < 2 {
		t.Fatalf("step lowers to %d statements", len(body))
	}
	if order := graph.HostedOrder(step, body); order == nil || order != graph.HostedOrder(step, body) || order.Len() != len(body) {
		t.Errorf("the body's order is %v, asked twice", order)
	}
	if held := graph.HostedOrders(); held != 3 {
		t.Errorf("asking for the body's order again left %d lists ordered, want 3", held)
	}
}

// A sealed machine orders the statement lists a behavior's performance runs (the body's,
// the branch taken, the loop's), once each, and not the list of a branch no run takes.
func TestStateBehaviorStatementListsAreOrderedByTheirMachine(t *testing.T) {
	src := `package T {
		private import ScalarValues::*;
		state def Machine {
			attribute total : Integer = 0;
			attribute seen : Integer = 0;
			entry; then idle;
			state idle {
				entry action bump {
					assign total := total + 1;
					assign seen := seen + 1;
					if total > 0 {
						assign seen := seen + 1;
						assign total := total + 1;
					} else {
						assign seen := 0;
						assign total := 0;
					}
					while seen < 5 {
						assign seen := seen + 1;
						assign total := total + 1;
					}
				}
			}
		}
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	sym := oneSymbol(t, idx, "T::Machine")
	data, err := ctx.ExecuteState(sym)
	if err != nil {
		t.Fatal(err)
	}
	wantInteger(t, "seen after the entry behavior's branch and loop", data["seen"], "5")
	graph, err := ctx.model.stateGraph(sym)
	if err != nil {
		t.Fatal(err)
	}
	if held := graph.BehaviorOrders(); held != 3 {
		t.Fatalf("the machine has ordered %d statement lists, want the body's, the branch taken and the loop's", held)
	}
	entry := graph.BehaviorsOf(graph.StateIDs()[0]).Entry
	if len(entry) != 1 || len(entry[0].Body) != 1 {
		t.Fatalf("idle lowers to %d entry behaviors", len(entry))
	}
	body := entry[0].Body[0].(lower.Block).Statements
	if order := graph.BehaviorOrder(entry[0], body); order == nil || order != graph.BehaviorOrder(entry[0], body) || order.Len() != len(body) {
		t.Errorf("the body's order is %v, asked twice", order)
	}
	if held := graph.BehaviorOrders(); held != 3 {
		t.Errorf("asking for the body's order again left %d lists ordered, want 3", held)
	}
}

// The type an accept names resolves once per model: a later run of the action finds the
// reference and the definition the first one left, and adds none.
func TestRunningAnAcceptAgainGrowsNoTriggerTypeMemo(t *testing.T) {
	src := `package T {
		attribute def Ping;
		action run {
			first start;
			action wait accept p : Ping;
			done;
			succession first start then wait;
			succession first wait then done;
		}
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	run := oneSymbol(t, idx, "T::run")
	var types int
	for pass := 1; pass <= 3; pass++ {
		if _, _, err := ctx.ExecuteActionWithEvents(run, nil, map[string]Value{}, []Message{{SignalType: "Ping", TypedByAccept: true}}); err != nil {
			t.Fatal(err)
		}
		if pass == 1 {
			if types = len(ctx.model.triggerTypes); types == 0 {
				t.Fatal("the accept's type was not resolved")
			}
			continue
		}
		if len(ctx.model.triggerTypes) != types {
			t.Fatalf("run %d grew the memo: %d trigger types (was %d)", pass, len(ctx.model.triggerTypes), types)
		}
	}
}

// The flow of a block orders the statements of its node another flow's node runs in
// place, once, however often the block runs.
func TestFlowNodeStatementListsRunInPlaceAreOrderedByTheirFlow(t *testing.T) {
	src := `package T {
		private import ScalarValues::*;
		action run {
			out attribute total : Integer = 0;
			out attribute seen : Integer = 0;
			first start then step;
			action step {
				if true {
					action p { out v : Integer; assign v := 7; }
					assign total := p.v;
					assign seen := p.v;
				}
			}
			first step then done;
		}
	}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	sym := oneSymbol(t, idx, "T::run")
	graph, err := ctx.model.actionGraph(sym)
	if err != nil {
		t.Fatal(err)
	}
	var block *lower.ActionGraph
	for _, id := range graph.NodeIDs() {
		for _, stmt := range graph.BodyOf(id) {
			if branch, ok := stmt.(lower.If); ok {
				block = branch.Then.Graph
			}
		}
	}
	if block == nil {
		t.Fatal("the branch lowers to no flow of its own")
	}
	var node program.NodeID
	for _, id := range block.NodeIDs() {
		if block.StatementRun(id) && len(block.BodyOf(id)) == 2 {
			node = id
		}
	}
	if node == 0 {
		t.Fatal("the branch's flow has no node of the two statements")
	}
	for run := 1; run <= 2; run++ {
		if _, err := ctx.ExecuteAction(sym); err != nil {
			t.Fatal(err)
		}
		if held := block.InPlaceOrders(); held != 1 {
			t.Fatalf("after run %d the branch's flow has ordered %d lists run in place, want the node's one", run, held)
		}
	}
	body := block.BodyOf(node)
	if order := block.InPlaceOrder(node, graph, body); order == nil || order != block.InPlaceOrder(node, graph, body) || order.Len() != len(body) {
		t.Errorf("the node's order is %v, asked twice", order)
	}
	if held := block.InPlaceOrders(); held != 1 {
		t.Errorf("asking for the node's order again left %d lists ordered, want 1", held)
	}
}
