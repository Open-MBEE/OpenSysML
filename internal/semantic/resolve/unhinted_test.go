package resolve

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// An unhinted resolver reports the same unresolved references without what to write instead.
func TestUnhintedReportsUnresolvedReferencesWithoutSuggestions(t *testing.T) {
	const doc = "package P { item def Start; part p : Strat; part q : P::Strat; }"
	report := func(unhinted bool) []Diagnostic {
		idx := indexOf(t, map[string]string{"a.sysml": doc})
		r := New(idx)
		r.Unhinted = unhinted
		r.ResolveDocument("a.sysml", idx.DocumentRoot("a.sysml").Node().(*ast.RootNamespace))
		return r.Diagnostics
	}
	hinted, plain := report(false), report(true)
	if len(hinted) != 2 || len(plain) != 2 {
		t.Fatalf("diagnostics: %d hinted, %d unhinted, want 2 each", len(hinted), len(plain))
	}
	if got, want := hinted[0].Message, "unresolved reference: Strat — did you mean Start?"; got != want {
		t.Errorf("hinted message = %q, want %q", got, want)
	}
	for i, d := range plain {
		if d.Span != hinted[i].Span || d.Code != hinted[i].Code {
			t.Errorf("diagnostic %d: unhinted %v, hinted %v", i, d, hinted[i])
		}
		if len(d.Fixes) != 0 {
			t.Errorf("diagnostic %d carries fixes %v", i, d.Fixes)
		}
	}
	if got, want := plain[0].Message, "unresolved reference: Strat"; got != want {
		t.Errorf("unhinted message = %q, want %q", got, want)
	}
}
