package passes

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// wantNotation asserts one warning per want, matched by code and message
// substring, and nothing else.
func wantNotation(t *testing.T, name, src, code string, wants ...string) {
	t.Helper()
	wantNotationOf(t, diag.SeverityWarning, name, src, code, wants...)
}

// wantNotationError is wantNotation for a finding that is an error in the
// default mode, where no conformance option asked for it.
func wantNotationError(t *testing.T, name, src, code string, wants ...string) {
	t.Helper()
	wantNotationOf(t, diag.SeverityError, name, src, code, wants...)
}

// wantNotationOf asserts one finding of the severity per want, and nothing else.
func wantNotationOf(t *testing.T, severity diag.Severity, name, src, code string, wants ...string) {
	t.Helper()
	root, pd, idx := analyzeInputs(t, name, src)
	if len(pd) != 0 {
		t.Fatalf("%s: extension notation must stay parsed, got errors %+v", src, pd)
	}
	got := NonstandardNotationPass{}.Run(NewContext(name, idx, pd), name, root)
	if len(got) != len(wants) {
		t.Fatalf("%s: got %d diagnostics %+v, want %d", src, len(got), got, len(wants))
	}
	for i, want := range wants {
		if got[i].Severity != severity {
			t.Errorf("%s: severity = %v, want %v", src, got[i].Severity, severity)
		}
		if got[i].Code != code {
			t.Errorf("%s: code = %q, want %q", src, got[i].Code, code)
		}
		if !strings.Contains(got[i].Message, want) {
			t.Errorf("%s: message = %q, want it to contain %q", src, got[i].Message, want)
		}
	}
}

// wantSilent asserts a document parses without error and carries no notation
// diagnostic: a source that failed to parse would be silent for the wrong
// reason.
func wantSilent(t *testing.T, name, src string) {
	t.Helper()
	root, pd, idx := analyzeInputs(t, name, src)
	if len(pd) != 0 {
		t.Fatalf("%s: parse errors %+v", src, pd)
	}
	if got := (NonstandardNotationPass{}).Run(NewContext(name, idx, pd), name, root); len(got) != 0 {
		t.Fatalf("%s: got %+v, want no diagnostics", src, got)
	}
}

// `namespace` is KerML-only notation: both its body forms are an error in a
// SysML file in every mode, and neither is reported in a KerML one.
func TestNamespaceInSysMLIsKerMLNotation(t *testing.T) {
	for _, src := range []string{
		"namespace N { }",
		"namespace N;",
		"package P { namespace N; }",
	} {
		wantNotationOf(t, diag.SeverityError, "a.sysml", src, CodeKerMLNotation, "`namespace` is KerML notation")
	}
}

// A document of no file kind — the REPL and CLI buffer — takes the SysML reading,
// so its `namespace` is an error rather than silently accepted.
func TestNamespaceInAnUnnamedDocumentIsKerMLNotation(t *testing.T) {
	wantNotationOf(t, diag.SeverityError, "<repl>", "namespace N;", CodeKerMLNotation, "`namespace` is KerML notation")
}

func TestNamespaceInKerMLIsSilent(t *testing.T) {
	for _, src := range []string{
		"namespace N { }",
		"namespace N;",
		"package P { namespace N; }",
	} {
		wantSilent(t, "a.kerml", src)
	}
}

// `featured by` is KerML-only notation: the SysML grammar has no featuring
// clause, so a SysML file is warned and a KerML one is silent.
func TestFeaturedByInSysMLIsKerMLNotation(t *testing.T) {
	const want = "`featured by` is KerML notation"
	wantNotation(t, "a.sysml", "package P { part def A; part x featured by A; }", CodeKerMLNotation, want)
	// A list states one featuring per target, so each is reported.
	wantNotation(t, "a.sysml", "package P { part def A; part def B; part x featured by A, B; }",
		CodeKerMLNotation, want, want)
}

func TestFeaturedByInKerMLIsSilent(t *testing.T) {
	wantSilent(t, "a.kerml", "package P { class A; class B; feature x featured by A, B; }")
}

// The remaining KerML relationship clauses — `disjoint from`, `unions`,
// `intersects`, `differences`, `chains`, `inverse of` — appear nowhere in
// SysML.xtext either, so a SysML file carrying one is warned the same way.
func TestKerMLRelationshipClausesInSysML(t *testing.T) {
	wantNotation(t, "a.sysml", "package P { part y; part x disjoint from y; }",
		CodeKerMLNotation, "`disjoint from` is KerML notation: the SysML v2 grammar has no disjoining clause")
	wantNotation(t, "a.sysml", "package P { part def A; part def X unions A; }",
		CodeKerMLNotation, "`unions` is KerML notation: the SysML v2 grammar has no unioning clause")
}

func TestKerMLRelationshipClausesInKerMLAreSilent(t *testing.T) {
	wantSilent(t, "a.kerml", "package P { class A; class X disjoint from A unions A; feature x chains a.b; }")
}

// The state notation with no production of its own is reported, one warning per
// construct.
func TestStateExtensionsAreReported(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"state def S { choice c; }", "write `#choice state c;`"},
		{"state def S { junction j; }", "write `#junction state j;`"},
		{"state def S { history h; }", "write `#shallowHistory state h;`"},
		{"state def S { shallow history h; }", "write `#shallowHistory state h;`"},
		{"state def S { deep history h; }", "write `#deepHistory state h;`"},
	} {
		wantNotation(t, "a.sysml", tc.src, CodeNonstandardNotation, tc.want)
	}
}

