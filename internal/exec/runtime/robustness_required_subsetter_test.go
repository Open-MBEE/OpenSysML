package runtime

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// TestRuntimeRobustnessRequiredSubsetter reads features holding one value with required features
// subsetting them, as parts and as connections, in every read order.
func TestRuntimeRobustnessRequiredSubsetter(t *testing.T) {
	// Rule: a feature holding a single value shares it with the required features subsetting it, at any
	// depth and through optional ones, so no feature holds a value outside one it subsets.
	shapes := []struct {
		name     string
		features []string
		values   int
	}{
		{name: "required", features: []string{"w", "v :> w"}, values: 1},
		{name: "required_required", features: []string{"w", "v :> w", "u :> v"}, values: 1},
		{name: "required_required_required", features: []string{"w", "v :> w", "u :> v", "s :> u"}, values: 1},
		{name: "two_required", features: []string{"w", "a :> w", "b :> w"}, values: 1},
		{name: "two_required_under_a_required", features: []string{"w", "v :> w", "a :> v", "b :> v"}, values: 1},
		{name: "required_optional_required", features: []string{"w", "a [0..1] :> w", "v :> a"}, values: 1},
		{name: "diamond", features: []string{"w", "a :> w", "b :> w", "v :> a, b"}, values: 1},
		{name: "under_many", features: []string{"pool [*]", "w :> pool", "v :> w"}, values: 1},
		{name: "two_under_many", features: []string{"pool [*]", "w :> pool", "v :> pool"}, values: 2},
		{name: "ring", features: []string{"w :> v", "v :> w"}, values: 1},
		{name: "ring_of_three", features: []string{"w :> u", "v :> w", "u :> v"}, values: 1},
		{name: "beside_an_unrelated_one", features: []string{"w", "v :> w", "other"}, values: 2},
	}
	kinds := []struct{ name, keyword, typed, ends string }{
		{name: "parts", keyword: "part", typed: " : Node", ends: ";"},
		{name: "parts_with_bodies", keyword: "part", typed: " : Node", ends: " { attribute n : ScalarValues::Integer = 1; }"},
		{name: "connections", keyword: "interface", ends: " connect operator.outp to system.inp;"},
	}
	for _, kind := range kinds {
		for _, shape := range shapes {
			t.Run(kind.name+"/"+shape.name, func(t *testing.T) {
				var body strings.Builder
				body.WriteString(`
	package test {
		item def Ping;
		port def Wire { in item request : Ping; }
		part def Node;
		part def Box {
			part system { port inp : Wire; }
			part operator { port outp : ~Wire; }
`)
				var names []string
				subsetted := map[string][]string{}
				for _, feature := range shape.features {
					declared, above, subsets := strings.Cut(feature, " :> ")
					name, many, _ := strings.Cut(declared, " ")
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
				src := body.String() + "\t\t}\n\t}"
				for _, order := range readOrders(names) {
					ctx, inst, err := instantiateInSource(t, src, "test::Box")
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
					if made := len(slices.Compact(all)); made != shape.values {
						t.Errorf("read order %v: %d values in %v, want %d", order, made, held, shape.values)
					}
					for name, above := range subsetted {
						if len(held[name]) != 1 {
							t.Errorf("read order %v: %s = %v, want one value", order, name, held[name])
							continue
						}
						for _, pool := range above {
							if !slices.Contains(held[pool], held[name][0]) {
								t.Errorf("read order %v: %s = %v outside %s = %v", order, name, held[name], pool, held[pool])
							}
						}
					}
				}
			})
		}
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
			ctx, inst, err := instantiateInSource(t, src, "test::Box")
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
}
