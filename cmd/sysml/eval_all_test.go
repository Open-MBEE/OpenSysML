package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// evalAllFiles declare a formula a definition leaves open and a specializing
// definition, a usage and a nested part each bind, across two files.
var evalAllFiles = map[string]string{
	"gearing.sysml": `package Gearing {
    private import ScalarValues::*;
    part def Stage {
        attribute teethIn : Integer;
        attribute teethOut : Integer;
        attribute ratio : Real = teethOut / teethIn;
    }
    part def Reduction :> Stage { :>> teethIn = 10; :>> teethOut = 25; }
    part def Axle {
        part stage : Stage { :>> teethIn = 12; :>> teethOut = 30; }
        part spares : Reduction[2];
        attribute overall : Real = stage.ratio * 2;
    }
}
`,
	"rover.sysml": `package Rover {
    private import ScalarValues::*;
    private import Gearing::*;
    part rover {
        part front : Axle;
        attribute speed : Real = front.overall + 1;
    }
}
`,
}

// evalAllFaults adds a context whose formula divides by a zero it binds.
const evalAllFaults = `package Faults {
    private import ScalarValues::*;
    part def Divider {
        attribute divisor : Integer;
        attribute share : Real = 10 / divisor;
    }
    part halved : Divider { :>> divisor = 2; }
    part broken : Divider { :>> divisor = 0; }
}
`

// TestEvalAllEvaluatesEveryStatedValue checks that an open formula is undetermined on
// its definition, evaluated wherever its inputs are bound, and that the run exits 0.
func TestEvalAllEvaluatesEveryStatedValue(t *testing.T) {
	binary := buildCLI(t)
	out := checkFiles(t, binary, evalAllFiles, "-eval-all")
	wantReport(t, out, 0,
		"✓ Gearing::Stage\n  Gearing::Stage::ratio = <undetermined>: teethOut has no value in the model\n",
		"✓ Gearing::Reduction\n  Gearing::Reduction::teethIn = 10\n  Gearing::Reduction::teethOut = 25\n  Gearing::Reduction::ratio = 2.5\n",
		"  Gearing::Axle::stage.ratio = 2.5\n",
		"  Gearing::Axle::spares.ratio = [2.5, 2.5]\n",
		"  Gearing::Axle::overall = 5.0\n",
		"  Rover::rover.front.stage.ratio = 2.5\n",
		"  Rover::rover.front.overall = 5.0\n",
		"  Rover::rover.speed = 6.0\n")
	if strings.Contains(out.output(), "could not be evaluated") {
		t.Errorf("an open input was reported as a failure:\n%s", out.output())
	}

	// Every expression the report names evaluates to the value beside it.
	for expr, want := range map[string]string{
		"Gearing::Reduction::ratio":       "= 2.5",
		"Gearing::Axle::stage.ratio":      "= 2.5",
		"Gearing::Axle::overall + 1":      "= 6.0",
		"Rover::rover.front.overall":      "= 5.0",
		"Gearing::Stage::ratio":           "= <undetermined>",
		"Gearing::Reduction::ratio * 2.0": "= 5.0",
	} {
		wantReport(t, checkFiles(t, binary, evalAllFiles, "-e", expr), 0, want)
	}
}

// TestEvalAllFailsOnAValueThatCannotBeEvaluated checks that a division by zero is
// a failure of its own value — exit 2, named — beside the values that evaluated.
func TestEvalAllFailsOnAValueThatCannotBeEvaluated(t *testing.T) {
	binary := buildCLI(t)
	out := check(t, binary, evalAllFaults, "-eval-all")
	wantReport(t, out, 2,
		"  Faults::Divider::share = <undetermined>: divisor has no value in the model",
		"  Faults::halved.share = 5.0",
		"  Faults::broken.divisor = 0",
		"? Faults::broken.share could not be evaluated",
		"division by zero")

	wantReport(t, check(t, binary, evalAllFaults, "-eval-all=Faults::halved"), 0,
		"✓ Faults::halved", "  Faults::halved.share = 5.0")
	if named := check(t, binary, evalAllFaults, "-eval-all=Faults::halved"); strings.Contains(named.output(), "broken") {
		t.Errorf("-eval-all=<name> read another context:\n%s", named.output())
	}
	wantReport(t, check(t, binary, evalAllFaults, "-eval-all=Faults::Nope"), 2, "Faults::Nope")
	wantReport(t, check(t, binary, evalAllFaults, "-eval-all", "-e", "Faults::broken.share"), 2,
		"evaluation failed", "division by zero")
}

