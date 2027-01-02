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
	if !errors.Is(err, codegen.ErrUnsupported) || !strings.Contains(err.Error(), "attribute v, bound with `=`") {
		t.Errorf("Derived: %v; want a refusal naming v", err)
	}
}

// thenBody is a calculation repeating body, which orders its statements with `then`, within an outer v.
func thenBody(body string) string {
	return `package Compiled {
	private import ScalarValues::*;
	private import CollectionFunctions::*;
	private import ControlFunctions::*;
	calc def Text { in x : Integer; attribute s : String := "a"; return : Integer = x; }
	calc def C {
		in m : Integer;
		attribute n : Integer := 0;
		attribute v : Integer := 50;
		attribute k : Integer := 0;
		calc outer { in x : Integer; return : Integer = v + x; }
		calc twice { in x : Integer; return : Integer = outer(x) + outer(x); }
		while n < m { ` + body + ` }
		return : Integer = k;
	}
}`
}

// loadThenBody is a session holding thenBody(body).
func loadThenBody(t *testing.T, body string) *repl.Session {
	t.Helper()
	s := repl.NewSession()
	if errs := errorDiagnostics(s.Submit(thenBody(body)).Diagnostics); len(errs) > 0 {
		t.Fatalf("model has errors: %v", errs)
	}
	return s
}

// A body attribute the program cannot hold as the interpreter does is refused where it is read,
// not read uninitialized, as 0 or from the outer v.
func TestCompiledThenOrderedBodyRefusesWhatItCannotRead(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"its own value", `attribute v : Integer := v + n; assign n := n + 1; then assign k := k * 100 + v;`,
			"attribute v, read before its value is computed"},
		{"a later attribute", `attribute w : Integer := v + n; attribute v : Integer := n * 10; assign n := n + 1; then assign k := k * 100 + w;`,
			"attribute w, which does not compile: attribute v, read before its value is computed"},
		{"through another attribute", `attribute w : Integer := v; attribute x : Integer := w; attribute v : Integer := n; assign n := n + 1; then assign k := k + x;`,
			"attribute w, which does not compile"},
		{"no value", `attribute v : Integer; assign n := n + 1; then assign k := k + v;`,
			"attribute v, declared without a value"},
		{"a `=` value read by an attribute", `attribute v : Integer = n; attribute w : Integer := v; assign n := n + 1; then assign k := k + w;`,
			"attribute v, bound with `=`"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := loadThenBody(t, tc.body)
			for _, target := range codegen.Targets() {
				_, err := compileCalc(s, "Compiled::C", target)
				if !errors.Is(err, codegen.ErrUnsupported) || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("%s: %v; want a refusal stating %q", target, err, tc.want)
				}
			}
		})
	}
}

// An attribute no step and no read attribute reads refuses no program, and the
// parameter of a predicate is not the body attribute of its name.
func TestCompiledThenOrderedBodyIgnoresWhatNothingReads(t *testing.T) {
	const steps = ` assign n := n + 1; then assign k := k + n;`
	for _, tc := range []struct{ name, body, want string }{
		{"bound", `attribute dead : Integer = n + 1;` + steps, "[6]"},
		{"reads a later one", `attribute dead : Integer := later + 1; attribute later : Integer := n;` + steps, "[6]"},
		{"reads itself", `attribute dead : Integer := dead + 1;` + steps, "[6]"},
		{"no type or value", `attribute dead;` + steps, "[6]"},
		{"no value", `attribute dead : Integer;` + steps, "[6]"},
		{"reads an unread one", `attribute v : Integer = n; attribute dead : Integer := v;` + steps, "[6]"},
		{"calls what does not compile", `attribute dead : Integer := Text(n);` + steps, "[6]"},
		{"in a nested body", `if n < m { attribute dead : Integer := later; attribute later : Integer := n;` + steps + ` }`, "[6]"},
		{"a calculation reading the outer one", `attribute v : Integer := n; assign n := n + 1; then assign k := k + outer(n) * 10 + v;`, "[1563]"},
		{"a calculation reading the outer one of a bound one", `attribute v : Integer = n; assign n := n + 1; then assign k := k + outer(n);`, "[156]"},
		{"a calculation reading the outer one of one with no value", `attribute v : Integer; assign n := n + 1; then assign k := k + twice(n);`, "[312]"},
		{"a value a predicate reads", `attribute v : Integer := n; attribute w : Integer[0..*] := (0, 1, 2)->select { in x : Integer; x >= v }; assign n := n + 1; then assign k := k * 10 + size(w);`, "[321]"},
		{"a predicate parameter", `attribute w : Integer[0..*] := (1, 2, 3)->select { in v : Integer; v > 1 }; attribute v : Integer := n; assign n := n + 1; then assign k := k * 100 + size(w) + v;`, "[20304]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := loadThenBody(t, tc.body)
			// Interpreted, an attribute reading itself fails though nothing reads it.
			if got, _ := interpreted(t, s, compiledCase{"C", []string{"3"}}); got != tc.want && tc.name != "reads itself" {
				t.Errorf("interpreted C(3) = %q; want %s", got, tc.want)
			}
			for _, target := range codegen.Targets() {
				if target == codegen.TargetC {
					if _, err := exec.LookPath("cc"); err != nil {
						continue
					}
				}
				exe := filepath.Join(t.TempDir(), string(target))
				buildCalc(t, s, "C", target, exe)
				if out, err := exec.Command(exe, "3").Output(); err != nil || string(out) != tc.want+"\n" {
					t.Errorf("%s: C(3) = %q, %v; want %s", target, out, err, tc.want)
				}
			}
		})
	}
}
