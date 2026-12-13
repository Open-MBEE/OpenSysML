package runtime

import (
	"errors"
	"fmt"
	"maps"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// TestRuntimeRobustnessSubsetterBinding reads features stating values under a feature they subset, in every
// read order, twice: no stated value lies outside the subsetted feature, and one that would is reported on each read.
func TestRuntimeRobustnessSubsetterBinding(t *testing.T) {
	t.Parallel()
	// Rule: a feature stating a value that must differ from the one a feature it subsets holds is a multiplicity violation on its reads and
	// those of the features above and below it. Separately declared parts are never made one object: naming two is such a value.
	const (
		ints   = "attribute w : ScalarValues::Integer; attribute v : ScalarValues::Integer :> w = 3; attribute u : ScalarValues::Integer :> w = "
		parts  = "part y : Node; part z : Node; part w : Node; part v : Node :> w = y; "
		oneObj = "must hold one object"
	)
	for _, tc := range []struct {
		name, body, wantText string
		decls, specializes   string
		want                 error
		within               map[string]string
		// apart pairs features holding no value in common.
		apart []string
	}{
		// Separately declared parts are two objects: a feature holding one cannot hold what two below it name.
		{name: "distinct/parts_two_subsetters", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body: parts + "part u : Node :> w = z;"},
		{name: "distinct/parts_subsetters_bound_to_each", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body: "part y : Node; part z : Node; part w : Node; part v : Node :> w; part u : Node :> w; bind v = y; bind u = z;"},
		{name: "distinct/parts_declared_after", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body: "part w : Node; part v : Node :> w = y; part u : Node :> w = z; part y : Node; part z : Node;"},
		{name: "distinct/parts_own_binding", want: ErrSubsettingViolation, wantText: "which is no value of w",
			body: "part y : Node; part z : Node; part w : Node = z; part v : Node :> w = y;"},
		{name: "distinct/parts_own_binding_of_an_optional", want: ErrSubsettingViolation, wantText: "which is no value of w",
			body: "part y : Node; part z : Node; part w : Node [0..1] = z; part v : Node :> w = y;"},
		{name: "apart/own_binding_of_a_collection", within: map[string]string{"v": "y", "w": "z"}, apart: []string{"y z"},
			body: "part y : Node; part z : Node; part w : Node [*] = z; part v : Node :> w = y;"},
		{name: "distinct/parts_under_an_optional_subsetter", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body: parts + "part m : Node [0..1] :> w; part u : Node :> m = z;"},
		{name: "distinct/parts_under_a_bound_subsetter", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body: parts + "part u : Node :> v = z;"},
		// Values that must differ leave no value for the feature holding one: an error of the model.
		{name: "distinct/integers", body: ints + "4;", want: ErrMultiplicityViolation,
			wantText: "u states a value other than the one v gives w, which holds at most one"},
		{name: "distinct/strings", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body: `attribute w : ScalarValues::String; attribute v : ScalarValues::String :> w = "a"; attribute u : ScalarValues::String :> w = "b";`},
		{name: "distinct/enumeration_literals", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body: "attribute w : Color; attribute v : Color :> w = Color::red; attribute u : Color :> w = Color::green;"},
		{name: "distinct/own_binding", body: "attribute w : ScalarValues::Integer = 5; attribute v : ScalarValues::Integer :> w = 3;", want: ErrSubsettingViolation, wantText: "which is no value of w"},
		// A value of a type the subsetted feature does not admit is refused for its type, whatever that feature states.
		{name: "type/string_under_a_default_integer", want: ErrTypeMismatch, wantText: `cannot write "x" (string) to a feature typed by Integer`,
			body: `attribute w : ScalarValues::Integer default 4; attribute v : ScalarValues::String :> w = "x";`},
		{name: "type/string_under_a_bound_integer", want: ErrTypeMismatch, wantText: `cannot write "x" (string) to a feature typed by Integer`,
			body: `attribute w : ScalarValues::Integer = 4; attribute v : ScalarValues::String :> w = "x";`},
		{name: "type/string_beside_a_bound_integer", want: ErrTypeMismatch, wantText: `cannot write "x" (string) to a feature typed by Integer`,
			body: `attribute w : ScalarValues::Integer; attribute u : ScalarValues::Integer :> w = 4; attribute v : ScalarValues::String :> w = "x";`},
		{name: "distinct/parts_disjoint_types", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body: "part y : A; part z : D; part w : Node; part v : Node :> w = y; part u : Node :> w = z;"},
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
		{name: "apart/default_value_of_the_subsetted", within: map[string]string{"v": "w", "w": "y"}, apart: []string{"y z"},
			body: "part y : Node; part z : Node; part w : Node default z; part v : Node :> w = y;"},
		{name: "yields/default_value_of_the_subsetted", body: "attribute w : ScalarValues::Integer default 5; attribute v : ScalarValues::Integer :> w = 7;",
			within: map[string]string{"v": "w", "w": "v"}},
		{name: "yields/default_value_of_an_optional", body: "attribute w : ScalarValues::Integer [0..1] default 7; attribute v : ScalarValues::Integer :> w = 9;",
			within: map[string]string{"v": "w", "w": "v"}},
		// A `default` of one value yields to the features required below it, which make the one object they share.
		{name: "control/default_value_above_a_required", body: "part z : Node; part w : Node default z; part v : Node :> w; part u : Node :> v;",
			within: map[string]string{"v": "w", "u": "v"}, apart: []string{"w z"}},
		{name: "control/default_value_above_two_required", body: "part z : Node; part w : Node default z; part v : Node :> w; part u : Node :> w;",
			within: map[string]string{"v": "w", "u": "w"}, apart: []string{"w z"}},
		{name: "control/default_value_redefined_above", decls: "part def Base { part z : Node; part w : Node default z; }", specializes: "Base",
			body: "part v : Node :>> w;", within: map[string]string{"v": "z"}},
		{name: "control/default_value_redefined_with_a_value", decls: "part def Base { part y : Node; part z : Node; part w : Node default z; }",
			specializes: "Base", body: "part v : Node :>> w = y;", within: map[string]string{"v": "y"}},
		{name: "control/default_value_of_a_collection", body: "part z : Node; part w : Node [*] default z; part v : Node :> w;",
			within: map[string]string{"v": "w"}, apart: []string{"w z"}},
		{name: "control/default_value_of_a_collection_beside_a_bound", within: map[string]string{"v": "w"}, apart: []string{"w z"},
			body: "part y : Node; part z : Node; part w : Node [*] default z; part v : Node :> w = y;"},
		{name: "control/default_integer_of_a_collection_beside_a_bound", within: map[string]string{"v": "w"},
			body: "attribute w : ScalarValues::Integer [*] default 5; attribute v : ScalarValues::Integer :> w = 7;"},
		{name: "control/equal_default_of_the_subsetted", within: map[string]string{"v": "w"},
			body: "attribute w : ScalarValues::Integer default 5; attribute v : ScalarValues::Integer :> w = 5;"},
		{name: "control/empty_value_beside_a_bound", within: map[string]string{"v": "y", "w": "y"},
			body: "part y : Node; part w : Node; part t : Node [0..1] :> w = (); part v : Node :> w = y;"},
		{name: "control/default_value_alone", body: "part z : Node; part w : Node; part u : Node :> w default z;", within: map[string]string{"u": "w"}},
		{name: "control/initial_value_alone", body: "part z : Node; part w : Node; part u : Node :> w := z;", within: map[string]string{"u": "w"}},
		{name: "control/default_value_of_the_same_object", body: "part y : Node; part w : Node; part v : Node :> w = y; part u : Node :> w default y;",
			within: map[string]string{"v": "w", "u": "w"}},
		{name: "control/equal_default_integer", body: ints[:len(ints)-2] + "default 3;", within: map[string]string{"v": "w", "u": "w"}},
		// A default or initial value naming another part is reported the same way.
		{name: "distinct/parts_default_value", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body: parts + "part u : Node :> w default z;"},
		{name: "distinct/parts_initial_value", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body: parts + "part u : Node :> w := z;"},
		{name: "distinct/default_integer", body: ints[:len(ints)-2] + "default 4;", want: ErrMultiplicityViolation,
			wantText: "other than the one v gives w"},
		{name: "distinct/initial_integer", body: ints[:len(ints)-2] + ":= 4;", want: ErrMultiplicityViolation,
			wantText: "other than the one v gives w"},
		{name: "control/default_value_in_a_collection", body: "part y : Node; part z : Node; part w : Node [*]; part v : Node :> w = y; part u : Node :> w default z;",
			within: map[string]string{"v": "w", "u": "w"}},
		{name: "control/default_value_redefined", decls: "part def Base { part y : Node; part z : Node; part w : Node; part v : Node :> w = y; part u : Node :> w default z; }",
			body: "part :>> u = y;", specializes: "Base", within: map[string]string{"v": "w", "u": "w"}},
		{name: "distinct/parts_two_default_values", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body: "part y : Node; part z : Node; part w : Node; part v : Node :> w default y; part u : Node :> w default z;"},
		{name: "distinct/parts_default_value_before_a_binding", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body: "part y : Node; part z : Node; part w : Node; part v : Node :> w default y; part u : Node :> w = z;"},
		{name: "distinct/parts_initial_value_of_the_subsetted", want: ErrSubsettingViolation, wantText: "which is no value of w",
			body: "part y : Node; part z : Node; part w : Node := z; part v : Node :> w = y;"},
		// A feature stating no value below holds its subsetted feature's; one under a refused feature is refused with it.
		{name: "distinct/parts_below_the_refused", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body: parts + "part u : Node :> w = z; part t : Node :> u;"},
		{name: "distinct/parts_below_an_optional_below_the_refused", want: ErrMultiplicityViolation, wantText: "other than the one v gives w",
			body: parts + "part u : Node :> w = z; part m : Node [0..1] :> u; part t : Node :> m;"},
		{name: "distinct/below_the_refused", body: ints + "4; attribute t : ScalarValues::Integer :> u;", want: ErrMultiplicityViolation,
			wantText: "other than the one v gives w"},
		// A stated value reaches every feature required below it, through each feature between.
		{name: "control/chain_below_a_bound", body: "part y : Node; part w : Node = y; part v : Node :> w; part u : Node :> v; part t : Node :> u;",
			within: map[string]string{"v": "w", "u": "v", "t": "u"}},
		{name: "control/chain_of_integers_below_a_bound", body: "attribute w : ScalarValues::Integer = 4; attribute v : ScalarValues::Integer :> w; " +
			"attribute u : ScalarValues::Integer :> v;", within: map[string]string{"v": "w", "u": "v"}},
		// A `default` no subsetter supersedes is the feature's value, and so that of the features required below it.
		{name: "control/chain_of_integers_below_a_default", body: "attribute w : ScalarValues::Integer default 4; attribute v : ScalarValues::Integer :> w; " +
			"attribute u : ScalarValues::Integer :> v;", within: map[string]string{"v": "w", "u": "v"}},
		// A value stated below a required subsetter is the one the features above hold, a required sibling with them.
		{name: "control/stated_below_a_required_beside_a_required", within: map[string]string{"w": "y", "v": "w", "u": "w", "t": "u"},
			body: "part y : Node; part w : Node; part v : Node :> w; part u : Node :> w; part t : Node :> u = y;"},
		// A subsetter bound to the feature it subsets holds that feature's own value.
		{name: "control/bound_to_the_subsetted", body: "part w : Node; part v : Node :> w = w; part u : Node :> v;",
			within: map[string]string{"v": "w", "u": "v"}},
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
			for _, name := range []string{"t", "u", "v", "w", "y", "z"} {
				_, compared := tc.within[name]
				compared = compared || strings.Contains(strings.Join(tc.apart, " "), name)
				if strings.Contains(tc.decls+tc.body, " "+name+" ") && (name < "y" || compared || slices.Contains(slices.Collect(maps.Values(tc.within)), name)) {
					names = append(names, name)
				}
			}
			for _, order := range readOrders(names) {
				ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				for range 2 {
					held := map[string][]Value{}
					for _, name := range order {
						fv, err := inst.GetFeatureValue(ctx, name)
						switch {
						case tc.want == nil && err != nil:
							t.Errorf("read order %v: %s: %v", order, name, err)
						case tc.want == nil:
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
					for _, pair := range tc.apart {
						one, other, _ := strings.Cut(pair, " ")
						for _, value := range held[one] {
							if slices.ContainsFunc(held[other], func(in Value) bool { return ctx.equalValues(value, in) }) {
								t.Errorf("read order %v: %s and %s both hold %s", order, one, other, FormatValue(value))
							}
						}
					}
				}
			}
		})
	}
}

// TestRuntimeRobustnessSubsetterBindingElsewhere reads a feature whose `default` a feature of another object, subsetting
// it, states another value than: the default yields, and both read the subsetter's value in either order.
func TestRuntimeRobustnessSubsetterBindingElsewhere(t *testing.T) {
	const model = `package test {
		private import ScalarValues::*;
		part def Bag { attribute one : Integer[0..1] default 7; }
		part bag : Bag;
		part bench { attribute a : Integer :> bag.one = 9; }
	}`
	for _, order := range [][]string{{"bag.one", "bench.a"}, {"bench.a", "bag.one"}} {
		idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, model))
		bag, bench := instantiateNamed(t, ctx, idx, "test::bag"), instantiateNamed(t, ctx, idx, "test::bench")
		for range 2 {
			for _, path := range order {
				holder, name := bag, "one"
				if path == "bench.a" {
					holder, name = bench, "a"
				}
				fv, err := holder.GetFeatureValue(ctx, name)
				if err != nil {
					t.Fatalf("read order %v: %s: %v", order, path, err)
				}
				if got := FormatValue(fv.HeldValue()); got != "9" {
					t.Errorf("read order %v: %s = %s, want 9", order, path, got)
				}
			}
		}
	}
}

