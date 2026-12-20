package model

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

const lintModel = `package P {
	state def Machine {
		entry; then idle;
		state idle; state busy;
		transition first idle when Strat then busy;
	}
}`

func lintCount(diags []diag.Diagnostic, code string) int {
	n := 0
	for _, d := range diags {
		if d.Code == code {
			n++
		}
	}
	return n
}

func TestWorkspaceDisablesALint(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("a.sysml", []byte(lintModel), 1)
	if lintCount(ws.Diagnostics("a.sysml"), passes.CodeUndeclaredSignal) != 1 {
		t.Fatalf("want the lint on by default: %v", ws.Diagnostics("a.sysml"))
	}
	if err := ws.SetDisabledLints([]string{passes.CodeUndeclaredSignal}); err != nil {
		t.Fatal(err)
	}
	if n := lintCount(ws.Diagnostics("a.sysml"), passes.CodeUndeclaredSignal); n != 0 {
		t.Fatalf("Diagnostics kept %d disabled finding(s)", n)
	}
	if _, diags, _ := ws.AnalyzedContent("a.sysml"); lintCount(diags, passes.CodeUndeclaredSignal) != 0 {
		t.Fatal("AnalyzedContent kept a disabled finding")
	}
	if all := ws.DiagnosticsAll([]string{"a.sysml"}); lintCount(all[0], passes.CodeUndeclaredSignal) != 0 {
		t.Fatal("DiagnosticsAll kept a disabled finding")
	}
	if got := ws.DisabledLints(); len(got) != 1 || got[0] != passes.CodeUndeclaredSignal {
		t.Fatalf("DisabledLints = %v", got)
	}
	if err := ws.SetDisabledLints(nil); err != nil {
		t.Fatal(err)
	}
	if lintCount(ws.Diagnostics("a.sysml"), passes.CodeUndeclaredSignal) != 1 {
		t.Fatal("re-enabling the lint did not bring its finding back")
	}
}

func TestWorkspaceRejectsAnUnknownLint(t *testing.T) {
	ws := NewWorkspace(WithDisabledLints(passes.CodeDeferredKeeperUnmarked))
	if err := ws.SetDisabledLints([]string{"no-such-lint"}); err == nil {
		t.Fatal("an unknown code was accepted")
	}
	if got := ws.DisabledLints(); len(got) != 1 || got[0] != passes.CodeDeferredKeeperUnmarked {
		t.Fatalf("a rejected setting changed the lints: %v", got)
	}
}

// An opt-in lint is left out until enabled, on every read of the diagnostics,
// and a disabled lint stays out even when enabled.
func TestWorkspaceEnablesAnOptInLint(t *testing.T) {
	const src = `package P { private import ScalarValues::*; attribute x : Real = 0.1; }`
	ws := NewWorkspace()
	ws.Open("a.sysml", []byte(src), 1)
	if n := lintCount(ws.Diagnostics("a.sysml"), passes.CodeRoundedRealLiteral); n != 0 {
		t.Fatalf("want the opt-in lint off by default, got %d finding(s)", n)
	}
	if err := ws.SetEnabledLints([]string{passes.CodeRoundedRealLiteral}); err != nil {
		t.Fatal(err)
	}
	if lintCount(ws.Diagnostics("a.sysml"), passes.CodeRoundedRealLiteral) != 1 {
		t.Fatalf("Diagnostics left out an enabled lint: %v", ws.Diagnostics("a.sysml"))
	}
	if _, diags, _ := ws.AnalyzedContent("a.sysml"); lintCount(diags, passes.CodeRoundedRealLiteral) != 1 {
		t.Fatal("AnalyzedContent left out an enabled lint")
	}
	if all := ws.DiagnosticsAll([]string{"a.sysml"}); lintCount(all[0], passes.CodeRoundedRealLiteral) != 1 {
		t.Fatal("DiagnosticsAll left out an enabled lint")
	}
	if got := ws.EnabledLints(); len(got) != 1 || got[0] != passes.CodeRoundedRealLiteral {
		t.Fatalf("EnabledLints = %v", got)
	}
	if err := ws.SetDisabledLints([]string{passes.CodeRoundedRealLiteral}); err != nil {
		t.Fatal(err)
	}
	if n := lintCount(ws.Diagnostics("a.sysml"), passes.CodeRoundedRealLiteral); n != 0 {
		t.Fatalf("a disabled lint reported %d finding(s) though enabled", n)
	}
	if err := ws.SetEnabledLints([]string{"no-such-lint"}); err == nil {
		t.Fatal("an unknown code was accepted")
	}
	if got := ws.EnabledLints(); len(got) != 1 {
		t.Fatalf("a rejected setting changed the enabled lints: %v", got)
	}
	if got := NewWorkspace(WithEnabledLints(passes.CodeRoundedRealLiteral)).EnabledLints(); len(got) != 1 {
		t.Fatalf("WithEnabledLints = %v", got)
	}
}

