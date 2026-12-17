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
