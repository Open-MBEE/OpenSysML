package passes

import (
	"strings"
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

// A declaration called by its short name alone is judged by that name.
func TestHygieneLintsJudgeAShortNameAlone(t *testing.T) {
	src := `package P {
	part def <w>;
	part def <Axle> { doc /* Carries the wheels. */ }
	part def <e> Engine { doc /* The prime mover. */ }
	part <Spare> : w;
	part <S2> spare2 : w;
}`
	wantLints(t, src, CodeMissingDoc,
		[]string{"part def w has no documentation"})
	wantLints(t, src, CodeNamingConvention,
		[]string{"part def w", "rename it to W"},
		[]string{"usage Spare", "rename it to spare"})
	const kerml = `package P {
	class <c>;
	feature x : c;
}`
	wantLintMessages(t, CodeMissingDoc, kermlDiags(t, kerml, CodeMissingDoc), "class c has no documentation")
	wantLintMessages(t, CodeNamingConvention, kermlDiags(t, kerml, CodeNamingConvention), "class c is named against the convention")
	wantLints(t, "package P {\n\tenum def <C>;\n\tenum def <S> Size;\n\tenum def;\n}", CodeEmptyEnum,
		[]string{"C declares no enumerated value"},
		[]string{"Size declares no enumerated value"},
		[]string{"this enumeration definition declares no enumerated value"})
}

// A word reserved by the other language alone needs no quotes here, so it is judged.
func TestNamingConventionJudgesTheOtherLanguagesKeyword(t *testing.T) {
	wantLints(t, "package P {\n\tpart def type;\n\tpart def 'part';\n}", CodeNamingConvention,
		[]string{"part def type", "rename it to Type"})
	const kerml = "package P {\n\tclass part;\n\tclass 'type';\n}"
	wantLintMessages(t, CodeNamingConvention, kermlDiags(t, kerml, CodeNamingConvention), "class part is named against the convention")
}

func TestConventionalName(t *testing.T) {
	for _, c := range []struct {
		name       string
		definition bool
		kind       source.Kind
		want       string
	}{
		{"vehicle", true, source.KindSysML, "Vehicle"},
		{"Vehicle", true, source.KindSysML, ""},
		{"_private", true, source.KindSysML, ""},
		{"élan", true, source.KindSysML, ""},
		{"To", false, source.KindSysML, ""},
		{"Part", false, source.KindSysML, ""},
		{"part", true, source.KindSysML, ""},
		{"def", true, source.KindSysML, ""},
		{"type", true, source.KindSysML, "Type"},
		{"type", true, source.KindKerML, ""},
		{"part", true, source.KindKerML, "Part"},
		{"type", true, source.KindUnknown, "Type"},
		{"part", true, source.KindUnknown, ""},
		{"Car", false, source.KindSysML, "car"},
		{"car", false, source.KindSysML, ""},
		{"ECU", false, source.KindSysML, ""},
		{"MAX_SPEED", false, source.KindSysML, ""},
		{"ECUnit", false, source.KindSysML, "ecUnit"},
		{"X1a", false, source.KindSysML, "x1a"},
		{"Spare Car", false, source.KindSysML, ""},
		{"", false, source.KindSysML, ""},
	} {
		got, ok := ConventionalName(c.name, c.definition, c.kind)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("ConventionalName(%q, %v, %v) = %q, %v, want %q", c.name, c.definition, c.kind, got, ok, c.want)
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

// A feature chain names a definition where the name it opens with, or a
// later member's qualifier, is qualified by one.
func TestUnusedDefinitionLintCountsAChainsQualifiers(t *testing.T) {
	const src = `package P {
	part def Lead { part c { attribute x = 1; } }
	part def Valued { part c { attribute x = 1; } }
	part def Qualifier { attribute z = 2; }
	package Pkg { part def Def { attribute f = 4; } }
	part def Unused { attribute x = 3; }
	part o { attribute x = 5; }
	part user {
		attribute y :> Lead::c.x;
		attribute k = Valued::c.x;
		attribute v = o.Qualifier::z;
		attribute d = o.Pkg::Def::f;
		attribute w = o.x;
	}
}`
	wantLintMessages(t, CodeUnusedDefinition, sysmlMessages(t, src, CodeUnusedDefinition),
		"part def Unused is named nowhere in the workspace")
}

// sysmlMessages returns the messages of the findings of src carrying code.
func sysmlMessages(t *testing.T, src, code string) []string {
	t.Helper()
	var out []string
	for _, d := range lintDiags(t, src, code, diag.ConformanceDefault) {
		out = append(out, d.Message)
	}
	return out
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

// lintFixedBy applies the only fix of the only finding of code in src.
func lintFixedBy(t *testing.T, src, code string) string {
	t.Helper()
	const name = "lint.sysml"
	file := source.New(name, []byte(src))
	root := parser.New(file).ParseFile()
	idx := newTestIndex()
	idx.AddDocument(name, root)
	text := source.TextOf(map[string]*source.SourceFile{name: file}, nil)
	var found []diag.Diagnostic
	for _, d := range AnalyzeWithSource(name, source.KindSysML, root, nil, idx, Options{ModelHygiene: true, UnusedDefinitions: true, RedefinitionsOutsideInheritance: true}, text) {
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
			"part def Orphan {\n    // only a note\n}", "part def Orphan {\n    // only a note\n    doc /* TODO: describe Orphan */\n}"},
		{"doc after a note in a nested body", CodeMissingDoc,
			"package P {\r\n\tpart def Orphan {\r\n\t\t// only a note\r\n\r\n\t}\r\n\tpart o : Orphan;\r\n}",
			"package P {\r\n\tpart def Orphan {\r\n\t\t// only a note\r\n\r\n\t\tdoc /* TODO: describe Orphan */\r\n\t}\r\n\tpart o : Orphan;\r\n}"},
		{"doc after a note on the opening line", CodeMissingDoc,
			"part def Orphan { // only a note\n}", "part def Orphan { // only a note\n    doc /* TODO: describe Orphan */\n}"},
		{"doc after a note ending in a brace", CodeMissingDoc,
			"part def Vehicle {\n\t// later {\n}", "part def Vehicle {\n\t// later {\n\tdoc /* TODO: describe Vehicle */\n}"},
		{"enum value after a lone note", CodeEmptyEnum,
			"enum def Color {\n\t// to come\n}", "enum def Color {\n\t// to come\n\tenum value1;\n}"},
		{"doc of an unrestricted name", CodeMissingDoc,
			"part def 'A */ B';", "part def 'A */ B' { doc /* TODO: describe this element */ }"},
		{"doc of a short name alone", CodeMissingDoc,
			"part def <W>;", "part def <W> { doc /* TODO: describe W */ }"},
		{"enum value on a semicolon body", CodeEmptyEnum,
			"enum def Color;", "enum def Color { enum value1; }"},
		{"enum value beside a taken name", CodeEmptyEnum,
			"enum def Color { attribute value1; }", "enum def Color { enum value2; attribute value1; }"},
		{"enum value beside a taken short name", CodeEmptyEnum,
			"enum def <C> { attribute <value1> low; }", "enum def <C> { enum value2; attribute <value1> low; }"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := lintFixedBy(t, c.src, c.code)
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

// kermlDiags analyzes src as a KerML document and returns the messages of the
// findings carrying code.
func kermlDiags(t *testing.T, src, code string) []string {
	t.Helper()
	const name = "lint.kerml"
	root := parser.New(source.New(name, []byte(src))).ParseFile()
	idx := newTestIndex()
	idx.AddDocument(name, root)
	var out []string
	for _, d := range AnalyzeWithOptions(name, source.KindKerML, root, nil, idx, Options{ModelHygiene: true, UnusedDefinitions: true, RedefinitionsOutsideInheritance: true}) {
		if d.Code == code {
			out = append(out, d.Message)
		}
	}
	return out
}

func wantLintMessages(t *testing.T, code string, got []string, wants ...string) {
	t.Helper()
	if len(got) != len(wants) {
		t.Fatalf("%s: got %d findings %q, want %d", code, len(got), got, len(wants))
	}
	for i, want := range wants {
		if !strings.Contains(got[i], want) {
			t.Errorf("%s: message %q, want it to contain %q", code, got[i], want)
		}
	}
}

// A port definition is reached through its implied conjugate too: each lint
// still reports it once.
func TestHygieneLintsReportAPortDefinitionOnce(t *testing.T) {
	const src = "package P {\n\tport def plug;\n}"
	for _, code := range []string{CodeMissingDoc, CodeNamingConvention, CodeUnusedDefinition} {
		if got := lintDiags(t, src, code, diag.ConformanceDefault); len(got) != 1 {
			t.Errorf("%s: got %d findings %+v, want 1", code, len(got), got)
		}
	}
	if got := lintDiags(t, "package P {\n\tport def Plug;\n}", CodeMissingDoc, diag.ConformanceDefault); len(got) != 1 {
		t.Errorf("port def Plug: got %d missing-doc findings %+v, want 1", len(got), got)
	}
}

// A KerML classifier is a definition to every lint, though the parser records
// it as a usage; a feature is a usage.
func TestHygieneLintsReadKerMLClassifiersAsDefinitions(t *testing.T) {
	const src = `package P {
	class Animal { doc /* A living thing. */ }
	class dog { doc /* A pet. */ }
	struct Unused { doc /* Nothing names it. */ }
	datatype d;
	behavior b; function f; predicate p; classifier c; metaclass m;
	feature Legs : Animal;
	feature pet : dog;
	feature others : d, b, f, p, c, m;
}`
	wantLintMessages(t, CodeNamingConvention, kermlDiags(t, src, CodeNamingConvention),
		"class dog is named against the convention that a definition name starts with an upper-case letter (UpperCamelCase); rename it to Dog",
		"datatype d", "behavior b", "function f", "predicate p", "classifier c", "metaclass m",
		"usage Legs is named against the convention that a usage name starts with a lower-case letter (lowerCamelCase); rename it to legs")
	wantLintMessages(t, CodeUnusedDefinition, kermlDiags(t, src, CodeUnusedDefinition),
		"struct Unused is named nowhere in the workspace")
	wantLintMessages(t, CodeMissingDoc, kermlDiags(t, src, CodeMissingDoc),
		"datatype d has no documentation", "behavior b", "function f", "predicate p", "classifier c", "metaclass m")
}