// A signal another open document sends silences the lint, and closing that
// document brings it back: the sent names are a workspace-wide union.
func TestWorkspaceSignalLintFollowsOtherDocuments(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("a.sysml", []byte(lintModel), 1)
	if lintCount(ws.Diagnostics("a.sysml"), passes.CodeUndeclaredSignal) != 1 {
		t.Fatal("want the lint before anything sends Strat")
	}
	ws.Open("b.sysml", []byte(`package S { attribute def Strat; part def Sender { action a { send Strat to self; } } }`), 1)
	if n := lintCount(ws.Diagnostics("a.sysml"), passes.CodeUndeclaredSignal); n != 0 {
		t.Fatalf("a sent signal kept %d finding(s)", n)
	}
	ws.Close("b.sysml")
	if lintCount(ws.Diagnostics("a.sysml"), passes.CodeUndeclaredSignal) != 1 {
		t.Fatal("closing the sender did not bring the finding back")
	}
}

// A sender held as its interface record still silences the lint: the record
// keeps the names its body sends.
func TestWorkspaceSignalLintReadsRecordedSenders(t *testing.T) {
	sender := []byte(`package S { attribute def Strat; part def Sender { action a { send Strat to self; } } }`)
	loaded := NewWorkspace()
	loaded.OpenAll([]Input{{Name: "b.sysml", Content: sender, Version: 1}})
	loaded.DiagnosticsAll([]string{"b.sysml"})
	rec, err := loaded.InterfaceRecord("b.sysml")
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.Scope.Gathered.SentSignals; len(got) != 1 || got[0] != "Strat" {
		t.Fatalf("the record keeps sent signals %v, want [Strat]", got)
	}

	ws := NewWorkspace()
	if err := ws.OpenRecorded(rec, sender); err != nil {
		t.Fatal(err)
	}
	ws.Open("a.sysml", []byte(lintModel), 1)
	if n := lintCount(ws.Diagnostics("a.sysml"), passes.CodeUndeclaredSignal); n != 0 {
		t.Fatalf("a recorded sender's signal kept %d finding(s)", n)
	}
	if !ws.Recorded("b.sysml") {
		t.Fatal("b.sysml was hydrated: the fixture does not exercise a recorded sender")
	}
}

// A document held as its interface record still uses the definitions its body
// names: the record keeps them, so they are not reported unused.
func TestWorkspaceUnusedDefinitionReadsRecordedUsers(t *testing.T) {
	user := []byte(`package B { part w : A::Wheel; }`)
	library := []byte(`package A { part def Wheel; part def Spare; }`)
	loaded := NewWorkspace(WithEnabledLints(passes.CodeUnusedDefinition))
	loaded.OpenAll([]Input{{Name: "a.sysml", Content: library, Version: 1}, {Name: "b.sysml", Content: user, Version: 1}})
	loaded.DiagnosticsAll([]string{"a.sysml", "b.sysml"})
	rec, err := loaded.InterfaceRecord("b.sysml")
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.Scope.Gathered.UsedDefinitions; len(got) != 1 || got[0].FQN != "A::Wheel" || got[0].Doc != "a.sysml" {
		t.Fatalf("the record keeps used definitions %+v, want A::Wheel of a.sysml", got)
	}

	ws := NewWorkspace(WithEnabledLints(passes.CodeUnusedDefinition))
	ws.Open("a.sysml", library, 1)
	if err := ws.OpenRecorded(rec, user); err != nil {
		t.Fatal(err)
	}
	diags := ws.Diagnostics("a.sysml")
	if len(diags) != 1 || diags[0].Code != passes.CodeUnusedDefinition || !strings.Contains(diags[0].Message, "part def Spare") {
		t.Fatalf("diagnostics = %+v, want Spare alone unused", diags)
	}
	if !ws.Recorded("b.sysml") {
		t.Fatal("b.sysml was hydrated: the fixture does not exercise a recorded user")
	}
}

