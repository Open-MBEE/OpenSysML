package semantics

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// besideImportModels yields each model in which a namespace states an unfiltered
// import beside a filtered one, or beside one of a name a filter decides, with a
// member of the same name below both, or a member of its own beside an import of
// the name, and the element each name of the namespace reads from outside it (""
// for none). lib is a library document the model is read over, if any.
func besideImportModels(yield func(key, lib, src, ns string, want map[string]string)) {
	// The first series, 64 models: App imports A beside X past a filter, in the import
	// or a filter member, and names Radio and Brake from inside.
	for _, filtered := range []struct{ target, member string }{
		{"X::*[@Meta::Safety]", ""},
		{"X::**[@Meta::Safety]", ""},
		{"X::*", "filter @Meta::Safety;"},
		{"X::**", "filter @Meta::Safety;"},
	} {
		for _, unfiltered := range []string{"A::*", "A::**"} {
			for _, xFirst := range []bool{false, true} {
				for _, marked := range []bool{false, true} {
					for _, vis := range []string{"public", "private"} {
						imports := vis + " import " + unfiltered + "; " + vis + " import " + filtered.target + ";"
						mark := ""
						if xFirst {
							imports = vis + " import " + filtered.target + "; " + vis + " import " + unfiltered + ";"
						}
						if marked {
							mark = "#Meta::Safety "
						}
						want := map[string]string{"Radio": "", "Brake": "", "Only": "", "Plain": ""}
						// A filter member gates every import of its namespace, A's unmarked members too.
						switch {
						case vis == "private":
						case filtered.member != "":
							want["Brake"] = "X::Brake"
							if marked {
								want["Radio"] = "X::Radio"
							}
						default:
							want["Brake"], want["Only"] = "X::Brake", "A::Only"
							if !marked {
								want["Radio"] = "A::Radio"
							}
						}
						yield(fmt.Sprintf("%s %s|%s|marked=%t", imports, filtered.member, vis, marked), "", fmt.Sprintf(`
							package Meta { metadata def Safety; }
							package A { part def Radio; part def Only; }
							package X { %spart def Radio; #Meta::Safety part def Brake; part def Plain; }
							package App { %s %s part inR : Radio; part inB : Brake; }
							package S { }
						`, mark, imports, filtered.member), "App", want)
					}
				}
			}
		}
	}
	// The second series: N imports A beside X, which a filter of K decides.
	for _, unfiltered := range []string{"A::*", "A::**"} {
		for _, decided := range []string{"X::*", "X::**"} {
			for _, xFirst := range []bool{false, true} {
				for _, both := range []bool{false, true} {
					imports := "public import " + unfiltered + "; public import " + decided + ";"
					if xFirst {
						imports = "public import " + decided + "; public import " + unfiltered + ";"
					}
					radio, want := "", map[string]string{"Radio": "A::Radio", "Only": "A::Only", "Else": "R::X::Else"}
					if both {
						radio, want["Radio"] = "part def Radio;", ""
					}
					yield(fmt.Sprintf("K|%s|both=%t", imports, both), "", fmt.Sprintf(`
						package Meta { metadata def Mark; }
						package A { part def Radio; part def Only; }
						package R { #Meta::Mark package X { %s part def Else; } }
						package P { package K { private import R::X; filter @Meta::Mark; package N { %s } } }
						package S { }
					`, radio, imports), "P::K::N", want)
				}
			}
		}
	}
	// A model package of a library package's name shadows it, so the name below it
	// is the model's import, not the library's member.
	yield("model package over a library's", `package ScalarValues { part def Real; }`, `
		package Other { part def Real; }
		package ScalarValues { public import Other::Real; }
		package S { }
	`, "ScalarValues", map[string]string{"Real": "Other::Real"})
	// A member a namespace owns hides what its imports bring under the name (KerML
	// 7.2.5.4), so an import of its members brings that member, or none where it is private.
	for _, imported := range []string{"Lib::**", "Lib::Inner::*"} {
		for _, visibility := range []string{"", "private "} {
			want := map[string]string{"Deep": "Rec::Deep", "Top": "Lib::Top"}
			if visibility != "" {
				want["Deep"] = ""
			}
			if imported == "Lib::Inner::*" {
				want["Top"] = ""
			}
			yield("own member beside "+visibility+"import "+imported, "", fmt.Sprintf(`
				package Lib { part def Top; package Inner { part def Deep; } }
				package Rec { public import %s; %spart def Deep; }
				package Far { public import Rec::*; }
				package S { }
			`, imported, visibility), "Far", want)
		}
	}
	// A quoted name is one name whatever it spells (KerML 7.2.2): `'pkg::T'` is not T, so it
	// is not hidden by the T its importer owns and no import brings it under T.
	for _, own := range []string{"", "part def T;"} {
		want := map[string]string{"Spare": "Lib::pkg::T", "pkg::T": "Lib::pkg::T", "T": ""}
		if own != "" {
			want["T"] = "Rec::T"
		}
		yield("import of a quoted name ending in T beside "+own, "", fmt.Sprintf(`
			package Lib { part def <Spare> 'pkg::T'; }
			package Rec { public import Lib::*; %s }
			package Far { public import Rec::*; }
			package S { }
		`, own), "Far", want)
	}
	// A namespace an enclosing type inherits is found before one of its name owned further
	// out (KerML 8.2.3.5.4), so an import of its members brings the inherited one's.
	for _, base := range []string{":> Base", ""} {
		for _, ns := range []string{"P::D::K", "Far"} {
			want := map[string]string{"T": "P::Base::X::T", "Outer": ""}
			if base == "" {
				want = map[string]string{"T": "P::X::T", "Outer": "P::X::Outer"}
			}
			yield("import of an inherited namespace's members"+base+" read below "+ns, "", fmt.Sprintf(`
				package P {
					package X { part def T; part def Outer; }
					part def Base { package X { part def T; } }
					part def D %s { package K { public import X::*; } }
				}
				package Far { public import P::D::K::*; }
				package S { }
			`, base), ns, want)
		}
	}
}

