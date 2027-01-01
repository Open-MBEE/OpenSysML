package runtime

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// TestRuntimeRobustnessBindingFixedValues covers one object held by two features that each fix a value
// for one feature of it (KerML 1.0 §7.3.4.6, §8.4.4.6.2): they must agree, whichever is read first.
func TestRuntimeRobustnessBindingFixedValues(t *testing.T) {
	t.Run("explicit_binding_conflict", testBoundPartsFixedValuesConflict)
	t.Run("redefined_reference_conflict", testRedefinedReferenceFixedValuesConflict)
	t.Run("agreeing_values_bind", testBoundPartsAgreeingFixedValuesBind)
	t.Run("renamed_redefinitions_conflict", testBoundPartsRenamedFixedValuesConflict)
	t.Run("empty_value_conflict", testBoundPartsEmptyFixedValueConflict)
	t.Run("collection_order", testBoundPartsFixedCollectionOrder)
	t.Run("same_named_features_bind", testBoundPartsSameNamedFeaturesBind)
	t.Run("value_through_another_feature_binds", testBoundPartsDerivedFixedValueBinds)
}

const boundPartsElement = `
		part def Element {
			attribute value : ScalarValues::String;
		}`

// readChains reads each dotted chain from a fresh instance of def, in the given order, and returns
// the first failure with the last value read.
func readChains(t *testing.T, name, src, def string, chains ...[]string) (Value, error) {
	t.Helper()
	idx, _, ctx := buildRuntime(t, name, parseAndBuild(t, src))
	root, err := ctx.Instantiate(oneSymbol(t, idx, def))
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	var last Value
	for _, chain := range chains {
		inst := root
		for i, feature := range chain {
			fv, err := inst.GetFeatureValue(ctx, feature)
			if err != nil {
				return last, err
			}
			last = fv.HeldValue()
			if i == len(chain)-1 {
				break
			}
			if inst, _ = ctx.getInstance(last.Instance); inst == nil {
				t.Fatalf("%v: %s holds no object", chain, feature)
			}
		}
	}
	return last, nil
}

func testBoundPartsFixedValuesConflict(t *testing.T) {
	src := `package P {` + boundPartsElement + `
		part def Sys {
			part left : Element {
				attribute :>> value = "alpha";
			}
			part right : Element {
				attribute :>> value = "beta";
			}
			bind right = left;
		}
	}`
	left, right := []string{"left", "value"}, []string{"right", "value"}
	for name, order := range map[string][][]string{
		"left_first": {left, right}, "right_first": {right, left},
		"left_only": {left}, "right_only": {right},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readChains(t, "<bound-parts-fixed>", src, "P::Sys", order...); !errors.Is(err, errBindingConflict) {
				t.Fatalf("read %v = %v, want errBindingConflict", order, err)
			}
		})
	}
}

// The element is known to be the slot's once the slot is read, so each order reads the slot.
func testRedefinedReferenceFixedValuesConflict(t *testing.T) {
	src := `package P {` + boundPartsElement + `
		part def Device {
			ref part slot : Element {
				attribute :>> value = "alpha";
			}
		}
		part def Sys {
			part device : Device {
				ref part :>> slot = element;
			}
			part element : Element {
				attribute :>> value = "beta";
			}
		}
	}`
	slot, element := []string{"device", "slot", "value"}, []string{"element", "value"}
	for name, order := range map[string][][]string{
		"slot_first": {slot, element}, "element_first": {element, slot},
		"slot_only": {slot},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readChains(t, "<redefined-ref-fixed>", src, "P::Sys", order...); !errors.Is(err, errBindingConflict) {
				t.Fatalf("read %v = %v, want errBindingConflict", order, err)
			}
		})
	}
}

// Two features fixing the same value state it once over: the bound object holds it.
func testBoundPartsAgreeingFixedValuesBind(t *testing.T) {
	src := `package P {` + boundPartsElement + `
		part def Device {
			ref part slot : Element {
				attribute :>> value = "beta";
			}
		}
		part def Sys {
			part left : Element {
				attribute :>> value = "beta";
			}
			part element : Element {
				attribute :>> value = "beta";
			}
			bind element = left;
			part device : Device {
				ref part :>> slot = element;
			}
		}
	}`
	for _, chain := range [][]string{{"left", "value"}, {"element", "value"}, {"device", "slot", "value"}} {
		got, err := readChains(t, "<bound-parts-agree>", src, "P::Sys", chain)
		if err != nil {
			t.Fatalf("read %v: %v", chain, err)
		}
		if got.Str() != "beta" {
			t.Fatalf("read %v = %v, want \"beta\"", chain, got)
		}
	}
}

// boundPair is a model binding `right` to `left`, each typed by typ with the body given.
func boundPair(defs, typ, left, right string) string {
	return `package P {` + defs + `
		part def Sys {
			attribute name : ScalarValues::String = "alpha";
			part left : ` + typ + ` { ` + left + ` }
			part right : ` + typ + ` { ` + right + ` }
			bind right = left;
		}
	}`
}

