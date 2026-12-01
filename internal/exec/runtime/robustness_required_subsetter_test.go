package runtime

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestRuntimeRobustnessRequiredSubsetter reads features holding one value with required features
// subsetting them, as each kind of usage stating one value and stating none, in every read order.
func TestRuntimeRobustnessRequiredSubsetter(t *testing.T) {
	// Rule: a feature holds what the features subsetting it hold, in every read order: one held to a single value (stated,
	// inherited from what it subsets, or implicit for an attribute, item, part or port) shares it with them, any other adds theirs to its own.
	shapes := []struct {
		name     string
		features []string
		values   int
		ring     bool
	}{
		{name: "required", features: []string{"w", "v :> w"}, values: 1},
		{name: "required_required", features: []string{"w", "v :> w", "u :> v"}, values: 1},
		{name: "required_required_required", features: []string{"w", "v :> w", "u :> v", "s :> u"}, values: 1},
		{name: "two_required", features: []string{"w", "a :> w", "b :> w"}, values: 1},
		{name: "two_required_under_a_required", features: []string{"w", "v :> w", "a :> v", "b :> v"}, values: 1},
		{name: "required_optional_required", features: []string{"w", "a [0..1] :> w", "v :> a"}, values: 1},
		{name: "diamond", features: []string{"w", "a :> w", "b :> w", "v :> a, b"}, values: 1},
		{name: "diamond_above_a_required", features: []string{"w", "a :> w", "b :> w", "v :> a, b", "u :> v"}, values: 1},
		{name: "under_many", features: []string{"pool [*]", "w :> pool", "v :> w"}, values: 1},
		{name: "two_under_many", features: []string{"pool [*]", "w :> pool", "v :> pool"}, values: 2},
		{name: "ring", features: []string{"w :> v", "v :> w"}, values: 1, ring: true},
		{name: "ring_of_three", features: []string{"w :> u", "v :> w", "u :> v"}, values: 1, ring: true},
		{name: "beside_an_unrelated_one", features: []string{"w", "v :> w", "other"}, values: 2},
	}
	// implicit marks the kinds whose usages stating no multiplicity are [1..1] (SysML v2 §7.6.3); the others are 0..*.
	kinds := []struct {
		name, keyword, typed, ends string
		implicit                   bool
	}{
		{name: "parts", keyword: "part", typed: " : Node", ends: ";", implicit: true},
		{name: "parts_with_bodies", keyword: "part", typed: " : Node", ends: " { attribute n : ScalarValues::Integer = 1; }", implicit: true},
		{name: "items", keyword: "item", typed: " : Ping", ends: ";", implicit: true},
		{name: "ports", keyword: "port", typed: " : Wire", ends: ";", implicit: true},
		{name: "attributes", keyword: "attribute", typed: " : Tag", ends: ";", implicit: true},
		{name: "connections", keyword: "interface", ends: " connect operator.outp to system.inp;"},
		{name: "actions", keyword: "action", typed: " : Act", ends: ";"},
		{name: "states", keyword: "state", typed: " : Mode", ends: ";"},
		{name: "occurrences", keyword: "occurrence", typed: " : Event", ends: ";"},
	}
	for _, kind := range kinds {
		for _, shape := range shapes {
			for _, stated := range []string{"bare", "one"} {
				one := stated == "one"
				t.Run(kind.name+"/"+stated+"/"+shape.name, func(t *testing.T) {
					var body strings.Builder
					body.WriteString(`
	package test {
		item def Ping;
		port def Wire { in item request : Ping; }
		part def Node;
		action def Act;
		state def Mode;
		occurrence def Event;
		attribute def Tag;
		part def Box {
			part system { port inp : Wire; }
			part operator { port outp : ~Wire; }
`)
					var names []string
					subsetted := map[string][]string{}
					// own counts the values a shape stating no single value makes: one for each feature stating no multiplicity.
					want, own := shape.values, 0
					for i, feature := range shape.features {
						declared, above, subsets := strings.Cut(feature, " :> ")
						name, many, _ := strings.Cut(declared, " ")
						if many == "" {
							own++
							if one {
								many = "[1]"
							}
						} else if i == 0 && !one {
							want = 0
						}
						names = append(names, name)
						fmt.Fprintf(&body, "\t\t\t%s %s%s", kind.keyword, name, kind.typed)
						if many != "" {
							body.WriteString(" " + many)
						}
						if subsets {
							body.WriteString(" :> " + above)
							subsetted[name] = strings.Split(above, ", ")
						}
						body.WriteString(kind.ends + "\n")
					}
					if !one && !shape.ring && (!kind.implicit || want == 0) {
						want = own
					}
					src := body.String() + "\t\t}\n\t}"
					for _, order := range readOrders(names) {
						ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
						if err != nil {
							t.Fatalf("instantiate: %v", err)
						}
						held := map[string][]string{}
						var all []string
						for _, name := range order {
							fv, err := inst.GetFeatureValue(ctx, name)
							if err != nil {
								t.Fatalf("read order %v: %s: %v", order, name, err)
							}
							for _, elem := range elementsOf(fv.HeldValue()) {
								held[name] = append(held[name], FormatValue(elem))
							}
							slices.Sort(held[name])
							all = append(all, held[name]...)
						}
						slices.Sort(all)
						if made := len(slices.Compact(all)); made != want {
							t.Errorf("read order %v: %d values in %v, want %d", order, made, held, want)
						}
						for name, above := range subsetted {
							if len(held[name]) == 0 {
								t.Errorf("read order %v: %s holds nothing", order, name)
							}
							for _, pool := range above {
								for _, value := range held[name] {
									if !slices.Contains(held[pool], value) {
										t.Errorf("read order %v: %s = %v outside %s = %v", order, name, held[name], pool, held[pool])
									}
								}
							}
						}
					}
				})
			}
		}
	}
	// A referential feature makes no value of its own, so it holds only what the features subsetting it hold.
	for _, referential := range []struct {
		name, body string
		subsetted  map[string]string
	}{
		{name: "required", body: "ref part w : Node; part v : Node :> w;", subsetted: map[string]string{"v": "w"}},
		{name: "two_required", body: "ref part w : Node; part a : Node :> w; part b : Node :> w;", subsetted: map[string]string{"a": "w", "b": "w"}},
		{name: "optional", body: "ref part w : Node [0..1]; part v : Node :> w;", subsetted: map[string]string{"v": "w"}},
		{name: "required_under_optional", body: "ref part w : Node; part m : Node [0..1] :> w; part v : Node :> m;",
			subsetted: map[string]string{"v": "m", "m": "w"}},
		{name: "action_stating_no_multiplicity", body: "ref action w : Act; action v : Act :> w;", subsetted: map[string]string{"v": "w"}},
	} {
		t.Run("referential/"+referential.name, func(t *testing.T) {
			src := "package test { part def Node; action def Act; part def Box { " + referential.body + " } }"
			names := []string{"w"}
			for name := range referential.subsetted {
				names = append(names, name)
			}
			slices.Sort(names)
			for _, order := range readOrders(names) {
				ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				held := map[string]string{}
				for _, name := range order {
					fv, err := inst.GetFeatureValue(ctx, name)
					if err != nil {
						t.Fatalf("read order %v: %s: %v", order, name, err)
					}
					held[name] = FormatValue(fv.HeldValue())
				}
				for name, above := range referential.subsetted {
					if !strings.HasPrefix(held[name], "instance(") || held[name] != held[above] {
						t.Errorf("read order %v: %s = %s, %s = %s, want one object", order, name, held[name], above, held[above])
					}
				}
			}
		})
	}
	// An optional feature valued by an optional subsetter holds what the required one below that holds.
	t.Run("optional_valued_by_an_optional_subsetter_over_a_required_one", func(t *testing.T) {
		const src = `
	package test {
		part def Node;
		part def Box {
			part pool : Node [0..1] = s;
			part s [0..1] subsets pool;
			part t [1] subsets s;
		}
	}`
		for _, order := range readOrders([]string{"pool", "s", "t"}) {
			ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			held := map[string]string{}
			for _, name := range order {
				fv, err := inst.GetFeatureValue(ctx, name)
				if err != nil {
					t.Fatalf("read order %v: %s: %v", order, name, err)
				}
				held[name] = FormatValue(fv.HeldValue())
			}
			if held["pool"] != held["t"] || held["s"] != held["t"] {
				t.Errorf("read order %v: %v, want one object", order, held)
			}
		}
	})
	// Features sharing one value type it by each of their types: unrelated ones classify the one value
	// (KerML 1.0 §7.3.2.5), disjoint types are an error of the model.
	for _, body := range []string{
		"part w : Node; part a : A :> w; part b : B :> w;",
		"part w; part a : A :> w; part b : B :> w;",
		"part w : Node; part a : A :> w; part b : B :> w; part c : C :> b;",
	} {
		t.Run("unrelated_types/"+body, func(t *testing.T) {
			src := `package test { private import ScalarValues::*; part def Node;
				part def A { attribute p : Integer = 1; } part def B { attribute q : Integer = 2; } part def C { attribute r : Integer = 3; }
				part def Box { ` + body + ` } }`
			feats := []string{"w", "a", "b"}
			members := map[string]int64{"p": 1, "q": 2}
			if strings.Contains(body, "part c") {
				feats, members["r"] = append(feats, "c"), 3
			}
			for _, order := range readOrders(feats) {
				ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				var one int64
				for _, name := range append(slices.Clone(order), order...) {
					fv, err := inst.GetFeatureValue(ctx, name)
					if err != nil {
						t.Fatalf("read order %v: %s: %v", order, name, err)
					}
					id, ok := fv.HeldValue().Object()
					if !ok || one != 0 && id != one {
						t.Fatalf("read order %v: %s = %s, want the one object %d", order, name, FormatValue(fv.HeldValue()), one)
					}
					one = id
				}
				for member, want := range members {
					fv, err := ctx.instances[one].GetFeatureValue(ctx, member)
					if err != nil || FormatValue(fv.HeldValue()) != strconv.FormatInt(want, 10) {
						t.Errorf("read order %v: %s of the one object = %v, %v; want %d", order, member, fv.HeldValue(), err, want)
					}
				}
			}
		})
	}
	for _, shared := range []struct {
		name, decls, body, read string
		want                    error
		wantText                string
	}{
		{name: "declared_disjoint_types", decls: "part def A :> Node; part def D :> Node disjoint from A;",
			body: "part w : Node; part a : A :> w; part d : D :> w;", read: "d", want: ErrTypeMismatch},
		// A type disjoint from one the shared value was classified by since is refused as one disjoint from its own.
		{name: "disjoint_from_an_added_classifier", decls: "part def A; part def B; part def C disjoint from B;",
			body: "part w; part a : A :> w; part b : B :> w; part c : C :> w;", read: "b c", want: ErrTypeMismatch},
		{name: "performance_and_object", decls: "part def A :> Node; action def Act;", body: "part w : Node; part a : A :> w; action p : Act [1] :> w;",
			read: "p", want: ErrTypeMismatch},
		{name: "lower_bound_above_the_subsetted_upper", decls: "part def A :> Node;", body: "part w : Node [1]; part a : A [2] :> w;",
			read: "w", want: ErrMultiplicityViolation},
	} {
		t.Run(shared.name, func(t *testing.T) {
			src := "package test { part def Node; " + shared.decls + " part def Box { " + shared.body + " } }"
			names := strings.Fields(strings.NewReplacer("part ", " ", "action ", " ").Replace(shared.body))
			var feats []string
			for i, word := range names {
				if i == 0 || strings.HasSuffix(names[i-1], ";") {
					feats = append(feats, word)
				}
			}
			for _, order := range readOrders(feats) {
				ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				// One of the features named by read is refused: which one, of several, is the one read last.
				refused := strings.Fields(shared.read)
				for range 2 {
					var last error
					for _, name := range order {
						_, err := inst.GetFeatureValue(ctx, name)
						if slices.Contains(refused, name) && err != nil {
							last = err
						}
					}
					if !errors.Is(last, shared.want) || last != nil && !strings.Contains(last.Error(), shared.wantText) {
						t.Errorf("read order %v: %s: %v, want %v %s", order, shared.read, last, shared.want, shared.wantText)
					}
				}
			}
		})
	}
}
