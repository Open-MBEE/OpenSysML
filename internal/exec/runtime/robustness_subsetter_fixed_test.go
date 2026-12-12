package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// A required single-valued feature subsetting one stating a value holds it where its own source is unset, in
// every read order, as does a binding's other end; it holds none where no one value is fixed above it.
func TestRuntimeRobustnessRequiredSubsetterOfAStatedValue(t *testing.T) {
	t.Parallel()
	const unset = "no value"
	for i, form := range []string{
		"attribute v : Integer %s :> w = r;",
		"attribute v : Integer %s :> w; bind v = r;",
		"ref attribute v : Integer %s :> w; bind v = r;",
	} {
		for _, tc := range []struct{ w, mult, r, v string }{
			{w: " = 3", mult: "[1]", r: unset, v: "3"},
			{w: "", mult: "[1]", r: unset, v: unset},
			{w: " = 3", mult: "[0..1]", r: unset, v: unset},
			{w: " [*] = (3, 4)", mult: "[1]", r: unset, v: unset},
		} {
			src := "package test { private import ScalarValues::*; part def Box { attribute w : Integer" + tc.w + "; attribute r : Integer; " +
				strings.Replace(form, "%s", tc.mult, 1) + " } }"
			for _, order := range readOrders([]string{"w", "v", "r"}) {
				ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				for _, name := range order {
					fv, err := inst.GetFeatureValue(ctx, name)
					if err != nil {
						t.Errorf("%s, read order %v: %s: %v", src, order, name, err)
						continue
					}
					want, ok := map[string]string{"v": tc.v, "r": tc.r}[name]
					if name == "r" && i > 0 {
						want = tc.v
					}
					held := fv.HeldValue()
					switch {
					case !ok:
					case want == unset:
						if held.Kind != ValUndetermined && held.Kind != ValInvalid && !ctx.HoldsNoValue(held) {
							t.Errorf("%s, read order %v: %s = %s, want no value", src, order, name, FormatValue(held))
						}
					case FormatValue(held) != want:
						t.Errorf("%s, read order %v: %s = %s, want %s", src, order, name, FormatValue(held), want)
					}
				}
			}
		}
	}
}

// Part subsetters stating or bound to attributes of different values report the multiplicity violation of
// the feature they subset, in either declaration order and every read order.
func TestRuntimeRobustnessPartSubsettersNamingAttributes(t *testing.T) {
	for _, form := range [][3]string{
		{"part v :> w = p;", "part u :> w = q;", ""},
		{"part v :> w;", "part u :> w;", "bind v = p; bind u = q;"},
	} {
		for _, subsetters := range []string{form[0] + " " + form[1], form[1] + " " + form[0]} {
			src := "package test { private import ScalarValues::*; part def Box { attribute p : Integer = 1; attribute q : Integer = 2; part w [1]; " +
				subsetters + " " + form[2] + " } }"
			for _, order := range readOrders([]string{"w", "v", "u"}) {
				ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				for _, name := range order {
					if _, err := inst.GetFeatureValue(ctx, name); !errors.Is(err, ErrMultiplicityViolation) || !strings.HasSuffix(err.Error(), "which holds at most one") {
						t.Errorf("%s, read order %v: %s: %v, want a multiplicity violation", src, order, name, err)
					}
				}
			}
		}
	}
}

