//go:build !sysml_re && !sysml_norewrite

package repl

import (
	"strings"
	"testing"
)

const refactorPlant = "package P {\n    part def A;\n    part def Vehicle {\n        part engine : A [1] {\n            attribute mass;\n        }\n    }\n}"

const refactorFleet = "package O {\n    private import P::*;\n    part v : Vehicle;\n}"

func refactorSession(t *testing.T) *Session {
	t.Helper()
	s := NewSession()
	for _, src := range []string{refactorPlant, refactorFleet} {
		if errs := errorDiagnostics(s.Submit(src).Diagnostics); len(errs) > 0 {
			t.Fatalf("model has errors: %v", errs)
		}
	}
	return s
}

func TestRefactorExtractsInlinesAndRenamesAcrossSnippets(t *testing.T) {
	s := refactorSession(t)
	before := s.text()
	planned := run(t, s, "%refactor extract P::Vehicle::engine dry-run")
	wants(t, planned, "dry run: would have extracted P::Vehicle::engine into a definition", "the model is unchanged", "+        part def Engine :> A {")
	if s.text() != before {
		t.Fatalf("a dry run changed the session:\n%s", s.text())
	}

	wants(t, run(t, s, "%refactor extract P::Vehicle::engine as Motor"), "✓ extracted P::Vehicle::engine into the definition Motor", "+        part engine : Motor [1];")
	wants(t, s.text(), "        part def Motor :> A {\n            attribute mass;\n        }\n        part engine : Motor [1];")

	wants(t, run(t, s, "%refactor rename P::Vehicle Car"), "✓ renamed P::Vehicle to Car", "+    part v : Car;")
	if len(s.snippets) != 2 || !strings.Contains(s.snippets[0].src, "part def Car {") || !strings.Contains(s.snippets[1].src, "part v : Car;") {
		t.Errorf("the rename did not reach both submissions:\n%s", s.text())
	}

	wants(t, run(t, s, "%refactor inline P::Car::Motor"), "✓ inlined P::Car::Motor into the usage it defines")
	if got, want := s.text(), strings.ReplaceAll(before, "Vehicle", "Car"); got != want {
		t.Errorf("after inlining:\n%s\nwant:\n%s", got, want)
	}
}

// A definition typed as one submission is inlined into a usage typed as the next, and is gone.
func TestRefactorInlinesAcrossSubmissions(t *testing.T) {
	s := NewSession()
	for _, src := range []string{"part def E { part x; }", "part e : E;", "part def F;"} {
		if errs := errorDiagnostics(s.Submit(src).Diagnostics); len(errs) > 0 {
			t.Fatalf("model has errors: %v", errs)
		}
	}
	wants(t, run(t, s, "%refactor inline E"), "✓ inlined E into the usage it defines")
	if got, want := s.text(), "part e { part x; }\npart def F;"; got != want || len(s.snippets) != 2 {
		t.Errorf("session after inlining = %q in %d submissions, want %q in 2", got, len(s.snippets), want)
	}
}

// A renamed root is what its submission declares: typing its old name again adds a declaration.
func TestRefactorRenameFreesTheOldName(t *testing.T) {
	s := NewSession()
	for _, src := range []string{"package P { part def A; }", "part a : P::A;"} {
		if errs := errorDiagnostics(s.Submit(src).Diagnostics); len(errs) > 0 {
			t.Fatalf("model has errors: %v", errs)
		}
	}
	wants(t, run(t, s, "%refactor rename P Q"), "✓ renamed P to Q")
	s.Submit("package P { part z; }")
	if got, want := s.text(), "package Q { part def A; }\npart a : Q::A;\npackage P { part z; }"; got != want {
		t.Errorf("session = %q, want %q", got, want)
	}
}

func TestRefactorRefusalsLeaveTheModel(t *testing.T) {
	s := refactorSession(t)
	before := s.text()
	for line, want := range map[string]string{
		"%refactor":                                 refactorUsage,
		"%refactor extract":                         refactorUsage,
		"%refactor rename P::A":                     refactorUsage,
		"%refactor inline P::A":                     "P::A defines a usage with a body of its own",
		"%refactor extract P::Nothing":              `no element named "P::Nothing"`,
		"%refactor extract P::Vehicle::engine as A": "the reference to P::A in P::Vehicle::engine would no longer reach it",
		"%refactor extract ScalarValues::Real":      "declared in a library",
	} {
		wants(t, run(t, s, line), want)
	}
	if s.text() != before {
		t.Errorf("a refused refactoring changed the session:\n%s", s.text())
	}
}
