package parser

import (
	"strings"
	"testing"
)

// A body parameter's braces are its own body and end it, so `in k = G {};` invokes nothing and
// its ';' is refused with the argument form named; the pilot refuses the same text.
func TestBodyParameterBodyTakesNoSemicolon(t *testing.T) {
	const stray = "unexpected ';' after a body parameter's body"
	for _, tc := range []struct {
		name, statement string
		// want is a part of the first diagnostic, or empty where the statement parses.
		want string
	}{
		{"assignment", "assign x := F({ in k = G {}; k });", stray},
		{"named assignment", "action n assign x := F({ in k = G {}; k });", stray},
		{"conditional body", "assign x := if b ? { in k = G {}; k } else 0;", stray},
		{"attribute value", "attribute z = F({ in k = G {}; k });", stray},
		{"no value", "assign x := F({ in k {}; k });", stray},
		{"attribute value, no value", "attribute z = F({ in k {}; k });", stray},
		{"stated body", "assign x := F({ in k { doc /* d */ }; k });", stray},
		{"attribute in body", "assign x := F({ attribute a = G {}; });", ""},
		{"attribute in body, then a result", "assign x := F({ attribute a = G {}; a });", "expected"},
		{"assignment body parameter", "assign x := 1 { in p = G {}; }", "expected"},
		{"assignment value", "assign x := G {};", "expected"},
		{"action parameter", "action m { in k = G {}; }", "expected"},
		{"parenthesized", "assign x := F({ in k = G({}); k });", ""},
		{"no arguments", "assign x := F({ in k = G(); k });", ""},
		{"body with a parameter", "assign x := F({ in k = G { in a = 1; }; k });", stray},
		{"body with a parameter, feature value", "assign x := F({ in k = x { in a; }; k });", stray},
		{"body with a parameter, attribute value", "attribute z = F({ in k = x { in a; }; k });", stray},
		{"body with a parameter, no semicolon", "assign x := F({ in k = x { in a; } k });", ""},
		{"body with a valued parameter, no semicolon", "assign x := F({ in k = x { in a = 1; } k });", ""},
		{"body with a parameter, no value", "assign x := F({ in k { in a; } k });", ""},
		{"body with a parameter in an attribute value", "attribute z = F({ in k = x { in a; } k });", ""},
		{"body with a parameter after an operator", "assign x := F({ in k = 1 + x { in a; } k });", ""},
		{"parenthesized body call", "assign x := F({ in k = G({ in a = 1; }); k });", ""},
		{"attribute in a parameter value's body", "assign x := F({ in k = G({ attribute a = G({ in i; i }); a }); k });", ""},
		{"empty body, no semicolon", "assign x := F({ in k = G {} k });", ""},
		{"semicolon before the body's end, after a parameter's body", "assign x := F({ in k = x { in a = 1; }; });", ""},
		{"semicolon before the body's end, after a member's body", "assign x := F({ attribute a = x { in a = 1; }; });", ""},
		{"semicolon before the body's end, after an empty body", "assign x := F({ attribute a { }; });", ""},
		{"semicolon before the body's end, after a member", "assign x := F({ attribute a; ; });", ""},
		{"semicolon alone", "assign x := F({ ; });", ""},
		{"semicolon before the body's end, in an attribute value", "attribute z = F({ attribute a = x { in a = 1; }; });", ""},
		{"semicolon before a result", "assign x := F({ attribute a = x { in a = 1; }; a });", "expected"},
		{"semicolon after a parameter, before a result", "assign x := F({ in k; ; k });", "expected"},
		{"two semicolons", "assign x := F({ attribute a = x { in a = 1; };; });", "expected"},
		{"semicolon before a member", "assign x := F({ attribute a = x { in a = 1; }; attribute c = 1; });", "expected"},
		{"stated body, no semicolon", "assign x := F({ in k { doc /* d */ } k });", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newParser("package R { action def A { attribute x : ScalarValues::Integer; attribute b : ScalarValues::Boolean; " +
				tc.statement + " } }")
			p.ParseFile()
			switch {
			case tc.want == "" && len(p.Diagnostics) != 0:
				t.Fatalf("got diagnostics %v, want none", p.Diagnostics)
			case tc.want != "" && len(p.Diagnostics) == 0:
				t.Fatalf("got no diagnostic, want one with %q", tc.want)
			case tc.want != "" && !strings.Contains(p.Diagnostics[0].Message, tc.want):
				t.Fatalf("got %q, want it to contain %q", p.Diagnostics[0].Message, tc.want)
			}
			if tc.want == stray && !strings.Contains(p.Diagnostics[0].Message, "`f({ … })`") {
				t.Fatalf("got %q, want it to name the argument form", p.Diagnostics[0].Message)
			}
		})
	}
}
