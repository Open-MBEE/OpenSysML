package repl

import (
	"strings"
	"testing"
)

// aboutAnnotatedModel annotates one part inline and from `about` usages in
// other packages, one written before the part and one after, and annotates the
// package itself.
const aboutAnnotatedModel = `package Before {
    metadata Probe::Safety about Probe::seatBelt { level = 7; }
}
package Probe {
    private import ScalarValues::*;
    metadata def Safety { attribute level : Integer = 2; }
    metadata def Legacy;
    part def Vehicle;
    part seatBelt : Vehicle {
        @Safety { level = 3; }
        @Legacy;
    }
}
package About {
    metadata Probe::Safety about Probe::seatBelt { level = 9; }
    metadata Probe::Legacy about Probe;
}`

// TestEvalMetadataLeavesOutAboutAnnotations requires `.metadata` at the prompt to answer
// the annotations an element owns, in textual order, and none stated `about` it from
// another package (KerML 8.3.4.8.15).
func TestEvalMetadataLeavesOutAboutAnnotations(t *testing.T) {
	s := NewSession()
	submitModel(t, s, aboutAnnotatedModel)

	got := metaOK(t, s, "%eval Probe::seatBelt.metadata")
	if strings.Count(got, "Instance(") != 2 {
		t.Errorf("seatBelt.metadata = %q, want the two inline annotations alone", got)
	}
	if got := metaOK(t, s, "%eval Probe::seatBelt.metadata#(1).level"); !strings.Contains(got, "3") {
		t.Errorf("the inline annotation's level = %q, want the bound 3", got)
	}
	if got := metaOK(t, s, "%eval Probe.metadata"); strings.Count(got, "Instance(") != 0 {
		t.Errorf("Probe.metadata = %q, want the metaobject alone", got)
	}
}
