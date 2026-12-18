package runtime

import (
	"errors"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// TestRuntimeRobustnessInheritedPerformRedefined exercises the failure modes of a
// perform in an inherited action body whose action the performer may redefine.
func TestRuntimeRobustnessInheritedPerformRedefined(t *testing.T) {
	t.Run("inherited_action_leaves_input_unbound", func(t *testing.T) {
		err := runInheritedPerform(t, "part station : Station;")
		requireUnboundNewName(t, err)
	})
	t.Run("redefinition_leaves_input_unbound", func(t *testing.T) {
		err := runInheritedPerform(t, "part station : Station { action :>> step; }")
		requireUnboundNewName(t, err)
	})
	t.Run("redefinition_binds_input", func(t *testing.T) {
		err := runInheritedPerform(t, `part station : Station { action :>> step { in :>> newName = "bound"; } }`)
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	})
}

// TestRuntimeRobustnessInheritedCallRedefined exercises a call in an inherited body whose
// positional arguments the redefining action has no separate inputs for.
func TestRuntimeRobustnessInheritedCallRedefined(t *testing.T) {
	t.Run("one_input_redefines_two", func(t *testing.T) {
		err := runInheritedCall(t, "action :>> step { in c : Integer :>> a, b; }")
		if !errors.Is(err, errDuplicateArgument) {
			t.Fatalf("error = %v, want errDuplicateArgument", err)
		}
	})
	t.Run("input_narrowed_to_output", func(t *testing.T) {
		err := runInheritedCall(t, "action :>> step { out :>> a; }")
		if !errors.Is(err, errActionArity) {
			t.Fatalf("error = %v, want errActionArity", err)
		}
	})
	t.Run("later_input_redefined", func(t *testing.T) {
		if err := runInheritedCall(t, "action :>> step { in :>> b; }"); err != nil {
			t.Fatalf("run: %v", err)
		}
	})
}

// runInheritedCall runs test::outer, which performs the action run that station inherits;
// run calls step with two positional arguments, and station redefines step as given.
func runInheritedCall(t *testing.T, step string) error {
	t.Helper()
	src := `package test {
		private import ScalarValues::*;
		part def Station {
			attribute r : Integer := 0;
			action step {
				inout a : Integer;
				in b : Integer;
				assign r := b;
			}
			action run { action s = step(1, 2); }
		}
		part station : Station { ` + step + ` }
		action outer { perform station.run; }
	}`
	return runOuter(t, src)
}

// runInheritedPerform runs test::outer, which performs the action run that station,
// declared as given, inherits; run performs the abstract step, whose input nothing binds.
func runInheritedPerform(t *testing.T, station string) error {
	t.Helper()
	src := `package test {
		private import ScalarValues::*;
		part def Station {
			attribute label : String := "start";
			action def Rename {
				in attribute newName : String;
				assign label := newName;
			}
			abstract action step : Rename;
			action run { perform step; }
		}
		` + station + `
		action outer { perform station.run; }
	}`
	return runOuter(t, src)
}

// runOuter runs the action test::outer of src to completion.
func runOuter(t *testing.T, src string) error {
	t.Helper()
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	sym := findSymbolByName(idx.DocumentRoot("<test>"), "outer", ast.DefAction)
	if sym == nil {
		t.Fatal("action outer not found")
	}
	exec, err := ctx.CreateActionExecutor(sym)
	if err != nil {
		t.Fatalf("create action executor: %v", err)
	}
	return exec.RunToCompletion()
}

func requireUnboundNewName(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, errUnboundParameter) || !strings.Contains(err.Error(), "input parameter newName is bound by no argument") {
		t.Fatalf("error = %v, want errUnboundParameter over newName", err)
	}
}