// A record of a document's unused-definition judgments depends on the documents
// naming its definitions, not on every document that names some definition.
func TestWorkspaceUnusedDefinitionRecordDependsOnItsUsersAlone(t *testing.T) {
	library := []byte(`package A { part def Wheel; part def Spare; }`)
	user := []byte(`package B { part w : A::Wheel; }`)
	unrelated := []byte(`package C { part def Other; part o : Other; }`)
	ws := NewWorkspace(WithEnabledLints(passes.CodeUnusedDefinition))
	ws.OpenAll([]Input{
		{Name: "a.sysml", Content: library, Version: 1},
		{Name: "b.sysml", Content: user, Version: 1},
		{Name: "c.sysml", Content: unrelated, Version: 1},
	})
	ws.DiagnosticsAll([]string{"a.sysml", "b.sysml", "c.sysml"})
	rec, err := ws.InterfaceRecord("a.sysml")
	if err != nil {
		t.Fatal(err)
	}
	var wheel, spare bool
	for key, docs := range rec.Provenance.Answerers {
		if !strings.Contains(key, "used-definitions/") {
			continue
		}
		if slices.Contains(docs, "c.sysml") {
			t.Errorf("read %q is answered by %v: c.sysml names no definition of a.sysml", key, docs)
		}
		wheel = wheel || strings.HasSuffix(key, "A::Wheel") && slices.Equal(docs, []string{"b.sysml"})
		spare = spare || strings.HasSuffix(key, "A::Spare")
	}
	if !wheel {
		t.Errorf("answerers = %v, want A::Wheel answered by b.sysml alone", rec.Provenance.Answerers)
	}
	if spare {
		t.Errorf("answerers = %v, want no document answering for the unused A::Spare", rec.Provenance.Answerers)
	}
	// The unanswered read is still a read: a later user of A::Spare must stale the record.
	const spareRead = "\x00used-definitions/a.sysml\x00A::Spare"
	if !slices.Contains(rec.Provenance.Reads.Names, spareRead) {
		t.Fatalf("reads = %q, want the read about A::Spare", rec.Provenance.Reads.Names)
	}
	// The identity union reads every document, so judge the lint's read alone.
	read := &libs.Provenance{Reads: resolve.Reads{Names: []string{spareRead}}}
	valid := func() bool {
		ws.mu.Lock()
		defer ws.mu.Unlock()
		return read.Valid(ws.sourcesLocked())
	}
	if !valid() {
		t.Fatal("the read about A::Spare does not hold in the workspace it was taken from")
	}
	ws.Open("d.sysml", []byte(`package D { part s : A::Spare; }`), 1)
	ws.DiagnosticsAll([]string{"a.sysml", "b.sysml", "c.sysml", "d.sysml"})
	if valid() {
		t.Error("the read about A::Spare held after d.sysml named it")
	}
}

