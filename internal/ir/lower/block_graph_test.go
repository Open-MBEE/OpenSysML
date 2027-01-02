package lower

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A block declaring an action node is lowered to a flow of its own: the runs of
// statements and the action nodes between them are its nodes, in declaration
// order, each succeeded by the next.
func TestBlockDeclaringAnActionNodeIsLoweredToAFlow(t *testing.T) {
	graph := actionGraphFor(t, `
		action test {
			attribute total : Integer = 0;
			first start;
			action accumulate {
				while total < 3 {
					assign total := total + 1;
					assign total := total * 2;
					action bump {
						assign total := total + 1;
					}
					perform other;
					assign total := total - 1;
				}
			}
			done;
			succession first start then accumulate;
			succession first accumulate then done;
		}
	`)

	block := loopBodyOf(t, graph, "accumulate")
	if block.Graph == nil {
		t.Fatalf("loop body lowered to statements, want a flow of its own: %#v", block)
	}
	if len(block.Statements) != 0 {
		t.Errorf("loop body kept %d statements beside its flow", len(block.Statements))
	}

	flow := block.Graph
	if len(flow.decls()) != 4 {
		t.Fatalf("block flow has %d nodes, want 4: %#v", len(flow.decls()), flow.decls())
	}
	if flow.DeclOf(flow.initial) != flow.decls()[0] {
		t.Errorf("block flow starts at %T, want its first node %T", flow.DeclOf(flow.initial), flow.decls()[0])
	}
	for i := 0; i+1 < len(flow.decls()); i++ {
		successors := flow.at(flow.decls()[i]).edges
		if len(successors) != 1 || successors[0].target != flow.decls()[i+1] {
			t.Errorf("node %d succeeds to %v, want the node written after it", i, successors)
		}
	}
	if last := flow.at(flow.decls()[3]).edges; len(last) != 0 {
		t.Errorf("the last node succeeds to %v, want nothing", last)
	}

	// The two assignments written together are one step of the flow, so what the
	// first of them declares is in scope for the second.
	if !flow.at(flow.decls()[0]).statementRun {
		t.Errorf("the first node is not a run of statements: %#v", flow.decls()[0])
	}
	if got := len(flow.at(flow.decls()[0]).body); got != 2 {
		t.Errorf("the first node runs %d statements, want the 2 written together", got)
	}

	// The nested action declaration is a node performed in a frame of its own,
	// whose body holds its statements.
	if body := flow.at(flow.decls()[1]).body; len(body) != 1 {
		t.Errorf("nested action holds %d statements, want 1: %#v", len(body), body)
	} else if _, ok := body[0].(Assign); !ok {
		t.Errorf("nested action's statement lowered to %#v, want its assignment", body[0])
	}
	if flow.at(flow.decls()[1]).statementRun {
		t.Errorf("the nested action node is recorded as a run of statements")
	}

	// The `perform` is a node of the flow too, performed when the token reaches
	// it: a usage with no body of its own, naming the action it performs.
	if performed, ok := flow.decls()[2].(*ast.Usage); !ok || performed.Keyword != "perform" {
		t.Errorf("perform lowered to %#v, want the perform usage as a node", flow.decls()[2])
	}
	if body := flow.at(flow.decls()[2]).body; len(body) != 0 {
		t.Errorf("perform holds %d statements, want none: %#v", len(body), body)
	}

	// The action nodes the loop body declares are recorded as those of the node
	// running the loop, so a read of `bump.x` finds the node by name.
	declared := graph.at(nodeNamed(t, graph, "accumulate")).blockNodes
	if len(declared) != 2 || declared[0] != flow.decls()[1] || declared[1] != flow.decls()[2] {
		t.Errorf("accumulate declares block nodes %#v, want the nested action and the perform", declared)
	}
}