// TestRuntimeRobustnessSubsetterBindingAfterWrite writes the value a subsetter's stated one is compared with: each
// read after the write reports what the values then are.
func TestRuntimeRobustnessSubsetterBindingAfterWrite(t *testing.T) {
	ctx, inst, err := instantiateWithLibraries(t, `package test { part def Box {
		attribute w : ScalarValues::Integer := 3; attribute u : ScalarValues::Integer :> w = 4; } }`, "test::Box")
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	for _, step := range []struct {
		write   int64
		refused bool
	}{{write: 3, refused: true}, {write: 4}, {write: 5, refused: true}, {write: 4}} {
		value := Value{Kind: ValConst, Const: semantics.Value{Kind: semantics.ValInt, Int: step.write}}
		if err := inst.SetFeatureValue(ctx, "w", value); err != nil {
			t.Fatalf("w := %d: %v", step.write, err)
		}
		for _, name := range []string{"u", "w", "u"} {
			_, err := inst.GetFeatureValue(ctx, name)
			if step.refused != errors.Is(err, ErrSubsettingViolation) || !step.refused && err != nil {
				t.Errorf("after w := %d: %s: %v, want refused = %t", step.write, name, err, step.refused)
			}
		}
	}
}

// TestRuntimeRobustnessPartialConnectionBinding binds two connections with a stated number of links: they stay
// two features, each holding its own subsetter's connector and not the other's, in either read order.
func TestRuntimeRobustnessPartialConnectionBinding(t *testing.T) {
	for _, binding := range []string{"binding [1] bind [0..*] link = [0..*] real;", "binding [0..1] bind link = real;"} {
		src := optionalConnectionHead + `
			interface wired [1] :> link connect operator.outp to system.inp;
			interface real [0..*] connect operator.outp to system.inp;
			interface extra [1] :> real connect operator.outp to system.inp;
			` + binding + `
		}
	}`
		for _, order := range [][]string{{"link", "real", "wired", "extra"}, {"extra", "wired", "real", "link"}} {
			ctx, inst, err := instantiateInSource(t, src, "test::Box")
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			held := map[string]string{}
			for _, name := range order {
				fv, err := inst.GetFeatureValue(ctx, name)
				if err != nil {
					t.Fatalf("%s: read order %v: %s: %v", binding, order, name, err)
				}
				held[name] = FormatValue(fv.HeldValue())
			}
			if held["link"] != "["+held["wired"]+"]" || held["real"] != "["+held["extra"]+"]" || held["wired"] == held["extra"] {
				t.Errorf("%s: read order %v: %v, want link holding wired's connector alone and real extra's", binding, order, held)
			}
		}
	}
}

