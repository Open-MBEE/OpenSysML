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