// TestEvalAllFailsOnAFormulaOnlyOneBoundObjectHolds checks that a part bound to
// objects of different types is read by each type: a formula only the subtype's
// object holds, failing there, fails the sweep.
func TestEvalAllFailsOnAFormulaOnlyOneBoundObjectHolds(t *testing.T) {
	binary := buildCLI(t)
	const mixed = `package Mixed {
    private import ScalarValues::*;
    part def Wheel { attribute d : Real default = 1; }
    part def Geared :> Wheel { attribute inv : Real = 1 / d; }
    part def Car { part w : Wheel[2] = (new Wheel(), new Geared(d = 0)); }
    part def Cart { part w : Wheel[2] = (new Wheel(), new Geared(d = 4)); }
}
`
	wantReport(t, check(t, binary, mixed, "-eval-all=Mixed::Car"), 2,
		"  Mixed::Car::w.d = [1, 0]",
		"? Mixed::Car::w.'inv' could not be evaluated",
		"division by zero")
	wantReport(t, check(t, binary, mixed, "-eval-all=Mixed::Cart"), 0,
		"✓ Mixed::Cart", "  Mixed::Cart::w.d = [1, 4]", "  Mixed::Cart::w.'inv' = 0.25")
}

// TestEvalAllFailsOnOtherEvaluationErrors checks the failures a formula can hide
// until it is evaluated: quantities that cannot be added and a cyclic dependency.
func TestEvalAllFailsOnOtherEvaluationErrors(t *testing.T) {
	binary := buildCLI(t)
	out := check(t, binary, `package Tanks {
    private import ScalarValues::*;
    private import ISQ::*;
    private import SI::*;
    part def Tank {
        attribute len : LengthValue = 2 [m];
        attribute dur : DurationValue = 3 [s];
        attribute mixed = len + dur;
        attribute a : Real = b + 1;
        attribute b : Real = a + 1;
        attribute speed = len / dur;
    }
}
`, "-eval-all")
	wantReport(t, out, 2,
		"  Tanks::Tank::len = 2 [m]",
		"  Tanks::Tank::speed = 2/3 [SI::'m/s']",
		"? Tanks::Tank::mixed could not be evaluated",
		"incommensurable units",
		"? Tanks::Tank::a could not be evaluated",
		"? Tanks::Tank::b could not be evaluated",
		"cyclic feature value dependency")
}

// TestEvalAllMakesNoCheckOfAModelThatDoesNotAnalyse checks that a broken reference
// is the load's diagnostic and exit 2, with no value reported.
func TestEvalAllMakesNoCheckOfAModelThatDoesNotAnalyse(t *testing.T) {
	binary := buildCLI(t)
	out := check(t, binary, `package Broken {
    private import ScalarValues::*;
    part def X { attribute v : Real = nowhere + 1; attribute w : Real = 1.0; }
}
`, "-eval-all")
	wantReport(t, out, 2, "error[unresolved]", "nowhere", "did not analyse cleanly; no check was made")
	if strings.Contains(out.output(), "Broken::X::w") {
		t.Errorf("a value was reported for a model that did not analyse:\n%s", out.output())
	}
}