// One of two required part subsetters stating or bound to a declared part gives the feature they subset that
// part, which the other holds too, whichever is declared first and in every read order.
func TestRuntimeRobustnessPartSubsetterNamingADeclaredPartLeads(t *testing.T) {
	t.Parallel()
	for _, form := range [][2]string{
		{"part %s : Node :> w = %s;", ""},
		{"part %s : Node :> w;", "bind %s = %s;"},
	} {
		for _, tc := range [][4]string{{"v", "p", "u", "q"}, {"u", "q", "v", "p"}} {
			naming, named, other, apart := tc[0], tc[1], tc[2], tc[3]
			stating := strings.Replace(strings.Replace(form[0], "%s", naming, 1), "%s", named, 1)
			making := "part " + other + " : Node :> w;"
			binding := strings.Replace(strings.Replace(form[1], "%s", naming, 1), "%s", named, 1)
			for _, subsetters := range []string{stating + " " + making, making + " " + stating} {
				src := "package test { part def Node; part def Box { part p : Node; part q : Node; part w : Node [1]; " + subsetters + " " + binding + " } }"
				for _, order := range readOrders([]string{"w", "v", "u", named}) {
					ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
					if err != nil {
						t.Fatalf("instantiate: %v", err)
					}
					for _, name := range append(order, apart) {
						if _, err := inst.GetFeatureValue(ctx, name); err != nil {
							t.Fatalf("%s, read order %v: %s: %v", src, order, name, err)
						}
					}
					one := inst.FeatureValues[named].HeldValue()
					for _, name := range []string{"w", "v", "u"} {
						if got := inst.FeatureValues[name].HeldValue(); !ctx.equalValues(got, one) {
							t.Errorf("%s, read order %v: %s = %s, want %s's %s", src, order, name, FormatValue(got), named, FormatValue(one))
						}
					}
					if ctx.equalValues(inst.FeatureValues[apart].HeldValue(), one) {
						t.Errorf("%s, read order %v: %s holds %s's object", src, order, apart, named)
					}
				}
			}
		}
	}
}

// Two data features stating or bound to attributes the model leaves unset leave the optional feature they
// subset open, with no second value, in the stated, bound and reference forms and every read order.
func TestRuntimeRobustnessOptionalFeatureAboveUnsetBoundSubsetters(t *testing.T) {
	t.Parallel()
	for _, form := range []string{
		"attribute %s : Integer :> w = %s;",
		"attribute %s : Integer :> w; bind %[1]s = %s;",
		"ref attribute %s : Integer :> w; bind %[1]s = %s;",
	} {
		v, u := fmt.Sprintf(form, "v", "a"), fmt.Sprintf(form, "u", "c")
		for _, subsetters := range []string{v + " " + u, u + " " + v} {
			src := "package test { private import ScalarValues::*; part def Box { attribute a : Integer; attribute c : Integer; attribute w : Integer [0..1]; " +
				subsetters + " } }"
			for _, order := range readOrders([]string{"w", "v", "u", "a"}) {
				ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				for _, name := range order {
					fv, err := inst.GetFeatureValue(ctx, name)
					if err != nil {
						t.Errorf("%s, read order %v: %s: %v", src, order, name, err)
						break
					}
					if open := ctx.leftOpen(fv); !open && (name == "w" || len(elementsOf(fv.HeldValue())) != 0) {
						t.Errorf("%s, read order %v: %s = %s, want it left open", src, order, name, FormatValue(fv.HeldValue()))
					}
				}
			}
		}
	}
}

// A part bound to an attribute gives the feature of one value it subsets that attribute's value, and with it
// the part beside it stating none, whichever is declared and read first.
func TestRuntimeRobustnessPartSubsetterBoundToAnAttributeLeads(t *testing.T) {
	t.Parallel()
	for _, subsetters := range []string{"part v :> w; part u :> w;", "part u :> w; part v :> w;"} {
		src := "package test { private import ScalarValues::*; part def Box { attribute p : Integer = 1; part w [1]; " +
			subsetters + " bind v = p; } }"
		for _, order := range readOrders([]string{"w", "v", "u", "p"}) {
			ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			for _, name := range order {
				fv, err := inst.GetFeatureValue(ctx, name)
				if err != nil {
					t.Fatalf("%s, read order %v: %s: %v", src, order, name, err)
				}
				if got := FormatValue(fv.HeldValue()); got != "1" {
					t.Errorf("%s, read order %v: %s = %s, want 1", src, order, name, got)
				}
			}
		}
	}
}
