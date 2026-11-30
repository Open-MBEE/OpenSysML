package runtime

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// TestRuntimeRobustnessSubsetterBinding reads features bound to values under a feature they subset, in every
// read order, twice: no bound value lies outside the subsetted feature.
func TestRuntimeRobustnessSubsetterBinding(t *testing.T) {
	// Rule: a feature bound to a value other than the one a feature it subsets holds is refused on its own reads: as a
	// multiplicity violation where the values must differ, as not supported where they are objects that may be one.
	const (
		ints   = "attribute w : ScalarValues::Integer; attribute v : ScalarValues::Integer :> w = 3; attribute u : ScalarValues::Integer :> w = "
		parts  = "part y : Node; part z : Node; part w : Node; part v : Node :> w = y; "
		oneObj = "must be bound to one object"
	)
	for _, tc := range []struct {
		name, body, refused, wantText string
		want                          error
		within                        map[string]string
	}{
		// Separately declared parts may be one object, which satisfies the model and the runtime does not build.
		{name: "unify/two_subsetters", body: parts + "part u : Node :> w = z;", refused: "u", want: errOneValueNotBuilt,
			wantText: "u and v " + oneObj + ", as w holds both", within: map[string]string{"v": "w"}},
		{name: "unify/own_binding", body: "part y : Node; part z : Node; part w : Node = z; part v : Node :> w = y;", refused: "v",
			want: errOneValueNotBuilt, wantText: "v and w " + oneObj + ", as w holds both"},
		{name: "unify/own_binding_of_an_optional", body: "part y : Node; part z : Node; part w : Node [0..1] = z; part v : Node :> w = y;",
			refused: "v", want: errOneValueNotBuilt, wantText: "v and w " + oneObj},
		{name: "unify/own_binding_of_a_collection", body: "part y : Node; part z : Node; part w : Node [*] = z; part v : Node :> w = y;",
			refused: "v", want: errOneValueNotBuilt, wantText: "v and w " + oneObj},
		{name: "unify/under_an_optional_subsetter", body: parts + "part m : Node [0..1] :> w; part u : Node :> m = z;", refused: "u",
			want: errOneValueNotBuilt, wantText: "u and v " + oneObj + ", as w holds both", within: map[string]string{"v": "w"}},
		{name: "unify/under_a_bound_subsetter", body: parts + "part u : Node :> v = z;", refused: "u", want: errOneValueNotBuilt,
			wantText: "u and v " + oneObj + ", as v holds both", within: map[string]string{"v": "w"}},
		// Values that must differ leave no value for the feature holding one: an error of the model.
		{name: "distinct/integers", body: ints + "4;", refused: "u", want: ErrMultiplicityViolation,
			wantText: "u is bound to a value other than the one v binds to w, which holds at most one", within: map[string]string{"v": "w"}},
		{name: "distinct/strings", refused: "u", want: ErrMultiplicityViolation, wantText: "other than the one v binds to w",
			body:   `attribute w : ScalarValues::String; attribute v : ScalarValues::String :> w = "a"; attribute u : ScalarValues::String :> w = "b";`,
			within: map[string]string{"v": "w"}},
		{name: "distinct/enumeration_literals", refused: "u", want: ErrMultiplicityViolation, wantText: "other than the one v binds to w",
			body:   "attribute w : Color; attribute v : Color :> w = Color::red; attribute u : Color :> w = Color::green;",
			within: map[string]string{"v": "w"}},
		{name: "distinct/own_binding", body: "attribute w : ScalarValues::Integer = 5; attribute v : ScalarValues::Integer :> w = 3;",
			refused: "v", want: ErrMultiplicityViolation, wantText: "v is bound to a value that w, bound to another, does not hold"},
		{name: "distinct/disjoint_types", refused: "u", want: ErrMultiplicityViolation, wantText: "other than the one v binds to w",
			body:   "part y : A; part z : D; part w : Node; part v : Node :> w = y; part u : Node :> w = z;",
			within: map[string]string{"v": "w"}},
		// Satisfiable as stated: nothing is refused and each bound value lies in the subsetted feature.
		{name: "control/equal_integers", body: ints + "3;", within: map[string]string{"v": "w", "u": "w"}},
		{name: "control/equal_own_binding", body: "attribute w : ScalarValues::Integer = 3; attribute v : ScalarValues::Integer :> w = 3;",
			within: map[string]string{"v": "w"}},
		{name: "control/same_object", body: "part y : Node; part w : Node; part v : Node :> w = y; part u : Node :> w = y;",
			within: map[string]string{"v": "w", "u": "w"}},
		{name: "control/bound_through_another_part", body: "part y : Node; part z : Node = y; part w : Node; part v : Node :> w = y; part u : Node :> w = z;",
			within: map[string]string{"v": "w", "u": "w"}},
		{name: "control/same_object_as_own_binding", body: "part y : Node; part w : Node = y; part v : Node :> w = y;", within: map[string]string{"v": "w"}},
		{name: "control/collection", body: "part y : Node; part z : Node; part w : Node [*]; part v : Node :> w = y; part u : Node :> w = z;",
			within: map[string]string{"v": "w", "u": "w"}},
		{name: "control/upper_bound_of_two", body: "part y : Node; part z : Node; part w : Node [0..2]; part v : Node :> w = y; part u : Node :> w = z;",
			within: map[string]string{"v": "w", "u": "w"}},
		{name: "control/collection_of_integers", within: map[string]string{"v": "w", "u": "w"},
			body: "attribute w : ScalarValues::Integer [*]; attribute v : ScalarValues::Integer :> w = 3; attribute u : ScalarValues::Integer :> w = 4;"},
		{name: "control/action_stating_no_multiplicity", within: map[string]string{"v": "w", "u": "w"},
			body: "action y : Act; action z : Act; action w : Act; action v : Act :> w = y; action u : Act :> w = z;"},
		{name: "control/default_value", body: parts + "part u : Node :> w default z;", within: map[string]string{"v": "w"}},
		{name: "control/default_value_of_the_subsetted", body: "part y : Node; part z : Node; part w : Node default z; part v : Node :> w = y;",
			within: map[string]string{"v": "w"}},
		{name: "control/initial_value", body: parts + "part u : Node :> w := z;", within: map[string]string{"v": "w"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package test { part def Node; part def A :> Node; part def D :> Node disjoint from A; action def Act; " +
				"enum def Color { red; green; } part def Box { " + tc.body + " } }"
			names := []string{"w", "v"}
			if strings.Contains(tc.body, " u ") {
				names = append(names, "u")
			}
			slices.Sort(names)
			for _, order := range readOrders(names) {
				ctx, inst, err := instantiateInSource(t, src, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				for range 2 {
					held := map[string][]Value{}
					for _, name := range order {
						fv, err := inst.GetFeatureValue(ctx, name)
						switch {
						case name != tc.refused && err != nil:
							t.Errorf("read order %v: %s: %v", order, name, err)
						case name != tc.refused:
							held[name] = elementsOf(fv.HeldValue())
						case !errors.Is(err, tc.want) || !strings.Contains(err.Error(), tc.wantText):
							t.Errorf("read order %v: %s: %v, want %v: %s", order, name, err, tc.want, tc.wantText)
						}
					}
					for name, above := range tc.within {
						for _, value := range held[name] {
							if !slices.ContainsFunc(held[above], func(in Value) bool { return ctx.equalValues(value, in) }) {
								t.Errorf("read order %v: %s holds %s outside %s", order, name, FormatValue(value), above)
							}
						}
						if len(held[name]) == 0 {
							t.Errorf("read order %v: %s holds no value", order, name)
						}
					}
				}
			}
		})
	}
}
