package passes

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestMissingDocLint(t *testing.T) {
	wantLints(t, `package P {
	part def Vehicle;
	part def Engine { doc /* The prime mover. */ }
	part def Wheel { attribute size; }
	part vehicle : Vehicle { part engine : Engine; part wheel : Wheel; }
}`, CodeMissingDoc,
		[]string{"part def Vehicle has no documentation"},
		[]string{"part def Wheel has no documentation"})
}

func TestNamingConventionLint(t *testing.T) {
	wantLints(t, `package P {
	part def vehicle;
	part def Engine;
	part Car : vehicle { part engine : Engine; attribute MAX_SPEED; attribute HTTPPort; }
	part 'Spare Car' : vehicle;
	part def 'élan';
	part To;
	enum def Color { enum Red; }
}`, CodeNamingConvention,
		[]string{"part def vehicle", "starts with an upper-case letter (UpperCamelCase)", "rename it to Vehicle"},
		[]string{"usage Car", "starts with a lower-case letter (lowerCamelCase)", "rename it to car"},
		[]string{"usage HTTPPort", "rename it to httpPort"},
		[]string{"usage Red", "rename it to red"})
}

func TestConventionalName(t *testing.T) {
	for _, c := range []struct {
		name       string
		definition bool
		want       string
	}{
		{"vehicle", true, "Vehicle"},
		{"Vehicle", true, ""},
		{"_private", true, ""},
		{"élan", true, ""},
		{"To", false, ""},
		{"Part", false, ""},
		{"part", true, "Part"},
		{"Car", false, "car"},
		{"car", false, ""},
		{"ECU", false, ""},
		{"MAX_SPEED", false, ""},
		{"ECUnit", false, "ecUnit"},
		{"X1a", false, "x1a"},
		{"Spare Car", false, ""},
		{"", false, ""},
	} {
		got, ok := ConventionalName(c.name, c.definition)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("ConventionalName(%q, %v) = %q, %v, want %q", c.name, c.definition, got, ok, c.want)
		}
	}
}

func TestEmptyEnumLint(t *testing.T) {
	wantLints(t, `package P {
	enum def Empty;
	enum def Braced { }
	enum def OnlyDoc { doc /* Nothing yet. */ }
	enum def Color { red; green; }
	enum def Size { enum small; }
	attribute def NotAnEnum;
}`, CodeEmptyEnum,
		[]string{"Empty declares no enumerated value"},
		[]string{"Braced declares no enumerated value"},
		[]string{"OnlyDoc declares no enumerated value"})
}

func TestUnusedDefinitionLint(t *testing.T) {
	wantLints(t, `package P {
	part def Used;
	part def General;
	part def Special :> General;
	part def Unused;
	part def SelfOnly { part again : SelfOnly; }
	attribute def Imported;
	part def Aliased;
	alias A for Aliased;
	part u : Used;
	part s : Special;
	part viaAlias : A;
	package Q { private import P::Imported; }
}`, CodeUnusedDefinition,
		[]string{"part def Unused is named nowhere in the workspace"},
		[]string{"part def SelfOnly is named nowhere in the workspace"})
}

// The hygiene lints are opt-in: none is kept until a surface enables it.
func TestHygieneLintsAreOptIn(t *testing.T) {
	const src = `package P { part def unused; enum def E; }`
	for _, code := range []string{CodeUnusedDefinition, CodeMissingDoc, CodeNamingConvention, CodeEmptyEnum} {
		got := lintDiags(t, src, code, diag.ConformanceDefault)
		if len(got) == 0 {
			t.Fatalf("%s: no finding to filter", code)
		}
		if !IsOptInLint(code) {
			t.Errorf("%s is not opt-in", code)
		}
		if kept := WithoutLints(got, nil, nil); len(kept) != 0 {
			t.Errorf("%s: kept %+v with nothing enabled", code, kept)
		}
		if kept := WithoutLints(got, nil, map[string]bool{code: true}); len(kept) != len(got) {
			t.Errorf("%s: kept %+v once enabled, want %+v", code, kept, got)
		}
	}
}

