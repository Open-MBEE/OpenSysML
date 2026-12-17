package passes

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestUntypedUsageLint(t *testing.T) {
	wantLints(t, `package P {
	part def Wheel;
	part def Car {
		part wheel;
		attribute mass;
		item cargo { attribute weight = 3; }
		port plug;
		action drive;
		state running;
		part spare : Wheel;
	}
}`, CodeUntypedUsage,
		[]string{"part wheel states no type, subsetting or redefinition"},
		[]string{"attribute mass states no type"},
		[]string{"item cargo states no type"},
		[]string{"attribute weight states no type"},
		[]string{"port plug states no type"},
		[]string{"action drive states no type"},
		[]string{"state running states no type"})
}

// A state of a state body is reported whether or not it has a body of its own.
func TestUntypedUsageLintReportsSubstates(t *testing.T) {
	wantLints(t, `package P {
	state def Machine { entry; then idle; state idle; state busy { state inner; } }
}`, CodeUntypedUsage,
		[]string{"state idle states no type"},
		[]string{"state busy states no type"},
		[]string{"state inner states no type"})
}

// A keyword of metadata that is not semantic types nothing.
func TestUntypedUsageLintReportsUnderAPlainKeyword(t *testing.T) {
	wantLints(t, `package P {
	metadata def Safety;
	part def Car { #Safety part belt; }
}`, CodeUntypedUsage,
		[]string{"part belt states no type"})
}

func TestUntypedUsageLintSilent(t *testing.T) {
	cases := []struct{ name, src string }{
		{"typed, subsetting, redefining", `package P { part def A { part p : A; } part a : A { part q :> p; part :>> p; part r subsets p; } }`},
		{"unnamed", `package P { part def A; part : A; part def B { part; } }`},
		{"parameter", `package P { action def Act { in item x; out attribute y; inout part z; } }`},
		{"enumerated value", `package P { enum def Color { red; enum green; } }`},
		{"variant", `package P { part def A; variation part def V :> A { variant part small; } }`},
		{"end", `package P { connection def Link { end part source; end part target; } }`},
		{"statement action", `package P { attribute def S; part def A { attribute n : S; action a : Actions::Action { action w accept S; action s send new S() to self; action g assign n := 1; action stop terminate; } } }`},
		{"prefixed action", `package P { part def A { perform action run; exhibit state mode; state def M { entry action init; do action work; exit action done; } } }`},
		{"other kinds", `package P { part def A { ref r; connection c; constraint k { true } requirement need; calc total; occurrence o; } }`},
		{"user keyword", `package P { private import Metaobjects::SemanticMetadata; part def Base; part bases : Base[*]; metadata def logical :> SemanticMetadata { :>> baseType = bases meta SysML::PartUsage; } #logical part controller; }`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, mode := range []diag.ConformanceMode{diag.ConformanceDefault, diag.ConformanceStrict} {
				if got := lintDiags(t, c.src, CodeUntypedUsage, mode); len(got) != 0 {
					t.Errorf("%s: got %+v, want no finding", mode, got)
				}
			}
		})
	}
	if got := kermlDiags(t, "package P {\n\tclass C { feature f; }\n}", CodeUntypedUsage); len(got) != 0 {
		t.Errorf("KerML: got %q, want no finding", got)
	}
}

