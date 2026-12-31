package runtime

import (
	"errors"
	"testing"
)

// TestRuntimeRobustnessGatheredFeature reads a check's own collection from subsetters that give it
// no single answer: each is a typed error, never a verdict over an empty collection.
func TestRuntimeRobustnessGatheredFeature(t *testing.T) {
	cases := []struct {
		name, body string
		want       error
	}{
		{"mutual subsetting", `ref xs : Integer[0..*] subsets ys; ref ys : Integer[0..*] subsets xs; size(xs) == 0`, ErrCyclicFeatureValue},
		{"value reading its collection", `ref xs : Integer[0..*]; in a : Integer subsets xs = size(xs); size(xs) == 1`, ErrCyclicFeatureValue},
		{"more values than the multiplicity", `ref xs : Integer[0..1]; in a : Integer subsets xs = 1; in b : Integer subsets xs = 2; size(xs) == 1`, ErrMultiplicityViolation},
		{"required subsetter without a value", `ref xs : Integer[0..*]; attribute a : Integer subsets xs; xs == 5`, ErrNoValue},
		{"position after an unknown value", `ref xs : Integer[0..*] ordered nonunique; attribute a : Integer subsets xs; attribute b : Integer subsets xs = 7; xs#(1) == 7`, ErrNoValue},
		{"unknown value equal to a known one", `ref xs : Integer[0..*]; attribute a : Integer subsets xs; attribute b : Integer subsets xs = 7; size(xs) == 2`, ErrNoValue},
		{"fewer values than a nonunique minimum", `ref xs : Integer[3..*] nonunique; attribute a : Integer subsets xs; size(xs) == 1`, ErrNoValue},
		{"fewer values than a unique minimum", `ref xs : Integer[3..*]; attribute a : Integer subsets xs; size(xs) == 1`, ErrNoValue},
		{"more unknown values than the multiplicity", `ref xs : Integer[0..1] nonunique; attribute a : Integer subsets xs; attribute b : Integer subsets xs = 1; size(xs) == 1`, ErrMultiplicityViolation},
	}
	for _, tc := range cases {
		t.Run(tc.name, inParallel(func(t *testing.T) {
			src := `package test { private import ScalarValues::Integer; private import SequenceFunctions::size;
				constraint def Check { ` + tc.body + ` } }`
			idx, _, ctx := buildRuntimeWithLibraries(t, "gathered.sysml", parseAndBuild(t, src))
			check := oneSymbol(t, idx, "test::Check")
			if held, err := ctx.EvaluateConstraint(check, check.OwnerScope); !errors.Is(err, tc.want) {
				t.Fatalf("satisfied = %v, error = %v, want %v", held, err, tc.want)
			}
		}))
	}
}
