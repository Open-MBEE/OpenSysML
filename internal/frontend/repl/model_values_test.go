package repl

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

// modelValuesFiles declare formulas read in several contexts, bound and unbound,
// and values that cannot be evaluated.
var modelValuesFiles = []SourceFile{
	{Name: "gearing.sysml", Text: `package Gearing {
    private import ScalarValues::*;
    private import ISQ::*;
    private import SI::*;
    part def Stage {
        attribute teethIn : Integer;
        attribute teethOut : Integer;
        attribute ratio : Real = teethOut / teethIn;
    }
    part def Reduction :> Stage { :>> teethIn = 10; :>> teethOut = 25; }
    alias Geared for Reduction;
    part def Wheel {
        attribute diameter : LengthValue;
        attribute travel : LengthValue = diameter * 3;
    }
    part def Axle {
        part stage : Stage { :>> teethIn = 12; :>> teethOut = 30; }
        part wheels : Wheel[2] { :>> diameter = 2 [m]; }
        attribute overall : Real = stage.ratio * 2;
    }
}
`},
	{Name: "rover.sysml", Text: `package Rover {
    private import ScalarValues::*;
    private import Gearing::*;
    part rover {
        part front : Axle;
        attribute speed : Real = front.overall + 1;
    }
    package Faults {
        part def Divider {
            attribute divisor : Integer;
            attribute share : Real = 10 / divisor;
        }
        part halved : Divider { :>> divisor = 2; }
        part broken : Divider { :>> divisor = 0; }
    }
}
`},
}

func modelValuesSession(t *testing.T) *Session {
	t.Helper()
	s := NewSession()
	if errs := errorDiagnostics(s.SubmitFiles(modelValuesFiles).Diagnostics); len(errs) > 0 {
		t.Fatalf("model did not load: %v", errs)
	}
	return s
}

// TestEvalModelValuesReadsEveryContext checks the whole-model sweep, in declaration
// order across files and nested packages.
func TestEvalModelValuesReadsEveryContext(t *testing.T) {
	s := modelValuesSession(t)
	verdicts := s.EvalModelValues("")
	var lines []string
	unresolved := map[string]string{}
	for _, v := range verdicts {
		lines = append(lines, v.Lines...)
		if v.Status == VerdictUnresolved {
			unresolved[v.Subject] = strings.Join(v.Lines, "\n")
		} else if v.Status != VerdictHolds {
			t.Errorf("%s has status %v", v.Subject, v.Status)
		}
	}
	wantsInOrder(t, strings.Join(lines, "\n"),
		"✓ Gearing::Stage",
		"  Gearing::Stage::ratio = "+runtime.UndeterminedText+": teethOut has no value in the model",
		"✓ Gearing::Reduction",
		"  Gearing::Reduction::teethIn = 10",
		"  Gearing::Reduction::teethOut = 25",
		"  Gearing::Reduction::ratio = 2.5",
		"✓ Gearing::Wheel",
		"  Gearing::Wheel::travel = "+runtime.UndeterminedText,
		"✓ Gearing::Axle",
		"  Gearing::Axle::stage.teethIn = 12",
		"  Gearing::Axle::stage.ratio = 2.5",
		"  Gearing::Axle::wheels.diameter = [2 [m], 2 [m]]",
		"  Gearing::Axle::wheels.travel = [6 [m], 6 [m]]",
		"  Gearing::Axle::overall = 5.0",
		"✓ Rover::rover",
		"  Rover::rover.front.stage.ratio = 2.5",
		"  Rover::rover.front.overall = 5.0",
		"  Rover::rover.speed = 6.0",
		"✓ Rover::Faults::Divider",
		"  Rover::Faults::Divider::share = "+runtime.UndeterminedText,
		"✓ Rover::Faults::halved",
		"  Rover::Faults::halved.share = 5.0",
		"✓ Rover::Faults::broken",
		"  Rover::Faults::broken.divisor = 0",
		"? Rover::Faults::broken.share could not be evaluated",
		"division by zero",
	)
	if len(unresolved) != 1 || !strings.Contains(unresolved["Rover::Faults::broken.share"], "division by zero") {
		t.Errorf("unresolved verdicts = %v, want only the division by zero of Rover::Faults::broken.share", unresolved)
	}
}

