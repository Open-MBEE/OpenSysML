package semantics

import (
	"errors"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// filterOf parses cond as a filter condition written at the document root of
// src, and returns the model, the condition, and the scope it is written in.
func filterOf(t *testing.T, src, cond string) (*Model, symbols.ElementFilter, *symbols.Scope) {
	t.Helper()
	m, root := buildModelNamed(t, "t.kerml", src)
	p := parser.New(source.New("<filter>", []byte(cond)))
	expr := p.ParseExpression()
	if expr == nil || len(p.Diagnostics) != 0 {
		t.Fatalf("failed to parse filter condition %q: %v", cond, p.Diagnostics)
	}
	return m, symbols.ElementFilter{Expr: expr, Scope: root, Span: expr.Span()}, root
}

// selects evaluates cond for the element named by each of names, and returns the
// verdict for each. A condition that cannot be evaluated fails the test: the
// unevaluable case is asserted on its own.
func selects(t *testing.T, src, cond string, names ...string) []bool {
	t.Helper()
	m, f, root := filterOf(t, src, cond)
	out := make([]bool, 0, len(names))
	for _, name := range names {
		got, err := m.EvalElementFilter(f, sym(t, root, name))
		if err != nil {
			t.Fatalf("%q for %s: unexpected error %v", cond, name, err)
		}
		out = append(out, got)
	}
	return out
}

// want asserts the verdicts a condition produces, in the order the elements were
// given.
func want(t *testing.T, cond string, got []bool, expect ...bool) {
	t.Helper()
	if len(got) != len(expect) {
		t.Fatalf("%q: got %d verdicts, want %d", cond, len(got), len(expect))
	}
	for i := range got {
		if got[i] != expect[i] {
			t.Fatalf("%q: verdicts %v, want %v", cond, got, expect)
		}
	}
}

// metadataModel declares a metadata type, a type specializing it, and elements
// annotated in each of the three ways metadata can be attached.
const metadataModel = `
	metadata def Safety {
		attribute isMandatory;
		attribute level;
	}
	metadata def CrashSafety :> Safety;
	metadata def Comfort;

	#Safety part def Belt;
	part seatBelt { @Safety{isMandatory = true; level = 3;} }
	part airBag { metadata crash : CrashSafety { isMandatory = false; level = 5; } }
	part radio;
	metadata comfort : Comfort about radio;
	part keylessEntry;
`

func TestFilterPrefixMetadata(t *testing.T) {
	const cond = "@Safety"
	want(t, cond, selects(t, metadataModel, cond, "Belt", "keylessEntry"), true, false)
}

// A package or namespace carries prefix metadata as a definition does, so a
// filter classifying by it selects an annotated one.
func TestFilterPrefixMetadataOnAPackage(t *testing.T) {
	const src = `
		metadata def Safety;
		#Safety package Restraints;
		#Safety namespace Airbags;
		package Audio;
	`
	want(t, "@Safety", selects(t, src, "@Safety", "Restraints", "Airbags", "Audio"), true, true, false)
}

func TestFilterBodyMetadata(t *testing.T) {
	const cond = "@Safety"
	want(t, cond, selects(t, metadataModel, cond, "seatBelt", "airBag", "keylessEntry"), true, true, false)
}

// Metadata stated `about` an element is owned by the metadata usage, not by the element,
// so it is not among the ownedAnnotations a filter reads (KerML 8.3.4.13.4).
func TestFilterAboutMetadata(t *testing.T) {
	const cond = "@Comfort"
	want(t, cond, selects(t, metadataModel, cond, "radio", "seatBelt"), false, false)
}

// A condition naming a metadata type selects an element annotated by a type
// specializing it (KerML conformance, via Model.AllSupertypes), and an element
// annotated only by the supertype does not satisfy the specialized condition.
func TestFilterSpecializedMetadataType(t *testing.T) {
	want(t, "@Safety", selects(t, metadataModel, "@Safety", "airBag"), true)
	want(t, "@CrashSafety", selects(t, metadataModel, "@CrashSafety", "airBag", "seatBelt"), true, false)
}

func TestFilterBooleanComposition(t *testing.T) {
	cases := map[string][]bool{
		"@Safety and @CrashSafety":                   {false, true},
		"@Safety or @Comfort":                        {true, true},
		"@Safety xor @CrashSafety":                   {true, false},
		"not @CrashSafety":                           {true, false},
		"@CrashSafety implies @Safety":               {true, true},
		"(@Safety or @Comfort) and not @CrashSafety": {true, false},
	}
	for cond, expect := range cases {
		want(t, cond, selects(t, metadataModel, cond, "seatBelt", "airBag"), expect...)
	}
}

// A feature of the candidate's annotation is read from the annotation body,
// whichever form attached it, and compared against a literal.
func TestFilterFeatureComparison(t *testing.T) {
	cases := map[string][]bool{
		"@Safety and Safety::isMandatory == true":      {true, false},
		"@Safety and (as Safety).level > 4":            {false, true},
		"@Safety and (as Safety).level == 3":           {true, false},
		"@CrashSafety and (as CrashSafety).level >= 5": {false, true},
		"@Safety and not (as Safety).isMandatory":      {false, true},
		"@Safety and (as Safety).level <= 3":           {true, false},
		"@Safety and (as Safety).isMandatory != true":  {false, true},
	}
	for cond, expect := range cases {
		want(t, cond, selects(t, metadataModel, cond, "seatBelt", "airBag"), expect...)
	}
}

// An Integer beyond float64's exact range is compared with a Real exactly, in
// either operand position, rather than rounded to the Real first.
func TestFilterWideIntegerAgainstReal(t *testing.T) {
	const src = `
		metadata def Count { attribute n; }
		part wide { @Count{n = 1180591620717411303425;} }
		part exact { @Count{n = 1180591620717411303424;} }
	`
	cases := map[string][]bool{
		"(as Count).n == 1180591620717411303424.0": {false, true},
		"(as Count).n != 1180591620717411303424.0": {true, false},
		"(as Count).n > 1180591620717411303424.0":  {true, false},
		"(as Count).n <= 1180591620717411303424.0": {false, true},
		"1180591620717411303424.0 < (as Count).n":  {true, false},
		"1180591620717411303424.0 == (as Count).n": {false, true},
	}
	for cond, expect := range cases {
		want(t, cond, selects(t, src, cond, "wide", "exact"), expect...)
	}
}

// A guarded condition is decided by its guard where that settles it, so reading
// a feature of an annotation an element does not carry is never reached.
func TestFilterGuardShortCircuits(t *testing.T) {
	const cond = "@CrashSafety and (as CrashSafety).level >= 5"
	want(t, cond, selects(t, metadataModel, cond, "airBag", "keylessEntry"), true, false)
}

// An unevaluable condition has no truth value: it reports why, and the caller
// that enumerates candidates keeps the element (SatisfiesElementFilter).
func TestFilterUnevaluableExpression(t *testing.T) {
	cases := []struct {
		cond      string
		candidate string
		reason    string
	}{
		{"@Nonexistent", "keylessEntry", "does not resolve"},
		{"someFunction(1)", "keylessEntry", "invocation"},
	}
	for _, tc := range cases {
		cond, reason := tc.cond, tc.reason
		m, f, root := filterOf(t, metadataModel, cond)
		cand := sym(t, root, tc.candidate)
		if _, err := m.EvalElementFilter(f, cand); err == nil {
			t.Fatalf("%q should not be evaluable", cond)
		} else if !errors.Is(err, ErrFilterUnevaluable) || !strings.Contains(err.Error(), reason) {
			t.Fatalf("%q: error %v, want unevaluable mentioning %q", cond, err, reason)
		}
		if !m.SatisfiesElementFilter(f, cand) {
			t.Fatalf("%q: an unevaluable condition must keep the element", cond)
		}
	}
}

// A feature nothing binds has an empty value sequence, so a condition reading it
// yields nothing and does not select: `#Safety part def Belt` binds no
// isMandatory and no level. `==` and `!=` are declared over `[0..1]` and do
// decide, nothing being equal only to nothing, which is why `!= true` holds of
// the element `== true` does not.
func TestFilterUnsetAnnotationFeature(t *testing.T) {
	cases := map[string][]bool{
		"@Safety and Safety::isMandatory == true": {false, true},
		"@Safety and (as Safety).level > 1":       {false, true},
		"@Safety and not (as Safety).isMandatory": {false, false},
		"@Safety and Safety::isMandatory != true": {true, false},
		"@Safety and (as Comfort).level > 1":      {false, false},
	}
	for cond, expect := range cases {
		want(t, cond, selects(t, metadataModel, cond, "Belt", "seatBelt"), expect...)
	}
}

// An annotation inherits the feature values its metadata type declares, so a
// condition reading a feature the annotation body leaves unbound sees the type's
// value rather than nothing.
func TestFilterAnnotationFeatureDefault(t *testing.T) {
	const src = `
		metadata def Certified { attribute isMandatory = true; }
		#Certified part def Belt;
		part def Radio;
	`
	const cond = "@Certified and Certified::isMandatory == true"
	want(t, cond, selects(t, src, cond, "Belt", "Radio"), true, false)
}

// A condition that evaluates to something other than a boolean cannot select
// elements, and says so.
func TestFilterNotBoolean(t *testing.T) {
	m, f, root := filterOf(t, metadataModel, "Safety::level")
	_, err := m.EvalElementFilter(f, sym(t, root, "seatBelt"))
	if err == nil || !errors.Is(err, ErrFilterNotBoolean) {
		t.Fatalf("a non-boolean condition should report ErrFilterNotBoolean, got %v", err)
	}
}

// A condition is compiled once and each candidate's verdict remembered, which is
// what makes filtering affordable on every import enumeration.
func TestFilterMemoization(t *testing.T) {
	m, f, root := filterOf(t, metadataModel, "@Safety")
	first := m.CompileElementFilter(f)
	if first != m.CompileElementFilter(f) {
		t.Fatal("compiling the same condition twice should reuse the predicate")
	}
	cand := sym(t, root, "seatBelt")
	if _, err := m.EvalElementFilter(f, cand); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := m.filterVerdicts[filterKey{pred: first, cand: cand}]; !ok {
		t.Fatal("a decided verdict should be remembered")
	}
}

// A declared `filter` member compiles to a predicate over its candidate, which
// is the route the validation pass takes.
func TestCompilingADeclaredFilterMember(t *testing.T) {
	m, root := buildModel(t, metadataModel+"\npackage P { filter @Safety; }")
	pkg := sym(t, root, "P")
	filters := symbols.NamespaceFiltersIn(pkg.Scope)
	if len(filters) != 1 {
		t.Fatalf("NamespaceFiltersIn(P) = %d filters, want 1", len(filters))
	}
	pred := m.CompileElementFilter(filters[0])
	if pred == nil || pred.Op != symbols.FilterClassify {
		t.Fatalf("compiled `filter @Safety;` = %+v, want a classification", pred)
	}
	if got, err := m.EvalElementFilter(filters[0], sym(t, root, "seatBelt")); err != nil || !got {
		t.Fatalf("the declared filter should select seatBelt, got %v err=%v", got, err)
	}
}

// A chain rooted in an unfeatured feature evaluates through every hop, and the
// read feature's value evaluates where it is written, so a value computed from
// its siblings answers too ([KerML, 8.3.4.8.4; 8.3.4.8.5]).
func TestFilterChainThroughNestedFeatures(t *testing.T) {
	const src = `
		attribute root {
			attribute n = 1;
			attribute m = n + 1;
			attribute inner { attribute k = 3; }
		}
		part seatBelt;
	`
	want(t, "root.inner.k == 3", selects(t, src, "root.inner.k == 3", "seatBelt"), true)
	want(t, "root.inner.k == 4", selects(t, src, "root.inner.k == 4", "seatBelt"), false)
	want(t, "(root.inner).k == 3", selects(t, src, "(root.inner).k == 3", "seatBelt"), true)
	want(t, "root.inner::k == 3", selects(t, src, "root.inner::k == 3", "seatBelt"), true)
	want(t, "root.m == 2", selects(t, src, "root.m == 2", "seatBelt"), true)
}

// TestChainHopsWalksAChainOfAnyLength: a chain nests one level per hop, so collecting its
// hops takes no call depth: a million of them fit a stack far smaller than recursion needs.
func TestChainHopsWalksAChainOfAnyLength(t *testing.T) {
	const hops = 1_000_000
	var chain *ast.FeatureChainExpr
	var operand ast.Node = &ast.FeatureReference{}
	for range hops {
		member := &ast.QualifiedName{}
		member.SetSingleton(ast.NameSegment{Text: "next"})
		chain = &ast.FeatureChainExpr{Operand: operand, Member: member}
		operand = chain
	}
	defer debug.SetMaxStack(debug.SetMaxStack(8 << 20))
	if got := chainHops(chain); len(got) != hops || got[0] != "next" {
		t.Fatalf("got %d hops, want %d", len(got), hops)
	}
}

// TestConstFoldsCopyNoFoldedValue: remembering what each operator of a condition folds to
// costs about what folding it once does, however large the values on the way.
func TestConstFoldsCopyNoFoldedValue(t *testing.T) {
	src := "2 ** 1000000" + strings.Repeat(" + 1", 1000) + " > 0"
	expr := parser.New(source.New("<e>", []byte(src))).ParseExpression().(*ast.OperatorExpr)
	allocated := func(f func()) uint64 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		f()
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	once := allocated(func() { EvalConst(expr) })
	remembered := allocated(func() {
		if kind, ok := (constFolds{}).of(expr); !ok || kind.Kind != symbols.FilterValueBool || !kind.Bool {
			t.Errorf("got %+v ok=%v, want true", kind, ok)
		}
	})
	if remembered > once+once/2+1<<20 {
		t.Errorf("remembering the folds allocated %d bytes, folding once %d", remembered, once)
	}
}
