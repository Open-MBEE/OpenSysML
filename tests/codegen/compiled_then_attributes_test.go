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
	private import RealFunctions::*;
	calc def Text { in x : Integer; attribute s : String := "a"; return : Integer = x; }
	calc def Fails {
		in x : Integer;
		attribute i : Integer := 0;
		while i < 1 { attribute q : Integer := q + 1; assign i := i + 1; then assign i := i + 0; }
		return : Integer = i;
	}
	calc def Scaled { in x : Integer; return : Real = NumericalFunctions::min(x * 0.25, 0.3) + 0.5; }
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
			"attribute v, whose value reads itself"},
		{"a later attribute", `attribute w : Integer := v + n; attribute v : Integer := n * 10; assign n := n + 1; then assign k := k * 100 + w;`,
			"attribute w, which does not compile: attribute v, read before its value is computed"},
		{"through another attribute", `attribute w : Integer := v; attribute x : Integer := w; attribute v : Integer := n; assign n := n + 1; then assign k := k + x;`,
			"attribute w, which does not compile"},
		{"no value", `attribute v : Integer; assign n := n + 1; then assign k := k + v;`,
			"attribute v, declared without a value"},
		{"a `=` value read by an attribute", `attribute v : Integer = n; attribute w : Integer := v; assign n := n + 1; then assign k := k + w;`,
			"attribute v, bound with `=`"},
		{"a value refused once compiled", `attribute w : Real := Scaled(n); assign n := n + 1; then assign k := k + floor(w);`,
			"attribute w, which does not compile: exact Rational arithmetic"},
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
		{"may read itself", `attribute dead : Integer := if n < 0 ? dead else 1;` + steps, "[6]"},
		{"applies a parameter of its name", `attribute dead : Integer[0..*] := (1, 2)->collect { in dead : Integer; dead + 1 };` + steps, "[6]"},
		{"no type or value", `attribute dead;` + steps, "[6]"},
		{"no value", `attribute dead : Integer;` + steps, "[6]"},
		{"reads an unread one", `attribute v : Integer = n; attribute dead : Integer := v;` + steps, "[6]"},
		{"calls what does not compile", `attribute dead : Integer := Text(n);` + steps, "[6]"},
		{"refused once compiled", `attribute dead : Real := NumericalFunctions::min(n * 0.25, 0.3) + 0.5;` + steps, "[6]"},
		{"calls what is refused once compiled", `attribute dead : Real := Scaled(n);` + steps, "[6]"},
		{"reads what is refused once compiled", `attribute v : Real := Scaled(n); attribute dead : Real := v;` + steps, "[6]"},
		{"in a nested body", `if n < m { attribute dead : Integer := later; attribute later : Integer := n;` + steps + ` }`, "[6]"},
		{"a calculation reading the outer one", `attribute v : Integer := n; assign n := n + 1; then assign k := k + outer(n) * 10 + v;`, "[1563]"},
		{"a calculation reading the outer one of a bound one", `attribute v : Integer = n; assign n := n + 1; then assign k := k + outer(n);`, "[156]"},
		{"a calculation reading the outer one of one with no value", `attribute v : Integer; assign n := n + 1; then assign k := k + twice(n);`, "[312]"},
		{"a value a predicate reads", `attribute v : Integer := n; attribute w : Integer[0..*] := (0, 1, 2)->select { in x : Integer; x >= v }; assign n := n + 1; then assign k := k * 10 + size(w);`, "[321]"},
		{"a predicate parameter", `attribute w : Integer[0..*] := (1, 2, 3)->select { in v : Integer; v > 1 }; attribute v : Integer := n; assign n := n + 1; then assign k := k * 100 + size(w) + v;`, "[20304]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := loadThenBody(t, tc.body)
			if got, _ := interpreted(t, s, compiledCase{"C", []string{"3"}}); got != tc.want {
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

const unreadErrorModel = `package Compiled {
	private import ScalarValues::*;
	calc def Fails { in x : Integer; return : Integer = x % (x - x); }
	calc def Refused {
		in x : Integer;
		attribute i : Integer := 0;
		attribute r : Integer := 0;
		while i < 1 { attribute e : Integer = x; assign i := i + 1; then assign r := r + e; }
		return : Integer = r;
	}
	calc def Applied {
		in calc f { in x : Integer; return : Integer; }
		in m : Integer;
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		while n < m { attribute dead : Integer := f(n); assign n := n + 1; then assign k := k + n; }
		return : Integer = k;
	}
	calc def Alone { in m : Integer; return : Integer = Applied(Refused, m); }
	calc def Both { in m : Integer; return : Integer = Applied(Refused, m) + Applied(Fails, m); }
	calc def Inner {
		in x : Integer;
		attribute i : Integer := 0;
		while i < 1 { attribute dead : Real := NumericalFunctions::min(x * 0.25, 0.3) + 0.5; assign i := i + 1; then assign i := i; }
		return : Integer = i % (x - x);
	}
	calc def Nested { in m : Integer; return : Integer = Applied(Inner, m); }
}`

// An attribute nothing reads is left out only of the specialization its value does not compile in,
// so an error the value raises in another, or in a calculation it calls, still fails the run.
func TestCompiledThenOrderedBodyKeepsErrorsOfUnreadAttributes(t *testing.T) {
	s := repl.NewSession()
	if errs := errorDiagnostics(s.Submit(unreadErrorModel).Diagnostics); len(errs) > 0 {
		t.Fatalf("model has errors: %v", errs)
	}
	for _, tc := range []struct{ calc, want, failure string }{
		{"Alone", "[6]", ""},
		{"Both", "", "division by zero"},
		{"Nested", "", "division by zero"},
	} {
		for _, target := range codegen.Targets() {
			t.Run(tc.calc+"/"+string(target), func(t *testing.T) {
				c := compiledCase{tc.calc, []string{"3"}}
				if got, failure := interpreted(t, s, c); got != tc.want || !strings.Contains(failure, tc.failure) {
					t.Errorf("interpreted = %q, %q; want %q, %q", got, failure, tc.want, tc.failure)
				}
				if target == codegen.TargetC {
					if _, err := exec.LookPath("cc"); err != nil {
						t.Skip("no C compiler")
					}
				}
				exe := filepath.Join(t.TempDir(), "calc")
				buildCalc(t, s, tc.calc, target, exe)
				if got, failure := compiledRun(t, exe, c); got != tc.want || !strings.Contains(failure, tc.failure) {
					t.Errorf("compiled = %q, %q; want %q, %q", got, failure, tc.want, tc.failure)
				}
			})
		}
	}
}

// An attribute the interpreter fails to evaluate refuses the program though nothing reads it.
func TestCompiledThenOrderedBodyRefusesWhatFailsUnread(t *testing.T) {
	const steps = ` assign n := n + 1; then assign k := k + n;`
	for _, tc := range []struct{ name, body, failure, want string }{
		{"reads itself", `attribute dead : Integer := dead + 1;`, "cyclic feature value dependency", "attribute dead, whose value reads itself"},
		{"bound to itself", `attribute dead : Integer = dead + 1;`, "cyclic feature value dependency", "attribute dead, whose value reads itself"},
		{"reads itself through another", `attribute a : Integer := b + 1; attribute b : Integer := n + a;`, "cyclic feature value dependency", "attribute a, whose value reads itself"},
		{"passes itself", `attribute dead : Integer := Text(dead);`, "cyclic feature value dependency", "attribute dead, whose value reads itself"},
		{"reads one with no value", `attribute w : Integer; attribute dead : Integer := w + 1;`, "no value for feature w", "attribute dead, whose value reads w, declared without a value"},
		{"calls what fails", `attribute dead : Integer := Fails(n);`, "cyclic feature value dependency", "attribute q, whose value reads itself"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := loadThenBody(t, tc.body+steps)
			if got, failure := interpreted(t, s, compiledCase{"C", []string{"3"}}); got != "" || !strings.Contains(failure, tc.failure) {
				t.Errorf("interpreted C(3) = %q, %q; want a failure stating %q", got, failure, tc.failure)
			}
			for _, target := range codegen.Targets() {
				_, err := compileCalc(s, "Compiled::C", target)
				if !errors.Is(err, codegen.ErrUnsupported) || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("%s: %v; want a refusal stating %q", target, err, tc.want)
				}
			}
		})
	}
}
