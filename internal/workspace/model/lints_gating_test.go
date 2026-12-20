package model

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// A syntax error elsewhere in the document does not silence the signal lint for
// a well-formed trigger: the lint gates on its own subject, not the whole document.
func TestSignalLintSurvivesAnErrorElsewhereInTheDocument(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("a.sysml", []byte(lintModel+"\npackage Broken { part x : ; }\n"), 1)
	diags := ws.Diagnostics("a.sysml")
	blocking := 0
	for _, d := range diags {
		if d.Severity == diag.SeverityError {
			blocking++
		}
	}
	if blocking == 0 {
		t.Fatalf("the fixture has no error to gate on: %v", diags)
	}
	if n := lintCount(diags, passes.CodeUndeclaredSignal); n != 1 {
		t.Fatalf("undeclared-signal findings = %d, want 1: %v", n, diags)
	}
}

// An unresolved reference elsewhere in the document does not silence the check of an
// executable order declared outside a behavior body: the check gates on the order itself.
func TestBehaviorOrderCheckSurvivesAnErrorElsewhereInTheDocument(t *testing.T) {
	const model = `package P {
		action def Focus; action def Shoot;
		part def Camera {
			action focus[*] : Focus;
			action shoot[*] : Shoot;
			first [0..1] shoot then focus;
		}
	}`
	ws := NewWorkspace()
	ws.Open("clean.sysml", []byte(model), 1)
	clean := lintCount(ws.Diagnostics("clean.sysml"), lower.StepOrderOpenCode)
	if clean != 1 {
		t.Fatalf("the clean fixture reports %d open orders, want 1", clean)
	}
	ws = NewWorkspace()
	ws.Open("broken.sysml", []byte(model+"\npackage Broken { part x : Missing; }\n"), 1)
	diags := ws.Diagnostics("broken.sysml")
	if !slices.ContainsFunc(diags, func(d diag.Diagnostic) bool { return d.Severity == diag.SeverityError }) {
		t.Fatalf("the fixture has no error to gate on: %v", diags)
	}
	if n := lintCount(diags, lower.StepOrderOpenCode); n != clean {
		t.Fatalf("open-order findings = %d beside an unrelated error, want %d: %v", n, clean, diags)
	}
}

// An order whose own end does not resolve is not checked: its refusal would restate the error.
func TestBehaviorOrderCheckSkipsAnOrderWithAnUnresolvedEnd(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("a.sysml", []byte(`package P {
		action def Focus;
		part def Camera {
			action focus[*] : Focus;
			first [0..1] missing then focus;
		}
	}`), 1)
	diags := ws.Diagnostics("a.sysml")
	for _, d := range diags {
		if d.Source == "constraint" && d.Severity == diag.SeverityWarning {
			t.Fatalf("an order with an unresolved end was checked: %v", diags)
		}
	}
}
