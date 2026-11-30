package repl

import (
	"strings"
	"testing"
)

// subsettedDefaultModel states a `default` on features that required features subset, as data and as objects.
const subsettedDefaultModel = `package P {
    private import ScalarValues::*;
    part def Node;
    part def Holder {
        attribute w : Integer default 4;
        attribute v : Integer :> w;
        attribute u : Integer :> v;
        part z : Node;
        part pw : Node default z;
        part pv : Node :> pw;
        attribute rating : Integer default 5;
        attribute measured : Integer :> rating = 7;
    }
    part h : Holder;
}`

// A `default` is the value of the feature stating it and of the features required below it, read through a
// usage or an object made at the prompt, in either order; a subsetter stating another value is reported on each read.
func TestEvalReadsADefaultThroughTheFeaturesSubsettingIt(t *testing.T) {
	for _, root := range []string{"P::h.", "P::Holder::"} {
		for _, order := range [][]string{{"w", "v", "u"}, {"u", "v", "w"}} {
			s := NewSession()
			submitModel(t, s, subsettedDefaultModel)
			if root == "P::Holder::" {
				metaOK(t, s, "%instantiate P::Holder")
			}
			for _, name := range order {
				if got := evalOK(t, s, root+name); !strings.Contains(got, "= 4") {
					t.Errorf("%%eval %s%s (order %v) = %q, want 4", root, name, order, got)
				}
			}
		}
		for _, order := range [][]string{{"pw", "pv"}, {"pv", "pw"}} {
			s := NewSession()
			submitModel(t, s, subsettedDefaultModel)
			if root == "P::Holder::" {
				metaOK(t, s, "%instantiate P::Holder")
			}
			held := map[string]string{}
			for _, name := range append(order, "z") {
				got := evalOK(t, s, root+name)
				held[name] = got[strings.LastIndex(got, "=")+1:]
			}
			if held["pw"] != held["z"] || held["pv"] != held["z"] {
				t.Errorf("%%eval under %s (order %v): pw =%s, pv =%s, want z =%s", root, order, held["pw"], held["pv"], held["z"])
			}
		}
		for _, order := range [][]string{{"rating", "measured"}, {"measured", "rating"}} {
			s := NewSession()
			submitModel(t, s, subsettedDefaultModel)
			if root == "P::Holder::" {
				metaOK(t, s, "%instantiate P::Holder")
			}
			for _, name := range order {
				_, err := s.EvalExpr(root + name)
				if err == nil || !strings.Contains(err.Error(), "measured states a value that rating, stating another, does not hold") {
					t.Errorf("%%eval %s%s (order %v): %v, want the multiplicity violation of measured against rating", root, name, order, err)
				}
			}
		}
	}
}

// A package-level feature holds any number of values, so a `default` beside a subsetter stating another is no conflict.
func TestEvalReadsAPackageLevelDefaultBesideASubsetterWithoutAConflict(t *testing.T) {
	const model = `package Q {
    private import ScalarValues::*;
    attribute rating : Integer default 5;
    attribute measured : Integer :> rating = 7;
}`
	for _, order := range [][]string{{"rating", "measured"}, {"measured", "rating"}} {
		s := NewSession()
		submitModel(t, s, model)
		for _, name := range order {
			got := evalOK(t, s, "Q::"+name)
			if name == "measured" && !strings.Contains(got, "= 7") {
				t.Errorf("%%eval Q::measured (order %v) = %q, want 7", order, got)
			}
		}
	}
}
