package parser

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Braces after an assignment's value are the assignment's own body, so the statement ends at
// their '}': an operator after them is refused, as the pilot implementation refuses it.
func TestAssignmentValueEndsAtItsBody(t *testing.T) {
	for _, rest := range []string{" + 1", " * 2", " == 1", " ?? 0", ".i", "->g()"} {
		t.Run(rest, func(t *testing.T) {
			p := newParser(`package K {
    calc def F { in a : ScalarValues::Integer; return : ScalarValues::Integer = a; }
    action def D {
        attribute x : ScalarValues::Integer;
        assign x := F { in a = 1; }` + rest + `;
    }
}`)
			file := p.ParseFile()
			if len(p.Diagnostics) == 0 {
				t.Fatal("got no diagnostic, want the operator after the body refused")
			}
			var found bool
			ast.Inspect(file, func(n ast.Node) bool {
				if assign, ok := n.(*ast.AssignmentActionNode); ok && !found {
					found = true
					if !assign.HasBody {
						t.Errorf("the braces were not read as the assignment's own body")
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