// A transition stating its ends with `first` and `then` is standard.
func TestStandardTransitionStaysSilent(t *testing.T) {
	wantSilent(t, "a.sysml", "state def S { state a; state b; transition first a then b; }")
}

// A transition's effect (SysML v2 8.2.2.18.3) is no bare braces and writes no
// `perform`. The pilot refuses both spellings.
func TestNonstandardTransitionEffectsAreReported(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"state def S { state a; state b; transition first a do { } then b; }", "write `do action { … }`"},
		{"state def S { attribute x; state a; state b; transition first a do { assign x := 1; } then b; }", "write `do action { … }`"},
		{"state def S { action n; state a; state b; transition first a do perform n then b; }", "write `do a` or `do action a`"},
		{"state def S { state a; state b; transition first a do perform action n then b; }", "write `do a` or `do action a`"},
	} {
		wantNotation(t, "a.sysml", tc.src, CodeNonstandardNotation, tc.want)
	}
}

// The effects the grammar states stay silent, the transition's own body included.
func TestStandardTransitionEffectsStaySilent(t *testing.T) {
	for _, src := range []string{
		"state def S { state a; state b; transition first a do then b; }",
		"state def S { action n; state a; state b; transition first a do n then b; }",
		"state def S { action n; state a; state b; transition first a do n { } then b; }",
		"state def S { state a; state b; transition first a do action { } then b; }",
		"state def S { state a; state b; transition first a do action n then b; }",
		"state def S { attribute x; state a; state b; transition first a do assign x := 1 then b; }",
		"package P { attribute def Sig; state def S { state a; state b; transition first a do accept Sig then b; } }",
		"state def S { state a; state b; transition first a then b { } }",
		"state def S { state a; state b; transition first a do then b { } }",
	} {
		wantSilent(t, "a.sysml", src)
	}
}

// A `return` declares a result parameter, which is standard, and a computed
// result is the body's trailing expression, which is standard too.
func TestResultParametersAndTrailingExpressionsStaySilent(t *testing.T) {
	for _, tc := range []struct {
		name, src string
	}{
		{"bare_name", "calc c { in a : Real; return a; }"},
		{"named_result_parameter", "calc c { return result : Real = 1.0; }"},
		{"trailing_literal", "calc c { in a : Real; 42 }"},
		{"trailing_arithmetic", "calc c { in basePrice : Real; basePrice * 2.0 }"},
		{"trailing_invocation", "calc c { in dx : Real; sqrt(dx*dx) }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantSilent(t, "a.sysml", tc.src)
		})
	}
}

func TestNotationWarningsPointAtTheirKeywords(t *testing.T) {
	src := `state def S {
		state a;
		choice c;
		junction j;
	}`
	root, pd, idx := analyzeInputs(t, "a.sysml", src)
	if len(pd) != 0 {
		t.Fatalf("%s: parse errors %+v", src, pd)
	}
	got := (NonstandardNotationPass{}).Run(NewContext("a.sysml", idx, pd), "a.sysml", root)
	if len(got) != 2 {
		t.Fatalf("%s: got %d diagnostics %+v, want 2", src, len(got), got)
	}
	for i, want := range []struct {
		line, length int
	}{
		{3, len("choice")},
		{4, len("junction")},
	} {
		if line := strings.Count(src[:got[i].Span.Offset], "\n") + 1; line != want.line {
			t.Errorf("diagnostic %d is on line %d, want %d", i, line, want.line)
		}
		if got[i].Span.Len != want.length {
			t.Errorf("diagnostic %d spans %d bytes, want %d", i, got[i].Span.Len, want.length)
		}
	}
}

func TestStandardConstraintAndRequirementConditionsStaySilent(t *testing.T) {
	for _, tc := range []struct {
		name, src string
	}{
		{"bare_condition", "constraint validRange { in x : Real; x >= 0 }"},
		{"named_constraint_assertion", "part def P { assert constraint c1 : C; }"},
		{"satisfy_assertion", "requirement def R { assert satisfy r by q; }"},
		{"metadata_constraint_assumption", "requirement def R { assume #goal constraint payloadMassLimit; }"},
		{"named_requirement_constraint", "requirement def R { require constraint c; }"},
		{"bare_requirement_reference", "requirement def R { require c; }"},
		{"concern_bare_reference", "concern def C { require c; }"},
		{"requirement_feature_reference", "requirement r { assume x.y; }"},
		{"objective_feature_reference", "case def C { objective o { require x.y; } }"},
		{"named_assumption_with_body", "requirement def R { assume constraint c { 1 > 0 } }"},
		{"named_requirement_with_body", "requirement def R { require constraint c { 1 > 0 } }"},
		{"anonymous_assumption_body", "requirement def R { assume constraint { 1 > 0 } }"},
		{"anonymous_requirement_body", "requirement def R { require constraint { 1 > 0 } }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantSilent(t, "a.sysml", tc.src)
		})
	}
}

