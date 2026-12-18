package runtime

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// satisfyDataSubjectModel binds a Real subject to data; the satisfy is substituted per case.
const satisfyDataSubjectModel = `package test {
	private import ScalarValues::*;
	requirement def MassLimit { subject mass : Real; require constraint { mass <= 12.0 } }
	requirement light : MassLimit;
	part lidar {
		attribute label : String = "x";
		attribute unset : Real;
		attribute loads : Real[2] = (1.0, 2.0);
		attribute zero : Integer default = 0;
		attribute broken : Real = 1 / zero;
		part optics[2];
		part spares[0..*];
		satisfy light by broken;
	}
	requirement stated { doc /* States no subject. */ }
	%s
}`

// TestRuntimeRobustnessSatisfyDataSubject: a `by` whose data values the subject cannot hold,
// or that denotes several objects, is a typed error naming the cause, never a panic.
func TestRuntimeRobustnessSatisfyDataSubject(t *testing.T) {
	cases := []struct {
		name, satisfy string
		is            error
		text          string
	}{
		{"a value of another type", `satisfy light by lidar.label;`, nil, "type mismatch"},
		{"more values than the subject admits", `satisfy light by lidar.loads;`, nil, "multiplicity violation"},
		{"an attribute holding no value", `satisfy light by lidar.unset;`, ErrNoValue, "lidar.unset"},
		{"several objects", `satisfy light by lidar.optics;`, errNoSubject, "does not denote one object"},
		{"no object of a part", `satisfy stated by lidar.spares;`, errNoSubject, "does not denote one object"},
		{"a value that fails to evaluate", `satisfy light by lidar.broken;`, errNoSubject, "division by zero"},
		{"a plain value that fails to evaluate", ``, errNoSubject, "division by zero"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := fmt.Sprintf(satisfyDataSubjectModel, tc.satisfy)
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
			assertions := ctx.SatisfyAssertionsIn(idx.DocumentRoot("<test>"))
			// The model states `satisfy light by broken;` itself, which the last case checks.
			want := strings.TrimSuffix(tc.satisfy, ";")
			if want == "" {
				want = "satisfy light by broken"
			}
			at := slices.IndexFunc(assertions, func(a *SatisfyAssertion) bool { return a.Text() == want })
			if at < 0 {
				t.Fatalf("no assertion %q", want)
			}
			holds, err := ctx.EvaluateSatisfaction(assertions[at])
			if holds || err == nil || isViolation(err) {
				t.Fatalf("holds = %v, err = %v, want a failure to evaluate", holds, err)
			}
			if tc.is != nil && !errors.Is(err, tc.is) {
				t.Errorf("error = %v, want %v", err, tc.is)
			}
			if !strings.Contains(err.Error(), tc.text) {
				t.Errorf("error = %v, want it to name %q", err, tc.text)
			}
		})
	}
}