// A nested action declared in a block declares a flow of its own in turn, so a
// block's flow nests as deeply as the model writes it.
func TestBlockFlowNestsTwoLevels(t *testing.T) {
	graph := actionGraphFor(t, `
		action test {
			attribute total : Integer = 0;
			first start;
			action accumulate {
				while total < 3 {
					action outer {
						assign total := total + 1;
						action inner {
							assign total := total * 2;
						}
					}
				}
			}
			done;
			succession first start then accumulate;
			succession first accumulate then done;
		}
	`)

	block := loopBodyOf(t, graph, "accumulate")
	if block.Graph == nil {
		t.Fatalf("loop body lowered to statements, want a flow of its own: %#v", block)
	}
	outerNode := block.Graph.decls()[0]
	outer, ok := block.Graph.at(outerNode).body[0].(Block)
	if !ok {
		t.Fatalf("outer action lowered to %#v, want a block", block.Graph.at(outerNode).body[0])
	}
	if outer.Graph == nil {
		t.Fatalf("outer action lowered to statements, want a flow of its own: %#v", outer)
	}
	if len(outer.Graph.decls()) != 2 {
		t.Fatalf("outer flow has %d nodes, want the assignment and the nested action", len(outer.Graph.decls()))
	}
	innerNode := outer.Graph.decls()[1]
	if body := outer.Graph.at(innerNode).body; len(body) != 1 {
		t.Errorf("inner action holds %d statements, want 1: %#v", len(body), body)
	} else if _, ok := body[0].(Assign); !ok {
		t.Errorf("inner action's statement lowered to %#v, want its assignment", body[0])
	}

	// Each level records the nodes its blocks declare: the loop's body declares
	// outer, and outer's own flow declares inner.
	if declared := graph.at(nodeNamed(t, graph, "accumulate")).blockNodes; len(declared) != 1 || declared[0] != outerNode {
		t.Errorf("accumulate declares block nodes %#v, want outer alone", declared)
	}
	if declared := block.Graph.at(outerNode).blockNodes; len(declared) != 1 || declared[0] != innerNode {
		t.Errorf("outer declares block nodes %#v, want inner alone", declared)
	}
}

// A block stating an edge of its own runs that flow rather than statement-lowering it.
func TestBlockStatingItsOwnEdgeIsLoweredToAStatedFlow(t *testing.T) {
	graph := actionGraphFor(t, `
		action test {
			attribute total : Integer = 0;
			first start;
			action accumulate {
				while total < 3 {
					action a {
						assign total := total + 1;
					}
					action b {
						assign total := total + 1;
					}
					succession a then b;
				}
			}
			done;
			succession first start then accumulate;
			succession first accumulate then done;
		}
	`)

	block := loopBodyOf(t, graph, "accumulate")
	if block.Graph == nil || !block.Stated || block.Own {
		t.Fatalf("loop body = %#v, want a stated non-own flow", block)
	}
	if len(block.Graph.decls()) != 2 {
		t.Fatalf("stated flow has %d nodes, want 2: %#v", len(block.Graph.decls()), block.Graph.decls())
	}
	a, b := nodeNamed(t, block.Graph, "a"), nodeNamed(t, block.Graph, "b")
	if block.Graph.DeclOf(block.Graph.initial) != a {
		t.Errorf("stated flow initial = %T, want a", block.Graph.DeclOf(block.Graph.initial))
	}
	if next := block.Graph.at(a).edges; len(next) != 1 || next[0].target != b {
		t.Errorf("a successors = %#v, want b", next)
	}
	if len(block.Graph.at(b).edges) != 0 {
		t.Errorf("b successors = %#v, want none", block.Graph.at(b).edges)
	}
}

func TestBlockStatingACycleKeepsInitialUnset(t *testing.T) {
	graph := actionGraphFor(t, `
		action test {
			first start;
			action accumulate {
				while true {
					action a;
					action b;
					succession a then b;
					succession b then a;
				}
			}
			done;
			succession first start then accumulate;
			succession first accumulate then done;
		}
	`)

	block := loopBodyOf(t, graph, "accumulate")
	if block.Graph == nil || !block.Stated || block.Own {
		t.Fatalf("loop body = %#v, want a stated non-own flow", block)
	}
	if block.Graph.DeclOf(block.Graph.initial) != nil {
		t.Fatalf("cycle initial = %T, want nil", block.Graph.DeclOf(block.Graph.initial))
	}
}

func TestStatedBlockStartsAnUnsequencedStatementConcurrently(t *testing.T) {
	graph := actionGraphFor(t, `
		action test {
			attribute x : Integer = 0;
			first start;
			action accumulate {
				while true {
					action a;
					action b;
					assign x := 1;
					succession a then b;
				}
			}
			done;
			succession first start then accumulate;
			succession first accumulate then done;
		}
	`)

	block := loopBodyOf(t, graph, "accumulate")
	if block.Graph == nil || !block.Stated || block.Own {
		t.Fatalf("loop body = %#v, want a stated non-own flow", block)
	}
	if block.Graph.Invalid != nil {
		t.Fatalf("stated flow error = %v, want none", block.Graph.Invalid)
	}
	starts := block.Graph.Starts()
	if len(starts) != 2 {
		t.Fatalf("starts = %v, want a and the assignment", starts)
	}
	if usage, ok := starts[0].(*ast.Usage); !ok || usage.Ident.Name != "a" {
		t.Errorf("first start = %#v, want a", starts[0])
	}
	if _, ok := starts[1].(*ast.AssignmentActionNode); !ok {
		t.Errorf("second start = %T, want the assignment", starts[1])
	}
}

