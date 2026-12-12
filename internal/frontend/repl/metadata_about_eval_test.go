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

// TestEvalMetadataReadsOwnedAboutAnnotations requires `.metadata` and `meta` to read a
// metadata usage an element owns that names it with `about`: it is an owned element
// annotating its owner (KerML 8.3.4.8.15), unlike one written in another element.
func TestEvalMetadataReadsOwnedAboutAnnotations(t *testing.T) {
	s := NewSession()
	submitModel(t, s, `package Owned {
    metadata def Comfort;
    part seat { metadata Comfort about seat; }
    part radio;
    part other { metadata Comfort about radio; }
}`)
	if got := metaOK(t, s, "%eval Owned::seat.metadata"); strings.Count(got, "Instance(") != 1 {
		t.Errorf("seat.metadata = %q, want the owned annotation", got)
	}
	if got := metaOK(t, s, "%eval Owned::seat meta Owned::Comfort"); strings.Count(got, "Instance(") != 1 {
		t.Errorf("seat meta Comfort = %q, want the owned annotation", got)
	}
	if got := metaOK(t, s, "%eval Owned::seat @@ Owned::Comfort"); !strings.Contains(got, "true") {
		t.Errorf("seat @@ Comfort = %q, want true", got)
	}
	if got := metaOK(t, s, "%eval Owned::radio @@ Owned::Comfort"); !strings.Contains(got, "false") {
		t.Errorf("radio @@ Comfort = %q, want false", got)
	}
	if got := metaOK(t, s, "%eval Owned::radio meta Owned::Comfort"); strings.Count(got, "Instance(") != 0 {
		t.Errorf("radio meta Comfort = %q, want no annotation", got)
	}
	if got := metaOK(t, s, "%eval Owned::radio.metadata"); strings.Count(got, "Instance(") != 0 {
		t.Errorf("radio.metadata = %q, want the metaobject alone", got)
	}
}