// Notation the pinned grammars do define stays silent: a false extension warning
// on standard notation is the worse defect.
func TestStandardNotationIsSilent(t *testing.T) {
	for _, src := range []string{
		"package P { part def Widget; }",
		"state def S { entry; then a; state a; }",
		"state def S { state a { entry action x; do action y; exit action z; } }",
		"state s parallel { state a; state b; }",
		"state def S { state a; state b; transition first a then b; }",
		"state def S { state a; state b; first a then b; }",
		"action def A { first start; then done; }",
		"action def A { fork f; join j; merge m; decide d; }",
		"action def A { action a; action b; succession a then b; }",
		"action def A { action t; action e; if true then t; else e; }",
		"action def A { while true { action a; } }",
		// The words we no longer reserve are ordinary names.
		"package P { attribute done : Boolean; attribute region : Boolean; }",
		"package P { part def final; part def history; part def defer; }",
		"package P { attribute initial = 1; attribute choice = 2; attribute junction = 3; }",
		"package P { attribute deep = 1; attribute shallow = 2; attribute decision = 3; }",
	} {
		wantSilent(t, "a.sysml", src)
	}
}

// `bind` relates two features (SysML.xtext:1020), so the standard
// feature-valued forms are silent.
func TestFeatureValuedBindingIsSilent(t *testing.T) {
	wantSilent(t, "a.sysml", "part def P { attribute a; attribute b; bind a = b; }")
	wantSilent(t, "a.sysml", "part def P { part a { attribute x; } attribute b; bind b = a.x; }")
}

// An InitialNodeMember is reachable from ActionBodyItem alone, so a
// one-ended `first` is standard in an action body and a parse error anywhere
// else (see the negative parser tests).
func TestOneEndedFirstInsideAnActionBodyIsSilent(t *testing.T) {
	wantSilent(t, "a.sysml", "action def A { action a; first a; }")
	wantSilent(t, "a.sysml", "action def A { action outer { action a; first a; } }")
	wantSilent(t, "a.sysml", "part def P { action a { action b; first b; } }")
}

// ActionBodyItem hangs a target succession off an action node, a behavior usage
// or a one-ended `first` alone, so one written after a `succession`, a comment,
// a two-ended `first a then b;` or a structural usage is ours.
func TestTargetSuccessionAfterANonActionMemberIsAnExtension(t *testing.T) {
	const after = "after a member that is not an action node"
	wantNotation(t, "a.sysml", "action def A { action a; decide d; succession s first d if true then a; else a; }",
		CodeNonstandardNotation, "`else <target>;` "+after)
	wantNotation(t, "a.sysml", "action def A { action a; merge m; succession first m then a; then a; }",
		CodeNonstandardNotation, "`then <target>;` "+after)
	wantNotation(t, "a.sysml", "action def A { action a; comment /* c */ if true then a; }",
		CodeNonstandardNotation, "`if <guard> then <target>;` "+after)
	wantNotation(t, "a.sysml", "action def A { action a; action b; first a then b; then a; }",
		CodeNonstandardNotation, "`then <target>;` "+after)
	wantNotation(t, "a.sysml", "action def A { action a; part p; then a; }",
		CodeNonstandardNotation, "`then <target>;` "+after)
	wantNotation(t, "a.sysml", "action def A { action a; doc /* d */ then a; }",
		CodeNonstandardNotation, "`then <target>;` "+after)

	wantSilent(t, "a.sysml", "action def A { action a; decide d; else a; succession s first d if true then a; }")
	wantSilent(t, "a.sysml", "action def A { action a; first a; then a; then a; if true then a; else a; }")
	wantSilent(t, "a.sysml", "action def A { action a; merge m { } then a; }")
	wantSilent(t, "a.sysml", "action def A { action a; then decide; if true then a; else a; }")
	wantSilent(t, "a.sysml", "action def A { action a; then action b; then a; }")
	wantSilent(t, "a.sysml", "action def A { action a; action b; first a then b; then action c; else b; }")
	wantSilent(t, "a.sysml", "action def A { action a; send 1 to a; then a; }")
	wantSilent(t, "a.sysml", "action def A { action a; assign a := 1; then a; }")
	wantSilent(t, "a.sysml", "state def S { attribute c : Boolean; entry; if c then a; if not c then b; then a; state a; state b; }")
	wantSilent(t, "a.sysml", "state def S { entry action w { } then a; state a; }")
	wantSilent(t, "a.sysml", "part def V { exhibit state vs { entry; then on; state on; then off; state off; } }")
	wantSilent(t, "a.sysml", "part def P { action a; action b; first a then b; }")
	wantSilent(t, "a.kerml", "behavior A { step a; then a; }")
}

// StateBodyItem (SysML.xtext:1766-1769) hangs a transition off an `entry` action alone, so a `then <target>;`
// right after a state's `do` or `exit` action is ours, whether it names a state or `done`.
func TestTargetSuccessionAfterADoOrExitActionIsAnExtension(t *testing.T) {
	for kind, member := range map[string]string{"do": "do action d;", "exit": "exit action x;", "do ": "do d;"} {
		want := "`then <target>;` after a state's `" + strings.TrimSpace(kind) + "` action"
		for _, target := range []string{"then a;", "then done;"} {
			for _, body := range []string{"state def S { %s %s state a; }", "state s { entry; %s %s state a; }"} {
				src := fmt.Sprintf(body, member, target)
				wantNotation(t, "a.sysml", src, CodeNonstandardNotation, want)
				strict := notationDiags(t, "a.sysml", src, diag.ConformanceStrict)
				if len(strict) != 1 || strict[0].Severity != diag.SeverityError {
					t.Errorf("strict %s: got %+v, want the one finding as an error", src, strict)
				}
			}
		}
	}
	wantSilent(t, "a.sysml", "state def S { entry action e; then a; state a; then done; }")
	wantSilent(t, "a.sysml", "state def S { entry; then done; }")
	wantSilent(t, "a.sysml", "state def S { do action d; exit action x; state a; then done; }")
	wantSilent(t, "a.sysml", "state def S { do action d; then state a; }")
}

