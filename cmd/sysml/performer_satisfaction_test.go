package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// provableModel: the satisfaction and nonNeg both hold at every state of run, which leaves n at 1.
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

// generalActionModel: the action of the general type writes n and the object's type declares %s,
// which the requirement reads as c.%s of a subject typed %s.
const generalActionModel = `package P {
	private import ScalarValues::*;
	requirement def Bounded { subject c : %[3]s; require constraint { c.%[2]s <= 3 } }
	part def Base {
		attribute n : Integer := 0;
		action run { first start; then action bump { assign n := 5; } then done; }
	}
	part def Sub :> Base {
		%[1]s
		satisfy requirement sat : Bounded;
	}
	part obj : Sub;
}
`

// redefinedAsOneModel: the action of the general type writes a then b, which the object's type
// redefines as the one feature c the requirement reads.
const redefinedAsOneModel = `package P {
	private import ScalarValues::*;
	requirement def Bounded { subject s : Sub; require constraint { s.c <= 1 } }
	part def Base {
		attribute a : Integer;
		attribute b : Integer;
		action run { first start; then action s1 { assign a := 1; } then action s2 { assign b := 2; } then done; }
	}
	part def Sub :> Base {
		attribute c : Integer :>> a, b := 0;
		satisfy requirement sat : Bounded;
	}
	part obj : Sub;
}
`

// statedByAPartModel: a part the performing object holds states the satisfaction and exhibits
// a machine; both conform to the subject's type and only the performing object's n is written.
const statedByAPartModel = `package P {
	private import ScalarValues::*;
	part def Common { attribute n : Integer := 0; }
	requirement def Bounded { subject c : Common; require constraint { c.n <= 3 } }
	part def Inner :> Common {
		satisfy requirement innerSat : Bounded;
		exhibit state m { entry; then s; state s; }
	}
	part def Outer :> Common {
		part inner : Inner;
		action run { first start; then action bump { assign n := 5; } then done; }
	}
	part obj : Outer;
}
`

// startViolations are models whose object fails its satisfaction while it is created: the
// action it performs, or the machine it exhibits, runs to the violation before any command
// attaches to it. Each names the behavior flag and the condition that fails.
var startViolations = []struct {
	name, flag, behavior, condition, model string
}{
	{"ActionFeature", "-action", "P::Counter::run", "c.run.x <= 3", `package P {
	private import ScalarValues::*;
	requirement def Bounded { subject c : Counter; require constraint { c.run.x <= 3 } }
	part def Counter {
		satisfy requirement sat : Bounded;
		perform action run { attribute x : Integer := 0; first start; then action bump { assign x := 5; } then done; }
	}
	part obj : Counter;
}
`},
	{"PartFeature", "-action", "P::Counter::run", "c.x <= 3", `package P {
	private import ScalarValues::*;
	requirement def Bounded { subject c : Counter; require constraint { c.x <= 3 } }
	part def Counter {
		attribute x : Integer := 0;
		satisfy requirement sat : Bounded;
		perform action run { first start; then action bump { assign x := 5; } then done; }
	}
	part obj : Counter;
}
`},
	{"TypedAction", "-action", "P::Counter::run", "c.run.x <= 3", `package P {
	private import ScalarValues::*;
	requirement def Bounded { subject c : Counter; require constraint { c.run.x <= 3 } }
	action def Run { attribute x : Integer := 0; first start; then action bump { assign x := 5; } then done; }
	part def Counter {
		satisfy requirement sat : Bounded;
		perform action run : Run;
	}
	part obj : Counter;
}
`},
	{"RestoredLater", "-action", "P::Counter::run", "c.run.x <= 3", `package P {
	private import ScalarValues::*;
	requirement def Bounded { subject c : Counter; require constraint { c.run.x <= 3 } }
	part def Counter {
		satisfy requirement sat : Bounded;
		perform action run {
			attribute x : Integer := 0;
			first start; then action up { assign x := 1; } then action over { assign x := 5; } then action back { assign x := 0; } then done;
		}
	}
	part obj : Counter;
}
`},
	{"Fork", "-action", "P::Counter::run", "c.run.x <= 3", `package P {
	private import ScalarValues::*;
	requirement def Bounded { subject c : Counter; require constraint { c.run.x <= 3 } }
	part def Counter {
		satisfy requirement sat : Bounded;
		perform action run {
			attribute x : Integer := 0;
			attribute y : Integer := 0;
			first start; then fork f; then a; then b;
			action a { assign x := 5; }
			action b { assign y := 1; }
			first a then j; first b then j;
			join j; then done;
		}
	}
	part obj : Counter;
}
`},
	{"ExhibitedMachine", "-state", "P::Counter::machine", "c.n <= 3", `package P {
	private import ScalarValues::*;
	requirement def Bounded { subject c : Counter; require constraint { c.n <= 3 } }
	part def Counter {
		attribute n : Integer := 0;
		satisfy requirement sat : Bounded;
		exhibit state machine { entry; then busy; state busy { entry action { assign n := 5; } } }
	}
	part obj : Counter;
}
`},
}

