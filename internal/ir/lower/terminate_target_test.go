package lower

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
)

// A terminate naming an action node records the node's name and where it was declared,
// which is how the flow holding that node names it; one naming none records nothing.
func TestTerminateRecordsTheNodeItNames(t *testing.T) {
	graph := identityActionGraph(t, `
		action test {
			first start;
			then action 'c 1';
			then action c2 { terminate 'c 1'; }
			then action c3 { terminate; }
			then done;
		}
	`)
	named := terminateOf(t, graph, "c2")
	if named.Terminates != TerminateNode || named.Terminated.Name != "c 1" {
		t.Fatalf("terminate c1 lowered to %v naming %q, want the node c1", named.Terminates, named.Terminated.Name)
	}
	id, ok := graph.NodeAt(named.Terminated)
	if !ok || id != graph.ids[nodeNamed(t, graph, "c 1")] {
		t.Errorf("NodeAt(%v) = %d, %v, want the node c1", named.Terminated, id, ok)
	}
	if !graph.Origins[id].SameDeclaration(named.Terminated) {
		t.Errorf("the flow names c1 %v, the terminate %v", graph.Origins[id], named.Terminated)
	}
	bare := terminateOf(t, graph, "c3")
	if bare.Terminates != TerminateContaining || bare.Terminated != (program.Origin{}) {
		t.Errorf("a bare terminate lowered to %v naming %v, want the containing action and no node", bare.Terminates, bare.Terminated)
	}
	if _, ok := graph.NodeAt(bare.Terminated); ok {
		t.Error("NodeAt found a node for the zero origin")
	}
}

func terminateOf(t *testing.T, graph *ActionGraph, node string) Effect {
	t.Helper()
	body := graph.at(nodeNamed(t, graph, node)).body
	if len(body) != 1 {
		t.Fatalf("%s lowered to %d statements, want 1", node, len(body))
	}
	effect, ok := body[0].(Effect)
	if !ok || effect.Kind != EffectTerminate {
		t.Fatalf("%s lowered to %#v, want a terminate effect", node, body[0])
	}
	return effect
}