// A write to a feature sharing one value with the features subsetting it is read by each of them, whichever is written.
func TestRuntimeRobustnessSubsetterSharedValueAfterWrite(t *testing.T) {
	const src = "package test { part def Node; part def Box { part o : Node; part w : Node; part v : Node :> w; part u : Node :> v; } }"
	names := []string{"w", "v", "u"}
	for _, written := range names {
		for _, order := range readOrders(names) {
			ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			read := func(name string) Value {
				fv, err := inst.GetFeatureValue(ctx, name)
				if err != nil {
					t.Fatalf("%s := o, read order %v: %s: %v", written, order, name, err)
				}
				return fv.HeldValue()
			}
			for _, name := range order {
				read(name)
			}
			o := read("o")
			if err := inst.SetFeatureValue(ctx, written, o); err != nil {
				t.Fatalf("%s := o: %v", written, err)
			}
			for _, name := range order {
				if got := read(name); !ctx.equalValues(got, o) {
					t.Errorf("%s := o, read order %v: %s = %s, want o, %s", written, order, name, FormatValue(got), FormatValue(o))
				}
			}
		}
	}
}

// A write to any feature among those sharing one value is read by each of them, and two writes of
// objects that may be one are the object the runtime does not build.
func TestRuntimeRobustnessSubsetterSiblingWrite(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		writes     []string
		names      []string
		want       error
	}{
		{name: "second_sibling", body: "part w : Node; part v : Node :> w; part u : Node :> w;", writes: []string{"u := o"}, names: []string{"w", "v", "u"}},
		{name: "below_a_sibling", body: "part w : Node; part v : Node :> w; part u : Node :> w; part t : Node :> u;", writes: []string{"t := o"},
			names: []string{"w", "v", "u", "t"}},
		{name: "below_an_optional", body: "part w : Node; part m : Node [0..1] :> w; part v : Node :> w; part u : Node :> m;", writes: []string{"u := o"},
			names: []string{"w", "m", "v", "u"}},
		{name: "both_siblings_one_object", body: "part w : Node; part v : Node :> w; part u : Node :> w;", writes: []string{"v := o", "u := o"},
			names: []string{"w", "v", "u"}},
		{name: "both_siblings_two_objects", body: "part w : Node; part v : Node :> w; part u : Node :> w;", writes: []string{"v := o", "u := p"},
			names: []string{"w", "v", "u"}, want: errOneValueNotBuilt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package test { part def Node; part def Box { part o : Node; part p : Node; " + tc.body + " } }"
			for _, order := range readOrders(tc.names) {
				ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				for _, name := range order {
					if _, err := inst.GetFeatureValue(ctx, name); err != nil {
						t.Fatalf("read order %v: %s: %v", order, name, err)
					}
				}
				var o Value
				for _, write := range tc.writes {
					target, source, _ := strings.Cut(write, " := ")
					fv, err := inst.GetFeatureValue(ctx, source)
					if err != nil {
						t.Fatalf("%s: %v", source, err)
					}
					o = fv.HeldValue()
					if err := inst.SetFeatureValue(ctx, target, o); err != nil {
						t.Fatalf("%s: %v", write, err)
					}
				}
				for _, name := range order {
					fv, err := inst.GetFeatureValue(ctx, name)
					switch {
					case tc.want != nil && !errors.Is(err, tc.want):
						t.Errorf("read order %v: %s: err = %v, want %v", order, name, err, tc.want)
					case tc.want == nil && err != nil:
						t.Errorf("read order %v: %s: %v", order, name, err)
					case tc.want == nil && !ctx.equalValues(fv.HeldValue(), o):
						t.Errorf("read order %v: %s = %s, want the object written, %s", order, name, FormatValue(fv.HeldValue()), FormatValue(o))
					}
				}
			}
		})
	}
}

// A feature assigned an object beside a subsetter bound to another is named, with the subsetter, by the refusal on each.
func TestRuntimeRobustnessSubsetterBindingBesideAWrite(t *testing.T) {
	const src = "package test { part def Node; part def Box { part o : Node; part y : Node; part w : Node; part v : Node :> w = y; } }"
	for _, tc := range []struct{ source, wantText string }{
		{source: "o", wantText: "v and w must hold one object, as w holds both"},
		{source: "y"},
	} {
		for _, order := range readOrders([]string{"w", "v"}) {
			ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			fv, err := inst.GetFeatureValue(ctx, tc.source)
			if err != nil {
				t.Fatalf("%s: %v", tc.source, err)
			}
			if err := inst.SetFeatureValue(ctx, "w", fv.HeldValue()); err != nil {
				t.Fatalf("w := %s: %v", tc.source, err)
			}
			for _, name := range order {
				_, err := inst.GetFeatureValue(ctx, name)
				switch {
				case tc.wantText == "" && err != nil:
					t.Errorf("w := %s, read order %v: %s: %v", tc.source, order, name, err)
				case tc.wantText != "" && (!errors.Is(err, errOneValueNotBuilt) || !strings.Contains(err.Error(), tc.wantText)):
					t.Errorf("w := %s, read order %v: %s: err = %v, want not supported naming %q", tc.source, order, name, err, tc.wantText)
				}
			}
		}
	}
}

// A feature holding many values holds the object assigned to a feature subsetting it in place of the one
// that feature held, and keeps the values it holds beside its subsetters'.
func TestRuntimeRobustnessSubsetterWriteUnderACollection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body, target string
		names              []string
		want               map[string][]string
	}{
		{name: "subsetter", body: "part w : Node [*]; part v : Node :> w; part u : Node :> w;", target: "v", names: []string{"w", "v", "u"},
			want: map[string][]string{"w": {"v", "u"}}},
		{name: "second_subsetter", body: "part w : Node [*]; part v : Node :> w; part u : Node :> w;", target: "u", names: []string{"w", "v", "u"},
			want: map[string][]string{"w": {"v", "u"}}},
		{name: "below_a_subsetter", body: "part w : Node [*]; part v : Node [*] :> w; part u : Node :> v;", target: "u", names: []string{"w", "v", "u"},
			want: map[string][]string{"w": {"u"}, "v": {"u"}}},
		{name: "bounded", body: "part w : Node [0..2]; part v : Node :> w; part u : Node :> w;", target: "u", names: []string{"w", "v", "u"},
			want: map[string][]string{"w": {"v", "u"}}},
		{name: "beside_a_default", body: "part z : Node; part w : Node [*] default z; part v : Node :> w; part u : Node :> w;", target: "v",
			names: []string{"w", "v", "u"}, want: map[string][]string{"w": {"v", "u"}}},
		{name: "bare_occurrence", body: "occurrence w : Node; occurrence v : Node [1] :> w; occurrence u : Node [1] :> w;", target: "v",
			names: []string{"w", "v", "u"}, want: map[string][]string{"w": {"v", "u"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package test { part def Node; part def Box { part o : Node; " + tc.body + " } }"
			for _, order := range readOrders(tc.names) {
				ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				read := func(name string) []Value {
					fv, err := inst.GetFeatureValue(ctx, name)
					if err != nil {
						t.Fatalf("read order %v: %s: %v", order, name, err)
					}
					return elementsOf(fv.HeldValue())
				}
				show := func(values []Value) string {
					var texts []string
					for _, value := range values {
						texts = append(texts, FormatValue(value))
					}
					return "[" + strings.Join(texts, ", ") + "]"
				}
				before := map[string]int{}
				for _, name := range order {
					before[name] = len(read(name))
				}
				o := read("o")
				if err := inst.SetFeatureValue(ctx, tc.target, o[0]); err != nil {
					t.Fatalf("%s := o: %v", tc.target, err)
				}
				for _, name := range order {
					got := read(name)
					members, collection := tc.want[name]
					if !collection {
						continue
					}
					var want []Value
					for _, member := range members {
						want = append(want, read(member)...)
					}
					same := len(got) == before[name] && !slices.ContainsFunc(want, func(v Value) bool {
						return !slices.ContainsFunc(got, func(g Value) bool { return ctx.equalValues(g, v) })
					})
					if !same {
						t.Errorf("read order %v: %s = %s after %s := o, want %d values with what %v hold", order, name, show(got), tc.target, before[name], members)
					}
				}
				if got := read(tc.target); len(got) != 1 || !ctx.equalValues(got[0], o[0]) {
					t.Errorf("read order %v: %s = %s, want the object written", order, tc.target, show(got))
				}
			}
		})
	}
}

