package lsp

import (
	"strings"
	"testing"

	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// `'a::b'` is one name and `a::b` a path: go-to-definition lands each reference on its
// own declaration, as GetSymbol and the REPL read them, in a package named with a space or not.
func TestDefinitionTellsAQuotedNameFromThePathItSpells(t *testing.T) {
	t.Parallel()
	for _, pkg := range []string{"MyPkg", "'My Pkg'"} {
		src := "package " + pkg + " {\n" +
			"\tpart def 'a::b' { attribute whole = 1; }\n" +
			"\tpackage a { part def b { attribute nested = 1; } }\n" +
			"}\n" +
			"package Use {\n" +
			"\tpart p : " + pkg + "::'a::b';\n" +
			"\tpart q : " + pkg + "::a::b;\n" +
			"}\n"
		ws := model.NewWorkspace()
		s := NewServer(ws)
		name := uri.File("/tmp/quoted_name_path.sysml").FsPath()
		ws.Open(name, []byte(src), 1)
		for needle, decl := range map[string]string{
			"'a::b';": "part def 'a::b'",
			"b;":      "part def b ",
		} {
			locs := definitionOf(t, s, name, src, needle)
			if len(locs) != 1 {
				t.Errorf("%s: definition of %s = %v, want one location", pkg, needle, locs)
				continue
			}
			want := offsetToPosition([]byte(src), strings.Index(src, decl))
			if got := locs[0].Range.Start; got.Line != want.Line {
				t.Errorf("%s: definition of %s is on line %d, want %d (%s)", pkg, needle, got.Line, want.Line, decl)
			}
		}
	}
}

// Completion after a quoted name offers its members as after a plain one, whether the
// quoted name leads the path or follows in it, and a name being typed may be quoted too.
func TestCompletionFollowsAQuotedNameInThePath(t *testing.T) {
	t.Parallel()
	const src = `package 'My Pkg' {
	part def 'a::b' { attribute whole = 1; }
	package a { part def b { attribute nested = 1; } }
	package 'it\'s' { part def Inner; }
}
package Use {
	part p : 'My Pkg'::'a::b';
	part c : %s
}
`
	for _, tc := range []struct {
		typed string
		want  []string
	}{
		{"'My Pkg'::", []string{"a::b", "a", "it's"}},
		{"'My Pkg'::a::", []string{"b"}},
		{"'My Pkg'::a::b::", []string{"nested"}},
		{"'My Pkg'::'a::b'::", []string{"whole"}},
		{"'My Pkg'::'a", []string{"a::b", "a"}},
		{`'My Pkg'::'it\'s'::`, []string{"Inner"}},
	} {
		items := completionAt(t, strings.Replace(src, "%s", tc.typed, 1), "part c : "+tc.typed)
		for _, name := range tc.want {
			if _, ok := items[name]; !ok {
				t.Errorf("completion after %s misses %q; got %v", tc.typed, name, labelsOf(items))
			}
		}
		if _, ok := items["part"]; ok {
			t.Errorf("completion after %s offers the keyword part: it was not read as a path", tc.typed)
		}
	}
}

// An apostrophe in a block comment before the path on its line opens no quoted name.
func TestCompletionReadsPastAnApostropheInABlockComment(t *testing.T) {
	t.Parallel()
	const src = `package P { part def Inner; }
package Use {
	part c : /* owner's type */ P::
}
`
	items := completionAt(t, src, "/* owner's type */ P::")
	if _, ok := items["Inner"]; !ok {
		t.Errorf("completion after the comment misses Inner; got %v", labelsOf(items))
	}
}