// TestEvalAllReportsJSON checks the machine report: a check per context holding its
// values by name, an unresolved check per value that failed, and the run's status.
func TestEvalAllReportsJSON(t *testing.T) {
	binary := buildCLI(t)
	type report struct {
		Status string `json:"status"`
		Exit   int    `json:"exit"`
		Checks []struct {
			Subject string `json:"subject"`
			Status  string `json:"status"`
			Values  []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"values"`
		} `json:"checks"`
	}
	read := func(model string, status int) report {
		t.Helper()
		out := check(t, binary, model, "-eval-all", "-json")
		if out.status != status {
			t.Fatalf("exit status = %d, want %d\n%s", out.status, status, out.output())
		}
		var got report
		if err := json.Unmarshal([]byte(out.stdout), &got); err != nil {
			t.Fatalf("report is not JSON: %v\n%s", err, out.stdout)
		}
		return got
	}

	held := read(evalAllFiles["gearing.sysml"], 0)
	if held.Status != "holds" || held.Exit != 0 {
		t.Errorf("status = %q, exit = %d; want holds, 0", held.Status, held.Exit)
	}
	values := map[string]string{}
	for _, c := range held.Checks {
		if c.Status != "holds" {
			t.Errorf("check %s has status %q", c.Subject, c.Status)
		}
		for _, v := range c.Values {
			values[v.Name] = v.Value
		}
	}
	for name, want := range map[string]string{
		"Gearing::Stage::ratio":     "<undetermined>: teethOut has no value in the model",
		"Gearing::Reduction::ratio": "2.5",
		"Gearing::Axle::overall":    "5.0",
	} {
		if values[name] != want {
			t.Errorf("value of %s = %q, want %q", name, values[name], want)
		}
	}

	failed := read(evalAllFaults, 2)
	if failed.Status != "unresolved" || failed.Exit != 2 {
		t.Errorf("status = %q, exit = %d; want unresolved, 2", failed.Status, failed.Exit)
	}
	var unresolved []string
	for _, c := range failed.Checks {
		if c.Status == "unresolved" {
			unresolved = append(unresolved, c.Subject)
		}
	}
	if len(unresolved) != 1 || unresolved[0] != "Faults::broken.share" {
		t.Errorf("unresolved checks = %v, want Faults::broken.share alone", unresolved)
	}
}

// TestEvalAllNameWrittenAsAFileIsExplained checks the misuse of a name written
// after the flag rather than joined to it.
func TestEvalAllNameWrittenAsAFileIsExplained(t *testing.T) {
	binary := buildCLI(t)
	wantReport(t, check(t, binary, evalAllFaults, "-eval-all", "Faults::halved"), 2,
		"-eval-all takes a name as -eval-all=Faults::halved")
}

// TestEvalAllLeavesAnInputReadThroughACalcUndetermined checks that a formula passing a calc an
// object with an unbound input is undetermined, as the formula written directly is.
func TestEvalAllLeavesAnInputReadThroughACalcUndetermined(t *testing.T) {
	binary := buildCLI(t)
	out := checkFiles(t, binary, map[string]string{"calcin.sysml": `package CalcIn {
    private import ScalarValues::*;
    part def Stage { attribute dry : Real; attribute wet : Real; }
    calc def Ratio { in stage : Stage; return : Real = stage.wet / stage.dry; }
    part def Rocket {
        part s1 : Stage;
        attribute direct : Real = s1.wet / s1.dry;
        attribute viaCalc : Real = Ratio(s1);
        attribute sum : Real = viaCalc + 1;
    }
    part r : Rocket { :>> s1 { :>> dry = 2.0; :>> wet = 6.0; } }
}
`}, "-eval-all")
	wantReport(t, out, 0,
		"  CalcIn::Rocket::direct = <undetermined>: wet has no value in the model\n",
		"  CalcIn::Rocket::viaCalc = <undetermined>: wet has no value in the model\n",
		"  CalcIn::Rocket::sum = <undetermined>: wet has no value in the model\n",
		"  CalcIn::r.viaCalc = 3.0\n",
		"  CalcIn::r.sum = 4.0\n",
	)
}

// TestEvalAllReadsAUsageSeveralUsagesSubset checks that a package-level part stating no
// multiplicity, which two parts subset, is read through both rather than refused.
func TestEvalAllReadsAUsageSeveralUsagesSubset(t *testing.T) {
	binary := buildCLI(t)
	out := checkFiles(t, binary, map[string]string{"fleet.sysml": `package Fleet {
    private import ScalarValues::*;
    part def Vehicle { attribute wheels : Integer default = 4; }
    part vehicle : Vehicle;
    part car :> vehicle;
    part bike :> vehicle { :>> wheels = 2; }
    attribute once = vehicle.wheels;
    attribute again = vehicle.wheels;
}
`}, "-eval-all")
	wantReport(t, out, 0,
		"✓ Fleet::once\n  Fleet::once = [4, 2]\n",
		"✓ Fleet::again\n  Fleet::again = [4, 2]\n",
		"✓ Fleet::vehicle\n  Fleet::vehicle.wheels = [4, 2]\n",
		"✓ Fleet::car\n  Fleet::car.wheels = 4\n",
	)
}

// TestEvalAllKeepsABoundUsageItsBindingOverAnOptionalSubsetter pins that a usage a binding
// supplies reads the bound object, and that an empty optional subsetter of it is not filled.
func TestEvalAllKeepsABoundUsageItsBindingOverAnOptionalSubsetter(t *testing.T) {
	binary := buildCLI(t)
	out := checkFiles(t, binary, map[string]string{"bound.sysml": `package Bound {
    private import ScalarValues::*;
    part def Vehicle { attribute wheels : Integer default = 4; }
    part spare[0..1] :> vehicle { :>> wheels = 3; }
    part vehicle : Vehicle;
    part bike : Vehicle { :>> wheels = 2; }
    bind vehicle = bike;
    attribute spareWheels = spare.wheels;
}
`}, "-eval-all")
	wantReport(t, out, 0,
		"✓ Bound::vehicle\n  Bound::vehicle.wheels = 2\n",
		"✓ Bound::bike\n  Bound::bike.wheels = 2\n",
		"✓ Bound::spareWheels\n  Bound::spareWheels = []\n",
	)
}