// TestEvalModelValuesOfOneElement checks the named sweep and its refusals: a name
// that resolves to nothing and one that states no value.
func TestEvalModelValuesOfOneElement(t *testing.T) {
	s := modelValuesSession(t)
	one := s.EvalModelValues("Gearing::Reduction")
	if len(one) != 1 || one[0].Status != VerdictHolds || one[0].Subject != "Gearing::Reduction" {
		t.Fatalf("Gearing::Reduction = %+v, want one verdict that holds", one)
	}
	want := []NamedValue{
		{Name: "Gearing::Reduction::teethIn", Value: "10"},
		{Name: "Gearing::Reduction::teethOut", Value: "25"},
		{Name: "Gearing::Reduction::ratio", Value: "2.5"},
	}
	if len(one[0].Values) != len(want) {
		t.Fatalf("values = %+v, want %+v", one[0].Values, want)
	}
	for i, v := range want {
		if one[0].Values[i] != v {
			t.Errorf("value %d = %+v, want %+v", i, one[0].Values[i], v)
		}
	}

	// An alias names the context it is declared for, and is no context of its own.
	wants(t, run(t, s, "%eval-all Gearing::Geared"), "✓ Gearing::Reduction", "  Gearing::Reduction::ratio = 2.5")
	if out := run(t, s, "%eval-all"); strings.Contains(out, "Geared") {
		t.Errorf("the sweep read an alias as a context:\n%s", out)
	}

	wants(t, run(t, s, "%eval-all Rover::Faults"),
		"✓ Rover::Faults::Divider", "  Rover::Faults::halved.share = 5.0", "? Rover::Faults::broken.share could not be evaluated")
	if out := run(t, s, "%eval-all Rover::Faults"); strings.Contains(out, "Rover::rover") {
		t.Errorf("the sweep of a package read a context outside it:\n%s", out)
	}

	for name, reason := range map[string]string{
		"Gearing::Nope":           "Gearing::Nope",
		"Gearing::Stage::teethIn": "states no attribute value",
	} {
		got := s.EvalModelValues(name)
		if len(got) != 1 || got[0].Status != VerdictUnresolved || !strings.Contains(strings.Join(got[0].Lines, "\n"), reason) {
			t.Errorf("%s = %+v, want one unresolved verdict naming %q", name, got, reason)
		}
	}
}

// TestEvalModelValuesHoldsNoObjectAfterwards checks that the sweep leaves the
// session as it found it: no object is held, so a later command sees none.
func TestEvalModelValuesHoldsNoObjectAfterwards(t *testing.T) {
	s := modelValuesSession(t)
	before := run(t, s, "%instances")
	s.EvalModelValues("")
	if after := run(t, s, "%instances"); after != before {
		t.Errorf("%%instances changed across the sweep:\nbefore: %s\nafter: %s", before, after)
	}
	first := s.EvalModelValues("Gearing::Axle")
	second := s.EvalModelValues("Gearing::Axle")
	if strings.Join(first[0].Lines, "\n") != strings.Join(second[0].Lines, "\n") {
		t.Errorf("a second sweep answered differently:\n%v\n%v", first[0].Lines, second[0].Lines)
	}
}

// TestEvalExprReadsADefinitionMemberAsTheSweepDoes checks that every value the sweep
// names evaluates, as an expression, to what the sweep printed, failures included.
func TestEvalExprReadsADefinitionMemberAsTheSweepDoes(t *testing.T) {
	s := modelValuesSession(t)
	checked := 0
	for _, v := range s.EvalModelValues("") {
		if v.Status == VerdictUnresolved {
			if _, err := s.EvalExpr(v.Subject); err == nil || !strings.Contains(err.Error(), "division by zero") {
				t.Errorf("%s: err = %v, want the division by zero the sweep reported", v.Subject, err)
			}
			continue
		}
		for _, value := range v.Values {
			lines, err := s.EvalExpr(value.Name)
			if err != nil {
				t.Errorf("%s: %v, the sweep answered %s", value.Name, err, value.Value)
				continue
			}
			if got := strings.Join(lines, "\n"); !strings.Contains(got, "= "+value.Value) {
				t.Errorf("%s evaluates to\n%s\nthe sweep answered %s", value.Name, got, value.Value)
			}
			checked++
		}
	}
	if checked < 20 {
		t.Errorf("only %d values were compared", checked)
	}
	// The same read inside a larger expression answers the same value.
	for expr, want := range map[string]string{
		"Gearing::Reduction::ratio + 1":                          "= 3.5",
		"Gearing::Axle::stage.ratio + Gearing::Reduction::ratio": "= 5.0",
		"Gearing::Stage::ratio + 1":                              "= " + runtime.UndeterminedText,
		"Gearing::Geared::ratio":                                 "= 2.5",
		"Gearing::Geared::ratio + 1":                             "= 3.5",
	} {
		lines, err := s.EvalExpr(expr)
		if err != nil || !strings.Contains(strings.Join(lines, "\n"), want) {
			t.Errorf("%s = %v, %v; want %s", expr, lines, err, want)
		}
	}
}