// Writing a subsetter and reading the feature it subsets again lists each read once, however often it is repeated.
func TestRuntimeRobustnessSubsetterWriteListsItsReadsOnce(t *testing.T) {
	for _, body := range []string{
		"part w : Node; part v : Node :> w; part u : Node :> w;",
		"part w : Node [*]; part v : Node :> w; part u : Node :> w;",
	} {
		ctx, inst, err := instantiateWithLibraries(t, "package test { part def Node; part def Box { part o : Node; part p : Node; "+body+" } }", "test::Box")
		if err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		listed := func(round int) int {
			var count int
			for _, name := range []string{"w", "v", "u"} {
				fv, err := inst.GetFeatureValue(ctx, name)
				if err != nil {
					t.Fatalf("%s: round %d: %s: %v", body, round, name, err)
				}
				count += len(fv.reads) + len(fv.dependents)
			}
			return count
		}
		first := listed(0)
		for round := 1; round <= 8; round++ {
			source, err := inst.GetFeatureValue(ctx, []string{"o", "p"}[round%2])
			if err != nil {
				t.Fatal(err)
			}
			if err := inst.SetFeatureValue(ctx, "v", source.HeldValue()); err != nil {
				t.Fatalf("%s: round %d: %v", body, round, err)
			}
			if got := listed(round); got > first+2 {
				t.Fatalf("%s: round %d lists %d reads and dependents, %d on the first read", body, round, got, first)
			}
		}
	}
}

// Parts stated under a collection valued by another collection stay the objects they are declared as: a
// collection holds as many as it is given, so nothing makes two of its members one.
func TestRuntimeRobustnessSubsetterBindingUnderACollectionNamingACollection(t *testing.T) {
	src := "package test { part def Node; part def Box { part y : Node; part z : Node; part p : Node [*]; " +
		"part q : Node [*] = p; part v : Node :> q = y; part u : Node :> q = z; } }"
	for _, order := range readOrders([]string{"y", "z"}) {
		ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
		if err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		held := map[string]Value{}
		for _, name := range order {
			fv, err := inst.GetFeatureValue(ctx, name)
			if err != nil {
				t.Fatalf("read order %v: %s: %v", order, name, err)
			}
			held[name] = fv.HeldValue()
		}
		if ctx.equalValues(held["y"], held["z"]) {
			t.Errorf("read order %v: y and z hold one object %s, want two", order, FormatValue(held["y"]))
		}
	}
}

const optionalBoundSrc = "package test { part def Node; part def Box { part y : Node; part opt : Node [0..1]; part s : Node :> opt; bind opt = y; } }"

// An optional part bound to another holds the object its subsetter makes, and so does the other end: the
// binding makes no second object for it, whichever is read first.
func TestRuntimeRobustnessSubsetterBindingOfAnOptionalHoldsItsSubsetters(t *testing.T) {
	for _, order := range readOrders([]string{"opt", "s", "y"}) {
		ctx, inst, err := instantiateWithLibraries(t, optionalBoundSrc, "test::Box")
		if err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		var first Value
		for i, name := range order {
			fv, err := inst.GetFeatureValue(ctx, name)
			if err != nil {
				t.Fatalf("read order %v: %s: %v", order, name, err)
			}
			if i == 0 {
				first = fv.HeldValue()
			} else if !ctx.equalValues(first, fv.HeldValue()) {
				t.Errorf("read order %v: %s holds %s, want %s", order, name, FormatValue(fv.HeldValue()), FormatValue(first))
			}
		}
	}
}

// A required part bound to another holds its subsetter's object the same way.
func TestRuntimeRobustnessSubsetterBindingOfARequiredHoldsItsSubsetters(t *testing.T) {
	src := strings.Replace(optionalBoundSrc, " [0..1]", "", 1)
	for _, order := range readOrders([]string{"opt", "s", "y"}) {
		ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
		if err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		held := map[string]bool{}
		for _, name := range order {
			fv, err := inst.GetFeatureValue(ctx, name)
			if err != nil {
				t.Fatalf("read order %v: %s: %v", order, name, err)
			}
			held[FormatValue(fv.HeldValue())] = true
		}
		if len(held) != 1 {
			t.Errorf("read order %v: holds %v, want one object", order, held)
		}
	}
}

// A part bound to one whose subsetter states an empty value holds the object the other end makes: the
// subsetter gives the binding nothing, whichever is read first.
func TestRuntimeRobustnessSubsetterBindingOfAnEmptySubsetter(t *testing.T) {
	for _, mult := range []string{"[*]", "[0..1]"} {
		src := "package test { part def Node; part def Box { part y : Node; part opt : Node " + mult + "; part s : Node " + mult + " :> opt = (); bind opt = y; } }"
		for _, order := range readOrders([]string{"opt", "s", "y"}) {
			ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			held := map[string][]Value{}
			for _, name := range order {
				fv, err := inst.GetFeatureValue(ctx, name)
				if err != nil {
					t.Fatalf("%s, read order %v: %s: %v", mult, order, name, err)
				}
				held[name] = elementsOf(fv.HeldValue())
			}
			if len(held["s"]) != 0 || len(held["y"]) != 1 || len(held["opt"]) != 1 || !ctx.equalValues(held["opt"][0], held["y"][0]) {
				t.Errorf("%s, read order %v: holds %v, want opt to hold y and s nothing", mult, order, held)
			}
		}
	}
}

// A `default` holds above an optional subsetter that makes no object; where that one makes an object, the
// defaulted feature holds it and the default's stays apart, whichever is read first.
func TestRuntimeRobustnessDefaultAboveAnOptionalSubsetter(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, w, s string
		defaulted  bool
	}{
		{"empty optional below an optional", "[0..1]", "part s : Node [0..1] :> w;", true},
		{"empty optional below a required", "", "part s : Node [0..1] :> w;", true},
		{"empty collection below an optional", "[0..1]", "part s : Node [*] :> w;", true},
		{"body below an optional", "[0..1]", "part s : Node [0..1] :> w { attribute :>> n = 1; }", false},
		{"body below a required", "", "part s : Node [0..1] :> w { attribute :>> n = 1; }", false},
		{"required below the optional", "[0..1]", "part s : Node [0..1] :> w; part r : Node :> s;", false},
	} {
		src := "package test { private import ScalarValues::*; part def Node { attribute n : Integer; } part def Box { part z : Node; part w : Node " +
			tc.w + " default z; " + tc.s + " } }"
		for _, order := range readOrders([]string{"w", "s", "z"}) {
			ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
			if err != nil {
				t.Fatalf("%s: instantiate: %v", tc.name, err)
			}
			held := map[string][]Value{}
			for _, name := range order {
				fv, err := inst.GetFeatureValue(ctx, name)
				if err != nil {
					t.Fatalf("%s, read order %v: %s: %v", tc.name, order, name, err)
				}
				held[name] = elementsOf(fv.HeldValue())
			}
			if len(held["z"]) != 1 || len(held["w"]) != 1 {
				t.Errorf("%s, read order %v: holds %v, want one object in w and in z", tc.name, order, held)
				continue
			}
			if tc.defaulted && (len(held["s"]) != 0 || !ctx.equalValues(held["w"][0], held["z"][0])) {
				t.Errorf("%s, read order %v: holds %v, want w to hold z and s nothing", tc.name, order, held)
			}
			if !tc.defaulted && (len(held["s"]) != 1 || !ctx.equalValues(held["w"][0], held["s"][0]) || ctx.equalValues(held["w"][0], held["z"][0])) {
				t.Errorf("%s, read order %v: holds %v, want w to hold the object of s, apart from z", tc.name, order, held)
			}
		}
	}
}

// A binding of a subsetter to a name its owner does not declare is the binding's typed error, never a
// panic: on the subsetter, and on the feature that holds the subsetter's one value.
func TestRuntimeRobustnessSubsetterBoundToAMissingFeature(t *testing.T) {
	src := "package test { part def Node; part def Box { part w : Node; part v : Node :> w; bind v = missing; } }"
	for _, order := range readOrders([]string{"w", "v"}) {
		ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
		if err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		for _, name := range order {
			if _, err := inst.GetFeatureValue(ctx, name); !errors.Is(err, errBindingEnd) {
				t.Errorf("read order %v: %s: error = %v, want errBindingEnd", order, name, err)
			}
		}
	}
}

