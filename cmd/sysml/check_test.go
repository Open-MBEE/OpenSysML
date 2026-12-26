package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// checkModel states conditions that decide both ways, so a check's exit status
// is exercised rather than only its report.
const checkModel = `package Rover {
    part def Battery {
        attribute capacity;
        attribute charge;
    }

    part pack : Battery {
        attribute :>> capacity = 100.0;
        attribute :>> charge = 80.0;
        constraint notOvercharged { charge <= capacity }
    }

    constraint MassBudget { 180.0 <= 200.0 }
    constraint TooHeavy { 210.0 <= 200.0 }

    requirement PowerMargin {
        require constraint { 600.0 >= 450.0 }
    }

    part def Lander {
        attribute verticalSpeed;
    }
    requirement def TouchdownRequirement {
        subject lander : Lander;
        attribute maxVerticalSpeed;
        require constraint {
            lander.verticalSpeed <= maxVerticalSpeed
        }
    }
    requirement touchdown : TouchdownRequirement {
        attribute :>> maxVerticalSpeed = 1.5;
    }
    part slowLander : Lander {
        attribute :>> verticalSpeed = 1.2;
    }
    part fastLander : Lander {
        attribute :>> verticalSpeed = 2.4;
    }
    part analysisContext {
        assert satisfy touchdown by slowLander;
        assert satisfy touchdown by fastLander;
    }
}
`

// runOutcome is what a build step sees of a model check.
type runOutcome struct {
	status         int
	stdout, stderr string
}

func (r runOutcome) output() string { return r.stdout + r.stderr }

