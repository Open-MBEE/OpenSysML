package runtime

import (
	"errors"
	"testing"
)

// TestRuntimeRobustnessBindingFixedValues covers one object held by two features that each fix a value
// for one feature of it (KerML 1.0 §7.3.4.6, §8.4.4.6.2): they must agree, whichever is read first.
func TestRuntimeRobustnessBindingFixedValues(t *testing.T) {
	t.Run("explicit_binding_conflict", testBoundPartsFixedValuesConflict)
	t.Run("redefined_reference_conflict", testRedefinedReferenceFixedValuesConflict)
	t.Run("agreeing_values_bind", testBoundPartsAgreeingFixedValuesBind)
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
