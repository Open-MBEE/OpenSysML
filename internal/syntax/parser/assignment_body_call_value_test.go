package parser

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Braces after an assignment's value are the assignment's own body, so the statement ends at
// their '}': an operator after them is refused, as the pilot implementation refuses it.
func TestAssignmentValueEndsAtItsBody(t *testing.T) {
	// A ';' or `else` after the body is as stray as an operator: the pilot answers
	// `no viable alternative at input ';'` to `assign x := F { in a = 1; };`.
	for _, rest := range []string{" + 1", " * 2", " == 1", " ?? 0", ".i", "->g()", "", " else 0"} {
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

// No name in an assignment's value is invoked with a bare body, in a conditional, in parentheses or
// in an argument either; the pilot answers `missing 'else' at '{'` and `missing ')' at '{'`.
func TestAssignmentValueNamesNoBodyCall(t *testing.T) {
	for _, tc := range []struct {
		value string
		clean bool
	}{
		{"F { in a = 1; i };", false},
		{"if x > 0 ? F { in a = 1; } else 0;", false},
		{"if x > 0 ? F { in a = 1; a } else 0;", false},
		{"if x > 0 ? 0 else F { in a = 1; };", false},
		{"(F { in a = 1; });", false},
		{"if x > 0 ? (F { in a = 1; a }) else 0;", false},
		{"F(F { in a = 1; a });", false},
		{"F({ in a = 1; F { in b = 1; b } });", false},
		{"F({ in a = 1; a });", true},
		{"F({ in a = 1; });", true},
		{"if x > 0 ? F({ in a = 1; a }) else 0;", true},
		{"if x > 0 ? { in a : ScalarValues::Integer; a } else 0;", true},
		{"x->F { in a = 1; a };", true},
		{"F(1);", true},
		{"F(a = 1);", true},
	} {
		for _, head := range []string{"assign", "action n assign"} {
			t.Run(head+" "+tc.value, func(t *testing.T) {
				p := newParser("package K {\n calc def F { in a : ScalarValues::Integer; return : ScalarValues::Integer = a; }\n" +
					" action def D {\n  attribute x : ScalarValues::Integer;\n  " + head + " x := " + tc.value + "\n }\n}")
				p.ParseFile()
				if clean := len(p.Diagnostics) == 0; clean != tc.clean {
					t.Errorf("got diagnostics %v, want clean %v", p.Diagnostics, tc.clean)
				}
			})
		}
	}
}

// No name is invoked with a bare body: braces after a name are the body of the declaration the
// name is a value in, as the pilot reads them, so they hold what a declaration's body holds.
func TestNameIsNotInvokedWithBareBody(t *testing.T) {
	const call = "G { in i : ScalarValues::Integer; i }"
	for _, tc := range []struct {
		statement string
		// clean is whether the pilot's parser reads the statement.
		clean bool
	}{
		{"attribute a = x { in a = 1; }", true},
		{"attribute a = G { in a = 1; }", true},
		{"attribute a = 1 + G { in a = 1; }", true},
		{"attribute a = G { in a = 1; };", false},
		{"attribute a = " + call, false},
		{"attribute a = G({ in a = 1; });", true},
		{"attribute a = G({ in i : ScalarValues::Integer; i });", true},
		{"assign x := F({ attribute a = x { in a = 1; } });", true},
		{"assign x := F({ attribute a = x { in a = 1; } a });", true},
		{"assign x := F({ attribute a = G { in a = 1; } a });", true},
		{"assign x := F({ attribute a = G { in a = 1; }; 1 });", false},
		{"assign x := F({ attribute a = " + call + "; a });", false},
		{"assign x := if x > 0 ? { attribute a = G { in a = 1; }; 1 } else 0;", false},
		{"assign x := F({ F({ attribute a = G { in a = 1; }; 1 }) });", false},
		{"assign x := F({ attribute a { attribute c = G { in a = 1; }; } 1 });", false},
		{"assign x := F({ attribute a = G({ in a = 1; }); });", true},
		{"assign x := F({ attribute a = G({ in i : ScalarValues::Integer; i }); a });", true},
		{"assign x := (1, 2)->ControlFunctions::collect { in k; attribute a = G({ in i; i }); a };", true},
	} {
		t.Run(tc.statement, func(t *testing.T) {
			p := newParser("package K {\n calc def F { in g; return r; }\n calc def G { in h; return r; }\n action def D {\n  attribute x;\n  " + tc.statement + "\n }\n}")
			file := p.ParseFile()
			if clean := len(p.Diagnostics) == 0; clean != tc.clean {
				t.Errorf("got diagnostics %v, want clean %v", p.Diagnostics, tc.clean)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				if inv, ok := n.(*ast.InvocationExpr); ok && inv.BareArgument && inv.Operand == nil {
					t.Errorf("%s is invoked with a bare body", inv.Type.Text())
				}
				return true
			})
		})
	}
	// In a body's result `G { … }` is a member named G with no kind, as the pilot reads it, so it
	// parses where the body may end there and is refused where a result must follow.
	for _, tc := range []struct {
		value   string
		refused bool
	}{
		{"F({ in k; " + call + " })", true},
		{"F({ G { in a = 1; }.i + 1 })", true},
		{"F({ G { in a = 1; } })", false},
		{"F({ in k; G { in a = 1; } })", false},
		{"F({ G { in a = 1; } 1 })", false},
		{"if x > 0 ? F({ G { in a = 1; } }) else 0", false},
		{"if x > 0 ? { G { in a = 1; } } else 0", false},
	} {
		for _, head := range []string{"assign", "action n assign"} {
			p := newParser("package K {\n action def D {\n  attribute x;\n  " + head + " x := " + tc.value + ";\n }\n}")
			file := p.ParseFile()
			if refused := len(p.Diagnostics) != 0; refused != tc.refused {
				t.Errorf("%s x := %s: got diagnostics %v, want refused %v", head, tc.value, p.Diagnostics, tc.refused)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				if inv, ok := n.(*ast.InvocationExpr); ok && inv.BareArgument && inv.Operand == nil {
					t.Errorf("%s x := %s: %s is invoked with a bare body", head, tc.value, inv.Type.Text())
				}
				return true
			})
		}
	}
}