// Two data subsetters of a single-valued feature naming attributes are held to its one value as two stating
// literals are, whichever is declared first: values that differ violate its multiplicity, and one left unset gives none.
func TestRuntimeRobustnessDataSubsettersNamingAttributes(t *testing.T) {
	t.Parallel()
	const apart = "which holds at most one"
	const unset = "no value"
	for _, form := range [][3]string{
		{"attribute v : Integer :> w = a;", "attribute u : Integer :> w = c;", ""},
		{"attribute v : Integer :> w;", "attribute u : Integer :> w;", "bind v = a; bind u = c;"},
		{"ref attribute v : Integer :> w;", "ref attribute u : Integer :> w;", "bind v = a; bind u = c;"},
	} {
		for _, tc := range []struct {
			a, c, w string
			want    map[string]string
		}{
			{a: " = 3", c: " = 4"},
			{a: " = 3", c: " = 4", w: " default 5"},
			{a: " = 3", c: " = 3", want: map[string]string{"w": "3", "v": "3", "u": "3"}},
			{a: " = 3", c: "", want: map[string]string{"w": "3", "v": "3", "u": unset}},
			{a: "", c: " = 4", want: map[string]string{"w": "4", "v": unset, "u": "4"}},
			{a: "", c: "", want: map[string]string{"w": unset, "v": unset, "u": unset}},
			// A `default` is what the feature holds where no subsetter is determined, and yields to one that is.
			{a: "", c: "", w: " default 5", want: map[string]string{"w": "5", "v": unset, "u": unset}},
			{a: " = 7", c: "", w: " default 5", want: map[string]string{"w": "7", "v": "7", "u": unset}},
			{a: "", c: " = 7", w: " default 5", want: map[string]string{"w": "7", "v": unset, "u": "7"}},
		} {
			for _, subsetters := range []string{form[0] + " " + form[1], form[1] + " " + form[0]} {
				src := "package test { private import ScalarValues::*; part def Box { attribute a : Integer" + tc.a + "; attribute c : Integer" + tc.c +
					"; attribute w : Integer" + tc.w + "; " + subsetters + " " + form[2] + " } }"
				for _, order := range readOrders([]string{"w", "v", "u", "c"}) {
					ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
					if err != nil {
						t.Fatalf("instantiate: %v", err)
					}
					for _, name := range order {
						fv, err := inst.GetFeatureValue(ctx, name)
						if name == "c" {
							continue
						}
						switch {
						case tc.want == nil && (!errors.Is(err, ErrMultiplicityViolation) || tc.w == "" && !strings.HasSuffix(err.Error(), apart)):
							t.Errorf("%s, read order %v: %s: %v, want a multiplicity violation ending %q", src, order, name, err, apart)
						case tc.want != nil && err != nil:
							t.Errorf("%s, read order %v: %s: %v", src, order, name, err)
						case tc.want == nil:
						case tc.want[name] == unset:
							if held := fv.HeldValue(); held.Kind != ValUndetermined && held.Kind != ValInvalid && !ctx.HoldsNoValue(held) {
								t.Errorf("%s, read order %v: %s = %s, want no value", src, order, name, FormatValue(held))
							}
						case FormatValue(fv.HeldValue()) != tc.want[name]:
							t.Errorf("%s, read order %v: %s = %s, want %s", src, order, name, FormatValue(fv.HeldValue()), tc.want[name])
						}
					}
				}
			}
		}
	}
}

// Two parts subsetting a single-valued one and naming different declared parts, stated or bound, violate its
// multiplicity on every read of the three, whichever is declared first; the parts named read as declared.
func TestRuntimeRobustnessPartSubsettersNamingDeclaredParts(t *testing.T) {
	t.Parallel()
	for _, form := range [][3]string{
		{"part v : Node :> w = p;", "part u : Node :> w = q;", ""},
		{"part v : Node :> w;", "part u : Node :> w;", "bind v = p; bind u = q;"},
	} {
		for _, w := range []string{"part w : Node [1];", "part w : Node;", "part w : Node [0..1];", "ref part w : Node;", "ref part w : Node [1];"} {
			for i, subsetters := range []string{form[0] + " " + form[1], form[1] + " " + form[0]} {
				want := [][2]string{{"u", "v"}, {"v", "u"}}[i]
				wantText := want[0] + " states a value other than the one " + want[1] + " gives w, which holds at most one"
				src := "package test { part def Node; part def Box { part p : Node; part q : Node; " + w + " " + subsetters + " " + form[2] + " } }"
				for _, order := range readOrders([]string{"w", "v", "u", "p"}) {
					ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
					if err != nil {
						t.Fatalf("instantiate: %v", err)
					}
					for _, name := range append(order, "q") {
						fv, err := inst.GetFeatureValue(ctx, name)
						switch {
						case name == "p" || name == "q":
							if err != nil || fv.HeldValue().Kind != ValInstance {
								t.Errorf("%s, read order %v: %s: %v", src, order, name, err)
							}
						case !errors.Is(err, ErrMultiplicityViolation) || !strings.HasSuffix(err.Error(), wantText):
							t.Errorf("%s, read order %v: %s: %v, want a multiplicity violation ending %q", src, order, name, err, wantText)
						}
					}
					p, q := inst.FeatureValues["p"].HeldValue(), inst.FeatureValues["q"].HeldValue()
					if ctx.equalValues(p, q) {
						t.Errorf("%s, read order %v: p and q hold one object", src, order)
					}
				}
			}
		}
	}
}

// Part subsetters naming one object by two names (bound whole or stated), or one an optional part holding none,
// are below a single-valued feature without a violation, in both forms, declaration orders and every read order.
func TestRuntimeRobustnessPartSubsettersNamingOneObject(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ parts, v, vWant string }{
		{"part p : Node; part q : Node; bind p = q;", "part v : Node :> w", "q"},
		{"part q : Node; part p : Node = q;", "part v : Node :> w", "q"},
		{"part p : Node [0..1]; part q : Node;", "part v : Node [0..1] :> w", ""},
	} {
		for _, form := range [][3]string{
			{tc.v + " = p;", "part u : Node :> w = q;", ""},
			{tc.v + ";", "part u : Node :> w;", "bind v = p; bind u = q;"},
		} {
			for _, w := range []string{"part w : Node [1];", "part w : Node;", "ref part w : Node;"} {
				for _, subsetters := range []string{form[0] + " " + form[1], form[1] + " " + form[0]} {
					src := "package test { part def Node; part def Box { " + tc.parts + " " + w + " " + subsetters + " " + form[2] + " } }"
					for _, order := range readOrders([]string{"w", "v", "u"}) {
						ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
						if err != nil {
							t.Fatalf("instantiate: %v", err)
						}
						for _, name := range append(order, "q") {
							if _, err := inst.GetFeatureValue(ctx, name); err != nil {
								t.Fatalf("%s, read order %v: %s: %v", src, order, name, err)
							}
						}
						q := inst.FeatureValues["q"].HeldValue()
						for name, want := range map[string]string{"w": "q", "u": "q", "v": tc.vWant} {
							got := elementsOf(inst.FeatureValues[name].HeldValue())
							if want == "" && len(got) != 0 || want != "" && (len(got) != 1 || !ctx.equalValues(got[0], q)) {
								t.Errorf("%s, read order %v: %s = %s, want %q", src, order, name, FormatValue(inst.FeatureValues[name].HeldValue()), want)
							}
						}
					}
				}
			}
		}
	}
}