// unused-definition gathers every workspace document, so a workspace judges it
// only while the lint is selected: selecting it later reports what a workspace
// opened with it reports, and deselecting it stops the gather again.
func TestWorkspaceJudgesUnusedDefinitionOnlyWhenSelected(t *testing.T) {
	library := []byte(`package A { part def Wheel; part def Spare; }`)
	user := []byte(`package B { part w : A::Wheel; }`)
	ws := NewWorkspace()
	ws.Open("a.sysml", library, 1)
	ws.Open("b.sysml", user, 1)
	gathered := func() bool {
		ws.mu.Lock()
		defer ws.mu.Unlock()
		return ws.gathers != nil && ws.gathers.Union("used-definitions") != nil
	}
	if n := lintCount(ws.UnfilteredDiagnostics("a.sysml"), passes.CodeUnusedDefinition); n != 0 {
		t.Fatalf("the unselected lint was judged: %d finding(s)", n)
	}
	if gathered() {
		t.Fatal("the unselected lint gathered the workspace's used definitions")
	}

	if err := ws.SetEnabledLints([]string{passes.CodeUnusedDefinition}); err != nil {
		t.Fatal(err)
	}
	diags := ws.Diagnostics("a.sysml")
	if len(diags) != 1 || diags[0].Code != passes.CodeUnusedDefinition || !strings.Contains(diags[0].Message, "part def Spare") {
		t.Fatalf("diagnostics = %+v, want Spare alone unused", diags)
	}
	ws.Update("b.sysml", []byte(`package B { part w : A::Wheel; part s : A::Spare; }`), 2)
	if n := len(ws.Diagnostics("a.sysml")); n != 0 {
		t.Fatalf("a.sysml kept %d finding(s) after b.sysml used Spare", n)
	}

	if err := ws.SetDisabledLints([]string{passes.CodeUnusedDefinition}); err != nil {
		t.Fatal(err)
	}
	ws.Update("b.sysml", user, 3)
	if n := lintCount(ws.UnfilteredDiagnostics("a.sysml"), passes.CodeUnusedDefinition); n != 0 {
		t.Fatalf("the disabled lint was judged: %d finding(s)", n)
	}
	if gathered() {
		t.Fatal("the disabled lint still gathers the workspace's used definitions")
	}

	every := NewWorkspace(WithEveryLintJudged())
	every.Open("a.sysml", library, 1)
	every.Open("b.sysml", user, 1)
	if n := lintCount(every.UnfilteredDiagnostics("a.sysml"), passes.CodeUnusedDefinition); n != 1 {
		t.Fatalf("a workspace judging every lint reported %d unused definition(s), want 1", n)
	}
	if n := lintCount(every.Diagnostics("a.sysml"), passes.CodeUnusedDefinition); n != 0 {
		t.Fatalf("the opt-in lint reached %d filtered diagnostic(s) unselected", n)
	}
}

// redefinition-outside-inheritance resolves the members of every type a feature
// is declared in, so a workspace judges it only while the lint is selected:
// selecting it later reports what a workspace judging every lint reports.
func TestWorkspaceJudgesRedefinitionOutsideInheritanceOnlyWhenSelected(t *testing.T) {
	const code = passes.CodeRedefinitionOutsideInheritance
	src := []byte(`package P {
	part def Base;
	part def Outer {
		attribute speed : ScalarValues::Real;
		part inner : Base { attribute :>> speed; }
	}
}`)
	ws := NewWorkspace()
	ws.Open("a.sysml", src, 1)
	if n := lintCount(ws.UnfilteredDiagnostics("a.sysml"), code); n != 0 {
		t.Fatalf("the unselected lint was judged: %d finding(s)", n)
	}

	if err := ws.SetEnabledLints([]string{code}); err != nil {
		t.Fatal(err)
	}
	if n := lintCount(ws.Diagnostics("a.sysml"), code); n != 1 {
		t.Fatalf("the selected lint reported %d finding(s), want 1: %+v", n, ws.Diagnostics("a.sysml"))
	}

	if err := ws.SetDisabledLints([]string{code}); err != nil {
		t.Fatal(err)
	}
	if n := lintCount(ws.UnfilteredDiagnostics("a.sysml"), code); n != 0 {
		t.Fatalf("the disabled lint was judged: %d finding(s)", n)
	}

	every := NewWorkspace(WithEveryLintJudged())
	every.Open("a.sysml", src, 1)
	if n := lintCount(every.UnfilteredDiagnostics("a.sysml"), code); n != 1 {
		t.Fatalf("a workspace judging every lint reported %d finding(s), want 1", n)
	}
	if n := lintCount(every.Diagnostics("a.sysml"), code); n != 0 {
		t.Fatalf("the opt-in lint reached %d filtered diagnostic(s) unselected", n)
	}
}
