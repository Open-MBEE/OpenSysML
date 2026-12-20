package main

import (
	"os"
	"strings"
	"testing"
)

// TestHDBK1009DemoSatisfiesItsMeasures checks that -satisfy decides every satisfaction of the
// HDBK1009 demo, the measures of performance satisfied by `#tpm` attribute values included.
func TestHDBK1009DemoSatisfiesItsMeasures(t *testing.T) {
	model, err := os.ReadFile("../../examples/hdbk1009-demo/hdbk1009-demo.sysml")
	if err != nil {
		t.Fatal(err)
	}
	got := check(t, buildCLI(t), string(model), "-satisfy")
	wantReport(t, got, 0,
		"✓ satisfy detectionRange by landingSite.lidar.detectionRangeKm holds\n",
		"✓ satisfy instrumentMass by landingSite.lidar.massKg holds\n",
	)
	for _, refused := range []string{"could not be evaluated", "not covered"} {
		if strings.Contains(got.output(), refused) {
			t.Errorf("-satisfy left an assertion undecided (%q):\n%s", refused, got.output())
		}
	}
}