// TestEvalExprOfAHeldObjectStillAnswersTheObject checks that a context the session
// holds an object of is read from that object, not from one made for the read.
func TestEvalExprOfAHeldObjectStillAnswersTheObject(t *testing.T) {
	s := modelValuesSession(t)
	run(t, s, "%instantiate Rover::Faults::halved")
	lines, err := s.EvalExpr("Rover::Faults::halved::share")
	if err != nil {
		t.Fatal(err)
	}
	wants(t, strings.Join(lines, "\n"), "(on Rover::Faults::halved ID: 1)", "= 5.0")
}

// modelValuesIn loads one package of declarations for a sweep.
func modelValuesIn(t *testing.T, body string) *Session {
	t.Helper()
	s := NewSession()
	text := "package M {\n    private import ScalarValues::*;\n" + body + "\n}\n"
	if errs := errorDiagnostics(s.SubmitFiles([]SourceFile{{Name: "m.sysml", Text: text}}).Diagnostics); len(errs) > 0 {
		t.Fatalf("model did not load: %v", errs)
	}
	return s
}

// stepBudget bounds each run of the session to n evaluation steps.
func stepBudget(t *testing.T, s *Session, n int64) {
	t.Helper()
	budgets := runtime.DefaultBudgets()
	budgets.MaxSteps = n
	if err := s.SetBudgets(budgets); err != nil {
		t.Fatalf("SetBudgets: %v", err)
	}
}

// TestEvalModelValuesReadsStructuredAttributes checks that the attributes of a
// structured attribute are read below it, a failing formula among them.
func TestEvalModelValuesReadsStructuredAttributes(t *testing.T) {
	s := modelValuesIn(t, `
    attribute def Vec { attribute x : Real = 1; attribute bad : Real = x / 0; }
    part def Holder { attribute v : Vec; }`)
	wants(t, run(t, s, "%eval-all"),
		"  M::Holder::v.x = 1",
		"? M::Holder::v.bad could not be evaluated",
		"division by zero")
}

// TestEvalModelValuesAppliesNestedRedefinitions checks that a redefinition written
// as a chain gives the feature it reaches its value in that context alone.
func TestEvalModelValuesAppliesNestedRedefinitions(t *testing.T) {
	s := modelValuesIn(t, `
    part def Wheel {
        attribute diameter : Real;
        attribute travel : Real = diameter * 3;
        attribute share : Real;
    }
    part def Axle { part wheel : Wheel; }
    part def Car { part axle : Axle; }
    part def Bound :> Car { :>> axle.wheel.diameter = 2; }
    part car : Car { :>> axle.wheel.diameter = 3; :>> axle.wheel.share = 1 / 0; }`)
	out := run(t, s, "%eval-all")
	wants(t, out,
		"  M::Car::axle.wheel.travel = <undetermined>",
		"  M::Bound::axle.wheel.diameter = 2",
		"  M::Bound::axle.wheel.travel = 6",
		"  M::car.axle.wheel.diameter = 3",
		"  M::car.axle.wheel.travel = 9",
		"? M::car.axle.wheel.share could not be evaluated")
	for _, absent := range []string{"M::Car::axle.wheel.diameter", "M::Bound::axle.wheel.share", "M::Wheel::diameter"} {
		if strings.Contains(out, absent) {
			t.Errorf("the sweep read %s, which states no value there:\n%s", absent, out)
		}
	}
	wants(t, run(t, s, "%eval M::Bound::axle.wheel.diameter + 1"), "= 3")
}