// Outside an action body (TargetSuccessionMember) or a state body (a target
// transition), `then <target>;` is an extension whatever member precedes it.
func TestTargetSuccessionOutsideAnActionOrStateBodyIsAnExtension(t *testing.T) {
	const outside = "`then <target>;` outside an action or state body"
	wantNotation(t, "a.sysml", "view v { action x; then y; }", CodeNonstandardNotation, outside)
	wantNotation(t, "a.sysml", "view def V { action x; then y; }", CodeNonstandardNotation, outside)
	wantNotation(t, "a.sysml", "part def P { action x; then y; }", CodeNonstandardNotation, outside)
	wantNotation(t, "a.sysml", "viewpoint def V { frame f; then y; }", CodeNonstandardNotation, outside)
	// A package body admits no target succession: the parser rejects it, and the
	// pass must not stack a notation finding on the same span.
	for _, src := range []string{
		"action def A { package P { action x; then y; } }",
		"state def S { package P { action x; then y; } }",
	} {
		root, pd, idx := analyzeInputs(t, "a.sysml", src)
		if !hasParseError(pd) {
			t.Fatalf("%s: want a parse error on the package body's `then`", src)
		}
		for _, d := range (NonstandardNotationPass{}).Run(NewContext("a.sysml", idx, pd), "a.sysml", root) {
			if d.Code == CodeNonstandardNotation {
				t.Errorf("%s: got notation finding %+v, want none beside the parse error", src, d)
			}
		}
	}

	got := notationDiags(t, "a.sysml", "view v { action x; then y; }", diag.ConformanceStrict)
	if len(got) != 1 || got[0].Severity != diag.SeverityError || !got[0].Notation {
		t.Fatalf("strict got %+v, want one notation error", got)
	}

	wantSilent(t, "a.sysml", "action def A { action x; then y; }")
	wantSilent(t, "a.sysml", "action def A { action x; if true then y; else y; }")
	wantSilent(t, "a.sysml", "state def S { state x; then y; state y; }")
	wantSilent(t, "a.sysml", "state s { state x; then t; state t; }")
	wantSilent(t, "a.sysml", "action def A { action x; then action y; }")
	wantSilent(t, "a.sysml", "action def A { action x; action y; first x then y; }")
}

// RequirementConstraintMember belongs to a RequirementBody; anywhere else the
// parser rejects `assume`/`require` outright (see the negative parser tests).
func TestRequirementConstraintInsideARequirementBodyIsSilent(t *testing.T) {
	wantSilent(t, "a.sysml", "requirement def R { attribute size; require constraint { size >= 1 } }")
	wantSilent(t, "a.sysml", "analysis def An { attribute size; assert constraint { size >= 1 } }")
}

// k02: the KerML grammar has no `part` declaration, so a SysML declaration
// keyword in a .kerml file is reported, and the KerML spelling is silent.
func TestSysMLDeclarationInKerMLIsReported(t *testing.T) {
	got := notationDiags(t, "a.kerml", "package P { part def Wheel; }", diag.ConformanceDefault)
	if len(got) != 1 || got[0].Severity != diag.SeverityError || got[0].Code != CodeSysMLNotation ||
		!strings.Contains(got[0].Message, "`part` is SysML notation") {
		t.Errorf("got %+v, want one sysml-notation error", got)
	}
	wantSilent(t, "a.kerml", "package P { struct Wheel; }")
	wantSilent(t, "a.sysml", "package P { part def Wheel; }")
}

// kermlDeclarationInventory is one declaration per keyword KerML.xtext spells
// and SysML.xtext does not, each written so that it parses cleanly in both a
// .sysml and a .kerml file; alternative is the SysML spelling the message names.
var kermlDeclarationInventory = []struct {
	keyword, src, alternative string
}{
	{"connector", "package P { part def A; part a1 : A; part b1 : A; connector c from a1 to b1; }", "`connection` or `connect`"},
	{"class", "package P { class C; }", "`occurrence def`"},
	{"struct", "package P { struct S; }", "`item def` or `part def`"},
	{"datatype", "package P { datatype D; }", "`attribute def`"},
	{"classifier", "package P { classifier K; }", "`part def`"},
	{"subclassifier", "package P { part def A; part def B; subclassifier A specializes B; }", "`specializes`"},
	{"feature", "package P { feature f; }", "a usage keyword"},
	{"step", "package P { step s; }", "`action`"},
	{"expr", "package P { expr e; }", "`calc`"},
	{"bool", "package P { bool b; }", "`constraint`"},
	{"behavior", "package P { behavior B; }", "`action def`"},
	{"function", "package P { function F; }", "`calc def`"},
	{"predicate", "package P { predicate Q; }", "`constraint def`"},
	{"metaclass", "package P { metaclass M; }", "`metadata def`"},
	{"assoc", "package P { part def X; part def Y; assoc A { end a : X; end b : Y; } }", "`connection def`"},
	{"assoc struct", "package P { part def X; part def Y; assoc struct A { end a : X; end b : Y; } }", "`connection def`"},
	{"interaction", "package P { part def X; part def Y; interaction I { end a : X; end b : Y; } }", "move the declaration to a .kerml file"},
	{"inv", "package P { inv i { true } }", "`constraint` or `assert constraint`"},
	{"multiplicity", "package P { multiplicity m [1]; }", "move the declaration to a .kerml file"},
}