func TestUnusedParameterLint(t *testing.T) {
	cases := []struct {
		name  string
		src   string
		wants [][]string
	}{
		{"calculation", `package P { calc def F { in a; in b; return r = a * 2; } }`,
			[][]string{{"in parameter b of calc def F is named nowhere in its body"}}},
		{"constraint", `package P { constraint def C { in x; in y; x > 0 } }`,
			[][]string{{"in parameter y of constraint def C"}}},
		{"action", `package P { action def Act { in p; inout q; out r; action step { in z = p; } } }`,
			[][]string{{"inout parameter q of action def Act"}}},
		{"requirement", `package P { requirement def R { in limit; in actual; require constraint { actual > 0 } } }`,
			[][]string{{"in parameter limit of requirement def R"}}},
		{"beside a subject", `package P { part def V { attribute m; } requirement def R { subject v : V; in limit; in spare; require constraint { v.m <= limit } } }`,
			[][]string{{"in parameter spare of requirement def R"}}},
		{"short name", `package P { calc def F { in <a> first; in <b> second; return r = a; } }`,
			[][]string{{"in parameter second of calc def F"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wantLints(t, c.src, CodeUnusedParameter, c.wants...)
		})
	}
}

func TestUnusedParameterLintSilent(t *testing.T) {
	cases := []struct{ name, src string }{
		{"signature alone", `package P { action def Focus { doc /* Focuses. */ in scene; out image; } }`},
		{"subject and inputs alone", `package P { part def V; requirement def R { doc /* Limits. */ subject v : V; actor a : V; in limit; in actual; } }`},
		{"abstract", `package P { abstract calc def F { in a; return r = 1; } }`},
		{"used in a chain", `package P { part def V { attribute m; } calc def F { in v : V; return r = v.m; } }`},
		{"used in a nested body", `package P { action def Act { in p; action outer { action inner { in z = p; } } } }`},
		{"used by a flow", `package P { action def Act { in item p; action a { in item x; } flow from p to a.x; } }`},
		{"used by another parameter", `package P { calc def F { in a; in b = a; return r = b; } }`},
		{"redefining", `package P { calc def F { in a; return r = a; } calc def G :> F { in :>> a; return :>> r = 1; } }`},
		{"output", `package P { action def Act { out result; action step; } }`},
		{"unnamed", `package P { part def V; action def Act { in : V; action step; } }`},
		{"definition of no behavior", `package P { part def A { in port p; part q; } }`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, mode := range []diag.ConformanceMode{diag.ConformanceDefault, diag.ConformanceStrict} {
				if got := lintDiags(t, c.src, CodeUnusedParameter, mode); len(got) != 0 {
					t.Errorf("%s: got %+v, want no finding", mode, got)
				}
			}
		})
	}
	if got := kermlDiags(t, "package P {\n\tfunction F { in a; in b; return r = a; }\n}", CodeUnusedParameter); len(got) != 0 {
		t.Errorf("KerML: got %q, want no finding", got)
	}
}

const redefinitionOutside = `package P {
	part def Base { attribute mass; }
	part def Outer {
		attribute speed;
		part inner : Base { attribute :>> speed; attribute :>> mass; }
	}
}`

// What strict conformance refuses is the lint in the default mode, never both.
func TestRedefinitionOutsideInheritanceLint(t *testing.T) {
	got := lintDiags(t, redefinitionOutside, CodeRedefinitionOutsideInheritance, diag.ConformanceDefault)
	if len(got) != 1 {
		t.Fatalf("default mode: got %+v, want one finding", got)
	}
	wantLintMessages(t, CodeRedefinitionOutsideInheritance, []string{got[0].Message},
		"speed is no feature Base declares or inherits: the name reaches P::Outer::speed through")
	if text := redefinitionOutside[got[0].Span.Offset:got[0].Span.End()]; text != "speed" {
		t.Errorf("span covers %q, want the name written", text)
	}
	if got := lintDiags(t, redefinitionOutside, CodeRedefinitionOutsideInheritance, diag.ConformanceStrict); len(got) != 0 {
		t.Errorf("strict mode: got %+v, want the error alone", got)
	}
	for mode, want := range map[diag.ConformanceMode]int{diag.ConformanceDefault: 0, diag.ConformanceStrict: 1} {
		if n := len(strictErrors(t, redefinitionOutside, mode)); n != want {
			t.Errorf("%s: %d %s errors, want %d", mode, n, CodeRedefinitionResolvesToNothing, want)
		}
	}
}

// strictErrors is the strict-conformance refusals of src's redefinitions in mode.
func strictErrors(t *testing.T, src string, mode diag.ConformanceMode) []diag.Diagnostic {
	t.Helper()
	const name = "lint.sysml"
	root := parser.New(source.New(name, []byte(src))).ParseFile()
	idx := newTestIndex()
	idx.AddDocument(name, root)
	var out []diag.Diagnostic
	for _, d := range AnalyzeWithOptions(name, source.KindSysML, root, nil, idx, Options{Conformance: mode, ModelHygiene: true}) {
		if d.Code == CodeRedefinitionResolvesToNothing {
			out = append(out, d)
		}
	}
	return out
}

func TestRedefinitionOutsideInheritanceLintSilent(t *testing.T) {
	cases := []struct{ name, src string }{
		{"inherited", `package P { part def Base { attribute mass; } part def Sub :> Base { attribute :>> mass; } part b : Base { attribute :>> mass; } }`},
		{"qualified", `package P { part def Base { attribute mass; } part def Sub :> Base { attribute :>> Base::mass; } }`},
		{"untyped owner", `package P { part def Outer { attribute speed; part inner { attribute :>> speed; } } }`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := lintDiags(t, c.src, CodeRedefinitionOutsideInheritance, diag.ConformanceDefault); len(got) != 0 {
				t.Errorf("got %+v, want no finding", got)
			}
			if got := strictErrors(t, c.src, diag.ConformanceStrict); len(got) != 0 {
				t.Errorf("strict conformance refuses %+v, so the lint is not its counterpart here", got)
			}
		})
	}
}

const unitImports = "private import SI::*; private import ISQ::*; private import ScalarValues::*; "

