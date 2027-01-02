package codegen_test

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	"github.com/Open-MBEE/OpenSysML/internal/translate/codegen"
)

const thenAttributesModel = `package Compiled {
	private import ScalarValues::*;
	calc def Initial {
		in m : Integer;
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		attribute k : Integer := 0;
		loop { attribute v : Integer := n; assign n := n + 1; then assign k := k * 10 + v; } until n >= m;
		return : Integer = k;
	}
	calc def Derived {
		in m : Integer;
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		attribute k : Integer := 0;
		loop { attribute v : Integer = n; assign n := n + 1; then assign k := k * 10 + v; } until n >= m;
		return : Integer = k;
	}
}`

// A compiled body ordering its statements with `then` reads the attributes it declares, not outer
// ones of the same name, and one bound with `=` is refused rather than read as an initial value.
func TestCompiledThenOrderedBodyDeclaresItsAttributes(t *testing.T) {
	s := repl.NewSession()
	if errs := errorDiagnostics(s.Submit(thenAttributesModel).Diagnostics); len(errs) > 0 {
		t.Fatalf("model has errors: %v", errs)
	}
	exe := filepath.Join(t.TempDir(), "initial")
	buildCalc(t, s, "Initial", codegen.TargetGo, exe)
	out, err := exec.Command(exe, "3").Output()
	if err != nil || string(out) != "[12]\n" {
		t.Errorf("Initial(3) = %q, %v; want [12]", out, err)
	}
	_, err = compileCalc(s, "Compiled::Derived", codegen.TargetGo)
	if !errors.Is(err, codegen.ErrUnsupported) || !strings.Contains(err.Error(), "attribute v bound with `=`") {
		t.Errorf("Derived: %v; want a refusal naming v", err)
	}
}
