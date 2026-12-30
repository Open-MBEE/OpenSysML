//go:build !sysml_re && !sysml_novalidateall

package main

import (
	"strings"
	"testing"
)

// validateAllPlant is the model of issue 3110: a definition asserting two limits
// and a usage whose redefined values meet one and break the other.
const validateAllPlant = `package Plant {
    private import ScalarValues::*;
    part def Pipe {
        attribute velocity : Real;
        attribute pressureDrop : Real;
        assert constraint maxVelocity { velocity <= 3.0 }
        assert constraint maxPressureDrop { pressureDrop <= 0.005 }
    }
    part feedwaterPipe : Pipe { :>> velocity = 2.1; :>> pressureDrop = 0.0139; }
}
`

// validateAllSound declares usages every assertion holds on, one of them through a
// nested part, beside one nothing is asserted about.
const validateAllSound = `package Sound {
    private import ScalarValues::*;
    part def Pipe {
        attribute velocity : Real;
        assert constraint maxVelocity { velocity <= 3.0 }
    }
    part steamPipe : Pipe { :>> velocity = 1.0; }
    part def Circuit { part inner : Pipe { :>> velocity = 2.0; } }
    part circuit : Circuit;
    part def Tank;
    part tank : Tank;
}
`

// TestValidateAllSweepsInheritedAssertions checks that -validate-all fails on a false
// inherited assertion while bare -validate still exits 0 on the same model.
func TestValidateAllSweepsInheritedAssertions(t *testing.T) {
	binary := buildCLI(t)
	wantReport(t, check(t, binary, validateAllPlant, "-validate-all"), 1,
		"✓ assert constraint maxVelocity holds (on Plant::feedwaterPipe ID: 1)",
		"✗ assert constraint maxPressureDrop fails (on Plant::feedwaterPipe ID: 1)",
		"  Assertion evaluated to false: pressureDrop <= 0.005",
		"✗ Plant::feedwaterPipe is not valid: 1 of 2 assertions fails")

	bare := check(t, binary, validateAllPlant, "-validate")
	wantReport(t, bare, 0, "no errors")
	if strings.Contains(bare.output(), "maxPressureDrop") {
		t.Errorf("bare -validate evaluated an assertion:\n%s", bare.output())
	}
	// The sweep is the named validation of each usage: the same verdicts, the same exit.
	wantReport(t, check(t, binary, validateAllPlant, "-validate=Plant::feedwaterPipe"), 1,
		"✗ Plant::feedwaterPipe is not valid: 1 of 2 assertions fails")
	wantReport(t, check(t, binary, validateAllPlant, "-validate", "-validate-all"), 1,
		"no errors", "✗ Plant::feedwaterPipe is not valid")
}

// TestValidateAllExitStatus checks the run's exit over usages that hold, fail and
// are undecided, and over a model asserting nothing.
func TestValidateAllExitStatus(t *testing.T) {
	binary := buildCLI(t)
	sound := check(t, binary, validateAllSound, "-validate-all")
	wantReport(t, sound, 0,
		"✓ Sound::steamPipe is valid: its 1 assertion holds",
		"✓ assert constraint maxVelocity holds (on Sound::circuit.inner",
		"✓ Sound::circuit is valid: its 1 assertion holds")
	if strings.Contains(sound.output(), "tank") {
		t.Errorf("a usage nothing is asserted about was reported:\n%s", sound.output())
	}

	open := strings.Replace(validateAllSound, "part tank : Tank;", "part openPipe : Pipe;", 1)
	wantReport(t, check(t, binary, open, "-validate-all"), 2,
		"✓ Sound::steamPipe is valid",
		"? Sound::openPipe is not shown valid: 1 of 1 assertion undecided")

	wantReport(t, check(t, binary, "package E { part def Tank; part tank : Tank; }\n", "-validate-all"), 0,
		"✓ The model states no assertion about a declared usage")
}