// check runs the binary on a model written to a temporary file and reports the
// exit status without failing the test, since the status is what is under test.
func check(t *testing.T, binary, model string, args ...string) runOutcome {
	t.Helper()
	path := filepath.Join(t.TempDir(), "model.sysml")
	if err := os.WriteFile(path, []byte(model), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(binary, append(args, path)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	result := runOutcome{stdout: stdout.String(), stderr: stderr.String()}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		result.status = exit.ExitCode()
	default:
		t.Fatalf("%v: %v\n%s", args, err, result.output())
	}
	return result
}

func wantReport(t *testing.T, got runOutcome, status int, substrings ...string) {
	t.Helper()
	if got.status != status {
		t.Errorf("exit status = %d, want %d\n%s", got.status, status, got.output())
	}
	for _, want := range substrings {
		if !strings.Contains(got.output(), want) {
			t.Errorf("report is missing %q:\n%s", want, got.output())
		}
	}
}

// TestCheckExitStatus checks the contract a build step depends on: a model that
// holds succeeds, a verdict against it fails with 1, and a check that could not
// be made at all is distinguished as 2.
func TestCheckExitStatus(t *testing.T) {
	binary := buildCLI(t)

	wantReport(t, check(t, binary, checkModel, "-constraint", "Rover::MassBudget", "-requirement", "Rover::PowerMargin"),
		0, "✓ Constraint Rover::MassBudget passed", "✓ Requirement Rover::PowerMargin satisfied")

	wantReport(t, check(t, binary, checkModel, "-constraint", "Rover::TooHeavy"),
		1, "✗ Constraint Rover::TooHeavy failed", "Assertion evaluated to false: 210.0 <= 200.0")

	// A verdict that failed is reported even when a later check holds.
	wantReport(t, check(t, binary, checkModel, "-constraint", "Rover::TooHeavy", "-constraint", "Rover::MassBudget"),
		1, "✗ Constraint Rover::TooHeavy failed", "✓ Constraint Rover::MassBudget passed")

	wantReport(t, check(t, binary, checkModel, "-constraint", "Rover::nosuch"),
		2, "unresolved reference: Rover::nosuch")

	// Not deciding outranks a failed verdict: the model was not fully checked.
	wantReport(t, check(t, binary, checkModel, "-constraint", "Rover::TooHeavy", "-requirement", "nosuch"),
		2, "✗ Constraint Rover::TooHeavy failed", "unresolved reference: nosuch")

	// A requirement whose subject nothing binds decided nothing about the model,
	// so the report says so rather than contradicting the status a script reads.
	undecided := check(t, binary, checkModel, "-requirement", "Rover::touchdown")
	wantReport(t, undecided, 2,
		"? Requirement Rover::touchdown could not be evaluated", "lander subject is unbound")
	rejectReport(t, undecided, "✗ Requirement Rover::touchdown failed")
}

func TestSelfCheckFlagRunsOnlyOnCleanModels(t *testing.T) {
	binary := buildCLI(t)
	const clean = `package P { part def A; }`
	got := check(t, binary, clean, "-self-check")
	wantReport(t, got, 0, "Self-model check: ", ", 0 violations,")

	jsonReport := check(t, binary, clean, "-self-check", "-json")
	if jsonReport.status != 0 || !json.Valid([]byte(jsonReport.stdout)) ||
		!strings.Contains(jsonReport.stdout, "Self-model check: ") {
		t.Errorf("JSON self-check report status=%d is invalid or missing its summary:\n%s",
			jsonReport.status, jsonReport.output())
	}

	const constantAttribute = `package P { part def T { constant attribute a; } }`
	constantCheck := check(t, binary, constantAttribute, "-self-check")
	wantReport(t, constantCheck, 0, "Self-model check: ", ", 0 violations,")

	const connectionEnds = `package P {
		part def T;
		connection def C { end part a : T; end part b : T; }
	}`
	endsCheck := check(t, binary, connectionEnds, "-self-check")
	wantReport(t, endsCheck, 0, "Self-model check: ", ", 0 violations,")
	rejectReport(t, endsCheck, "validateConnectionDefinitionIsSufficient fails for P::C",
		"validateFeatureEndIsConstant fails")

	const broken = `package P { part def A :> Missing; }`
	failed := check(t, binary, broken, "-self-check")
	if failed.status == 0 || !strings.Contains(failed.output(), "did not analyse cleanly; no check was made") {
		t.Errorf("self-check ran on a model with errors (status %d):\n%s", failed.status, failed.output())
	}
	if strings.Contains(failed.output(), "Self-model check:") {
		t.Errorf("self-check reported a verdict for a model with errors:\n%s", failed.output())
	}
}

// rejectReport checks that a report does not say something, which is how wording
// that contradicts the exit status is caught.
func rejectReport(t *testing.T, got runOutcome, substrings ...string) {
	t.Helper()
	for _, unwanted := range substrings {
		if strings.Contains(got.output(), unwanted) {
			t.Errorf("report says %q:\n%s", unwanted, got.output())
		}
	}
}

// TestEvalAfterInstantiateThroughCLI: `-instantiate p -e f` answers about the
// object of p, as a check of a condition over f does, rather than about the
// declared default.
func TestEvalAfterInstantiateThroughCLI(t *testing.T) {
	binary := buildCLI(t)
	const model = `package P {
    part def Sensor { attribute reading default = 0.0; }
    part hot : Sensor { attribute :>> reading = 140.0; }
}
`
	wantReport(t, check(t, binary, model, "-instantiate", "P::hot", "-e", "P::Sensor::reading"),
		0, "(on P::hot ID: 1)", "= 140.0")

	// With no object the declared default is the answer, claiming no object.
	answered := check(t, binary, model, "-e", "P::Sensor::reading")
	wantReport(t, answered, 0, "= 0.0")
	rejectReport(t, answered, "(on ")
}

// TestEvalOfBoundNamespaceMembersThroughCLI: `-e` reads usages a namespace-owned
// binding joins through the binding's class, so the valued end's declared value
// is the class's one object rather than a second construction.
func TestEvalOfBoundNamespaceMembersThroughCLI(t *testing.T) {
	binary := buildCLI(t)
	const model = `package P {
    part def Car;
    part x : Car;
    part y : Car = new Car();
    bind x = y;
}
`
	got := check(t, binary, model, "-e", "P::x", "-e", "P::y", "-e", "P::x === P::y")
	wantReport(t, got, 0, "= Instance(ID: 1)", "= true")
}

// TestCheckOfInheritedConstraintAfterInstantiate checks what `-instantiate p
// -constraint C` promises: the verdict, and so the exit status a build step reads,
// is about the object of p rather than about C's declared defaults.
func TestCheckOfInheritedConstraintAfterInstantiate(t *testing.T) {
	binary := buildCLI(t)
	const model = `package P {
    part def Sensor {
        attribute reading default = 0.0;
        constraint inRange { reading <= 100.0 }
    }
    part hot : Sensor { attribute :>> reading = 140.0; }
}
`
	wantReport(t, check(t, binary, model, "-instantiate", "P::hot", "-constraint", "P::Sensor::inRange"),
		1, "✗ Constraint P::Sensor::inRange failed (on P::hot ID: 1)")

	// With no object of the constraint's type the check is about declared
	// defaults, which hold.
	wantReport(t, check(t, binary, model, "-constraint", "P::Sensor::inRange"),
		0, "✓ Constraint P::Sensor::inRange passed")
}

// TestCheckSatisfyThroughCLI checks the requirement-traceability gate, both over
// the whole model and for one element's assertions.
func TestCheckSatisfyThroughCLI(t *testing.T) {
	binary := buildCLI(t)

	wantReport(t, check(t, binary, checkModel, "-satisfy"), 1,
		"✓ satisfy touchdown by slowLander holds",
		"✗ satisfy touchdown by fastLander fails")

	wantReport(t, check(t, binary, checkModel, "-satisfy=Rover::analysisContext"), 1,
		"✗ satisfy touchdown by fastLander fails")

	// An element stating no assertion decided nothing, so the check failed to run.
	wantReport(t, check(t, binary, checkModel, "-satisfy=Rover::touchdown"), 2,
		"no satisfaction assertion in Rover::touchdown")
}

// validateModel holds a car whose own assertion holds, whose engine's fails and
// whose wheels each fail, so validating the car as a whole reports every one.
const validateModel = `
package Fleet {
    private import ScalarValues::Real;

    part def Engine {
        attribute power : Real = 300.0;
        assert constraint powerBudget { power < 200.0 }
    }
    part def Wheel {
        attribute pressure : Real default = 32.0;
        assert constraint pressureOk { pressure >= 30.0 }
    }
    part def Car {
        attribute mass : Real = 1500.0;
        part engine : Engine;
        part wheels : Wheel[2] {
            attribute :>> pressure = 20.0;
        }
        assert constraint massOk { mass < 2000.0 }
    }
    part car : Car;

    part def Crate;
    part crate : Crate;
}
`

// TestValidateObjectThroughCLI checks that -validate=<object> reports every assertion about
// an object and what it holds, instantiating an unheld usage; bare -validate reports the model.
// valuedAttributeModel holds a container whose own assertion holds and whose
// structured attribute is given a value its definition's assertion fails on.
const valuedAttributeModel = `
package Example {
    attribute def Value {
        attribute amount : ScalarValues::Integer;
        assert constraint positive { amount > 0 }
    }
    part def Container {
        assert constraint rootRule { true }
        attribute value : Value = new Value(-1);
    }
}
`

// TestValidateReachesAValuedStructuredAttributeThroughCLI checks that validating an
// object reports the assertion its valued structured attribute fails, as validating
// the attribute itself does.
func TestValidateReachesAValuedStructuredAttributeThroughCLI(t *testing.T) {
	binary := buildCLI(t)

	wantReport(t, check(t, binary, valuedAttributeModel, "-instantiate", "Container", "-validate=Container"), 1,
		"✓ assert constraint rootRule holds (on Example::Container ID: 1)",
		"✗ assert constraint positive fails (on Example::Container.value ID: 2)",
		"Assertion evaluated to false: amount > 0",
		"✗ Example::Container is not valid: 1 of 2 assertions fails")
	wantReport(t, check(t, binary, valuedAttributeModel, "-instantiate", "Container", "-validate=Container.value"), 1,
		"✗ assert constraint positive fails (on Example::Container.value ID: 2)",
		"✗ Example::Container.value is not valid: 1 of 1 assertion fails")
}

func TestValidateObjectThroughCLI(t *testing.T) {
	binary := buildCLI(t)

	wantReport(t, check(t, binary, validateModel, "-instantiate", "Fleet::car", "-validate=car"), 1,
		"✓ assert constraint massOk holds (on Fleet::car ID: 1)",
		"✗ assert constraint powerBudget fails (on Fleet::car.engine ID: 2)",
		"Assertion evaluated to false: power < 200.0",
		"✗ assert constraint pressureOk fails (on Fleet::car.wheels[1] ID: 3)",
		"✗ assert constraint pressureOk fails (on Fleet::car.wheels[2] ID: 4)",
		"✗ Fleet::car is not valid: 3 of 4 assertions fail")

	// A nested object is validated on its own, and the id spelling reaches it too.
	wantReport(t, check(t, binary, validateModel, "-instantiate", "Fleet::car", "-validate=car.wheels[1]", "-validate=#2"), 1,
		"✗ Fleet::car.wheels[1] is not valid: 1 of 1 assertion fails",
		"✗ assert constraint powerBudget fails (on #2 ID: 2)",
		"✗ #2 is not valid: 1 of 1 assertion fails")

	// Both spellings in one run: the model's diagnostics, then the object.
	wantReport(t, check(t, binary, validateModel, "-validate", "-instantiate", "Fleet::car", "-validate=car"), 1,
		"no errors", "✗ Fleet::car is not valid")

	// A usage nobody instantiated is instantiated for the check, without the
	// lines -instantiate reports; a part of it is validated in it.
	direct := check(t, binary, validateModel, "-validate=car")
	wantReport(t, direct, 1,
		"✓ assert constraint massOk holds (on Fleet::car ID: 1)",
		"✗ Fleet::car is not valid: 3 of 4 assertions fail")
	if strings.Contains(direct.output(), "Created instance") {
		t.Errorf("-validate reported the object it made as -instantiate does:\n%s", direct.output())
	}
	wantReport(t, check(t, binary, validateModel, "-validate=car.engine"), 1,
		"✗ Fleet::car.engine is not valid: 1 of 1 assertion fails")

	// A definition names no one object, so nothing was decided about it.
	wantReport(t, check(t, binary, validateModel, "-validate=Fleet::Car"), 2,
		`no instance of "Fleet::Car" (use %instantiate first)`)

	// So did one no assertion is about: nothing was shown, so it is not valid.
	wantReport(t, check(t, binary, validateModel, "-instantiate", "Fleet::crate", "-validate=crate"), 2,
		"? Fleet::crate states no assertion to validate")

	got := check(t, binary, validateModel, "-instantiate", "Fleet::car", "-validate=car", "-json")
	if got.status != 1 {
		t.Fatalf("exit status = %d, want 1\n%s", got.status, got.output())
	}
	var report struct {
		Checks []struct {
			Subject string `json:"subject"`
			Status  string `json:"status"`
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &report); err != nil {
		t.Fatalf("stdout is not the reported JSON: %v\n%s", err, got.stdout)
	}
	if len(report.Checks) != 5 {
		t.Fatalf("report carries %d checks, want 4 assertions and the summary:\n%s", len(report.Checks), got.stdout)
	}
	if last := report.Checks[4]; last.Subject != "Fleet::car" || last.Status != "fails" {
		t.Errorf("summary = %+v, want Fleet::car failing", last)
	}
}

// TestCheckModelSplitAcrossFiles checks that a reference from one file to a
// declaration in another resolves, whatever order the files are named in: the
// analysis gate is about the model, not about each file as it is read.
func TestCheckModelSplitAcrossFiles(t *testing.T) {
	binary := buildCLI(t)

	dir := t.TempDir()
	user := filepath.Join(dir, "user.sysml")
	defined := filepath.Join(dir, "defined.sysml")
	if err := os.WriteFile(user, []byte("package A {\n    part rover : B::Rover;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(defined, []byte("package B {\n    part def Rover;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, order := range [][]string{{user, defined}, {defined, user}} {
		cmd := exec.Command(binary, append([]string{"-validate"}, order...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("-validate %v = %v, want the model to analyse cleanly\n%s", order, err, out)
		}
		if strings.Contains(string(out), "error[") {
			t.Errorf("-validate %v reported an error it went on to accept:\n%s", order, out)
		}
	}

	// A reference no file declares is still a finding, named in the file that
	// makes it so the reader knows which of them to go to.
	broken := filepath.Join(dir, "broken.sysml")
	if err := os.WriteFile(broken, []byte("package C {\n    part probe : D::Probe;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(binary, "-validate", defined, broken).CombinedOutput()
	if err == nil {
		t.Errorf("-validate accepted an unresolved reference:\n%s", out)
	}
	for _, want := range []string{"broken.sysml:2:18: error[unresolved]: unresolved reference: D::Probe", "did not analyse cleanly"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("report is missing %q:\n%s", want, out)
		}
	}
}

// TestCheckFilesOpeningTheSamePackage checks that files of one model that open
// the same package accumulate: neither the elements nor the findings of the
// earlier file are superseded by the later one declaring that package too.
func TestCheckFilesOpeningTheSamePackage(t *testing.T) {
	binary := buildCLI(t)

	dir := t.TempDir()
	first := filepath.Join(dir, "first.sysml")
	second := filepath.Join(dir, "second.sysml")
	if err := os.WriteFile(first, []byte("package M {\n    constraint Held { 1.0 <= 2.0 }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("package M {\n    constraint Also { 2.0 <= 3.0 }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command(binary, "-constraint", "M::Held", "-constraint", "M::Also", first, second).CombinedOutput()
	if err != nil {
		t.Errorf("a constraint of each file = %v, want both checked\n%s", err, out)
	}

	// An error in the first file must still stop the check, rather than being
	// dropped along with the file the second one redeclared.
	if err := os.WriteFile(first, []byte("package M {\n    part x : Nope::Missing;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = exec.Command(binary, "-validate", first, second).CombinedOutput()
	if err == nil {
		t.Errorf("-validate accepted a model whose first file has an error:\n%s", out)
	}
	if !strings.Contains(string(out), "first.sysml:2:14: error[unresolved]: unresolved reference: Nope::Missing") {
		t.Errorf("the first file's error was not reported:\n%s", out)
	}
}

// TestCheckHonoursVerbosity checks that a check reports at the verbosity asked
// for: -quiet reports errors only, and -debug names the pass behind a finding.
func TestCheckHonoursVerbosity(t *testing.T) {
	binary := buildCLI(t)

	const warns = "package W {\n    attribute flag = 1 == \"one\";\n}\n"
	quiet := check(t, binary, warns, "-quiet", "-validate")
	wantReport(t, quiet, 0, "no errors")
	if strings.Contains(quiet.output(), "warning[") {
		t.Errorf("-quiet reported a warning it was asked to suppress:\n%s", quiet.output())
	}
	wantReport(t, check(t, binary, warns, "-validate"), 0, "warning[comparison-constant]: comparing Natural with String")
	wantReport(t, check(t, binary, warns, "-debug", "-validate"), 0, "[type]")

	// An error is what stops the check, so no verbosity hides it.
	wantReport(t, check(t, binary, "package E {\n    part x : Nope::Missing;\n}\n", "-quiet", "-validate"),
		2, "error[unresolved]: unresolved reference: Nope::Missing")
}

// TestConvertAndCheckAreSeparateRuns checks that a check asked for alongside a
// conversion is reported as a misuse, rather than the conversion silently
// answering nothing about the model.
func TestConvertAndCheckAreSeparateRuns(t *testing.T) {
	binary := buildCLI(t)

	got := check(t, binary, checkModel, "-convert", "ttl", "-validate")
	wantReport(t, got, 2, "-convert writes the model out")
	if strings.Contains(got.stdout, "@prefix") {
		t.Errorf("the model was converted anyway:\n%s", got.output())
	}
}

// TestSatisfyCanBeTurnedOff checks that the off spelling of a flag declared
// boolean asks for no satisfaction check, rather than for an element named
// "false", so -satisfy=$on works in a script.
func TestSatisfyCanBeTurnedOff(t *testing.T) {
	binary := buildCLI(t)

	got := check(t, binary, checkModel, "-satisfy=false", "-constraint", "Rover::MassBudget")
	wantReport(t, got, 0, "✓ Constraint Rover::MassBudget passed")
	if strings.Contains(got.output(), "satisfy touchdown") {
		t.Errorf("-satisfy=false checked satisfaction anyway:\n%s", got.output())
	}

	// With nothing else asked for, that leaves no check to make, which is reported
	// rather than leaving the script at a prompt it cannot answer.
	wantReport(t, check(t, binary, checkModel, "-satisfy=false"), 2, "no check was named")
}

// TestValidateCanBeTurnedOff checks that -validate=false asks for no check, as
// -satisfy=false does: it withdraws a bare -validate written before it, leaves
// an object named beside it, and alone reports that no check was named.
func TestValidateCanBeTurnedOff(t *testing.T) {
	binary := buildCLI(t)

	wantReport(t, check(t, binary, validateModel, "-validate=false"), 2, "no check was named")
	wantReport(t, check(t, binary, validateModel, "-validate", "-validate=false"), 2, "no check was named")

	got := check(t, binary, validateModel, "-validate=false", "-instantiate", "Fleet::car", "-validate=car")
	wantReport(t, got, 1, "✗ Fleet::car is not valid: 3 of 4 assertions fail")
	if strings.Contains(got.output(), "no errors") {
		t.Errorf("-validate=false reported the model's diagnostics anyway:\n%s", got.output())
	}
	got = check(t, binary, validateModel, "-validate", "-validate=false", "-instantiate", "Fleet::car", "-validate=car")
	wantReport(t, got, 1, "✗ Fleet::car is not valid")
	if strings.Contains(got.output(), "no errors") {
		t.Errorf("-validate=false left the bare -validate before it standing:\n%s", got.output())
	}
}

// TestCheckAgainstInstantiatedObject checks that -instantiate makes a following
// verdict be about that object, which is the only way a part's own constraint
// reaches concrete feature values.
func TestCheckAgainstInstantiatedObject(t *testing.T) {
	binary := buildCLI(t)

	wantReport(t, check(t, binary, checkModel, "-instantiate", "Rover::pack", "-constraint", "Rover::pack::notOvercharged"),
		0, "✓ Created instance of Rover::pack",
		"✓ Constraint Rover::pack::notOvercharged passed (on Rover::pack ID: 1)")

	wantReport(t, check(t, binary, checkModel, "-instantiate", "Rover::nosuch", "-constraint", "Rover::MassBudget"),
		2, "unresolved reference: Rover::nosuch")
}

// TestCheckReportsVerdictsOnStdout checks that a verdict is a result on stdout,
// while a check that could not be made is reported on stderr like any other
// failure to run.
func TestCheckReportsVerdictsOnStdout(t *testing.T) {
	binary := buildCLI(t)

	failed := check(t, binary, checkModel, "-constraint", "Rover::TooHeavy")
	if !strings.Contains(failed.stdout, "✗ Constraint Rover::TooHeavy failed") {
		t.Errorf("a verdict was not reported on stdout:\n%s", failed.output())
	}

	unresolved := check(t, binary, checkModel, "-constraint", "nosuch")
	if !strings.Contains(unresolved.stderr, "unresolved reference: nosuch") {
		t.Errorf("an unmade check was not reported on stderr:\n%s", unresolved.output())
	}
}

// TestCheckWithoutModelFile checks that a check asked for with nothing to check
// exits 2 rather than waiting at a prompt a build step cannot answer.
func TestCheckWithoutModelFile(t *testing.T) {
	binary := buildCLI(t)
	cmd := exec.Command(binary, "-constraint", "Rover::MassBudget")
	cmd.Stdin = strings.NewReader("")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Fatalf("exit = %v, want status 2\n%s", err, out)
	}
	if !strings.Contains(string(out), "no model to check") {
		t.Errorf("report does not say a model is needed:\n%s", out)
	}
}

// TestCheckFlagsAreOptional checks that the modes that existed before checking
// was added are unchanged: a bare expression still evaluates and succeeds.
func TestCheckFlagsAreOptional(t *testing.T) {
	binary := buildCLI(t)
	out, err := exec.Command(binary, "-e", "5 + 3").CombinedOutput()
	if err != nil {
		t.Fatalf("-e: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "8") {
		t.Errorf("-e did not evaluate:\n%s", out)
	}
}

// TestCheckReportsDiagramLayoutFindings checks that a check reports the
// DiagramLayout findings the way a build step reads them: a misplaced
// annotation is a warning that leaves the model checkable, an ill-formed one an
// error that stops the check.
func TestCheckReportsDiagramLayoutFindings(t *testing.T) {
	binary := buildCLI(t)

	const warns = `package W {
    private import DiagramLayout::*;
    part def Pump {
        @Route { points = (0, 0, 10, 10); }
    }
}
`
	wantReport(t, check(t, binary, warns, "-validate"), 0,
		"model.sysml:4:9: warning[diagram-layout-unplaced]: Route steers part def W::Pump, which no rendering draws as an edge",
		"no errors")

	const errs = `package E {
    private import DiagramLayout::*;
    part def Pump {
        @Canvas { width = 400; }
    }
    part def Loop {
        part pump : Pump;
        part tank : Pump;
        connection supply connect pump to tank {
            @Route { points = (0, 0, 10); }
        }
    }
}
`
	wantReport(t, check(t, binary, errs, "-validate"), 2,
		"model.sysml:4:9: error[diagram-layout-canvas]: Canvas annotates part def E::Pump, which is no view; a Canvas belongs in the body of the view it sizes",
		"model.sysml:10:38: error[diagram-layout-value]: connection E::Loop::supply: Route binds 3 values to points; waypoints are x, y pairs, so the count must be even")
}

// checkFiles runs the binary on several files written to one temporary
// directory, so a check can be exercised over a model and its rule files.
func checkFiles(t *testing.T, binary string, files map[string]string, args ...string) runOutcome {
	t.Helper()
	dir := t.TempDir()
	var paths []string
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	cmd := exec.Command(binary, append(args, paths...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	result := runOutcome{stdout: stdout.String(), stderr: stderr.String()}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		result.status = exit.ExitCode()
	default:
		t.Fatalf("%v: %v\n%s", args, err, result.output())
	}
	return result
}

const selfCheckRuleModel = `package M {
	part def Documented { doc /* stated */ }
	part def Bare;
	port def PortDef;
	part def Host {
		in port directed : PortDef;
		port undirected;
	}
}
`

const selfCheckRuleFile = `package Acme {
	package ModelingRules {
		private import SequenceFunctions::*;
		constraint def partDefinitionHasDocumentation {
			in pd : SysML::PartDefinition;
			not pd.documentation->isEmpty();
		}
		constraint def portUsageDeclaresDirection {
			in p : SysML::PortUsage;
			not p.direction->isEmpty();
		}
	}
}
`

func TestSelfCheckPackageFlagAppliesRulePackages(t *testing.T) {
	binary := buildCLI(t)

	violated := checkFiles(t, binary, map[string]string{
		"model.sysml": selfCheckRuleModel,
		"rules.sysml": selfCheckRuleFile,
	}, "-self-check-package", "Acme::ModelingRules")
	wantReport(t, violated, 1,
		"Acme::ModelingRules::partDefinitionHasDocumentation fails for M::Bare",
		"Acme::ModelingRules::portUsageDeclaresDirection fails for M::Host::undirected",
		"Self-model check: ")

	passing := checkFiles(t, binary, map[string]string{
		"model.sysml": `package M {
			part def P { doc /* stated */ }
			port def PD;
			part def H { doc /* stated */ in port p : PD; }
		}`,
		"rules.sysml": selfCheckRuleFile,
	}, "-self-check-package", "Acme::ModelingRules")
	wantReport(t, passing, 0, ", 0 violations,")

	// The flag implies -self-check, so the summary is reported without it.
	implied := checkFiles(t, binary, map[string]string{
		"model.sysml": `package M { part def P { doc /* stated */ } }`,
		"rules.sysml": selfCheckRuleFile,
	}, "-self-check-package", "Acme::ModelingRules")
	wantReport(t, implied, 0, "Self-model check: ")

	// A name with quoted segments resolves the way the notation reads it.
	quoted := checkFiles(t, binary, map[string]string{
		"model.sysml": `package M { part def P { doc /* stated */ } }`,
		"rules.sysml": `package Acme {
			package 'Modeling Rules' {
				private import SequenceFunctions::*;
				constraint def documented {
					in pd : SysML::PartDefinition;
					not pd.documentation->isEmpty();
				}
			}
		}`,
	}, "-self-check-package", "Acme::'Modeling Rules'")
	wantReport(t, quoted, 0, ", 0 violations,")
}

func TestSelfCheckPackageFlagReportsWhatCannotApply(t *testing.T) {
	binary := buildCLI(t)

	// The division evaluates cleanly but fails at runtime, so the verdict is an
	// evaluation error beside a summary that counts nothing failed.
	evalError := checkFiles(t, binary, map[string]string{
		"model.sysml": `package M { part def P; }`,
		"rules.sysml": `package Acme {
			package Rules {
				private import SequenceFunctions::*;
				constraint def divideByZero {
					in pd : SysML::PartDefinition;
					pd.name->size() / 0 > 0;
				}
			}
		}`,
	}, "-self-check-package", "Acme::Rules")
	wantReport(t, evalError, 2,
		"error: could not be evaluated: constraint Acme::Rules::divideByZero",
		"Self-model check: ")

	unknown := checkFiles(t, binary, map[string]string{
		"model.sysml": `package M { part def P; }`,
	}, "-self-check-package", "Acme::Nope")
	wantReport(t, unknown, 2, "Acme::Nope names no package")
	rejectReport(t, unknown, "Self-model check:")

	empty := checkFiles(t, binary, map[string]string{
		"model.sysml": `package M { part def P; }`,
	}, "-self-check-package", "")
	if empty.status != 2 || !strings.Contains(empty.output(), "-self-check-package needs a package name") {
		t.Errorf("empty -self-check-package status = %d:\n%s", empty.status, empty.output())
	}

	skipped := checkFiles(t, binary, map[string]string{
		"model.sysml": `package M { part def P; }`,
		"rules.sysml": `package Acme {
			package Rules {
				private import ScalarValues::*;
				constraint def integerRule {
					in x : ScalarValues::Integer;
					true;
				}
			}
		}`,
	}, "-self-check-package", "Acme::Rules")
	if skipped.status != 0 || !strings.Contains(skipped.stderr, "Acme::Rules::integerRule is skipped") {
		t.Errorf("non-metaclass rule status = %d, want 0 with a warning:\n%s", skipped.status, skipped.output())
	}

	two := checkFiles(t, binary, map[string]string{
		"model.sysml":   `package M { part def P { doc /* stated */ } }`,
		"rules_a.sysml": selfCheckRuleFile,
		"rules_b.sysml": `package Beta {
			constraint def anything {
				in pd : SysML::PartDefinition;
				true;
			}
		}`,
	}, "-self-check-package", "Acme::ModelingRules", "-self-check-package", "Beta")
	wantReport(t, two, 0, ", 0 violations,")

	jsonReport := checkFiles(t, binary, map[string]string{
		"model.sysml": `package M { part def P { doc /* stated */ } }`,
		"rules.sysml": selfCheckRuleFile,
	}, "-self-check-package", "Acme::ModelingRules", "-json")
	if jsonReport.status != 0 || !json.Valid([]byte(jsonReport.stdout)) ||
		!strings.Contains(jsonReport.stdout, "Self-model check: ") {
		t.Errorf("JSON report status=%d is invalid or missing its summary:\n%s", jsonReport.status, jsonReport.output())
	}
}

// boundModel reads `in` parameters in its conditions, so a check of either
// element needs arguments for them.
const boundModel = `package Bound {
    private import ScalarValues::*;
    part def Thing { attribute v : Integer = 2; }
    part t : Thing;
    requirement def Under {
        subject s : Thing;
        in limit : Integer;
        in slack : Integer = 0;
        require constraint { s.v + slack < limit }
    }
    constraint def Between {
        in low : Integer;
        in high : Integer = 10;
        low < high
    }
}
`

// TestCheckArguments checks that -constraint and -requirement take arguments for
// the element's in parameters and an object as its subject, as -analysis does.
func TestCheckArguments(t *testing.T) {
	binary := buildCLI(t)

	wantReport(t, check(t, binary, boundModel, "-instantiate", "Bound::t",
		"-constraint", "Bound::Between(3)", "-requirement", "Bound::Under(limit = 5) Bound::t"),
		0, "✓ Constraint Bound::Between(3) passed", "✓ Requirement Bound::Under(limit = 5) satisfied")

	wantReport(t, check(t, binary, boundModel, "-instantiate", "Bound::t", "-requirement", "Bound::Under(5, 4) Bound::t"),
		1, "✗ Requirement Bound::Under(5, 4) failed")

	wantReport(t, check(t, binary, boundModel, "-instantiate", "Bound::t", "-requirement", "Bound::Under(limit = 5, bound = 1) Bound::t"),
		2, "bound")

	wantReport(t, check(t, binary, boundModel, "-constraint", "Bound::Between(3"),
		2, "not closed")
}

// subsettingModel gathers objects of two subsetting usages, `small` and the two
// `smalls`, into the `subsystem` collection, each violating the assertion.
const subsettingModel = `
package Fleet {
    part def Component {
        attribute v default = 1.0;
        assert constraint ok { v < 10.0 }
    }
    part def Assembly {
        part subsystem : Component[*];
        part small : Component :> subsystem {
            attribute :>> v = 99.0;
        }
        part smalls : Component[2] :> subsystem {
            attribute :>> v = 50.0;
        }
    }
    part assembly : Assembly;
}
`

// TestValidateLabelsASubsettingObjectByItsDeclaration checks -validate names an
// object a subsetting usage materializes by that usage, in the text and the JSON
// report alike, never by its position in the collection it subsets.
func TestValidateLabelsASubsettingObjectByItsDeclaration(t *testing.T) {
	binary := buildCLI(t)

	got := check(t, binary, subsettingModel, "-instantiate", "Fleet::assembly", "-validate=assembly")
	wantReport(t, got, 1,
		"✗ assert constraint ok fails (on Fleet::assembly.small ID: 2)",
		"✗ assert constraint ok fails (on Fleet::assembly.smalls[1] ID: 3)",
		"✗ assert constraint ok fails (on Fleet::assembly.smalls[2] ID: 4)",
		"✗ Fleet::assembly is not valid: 3 of 3 assertions fail")
	if strings.Contains(got.output(), "subsystem[") {
		t.Errorf("report labels an object by the collection it subsets:\n%s", got.output())
	}

	got = check(t, binary, subsettingModel, "-instantiate", "Fleet::assembly", "-validate=assembly", "-json")
	if got.status != 1 {
		t.Fatalf("exit status = %d, want 1\n%s", got.status, got.output())
	}
	var report struct {
		Checks []struct {
			Subject string `json:"subject"`
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &report); err != nil {
		t.Fatalf("stdout is not the reported JSON: %v\n%s", err, got.stdout)
	}
	var subjects []string
	for _, c := range report.Checks {
		subjects = append(subjects, c.Subject)
	}
	want := []string{
		"assert constraint ok on Fleet::assembly.small",
		"assert constraint ok on Fleet::assembly.smalls[1]",
		"assert constraint ok on Fleet::assembly.smalls[2]",
		"Fleet::assembly",
	}
	if strings.Join(subjects, " ") != strings.Join(want, " ") {
		t.Errorf("JSON subjects = %q, want %q", subjects, want)
	}
}
