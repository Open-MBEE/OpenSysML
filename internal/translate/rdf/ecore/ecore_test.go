package ecore

import "testing"

// TestUpperBoundMultiplicity pins EMF's rule: upper bound 1 (the default) or -2 (unspecified)
// is single-valued; any bound above 1, or -1 (unbounded), is multi-valued.
func TestUpperBoundMultiplicity(t *testing.T) {
	for upper, want := range map[string]bool{"": false, "1": false, "-2": false, "2": true, "5": true, "-1": true} {
		got, err := isMany(upper)
		if err != nil || got != want {
			t.Errorf("isMany(%q) = %v, %v; want %v", upper, got, err, want)
		}
	}
	for _, upper := range []string{"0", "-3", "many"} {
		if _, err := isMany(upper); err == nil {
			t.Errorf("isMany(%q) accepted an upper bound ecore cannot mean", upper)
		}
	}
}

// TestLowerBound pins ecore's lowerBound: absent is 0, and a negative bound is no bound.
func TestLowerBound(t *testing.T) {
	for bound, want := range map[string]int{"": 0, "0": 0, "1": 1, "2": 2} {
		got, err := lowerBound(bound)
		if err != nil || got != want {
			t.Errorf("lowerBound(%q) = %d, %v; want %d", bound, got, err, want)
		}
	}
	for _, bound := range []string{"-1", "one"} {
		if _, err := lowerBound(bound); err == nil {
			t.Errorf("lowerBound(%q) accepted a lower bound ecore cannot mean", bound)
		}
	}
}
