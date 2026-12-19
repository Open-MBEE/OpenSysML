package main

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
)

const lintTypo = `package P {
	attribute def Ping;
	state def M { entry; then a; state a; state b; transition first a when Pnig then b; }
	action s { send new Ping() to self; }
}`

// The lints warn, even strictly, and -disable-lint silences one by its code.
func TestDisableLintSilencesALint(t *testing.T) {
	binary := buildCLI(t)
	wantReport(t, check(t, binary, lintTypo, "-validate"), 0, "`when Pnig` names no declaration", "did you mean Ping?")
	wantReport(t, check(t, binary, lintTypo, "-strict", "-validate"), 0, "warning[undeclared-signal]: `when Pnig`")
	got := check(t, binary, lintTypo, "-disable-lint", passes.CodeUndeclaredSignal+","+passes.CodeDeferredKeeperUnmarked, "-validate")
	wantReport(t, got, 0)
	if strings.Contains(got.output(), "Pnig") {
		t.Fatalf("a disabled lint still reported:\n%s", got.output())
	}
	wantReport(t, check(t, binary, lintTypo, "-disable-lint", "no-such-lint", "-validate"), 2, "no-such-lint")
}

func TestLintListAcceptsRepeatsAndCommas(t *testing.T) {
	var l lintList
	if err := l.Set(passes.CodeUndeclaredSignal + ", "); err != nil {
		t.Fatal(err)
	}
	if err := l.Set(passes.CodeDeferredKeeperUnmarked); err != nil {
		t.Fatal(err)
	}
	if got := l.String(); got != passes.CodeUndeclaredSignal+","+passes.CodeDeferredKeeperUnmarked {
		t.Fatalf("lintList = %q", got)
	}
	if err := l.Set("bogus"); err == nil {
		t.Fatal("an unknown code was accepted")
	}
}

const roundedLiteral = `package P { private import ScalarValues::*; attribute x : Real = 0.1; }`

// An opt-in lint is silent until -enable-lint names it, and -disable-lint wins.
func TestEnableLintReportsAnOptInLint(t *testing.T) {
	binary := buildCLI(t)
	quiet := check(t, binary, roundedLiteral, "-validate")
	wantReport(t, quiet, 0)
	if strings.Contains(quiet.output(), "rounded") {
		t.Fatalf("an opt-in lint reported by default:\n%s", quiet.output())
	}
	wantReport(t, check(t, binary, roundedLiteral, "-enable-lint", passes.CodeRoundedRealLiteral, "-validate"), 0,
		"warning[rounded-real-literal]: 0.1 is rounded to the nearest Real, 0.10000000000000001")
	both := check(t, binary, roundedLiteral, "-enable-lint", passes.CodeRoundedRealLiteral,
		"-disable-lint", passes.CodeRoundedRealLiteral, "-validate")
	wantReport(t, both, 0)
	if strings.Contains(both.output(), "rounded") {
		t.Fatalf("a disabled lint reported:\n%s", both.output())
	}
	wantReport(t, check(t, binary, roundedLiteral, "-enable-lint", "no-such-lint", "-validate"), 2, "no-such-lint")
}

// The model hygiene lints are silent until -enable-lint names them.
func TestEnableLintReportsTheModelHygieneLints(t *testing.T) {
	const model = `package P { part def wheel; enum def Color; }`
	binary := buildCLI(t)
	quiet := check(t, binary, model, "-validate")
	wantReport(t, quiet, 0)
	if strings.Contains(quiet.output(), "warning") {
		t.Fatalf("a model hygiene lint reported by default:\n%s", quiet.output())
	}
	all := strings.Join([]string{passes.CodeUnusedDefinition, passes.CodeMissingDoc, passes.CodeNamingConvention, passes.CodeEmptyEnum}, ",")
	wantReport(t, check(t, binary, model, "-enable-lint", all, "-validate"), 0,
		"warning[unused-definition]: part def wheel is named nowhere in the workspace",
		"warning[missing-doc]: enum def Color has no documentation",
		"warning[naming-convention]: part def wheel is named against the convention",
		"warning[empty-enum]: Color declares no enumerated value")
}

// The usage, redefinition and unit lints are silent until -enable-lint names them.
func TestEnableLintReportsTheUsageAndUnitLints(t *testing.T) {
	const model = `package P {
	private import SI::*;
	part def Base { attribute mass = 1 / 15 [km]; }
	part def Outer {
		attribute speed : ScalarValues::Real;
		part inner : Base { attribute :>> speed; }
	}
	calc def F { in a : ScalarValues::Real; in b : ScalarValues::Real; return r : ScalarValues::Real = a; }
}`
	binary := buildCLI(t)
	quiet := check(t, binary, model, "-validate")
	wantReport(t, quiet, 0)
	if strings.Contains(quiet.output(), "warning") {
		t.Fatalf("an opt-in lint reported by default:\n%s", quiet.output())
	}
	all := strings.Join([]string{passes.CodeUntypedUsage, passes.CodeUnusedParameter, passes.CodeRedefinitionOutsideInheritance, passes.CodeUnitPrecedence}, ",")
	wantReport(t, check(t, binary, model, "-enable-lint", all, "-validate"), 0,
		"warning[untyped-usage]: attribute mass states no type",
		"warning[unit-precedence]: the unit [km] measures 15 alone",
		"warning[redefinition-outside-inheritance]: speed is no feature Base declares or inherits",
		"warning[unused-parameter]: in parameter b of calc def F is named nowhere in its body")
	strict := check(t, binary, model, "-strict", "-enable-lint", all, "-validate")
	wantReport(t, strict, 2, "error[redefinition-resolves-to-nothing]")
	if strings.Contains(strict.output(), passes.CodeRedefinitionOutsideInheritance) {
		t.Fatalf("strict conformance reported the lint beside its error:\n%s", strict.output())
	}
}
