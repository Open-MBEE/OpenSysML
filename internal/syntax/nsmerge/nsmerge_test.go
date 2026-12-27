package nsmerge

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func describe(n ast.Node) string { return "member " + MemberName(n) }

func parse(t *testing.T, src string) *ast.RootNamespace {
	t.Helper()
	p := parser.New(source.New("t.sysml", []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		t.Fatalf("%q does not parse clean: %v", src, p.Diagnostics)
	}
	return root
}

// merge folds the sole namespace of newSrc into the same-named one of oldSrc.
func merge(t *testing.T, oldSrc, newSrc string) (out string, own []source.Span, replaced, gone []string) {
	t.Helper()
	newDecl, ok := SoleNamespace(newSrc, parse(t, newSrc), describe)
	if !ok {
		t.Fatalf("%q is not a sole namespace", newSrc)
	}
	oldDecl, ok := NamedIn(oldSrc, parse(t, oldSrc), newDecl.Name, describe)
	if !ok {
		t.Fatalf("%q declares no namespace %s", oldSrc, newDecl.Name)
	}
	edits, replaced, gone := MergeEdits(oldSrc, oldDecl, newSrc, newDecl, PathSegment(newDecl.Name), describe)
	out, own = Apply(oldSrc, edits)
	parse(t, out)
	return out, own, replaced, gone
}

func TestMergeEdits(t *testing.T) {
	for _, tc := range []struct {
		name, old, new, want string
		own                  string
		replaced, gone       []string
	}{
		{
			name: "adds above a closing brace on its own line",
			old:  "package P {\n\tpart def A;\n}\n", new: "package P { part def B; }",
			want: "package P {\n\tpart def A;\n\tpart def B;\n}\n", own: "\tpart def B;\n",
		},
		{
			name: "adds inline to a one-line body",
			old:  "package P { part def A; }", new: "package P { part def B; }",
			want: "package P { part def A; part def B; }", own: "part def B; ",
		},
		{
			name: "replaces a redeclared member",
			old:  "package P {\n\tpart def A;\n\tpart def B;\n}\n", new: "package P { part def A { attribute m; } }",
			want: "package P {\n\tpart def B;\n\tpart def A { attribute m; }\n}\n", own: "\tpart def A { attribute m; }\n",
			replaced: []string{"member A"}, gone: []string{"P::A"},
		},
		{
			name: "replaces a redeclared member mid-line",
			old:  "package P { part def A; part def B; }", new: "package P { part def A { attribute m; } }",
			want: "package P { part def B; part def A { attribute m; } }", own: "part def A { attribute m; } ",
			replaced: []string{"member A"}, gone: []string{"P::A"},
		},
		{
			name: "merges into a nested namespace",
			old:  "package P {\n\tpackage Q {\n\t\tpart def A;\n\t}\n}\n", new: "package P { package Q { part def B; } }",
			want: "package P {\n\tpackage Q {\n\t\tpart def A;\n\t\tpart def B;\n\t}\n}\n", own: "\t\tpart def B;\n",
		},
		{
			name: "an empty body clears a nested namespace",
			old:  "package P {\n\tpackage Q {\n\t\tpart def A;\n\t}\n}\n", new: "package P { package Q { } }",
			want: "package P {\n\tpackage Q { }\n}\n", own: "\tpackage Q { }\n",
			replaced: []string{"member Q"}, gone: []string{"P::Q"},
		},
		{
			name: "a nested namespace under another header is replaced",
			old:  "package P {\n\tpackage Q {\n\t\tpart def A;\n\t}\n}\n", new: "package P { library package Q { part def B; } }",
			want: "package P {\n\tlibrary package Q { part def B; }\n}\n", own: "\tlibrary package Q { part def B; }\n",
			replaced: []string{"member Q"}, gone: []string{"P::Q"},
		},
		{
			name: "a name declared twice is replaced, not merged",
			old:  "package P {\n\tpackage Q { part def A; }\n\tpackage Q { part def B; }\n}\n", new: "package P { package Q { part def C; } }",
			want: "package P {\n\tpackage Q { part def C; }\n}\n", own: "\tpackage Q { part def C; }\n",
			replaced: []string{"member Q", "member Q"}, gone: []string{"P::Q", "P::Q"},
		},
		{
			name: "an unnamed member already there is not added again",
			old:  "package P {\n\timport Q::*;\n\tpart def A;\n}\n", new: "package P { import Q::*; part def C; }",
			want: "package P {\n\timport Q::*;\n\tpart def A;\n\tpart def C;\n}\n", own: "\tpart def C;\n",
		},
		{
			name: "re-typing the body changes nothing",
			old:  "package P {\n\timport Q::*;\n}\n", new: "package P { import Q::*; }",
			want: "package P {\n\timport Q::*;\n}\n",
		},
		{
			name: "a leading line comment is carried on lines of its own",
			old:  "package P { part def A; }", new: "package P { // note\n part def B; }",
			want: "package P { part def A; \n\t// note\n\tpart def B;\n}", own: "\n\t// note\n\tpart def B;\n",
		},
		{
			name: "a leading block comment is carried",
			old:  "package P {\n\tpart def A;\n}\n", new: "package P { /* lead */ part def B; }",
			want: "package P {\n\tpart def A;\n\t/* lead */\n\tpart def B;\n}\n", own: "\t/* lead */\n\tpart def B;\n",
		},
		{
			name: "comments documenting the next member survive a replacement",
			old:  "package P {\n\tpart def A;\n\t// about B\n\tpart def B;\n}\n", new: "package P { part def A { } }",
			want: "package P {\n\t// about B\n\tpart def B;\n\tpart def A { }\n}\n", own: "\tpart def A { }\n",
			replaced: []string{"member A"}, gone: []string{"P::A"},
		},
		{
			name: "a name holding :: is one quoted path segment",
			old:  "package P {\n\tpackage 'a::b' {\n\t\tpart def A;\n\t}\n}\n", new: "package P { package 'a::b' { part def A { } } }",
			want: "package P {\n\tpackage 'a::b' {\n\t\tpart def A { }\n\t}\n}\n", own: "\t\tpart def A { }\n",
			replaced: []string{"member A"}, gone: []string{"P::'a::b'::A"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, own, replaced, gone := merge(t, tc.old, tc.new)
			if out != tc.want {
				t.Errorf("merged text:\n got %q\nwant %q", out, tc.want)
			}
			var landed string
			for _, sp := range own {
				landed += out[sp.Offset:sp.End()]
			}
			if landed != tc.own {
				t.Errorf("own text = %q, want %q", landed, tc.own)
			}
			if !slices.Equal(replaced, tc.replaced) || !slices.Equal(gone, tc.gone) {
				t.Errorf("replaced %q, gone %q, want %q, %q", replaced, gone, tc.replaced, tc.gone)
			}
		})
	}
}

// A CRLF document keeps its untouched lines and still parses clean after a merge.
func TestMergeEditsInACRLFDocument(t *testing.T) {
	out, _, replaced, _ := merge(t, "package P {\r\n\tpart def A;\r\n\tpart def B;\r\n}\r\n", "package P { part def A { } }")
	if want := "package P {\r\n\tpart def B;\r\n\tpart def A { }"; len(out) < len(want) || out[:len(want)] != want {
		t.Errorf("merged text %q, want it to open with %q", out, want)
	}
	if !slices.Equal(replaced, []string{"member A"}) {
		t.Errorf("replaced %q", replaced)
	}
}

func TestSoleNamespaceAndNamed(t *testing.T) {
	sole := func(src string) (Decl, bool) { return SoleNamespace(src, parse(t, src), describe) }
	src := "package P { part def A; }"
	d, ok := sole(src)
	if !ok || d.Name != "P" || d.Desc != "member P" || d.Header != "package P" || len(d.Members) != 1 {
		t.Fatalf("SoleNamespace = %+v, %t", d, ok)
	}
	if src[d.Start:d.Start+7] != "package" || src[d.Open] != '{' || src[d.Brace] != '}' || d.Brace != len(src)-1 {
		t.Errorf("offsets start %d, open %d, brace %d", d.Start, d.Open, d.Brace)
	}
	if d, _ := sole("library   package\n P { } // tail"); d.Header != "library package P" {
		t.Errorf("Header = %q, want the header whitespace-normalized", d.Header)
	}
	for _, src := range []string{"package P;", "package P { } package Q { }", "part def A { }", ""} {
		if d, ok := sole(src); ok {
			t.Errorf("SoleNamespace(%q) = %+v, want none", src, d)
		}
	}
	if _, ok := SoleNamespace("", nil, describe); ok {
		t.Error("SoleNamespace of no parse succeeded")
	}

	both := "package P { } package Q { part x; } package P { }"
	if d, ok := Named(both, "Q", source.KindSysML, describe); !ok || d.Name != "Q" || len(d.Members) != 1 {
		t.Errorf("Named Q = %+v, %t", d, ok)
	}
	for _, name := range []string{"P", "R"} {
		if _, ok := Named(both, name, source.KindSysML, describe); ok {
			t.Errorf("Named(%q) succeeded: declared twice or not at all", name)
		}
	}
	if _, ok := NamedIn(both, nil, "Q", describe); ok {
		t.Error("NamedIn of no parse succeeded")
	}
	// A body the parser never saw closed is not safe to edit.
	open := "package P { part def A;"
	root := parser.New(source.New("t.sysml", []byte(open))).ParseFile()
	if _, ok := NamedIn(open, root, "P", describe); ok {
		t.Error("NamedIn accepted an unterminated body")
	}
	if members, ok := BodyMembers(root.Members[0]); !ok || len(members) != 1 {
		t.Errorf("BodyMembers of an unterminated body = %d members, %t", len(members), ok)
	}
}

func TestChainAndDepth(t *testing.T) {
	src := "package A { package B { package C { part x; } } }"
	decl, _ := SoleNamespace(src, parse(t, src), nil)
	chain := Chain(src, decl)
	if !slices.Equal(chain, []string{"B", "C"}) {
		t.Fatalf("Chain = %q", chain)
	}
	for old, want := range map[string]int{
		"package A { }":                             0,
		"package A { part def B; }":                 0,
		"package A { package B { } }":               1,
		"package A { package B { package C { } } }": 2,
		"package A { package C { } }":               0,
	} {
		d, ok := Named(old, "A", source.KindSysML, nil)
		if !ok {
			t.Fatalf("no namespace A in %q", old)
		}
		if got := Depth(old, d, chain); got != want {
			t.Errorf("Depth(%q) = %d, want %d", old, got, want)
		}
	}
}

func TestApply(t *testing.T) {
	src := "0123456789"
	out, own := Apply(src, []Edit{
		{Start: 8, End: 8, Text: "<c>", Own: true},
		{Start: 2, End: 4, Text: "<a>"},
		{Start: 3, End: 5, Text: "dropped"},        // overlaps the replacement before it
		{Start: 3, End: 3, Text: "<b>", Own: true}, // an insertion inside it is still written
		{Start: 9, End: 99, Text: "past the end"},
	})
	if want := "01<a><b>4567<c>89"; out != want {
		t.Fatalf("Apply = %q, want %q", out, want)
	}
	var landed []string
	for _, sp := range own {
		landed = append(landed, out[sp.Offset:sp.End()])
	}
	if !slices.Equal(landed, []string{"<b>", "<c>"}) {
		t.Errorf("own spans cover %q", landed)
	}
	if out, own := Apply(src, nil); out != src || own != nil {
		t.Errorf("Apply with no edits = %q, %v", out, own)
	}
}

func TestMemberNameAndPathSegment(t *testing.T) {
	src := "package P { part def A; part b; alias C for A; import Q::*; part :>> d; package 'x::y' { } }"
	decl, _ := SoleNamespace(src, parse(t, src), nil)
	var names []string
	for _, m := range decl.Members {
		names = append(names, MemberName(m))
	}
	if want := []string{"A", "b", "C", "", "d", "x::y"}; !slices.Equal(names, want) {
		t.Errorf("member names = %q, want %q", names, want)
	}
	if i, m := FindNamed(decl.Members, "b"); i != 1 || m != decl.Members[1] {
		t.Errorf("FindNamed(b) = %d", i)
	}
	if i, m := FindNamed(decl.Members, "none"); i != -1 || m != nil {
		t.Errorf("FindNamed(none) = %d, %v", i, m)
	}
	if got := PathSegment("x::y"); got != "'x::y'" {
		t.Errorf("PathSegment(x::y) = %q", got)
	}
	if got := PathSegment("plain"); got != "plain" {
		t.Errorf("PathSegment(plain) = %q", got)
	}
}