// A declaration keyword only KerML.xtext spells is KerML notation in a SysML
// file: the pilot rejects each with `no viable alternative`, so the pass reports
// it where the parser, which never fails, kept the declaration.
func TestKerMLDeclarationInSysMLIsReported(t *testing.T) {
	for _, tc := range kermlDeclarationInventory {
		wantNotationError(t, "a.sysml", tc.src, CodeKerMLNotation,
			"`"+tc.keyword+"` is KerML notation: the SysML v2 grammar has no "+tc.keyword+" declaration")
		got := notationDiags(t, "a.sysml", tc.src, diag.ConformanceDefault)
		if !strings.Contains(got[0].Message, tc.alternative) {
			t.Errorf("%s: message = %q, want it to name %q", tc.keyword, got[0].Message, tc.alternative)
		}
		if len(got[0].Fixes) != 0 {
			t.Errorf("%s: a keyword swap is no safe fix, got %+v", tc.keyword, got[0].Fixes)
		}
	}
}

// kermlTwin respells the SysML scaffolding of an inventory source — `part def`
// and `part` — as the KerML `class` and `feature`, leaving the declaration
// under test as written.
func kermlTwin(src string) string {
	return strings.ReplaceAll(strings.ReplaceAll(src, "part def", "class"), "part ", "feature ")
}

func TestKerMLDeclarationInKerMLIsSilent(t *testing.T) {
	for _, tc := range kermlDeclarationInventory {
		wantSilent(t, "a.kerml", kermlTwin(tc.src))
	}
}

// The REPL and CLI buffer carry no file kind and read as SysML, so the
// declaration is reported there as `namespace` is.
func TestKerMLDeclarationInAnUnnamedDocumentIsReported(t *testing.T) {
	wantNotationError(t, "<repl>", "package P { part def A; part a1 : A; part b1 : A; connector c from a1 to b1; }",
		CodeKerMLNotation, "`connector` is KerML notation")
	wantNotationError(t, "<repl>", "class C;", CodeKerMLNotation, "`class` is KerML notation")
}

// The finding points at the kind keyword, past the prefixes that open the
// declaration, when the run carries the source text; without it the span
// falls back to the word that opens the declaration.
func TestKerMLDeclarationIsReportedAtItsKeyword(t *testing.T) {
	const src = "package P { abstract class C; part def D { in expr e; } }"
	_, _, got := notationDiagnostics(t, "a.sysml", src)
	if len(got) != 2 {
		t.Fatalf("got %d diagnostics %+v, want 2", len(got), got)
	}
	class := source.Span{Offset: strings.Index(src, "class"), Len: len("class")}
	if got[0].Span != class {
		t.Errorf("`class` span = %+v, want %+v", got[0].Span, class)
	}
	expr := source.Span{Offset: strings.Index(src, "expr"), Len: len("expr")}
	if got[1].Span != expr {
		t.Errorf("`expr` span = %+v, want %+v", got[1].Span, expr)
	}
	without := notationDiags(t, "a.sysml", src, diag.ConformanceDefault)
	if len(without) != 2 || without[0].Span.Offset != strings.Index(src, "abstract") || without[1].Span.Offset != strings.Index(src, "in expr") {
		t.Errorf("without source text: got %+v, want the spans of the opening words", without)
	}
}

// Prefix metadata may spell the keyword as a name (`#'class' class C;`); the
// span is the keyword after the prefixes, in either direction and with or
// without the source text.
func TestDeclarationKeywordSpanSkipsPrefixMetadata(t *testing.T) {
	for _, tc := range []struct {
		file, src, word string
	}{
		{"a.sysml", "package P { metadata def 'class'; #'class' class C; }", "class"},
		{"a.sysml", "package P { metadata def 'step'; #'step' #'step' step s; }", "step"},
		{"a.kerml", "package P { metaclass 'part'; #'part' part def D; }", "part"},
		{"a.sysml", "package P { metadata def M; #M::class class C; }", "class"},
		{"a.kerml", "package P { metaclass M; #M::part part def D; }", "part"},
	} {
		_, _, got := notationDiagnostics(t, tc.file, tc.src)
		if len(got) != 1 {
			t.Fatalf("%s: got %d diagnostics %+v, want 1", tc.src, len(got), got)
		}
		want := source.Span{Offset: strings.LastIndex(tc.src, tc.word), Len: len(tc.word)}
		if got[0].Span != want {
			t.Errorf("%s: span = %+v, want %+v", tc.src, got[0].Span, want)
		}
		without := notationDiags(t, tc.file, tc.src, diag.ConformanceDefault)
		if len(without) != 1 || without[0].Span.Offset <= strings.LastIndex(tc.src, "'") || without[0].Span.End() > want.End() {
			t.Errorf("%s without source text: got %+v, want a span after the prefixes", tc.src, without)
		}
	}
}

