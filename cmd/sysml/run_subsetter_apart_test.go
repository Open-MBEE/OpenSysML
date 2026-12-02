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
	wantReport(t, got, 0, "Action completed", "r = [Instance(ID: 4)]", "ro = [Instance(ID: 4)]")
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
        attribute r = SequenceFunctions::size(h.w);
    }
}
`
	got := check(t, binary, model, "-action", "Big::read")
	wantReport(t, got, 2, "feature value h.w: multiplicity violation: w holds p, s holds o")
}

// An action reading a large required collection through a parameter does not list its members.
func TestActionReadsALargeCollectionThroughAParameter(t *testing.T) {
	binary := buildCLI(t)
	const model = `package Lm {
    private import ScalarValues::*; private import SequenceFunctions::*;
    part def Node;
    part def Box { part o : Node; part p : Node; part many : Node [1000000000]; part w : Node [0..1]; part s : Node [0..1] :> w; }
    part h : Box;
    action def Wr { in b : Box; out n : Integer [*]; out k : Node [*]; out r : Node [*];
        first start;
        then assign %s; then assign b.w := b.p; then assign b.s := b.o; then assign r := b.w;
        then done;
    }
    action wr : Wr { in b = h; }
}
`
	for _, read := range []string{"n := size(b.many)", "n := b.many->size()", "n := if isEmpty(b.many) ? 0 else 1"} {
		got := check(t, binary, fmt.Sprintf(model, read), "-action", "Lm::wr")
		wantReport(t, got, 2, "feature value h.w: multiplicity violation: w holds p, s holds o")
	}
	// Every member is a value of k, which the element budget refuses as it does read from h.
	for _, read := range []string{"k := b.many", "k := h.many"} {
		got := check(t, binary, fmt.Sprintf(model, read), "-action", "Lm::wr")
		wantReport(t, got, 2, `reading all 1000000000 values of feature "many": collection element limit exceeded`)
	}
}

// Two attributes subsetting a single-valued one and naming attributes of different values are reported as
// two stating those values are; naming one the model leaves unset, they are not.
func TestEvalReportsDataSubsettersNamingAttributesOfDifferentValues(t *testing.T) {
	binary := buildCLI(t)
	const model = `package D {
    private import ScalarValues::*;
    part def Box { attribute a : Integer = 3; attribute c : Integer%s; attribute w : Integer; %s }
    part h : Box;
}
`
	const apart = "multiplicity violation: u states a value other than the one v gives w, which holds at most one"
	for _, subsetters := range []string{
		"attribute v : Integer :> w = a; attribute u : Integer :> w = c;",
		"attribute v : Integer :> w; attribute u : Integer :> w; bind v = a; bind u = c;",
		"ref attribute v : Integer :> w; ref attribute u : Integer :> w; bind v = a; bind u = c;",
	} {
		wantReport(t, check(t, binary, fmt.Sprintf(model, " = 4", subsetters), "-e", "D::h.w"), 2, apart)
		wantReport(t, check(t, binary, fmt.Sprintf(model, " = 3", subsetters), "-e", "D::h.w"), 0, "= 3")
		wantReport(t, check(t, binary, fmt.Sprintf(model, "", subsetters), "-e", "D::h.w"), 0, "= 3")
	}
	direct := fmt.Sprintf(model, "", "attribute v : Integer :> w = 3; attribute u : Integer :> w = 4;")
	wantReport(t, check(t, binary, direct, "-e", "D::h.w"), 2, apart)
}

// Two parts subsetting a single-valued one and naming different declared parts are reported, stated or bound.
func TestEvalReportsPartSubsettersNamingDifferentParts(t *testing.T) {
	binary := buildCLI(t)
	const model = `package P {
    part def Node;
    part def Box { part p : Node; part q : Node; part w : Node [1]; %s }
    part h : Box;
}
`
	for _, tc := range [][2]string{
		{"part v : Node :> w = p; part u : Node :> w = q;", "u states a value other than the one v gives w"},
		{"part u : Node :> w = q; part v : Node :> w = p;", "v states a value other than the one u gives w"},
		{"part v : Node :> w; part u : Node :> w; bind v = p; bind u = q;", "u states a value other than the one v gives w"},
		{"part u : Node :> w; part v : Node :> w; bind v = p; bind u = q;", "v states a value other than the one u gives w"},
	} {
		for _, read := range []string{"w", "v", "u"} {
			wantReport(t, check(t, binary, fmt.Sprintf(model, tc[0]), "-e", "P::h."+read), 2, "multiplicity violation: "+tc[1]+", which holds at most one")
		}
	}
}
