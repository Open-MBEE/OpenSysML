package runtime

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// TestRuntimeRobustnessSubsetterBinding reads features stating values under a feature they subset, in every
// read order, twice: no stated value lies outside the subsetted feature.
func TestRuntimeRobustnessSubsetterBinding(t *testing.T) {
	// Rule: a feature stating a value (bound, default or initial) other than the one a feature it subsets holds is refused on its
	// own reads: as a multiplicity violation where the values must differ, as not supported where they are objects that may be one.
	const (
		ints   = "attribute w : ScalarValues::Integer; attribute v : ScalarValues::Integer :> w = 3; attribute u : ScalarValues::Integer :> w = "
		parts  = "part y : Node; part z : Node; part w : Node; part v : Node :> w = y; "
		oneObj = "must hold one object"
	)
	for _, tc := range []struct {
		name, body, refused, wantText string
		decls, specializes            string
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
			wantText: "u states a value other than the one v gives w, which holds at most one", within: map[string]string{"v": "w"}},
		{name: "distinct/strings", refused: "u", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body:   `attribute w : ScalarValues::String; attribute v : ScalarValues::String :> w = "a"; attribute u : ScalarValues::String :> w = "b";`,
			within: map[string]string{"v": "w"}},
		{name: "distinct/enumeration_literals", refused: "u", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body:   "attribute w : Color; attribute v : Color :> w = Color::red; attribute u : Color :> w = Color::green;",
			within: map[string]string{"v": "w"}},
		{name: "distinct/own_binding", body: "attribute w : ScalarValues::Integer = 5; attribute v : ScalarValues::Integer :> w = 3;",
			refused: "v", want: ErrMultiplicityViolation, wantText: "v states a value that w, stating another, does not hold"},
		{name: "distinct/disjoint_types", refused: "u", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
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
		{name: "control/default_value_of_the_subsetted", body: "part y : Node; part z : Node; part w : Node default z; part v : Node :> w = y;",
			within: map[string]string{"v": "w"}},
		{name: "control/default_value_alone", body: "part z : Node; part w : Node; part u : Node :> w default z;", within: map[string]string{"u": "w"}},
		{name: "control/initial_value_alone", body: "part z : Node; part w : Node; part u : Node :> w := z;", within: map[string]string{"u": "w"}},
		{name: "control/default_value_of_the_same_object", body: "part y : Node; part w : Node; part v : Node :> w = y; part u : Node :> w default y;",
			within: map[string]string{"v": "w", "u": "w"}},
		{name: "control/equal_default_integer", body: ints[:len(ints)-2] + "default 3;", within: map[string]string{"v": "w", "u": "w"}},
		// A default or initial value stays in the subsetted feature too: one other than its value is not supported.
		{name: "unify/default_value", body: parts + "part u : Node :> w default z;", refused: "u", want: errOneValueNotBuilt,
			wantText: "u and v " + oneObj + ", as w holds both", within: map[string]string{"v": "w"}},
		{name: "unify/initial_value", body: parts + "part u : Node :> w := z;", refused: "u", want: errOneValueNotBuilt,
			wantText: "u and v " + oneObj + ", as w holds both", within: map[string]string{"v": "w"}},
		{name: "distinct/default_integer", body: ints[:len(ints)-2] + "default 4;", refused: "u", want: ErrMultiplicityViolation,
			wantText: "other than the one v gives w", within: map[string]string{"v": "w"}},
		{name: "distinct/initial_integer", body: ints[:len(ints)-2] + ":= 4;", refused: "u", want: ErrMultiplicityViolation,
			wantText: "other than the one v gives w", within: map[string]string{"v": "w"}},
		{name: "control/default_value_in_a_collection", body: "part y : Node; part z : Node; part w : Node [*]; part v : Node :> w = y; part u : Node :> w default z;",
			within: map[string]string{"v": "w", "u": "w"}},
		{name: "control/default_value_redefined", decls: "part def Base { part y : Node; part z : Node; part w : Node; part v : Node :> w = y; part u : Node :> w default z; }",
			body: "part :>> u = y;", specializes: "Base", within: map[string]string{"v": "w", "u": "w"}},
		{name: "unify/two_default_values", body: "part y : Node; part z : Node; part w : Node; part v : Node :> w default y; part u : Node :> w default z;",
			refused: "u", want: errOneValueNotBuilt, wantText: "u and v " + oneObj, within: map[string]string{"v": "w"}},
		{name: "unify/default_value_before_a_binding", body: "part y : Node; part z : Node; part w : Node; part v : Node :> w default y; part u : Node :> w = z;",
			refused: "u", want: errOneValueNotBuilt, wantText: "u and v " + oneObj, within: map[string]string{"v": "w"}},
		{name: "unify/initial_value_of_the_subsetted", body: "part y : Node; part z : Node; part w : Node := z; part v : Node :> w = y;",
			refused: "v", want: errOneValueNotBuilt, wantText: "v and w " + oneObj},
		// A feature stating no value under a refused one is refused with it: its value is one of that feature's.
		{name: "unify/below_the_refused", body: parts + "part u : Node :> w = z; part t : Node :> u;", refused: "u,t", want: errOneValueNotBuilt,
			wantText: "u and v " + oneObj + ", as w holds both", within: map[string]string{"v": "w"}},
		{name: "unify/below_an_optional_below_the_refused", body: parts + "part u : Node :> w = z; part m : Node [0..1] :> u; part t : Node :> m;",
			refused: "u,t", want: errOneValueNotBuilt, wantText: "u and v " + oneObj + ", as w holds both", within: map[string]string{"v": "w"}},
		{name: "distinct/below_the_refused", body: ints + "4; attribute t : ScalarValues::Integer :> u;", refused: "u,t", want: ErrMultiplicityViolation,
			wantText: "other than the one v gives w", within: map[string]string{"v": "w"}},
		// A stated value reaches every feature required below it, through each feature between.
		{name: "control/chain_below_a_bound", body: "part y : Node; part w : Node = y; part v : Node :> w; part u : Node :> v; part t : Node :> u;",
			within: map[string]string{"v": "w", "u": "v", "t": "u"}},
		{name: "control/chain_of_integers_below_a_bound", body: "attribute w : ScalarValues::Integer = 4; attribute v : ScalarValues::Integer :> w; " +
			"attribute u : ScalarValues::Integer :> v;", within: map[string]string{"v": "w", "u": "v"}},
		// A `default` no subsetter supersedes is the feature's value, and so that of the features required below it.
		{name: "control/chain_of_integers_below_a_default", body: "attribute w : ScalarValues::Integer default 4; attribute v : ScalarValues::Integer :> w; " +
			"attribute u : ScalarValues::Integer :> v;", within: map[string]string{"v": "w", "u": "v"}},
		{name: "control/below_an_optional_below_a_bound", body: "part y : Node; part w : Node = y; part v : Node [0..1] :> w; part u : Node :> v;",
			within: map[string]string{"v": "w", "u": "v"}},
		{name: "control/below_a_collection_below_a_bound", body: "part y : Node; part z : Node; part w : Node [*] = (y, z); part v : Node [2] :> w; " +
			"part u : Node :> v;", within: map[string]string{"v": "w", "u": "v"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			head := "part def Box"
			if tc.specializes != "" {
				head += " :> " + tc.specializes
			}
			src := "package test { part def Node; part def A :> Node; part def D :> Node disjoint from A; action def Act; " +
				"enum def Color { red; green; } " + tc.decls + " " + head + " { " + tc.body + " } }"
			var names []string
			for _, name := range []string{"t", "u", "v", "w"} {
				if strings.Contains(tc.decls+tc.body, " "+name+" ") {
					names = append(names, name)
				}
			}
			for _, order := range readOrders(names) {
				ctx, inst, err := instantiateInSource(t, src, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				for range 2 {
					held := map[string][]Value{}
					for _, name := range order {
						fv, err := inst.GetFeatureValue(ctx, name)
						refused := slices.Contains(strings.Split(tc.refused, ","), name)
						switch {
						case !refused && err != nil:
							t.Errorf("read order %v: %s: %v", order, name, err)
						case !refused:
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