// A reader of the index alone reads each name below a namespace as name lookup
// does where two of its imports may bring the name, one of them past a filter or
// of a name a filter decides: both hide it when they bring different elements.
// So it does where a member the namespace owns hides an import of the name.
func TestIndexReaderBesideAnotherImportOfTheName(t *testing.T) {
	models := 0
	besideImportModels(func(key, lib, src, ns string, want map[string]string) {
		models++
		m, root := buildModel(t, src)
		idx := m.resolver.Index()
		if lib != "" {
			addTestDoc(t, idx, "lib.sysml", lib)
			idx.MarkLibrary("lib.sysml")
		}
		idx.ExpandWildcardImports()
		from := sym(t, root, "S").Scope
		for member, want := range want {
			name := &ast.QualifiedName{Global: true}
			for _, part := range append(strings.Split(ns, "::"), member) {
				name.Parts = append(name.Parts, ast.NameSegment{Text: part})
			}
			read := ""
			if found, ok := m.resolver.ResolveQualified(from, name); ok && found != nil {
				read = symbols.FQNOf(found)
			}
			if read != want {
				t.Errorf("%s: name lookup reads %s::%s as %q, want %q", key, ns, member, read, want)
			}
			held := ""
			for _, found := range idx.LookupQualified(ns + "::" + member) {
				held += symbols.FQNOf(found) + " "
			}
			if want != "" {
				want += " "
			}
			if held != want {
				t.Errorf("%s: a reader of the index alone finds %s::%s as %q, want %q", key, ns, member, held, want)
			}
		}
	})
	if models != 91 {
		t.Errorf("%d models, want 91", models)
	}
}

// A quoted name is one name by whichever import it comes (KerML 7.2.2): an import of
// the membership brings `'pkg::T'` under that name and not under T, as one of the
// namespace does.
func TestNameLookupOfAQuotedNameThroughEachImport(t *testing.T) {
	for _, imported := range []string{"Lib::*", "Lib::'pkg::T'", "Lib::**"} {
		m, root := buildModel(t, fmt.Sprintf(`
			package Lib { part def 'pkg::T'; }
			package Rec { public import %s; }
			package Far { public import Rec::*; }
			package S { }
		`, imported))
		from := sym(t, root, "S").Scope
		for _, ns := range []string{"Rec", "Far"} {
			for member, want := range map[string]string{"pkg::T": "Lib::pkg::T", "T": ""} {
				name := &ast.QualifiedName{Global: true, Parts: []ast.NameSegment{{Text: ns}, {Text: member}}}
				read := ""
				if found, ok := m.resolver.ResolveQualified(from, name); ok && found != nil {
					read = symbols.FQNOf(found)
				}
				if read != want {
					t.Errorf("import %s: name lookup reads %s::%s as %q, want %q", imported, ns, member, read, want)
				}
			}
		}
	}
}

// A path is read segment by segment: `Far::pkg::T` names neither the member `T` of a package
// named `'Far::pkg'` nor the member `'pkg::T'` of `Far`, and each quoted name reads its own.
func TestNameLookupTellsAPathFromAQuotedNameOfItsSpelling(t *testing.T) {
	m, root := buildModel(t, `
		package 'Far::pkg' { part def T; }
		package Far { part def 'pkg::T'; }
		package S { }
	`)
	from := sym(t, root, "S").Scope
	for _, tc := range []struct {
		parts []string
		want  bool
	}{
		{[]string{"Far", "pkg", "T"}, false},
		{[]string{"Far::pkg", "T"}, true},
		{[]string{"Far", "pkg::T"}, true},
	} {
		for _, global := range []bool{false, true} {
			name := &ast.QualifiedName{Global: global}
			for _, part := range tc.parts {
				name.Parts = append(name.Parts, ast.NameSegment{Text: part})
			}
			found, ok := m.resolver.ResolveQualified(from, name)
			if (ok && found != nil) != tc.want {
				t.Errorf("global=%v: name lookup of %q finds %v, want found=%v", global, tc.parts, found, tc.want)
			}
		}
	}
}

// A quoted name is one name wherever it is written: `'P::a'` names no package `a` of `P`,
// alone or as the first name of a path, while a root package named `'R::r'` is found by it.
func TestNameLookupDoesNotReadAQuotedFirstNameAsAPath(t *testing.T) {
	m, root := buildModel(t, `
		package P { package a { part def b; } }
		package 'R::r' { part def b; }
		package S { }
	`)
	from := sym(t, root, "S").Scope
	for _, tc := range []struct {
		parts []string
		want  bool
	}{
		{[]string{"P::a"}, false},
		{[]string{"P::a", "b"}, false},
		{[]string{"P", "a", "b"}, true},
		{[]string{"R::r"}, true},
		{[]string{"R::r", "b"}, true},
		{[]string{"R", "r", "b"}, false},
	} {
		for _, global := range []bool{false, true} {
			name := &ast.QualifiedName{Global: global}
			for _, part := range tc.parts {
				name.Parts = append(name.Parts, ast.NameSegment{Text: part})
			}
			found, ok := m.resolver.ResolveQualified(from, name)
			if (ok && found != nil) != tc.want {
				t.Errorf("global=%v: name lookup of %q finds %v, want found=%v", global, tc.parts, found, tc.want)
			}
		}
	}
}