// firstReads reads each chain first on a fresh instance of P::Sys, then the others, and returns
// the failure of the first read by the chain read first.
func firstReads(t *testing.T, src string, chains ...[]string) map[string]error {
	t.Helper()
	failures := map[string]error{}
	for i, chain := range chains {
		_, err := readChains(t, "<bound-pair>", src, "P::Sys", chain)
		failures[strings.Join(chain, ".")+"_first"] = err
		order := append([][]string{chain}, append(slices.Clone(chains[:i]), chains[i+1:]...)...)
		if _, all := readChains(t, "<bound-pair>", src, "P::Sys", order...); (all == nil) != (err == nil) {
			t.Fatalf("read %v = %v, but %v alone = %v", order, all, chain, err)
		}
	}
	return failures
}

func wantConflicts(t *testing.T, src string, chains ...[]string) {
	t.Helper()
	for first, err := range firstReads(t, src, chains...) {
		if !errors.Is(err, errBindingConflict) {
			t.Errorf("%s = %v, want errBindingConflict", first, err)
		}
	}
}

func wantBinds(t *testing.T, src string, chains ...[]string) {
	t.Helper()
	for first, err := range firstReads(t, src, chains...) {
		if err != nil {
			t.Errorf("%s: %v", first, err)
		}
	}
}

// Two redefinitions of one feature under different names are one feature: the first read reports it.
func testBoundPartsRenamedFixedValuesConflict(t *testing.T) {
	both := boundPair(boundPartsElement, "Element", `attribute a :>> value = "alpha";`, `attribute b :>> value = "beta";`)
	wantConflicts(t, both, []string{"left", "a"}, []string{"right", "b"})
	one := boundPair(boundPartsElement, "Element", `attribute :>> value = "alpha";`, `attribute b :>> value = "beta";`)
	wantConflicts(t, one, []string{"left", "value"}, []string{"right", "b"})
}

// A feature fixed to no value by one part and to some by the other is a conflict too.
func testBoundPartsEmptyFixedValueConflict(t *testing.T) {
	defs := `
		part def OptEl {
			attribute value : ScalarValues::String [0..1];
		}`
	for _, empty := range []string{"()", "null"} {
		t.Run(empty, func(t *testing.T) {
			src := boundPair(defs, "OptEl", `attribute :>> value = "alpha";`, `attribute :>> value = `+empty+`;`)
			wantConflicts(t, src, []string{"left", "value"}, []string{"right", "value"})
		})
	}
}

// The values of a feature not declared ordered are the same in any order (KerML 1.0 §7.3.4.2).
func testBoundPartsFixedCollectionOrder(t *testing.T) {
	left, right := []string{"left", "xs"}, []string{"right", "xs"}
	for _, tc := range []struct {
		name, keywords, left, right string
		conflict                    bool
	}{
		{"unordered_reordered", "", "(1, 2)", "(2, 1)", false},
		{"unordered_one_value", "", "1", "(1)", false},
		{"unordered_different", "", "(1, 2)", "(2, 3)", true},
		{"unordered_same_range", "", "1..2000", "1..2000", false},
		{"unordered_ranges_one_apart", "", "1..2000", "2..2001", true},
		{"nonunique_reordered", " nonunique", "(1, 2, 1)", "(2, 1, 1)", false},
		{"nonunique_different_counts", " nonunique", "(1, 2, 1)", "(2, 1, 2)", true},
		{"nonunique_one_count_apart", " nonunique", "(1, 1, 2)", "(1, 2, 2)", true},
		{"nonunique_same_range", " nonunique", "1..2000", "1..2000", false},
		{"nonunique_ranges_one_apart", " nonunique", "1..2000", "2..2001", true},
		{"ordered_reordered", " ordered", "(1, 2)", "(2, 1)", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defs := `
		part def SetEl {
			attribute xs : ScalarValues::Integer [0..*]` + tc.keywords + `;
		}`
			src := boundPair(defs, "SetEl", `attribute :>> xs = `+tc.left+`;`, `attribute :>> xs = `+tc.right+`;`)
			if tc.conflict {
				wantConflicts(t, src, left, right)
			} else {
				wantBinds(t, src, left, right)
			}
		})
	}
}

// Features the two parts each declare under one name are two features: their values are not compared.
func testBoundPartsSameNamedFeaturesBind(t *testing.T) {
	src := boundPair(`
		part def Element {}`, "Element",
		`attribute x : ScalarValues::String = "alpha";`, `attribute x : ScalarValues::String = "beta";`)
	wantBinds(t, src, []string{"left", "x"}, []string{"right", "x"})
}

// A value fixed through another feature is not compared, whichever side states it and is read first.
func testBoundPartsDerivedFixedValueBinds(t *testing.T) {
	src := boundPair(boundPartsElement, "Element", `attribute :>> value = Sys::name;`, `attribute :>> value = "beta";`)
	wantBinds(t, src, []string{"left", "value"}, []string{"right", "value"})
}
