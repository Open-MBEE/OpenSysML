package parser

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A body a name is invoked with stays that call's argument when the assignment's value goes on
// after it: the braces are not the assignment's own body, and the statement ends at its ';'.
func TestAssignmentValueGoesOnAfterBodyCall(t *testing.T) {
	for _, value := range []string{
		"F { in a = 1; } + 1",
		"F { in a = 1; } * 2",
		"F { in a = 1; } == 1",
		"F { in a = 1; } ?? 0",
		"F { in a = 1; }.i",
		"F { in a = 1; }->g()",
		"F { in a = 1; }#(1)",
		"F { in a = 1; } and x",
		"F { in a = 1; } @@ T",
	} {
		t.Run(value, func(t *testing.T) {
			p := newParser(`package K {
    calc def F { in a : ScalarValues::Integer; return : ScalarValues::Integer = a; }
    action def D {
        attribute x : ScalarValues::Integer;
        assign x := ` + value + `;
    }
}`)
			file := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("got diagnostics %v, want none", p.Diagnostics)
			}
			var found bool
			ast.Inspect(file, func(n ast.Node) bool {
				if assign, ok := n.(*ast.AssignmentActionNode); ok {
					found = true
					if assign.HasBody {
						t.Errorf("the braces were read as the assignment's own body")
					}
					if got := assign.Value.Span().Len; got != len(value) {
						t.Errorf("the value spans %d bytes, want the %d of %q", got, len(value), value)
					}
				}
				return true
			})
			if !found {
				t.Fatal("no assignment was parsed")
			}
		})
	}
}