// unperformedActionModel: creating obj starts no run, so c.run names the run asked for on obj.
const unperformedActionModel = `package P {
	private import ScalarValues::*;
	requirement def Bounded { subject c : Counter; require constraint { c.run.x <= 3 } }
	part def Counter {
		satisfy requirement sat : Bounded;
		constraint bound { run.x <= 3 }
		action run { attribute x : Integer := 0; first start; then action bump { assign x := 5; } then done; }
	}
	part obj : Counter;
	constraint objBound { obj.run.x <= 3 }
}
`

// failedStartModel: the performed action fails on a division by zero while obj is created.
const failedStartModel = `package P {
	private import ScalarValues::*;
	part def Counter {
		attribute z : Real = 0.0;
		perform action run { attribute x : Real := 0.0; first start; then action bump { assign x := 5.0 / z; } then done; }
	}
	part obj : Counter;
}
`

// assertedStartModel: the performed action breaks a constraint it asserts itself while obj is
// created; no satisfaction is stated.
const assertedStartModel = `package P {
	private import ScalarValues::*;
	part def Counter {
		attribute n : Integer := 0;
		perform action run {
			attribute x : Integer := 0;
			assert constraint small { x <= 3 }
			first start;
			then action bump { assign x := 5; }
			then done;
		}
		constraint nonNeg { n >= 0 }
	}
	part obj : Counter;
}
`

// satisfiedStartModel: the performed action breaks the satisfaction while obj is created, beside
// a property of the part to name.
const satisfiedStartModel = `package P {
	private import ScalarValues::*;
	requirement def Bounded { subject c : Counter; require constraint { c.run.x <= 3 } }
	part def Counter {
		attribute n : Integer = 0;
		constraint nonNeg { n >= 0 }
		satisfy requirement sat : Bounded;
		perform action run { attribute x : Integer := 0; first start; then action bump { assign x := 5; } then done; }
	}
	part obj : Counter;
}
`

// dividedActionModel and dividedMachineModel divide by zero while obj is created:
// in the action it performs, and in the entry action of the machine it exhibits.
const dividedActionModel = `package P {
	private import ScalarValues::*;
	part def Counter {
		attribute z : Real = 0.0;
		perform action run { attribute x : Real := 0.0; first start; then action bump { assign x := 5.0 / z; } then done; }
	}
	part obj : Counter;
}
`

const dividedMachineModel = `package P {
	private import ScalarValues::*;
	part def Counter {
		attribute z : Real = 0.0;
		attribute n : Real := 0.0;
		exhibit state machine { entry; then busy; state busy { entry action { assign n := 5.0 / z; } } }
	}
	part obj : Counter;
}
`