// fixedBy applies the only fix of the only finding of code in src.
func fixedBy(t *testing.T, src, code string) string {
	t.Helper()
	const name = "lint.sysml"
	file := source.New(name, []byte(src))
	root := parser.New(file).ParseFile()
	idx := newTestIndex()
	idx.AddDocument(name, root)
	text := source.TextOf(map[string]*source.SourceFile{name: file}, nil)
	var found []diag.Diagnostic
	for _, d := range AnalyzeWithSource(name, source.KindSysML, root, nil, idx, Options{ModelHygiene: true}, text) {
		if d.Code == code {
			found = append(found, d)
		}
	}
	if len(found) != 1 || len(found[0].Fixes) != 1 || len(found[0].Fixes[0].Edits) != 1 {
		t.Fatalf("%s: got %+v, want one finding with one single-edit fix", code, found)
	}
	span, replacement := found[0].Fixes[0].Edits[0].Render([]byte(src))
	return src[:span.Offset] + replacement + src[span.End():]
}

// Each body fix leaves a document in which its lint no longer holds.
func TestHygieneBodyFixes(t *testing.T) {
	for _, c := range []struct {
		name, code, src, want string
	}{
		{"doc on a semicolon body", CodeMissingDoc,
			"part def Vehicle;", "part def Vehicle { doc /* TODO: describe Vehicle */ }"},
		{"doc in an empty body", CodeMissingDoc,
			"part def Vehicle {\n}", "part def Vehicle { doc /* TODO: describe Vehicle */ }"},
		{"doc before the first member", CodeMissingDoc,
			"part def Vehicle {\n\tattribute mass;\n}", "part def Vehicle {\n\tdoc /* TODO: describe Vehicle */\n\tattribute mass;\n}"},
		{"doc after a lone comment", CodeMissingDoc,
			"part def Vehicle { /* { later } */ }", "part def Vehicle { doc /* TODO: describe Vehicle */ /* { later } */ }"},
		{"doc after a lone note", CodeMissingDoc,
			"part def Vehicle {\n\t// later\n}", "part def Vehicle {\n\t// later\ndoc /* TODO: describe Vehicle */ }"},
		{"doc after a note ending in a brace", CodeMissingDoc,
			"part def Vehicle {\n\t// later {\n}", "part def Vehicle {\n\t// later {\ndoc /* TODO: describe Vehicle */ }"},
		{"doc of an unrestricted name", CodeMissingDoc,
			"part def 'A */ B';", "part def 'A */ B' { doc /* TODO: describe this element */ }"},
		{"enum value on a semicolon body", CodeEmptyEnum,
			"enum def Color;", "enum def Color { enum value1; }"},
		{"enum value beside a taken name", CodeEmptyEnum,
			"enum def Color { attribute value1; }", "enum def Color { enum value2; attribute value1; }"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := fixedBy(t, c.src, c.code)
			if got != c.want {
				t.Fatalf("fixed to %q, want %q", got, c.want)
			}
			if again := lintDiags(t, got, c.code, diag.ConformanceDefault); len(again) != 0 {
				t.Fatalf("the fixed document still reports %+v", again)
			}
			file := source.New("fixed.sysml", []byte(got))
			p := parser.New(file)
			p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("the fixed document does not parse: %+v", p.Diagnostics)
			}
		})
	}
}

// Every way of naming a definition uses it: an annotation, a prefix, a
// conjugation, a qualified value, a call, a constructor and a subject.
func TestUnusedDefinitionLintCountsEveryUse(t *testing.T) {
	const src = `package P {
	metadata def M;
	metadata def Tag :> Metaobjects::SemanticMetadata;
	port def Pd;
	attribute def Sig { attribute x; }
	calc def F { in a; return : ScalarValues::Real; }
	enum def Color { red; }
	part def Sub;
	constraint def C;
	requirement def R { subject s : Sub; }
	part def Holder {
		@M;
		port p : ~Pd;
		attribute c = Color::red;
		attribute v = F(1);
		action a { send new Sig(1) to self; }
		assert constraint k : C;
	}
	#Tag part tagged : Holder;
	requirement r : R;
}`
	if got := lintDiags(t, src, CodeUnusedDefinition, diag.ConformanceDefault); len(got) != 0 {
		t.Fatalf("got %+v, want every definition used", got)
	}
}