// A value written to an optional subsetter of a feature with a `default` is held by that feature in
// place of the default, whichever was read before the write and whichever is read after.
func TestRuntimeRobustnessWriteToAnOptionalSubsetterBelowADefault(t *testing.T) {
	t.Parallel()
	for _, tc := range [][2]string{{"[0..1]", "[0..1]"}, {"", "[0..1]"}, {"[0..1]", "[*]"}, {"[*]", "[0..1]"}} {
		src := "package test { part def Node; part def Box { part o : Node; part z : Node; part w : Node " + tc[0] + " default z; part s : Node " + tc[1] + " :> w; } }"
		for _, before := range [][]string{{}, {"w"}, {"s"}, {"s", "w"}} {
			for _, order := range readOrders([]string{"w", "s"}) {
				ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				read := func(name string) Value {
					fv, err := inst.GetFeatureValue(ctx, name)
					if err != nil {
						t.Fatalf("w %s, s %s, read %v, s := o, read %v: %s: %v", tc[0], tc[1], before, order, name, err)
					}
					return fv.HeldValue()
				}
				for _, name := range before {
					read(name)
				}
				o := read("o")
				if err := inst.SetFeatureValue(ctx, "s", o); err != nil {
					t.Fatalf("s := o: %v", err)
				}
				for _, name := range order {
					if got := elementsOf(read(name)); len(got) != 1 || !ctx.equalValues(got[0], o) {
						t.Errorf("w %s, s %s, read %v, s := o, read %v: %s = %s, want o", tc[0], tc[1], before, order, name, FormatValue(read(name)))
					}
				}
			}
		}
	}
}

// A `default` yields to a value written below it through a feature between or to a data subsetter, and
// applies again once the subsetter is emptied, whichever was read before and between the writes.
func TestRuntimeRobustnessDefaultFollowsWhatIsWrittenBelow(t *testing.T) {
	t.Parallel()
	parts := "part w : Node [0..1] default z; part s : Node [0..1] :> w;"
	for _, tc := range []struct {
		name, body string
		writes     []string
		want       map[string]string
	}{
		{"emptied", parts, []string{""}, map[string]string{"w": "z", "s": ""}},
		{"emptied below a required feature", "part w : Node default z; part s : Node [0..1] :> w;", []string{""}, map[string]string{"w": "z", "s": ""}},
		{"emptied below a collection", "part w : Node [*] default z; part s : Node [0..1] :> w;", []string{""}, map[string]string{"w": "z", "s": ""}},
		{"an emptied collection", "part w : Node [0..1] default z; part s : Node [*] :> w;", []string{""}, map[string]string{"w": "z", "s": ""}},
		{"written, then emptied", parts, []string{"o", ""}, map[string]string{"w": "z", "s": ""}},
		{"a stated value emptied", "part w : Node [0..1] default z; part s : Node [0..1] :> w default p;", []string{""}, map[string]string{"w": "z", "s": ""}},
		{"a stated value written, then emptied", "part w : Node [0..1] default z; part s : Node [0..1] :> w default p;", []string{"o", ""}, map[string]string{"w": "z", "s": ""}},
		{"a stated value emptied below a collection", "part w : Node [*] default z; part s : Node [0..1] :> w default p;", []string{""}, map[string]string{"w": "z", "s": ""}},
		{"written, then emptied below a collection", "part w : Node [*] default z; part s : Node [0..1] :> w;", []string{"o", ""}, map[string]string{"w": "z", "s": ""}},
		{"a bound value emptied", "part w : Node [0..1] default z; part s : Node [0..1] :> w = p;", []string{""}, map[string]string{"w": "z", "s": ""}},
		{"a stated value emptied through a feature between", "part w : Node [0..1] default z; part m : Node [0..1] :> w; part s : Node [0..1] :> m default p;", []string{""}, map[string]string{"w": "z", "m": "", "s": ""}},
		{"a stated null emptied", "part w : Node [0..1] default z; part s : Node [0..1] :> w default null;", []string{""}, map[string]string{"w": "z", "s": ""}},
		{"written, then written again", parts, []string{"o", "p"}, map[string]string{"w": "p", "s": "p"}},
		{"through a feature between", "part w : Node [0..1] default z; part m : Node [0..1] :> w; part s : Node [0..1] :> m;", []string{"o"}, map[string]string{"w": "o", "m": "o", "s": "o"}},
		{"a stated data value emptied", "attribute w : Integer [0..1] default 1; attribute s : Integer [0..1] :> w default d;", []string{""}, map[string]string{"w": "one", "s": ""}},
		{"emptied below a feature stating none", "part w : Node [*]; part s : Node [0..1] :> w default p;", []string{""}, map[string]string{"w": "", "s": ""}},
		{"written, then emptied below a feature stating none", "part w : Node [*]; part s : Node [0..1] :> w default p;", []string{"o", ""}, map[string]string{"w": "", "s": ""}},
		{"a data value", "attribute w : Integer [0..1] default 1; attribute s : Integer [0..1] :> w;", []string{"d"}, map[string]string{"w": "d", "s": "d"}},
		{"a data value below a collection", "attribute w : Integer [*] default 1; attribute s : Integer [0..1] :> w;", []string{"d"}, map[string]string{"w": "d", "s": "d"}},
	} {
		src := "package test { part def Node; part def Box { part o : Node; part p : Node; part z : Node; attribute d : Integer = 2; attribute one : Integer = 1; " + tc.body + " } }"
		names := slices.Sorted(maps.Keys(tc.want))
		for _, before := range [][]string{{}, {"w"}, names} {
			for _, order := range readOrders(names) {
				ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
				if err != nil {
					t.Fatalf("%s: instantiate: %v", tc.name, err)
				}
				read := func(name string) []Value {
					fv, err := inst.GetFeatureValue(ctx, name)
					if err != nil {
						t.Fatalf("%s, read %v, written %q, read %v: %s: %v", tc.name, before, tc.writes, order, name, err)
					}
					return elementsOf(fv.HeldValue())
				}
				for _, name := range before {
					read(name)
				}
				for _, source := range tc.writes {
					value := emptySequence()
					if source != "" {
						value = read(source)[0]
					}
					if err := inst.SetFeatureValue(ctx, "s", value); err != nil {
						t.Fatalf("%s: s := %q: %v", tc.name, source, err)
					}
					// What was read before the writes is read again between them.
					for _, name := range before {
						read(name)
					}
				}
				for _, name := range order {
					got, want := read(name), []Value{}
					if tc.want[name] != "" {
						want = read(tc.want[name])
					}
					if len(got) != len(want) || len(got) == 1 && !ctx.equalValues(got[0], want[0]) {
						t.Errorf("%s, read %v, written %q, read %v: %s = %v, want what %q holds", tc.name, before, tc.writes, order, name, got, tc.want[name])
					}
				}
			}
		}
	}
}