// startedMachineModel: machines no object exhibits, each judged in the state its start leaves.
const startedMachineModel = `package P {
	private import ScalarValues::*;
	state def Raising { attribute x : Integer := 0; entry; then busy; state busy { entry action { assign x := 5; } } }
	state def Resting { attribute x : Integer := 0; entry; then busy; state busy; }
	state def Blank { attribute x : Integer; entry; then busy; state busy; }
	requirement def HighLimit { subject c : High; require constraint { c.run.x <= 3 } }
	requirement def LowLimit { subject c : Low; require constraint { c.run.x <= 3 } }
	requirement def UnsetLimit { subject c : Unset; require constraint { c.run.x <= 3 } }
	part def High { satisfy requirement sat : HighLimit; state run : Raising; }
	part def Low { satisfy requirement sat : LowLimit; state run : Resting; }
	part def Unset { satisfy requirement sat : UnsetLimit; state run : Blank; }
	requirement def OwnLimit { subject c : Own; require constraint { c.n <= 3 } }
	part def Own {
		attribute n : Integer := 0;
		satisfy requirement sat : OwnLimit;
		state run { entry; then busy; state busy { entry action { assign n := 5; } } }
	}
	part def Asserting {
		state run { attribute x : Integer := 0; assert constraint small { x <= 3 } entry; then busy; state busy { entry action { assign x := 5; } } }
	}
	part own : Own;
	part asserting : Asserting;
	part high : High;
	part low : Low;
	part unset : Unset;
}`

