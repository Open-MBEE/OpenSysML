package main

import (
	"fmt"
	"testing"
)

// TestActionReadsValuesWrittenApartBelowAsTheRuntimeDoes checks that -action reads a feature of one value
// above two written apart as the Go API does: the feature and the one between report both, the lowest reads.
func TestActionReadsValuesWrittenApartBelowAsTheRuntimeDoes(t *testing.T) {
	binary := buildCLI(t)
	const model = `package Nested {
    part def Node;
    part def Holder { part o : Node; part p : Node; part z : Node; part w : Node [0..1] default z; part m : Node [0..1] :> w; part v : Node [0..1] :> m; }
    part h : Holder;
    action def Read { in s : Holder; out r : Node [*]; out ro : Node [*];
        first start;
        then assign s.m := s.p; then assign s.v := s.o; then assign r := s.%s; then assign ro := s.o;
        then done;
    }
    action read : Read { in s = h; }
}
`
	for _, name := range []string{"w", "m"} {
		got := check(t, binary, fmt.Sprintf(model, name), "-action", "Nested::read")
		wantReport(t, got, 2, "feature value h."+name+": multiplicity violation: m holds p, v holds o")
	}
	got := check(t, binary, fmt.Sprintf(model, "v"), "-action", "Nested::read")
	wantReport(t, got, 0, "Action completed", "r = [Instance(ID: 3)]", "ro = [Instance(ID: 3)]")
}

// TestActionNamesValuesWrittenApartBesideALargeCollection checks that -action names two values written apart
// on an object whose large collection was read, without listing that collection.
func TestActionNamesValuesWrittenApartBesideALargeCollection(t *testing.T) {
	binary := buildCLI(t)
	const model = `package Big {
    part def Node;
    part def Box { part o : Node; part p : Node; part many : Node [1000000000]; part w : Node [0..1]; part s : Node [0..1] :> w; }
    part h : Box;
    action read {
        attribute n = SequenceFunctions::size(h.many);
        assign h.w := h.p;
        assign h.s := h.o;
        attribute r = h.w;
    }
}
`
	got := check(t, binary, model, "-action", "Big::read")
	wantReport(t, got, 2, "feature value h.w: multiplicity violation: w holds p, s holds o")
}
