package lower

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A body ordering its statements declares the attributes its flow holds; the flow that is a
// calculation's own body declares none, its parameters and attributes being the calculation's.
func TestBlockDeclarations(t *testing.T) {
	graph := newFlowDraft(nil)
	graph.Attributes = []Attribute{{Name: "v", Node: &ast.Usage{}}}
	flow := graph.seal()
	nested := Block{Graph: flow, Stated: true}.Declarations()
	if len(nested) != 1 || nested[0].(Declare).Name != "v" {
		t.Fatalf("nested block declares %v, want v", nested)
	}
	if own := (Block{Graph: flow, Own: true, Stated: true}).Declarations(); len(own) != 0 {
		t.Fatalf("own flow declares %v, want nothing", own)
	}
}
