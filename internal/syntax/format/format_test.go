package format

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

var update = flag.Bool("update", false, "rewrite the .golden files in testdata")

func format(t *testing.T, src string) string {
	t.Helper()
	out, err := Source("t.sysml", []byte(src), DefaultOptions)
	if err != nil {
		t.Fatalf("Source() error = %v", err)
	}
	return string(out)
}

func TestIndentsNestedBlocks(t *testing.T) {
	got := format(t, "package P {\npart def Car {\nattribute mass;\n}\n}\n")
	want := "package P {\n    part def Car {\n        attribute mass;\n    }\n}\n"
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestReindentsOverIndentedBlocks(t *testing.T) {
	got := format(t, "package P {\n            part def Car;\n}\n")
	if want := "package P {\n    part def Car;\n}\n"; got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestStripsTrailingWhitespaceAndCollapsesBlankLines(t *testing.T) {
	got := format(t, "package P {   \n\n\n\n    part def Car;   \n}\n")
	if want := "package P {\n\n    part def Car;\n}\n"; got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestTightensBracketPaddingAndSeparators(t *testing.T) {
	got := format(t, "package P { calc def c { return add( 1 , 2 ) ; } }\n")
	if want := "package P { calc def c { return add(1, 2); } }\n"; got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestPreservesAuthorLineBreaks(t *testing.T) {
	// A one-line block stays on one line; a split one stays split.
	if got := format(t, "package P { part def Car; }\n"); got != "package P { part def Car; }\n" {
		t.Fatalf("one-liner rewrapped: %q", got)
	}
}

func TestPreservesCommentsAndNotes(t *testing.T) {
	src := "package P {\n// a note\n/* a comment */\n//* a\n   multi-line note */\npart def Car;\n}\n"
	got := format(t, src)
	for _, want := range []string{"// a note", "/* a comment */", "multi-line note */"} {
		if !strings.Contains(got, want) {
			t.Fatalf("comment %q lost:\n%s", want, got)
		}
	}
}

// A line-comment token carries its own terminating newline, so neither the
// blank-line rule nor the final newline may add a second one.
func TestLineCommentNewlineNotDoubled(t *testing.T) {
	cases := []struct{ src, want string }{
		{"package P;\n// trailing note\n", "package P;\n// trailing note\n"},
		{"package P;\n// note\n\n\n\npart def Car;\n", "package P;\n// note\n\npart def Car;\n"},
		{"package P;\n// note\npart def Car;\n", "package P;\n// note\npart def Car;\n"},
		{"// leading note\npackage P;\n", "// leading note\npackage P;\n"},
		// The comment token's text gains the newline the formatter supplies,
		// which the token-stream check must not read as a rewrite.
		{"package P;\n// unterminated note", "package P;\n// unterminated note\n"},
	}
	for _, tc := range cases {
		if got := format(t, tc.src); got != tc.want {
			t.Errorf("format(%q):\ngot:  %q\nwant: %q", tc.src, got, tc.want)
		}
	}
}

func TestPreservesStringContents(t *testing.T) {
	src := "package P {\nattribute a = \"  spaced  ;  \";\n}\n"
	if got := format(t, src); !strings.Contains(got, `"  spaced  ;  "`) {
		t.Fatalf("string literal altered:\n%s", got)
	}
}

// A string literal or quoted name spanning lines is one token whose text is
// the literal's value, so it is emitted as written — its own lines neither
// re-indented nor trimmed — and the line after it is laid out from where it ends.
func TestPreservesLiteralsSpanningLines(t *testing.T) {
	src := "package P {\n  attribute a = \"line one\n\n      line two  \";\n  part def 'multi\nline';\n  part def Car;\n}\n"
	want := "package P {\n    attribute a = \"line one\n\n      line two  \";\n    part def 'multi\nline';\n    part def Car;\n}\n"
	if got := format(t, src); got != want {
		t.Fatalf("format(%q):\ngot:  %q\nwant: %q", src, got, want)
	}
}

// A literal's line endings are its value, so they stay as written even when the
// rest of the document is rewritten to its dominant ending.
func TestKeepsLineEndingsInsideLiterals(t *testing.T) {
	src := "package P {\n  attribute a = \"one\r\ntwo\";\n  part def 'x\r\ny';\n  part def Car;\n}\n"
	want := "package P {\n    attribute a = \"one\r\ntwo\";\n    part def 'x\r\ny';\n    part def Car;\n}\n"
	if got := format(t, src); got != want {
		t.Fatalf("format(%q):\ngot:  %q\nwant: %q", src, got, want)
	}
	src = "package P {\r\n  attribute a = \"one\ntwo\";\r\n  part def Car;\r\n}\r\n"
	want = "package P {\r\n    attribute a = \"one\ntwo\";\r\n    part def Car;\r\n}\r\n"
	if got := format(t, src); got != want {
		t.Fatalf("format(%q):\ngot:  %q\nwant: %q", src, got, want)
	}
}

// The spacing is canonical, not the author's: an operator the parser read as
// binary is set off by spaces even in a file with a syntax error elsewhere.
func TestSpacesABinaryOperatorTheAuthorWroteTight(t *testing.T) {
	got := format(t, "package P { calc def c { return 1+2; } }\n")
	if !strings.Contains(got, "1 + 2") {
		t.Fatalf("operator left tight:\n%s", got)
	}
}

func TestUseTabs(t *testing.T) {
	out, err := Source("t.sysml", []byte("package P {\npart def Car;\n}\n"), Options{UseTabs: true})
	if err != nil {
		t.Fatal(err)
	}
	if want := "package P {\n\tpart def Car;\n}\n"; string(out) != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

func TestUnbalancedBracesDoNotPanic(t *testing.T) {
	if format(t, "package P { part def Car; } }\n") == "" {
		t.Fatal("empty output")
	}
}

// TestCorpusIsPreservedAndStable formats every shipped library file and example
// model, asserting the token stream survives and that formatting is idempotent.
func TestCorpusIsPreservedAndStable(t *testing.T) {
	src := libs.DefaultSource()
	for _, name := range src.List() {
		content, err := src.Read(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		checkStable(t, name, content)
	}

	for _, dir := range []string{"../../../examples", "../../exec/runtime/testdata"} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read dir %s: %v", dir, err)
		}
		for _, e := range entries {
			ext := filepath.Ext(e.Name())
			if e.IsDir() || (ext != ".sysml" && ext != ".kerml") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			content, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			checkStable(t, path, content)
		}
	}
}

// checkStable formats content under both layouts, asserting each keeps the
// token stream and is idempotent.
func checkStable(t *testing.T, name string, content []byte) {
	t.Helper()
	for _, opts := range []Options{DefaultOptions, ConvertOptions} {
		once, err := Source(name, content, opts)
		if err != nil {
			t.Errorf("%s (%+v): %v", name, opts, err)
			continue
		}
		twice, err := Source(name, once, opts)
		if err != nil {
			t.Errorf("%s (%+v, second pass): %v", name, opts, err)
			continue
		}
		if string(once) != string(twice) {
			t.Errorf("%s (%+v): formatting is not idempotent", name, opts)
		}
	}
}

// TestContinuationGolden locks the indentation of lines that continue the line
// above them, and checks the result is stable under a second pass.
func TestContinuationGolden(t *testing.T) {
	checkGolden(t, "testdata/continuation.sysml", DefaultOptions)
}

// checkGolden formats path under opts against its .golden.sysml, rewritten
// under -update, and checks the result is stable under a second pass.
func checkGolden(t *testing.T, path string, opts Options) {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Source(path, src, opts)
	if err != nil {
		t.Fatalf("Source() error = %v", err)
	}
	golden := strings.TrimSuffix(path, ".sysml") + ".golden.sysml"
	if *update {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("%s differs\n--- want ---\n%s\n--- got ---\n%s", golden, want, got)
	}
	checkStable(t, path, src)
}

// A one-level-deeper continuation is what a reader expects; the statement's own
// level would read as a new statement.
func TestIndentsContinuationLines(t *testing.T) {
	got := format(t, "package Q {\nattribute t = \"a\" +\n\"b\";\n}\n")
	want := "package Q {\n    attribute t = \"a\" +\n        \"b\";\n}\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A declaration whose body is a note ends with that note, so what follows is a
// new statement rather than a continuation.
func TestNoteBodyEndsTheStatement(t *testing.T) {
	got := format(t, "package P {\ndoc /* about P */\npart def Wheel;\n}\n")
	want := "package P {\n    doc /* about P */\n    part def Wheel;\n}\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A CRLF document keeps CRLF everywhere, including after a line comment (whose
// token text carries its own terminator) and at the end of the file.
func TestSourceKeepsWindowsLineEndings(t *testing.T) {
	src := "package P {\r\n// note\r\nattribute x = 1;\r\n}\r\n"
	out, err := Source("crlf.sysml", []byte(src), DefaultOptions)
	if err != nil {
		t.Fatalf("Source err = %v", err)
	}
	got := string(out)
	if strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
		t.Errorf("mixed line endings in output: %q", got)
	}
	if !strings.HasSuffix(got, "\r\n") || strings.HasSuffix(got, "\r\r\n") {
		t.Errorf("bad trailing line ending: %q", got)
	}
	if !strings.Contains(got, "    attribute x = 1;\r\n") {
		t.Errorf("not re-indented: %q", got)
	}
}

// A file that is mostly LF is normalized to LF rather than left mixed.
func TestSourceNormalizesMixedLineEndingsToLF(t *testing.T) {
	src := "package P {\n// note\r\nattribute x = 1;\n}\n"
	out, err := Source("mixed.sysml", []byte(src), DefaultOptions)
	if err != nil {
		t.Fatalf("Source err = %v", err)
	}
	if got := string(out); strings.Contains(got, "\r") {
		t.Errorf("carriage return survived: %q", got)
	}
}

// An unterminated block comment runs to the end of the file, so the trailing
// newline the formatter normally guarantees would land inside that comment and
// change its own text — which used to trip the idempotence check and refuse the
// save the session most needs to make.
func TestSourceKeepsAnUnterminatedComment(t *testing.T) {
	for _, src := range []string{
		"part def A;\n/* oops",
		"part def A;\n/* oops\n",
		"doc /* unclosed",
		"part def A;\n//* oops", // a documentation note, opener "//*"
		"part def A;\n/*/",      // ends with "*/" but is the opener itself
		"part def A;\n//*/",
		"package P {\n/* oops", // still open inside a block
	} {
		out, err := Source("s.sysml", []byte(src), DefaultOptions)
		if err != nil {
			t.Errorf("Source(%q) = %v, want it formatted", src, err)
			continue
		}
		comment := src[strings.Index(src, "/"):]
		if !strings.HasSuffix(string(out), comment) {
			t.Errorf("Source(%q) = %q, want it to end with the comment as typed", src, out)
		}
	}
}

// A closing bracket alone on a line belongs to the line that opened it, not one
// level in from it. Only reachable through a tolerant save, since a trailing
// comma is a syntax error.
func TestSourceIndentsAClosingBracketAtStatementLevel(t *testing.T) {
	src := "package P {\nattribute a = max(1,\n2,\n);\n}\n"
	want := "package P {\n    attribute a = max(1,\n        2,\n    );\n}\n"
	out, err := Source("s.sysml", []byte(src), DefaultOptions)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != want {
		t.Errorf("Source() =\n%s\nwant\n%s", out, want)
	}
}

func TestKeepsTrailingSequenceComma(t *testing.T) {
	// The formatter rewrites whitespace only, so a trailing comma in a sequence
	// expression stays where the author put it, tightened like any other comma.
	got := format(t, "package P { attribute s = ( 1 , 2 , ) ; }\n")
	if want := "package P { attribute s = (1, 2,); }\n"; got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
	got = format(t, "package P {\nattribute s = (\n1,\n2,\n);\n}\n")
	if want := "package P {\n    attribute s = (\n        1,\n        2,\n    );\n}\n"; got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

// An unrestricted name is printed as it is written, escape sequences included.
func TestKeepsUnrestrictedNameEscapes(t *testing.T) {
	src := "package 'p\\\\q' {\n    part def 'it\\'s';\n    part 'tab\\there' : 'it\\'s' { attribute 'q\\\"d' = 1; }\n}\n"
	if got := format(t, "package 'p\\\\q' {\npart def 'it\\'s' ;\npart 'tab\\there' : 'it\\'s' { attribute 'q\\\"d' = 1 ; }\n}\n"); got != src {
		t.Fatalf("got:\n%q\nwant:\n%q", got, src)
	}
}

// A line comment's own line terminator is part of its token (KerML SL_NOTE), so
// the white space after it holds one newline fewer than the lines it skips.
func TestKeepsTheBlankLineAfterALineComment(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"one blank line", "package P {\n// c\n\npart a;\n}\n", "package P {\n    // c\n\n    part a;\n}\n"},
		{"several collapse to one", "package P {\n// c\n\n\n\npart a;\n}\n", "package P {\n    // c\n\n    part a;\n}\n"},
		{"none stays none", "package P {\n// c\npart a;\n}\n", "package P {\n    // c\n    part a;\n}\n"},
		{"trailing comment", "package P {\npart a; // c\n\npart b;\n}\n", "package P {\n    part a; // c\n\n    part b;\n}\n"},
		{"crlf", "package P {\r\n// c\r\n\r\npart a;\r\n}\r\n", "package P {\r\n    // c\r\n\r\n    part a;\r\n}\r\n"},
		{"indented blank line", "package P {\n// c\n  \t\npart a;\n}\n", "package P {\n    // c\n\n    part a;\n}\n"},
		{"between comments", "// a\n\n// b\npackage P;\n", "// a\n\n// b\npackage P;\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := format(t, tc.src)
			if got != tc.want {
				t.Fatalf("got:\n%q\nwant:\n%q", got, tc.want)
			}
			if again := format(t, got); again != got {
				t.Fatalf("formatting twice differs:\n%q\nthen:\n%q", got, again)
			}
		})
	}
}

// A carriage return written inside a string is content, not a line ending: the
// document keeps its line feeds on every pass and the string keeps its bytes.
func TestCarriageReturnsInAStringLeaveLineFeeds(t *testing.T) {
	const str = `"a` + "\rb\rc\rd\re" + `"`
	for _, src := range []string{
		"package P {\n    attribute s = " + str + ";\n}\n",
		"package P {\n\n\n\n    attribute s = " + str + ";\n\n\n\n}\n",
	} {
		got := format(t, src)
		if strings.Count(got, "\r") != 4 || !strings.Contains(got, str) {
			t.Errorf("format(%q) = %q, want the string kept and line feeds elsewhere", src, got)
		}
		if again := format(t, got); again != got {
			t.Errorf("formatting twice differs:\n%q\nthen:\n%q", got, again)
		}
	}
}

// A bare `\r` ends a line as `\r\n` and `\n` do (KerML 1.1 §8.2.2.1).
func TestFormatsBareCarriageReturnLines(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"lines", "package P {\rpart def A;\r}\r", "package P {\r    part def A;\r}\r"},
		{"blank lines", "package P {\r\r\r\rpart def A;\r}\r", "package P {\r\r    part def A;\r}\r"},
		{"line comment", "package P {\r// c\r\rpart a;\r}\r", "package P {\r    // c\r\r    part a;\r}\r"},
		{"block comment", "package P {\r/* a\r * b\r */\rpart a;\r}\r", "package P {\r    /* a\r     * b\r     */\r    part a;\r}\r"},
		{"mostly line feeds", "package P {\rpart def A;\n}\n", "package P {\n    part def A;\n}\n"},
		{"mostly carriage returns", "package P {\rpart def A;\rpart def B;\r}\n", "package P {\n    part def A;\n    part def B;\n}\n"},
		{"carriage returns in a note only", "package P {\n\n\n/* a\r\r\r */\npart a;\n}\n", "package P {\n\n    /* a\n\n\n     */\n    part a;\n}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := format(t, tc.src)
			if got != tc.want {
				t.Fatalf("got:\n%q\nwant:\n%q", got, tc.want)
			}
			if again := format(t, got); again != got {
				t.Fatalf("formatting twice differs:\n%q\nthen:\n%q", got, again)
			}
		})
	}
}
