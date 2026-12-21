package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// TestCanonicalStateSpellsHeldAndNestedDeliveriesByNode: a held or nested delivery is spelled
// by its node's position and label in the flow, or by where a node of another flow was written.
func TestCanonicalStateSpellsHeldAndNestedDeliveriesByNode(t *testing.T) {
	ctx, sym := loadAction(t, `package test {
	action def A {
		action target { in v : Integer; action inner { in v : Integer; } }
		action other { in v : Integer; }
	}
}`, "A")
	exec := mustActionExecutor(t, ctx, sym)
	graph := exec.Graph()
	target, other := actionNodeNamed(t, exec, "target"), actionNodeNamed(t, exec, "other")
	at := refOf(graph, target)
	subflow := graph.SubflowOf(at.ID)
	if subflow == nil || subflow.Graph == nil {
		t.Fatalf("target has no flow of its own")
	}
	elsewhere := NodeRef{Graph: subflow.Graph, ID: subflow.Graph.NodeIDs()[0]}
	inner := elsewhere.Node()
	here := fmt.Sprintf("%d:target", at.ID-1)

	s := &stateSpeller{labels: make(map[*actionFrame]string)}
	spell := func(perf *actionFrame) string {
		s.labels[perf] = "action"
		return s.frame(perf)
	}
	value := Value{Kind: ValConst, Const: semantics.IntValue(7)}
	held := spell(&actionFrame{graph: graph, held: map[NodeRef]map[string][]nodeObject{
		at: {"v": {{value: value, flow: lower.FlowKey{Source: at.ID, Index: 2}}}},
	}})
	if want := fmt.Sprintf(" held{%s.v = 7 by %d#2}", here, at.ID-1); !strings.Contains(held, want) {
		t.Errorf("held value spelled %q, want it to hold %q", held, want)
	}
	nested := spell(&actionFrame{graph: graph, nested: map[NodeRef][]nestedDelivery{
		at: {{path: []ast.Node{inner}, pin: "v", value: value}},
	}})
	if want := fmt.Sprintf(" nested{%s.inner.v = 7}", here); !strings.Contains(nested, want) {
		t.Errorf("nested delivery spelled %q, want it to hold %q", nested, want)
	}

	foreign := spell(&actionFrame{graph: graph, held: map[NodeRef]map[string][]nodeObject{
		elsewhere: {"v": {{value: value}}},
	}})
	if want := " held{" + nodeKey(elsewhere.Node()) + ".v = 7"; !strings.Contains(foreign, want) {
		t.Errorf("a node of another flow spelled %q, want it to hold %q", foreign, want)
	}
	if spell(&actionFrame{graph: graph, held: map[NodeRef]map[string][]nodeObject{
		refOf(graph, other): {"v": {{value: value}}},
	}}) == held {
		t.Errorf("values held by two nodes spell alike: %s", held)
	}
}
