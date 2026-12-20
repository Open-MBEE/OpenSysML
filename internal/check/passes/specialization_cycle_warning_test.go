package passes

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// A feature bound to a feature that subsets it specializes it back through the
// value's result. KerML 7.3.2.3 allows the cycle, so it warns and rejects nothing.
func TestSpecializationCycleThroughBoundValueWarns(t *testing.T) {
	diags := analyzeAll(t, "<t>.sysml", `package SubsettingTest {
		part def MySystem {
			part components [*] = myComponent;
			part myComponent [1] subsets components;
		}
	}`)
	warned := map[string]bool{}
	for _, d := range diags {
		if d.Severity == diag.SeverityError {
			t.Errorf("unexpected error: %s: %s", d.Code, d.Message)
		}
		if d.Code == "specialization-cycle" && d.Severity == diag.SeverityWarning {
			warned[d.Message] = true
		}
	}
	for _, want := range []string{
		"components participates in a specialization cycle",
		"myComponent participates in a specialization cycle",
	} {
		if !warned[want] {
			t.Errorf("missing warning %q in %v", want, diags)
		}
	}
}

// With the bound feature typed, its value implies no specialization and nothing is reported.
func TestTypedBoundFeatureHasNoSpecializationCycle(t *testing.T) {
	diags := analyzeAll(t, "<t>.sysml", `package SubsettingTest {
		part def Component;
		part def MySystem {
			part components : Component [*] = myComponent;
			part myComponent [1] subsets components;
		}
	}`)
	for _, d := range diags {
		if d.Severity == diag.SeverityError || d.Code == "specialization-cycle" {
			t.Errorf("unexpected diagnostic: %s: %s", d.Code, d.Message)
		}
	}
}

// A cycle written out is a warning too, whatever its length.
func TestWrittenSpecializationCycleIsAWarning(t *testing.T) {
	for _, src := range []string{
		"part def A specializes A;",
		"part def A specializes B; part def B specializes A;",
		"part def A :> B; part def B :> C; part def C :> A;",
		"package C { part p4 :> p4; }",
	} {
		found := false
		for _, d := range analyzeAll(t, "<t>.sysml", src) {
			if d.Code != "specialization-cycle" {
				continue
			}
			found = true
			if d.Severity != diag.SeverityWarning {
				t.Errorf("%q: specialization-cycle has severity %v, want a warning", src, d.Severity)
			}
		}
		if !found {
			t.Errorf("%q: no specialization-cycle diagnostic", src)
		}
	}
}
