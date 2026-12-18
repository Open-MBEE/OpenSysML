//go:build sysml_re || sysml_novalidateall

package repl

import (
	"strings"
	"testing"
)

// A build without the model-wide validation does not know %validate-all, lists it
// nowhere, and still validates one object.
func TestValidateAllIsNotServedWithoutValidateAll(t *testing.T) {
	s := NewSession()
	if errs := errorDiagnostics(s.Submit("package P {\n    part def A {\n        assert constraint { 1 < 2 }\n    }\n    part a : A;\n}").Diagnostics); len(errs) > 0 {
		t.Fatalf("model has errors: %v", errs)
	}
	wants(t, run(t, s, "%validate-all"), unknownCommandLine("%validate-all"))
	if help := run(t, s, "%help"); strings.Contains(help, "%validate-all") {
		t.Errorf("%%help lists %%validate-all, which the build leaves out:\n%s", help)
	}
	if out := run(t, s, "%validate P::a"); !strings.Contains(out, "is valid") {
		t.Errorf("%%validate P::a = %q, want the object validated", out)
	}
}
