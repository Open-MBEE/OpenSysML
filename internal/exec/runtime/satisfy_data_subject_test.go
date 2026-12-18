package runtime

import (
	"errors"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// dataSubjectModel states satisfactions whose `by` names attributes of a definition's objects.
const dataSubjectModel = `package test {
	private import ScalarValues::*;
	attribute def Mass { attribute kg : Real; }
	requirement def MassLimit { subject mass : Real; require constraint { mass <= 12.0 } }
	requirement light : MassLimit;
	requirement structured { subject m : Mass; require constraint { m.kg <= 12.0 } }
	part def Engine { attribute kg : Real default = 3.0; }
	part def Bus {
		attribute <pk> payloadKg : Real default = 4.0;
		attribute mass : Mass { :>> kg = 11.4; }
		attribute zero : Integer default = 0;
		attribute broken : Real = 1 / zero;
		ref budgetKg : Real = 9.5;
		part engine : Engine;
		satisfy light by broken;
		satisfy light by budgetKg;
		satisfy light by payloadKg;
		satisfy light by engine.kg;
		satisfy structured by mass;
	}
	part nominal : Bus;
	part heavy : Bus { :>> payloadKg = 40.0; part :>> engine { :>> kg = 30.0; } }
	satisfy light by heavy.payloadKg;
	satisfy light by heavy.pk;
}`

// TestSatisfySubjectIsNoObjectForDataValues checks that a `by` denoting data values
// names no object, while a structured attribute is still the object it holds.
func TestSatisfySubjectIsNoObjectForDataValues(t *testing.T) {
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, dataSubjectModel))
	for _, a := range ctx.SatisfyAssertionsIn(idx.DocumentRoot("<test>")) {
		before := len(ctx.LiveRoots())
		inst, err := ctx.SatisfySubject(a)
		if a.Text() == "satisfy light by broken" {
			if !errors.Is(err, errNoSubject) {
				t.Errorf("%s: err = %v, want the failed read", a.Text(), err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", a.Text(), err)
		}
		if structured := a.Text() == "satisfy structured by mass"; (inst != nil) != structured {
			t.Errorf("%s: subject = %v, want an object only for the structured attribute", a.Text(), inst)
		}
		if inst == nil && a.SubjectChain == nil && len(ctx.LiveRoots()) != before {
			t.Errorf("%s: previewing a plain attribute left an object behind", a.Text())
		}
	}
}

// TestValidateObjectChecksDataSubjectsOnTheirHolder checks that validating an object
// judges a satisfaction by one of its attributes against the values that object holds.
func TestValidateObjectChecksDataSubjectsOnTheirHolder(t *testing.T) {
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, dataSubjectModel))
	scopes := []*symbols.Scope{idx.DocumentRoot("<test>")}
	cases := []struct {
		object string
		want   []string
	}{
		{"test::nominal", []string{
			"satisfy light by payloadKg holds", "satisfy light by engine.kg holds", "satisfy structured by mass holds",
			"satisfy light by broken undecided", "satisfy light by budgetKg holds",
		}},
		{"test::heavy", []string{
			"satisfy light by payloadKg violated", "satisfy light by heavy.payloadKg violated",
			"satisfy light by heavy.pk violated", "satisfy light by broken undecided", "satisfy light by budgetKg holds",
			"satisfy light by engine.kg violated", "satisfy structured by mass holds",
		}},
	}
	for _, tc := range cases {
		inst, err := ctx.Instantiate(oneSymbol(t, idx, tc.object))
		if err != nil {
			t.Fatal(err)
		}
		report, err := ctx.ValidateObject(inst, scopes)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, v := range report.Verdicts {
			if v.Kind == AssertionSatisfaction {
				got = append(got, v.Text+" "+v.Status.String())
			}
		}
		slices.Sort(got)
		slices.Sort(tc.want)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: satisfaction verdicts = %q, want %q", tc.object, got, tc.want)
		}
	}
}