// TestPerformerSatisfactionCommands pins each command's answer for a satisfaction the performing
// object's type states; -engine smt decides it and a property named beside it.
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

	t.Run("CheckReportsTheBehaviorThatFailedWhileTheObjectWasCreated", func(t *testing.T) {
		for _, tc := range startViolations {
			t.Run(tc.name, func(t *testing.T) {
				model := write(t, tc.model)
				violated := "satisfaction satisfy sat: require condition evaluated to false: " + tc.condition
				run(t, 1, "violation: failure after 0 moves", "-engine", "check", tc.flag, tc.behavior+" P::obj", model)
				run(t, 1, violated, "-engine", "check", tc.flag, tc.behavior+" P::obj", model)
			})
		}
		model := write(t, failedStartModel)
		run(t, 1, "violation: failure after 0 moves: performed action run of object #1: eval assignment RHS: division by zero",
			"-engine", "check", "-action", "P::Counter::run P::obj", model)
	})

	t.Run("ExploreJudgesTheStateAMachineStartsIn", func(t *testing.T) {
		model := write(t, startedMachineModel)
		const violated = "satisfaction satisfy sat: require condition evaluated to false: c.run.x <= 3"
		run(t, 1, "violation: satisfy sat is false after 0 moves", "-engine", "check", "-state", "P::High::run P::high", model)
		run(t, 1, violated, "-engine", "explore", "-state", "P::High::run P::high", model)
		run(t, 1, "violation: satisfy sat is false after 0 moves", "-engine", "check", "-state", "P::Own::run P::own", model)
		run(t, 1, "satisfaction satisfy sat: require condition evaluated to false: c.n <= 3", "-engine", "explore", "-state", "P::Own::run P::own", model)
		run(t, 1, "is false after 0 moves", "-engine", "check", "-state", "P::Asserting::run P::asserting", model)
		run(t, 1, "constraint small", "-engine", "explore", "-state", "P::Asserting::run P::asserting", model)
		run(t, 2, "not every satisfaction evaluated", "-engine", "check", "-state", "P::Unset::run P::unset", model)
		run(t, 2, "not evaluated: satisfaction satisfy sat", "-engine", "explore", "-state", "P::Unset::run P::unset", model)
		run(t, 0, "no violation, exhaustive", "-engine", "check", "-state", "P::Low::run P::low", model)
		run(t, 0, "complete (1 runs)", "-engine", "explore", "-state", "P::Low::run P::low", model)
	})

	t.Run("UnperformedActionFeatureReadsTheRun", func(t *testing.T) {
		needsSolver(t)
		model := write(t, unperformedActionModel)
		const sat = "require condition evaluated to false: c.run.x <= 3"
		run(t, 1, "violation: satisfy sat is false after 2 moves", "-engine", "check", "-action", "P::Counter::run P::obj", model)
		run(t, 1, "error: satisfaction satisfy sat: "+sat, "-engine", "explore", "-action", "P::Counter::run P::obj", model)
		run(t, 2, "execution failed: satisfaction satisfy sat: "+sat, "-instantiate", "P::obj", "-action", "P::Counter::run P::obj", model)
		run(t, 1, "at step 2: satisfaction satisfy sat: "+sat, "-engine", "smt", "-action", "P::Counter::run P::obj", model)
		run(t, 1, "all: check violated (witnessed), smt violated (witnessed)", "-engine", "all", "-action", "P::Counter::run P::obj", "-check-property", "P::Counter::bound", model)
		holds := write(t, strings.Replace(unperformedActionModel, "x := 5", "x := 3", 1))
		run(t, 0, "no violation, exhaustive", "-engine", "check", "-action", "P::Counter::run P::obj", holds)
		run(t, 0, "standing: holds (proved over schedules: inputs as written, checking satisfy sat)", "-engine", "smt", "-action", "P::Counter::run P::obj", holds)
	})

	t.Run("EnginesAgreeHoweverTheSatisfactionReachesTheRun", func(t *testing.T) {
		needsSolver(t)
		const derived = "attribute x : Integer := 0; attribute y : Integer = x * 2;"
		for _, tc := range []struct {
			name, action, reads string
			replace             []string
		}{
			{"DerivedInTheAction", "P::Counter::run P::obj", "c.run.y", []string{"c.run.x", "c.run.y", "attribute x : Integer := 0;", derived}},
			{"DerivedOnTheObject", "P::Counter::run P::obj", "c.twice", []string{"c.run.x", "c.twice", "satisfy requirement", "attribute twice : Integer = run.x * 2; satisfy requirement"}},
			{"Redefined", "P::Sub::go P::obj", "c.run.x", []string{"constraint objBound { obj.run.x <= 3 }", "", "part obj : Counter;",
				"part def Sub :> Counter { action go :>> run { first start; then action raise { assign x := 9; } then done; } } part obj : Sub;"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				model := write(t, strings.NewReplacer(tc.replace...).Replace(unperformedActionModel))
				run(t, 1, "violation: satisfy sat is false after 2 moves", "-engine", "check", "-action", tc.action, model)
				run(t, 1, "error: satisfaction satisfy sat: ", "-engine", "explore", "-action", tc.action, model)
				run(t, 1, "at step 2: satisfaction satisfy sat: require condition evaluated to false: "+tc.reads+" <= 3",
					"-engine", "smt", "-action", tc.action, model)
			})
		}
	})

	t.Run("NoEngineClaimsARequirementItCouldNotEvaluate", func(t *testing.T) {
		for _, tc := range []struct {
			name, why string
			replace   []string
		}{
			{"ASubsettingActionHeldToo", "operator '<=' is not defined for a sequence and an Integer",
				[]string{"satisfy requirement", "action s :> run { first start; then done; } satisfy requirement", "constraint bound { run.x <= 3 }", ""}},
			{"NoValueYet", "run.x has no value in the model", []string{"attribute x : Integer := 0;", "attribute x : Integer;", "x := 5", "x := 2"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				model := write(t, strings.NewReplacer(tc.replace...).Replace(unperformedActionModel))
				run(t, 2, "no violation found, not every satisfaction evaluated", "-engine", "check", "-action", "P::Counter::run P::obj", model)
				run(t, 2, "standing: not covered (satisfaction satisfy sat: require condition evaluation failed: ", "-engine", "check", "-action", "P::Counter::run P::obj", model)
				run(t, 2, "incomplete after 1 runs; not evaluated: satisfaction satisfy sat: ", "-engine", "explore", "-action", "P::Counter::run P::obj", model)
				run(t, 2, tc.why, "-engine", "explore", "-action", "P::Counter::run P::obj", model)
			})
		}
		needsSolver(t)
		model := write(t, strings.Replace(unperformedActionModel, "satisfy requirement", "action s :> run { first start; then done; } satisfy requirement", 1))
		run(t, 2, "`run` and `s` of the performing object are related by subsetting", "-engine", "smt", "-action", "P::Counter::run P::obj", model)
	})

	t.Run("SMTLeavesAFeatureOfAnotherRunNotCovered", func(t *testing.T) {
		needsSolver(t)
		for _, tc := range []struct{ name, members, condition, reads string }{
			{"OfAnotherObject", "part other : Counter;", "obj.run.x == other.run.x", "P::other.run.x"},
			{"AttributeOfAnotherObject", "part other : Counter;", "other.n == obj.n", "P::other.n"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				model := write(t, strings.NewReplacer("satisfy requirement sat : Bounded;", "attribute n : Integer := 0;",
					"assign x := 5;", "assign x := 5; assign n := 5;", "obj.run.x <= 3", tc.condition, "part obj : Counter;", "part obj : Counter; "+tc.members).Replace(unperformedActionModel))
				run(t, 1, "violation: P::objBound is false after 2 moves", "-engine", "check", "-action", "P::Counter::run P::obj", "-check-property", "P::objBound", model)
				run(t, 2, "constraint objBound: it reads "+tc.reads+", a feature the action does not carry", "-engine", "smt", "-action", "P::Counter::run P::obj", "-check-property", "P::objBound", model)
			})
		}
	})

	// The solver's claim stands only where the interpreter replays it, so the two read one run.
	t.Run("SolverAndInterpreterAgreeOnAnUnperformedActionFeature", func(t *testing.T) {
		needsSolver(t)
		model := write(t, strings.Replace(unperformedActionModel, "satisfy requirement sat : Bounded;", "", 1))
		holds := write(t, strings.NewReplacer("satisfy requirement sat : Bounded;", "", "x := 5", "x := 3").Replace(unperformedActionModel))
		for _, property := range []string{"P::Counter::bound", "P::objBound"} {
			ask := func(wantExit int, want, engine, model string) {
				t.Helper()
				run(t, wantExit, want, "-engine", engine, "-action", "P::Counter::run P::obj", "-check-property", property, model)
			}
			ask(1, "violation: "+property+" is false after 2 moves", "check", model)
			ask(1, "at step 2: constraint ", "smt", model)
			ask(0, "no violation, exhaustive", "check", holds)
			ask(0, "standing: holds (proved", "smt", holds)
		}
	})

	// smt reports the constraint the action asserts; a satisfaction reading the action's own
	// feature through the subject stays not covered, and all keeps check's violation.
	t.Run("OtherEnginesOnTheBehaviorThatFailedWhileTheObjectWasCreated", func(t *testing.T) {
		needsSolver(t)
		asserted := write(t, assertedStartModel)
		run(t, 1, "at step 0: constraint small: assertion evaluated to false: x <= 3",
			"-engine", "smt", "-action", "P::Counter::run P::obj", asserted)
		run(t, 1, "all: check violated (witnessed), smt not covered",
			"-engine", "all", "-action", "P::Counter::run P::obj", "-check-property", "P::Counter::nonNeg", asserted)
		satisfied := write(t, satisfiedStartModel)
		run(t, 2, "satisfaction sat: it reads P::Counter::run.x, a feature the action does not carry",
			"-engine", "smt", "-action", "P::Counter::run P::obj", satisfied)
		run(t, 1, "all: check violated (witnessed), smt not covered",
			"-engine", "all", "-action", "P::Counter::run P::obj", "-check-property", "P::Counter::nonNeg", satisfied)
	})

	t.Run("ExploreReportsTheBehaviorThatFailedWhileTheObjectWasCreated", func(t *testing.T) {
		explore := func(wantExit int, want, flag, behavior, model string) {
			t.Helper()
			run(t, wantExit, want, "-engine", "explore", flag, behavior+" P::obj", write(t, model))
		}
		machine := startViolations[len(startViolations)-1]
		explore(1, "error: exhibited state machine machine of object #1: satisfaction satisfy sat: require condition evaluated to false: c.n <= 3",
			machine.flag, machine.behavior, machine.model)
		explore(1, "enter state busy: entry action: eval assignment RHS: division by zero",
			"-state", "P::Counter::machine", dividedMachineModel)
		explore(1, "error: performed action run of object #1: satisfaction satisfy sat: require condition evaluated to false: c.run.x <= 3",
			"-action", "P::Counter::run", satisfiedStartModel)
		explore(1, "error: performed action run of object #1: constraint small: assertion evaluated to false: x <= 3",
			"-action", "P::Counter::run", assertedStartModel)
		explore(1, "error: performed action run of object #1: eval assignment RHS: division by zero",
			"-action", "P::Counter::run", dividedActionModel)
	})

	t.Run("SMTDecidesTheSatisfaction", func(t *testing.T) {
		needsSolver(t)
		action := []string{"-engine", "smt", "-action", "P::Counter::run P::obj"}
		nonNeg := append(slices.Clone(action), "-check-property", "P::Counter::nonNeg")
		model := write(t, provableModel)
		const proved = "standing: holds (proved over schedules: checking satisfy sat)"
		run(t, 0, proved, append(slices.Clone(action), model)...)
		run(t, 0, proved, append(slices.Clone(nonNeg), model)...)
		run(t, 1, "constraint nonNeg: assertion evaluated to false: n >= 1",
			append(slices.Clone(nonNeg), write(t, strings.Replace(provableModel, "n >= 0", "n >= 1", 1)))...)
		const violated = "at step 2: satisfaction satisfy sat: require condition evaluated to false: c.n <= 0"
		broken := write(t, strings.Replace(provableModel, "c.n <= 10", "c.n <= 0", 1))
		run(t, 1, violated, append(slices.Clone(action), broken)...)
		run(t, 1, violated, append(slices.Clone(nonNeg), broken)...)
		run(t, 1, "at step 2: satisfaction satisfy sat: require condition evaluated to false: c.n <= limit",
			append(slices.Clone(action), write(t, shadowedLimitModel))...)
	})

	t.Run("SMTReadsAFeatureOfTheObjectAsTheGeneralActionWritesIt", func(t *testing.T) {
		needsSolver(t)
		const checked = "violation: satisfy sat is false after 2 moves"
		violated := func(read string) string {
			return "satisfaction satisfy sat: require condition evaluated to false: c." + read + " <= 3"
		}
		for _, tc := range []struct{ name, declares, reads, subject, smt string }{
			{"Redefined", "attribute :>> n : Integer;", "n", "Base", ""},
			{"RedefinedUnderAnotherName", "attribute m :>> n;", "m", "Sub", ""},
			{"DerivedOverTheRedefined", "attribute :>> n : Integer; attribute twice : Integer = n * 2;", "twice", "Sub", ""},
			{"Subsetting", "attribute sub : Integer :> n;", "sub", "Sub",
				"`sub` and `n` of the performing object are related by subsetting, which the encoding does not carry"},
			{"BoundByAConnector", "attribute m : Integer; bind m = n;", "m", "Sub",
				"a binding connector of the performing object ends at it"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				model := write(t, fmt.Sprintf(generalActionModel, tc.declares, tc.reads, tc.subject))
				for _, action := range []string{"P::Base::run P::obj", "P::Sub::run P::obj"} {
					run(t, 1, checked, "-engine", "check", "-action", action, model)
					if tc.smt != "" {
						run(t, 2, tc.smt, "-engine", "smt", "-action", action, model)
						continue
					}
					run(t, 1, violated(tc.reads), "-engine", "smt", "-action", action, model)
				}
			})
		}
	})

	t.Run("SMTLeavesAFeatureOfAPartTheObjectHoldsNotCovered", func(t *testing.T) {
		needsSolver(t)
		const redefined = "attribute :>> n : Integer; part other : Base;"
		const inline = "satisfy requirement { require constraint { other.n == n } }"
		for _, tc := range []struct{ name, declares, action, satisfy string }{
			{"Redefined", redefined, "P::Base::run P::obj", ""},
			{"Inherited", "part other : Base;", "P::Base::run P::obj", ""},
			{"OfTheSameType", "attribute :>> n : Integer; part other : Sub;", "P::Base::run P::obj", ""},
			{"Referenced", "ref part other : Base = peer;", "P::Base::run P::obj", ""},
			{"OfAPerformerAnotherObjectHolds", redefined, "P::Base::run P::box.inner", ""},
			{"Inline", "part other : Base;", "P::Base::run P::obj", inline},
		} {
			t.Run(tc.name, func(t *testing.T) {
				src := strings.NewReplacer("c.n <= 3", "c.other.n == c.n",
					"part obj : Sub;", "part peer : Base; part obj : Sub; part def Box { part inner : Sub; } part box : Box;",
				).Replace(fmt.Sprintf(generalActionModel, tc.declares, "n", "Sub"))
				checked, refused := "violation: satisfy sat is false after 2 moves", "satisfaction sat: "
				if tc.satisfy != "" {
					src = strings.Replace(src, "satisfy requirement sat : Bounded;", tc.satisfy, 1)
					checked, refused = "violation: satisfy is false after 2 moves", "satisfaction : "
				}
				model := write(t, src)
				run(t, 1, checked, "-engine", "check", "-action", tc.action, model)
				run(t, 2, refused+"it reads P::Sub::other.n, a feature the action does not carry",
					"-engine", "smt", "-action", tc.action, model)
			})
		}
	})

	t.Run("SMTLeavesAFeatureOfAnotherObjectNotCovered", func(t *testing.T) {
		needsSolver(t)
		const run5 = "action run { first start; then action bump { assign n := 5; } then done; }"
		const base = "part def Base { attribute n : Integer := 0; " + run5 + " }\n"
		const redefines = "part def Sub :> Base { attribute :>> n : Integer; satisfy requirement sat : Same; }\n"
		model := func(members string) string {
			return "package P {\n\tprivate import ScalarValues::*;\n" + members + "part peer : Base; part obj : Sub;\n}\n"
		}
		for _, tc := range []struct{ name, model, action, reads string }{
			{"APeerOfARedefiningObject", model("requirement def Same { subject c : Base; require constraint { peer.n == c.n } }\n" +
				base + redefines), "P::Base::run P::obj", "sat: it reads P::peer.n"},
			{"APeerOfTheSameType", "package P {\n\tprivate import ScalarValues::*;\n" +
				"requirement def Same { subject c : Counter; require constraint { peer.n == c.n } }\n" +
				"part def Counter { attribute n : Integer := 0; satisfy requirement sat : Same; " + run5 + " }\n" +
				"part peer : Counter; part obj : Counter;\n}\n", "P::Counter::run P::obj", "sat: it reads P::peer.n"},
			{"APartOfTheRequirement", model("requirement def Same { subject c : Base; part p : Base; require constraint { p.n == c.n } }\n" +
				base + redefines), "P::Base::run P::obj", "sat: it reads P::Same::p.n"},
			{"ARequirementAttributeBoundToAPeer", model("requirement def Same { subject c : Base; attribute refN : Integer = peer.n; " +
				"require constraint { c.n == refN } }\n" + base + redefines), "P::Base::run P::obj", "sat: it reads P::peer.n"},
			{"Inline", model(base + "part def Sub :> Base { attribute :>> n : Integer; " +
				"satisfy requirement { require constraint { peer.n == n } } }\n"), "P::Base::run P::obj", ": it reads P::peer.n"},
			{"ThroughAnAttributeOfTheObject", model("requirement def Same { subject c : Sub; require constraint { c.d == c.n } }\n" +
				base + "part def Sub :> Base { attribute d : Integer = peer.n; satisfy requirement sat : Same; }\n"),
				"P::Base::run P::obj", "sat: it reads P::peer.n"},
			{"InlineThroughAnAttributeOfTheObject", model(base + "part def Sub :> Base { attribute d : Integer = peer.n; " +
				"satisfy requirement { require constraint { d == n } } }\n"), "P::Base::run P::obj", ": it reads P::peer.n"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				path := write(t, tc.model)
				run(t, 1, "standing: violated", "-engine", "check", "-action", tc.action, path)
				run(t, 2, "satisfaction "+tc.reads+", a feature the action does not carry",
					"-engine", "smt", "-action", tc.action, path)
			})
		}
	})

	t.Run("SMTLeavesASubsettingHoweverTheSatisfactionReachesItNotCovered", func(t *testing.T) {
		needsSolver(t)
		const related = " of the performing object are related by subsetting, which the encoding does not carry"
		const sub = "attribute sub : Integer :> n; "
		inline := strings.Replace(fmt.Sprintf(generalActionModel, sub, "n", "Sub"),
			"satisfy requirement sat : Bounded;", "satisfy requirement { require constraint { %s <= 3 } }", 1)
		for _, tc := range []struct{ name, model, checked, smt string }{
			{"InlineReadingTheSubsetting", fmt.Sprintf(inline, "sub"), "violation: satisfy is false after 2 moves", "`sub` and `n`"},
			{"InlineReadingTheSubsetted", fmt.Sprintf(inline, "n"), "violation: satisfy is false after 2 moves", "`n` and `sub`"},
			{"ThroughADerivedAttribute", fmt.Sprintf(generalActionModel,
				sub+"attribute twice : Integer = sub * 2;", "twice", "Sub"), "violation: satisfy sat is false after 2 moves", "`sub` and `n`"},
			{"ThroughAChainOfDerivedAttributes", fmt.Sprintf(generalActionModel,
				sub+"attribute twice : Integer = sub * 2; attribute four : Integer = twice * 2;", "four", "Sub"),
				"violation: satisfy sat is false after 2 moves", "`sub` and `n`"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				model := write(t, tc.model)
				run(t, 1, tc.checked, "-engine", "check", "-action", "P::Base::run P::obj", model)
				run(t, 2, tc.smt+related, "-engine", "smt", "-action", "P::Base::run P::obj", model)
			})
		}
	})

	t.Run("SMTWritesTwoFeaturesTheObjectRedefinesAsOne", func(t *testing.T) {
		needsSolver(t)
		model := write(t, redefinedAsOneModel)
		run(t, 1, "violation: satisfy sat is false after 3 moves",
			"-engine", "check", "-action", "P::Base::run P::obj", model)
		run(t, 1, "at step 3: satisfaction satisfy sat: require condition evaluated to false: s.c <= 1",
			"-engine", "smt", "-action", "P::Base::run P::obj", model)
		unstated := write(t, strings.Replace(redefinedAsOneModel, "satisfy requirement sat : Bounded;", "", 1))
		run(t, 0, "standing: no deadlock or failure (proved over schedules: by smt)",
			"-engine", "smt", "-action", "P::Base::run P::obj", unstated)
	})

	t.Run("SMTLeavesASatisfactionAnotherObjectStatesNotCovered", func(t *testing.T) {
		needsSolver(t)
		model := write(t, statedByAPartModel)
		run(t, 0, "standing: outcomes", "-engine", "check", "-action", "P::Outer::run P::obj", model)
		run(t, 2, "not covered (smt: not encoded: satisfaction innerSat of another object: an object of P::Inner states it, not the performing object",
			"-engine", "smt", "-action", "P::Outer::run P::obj", model)
	})

	t.Run("SMTLeavesARequirementFeatureWithADefaultNotCovered", func(t *testing.T) {
		needsSolver(t)
		for _, value := range []string{"default 0", "default = 0", ":= 0"} {
			model := write(t, strings.NewReplacer("subject c : Counter;", "subject c : Counter; attribute limit : Integer "+value+";",
				"c.n <= 10", "c.n <= limit").Replace(provableModel))
			run(t, 1, "violation: satisfy sat is false after 2 moves", "-engine", "check", "-action", "P::Counter::run P::obj", model)
			run(t, 2, "not covered (smt: not encoded: node start: satisfaction sat: it reads P::Bounded::limit, a feature the action does not carry",
				"-engine", "smt", "-action", "P::Counter::run P::obj", model)
		}
	})
}
