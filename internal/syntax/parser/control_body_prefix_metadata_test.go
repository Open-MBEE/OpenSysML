package parser

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A declaration in a loop or branch body keeps the `#` prefixes written on it (SysML.xtext
// ActionBodyItem → ActionUsage with UsageExtensionKeyword), as one in an action body does.
func TestControlBodyDeclarationKeepsPrefixMetadata(t *testing.T) {
	for _, body := range []string{
		"#M action leaf;",
		"action host { #M action leaf; }",
		"if n > 0 { #M action leaf; }",
		"if n > 0 { } else { #M action leaf; }",
		"for i in (1, 2) { #M action leaf; }",
		"while n < 3 { #M action leaf; }",
		"loop { #M action leaf; } until n > 5;",
		"while n < 3 { #M action leaf for i in (1, 2) { } }",
		"if n > 0 { #M attribute leaf = 1; }",
		"loop { #M #M action leaf; } until n > 5;",
		"loop { #M action leaf accept s : S; } until n > 5;",
		"if n > 0 { #M action leaf accept s : S; }",
	} {
		t.Run(body, func(t *testing.T) {
			p := New(source.New("control.sysml", []byte("metadata def M; attribute def S; action def A { attribute n = 0; "+body+" }")))
			root := p.ParseFile()
			if len(p.Diagnostics) > 0 {
				t.Fatalf("unexpected diagnostics: %v", p.Diagnostics)
			}
			var leaf *ast.Usage
			ast.Inspect(root, func(n ast.Node) bool {
				if u, ok := n.(*ast.Usage); ok && u.Ident.Name == "leaf" {
					leaf = u
				}
				return leaf == nil
			})
			if leaf == nil {
				t.Fatal("no usage named leaf")
			}
			want := 1
			if body == "loop { #M #M action leaf; } until n > 5;" {
				want = 2
			}
			if len(leaf.Prefixes) != want {
				t.Errorf("leaf has %d prefixes, want %d", len(leaf.Prefixes), want)
			}
		})
	}
}
