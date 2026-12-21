package parser

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestUnexpectedNoBreakSpaceBeforeStateBody(t *testing.T) {
	src := "package StatesPkg {\n" +
		"    state def OFF;\n" +
		"    state def Ready;\n" +
		"    state def MyStates;\n" +
		"    state myStates : MyStates\u00a0{\n" +
		"        state off : OFF;\n" +
		"        state ready : Ready;\n" +
		"        transition first off then ready;\n" +
		"    }\n" +
		"}\n"
	p := newParser(src)
	root := p.ParseFile()
	want := source.Span{Offset: strings.Index(src, "\u00a0"), Len: len("\u00a0")}
	if len(p.Diagnostics) != 1 {
		t.Fatalf("diagnostics = %v, want only the unexpected U+00A0 (no declaration or transition cascade)", p.Diagnostics)
	}
	if d := p.Diagnostics[0]; d.Span != want || d.ErrorCode() != CodeSyntax || d.Message != "unexpected character U+00A0" {
		t.Errorf("diagnostic = %+v, want syntax error for U+00A0 at %v", d, want)
	}
	if dump := ast.Dump(root); !strings.Contains(dump, `(TransitionMember source="off" target="ready"`) || strings.Contains(dump, "ErrorNode") {
		t.Errorf("want a recovered transition without error nodes:\n%s", dump)
	}
}

func TestUnexpectedLexerErrorTokens(t *testing.T) {
	for _, tt := range []struct {
		name  string
		input string
		msg   string
	}{
		{"bare bang", "!", "unexpected character U+0021"},
		{"em space", "\u2003", "unexpected character U+2003"},
		{"replacement character", "\ufffd", "unexpected character U+FFFD"},
		{"invalid UTF-8", "\xff", "invalid UTF-8 byte 0xFF"},
		{"coalesced run", "\u00a0\u2003", "unexpected character U+00A0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := newParser("part def A;" + tt.input)
			p.ParseFile()
			want := source.Span{Offset: len("part def A;"), Len: len(tt.input)}
			if len(p.Diagnostics) != 1 || p.Diagnostics[0].Message != tt.msg || p.Diagnostics[0].Span != want {
				t.Errorf("diagnostics = %v, want just %q at %v", p.Diagnostics, tt.msg, want)
			}
		})
	}
}

func TestRestoreKeepsLexerError(t *testing.T) {
	p := newParser("a\u00a0b")
	cp := p.checkpoint()
	p.expect(lexer.Semicolon, "expected ';'")
	p.peekN(1)
	p.restore(cp)
	p.release()
	p.advance()
	if got := p.src.Text(p.advance().Span); got != "b" {
		t.Errorf("next token = %q, want b", got)
	}
	if len(p.Diagnostics) != 1 || p.Diagnostics[0].Message != "unexpected character U+00A0" {
		t.Errorf("diagnostics = %v, want just the unexpected character retained", p.Diagnostics)
	}
}

func TestLexerErrorDoesNotRejectSpeculativeParse(t *testing.T) {
	p := newParser("connect s.y#(\u00a0 1) to k.u;")
	root := p.ParseFile()
	if len(p.Diagnostics) != 1 || p.Diagnostics[0].Message != "unexpected character U+00A0" {
		t.Errorf("diagnostics = %v, want just the unexpected character", p.Diagnostics)
	}
	if dump := ast.Dump(root); !strings.Contains(dump, "IndexExpr") || strings.Contains(dump, "ErrorNode") {
		t.Errorf("want a recovered indexed end without error nodes:\n%s", dump)
	}
}
