package repl

import (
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
