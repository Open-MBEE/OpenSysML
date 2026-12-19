package parser

import (
	"strings"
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

// The prefix is kept whatever stands between it and the declaration's keyword or name: a
// visibility, a direction, `abstract`, `ref` and the other usage prefix keywords, in every body kind.
func TestControlBodyDeclarationKeepsPrefixMetadataBeforeModifiers(t *testing.T) {
	bodies := []struct{ name, open, close string }{
		{"action def", "", ""},
		{"action", "action host {", "}"},
		{"if", "if n > 0 {", "}"},
		{"else", "if n > 0 { } else {", "}"},
		{"for", "for i in (1, 2) {", "}"},
		{"while", "while n < 3 {", "}"},
		{"loop", "loop {", "} until n > 5;"},
		{"named if", "action ni if n > 0 {", "}"},
		{"named else", "action ne if n > 0 { } else {", "}"},
		{"named for", "action nf for i in (1, 2) {", "}"},
		{"named while", "action nw while n < 3 {", "}"},
		{"named loop", "action nl loop {", "} until n > 5;"},
		{"four deep", "if n > 0 { for i in (1, 2) { while n < 3 { loop {", "} until n > 5; } } }"},
	}
	members := []string{
		"#M abstract action leaf;",
		"#M private action leaf;",
		"#M protected action leaf;",
		"#M public action leaf;",
		"#M ref action leaf;",
		"#M ref leaf : S;",
		"#M in leaf : S;",
		"#M out leaf : S;",
		"#M inout leaf : S;",
		"#M in action leaf;",
		"#M abstract ref action leaf;",
		"#M private abstract action leaf;",
		"#M variation action leaf;",
		"#M derived attribute leaf : S;",
		"#M individual action leaf;",
		"#M abstract item leaf;",
		"#M private attribute leaf = 1;",
		"#M #M private ref action leaf;",
		"private #M action leaf;",
	}
	for _, body := range bodies {
		for _, member := range members {
			t.Run(body.name+"/"+member, func(t *testing.T) {
				src := "metadata def M; attribute def S; action def A { attribute n = 0; " + body.open + " " + member + " " + body.close + " }"
				p := New(source.New("control.sysml", []byte(src)))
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
				if want := strings.Count(member, "#M"); len(leaf.Prefixes) != want {
					t.Errorf("leaf has %d prefixes, want %d", len(leaf.Prefixes), want)
				}
			})
		}
	}
}