// A value assigned to a subsetter stays beside the one its subsetted feature states or was assigned, and
// values assigned apart below a `default` of one value leave it, whichever was read before the writes.
func TestRuntimeRobustnessWriteBesideWhatTheSubsettedFeatureHolds(t *testing.T) {
	t.Parallel()
	below := " part s : Node [0..1] :> w;"
	for _, tc := range []struct {
		name, body string
		writes     [][2]string
		want       map[string]string
	}{
		{"assigned first", "part w : Node [0..1] default z;" + below, [][2]string{{"w", "p"}, {"s", "o"}}, map[string]string{"w": "!", "s": "o"}},
		{"a collection assigned first", "part w : Node [*] default z;" + below, [][2]string{{"w", "p"}, {"s", "o"}}, map[string]string{"w": "p", "s": "o"}},
		{"bound", "part w : Node [0..1] = z;" + below, [][2]string{{"s", "o"}}, map[string]string{"w": "!", "s": "o"}},
		{"a collection bound", "part w : Node [*] = z;" + below, [][2]string{{"s", "o"}}, map[string]string{"w": "z", "s": "o"}},
		{"emptied first", "part w : Node [0..1] default z;" + below, [][2]string{{"w", ""}, {"s", "o"}}, map[string]string{"w": "!", "s": "o"}},
		{"assigned below one assigned", "part w : Node [0..1] default z; part m : Node [0..1] :> w; part s : Node [0..1] :> m;", [][2]string{{"m", "p"}, {"s", "o"}}, map[string]string{"w": "!", "m": "!", "s": "o"}},
		{"emptied below one assigned", "part w : Node [0..1] default z; part m : Node [0..1] :> w; part s : Node [0..1] :> m;", [][2]string{{"s", "o"}, {"m", ""}}, map[string]string{"w": "!", "m": "!", "s": "o"}},
		{"assigned two below one assigned", "part w : Node [0..1] default z; part m : Node [0..1] :> w; part n : Node [0..1] :> m; part s : Node [0..1] :> n;", [][2]string{{"n", "p"}, {"s", "o"}}, map[string]string{"w": "!", "m": "!", "n": "!", "s": "o"}},
		{"emptied two below one assigned", "part w : Node [0..1] default z; part m : Node [0..1] :> w; part n : Node [0..1] :> m; part s : Node [0..1] :> n;", [][2]string{{"s", "o"}, {"n", ""}}, map[string]string{"w": "!", "m": "!", "n": "!", "s": "o"}},
		{"assigned apart below, then one object", "part w : Node [0..1] default z; part m : Node [0..1] :> w; part s : Node [0..1] :> m;", [][2]string{{"m", "p"}, {"s", "o"}, {"s", "p"}}, map[string]string{"w": "p", "m": "p", "s": "p"}},
		{"a collection, assigned apart below, then one object", "part w : Node [*]; part m : Node [0..1] :> w; part s : Node [0..1] :> m;", [][2]string{{"m", "p"}, {"s", "o"}, {"m", "o"}}, map[string]string{"w": "o", "m": "o", "s": "o"}},
		{"two assigned one object", "part w : Node [0..1] default z; part u : Node [0..1] :> w;" + below, [][2]string{{"s", "o"}, {"u", "o"}}, map[string]string{"w": "o", "s": "o", "u": "o"}},
		{"two assigned apart, one emptied", "part w : Node [0..1] default z; part u : Node [0..1] :> w;" + below, [][2]string{{"s", "o"}, {"u", "p"}, {"u", ""}}, map[string]string{"w": "o", "s": "o", "u": ""}},
		{"assigned one object", "part w : Node [0..1] default z;" + below, [][2]string{{"w", "o"}, {"s", "o"}}, map[string]string{"w": "o", "s": "o"}},
		{"assigned, then both emptied", "part w : Node [0..1] default z;" + below, [][2]string{{"w", ""}, {"s", "o"}, {"s", ""}}, map[string]string{"w": "", "s": ""}},
		{"a data value bound", "attribute w : Integer [0..1] = 1; attribute s : Integer [0..1] :> w;", [][2]string{{"s", "d"}}, map[string]string{"w": "!", "s": "d"}},
		{"two required assigned apart", "part w : Node default z; part u : Node :> w; part s : Node :> w;", [][2]string{{"s", "o"}, {"u", "p"}}, map[string]string{"w": "!", "s": "o", "u": "p"}},
		{"two assigned apart below a feature stating none", "part w : Node [0..1]; part u : Node [0..1] :> w;" + below, [][2]string{{"s", "o"}, {"u", "p"}}, map[string]string{"w": "!", "s": "o", "u": "p"}},
		{"a collection, two assigned apart", "part w : Node [*] default z; part u : Node [0..1] :> w;" + below, [][2]string{{"s", "o"}, {"u", "p"}}, map[string]string{"w": "p o", "s": "o", "u": "p"}},
		{"a collection, two assigned one object", "part w : Node [*] default z; part u : Node [0..1] :> w;" + below, [][2]string{{"s", "o"}, {"u", "o"}}, map[string]string{"w": "o", "s": "o", "u": "o"}},
		{"assigned one object below one assigned", "part w : Node [0..1] default z; part m : Node [0..1] :> w; part s : Node [0..1] :> m;", [][2]string{{"m", "o"}, {"s", "o"}}, map[string]string{"w": "o", "m": "o", "s": "o"}},
		{"a bound value assigned", "part w : Node [0..1] default z; part s : Node [0..1] :> w = p;", [][2]string{{"s", "o"}}, map[string]string{"w": "o", "s": "o"}},
		{"a referential feature assigned", "part w : Node [0..1] default z; ref part s : Node [0..1] :> w;", [][2]string{{"s", "o"}}, map[string]string{"w": "o", "s": "o"}},
		{"two assigned apart", "part w : Node [0..1] default z; part u : Node [0..1] :> w;" + below, [][2]string{{"s", "o"}, {"u", "p"}}, map[string]string{"w": "!", "s": "o", "u": "p"}},
	} {
		src := "package test { part def Node; part def Box { part o : Node; part p : Node; part z : Node; attribute d : Integer = 2; " + tc.body + " } }"
		names := slices.Sorted(maps.Keys(tc.want))
		for _, before := range [][]string{{}, {"w"}, names} {
			for _, order := range readOrders(names) {
				ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
				if err != nil {
					t.Fatalf("%s: instantiate: %v", tc.name, err)
				}
				where := func() string {
					return fmt.Sprintf("%s, read %v, written %v, read %v", tc.name, before, tc.writes, order)
				}
				// A feature of one value reports holding another than a feature below it was written.
				var between bool
				read := func(name string) []Value {
					fv, err := inst.GetFeatureValue(ctx, name)
					if errors.Is(err, ErrMultiplicityViolation) && (tc.want[name] == "!" || between) {
						return nil
					}
					if err != nil {
						t.Fatalf("%s: %s: %v", where(), name, err)
					}
					return elementsOf(fv.HeldValue())
				}
				for _, name := range before {
					read(name)
				}
				for _, write := range tc.writes {
					value := emptySequence()
					if write[1] != "" {
						value = read(write[1])[0]
					}
					if err := inst.SetFeatureValue(ctx, write[0], value); err != nil {
						t.Fatalf("%s: %s := %q: %v", where(), write[0], write[1], err)
					}
					// A feature read before the writes is read between them too.
					if len(before) > 0 {
						between = true
						read("w")
						between = false
					}
				}
				for _, name := range order {
					got := read(name)
					if tc.want[name] == "!" {
						if got != nil {
							t.Errorf("%s: %s = %v, want a multiplicity violation", where(), name, got)
						}
						continue
					}
					var want []Value
					for _, held := range strings.Fields(tc.want[name]) {
						want = append(want, read(held)...)
					}
					if !slices.EqualFunc(got, want, ctx.equalValues) {
						t.Errorf("%s: %s = %v, want what %q holds", where(), name, got, tc.want[name])
					}
				}
			}
		}
	}
}

// Values written apart below a feature of one value are reported naming the feature read and the two holding them,
// and a feature between the two as the failed read of the one it subsets.
func TestRuntimeRobustnessValuesWrittenApartAreNamed(t *testing.T) {
	t.Parallel()
	chain := "part w : Node [0..1] default z; part m : Node [0..1] :> w; part n : Node [0..1] :> m; part s : Node [0..1] :> n;"
	for _, tc := range []struct {
		name, body string
		writes     [][2]string
		want       map[string]string
	}{
		{"assigned", "part w : Node [0..1] default z; part s : Node [0..1] :> w;", [][2]string{{"w", "p"}, {"s", "o"}}, map[string]string{"w": "w holds p, s holds o"}},
		{"bound", "part w : Node [0..1] = z; part s : Node [0..1] :> w;", [][2]string{{"s", "o"}}, map[string]string{"w": "w holds z, s holds o"}},
		{"a data value bound", "attribute w : Integer [0..1] = 1; attribute s : Integer [0..1] :> w;", [][2]string{{"s", "d"}}, map[string]string{"w": "w holds 1, s holds 2"}},
		{"two below", "part w : Node default z; part u : Node :> w; part s : Node :> w;", [][2]string{{"s", "o"}, {"u", "p"}}, map[string]string{"w": "u holds p, s holds o"}},
		{"two levels below", chain, [][2]string{{"n", "p"}, {"s", "o"}}, map[string]string{"w": "n holds p, s holds o", "m": "n holds p, s holds o", "n": "n holds p, s holds o"}},
		{"emptied two below", chain, [][2]string{{"s", "o"}, {"n", ""}}, map[string]string{"w": "n holds nothing, s holds o", "m": "n holds nothing, s holds o", "n": "n holds nothing, s holds o"}},
		{"emptied between", chain, [][2]string{{"s", "o"}, {"m", ""}}, map[string]string{"w": "m holds nothing, s holds o", "m": "m holds nothing, s holds o", "n": "subsetted feature m of n: feature value Box.m: multiplicity violation: m holds nothing, s holds o"}},
	} {
		src := "package test { part def Node; part def Box { part o : Node; part p : Node; part z : Node; attribute d : Integer = 2; " + tc.body + " } }"
		names := slices.Sorted(maps.Keys(tc.want))
		for _, order := range readOrders(names) {
			ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
			if err != nil {
				t.Fatalf("%s: instantiate: %v", tc.name, err)
			}
			for _, write := range tc.writes {
				value := emptySequence()
				if write[1] != "" {
					source, err := inst.GetFeatureValue(ctx, write[1])
					if err != nil {
						t.Fatalf("%s: %s: %v", tc.name, write[1], err)
					}
					value = source.HeldValue()
				}
				if err := inst.SetFeatureValue(ctx, write[0], value); err != nil {
					t.Fatalf("%s: %s := %q: %v", tc.name, write[0], write[1], err)
				}
			}
			for _, name := range order {
				want := tc.want[name]
				if !strings.HasPrefix(want, "subsetted feature") {
					want = "feature value Box." + name + ": multiplicity violation: " + want
				}
				if _, err := inst.GetFeatureValue(ctx, name); !errors.Is(err, ErrMultiplicityViolation) || err.Error() != want {
					t.Errorf("%s, read %v: %s: %v, want %q", tc.name, order, name, err, want)
				}
			}
		}
	}
}