// TestEvalExprOfAMemberWhoseDefinitionCannotStart checks that a definition whose
// behavior fails to start is reported by the sweep and leaves its members to -e.
func TestEvalExprOfAMemberWhoseDefinitionCannotStart(t *testing.T) {
	s := modelValuesIn(t, `
    part def Spin {
        attribute lit : Integer = 7;
        attribute n : Integer = 0;
        perform action go { loop { assign n := n + 1; } }
    }`)
	stepBudget(t, s, 2000)
	wants(t, run(t, s, "%eval-all"), "? M::Spin could not be evaluated", "step limit exceeded")
	wants(t, run(t, s, "%eval M::Spin::lit"), "= 7")
}

// TestEvalModelValuesEndsAtTheStepBudget checks that a structure too large to read
// within one run's budget ends the sweep of its context with that error, once.
func TestEvalModelValuesEndsAtTheStepBudget(t *testing.T) {
	var body strings.Builder
	body.WriteString("    part def L0 { attribute v : Integer = 1; }\n")
	for i := 1; i <= 8; i++ {
		fmt.Fprintf(&body, "    part def L%d { part a : L%d; part b : L%d; }\n", i, i-1, i-1)
	}
	s := modelValuesIn(t, body.String())
	stepBudget(t, s, 300)
	out := run(t, s, "%eval-all M::L8")
	wants(t, out, "  M::L8::a.a.a.a.a.a.a.a.v = 1", "could not be evaluated", "step limit exceeded")
	if n := strings.Count(out, "step limit exceeded"); n != 1 {
		t.Errorf("the budget was reported %d times, want once:\n%s", n, out)
	}
	if strings.Contains(out, "M::L8::b.b.b.b.b.b.b.b.v") {
		t.Errorf("the sweep read on past its budget:\n%s", out)
	}
}

// TestEvalModelValuesReadsThroughBoundObjects checks that a feature bound to an
// object is read through to that object's values, and that a body or a chain
// superseding the inherited binding is read as the object it makes.
func TestEvalModelValuesReadsThroughBoundObjects(t *testing.T) {
	s := modelValuesIn(t, `
    attribute def Vec { attribute x : Real default = 1; attribute y : Real = 10 / x; }
    attribute unit : Vec;
    part def P { attribute v : Vec = unit; }
    part def Q :> P { attribute :>> v { :>> x = 0; } }
    part def Wheel { attribute d : Real default = 1; attribute inv : Real = 1 / d; }
    part spare : Wheel;
    part def Car { part w : Wheel = spare; }
    part def Rebound :> Car { :>> w.d = 0; }`)
	out := run(t, s, "%eval-all")
	wants(t, out,
		"  M::P::v.y = 10.0",
		"  M::Q::v.x = 0",
		"? M::Q::v.y could not be evaluated",
		"  M::Car::w.d = 1",
		"  M::Rebound::w.d = 0",
		"? M::Rebound::w.'inv' could not be evaluated")
	if strings.Contains(out, "Instance(") {
		t.Errorf("the sweep reported an object as a value:\n%s", out)
	}
	wants(t, run(t, s, "%eval M::P::v.y + 1"), "= 11.0")
	wants(t, run(t, s, "%eval M::Rebound::w.d"), "= 0")
	wants(t, run(t, s, "%eval M::Q::v.y"), "division by zero")
}

// TestEvalModelValuesReadsAcrossBoundCollections checks that a part bound to several
// objects is read across them all, as a chain through it is.
func TestEvalModelValuesReadsAcrossBoundCollections(t *testing.T) {
	s := modelValuesIn(t, `
    part def Wheel { attribute d : Real default = 1; attribute inv : Real = 1 / d; }
    part def Car { part w : Wheel[2] = (new Wheel(), new Wheel(d = 0)); }
    part def Sound { part w : Wheel[2] = (new Wheel(), new Wheel(d = 2)); }`)
	out := run(t, s, "%eval-all")
	wants(t, out,
		"  M::Car::w.d = [1, 0]",
		"? M::Car::w.'inv' could not be evaluated",
		"  M::Sound::w.d = [1, 2]",
		"  M::Sound::w.'inv' = [1.0, 0.5]")
	if strings.Contains(out, "Instance(") {
		t.Errorf("the sweep reported an object as a value:\n%s", out)
	}
	wants(t, run(t, s, "%eval M::Sound::w.'inv'"), "= [1.0, 0.5]")
}
