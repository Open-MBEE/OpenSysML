package passes

import (
	"reflect"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Only the parser's own warning yields to the error a pass escalates it to: a warning
// of another origin, or over another span, that shares the code is a finding of its own.
func TestDropEscalatedWarningsDropsOnlyTheParsersWarning(t *testing.T) {
	at := source.Span{Offset: 8, Len: 4}
	parsed := diag.Diagnostic{Severity: diag.SeverityWarning, Span: at, Code: "c", Source: "syntax", Message: "parser wording"}
	escalated := diag.Diagnostic{Severity: diag.SeverityError, Span: at, Code: "c", Source: "syntax", Message: "pass wording"}
	otherPass := diag.Diagnostic{Severity: diag.SeverityWarning, Span: at, Code: "c", Source: "lint", Message: "another finding"}
	otherSpan := diag.Diagnostic{Severity: diag.SeverityWarning, Span: source.Span{Offset: 8, Len: 9}, Code: "c", Source: "syntax", Message: "parser wording"}
	unescalated := diag.Diagnostic{Severity: diag.SeverityWarning, Span: source.Span{Offset: 40, Len: 4}, Code: "c", Source: "syntax", Message: "parser wording"}

	got := dropEscalatedWarnings(
		[]diag.Diagnostic{parsed, escalated, otherPass, otherSpan, unescalated},
		[]diag.Diagnostic{parsed, otherSpan, unescalated})
	want := []diag.Diagnostic{escalated, otherPass, otherSpan, unescalated}
	if len(got) != len(want) {
		t.Fatalf("kept %d diagnostics %v, want %d", len(got), got, len(want))
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("diagnostic %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
