package repl

import (
	"runtime"
	"strings"
	"testing"
)

// A collection naming a feature with no value reads as undetermined, and so does a required subsetter below it,
// as open as the collection; one naming its optional subsetter is a cycle on both. Either read order.
func TestEvalReadsASubsettedCollectionWithAnUnsetElement(t *testing.T) {
	cases := []struct{ name, body, subsetter, pool, sub string }{
		{"required subsetter", "attribute vals : Integer [*] = (1, k); attribute pick : Integer [1] :> vals;", "pick",
			"<undetermined>: k has no value in the model", "<undetermined>: b.pick has no value in the model"},
		{"named optional subsetter", "attribute vals : Integer [*] = (s, k); attribute s : Integer [0..1] :> vals;", "s",
			"cyclic feature value dependency: b.vals", "cyclic feature value dependency: b.vals"},
	}
	for _, tc := range cases {
		for _, order := range [][]string{{"vals", tc.subsetter}, {tc.subsetter, "vals"}} {
			s := NewSession()
			submitModel(t, s, "package P { private import ScalarValues::*; part def Holder { attribute k : Integer; "+tc.body+" } part b : Holder; }")
			for _, name := range order {
				want := tc.sub
				if name == "vals" {
					want = tc.pool
				}
				lines, err := s.EvalExpr("P::b." + name)
				got := strings.Join(lines, "\n")
				if err != nil {
					got = err.Error()
				}
				if !strings.Contains(got, want) {
					t.Errorf("%s, read order %v: %%eval P::b.%s = %q, want %q", tc.name, order, name, got, want)
				}
			}
		}
	}
}

// Counting a large required collection read off a usage lists none of its members, and neither does binding it
// to a feature holding one value, which is refused by its count.
func TestEvalCountsALargeRequiredCollectionWithoutListingIt(t *testing.T) {
	const refused = "multiplicity violation: 1000000000 value(s) bound to a feature with multiplicity upper bound 1"
	for _, tc := range [][2]string{{"", "1000000000"}, {"ref part src : Node [1]; bind many = src;", refused},
		{"ref src [1]; bind src = many;", refused}} {
		s := NewSession()
		submitModel(t, s, "package P { private import SequenceFunctions::*; part def Node; part def Box { part many : Node [1000000000]; "+
			tc[0]+" } part b : Box; }")
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		lines, err := s.EvalExpr("size(P::b.many)")
		runtime.ReadMemStats(&after)
		got := strings.Join(lines, "\n")
		if err != nil {
			got = err.Error()
		}
		if !strings.Contains(got, tc[1]) {
			t.Errorf("%q: size(P::b.many) = %q, want %q", tc[0], got, tc[1])
		}
		if grown := after.TotalAlloc - before.TotalAlloc; grown > 64<<20 {
			t.Errorf("%q: counting many allocated %d bytes", tc[0], grown)
		}
	}
}