// The members of a reported declaration move with it to a .kerml file, so
// neither their keywords nor their KerML clauses are reported again; a sibling
// after the declaration still is.
func TestKerMLDeclarationMembersDoNotCascade(t *testing.T) {
	wantNotationError(t, "a.sysml",
		"package P { class C { feature f; struct S; step s featured by C; } step t; }",
		CodeKerMLNotation, "`class` is KerML notation", "`step` is KerML notation")
	wantNotationError(t, "a.sysml",
		"package P { part def A; part a1 : A; part b1 : A; connector c from a1 to b1 { feature f; } }",
		CodeKerMLNotation, "`connector` is KerML notation")
}

// The SysML twins of the KerML declarations — and the keywords both grammars
// spell — stay silent, in default and strict mode alike.
func TestSysMLDeclarationTwinsAreSilent(t *testing.T) {
	for _, src := range []string{
		"package P { part def A; part a : A; part b : A; binding a = b; }",
		"package P { part def A; part a : A; part b : A; bind a = b; }",
		"package P { action def X { action a; action b; succession a then b; } }",
		"package P { action def X { action a; action b; first a then b; } }",
		"package P { part def A; part a : A; part b : A; connection c connect a to b; }",
		"package P { part def A; part a : A; part b : A; connect a to b; }",
		"package P { part def A; port def Q; part a : A { port p : Q; } part b : A { port p : Q; } interface i connect a.p to b.p; }",
		"package P { item def I; part def A { out item x : I; in item y : I; } part a : A; part b : A; flow of I from a.x to b.y; }",
		"package P { part def A; part def B; part a : A; part b : B; allocate a to b; }",
		"package P { part def A; part def B; dependency from A to B; }",
		"package P { metadata def M; part def A; @M; }",
		"package P { occurrence def O; item def I; attribute def D; action def X; calc def Y; constraint def Z; connection def W; }",
		"package P { action a; calc c; constraint k { true } assert constraint { true } ref r; attribute x; }",
		"package P { part def A { part p [1]; } }",
	} {
		wantSilent(t, "a.sysml", src)
		if got := notationDiags(t, "a.sysml", src, diag.ConformanceStrict); len(got) != 0 {
			t.Errorf("strict: %s: got %+v, want silence", src, got)
		}
	}
}

// An import of the StateActivity extension library is reported at the import,
// a warning by default and an error under strict conformance.
func TestStateActivityImportIsReported(t *testing.T) {
	for _, src := range []string{
		"package P { private import StateActivity::*; state def S { state a; } }",
		"package P { private import StateActivity::isActive; state def S { state a; } }",
		"package P { private import StateActivity; state def S { state a; } }",
	} {
		wantNotation(t, "a.sysml", src, CodeNonstandardNotation, "`StateActivity` library is an OpenSysML extension")
		got := notationDiags(t, "a.sysml", src, diag.ConformanceStrict)
		if len(got) != 1 || got[0].Severity != diag.SeverityError || got[0].Code != CodeNonstandardNotation {
			t.Errorf("strict: %s: got %+v, want one nonstandard-notation error", src, got)
		}
	}
	wantSilent(t, "a.sysml", "package P { private import ScalarValues::*; private import States::*; state def S { state a; } }")
}

// `analysis case` / `verification case` are no keywords (SysML v2 8.2.2.23,
// 8.2.2.24): the pair stays parsed, is reported at its span and fixed to one word.
func TestCaseKeywordIsAnExtension(t *testing.T) {
	for _, tc := range []struct{ src, want, fixed string }{
		{"package P { analysis case def AD; }", "`analysis case def` is an OpenSysML extension", "package P { analysis def AD; }"},
		{"package P { verification case def VD; }", "`verification case def` is an OpenSysML extension", "package P { verification def VD; }"},
		{"package P { analysis case ad; }", "`analysis case <name>` is an OpenSysML extension", "package P { analysis ad; }"},
		{"package P { verification case vd; }", "`verification case <name>` is an OpenSysML extension", "package P { verification vd; }"},
		{"package P { abstract analysis case def AD; }", "`analysis case def` is an OpenSysML extension", "package P { abstract analysis def AD; }"},
		{"package P { analysis\n    case def AD; }", "`analysis case def` is an OpenSysML extension", "package P { analysis\n    def AD; }"},
	} {
		wantNotation(t, "a.sysml", tc.src, CodeNonstandardNotation, tc.want)
		_, _, got := notationDiagnostics(t, "a.sysml", tc.src)
		if len(got) != 1 || len(got[0].Fixes) != 1 || len(got[0].Fixes[0].Edits) != 1 {
			t.Fatalf("%s: want one diagnostic with one single-edit fix, got %+v", tc.src, got)
		}
		edit := got[0].Fixes[0].Edits[0]
		if fixed := tc.src[:edit.Span.Offset] + edit.NewText + tc.src[edit.Span.End():]; fixed != tc.fixed {
			t.Errorf("%s: fix gives %q, want %q", tc.src, fixed, tc.fixed)
		}
	}
	for _, src := range []string{
		"package P { analysis def AD; analysis ad : AD; }",
		"package P { verification def VD; verification vd : VD; }",
		"package P { use case def U; use case u : U; case def C; case c : C; }",
	} {
		wantSilent(t, "a.sysml", src)
	}
}