func TestStatedFlowInIfBranchInsideLoop(t *testing.T) {
	graph := actionGraphFor(t, `
		action test {
			first start;
			action accumulate {
				while true {
					if true {
						action d;
						action e;
						succession e then d;
					}
				}
			}
			done;
			succession first start then accumulate;
			succession first accumulate then done;
		}
	`)

	body := loopBodyOf(t, graph, "accumulate")
	if len(body.Statements) != 1 {
		t.Fatalf("loop body statements = %#v, want if", body.Statements)
	}
	ifStmt, ok := body.Statements[0].(If)
	if !ok {
		t.Fatalf("loop body statement = %T, want If", body.Statements[0])
	}
	if ifStmt.Then.Graph == nil || !ifStmt.Then.Stated || ifStmt.Then.Own {
		t.Fatalf("if branch = %#v, want a stated non-own flow", ifStmt.Then)
	}
	e, d := nodeNamed(t, ifStmt.Then.Graph, "e"), nodeNamed(t, ifStmt.Then.Graph, "d")
	if ifStmt.Then.Graph.DeclOf(ifStmt.Then.Graph.initial) != e {
		t.Errorf("if branch initial = %T, want e", ifStmt.Then.Graph.DeclOf(ifStmt.Then.Graph.initial))
	}
	if next := ifStmt.Then.Graph.at(e).edges; len(next) != 1 || next[0].target != d {
		t.Errorf("e successors = %#v, want d", next)
	}
}

// A nested action's parameters are features of its performance, recorded with
// the values their declarations give them, and no statement of its body.
func TestNestedActionParametersAreLowered(t *testing.T) {
	graph := actionGraphFor(t, `
		action test {
			attribute total : Integer = 0;
			first start;
			action accumulate {
				for i in 1..3 {
					action bump {
						in stride = 2;
						out reached : Integer;
						assign total := total + stride;
						out result = total;
					}
				}
			}
			done;
			succession first start then accumulate;
			succession first accumulate then done;
		}
	`)

	block := loopBodyOf(t, graph, "accumulate")
	if block.Graph == nil {
		t.Fatalf("loop body lowered to statements, want a flow of its own: %#v", block)
	}
	nested := block.Graph.decls()[0]
	body := block.Graph.at(nested).body
	if len(body) != 1 {
		t.Fatalf("nested action holds %d statements, want its one assignment: %#v", len(body), body)
	}
	if assigned, ok := body[0].(Assign); !ok || assigned.Target != "total" {
		t.Errorf("nested action's statement lowered to %#v, want the assignment to total", body[0])
	}
	features := block.Graph.at(nested).features
	if len(features) != 3 {
		t.Fatalf("nested action declares %d features, want stride, reached and result: %#v", len(features), features)
	}
	for i, want := range []struct {
		name      string
		direction ast.FeatureDirection
		valued    bool
	}{{"stride", ast.DirIn, true}, {"reached", ast.DirOut, false}, {"result", ast.DirOut, true}} {
		got := features[i]
		if got.Name != want.name || got.Direction != DirectionOf(want.direction) || (got.value != nil) != want.valued {
			t.Errorf("feature %d lowered to %#v, want %s %s valued=%v", i, got, want.direction, want.name, want.valued)
		}
	}
}