// A collection read while two values are written apart below it reads what a later write leaves there.
func TestRuntimeRobustnessCollectionAboveValuesWrittenApartFollowsTheRepair(t *testing.T) {
	for _, tc := range []struct {
		name, body, readFirst string
		repair                [2]string
		want                  string
	}{
		{"the lower assigned the upper's", "part w : Node [*];", "w", [2]string{"s", "p"}, "p"},
		{"the lower emptied", "part w : Node [*];", "w", [2]string{"s", ""}, "p"},
		{"the upper assigned the lower's", "part w : Node [*];", "w", [2]string{"m", "o"}, "o"},
		{"the upper read too", "part w : Node [*];", "m w", [2]string{"s", "p"}, "p"},
		{"beside a default", "part w : Node [*] default z;", "w", [2]string{"s", "p"}, "p"},
	} {
		src := "package test { part def Node; part def Box { part o : Node; part p : Node; part z : Node; " + tc.body +
			" part m : Node [0..1] :> w; part s : Node [0..1] :> m; } }"
		ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
		if err != nil {
			t.Fatalf("%s: instantiate: %v", tc.name, err)
		}
		held := func(name string) []Value {
			fv, err := inst.GetFeatureValue(ctx, name)
			if err != nil {
				t.Fatalf("%s: %s: %v", tc.name, name, err)
			}
			return elementsOf(fv.HeldValue())
		}
		write := func(name, source string) {
			value := emptySequence()
			if source != "" {
				value = held(source)[0]
			}
			if err := inst.SetFeatureValue(ctx, name, value); err != nil {
				t.Fatalf("%s: %s := %q: %v", tc.name, name, source, err)
			}
		}
		write("m", "p")
		write("s", "o")
		for _, name := range strings.Fields(tc.readFirst) {
			if name == "w" {
				if got := held("w"); !slices.EqualFunc(got, held("p"), ctx.equalValues) {
					t.Errorf("%s: w = %v while written apart, want what p holds", tc.name, got)
				}
			} else if _, err := inst.GetFeatureValue(ctx, name); !errors.Is(err, ErrMultiplicityViolation) {
				t.Errorf("%s: %s: %v, want a multiplicity violation", tc.name, name, err)
			}
		}
		write(tc.repair[0], tc.repair[1])
		if got := held("w"); !slices.EqualFunc(got, held(tc.want), ctx.equalValues) {
			t.Errorf("%s: w = %v after the repair, want what %s holds", tc.name, got, tc.want)
		}
	}
}

// Naming the values written apart leaves a large collection of the same object unlisted.
func TestRuntimeRobustnessValuesWrittenApartLeaveALargeCollectionUnlisted(t *testing.T) {
	src := `package test { part def Node; part def Box { part o : Node; part p : Node; part many : Node [1000000000];
		part w : Node [0..1]; part s : Node [0..1] :> w; } }`
	ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	if _, err := inst.GetFeatureValue(ctx, "many"); err != nil {
		t.Fatalf("many: %v", err)
	}
	for _, write := range [][2]string{{"w", "p"}, {"s", "o"}} {
		source, err := inst.GetFeatureValue(ctx, write[1])
		if err != nil {
			t.Fatalf("%s: %v", write[1], err)
		}
		if err := inst.SetFeatureValue(ctx, write[0], source.HeldValue()); err != nil {
			t.Fatalf("%s := %s: %v", write[0], write[1], err)
		}
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err = inst.GetFeatureValue(ctx, "w")
	runtime.ReadMemStats(&after)
	if want := "feature value Box.w: multiplicity violation: w holds p, s holds o"; err == nil || err.Error() != want {
		t.Fatalf("w: %v, want %q", err, want)
	}
	if grown := after.TotalAlloc - before.TotalAlloc; grown > 64<<20 {
		t.Errorf("reading w allocated %d bytes", grown)
	}
}

// TestRuntimeRobustnessSubsetterReadAndWriteOrders reads a required feature and its subsetters around writes, in
// each order: bound to the feature itself, a bound value written, a sibling written, an optional one stating `()`.
func TestRuntimeRobustnessSubsetterReadAndWriteOrders(t *testing.T) {
	const head = "package test { private import ScalarValues::*; part def Node; part def Box { part o : Node; part y : Node; "
	build := func(t *testing.T, body string) (*Context, *Instance) {
		t.Helper()
		ctx, inst, err := instantiateWithLibraries(t, head+body+" } }", "test::Box")
		if err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		return ctx, inst
	}
	read := func(t *testing.T, ctx *Context, inst *Instance, name string) Value {
		t.Helper()
		fv, err := inst.GetFeatureValue(ctx, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return fv.HeldValue()
	}
	same := func(t *testing.T, ctx *Context, inst *Instance, order []string, want string) {
		t.Helper()
		for _, name := range order {
			if got, held := read(t, ctx, inst, name), read(t, ctx, inst, want); !ctx.equalValues(got, held) {
				t.Errorf("read order %v: %s = %s, want %s, %s", order, name, FormatValue(got), want, FormatValue(held))
			}
		}
	}
	t.Run("bound to the feature it subsets", func(t *testing.T) {
		for _, body := range []string{"part w : Node; part v : Node :> w; bind v = w;", "part w : Node; part v : Node :> w = w;"} {
			for _, order := range readOrders([]string{"v", "w"}) {
				ctx, inst := build(t, body)
				same(t, ctx, inst, order, "w")
			}
		}
	})
	t.Run("bound value written", func(t *testing.T) {
		ctx, inst := build(t, "attribute r : Integer := 4; attribute w : Integer = 3; attribute v : Integer :> w; bind v = r;")
		for _, write := range []int64{4, 3, 4, 3} {
			value := Value{Kind: ValConst, Const: semantics.Value{Kind: semantics.ValInt, Int: write}}
			if err := inst.SetFeatureValue(ctx, "r", value); err != nil {
				t.Fatalf("r := %d: %v", write, err)
			}
			for _, name := range []string{"v", "w", "v"} {
				_, err := inst.GetFeatureValue(ctx, name)
				if refused := write != 3; refused != errors.Is(err, ErrSubsettingViolation) || !refused && err != nil {
					t.Errorf("after r := %d: %s: %v, want refused = %t", write, name, err, refused)
				}
			}
		}
	})
	t.Run("subsetter written beside another", func(t *testing.T) {
		names := []string{"w", "v", "u"}
		for _, before := range readOrders(names) {
			ctx, inst := build(t, "part w : Node; part v : Node :> w; part u : Node :> w;")
			for _, name := range before {
				read(t, ctx, inst, name)
			}
			if err := inst.SetFeatureValue(ctx, "v", read(t, ctx, inst, "o")); err != nil {
				t.Fatalf("v := o: %v", err)
			}
			same(t, ctx, inst, before, "o")
		}
	})
	t.Run("optional subsetter stating no value first", func(t *testing.T) {
		names := []string{"w", "v", "t"}
		for _, order := range readOrders(names) {
			ctx, inst := build(t, "part w : Node; part t : Node [0..1] :> w = (); part v : Node :> w = y;")
			for _, name := range order {
				read(t, ctx, inst, name)
			}
			same(t, ctx, inst, []string{"w", "v"}, "y")
			if got := elementsOf(read(t, ctx, inst, "t")); len(got) != 0 {
				t.Errorf("read order %v: t holds %d values, want none", order, len(got))
			}
		}
	})
}