// A `;` after a body's closing condition (SysML v2 8.2.2.19, KerML 8.2.5.7.1) is
// reported at its span in either notation and deleted by the fix; `assert c;` is not.
func TestConditionTerminatorIsAnExtension(t *testing.T) {
	const want = "`;` after a body's condition is an OpenSysML extension"
	for _, tc := range []struct{ name, src string }{
		{"a.sysml", "constraint def K { in x : ScalarValues::Real; x > 0.0; }"},
		{"a.sysml", "part def P { attribute m : ScalarValues::Real; constraint k { m > 0.0; } }"},
		{"a.sysml", "part def P { attribute m : ScalarValues::Real; assert constraint { m > 0.0; } }"},
		{"a.kerml", "predicate Q { in x : ScalarValues::Real; x > 0.0; }"},
		{"a.kerml", "classifier C { feature m : ScalarValues::Real; inv positive { m > 0.0; } }"},
	} {
		wantNotation(t, tc.name, tc.src, CodeNonstandardNotation, want)
		root, pd, idx := analyzeInputs(t, tc.name, tc.src)
		got := NonstandardNotationPass{}.Run(NewContext(tc.name, idx, pd), tc.name, root)
		if len(got) != 1 || tc.src[got[0].Span.Offset:got[0].Span.End()] != ";" {
			t.Fatalf("%s: want the diagnostic at the `;`, got %+v", tc.src, got)
		}
		if len(got[0].Fixes) != 1 || len(got[0].Fixes[0].Edits) != 1 || got[0].Fixes[0].Edits[0].Span != got[0].Span || got[0].Fixes[0].Edits[0].NewText != "" {
			t.Errorf("%s: want a fix deleting the `;`, got %+v", tc.src, got[0].Fixes)
		}
	}
	// Only the closing condition is the result expression: the `;` between two
	// conditions separates them, and only a `;` after the last one is reported.
	wantNotation(t, "a.sysml", "constraint def K { in x : ScalarValues::Real; x > 0.0; x < 1.0; }",
		CodeNonstandardNotation, want)
	wantSilent(t, "a.sysml", "constraint def K { in x : ScalarValues::Real; x > 0.0; x < 1.0 }")
	for _, tc := range []struct{ name, src string }{
		{"a.sysml", "constraint def K { in x : ScalarValues::Real; x > 0.0 }"},
		{"a.sysml", "part def P { attribute m : ScalarValues::Real; constraint k { m > 0.0 } }"},
		{"a.sysml", "constraint def K; part def P { assert constraint c : K; assert c; }"},
		{"a.sysml", "calc def C { in x : ScalarValues::Real; x * 2.0 }"},
		{"a.kerml", "predicate Q { in x : ScalarValues::Real; x > 0.0 }"},
		{"a.kerml", "classifier C { feature m : ScalarValues::Real; inv positive { m > 0.0 } }"},
	} {
		wantSilent(t, tc.name, tc.src)
	}
}

// Prefix metadata belongs between `individual` and the declaration keyword
// (SysML.xtext IndividualDefinition, IndividualUsage); written ahead of
// `individual` it is reported once per declaration, on the metadata.
func TestPrefixMetadataBeforeIndividualIsAnExtension(t *testing.T) {
	const prelude = "package P { metadata def Tag; metadata def Other; occurrence def O; part def B; "
	for _, member := range []string{
		"#Tag individual def F :> O;",
		"#Tag individual part def A :> B;",
		"#Tag individual f : F;",
		"#Tag individual part a : A;",
		"#Tag individual occurrence o : O;",
		"#Tag #Other individual part a : A;",
		"#Tag individual #Other part a : A;",
		"part def Q { #Tag individual part a : A; }",
	} {
		wantNotation(t, "a.sysml", prelude+member+" }", CodeNonstandardNotation,
			"prefix metadata before `individual` (`#Tag individual …`) is an OpenSysML extension with no SysML v2 production: the metadata follows the keyword, so write `individual #Tag …`")
	}
	src := prelude + "\n#Tag #Other individual part a : A;\n#Tag individual part def A2 :> B; }"
	root, pd, idx := analyzeInputs(t, "a.sysml", src)
	if len(pd) != 0 {
		t.Fatalf("%s: parse errors %+v", src, pd)
	}
	got := (NonstandardNotationPass{}).Run(NewContext("a.sysml", idx, pd), "a.sysml", root)
	if len(got) != 2 {
		t.Fatalf("%s: got %d diagnostics %+v, want 2", src, len(got), got)
	}
	for i, want := range []struct {
		line int
		text string
	}{
		{2, "#Tag #Other"},
		{3, "#Tag"},
	} {
		if line := strings.Count(src[:got[i].Span.Offset], "\n") + 1; line != want.line {
			t.Errorf("diagnostic %d is on line %d, want %d", i, line, want.line)
		}
		if text := src[got[i].Span.Offset:got[i].Span.End()]; text != want.text {
			t.Errorf("diagnostic %d spans %q, want %q", i, text, want.text)
		}
	}
}

