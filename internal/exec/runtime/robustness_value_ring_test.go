package runtime

import (
	"errors"
	"strings"
	"testing"
)

// TestRuntimeRobustnessValueRing exercises part features of a definition valued by each
// other in a ring: each read is the cyclic feature value error, whichever feature is read
// first and however the object is reached, and features valued in a line still read.
func TestRuntimeRobustnessValueRing(t *testing.T) {
	t.Run("ring_of_two_is_cyclic_in_either_read_order", testValueRingOfTwo)
	t.Run("ring_of_three_is_cyclic_in_every_read_order", testValueRingOfThree)
	t.Run("ring_read_from_an_instantiated_definition_is_cyclic", testValueRingOnInstantiatedDefinition)
	t.Run("features_valued_in_a_line_are_not_cyclic", testValueLineReads)
}

const valueRingFixture = `package P {
	part def Node;
	part def Two {
		part a : Node [*] = b;
		part b : Node [*] = a;
	}
	part def Three {
		part a : Node [*] = b;
		part b : Node [*] = c;
		part c : Node [*] = a;
	}
	part def Line {
		part x : Node;
		part held : Node [*] = x;
		part also : Node [*] = held;
	}
	part two : Two;
	part three : Three;
	part line : Line;
}`

// wantValueRingCycle checks that err is the cyclic feature value error closing on feature.
func wantValueRingCycle(t *testing.T, src string, err error, feature string) {
	t.Helper()
	if !errors.Is(err, ErrCyclicFeatureValue) {
		t.Fatalf("%s: err = %v; want ErrCyclicFeatureValue", src, err)
	}
	if want := "cyclic feature value dependency: " + feature; !strings.HasSuffix(err.Error(), want) {
		t.Errorf("%s: err = %q, want it to end in %q", src, err, want)
	}
}

// readValueRing evaluates each expression in turn in one context and checks its cycle.
func readValueRing(t *testing.T, object string, order ...string) {
	t.Helper()
	model, resolver, root := parseAndBuildModel(t, valueRingFixture)
	ctx := NewContext(typedModel(model, resolver), 100000)
	pkg, _ := root.LookupLocal("P")
	for _, name := range order {
		src := "P::" + object + "." + name
		_, err := ctx.EvalWithScope(parseExpr(t, src), pkg.Scope)
		wantValueRingCycle(t, src, err, object+"."+name)
	}
}

func testValueRingOfTwo(t *testing.T) {
	readValueRing(t, "two", "a", "b", "a")
	readValueRing(t, "two", "b", "a", "b")
}

func testValueRingOfThree(t *testing.T) {
	for _, order := range [][]string{
		{"a", "b", "c"}, {"a", "c", "b"}, {"b", "a", "c"}, {"b", "c", "a"}, {"c", "a", "b"}, {"c", "b", "a"},
	} {
		readValueRing(t, "three", order...)
	}
}

func testValueRingOnInstantiatedDefinition(t *testing.T) {
	model, resolver, root := parseAndBuildModel(t, valueRingFixture)
	ctx := NewContext(typedModel(model, resolver), 100000)
	pkg, _ := root.LookupLocal("P")
	def, _ := pkg.Scope.LookupLocal("Two")
	inst, err := ctx.Instantiate(def)
	if err != nil {
		t.Fatalf("instantiate Two: %v", err)
	}
	for _, name := range []string{"a", "b", "a"} {
		_, err := inst.GetFeatureValue(ctx, name)
		wantValueRingCycle(t, "Two."+name, err, "Two."+name)
	}
	if len(ctx.readingHolders) != 0 || len(ctx.derivingFeatureValues) != 0 {
		t.Errorf("reads left under way after the cycle: %d holders, %d derivations",
			len(ctx.readingHolders), len(ctx.derivingFeatureValues))
	}
}

func testValueLineReads(t *testing.T) {
	for _, order := range [][]string{{"x", "held", "also"}, {"also", "held", "x"}, {"held", "also", "x"}} {
		model, resolver, root := parseAndBuildModel(t, valueRingFixture)
		ctx := NewContext(typedModel(model, resolver), 100000)
		pkg, _ := root.LookupLocal("P")
		read := map[string]string{}
		for _, name := range order {
			val, err := ctx.EvalWithScope(parseExpr(t, "P::line."+name), pkg.Scope)
			if err != nil {
				t.Fatalf("order %v: P::line.%s: %v", order, name, err)
			}
			read[name] = FormatValue(val)
		}
		if want := "[" + read["x"] + "]"; read["held"] != want || read["also"] != want {
			t.Errorf("order %v: x = %s, held = %s, also = %s; want both to hold x", order, read["x"], read["held"], read["also"])
		}
	}
}