// TestValidateAllNamed checks that -validate-all=<name> sweeps one usage or one
// package's, and the refusals of a name it finds nothing under or reads as a file.
func TestValidateAllNamed(t *testing.T) {
	binary := buildCLI(t)
	files := map[string]string{"plant.sysml": validateAllPlant, "sound.sysml": validateAllSound}
	wantReport(t, checkFiles(t, binary, files, "-validate-all"), 1,
		"✗ Plant::feedwaterPipe is not valid", "✓ Sound::steamPipe is valid")

	named := checkFiles(t, binary, files, "-validate-all=Sound")
	wantReport(t, named, 0, "✓ Sound::steamPipe is valid", "✓ Sound::circuit is valid")
	if strings.Contains(named.output(), "feedwaterPipe") {
		t.Errorf("-validate-all=<package> swept another package:\n%s", named.output())
	}
	wantReport(t, checkFiles(t, binary, files, "-validate-all=Sound::steamPipe", "-validate-all=Plant::feedwaterPipe"), 1,
		"✓ Sound::steamPipe is valid", "✗ Plant::feedwaterPipe is not valid")
	wantReport(t, checkFiles(t, binary, files, "-validate-all=Sound::tank"), 2,
		"Sound::tank states no assertion about a declared usage")
	wantReport(t, checkFiles(t, binary, files, "-validate-all=Sound::Nope"), 2, "Sound::Nope")
	wantReport(t, checkFiles(t, binary, files, "-validate-all", "Sound::steamPipe"), 2,
		"-validate-all takes a name as -validate-all=Sound::steamPipe")
}

// TestValidateAllReportsJSON checks that the sweep's verdicts reach the JSON report
// with the run's status and exit.
func TestValidateAllReportsJSON(t *testing.T) {
	binary := buildCLI(t)
	out := check(t, binary, validateAllPlant, "-validate-all", "-json")
	wantReport(t, out, 1,
		`"status": "fails"`, `"exit": 1`,
		`"subject": "assert constraint maxPressureDrop on Plant::feedwaterPipe"`,
		`"subject": "Plant::feedwaterPipe"`)
}

// TestValidateAllOfUnnamedUsages checks that the sweep fails on an unnamed usage's false
// assertion and is undecided over a nested unnamed part it cannot reach.
func TestValidateAllOfUnnamedUsages(t *testing.T) {
	binary := buildCLI(t)
	const pipe = `    private import ScalarValues::*;
    part def Pipe {
        attribute velocity : Real;
        assert constraint maxVelocity { velocity <= 3.0 }
    }
`
	wantReport(t, check(t, binary, "package Plant {\n"+pipe+`    part : Pipe { :>> velocity = 1.0; }
    part : Pipe { :>> velocity = 9.0; }
}
`, "-validate-all"), 1, "✗ assert constraint maxVelocity fails (on Plant::'' ID: 2)")
	wantReport(t, check(t, binary, "package Plant {\n"+pipe+`    part def Box;
    part box : Box { part : Pipe { :>> velocity = 9.0; } }
}
`, "-validate-all"), 2, "Not validated: an unnamed part: no feature of the object holds it")
}

// TestValidateAllOfBoundUsages checks that the sweep validates the objects a usage binds:
// a constructed object breaking the assertion fails the run rather than leaving it undecided.
func TestValidateAllOfBoundUsages(t *testing.T) {
	binary := buildCLI(t)
	wantReport(t, check(t, binary, `package Plant {
    private import ScalarValues::*;
    part def Pipe {
        attribute velocity : Real;
        assert constraint maxVelocity { velocity <= 3.0 }
    }
    part made : Pipe = new Pipe(9.0);
    part good : Pipe { :>> velocity = 1.0; }
    part both : Pipe[2] = (good, made);
}
`, "-validate-all"), 1,
		"✗ assert constraint maxVelocity fails (on Plant::made ID: 1)",
		"✓ assert constraint maxVelocity holds (on Plant::both ID: 2)",
		"✗ assert constraint maxVelocity fails (on Plant::both ID: 1)")
}

// TestValidateAllReusesAReferencedObject checks that the sweep validates a usage an earlier
// one already reached as that object, so a false inequality with it fails.
func TestValidateAllReusesAReferencedObject(t *testing.T) {
	binary := buildCLI(t)
	const model = `package Probe {
    part def Leaf {}
    part def Link { ref part leaf : Leaf; }
    part def View { ref part link : Link; }
    part edge : Link { ref part :>> leaf = endpoint; assert constraint Points { true } }
    part endpoint : Leaf { assert constraint Endpoint { true } }
    part reader : View { ref part :>> link = edge; assert constraint Reads { link.leaf OP endpoint } }
}
`
	wantReport(t, check(t, binary, strings.Replace(model, "OP", "!=", 1), "-validate-all"), 1,
		"✗ assert constraint Reads fails (on Probe::reader")
	wantReport(t, check(t, binary, strings.Replace(model, "OP", "==", 1), "-validate-all"), 0,
		"✓ assert constraint Reads holds (on Probe::reader")
}
