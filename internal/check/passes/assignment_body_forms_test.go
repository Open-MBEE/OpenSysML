package passes

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Every way an assignment or send statement meets a `{`: its own body, a body in the argument list its
// value's name is invoked with, comments and documentation around either, nesting, and a conditional value.
func TestAssignmentBodyForms(t *testing.T) {
	const call = "pick({ in i : ScalarValues::Integer; i })"
	deep := strings.Repeat("assign x := x { in p; action a { ", 40) + "action z;" + strings.Repeat(" } }", 40)
	deepNamed := strings.Repeat("assign x := x { in p; action n ", 40) + "assign x := x { in p; }" + strings.Repeat(" }", 40)
	cases := []struct{ name, statement string }{
		{"bare, no body", "assign x := 1;"},
		{"bare, empty body", "assign x := x { }"},
		{"bare, compound value", "assign x := x + x { in item sample; }"},
		{"bare, parameter", "assign x := x { in item sample; }"},
		{"bare, parameter then documentation", "assign x := x { in p; doc /* note */ }"},
		{"bare, parameter then named documentation", "assign x := x { in p; doc Detail /* note */ }"},
		{"bare, parameter then short-named documentation", "assign x := x { in p; doc <d> Detail /* note */ }"},
		{"bare, parameter then named comment", "assign x := x { in p; comment Note /* note */ }"},
		{"bare, named documentation then a comment", "assign x := x { doc Detail /* note */ /* after */ }"},
		{"bare, parameter then two named documentations", "assign x := x { in p; doc A /* one */ doc B /* two */ }"},
		{"bare, parameter then two documentations", "assign x := x { in p; doc /* one */ doc /* two */ }"},
		{"bare, parameter then two named comments", "assign x := x { in p; comment A /* one */ comment B /* two */ }"},
		{"bare, parameter then documentation, a comment and a documentation", "assign x := x { in p; doc A /* one */ /* note */ doc B /* two */ }"},
		{"named, parameter then two named documentations", "action n assign x := x { in p; doc A /* one */ doc B /* two */ }"},
		{"bare, parameter then an unnamed action with a body", "assign x := x { in p; action { in q; } }"},
		{"bare, unnamed action with a body", "assign x := x { action { in q; } }"},
		{"named, parameter then an unnamed action with a body", "action n assign x := x { in p; action { in q; } }"},
		{"bare, parameter then an unnamed typed action with a body", "assign x := x { in p; action : A { in tgt = tgt; } }"},
		{"named, parameter then named documentation", "action n assign x := x { in p; doc Detail /* note */ }"},
		{"bare, parameter then comment member", "assign x := x { in p; comment /* note */ }"},
		{"bare, parameter then block comment", "assign x := x { in p; /* note */ }"},
		{"bare, parameter then line comment", "assign x := x { in p; // note\n }"},
		{"bare, comment then parameter", "assign x := x { /* note */ in p; }"},
		{"bare, documentation then parameter", "assign x := x { doc /* note */ in p; }"},
		{"bare, parameter then action", "assign x := x { in p; action a { action b; } }"},
		{"bare, parameter then succession", "assign x := x { in p; action a; action c; first a then c; }"},
		{"bare, parameter with a body", "assign x := x { in item sample { doc /* note */ } }"},
		{"bare, control node", "assign x := 3 { action a; action c; fork f; first a then f; first f then c; }"},
		{"bare, comment before the body", "assign x := x /* note */ { in p; }"},
		{"bare, comment before the value", "assign x := /* note */ x { in p; }"},
		{"named, parameter", "action n assign x := x { in item sample; }"},
		{"named, parameter then documentation", "action n assign x := x { in p; doc /* note */ }"},
		{"named, comment before assign", "action n /* note */ assign x := x { in p; doc /* note */ }"},
		{"named, line comment before assign", "action n // note\n assign x := 1 { action a; action c; first a then c; }"},
		{"named, typed, comment before assign", "action n : A /* note */ assign x := 1;"},
		{"named send, comment before send", "action n /* note */ send m to tgt { in m : Sig; }"},
		{"named send, two comments before send", "action n /* a */ /* b */ send m to tgt { in m : Sig; }"},
		{"named send, line comment before send", "action n // note\n send m to tgt { in m : Sig; }"},
		{"named send, comment after send", "action n send /* note */ m to tgt { in m : Sig; }"},
		{"named send, comment before the body", "action n send m to tgt /* note */ { in m : Sig; }"},
		{"named send, comment in the body", "action n send m to tgt { /* note */ in m : Sig; /* note */ }"},
		{"bare send, body", "send new Sig() to tgt { action a; action c; first a then c; }"},
		{"body call", "assign x := " + call + ";"},
		{"body call, own body", "assign x := " + call + " { doc /* note */ }"},
		{"body call, own body with a parameter", "assign x := " + call + " { in p; doc /* note */ }"},
		{"body call, member before the result", "assign x := pick({ in i : ScalarValues::Integer; attribute k = i; k + 1 });"},
		{"body call, body call as the result", "assign x := pick({ in i : ScalarValues::Integer; pick({ in j : ScalarValues::Integer; j }) });"},
		{"body call, comment before the result", "assign x := pick({ in i : ScalarValues::Integer; /* note */ i });"},
		{"body call, then an operator", "assign x := " + call + " + 1;"},
		{"body call, after an operator", "assign x := 1 + " + call + ";"},
		{"body call, parenthesized", "assign x := (" + call + ");"},
		{"named, body call", "action n assign x := " + call + ";"},
		{"if, body call before else", "assign x := if c ? " + call + " else 0;"},
		{"if, body call after else", "assign x := if c ? 0 else " + call + ";"},
		{"if, body call on both sides", "assign x := if c ? " + call + " else " + call + ";"},
		{"if, body call on both sides, own body", "assign x := if c ? " + call + " else " + call + " { in p; doc /* note */ }"},
		{"if, parenthesized body call", "assign x := if c ? (" + call + ") else 0;"},
		{"if, nested if with a body call", "assign x := if c ? (if c ? " + call + " else 1) else 0;"},
		{"if, name before else, own body", "assign x := if c ? x else x { in p; }"},
		{"named, if with a body call", "action n assign x := if c ? " + call + " else 0;"},
		{"if action, assignment bodies in both branches", "if c { assign x := x { in p; doc /* note */ } } else { assign x := " + call + "; }"},
		{"transition effect", "state st { state s1; state s2; transition first s1 do assign x := x { in p; doc /* note */ } then s2; }"},
		{"body call with no result", "assign x := pick({ in i : ScalarValues::Integer; });"},
		{"body call with no result, parenthesized", "assign x := (pick({ in i : ScalarValues::Integer; }));"},
		{"if, body call with no result before else", "assign x := if x > 0 ? pick({ in i : ScalarValues::Integer; }) else 0;"},
		{"if, body call with no result after else", "assign x := if x > 0 ? 0 else pick({ in i : ScalarValues::Integer; });"},
		{"named, body call with no result", "action n assign x := pick({ in i : ScalarValues::Integer; });"},
		{"if, body before else", "assign x := if c ? { in i : ScalarValues::Integer; i } else 0;"},
		{"body call after an arrow", "assign x := (1, 2)->ControlFunctions::collect { in i : ScalarValues::Integer; i + 1 };"},
		{"parenthesized invocation", "assign x := pick(1);"},
		{"own body, then prefix metadata", "assign x := x { in p; } #M action after;"},
		{"own body, then a metadata annotation", "assign x := x { in p; } @M;"},
		{"nested forty deep", deep},
		{"nested forty deep through named assignments", deepNamed},
	}
	model := func(statement string) string {
		return "package R {\n part def P;\n attribute def Sig;\n metadata def M;\n" +
			" calc def pick { in g; return : ScalarValues::Integer; }\n" +
			" calc def holds { in g; return : ScalarValues::Boolean; }\n" +
			" action def A {\n  in part tgt : P;\n  attribute x : ScalarValues::Integer;\n" +
			"  attribute c : ScalarValues::Boolean;\n  " + statement + "\n }\n}\n"
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := model(tc.statement)
			p := parser.New(source.New("t.sysml", []byte(src)))
			p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("%s\ngot syntax errors %v, want none", tc.statement, p.Diagnostics)
			}
			if errs := w8cLibraryErrorsIn(t, "t.sysml", src); len(errs) != 0 {
				t.Errorf("%s\ngot errors %q, want none", tc.statement, errs)
			}
		})
	}
	// No name in an assignment's value is invoked with a bare body: the braces after it are the
	// assignment's own body, as the pilot implementation 2026-09.1 reads them.
	const bare = "pick { in i : ScalarValues::Integer; i }"
	for _, statement := range []string{
		"assign x := " + bare + ";",
		"assign x := pick { in i : ScalarValues::Integer; };",
		"assign x := (" + bare + ");",
		"assign x := 1 + " + bare + ";",
		"assign x := " + bare + " + 1;",
		"assign x := if c ? " + bare + " else 0;",
		"assign x := if c ? 0 else " + bare + ";",
		"assign x := if c ? (" + bare + ") else 0;",
		"assign x := if c ? pick { in i : ScalarValues::Integer; } else 0;",
		"assign x := pick({ in i : ScalarValues::Integer; " + bare + " });",
		"assign x := pick(" + bare + ");",
		"action n assign x := " + bare + ";",
		"action n assign x := if c ? " + bare + " else 0;",
		"state st { state s1; state s2; transition first s1 do assign x := " + bare + " then s2; }",
	} {
		t.Run("refused: "+statement, func(t *testing.T) {
			p := parser.New(source.New("t.sysml", []byte(model(statement))))
			p.ParseFile()
			if len(p.Diagnostics) == 0 {
				t.Errorf("%s\ngot no syntax error, want the body call refused", statement)
			}
		})
	}
	// An attribute's value names no body call either: the braces are the attribute's own body.
	for _, statement := range []string{
		"attribute y : ScalarValues::Integer = " + bare + ";",
		"attribute y : ScalarValues::Integer = if c ? " + bare + " else 0;",
	} {
		t.Run("attribute: "+statement, func(t *testing.T) {
			p := parser.New(source.New("t.sysml", []byte(model(statement))))
			p.ParseFile()
			if len(p.Diagnostics) == 0 {
				t.Errorf("%s\ngot no syntax error, want the body call refused", statement)
			}
		})
	}
}
