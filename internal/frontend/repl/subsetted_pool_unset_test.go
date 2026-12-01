package repl

import (
	"strings"
	"testing"
)

// A collection naming a feature with no value reads as undetermined beside a required subsetter that draws no
// value, a multiplicity violation; one naming its optional subsetter is a cycle on both. Either read order.
func TestEvalReadsASubsettedCollectionWithAnUnsetElement(t *testing.T) {
	cases := []struct{ name, body, subsetter, pool, sub string }{
		{"required subsetter", "attribute vals : Integer [*] = (1, k); attribute pick : Integer [1] :> vals;", "pick",
			"<undetermined>: k has no value in the model", "multiplicity violation: 0 value(s) bound to a feature with multiplicity lower bound 1"},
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