func TestBlockBindingsAndFlowsAtItsNodesPinsAreLoweredIntoItsFlow(t *testing.T) {
	graph := actionGraphFor(t, `
		action test {
			attribute total : Integer = 0;
			first start;
			action accumulate {
				for i in 1..3 {
					bind dbl.a = i;
					action dbl { in a : Integer; out sum : Integer; assign sum := a + a; }
					flow dbl.sum to acc.n;
					action acc { in n : Integer; assign total := total + n; }
					bind acc = total;
				}
			}
			done;
			succession first start then accumulate;
			succession first accumulate then done;
		}
	`)

	block := loopBodyOf(t, graph, "accumulate")
	if block.Graph == nil {
		t.Fatalf("loop body lowered to statements, want a flow of its own: %#v", block)
	}
	flow := block.Graph
	var actions []ast.Node
	for _, node := range flow.decls() {
		if !flow.at(node).statementRun {
			actions = append(actions, node)
		}
	}
	if len(actions) != 2 {
		t.Fatalf("block flow holds %d action nodes, want dbl and acc: %#v", len(actions), actions)
	}
	dbl, acc := actions[0], actions[1]
	if len(flow.Bindings) != 1 || flow.Bindings[0].node != dbl || flow.Bindings[0].Pin != "a" {
		t.Errorf("block flow lowered bindings %#v, want the one at dbl.a", flow.Bindings)
	}
	flows := flow.at(dbl).flows
	if len(flows) != 1 || flows[0].SourcePin != "sum" || flows[0].target != acc || flows[0].TargetPin != "n" {
		t.Errorf("block flow lowered object flows %#v, want dbl.sum to acc.n", flows)
	}
	var unsupported []Unsupported
	for _, node := range flow.decls() {
		if !flow.at(node).statementRun {
			continue
		}
		for _, stmt := range flow.at(node).body {
			if u, ok := stmt.(Unsupported); ok {
				unsupported = append(unsupported, u)
			}
		}
	}
	if len(unsupported) != 1 || !strings.Contains(unsupported[0].Description, "names an action node but no pin of it") {
		t.Errorf("block flow reports %#v, want the binding at acc itself as unsupported", unsupported)
	}
}

// A block-declared action stating a flow of its own (`first`, a succession) owns
// that flow as a subflow of the block's graph, as a node of the action's flow
// would, rather than lowering its flow constructs to unsupported statements.
func TestBlockNodeStatingItsOwnFlowOwnsASubflow(t *testing.T) {
	graph := actionGraphFor(t, `
		action test {
			attribute total : Integer = 0;
			first start;
			action accumulate {
				for i in 1..3 {
					action step {
						out v : Integer;
						first start;
						then action one { out w : Integer; assign w := i; }
						succession one then two;
						action two { assign v := one.w + 1; }
						then done;
					}
					assign total := total + step.v;
				}
			}
			done;
			succession first start then accumulate;
			succession first accumulate then done;
		}
	`)

	flow := loopBodyOf(t, graph, "accumulate").Graph
	if flow == nil {
		t.Fatal("loop body lowered to statements, want a flow of its own")
	}
	step := nodeNamed(t, flow, "step")
	sub, owns := flowSubflows(flow)[step]
	if !owns || sub == nil {
		t.Fatalf("step owns no subflow: %#v", flowSubflows(flow))
	}
	if sub.Err != nil {
		t.Fatalf("step's own flow failed to lower: %v", sub.Err)
	}
	if len(flow.at(step).body) != 0 {
		t.Errorf("step lowered statements %#v beside its own flow", flow.at(step).body)
	}
	if len(flow.at(step).features) != 1 || flow.at(step).features[0].Name != "v" {
		t.Errorf("step declares features %#v, want its pin v", flow.at(step).features)
	}
	if sub.Graph.DeclOf(sub.Graph.initial) == nil {
		t.Fatal("step's own flow has no initial node")
	}
	one, two := nodeNamed(t, sub.Graph, "one"), nodeNamed(t, sub.Graph, "two")
	if next := sub.Graph.at(one).edges; len(next) != 1 || next[0].target != two {
		t.Errorf("one succeeds to %v, want two", next)
	}
	if len(sub.Graph.at(one).features) != 1 || sub.Graph.at(one).features[0].Name != "w" {
		t.Errorf("one declares features %#v, want its pin w", sub.Graph.at(one).features)
	}
	if next := sub.Graph.at(two).edges; len(next) != 1 {
		t.Errorf("two succeeds to %v, want done", next)
	} else if _, done := next[0].target.(*ast.FinalNode); !done {
		t.Errorf("two succeeds to %T, want the final node", next[0].target)
	}
}

// loopBodyOf returns the block the named action node's loop runs.
func loopBodyOf(t *testing.T, graph *ActionGraph, node string) Block {
	t.Helper()
	body := graph.at(nodeNamed(t, graph, node)).body
	if len(body) != 1 {
		t.Fatalf("action node %s lowered to %d statements, want the loop", node, len(body))
	}
	loop, ok := body[0].(Loop)
	if !ok {
		t.Fatalf("action node %s lowered to %#v, want a loop", node, body[0])
	}
	return loop.Body
}