// The standard order and the forms without `individual` stay silent, as the
// pinned validator accepts each of them.
func TestPrefixMetadataAfterIndividualIsSilent(t *testing.T) {
	const prelude = "package P { metadata def Tag; metadata def Other; occurrence def O; part def B; "
	for _, member := range []string{
		"individual #Tag def F :> O;",
		"abstract individual #Tag def F :> O;",
		"individual #Tag #Other def F :> O;",
		"individual #Tag part def A :> B;",
		"individual #Tag f : O;",
		"individual #Tag part a : B;",
		"individual #Tag occurrence o : O;",
		"individual def F :> O; individual f : F;",
		"#Tag part def A :> B; #Tag part a : A;",
		"abstract #Tag part def A :> B;",
		"part def Q { individual #Tag part a : B; }",
	} {
		wantSilent(t, "a.sysml", prelude+member+" }")
	}
}

// SysML v2 8.2.2.1.2 DEFINED_BY spells a typing `:` or `defined by`; `typed by` is KerML's TYPED_BY.
// The error spans the two keywords, in either mode, and its fix writes the SysML spelling.
func TestTypedByInSysMLIsRejected(t *testing.T) {
	for _, src := range []string{
		"package P { part def D; part p typed by D; }",
		"package P { attribute def D; attribute a typed by D; }",
		"package P { part def D; part p typed by D, D; }",
		"package P { metadata def M; part def D { @ m typed by M; } }",
		"package P { metadata def M; @ m typed by M; }",
		"package P { part def D; requirement def R { subject s typed by D; } }",
		"package P { constraint def C; requirement def R { assume constraint c typed by C; } }",
		"package P { constraint def C; requirement def R { require constraint c typed by C; } }",
		"package P { attribute def A; action def B { for i typed by A in (1, 2) { } } }",
		"package P { attribute def A; calc def F { return r = { in x typed by A; x }; } }",
	} {
		for _, mode := range []diag.ConformanceMode{diag.ConformanceDefault, diag.ConformanceStrict} {
			got := notationDiags(t, "a.sysml", src, mode)
			if len(got) != 1 {
				t.Fatalf("%s: got %d diagnostics %+v, want 1", src, len(got), got)
			}
			if got[0].Severity != diag.SeverityError || got[0].Code != CodeTypingKeyword {
				t.Errorf("%s: got %v[%s], want error[%s]", src, got[0].Severity, got[0].Code, CodeTypingKeyword)
			}
			if got[0].Blocking() {
				t.Errorf("%s: the typing is read as written, so the finding must not stop analysis", src)
			}
			if want := "`typed by` is KerML notation: the SysML v2 grammar spells a typing `:` or `defined by`"; !strings.Contains(got[0].Message, want) {
				t.Errorf("%s: message = %q, want it to contain %q", src, got[0].Message, want)
			}
		}
	}
	src := "package P { part def D; part p typed by D; }"
	root, pd, idx := analyzeInputs(t, "a.sysml", src)
	if len(pd) != 0 {
		t.Fatalf("%s: parse errors %+v", src, pd)
	}
	got := (NonstandardNotationPass{}).Run(NewContext("a.sysml", idx, pd), "a.sysml", root)
	if len(got) != 1 {
		t.Fatalf("%s: got %+v, want one diagnostic", src, got)
	}
	if text := src[got[0].Span.Offset : got[0].Span.Offset+got[0].Span.Len]; text != "typed by" {
		t.Errorf("span covers %q, want `typed by`", text)
	}
	if len(got[0].Fixes) != 1 || len(got[0].Fixes[0].Edits) != 1 {
		t.Fatalf("fixes = %+v, want one fix with one edit", got[0].Fixes)
	}
	if edit := got[0].Fixes[0].Edits[0]; src[edit.Span.Offset:edit.Span.End()] != "typed" || edit.NewText != "defined" {
		t.Errorf("fix edit = %+v, want `defined` over the `typed` keyword", edit)
	}
}

// A note between the two keywords is outside the fix's edit, so applying the
// fix keeps it.
func TestTypedByFixKeepsANoteBetweenTheKeywords(t *testing.T) {
	src := "package P { part def D; part p typed // keep this note\n by D; }"
	root, pd, idx := analyzeInputs(t, "a.sysml", src)
	if len(pd) != 0 {
		t.Fatalf("parse errors %+v", pd)
	}
	got := (NonstandardNotationPass{}).Run(NewContext("a.sysml", idx, pd), "a.sysml", root)
	if len(got) != 1 || len(got[0].Fixes) != 1 || len(got[0].Fixes[0].Edits) != 1 {
		t.Fatalf("got %+v, want one diagnostic with one single-edit fix", got)
	}
	edit := got[0].Fixes[0].Edits[0]
	fixed := src[:edit.Span.Offset] + edit.NewText + src[edit.Span.End():]
	if want := "package P { part def D; part p defined // keep this note\n by D; }"; fixed != want {
		t.Errorf("fixed source = %q, want %q", fixed, want)
	}
}

// The SysML spellings of a typing stay silent, and `typed by` is the KerML
// spelling in a KerML file.
func TestSysMLTypingSpellingsAreSilent(t *testing.T) {
	for _, src := range []string{
		"package P { part def D; part p : D; part q defined by D; }",
		"package P { metadata def M; part def D { @ m : M; @ n defined by M; } }",
	} {
		wantSilent(t, "a.sysml", src)
	}
	wantSilent(t, "a.kerml", "package P { class D; feature p typed by D; feature q : D; }")
}