func TestUnitPrecedenceLint(t *testing.T) {
	cases := []struct {
		name  string
		src   string
		wants [][]string
	}{
		{"quotient", `attribute a = 1 / 15 [km];`,
			[][]string{{"the unit [km] measures 15 alone", "`1 / 15 [km]` applies '/' to a quantity in km", "write `(1 / 15) [km]`"}}},
		{"remainder", `attribute a = 7 % 2 [km];`, [][]string{{"`(7 % 2) [km]`"}}},
		{"power", `attribute a = 2 ** 3 [km];`, [][]string{{"`(2 ** 3) [km]`"}}},
		{"signed magnitude", `attribute a = 1 / -15 [km];`, [][]string{{"`(1 / -15) [km]`"}}},
		{"whole chain", `attribute a = 1 / 3 * 2 / 15 [km];`, [][]string{{"`(1 / 3 * 2 / 15) [km]`"}}},
		{"real literals", `attribute a = 1.0 / 2.5 [kg];`, [][]string{{"`(1.0 / 2.5) [kg]`"}}},
		{"unit expression", `attribute a = 1 / 15 [km / h];`, [][]string{{"the unit [km / h] measures 15 alone"}}},
		{"across lines", "attribute a = 1 /\n\t\t15 [km];", [][]string{{"`1 / 15 [km]`", "`(1 / 15) [km]`"}}},
		{"number-typed left operand", `attribute n : Real; attribute a = n / 15 [km];`, [][]string{{"`(n / 15) [km]`"}}},
		{"number-typed magnitude", `attribute n : Integer; attribute a = 1 / n [km];`, [][]string{{"the unit [km] measures n alone"}}},
		{"grouped left operand", `attribute a = (1 + 2) / 15 [km];`, [][]string{{"`((1 + 2) / 15) [km]`"}}},
		{"constraint", `constraint { 1 / 15 [km] > 0 [km] }`, [][]string{{"`(1 / 15) [km]`"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wantLints(t, "package P { "+unitImports+"part def V { "+c.src+" } }", CodeUnitPrecedence, c.wants...)
		})
	}
}

func TestUnitPrecedenceLintSilent(t *testing.T) {
	cases := []struct{ name, src string }{
		{"parenthesized result", `attribute a = (1 / 15) [km];`},
		{"parenthesized quantity", `attribute a = 1 / (15 [km]);`},
		{"parenthesized after a note", `attribute a = 1 / /* reciprocal */ (15 [km]);`},
		{"parenthesized signed quantity", `attribute a = 1 / -(15 [km]);`},
		{"product", `attribute a = 2 * 15 [km];`},
		{"product under a quotient", `attribute a = 1 / 2 * 15 [km];`},
		{"quantity on the left", `attribute r : LengthValue = 2 [mm]; attribute a = r / 15 [km];`},
		{"dimensionless quantity on the left", `attribute a = 1 [rad] / 15 [km];`},
		{"dimensionless quantity feature on the left", `attribute t : AngularMeasureValue = 1 [rad]; attribute a = t / 15 [km];`},
		{"quantity inside the left operand", `attribute a = (2 * 1 [rad]) / 15 [km];`},
		{"quantity-typed magnitude", `attribute r : LengthValue = 2 [mm]; attribute a = 1 / r [km];`},
		{"undetermined left operand", `attribute n; attribute a = n / 15 [km];`},
		{"sum", `attribute a = 1 + 15 [km];`},
		{"dimensionless unit", `attribute a = 1 / 15 [one];`},
		{"sequence index", `attribute xs : Integer[3] = (1, 2, 3); attribute a = 6 / xs#(2);`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := "package P { " + unitImports + "part def V { " + c.src + " } }"
			if got := lintDiags(t, src, CodeUnitPrecedence, diag.ConformanceDefault); len(got) != 0 {
				t.Errorf("got %+v, want no finding", got)
			}
		})
	}
}

// The quick fix measures the whole result in the unit.
func TestUnitPrecedenceFix(t *testing.T) {
	src := "package P { " + unitImports + "attribute a = 1 / -15 [km]; }"
	got := lintDiags(t, src, CodeUnitPrecedence, diag.ConformanceDefault)
	if len(got) != 1 || len(got[0].Fixes) != 1 {
		t.Fatalf("got %+v, want one finding with one fix", got)
	}
	if fixed := applyFixes(t, []byte(src), got); !strings.Contains(fixed, "attribute a = (1 / -15) [km];") {
		t.Errorf("fixed text %q", fixed)
	}
	if again := lintDiags(t, applyFixes(t, []byte(src), got), CodeUnitPrecedence, diag.ConformanceDefault); len(again) != 0 {
		t.Errorf("the fixed model still reports %+v", again)
	}
}
