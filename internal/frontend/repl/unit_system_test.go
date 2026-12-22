package repl

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

func TestUnitSystemCommand(t *testing.T) {
	s := NewSession()
	wants(t, run(t, s, "%unit-system"), "unit system: off")
	if got := s.UnitSystem(); got != semantics.UnitSystemNone {
		t.Fatalf("UnitSystem() = %q, want empty", got)
	}

	wants(t, run(t, s, "%unit-system si"), "unit system: si")
	if got := s.UnitSystem(); got != semantics.UnitSystemSI {
		t.Fatalf("UnitSystem() = %q, want si", got)
	}

	wants(t, run(t, s, "%unit-system us-customary"), "unit system: us-customary")
	if got := s.UnitSystem(); got != semantics.UnitSystemUSCustomary {
		t.Fatalf("UnitSystem() = %q, want us-customary", got)
	}

	wants(t, run(t, s, "%unit-system bogus"), `unknown unit system "bogus"`)
	if got := s.UnitSystem(); got != semantics.UnitSystemUSCustomary {
		t.Fatalf("UnitSystem() = %q after invalid %%unit-system, want us-customary still", got)
	}

	wants(t, run(t, s, "%unit-system si off"), "usage: %unit-system [si|us-customary|off]")

	wants(t, run(t, s, "%unit-system off"), "unit system: off")
	if got := s.UnitSystem(); got != semantics.UnitSystemNone {
		t.Fatalf("UnitSystem() = %q after off, want empty", got)
	}

	c := s.Complete("%unit-system ", len("%unit-system "))
	for _, want := range []string{"off", "si", "us-customary"} {
		if !slices.Contains(c.Candidates, want) {
			t.Errorf("Complete(%q) = %v, want %q", "%unit-system ", c.Candidates, want)
		}
	}

	// Reporting setting changes how computed quantities are printed.
	s.Submit("private import SI::*;")
	s.Submit("private import USCustomaryUnits::*;")
	run(t, s, "%unit-system si")
	siLines, err := s.EvalBare("1 [ft] + 1 [ft]")
	if err != nil {
		t.Fatalf("EvalBare under si: %v", err)
	}
	if !strings.Contains(strings.Join(siLines, "\n"), "SI::m") {
		t.Errorf("EvalBare under si = %q, want SI::m", siLines)
	}
	run(t, s, "%unit-system off")
	offLines, err := s.EvalBare("1 [ft] + 1 [ft]")
	if err != nil {
		t.Fatalf("EvalBare under off: %v", err)
	}
	if !strings.Contains(strings.Join(offLines, "\n"), "[ft]") {
		t.Errorf("EvalBare under off = %q, want [ft]", offLines)
	}
}
