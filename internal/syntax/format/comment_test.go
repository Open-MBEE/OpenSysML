package format

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A comment's `*` lines go one column in from its first line's indentation;
// its other lines keep their column relative to the opener.
func TestReindentsCommentLines(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{{
		name: "starred lines under an opener on its own line",
		src:  "package P {\n  part p {\n        doc\n        /* body\n           * more\n             */\n  }\n}\n",
		want: "package P {\n    part p {\n        doc\n        /* body\n         * more\n         */\n    }\n}\n",
	}, {
		name: "starred lines after an opener that follows code",
		src:  "package P {\ndoc /* body\n * more */\n}\n",
		want: "package P {\n    doc /* body\n     * more */\n}\n",
	}, {
		name: "text lines keep their column relative to the opener",
		src:  "package P {\n        doc /* body\n             more */\n}\n",
		want: "package P {\n    doc /* body\n         more */\n}\n",
	}, {
		name: "a wide rune before the opener is two columns",
		src:  "package P {\npart '\u30ca\u30c3\u30c8' { doc /* a\n                    b */ }\n}\n",
		want: "package P {\n    part '\u30ca\u30c3\u30c8' { doc /* a\n                        b */ }\n}\n",
	}, {
		name: "a text line left of the indentation stays left of it",
		src:  "package P {\n    doc /* body\nmore */\n}\n",
		want: "package P {\n    doc /* body\nmore */\n}\n",
	}, {
		name: "blank lines lose their white space, text keeps its trailing white space",
		src:  "package P {\ndoc /* body  \n   \n * more */\n}\n",
		want: "package P {\n    doc /* body  \n\n     * more */\n}\n",
	}, {
		name: "starred lines of a note go under its own star",
		src:  "package P {\n//* note\n * more */\n}\n",
		want: "package P {\n    //* note\n      * more */\n}\n",
	}, {
		name: "a comment inside an expression moves with its line",
		src:  "package P {\nattribute a = 1 + /* one\n                   two */ 2;\n}\n",
		want: "package P {\n    attribute a = 1 + /* one\n                       two */ 2;\n}\n",
	}} {
		t.Run(tc.name, func(t *testing.T) {
			got := format(t, tc.src)
			if got != tc.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, tc.want)
			}
			if again := format(t, got); again != got {
				t.Fatalf("not idempotent, second pass:\n%s", again)
			}
			if before, after := commentBodies(tc.src), commentBodies(got); strings.Join(before, "\x00") != strings.Join(after, "\x00") {
				t.Fatalf("comment bodies changed:\n%q\n%q", before, after)
			}
		})
	}
}

// A tab in the source advances to the next multiple of IndentWidth, and with
// UseTabs the lines are indented with the opener's tabs, padded with spaces.
func TestReindentsCommentLinesWithTabs(t *testing.T) {
	src := "package P {\n\tpart p {\n\tdoc /* body\n\t     more\n\t * starred */\n\t}\n}\n"
	for _, tc := range []struct {
		opts Options
		want string
	}{
		{DefaultOptions, "package P {\n    part p {\n        doc /* body\n             more\n         * starred */\n    }\n}\n"},
		{Options{IndentWidth: 4, UseTabs: true}, "package P {\n\tpart p {\n\t\tdoc /* body\n\t\t     more\n\t\t * starred */\n\t}\n}\n"},
	} {
		out, err := Source("t.sysml", []byte(src), tc.opts)
		if err != nil {
			t.Fatalf("Source(%+v) error = %v", tc.opts, err)
		}
		if string(out) != tc.want {
			t.Errorf("Source(%+v):\ngot:  %q\nwant: %q", tc.opts, out, tc.want)
		}
	}
}

// Every line terminator, `\r\n`, `\r` or `\n` (KerML 1.1 8.2.2.1), is one line
// break, written in the document's dominant ending; a comment keeps its body.
func TestReindentsCommentLinesAcrossLineTerminators(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{{
		name: "CRLF file",
		src:  "package P {\r\ndoc /* body\r\n        * more */\r\n}\r\n",
		want: "package P {\r\n    doc /* body\r\n     * more */\r\n}\r\n",
	}, {
		name: "bare CR before CRLF in a CRLF file",
		src:  "package P {\r\ndoc /* first\r\r\n * second */\r\n}\r\n",
		want: "package P {\r\n    doc /* first\r\n\r\n     * second */\r\n}\r\n",
	}, {
		name: "bare CR before CRLF in an LF file",
		src:  "package P {\ndoc /* first\r\r\n * second */\n}\n",
		want: "package P {\n    doc /* first\n\n     * second */\n}\n",
	}, {
		name: "bare CR",
		src:  "package P {\ndoc /* first\r * second */\n}\n",
		want: "package P {\n    doc /* first\n     * second */\n}\n",
	}, {
		name: "line note ending in a bare CR",
		src:  "package P {\n// note\rpart p;\n}\n",
		want: "package P {\n    // note\n    part p;\n}\n",
	}} {
		t.Run(tc.name, func(t *testing.T) {
			got := format(t, tc.src)
			if got != tc.want {
				t.Fatalf("got:  %q\nwant: %q", got, tc.want)
			}
			if again := format(t, got); again != got {
				t.Fatalf("not idempotent, second pass: %q", again)
			}
			if before, after := commentBodies(tc.src), commentBodies(got); strings.Join(before, "\x00") != strings.Join(after, "\x00") {
				t.Fatalf("comment bodies changed:\n%q\n%q", before, after)
			}
		})
	}
}

// The safety net accepts a comment whose lines were re-indented and nothing
// else: any other change to a comment's text still refuses the rewrite.
func TestSameTokensAllowsOnlyCommentLineIndents(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		same          bool
	}{
		{"/* a\n   * b */", "/* a\n * b */", true},
		{"//* a\n   b */", "//* a\n\tb */", true},
		{"/* a\n * b */", "/* a\n * c */", false},
		{"/* a\n * b */", "/* a\n * b  */", false},
		{"/*  a\n * b */", "/* a\n * b */", false},
		{"attribute s = \"a\n   b\";", "attribute s = \"a\nb\";", false},
	} {
		before, after := []byte(tc.before), []byte(tc.after)
		if got := sameTokens(before, tokenize("t.sysml", before), after, tokenize("t.sysml", after)); got != tc.same {
			t.Errorf("sameTokens(%q, %q) = %v, want %v", tc.before, tc.after, got, tc.same)
		}
	}
}

// commentBodies is the CommentBody of every `/* */` comment in src.
func commentBodies(src string) []string {
	var bodies []string
	for _, tok := range tokenize("t.sysml", []byte(src)) {
		if tok.Kind == lexer.RegularComment {
			bodies = append(bodies, source.CommentBody(src[tok.Span.Offset:tok.Span.End()]))
		}
	}
	return bodies
}
