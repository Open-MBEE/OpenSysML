package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// shadowedLimitModel: the requirement's own limit is 2; the action and the machine
// each declare a limit of 100 the require condition must not read.
const shadowedLimitModel = `package P {
	private import ScalarValues::*;
	requirement def Bounded { subject c : Counter; attribute limit : Integer = 2; require constraint { c.n <= limit } }
	part def Counter {
		attribute n : Integer := 0;
		satisfy requirement sat : Bounded;
		action run { attribute limit : Integer = 100; first start; then action bump { assign n := 5; } then done; }
		state machine { attribute limit : Integer = 100; entry; then busy; state busy { entry action { assign n := 5; } } }
	}
	part obj : Counter;
}
`

// classifierBindingModel: raw is a Base the binding also classifies as a Strict, so
// Strict's satisfaction is asserted of raw itself; %s is raw's body.
const classifierBindingModel = `package P {
	private import ScalarValues::*;
	requirement def Bounded { subject s : Strict; require constraint { s.n <= 2 } }
	part def Base { attribute n : Integer := 0; action run { first start; then action bump { assign n := 5; } then done; } }
	part def Strict :> Base { satisfy requirement sat : Bounded; }
	part sys { part raw : Base {%s} ref part tagged : Strict = raw; }
}
`

// provableModel: the satisfaction and nonNeg both hold at every state of run.
const provableModel = `package P {
	private import ScalarValues::*;
	requirement def Bounded { subject c : Counter; require constraint { c.n <= 10 } }
	part def Counter {
		attribute n : Integer := 0;
		satisfy requirement sat : Bounded;
		action run { first start; then action bump { assign n := 1; } then done; }
		constraint nonNeg { n >= 0 }
	}
	part obj : Counter;
}
`

// TestPerformerSatisfactionCommands pins what each command answers for a satisfaction the
// performing object's type states: the requirement reads its own features, the performer is the
// object checked, and -engine smt leaves the run not covered.
func TestPerformerSatisfactionCommands(t *testing.T) {
	binary := buildCLI(t)
	write := func(t *testing.T, src string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "model.sysml")
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	run := func(t *testing.T, wantExit int, want string, args ...string) {
		t.Helper()
		cmd := exec.Command(binary, args...)
		output, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil {
			t.Fatalf("%v: %v", args, err)
		}
		if got := cmd.ProcessState.ExitCode(); got != wantExit {
			t.Fatalf("%v: exit %d, want %d\n%s", args, got, wantExit, output)
		}
		if !strings.Contains(string(output), want) {
			t.Fatalf("%v: output is missing %q:\n%s", args, want, output)
		}
	}

	t.Run("RequirementFeatureIsNotTheBehaviorFeatureOfItsName", func(t *testing.T) {
		model := write(t, shadowedLimitModel)
		const violated = "satisfaction satisfy sat: require condition evaluated to false: c.n <= limit"
		run(t, 2, violated, "-instantiate", "P::obj", "-action", "P::Counter::run P::obj", model)
		run(t, 1, "violation: satisfy sat is false after 2 moves", "-engine", "check", "-action", "P::Counter::run P::obj", model)
		run(t, 2, violated, "-instantiate", "P::obj", "-state", "P::Counter::machine P::obj", model)
	})

	t.Run("ClassifierBindingIsCheckedOfThePerformer", func(t *testing.T) {
		const violated = "satisfaction satisfy sat: require condition evaluated to false: s.n <= 2"
		for _, body := range []string{" part inner : Strict; ", " "} {
			model := write(t, strings.Replace(classifierBindingModel, "%s", body, 1))
			run(t, 2, violated, "-instantiate", "P::sys", "-action", "P::Base::run P::sys::raw", model)
		}
	})

	t.Run("SMTLeavesTheRunNotCovered", func(t *testing.T) {
		needsSolver(t)
		model := write(t, provableModel)
		const refused = "not covered (smt: not encoded: satisfaction of the performing object"
		run(t, 2, refused, "-engine", "smt", "-action", "P::Counter::run P::obj", model)
		run(t, 2, refused, "-engine", "smt", "-action", "P::Counter::run P::obj", "-check-property", "P::Counter::nonNeg", model)
	})
}
