//go:build sysml_re || sysml_norewrite

package repl

import (
	"strings"
	"testing"
)

// A build without the refactorings does not know %refactor, and lists it nowhere.
func TestRefactorIsNotServedWithoutRewrite(t *testing.T) {
	s := NewSession()
	if errs := errorDiagnostics(s.Submit("package P {\n    part def A;\n}").Diagnostics); len(errs) > 0 {
		t.Fatalf("model has errors: %v", errs)
	}
	before := s.text()
	wants(t, run(t, s, "%refactor rename P::A B"), unknownCommandLine("%refactor"))
	if s.text() != before {
		t.Errorf("an unserved %%refactor changed the session:\n%s", s.text())
	}
	if help := run(t, s, "%help"); strings.Contains(help, "%refactor") {
		t.Errorf("%%help lists %%refactor, which the build leaves out:\n%s", help)
	}
}
