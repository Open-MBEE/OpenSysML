package export_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// The api-json export does not write SatisfyRequirementUsage::satisfyingFeature yet, in either form:
// a plain satisfy, one with `by` and one binding its subject all leave it out (exporter follow-up).
func TestAPIJSONLeavesOutTheSatisfyingFeature(t *testing.T) {
	t.Parallel()
	const source = `package P {
	part def T; requirement def R { subject s : T; }
	part def C { part t : T;
		satisfy requirement plain : R;
		satisfy requirement named : R by t;
		satisfy requirement bound : R { part u : T; bind s = u; }
	}
}
`
	for _, options := range []export.APIJSONOptions{{}, {Interchange: true}} {
		_, elements := interchangeElementsOf(t, source, options)
		satisfies := interchangeTyped(t, elements, "SatisfyRequirementUsage")
		if len(satisfies) != 3 {
			t.Fatalf("interchange=%v: the document holds %d SatisfyRequirementUsage elements, want 3", options.Interchange, len(satisfies))
		}
		for _, satisfy := range satisfies {
			if value, stated := satisfy["satisfyingFeature"]; stated {
				t.Errorf("interchange=%v: %s states satisfyingFeature = %s, want it absent", options.Interchange, satisfy["declaredName"], value)
			}
		}
	}
}
