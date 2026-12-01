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

// Braces that do not open with a parameter are the assignment's own body, whatever the value
// names: the statement ends at their '}', and each member in them is read as a member.
func TestAssignmentBodyAfterNamedValue(t *testing.T) {
	for _, tc := range []struct {
		statement string
		members   int
	}{
		{"assign x := F { doc A /* a */ doc B /* b */ }", 2},
		{"assign x := F { action { in q; } }", 1},
		{"assign x := x { in p; doc A /* one */ doc B /* two */ }", 3},
		{"assign x := x { in p; doc /* one */ doc /* two */ }", 3},
		{"assign x := x { in p; comment A /* one */ comment B /* two */ }", 3},
		{"assign x := x { in p; action { in q; } }", 2},
	} {
		t.Run(tc.statement, func(t *testing.T) {
			p := newParser("package K {\n calc def F { in a; return r; }\n action def D {\n  attribute x;\n  " + tc.statement + "\n }\n}")
			file := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("got diagnostics %v, want none", p.Diagnostics)
			}
			var found bool
			ast.Inspect(file, func(n ast.Node) bool {
				if assign, ok := n.(*ast.AssignmentActionNode); ok && !found {
					found = true
					if !assign.HasBody || len(assign.Members) != tc.members {
						t.Errorf("got body %v with %d members, want %d", assign.HasBody, len(assign.Members), tc.members)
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
