package runtime

import (
	"errors"
	"fmt"
	"testing"
	"time"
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
		{"default over an unknown value", `ref xs : Integer[0..*] default = 9; attribute a : Integer subsets xs; xs == 9`, ErrNoValue},
		{"default of a subsetter over an unknown value", `ref xs : Integer[0..*]; ref ys : Integer[0..*] subsets xs default = 9; attribute a : Integer subsets ys; xs == 9`, ErrNoValue},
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

// TestRuntimeRobustnessGatheredFeatureDefaultWithoutEnd reads a collection whose `default`, which may
// not apply, never ends: spending the budget ends the run rather than leaving the read undetermined.
func TestRuntimeRobustnessGatheredFeatureDefaultWithoutEnd(t *testing.T) {
	src := `package test { private import ScalarValues::Integer; private import SequenceFunctions::size;
		calc def Loop { in n : Integer; return : Integer = Loop(n + 1); }
		part def P { constraint c { ref xs : Integer[0..*] default = Loop(0); in a : Integer[0..1] subsets xs; true } }
		part p : P;
		constraint def Check { size(p.c.xs) == 1 } }`
	idx, _, ctx := buildRuntimeWithLibraries(t, "endless.sysml", parseAndBuild(t, src))
	check := oneSymbol(t, idx, "test::Check")
	if held, err := ctx.EvaluateConstraint(check, check.OwnerScope); !errors.Is(err, ErrStepLimitExceeded) {
		t.Fatalf("satisfied = %v, error = %v, want %v", held, err, ErrStepLimitExceeded)
	}
}

// TestRuntimeRobustnessGatheredFeatureDefaultMakesNoObject reads a collection whose `default`, which may
// not apply, makes objects: the read keeps none, whether or not the feature can hold them.
func TestRuntimeRobustnessGatheredFeatureDefaultMakesNoObject(t *testing.T) {
	src := `package test { private import SequenceFunctions::size; part def A; part def B;
		part def P {
			constraint over { ref xs : A[1] default = (new A(), new A()); in a : A[0..1] subsets xs; true }
			constraint under { ref xs : A[0..*]; ref mid : A[1] subsets xs default = (new A(), new A()); in a : A[0..1] subsets mid; true }
			constraint typed { ref xs : A[1] default = new B(); in a : A[0..1] subsets xs; true }
			constraint fits { ref xs : A[1] default = new A(); in a : A[0..1] subsets xs; true }
			constraint between { ref xs : A[0..*]; ref mid : A[1] subsets xs default = new A(); in a : A[0..1] subsets mid; true }
		}
		part p : P;
		constraint def Fits { size(p.fits.xs) == 1 and size(all A) == 0 }
		constraint def Between { size(p.between.xs) == 1 and size(all A) == 0 } }`
	for _, tc := range []struct {
		check string
		want  error
	}{
		{"over", ErrMultiplicityViolation},
		{"under", ErrMultiplicityViolation},
		{"typed", ErrTypeMismatch},
		{"fits", nil},
		{"between", nil},
	} {
		t.Run(tc.check, inParallel(func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "objects.sysml", parseAndBuild(t, src))
			scope := oneSymbol(t, idx, "test").Scope
			if val, err := evalIn(t, ctx, scope, "size(p."+tc.check+".xs)"); !errors.Is(err, tc.want) {
				t.Fatalf("size = %v, error = %v, want %v", val, err, tc.want)
			}
			if val, err := evalIn(t, ctx, scope, "size(all A) + size(all B)"); err != nil || FormatValue(val) != "0" {
				t.Fatalf("objects after the read = %v, error = %v, want none", val, err)
			}
		}))
	}
	for _, name := range []string{"Fits", "Between"} {
		t.Run(name, inParallel(func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "objects.sysml", parseAndBuild(t, src))
			check := oneSymbol(t, idx, "test::"+name)
			if held, err := ctx.EvaluateConstraint(check, check.OwnerScope); err != nil || !held {
				t.Fatalf("satisfied = %v, error = %v, want it to hold", held, err)
			}
		}))
	}
}

// TestGatheredSharedPathsHoldOneValue reads a subsetter reached along paths that split and merge
// repeatedly: neither what is kept of it nor the time grows with the number of paths.
func TestGatheredSharedPathsHoldOneValue(t *testing.T) {
	// The shallow diamond bounds what is kept before the deep one, of 2^40 paths, bounds the time.
	for _, layers := range []int{10, 40} {
		start := time.Now()
		g := gatherDiamond(t, layers)
		if len(g.held) != 1 || len(g.shared) > 1 {
			t.Fatalf("%d layers: held %d value(s), shared %d, want one and at most one", layers, len(g.held), len(g.shared))
		}
		if want := 2*layers + 2; len(g.read) != want {
			t.Fatalf("%d layers: read %d subsetters, want %d", layers, len(g.read), want)
		}
		for sub, holds := range g.read {
			if len(holds) != 1 {
				t.Fatalf("%d layers: %s keeps %d value(s), want 1", layers, sub.Name, len(holds))
			}
		}
		if took := time.Since(start); took > 30*time.Second {
			t.Fatalf("%d layers took %v", layers, took)
		}
	}
}

// gatherDiamond gathers a0, whose one valued subsetter lies below layers pairs of features
// each subsetting both features of the pair above.
func gatherDiamond(t *testing.T, layers int) *gathered {
	t.Helper()
	body := `ref a0 : Integer[0..*] nonunique; ref b0 : Integer[0..*] nonunique subsets a0;`
	for i := 1; i <= layers; i++ {
		for _, side := range []string{"a", "b"} {
			body += fmt.Sprintf(" ref %s%d : Integer[0..*] nonunique subsets a%d, b%d;", side, i, i-1, i-1)
		}
	}
	src := fmt.Sprintf(`package test { private import ScalarValues::Integer;
		constraint def Check { %s in leaf : Integer subsets a%d, b%d = 5; a0 == 5 } }`, body, layers, layers)
	idx, _, ctx := buildRuntimeWithLibraries(t, "shared.sysml", parseAndBuild(t, src))
	check := oneSymbol(t, idx, "test::Check")
	if held, err := ctx.EvaluateConstraint(check, check.OwnerScope); err != nil || !held {
		t.Fatalf("%d layers: satisfied = %v, error = %v", layers, held, err)
	}
	env := NewEvalContextIn(ctx, check.OwnerScope, nil)
	env.features = ctx.conditionFeatures(check)
	g, err := env.checkEnv(nil).gather(check, "a0", nil)
	if err != nil {
		t.Fatal(err)
	}
	return g
}
