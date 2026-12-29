package fmi

import (
	"math"
	"strings"
	"testing"
)

// A multi-dimensional output answers every element flat, so its length is the
// product of the dimensions (FMI 3.0 §2.2.7.1), not the first of them.
func TestOutputValueCountsEveryDimension(t *testing.T) {
	fixed := func(n uint64) Dimension { return Dimension{Start: n, HasStart: true} }
	matrix := Variable{Name: "matrix", Kind: KindReal, Dimensions: []Dimension{fixed(2), fixed(2)}}
	d := &Description{}

	value, err := outputValue(d, matrix, []byte(`[1.0, 2.0, 3.0, 4.0]`))
	if err != nil {
		t.Fatalf("the four elements of a 2x2 output were refused: %v", err)
	}
	if len(value.Items) != 4 {
		t.Fatalf("a 2x2 output bound %d items, want its four elements", len(value.Items))
	}
	for i, item := range value.Items {
		if item.Value.Real != float64(i+1) {
			t.Errorf("element %d of a 2x2 output = %v, want the reply's order kept", i, item.Value.Real)
		}
	}
	if _, err := outputValue(d, matrix, []byte(`[1.0, 2.0]`)); err == nil || !strings.Contains(err.Error(), "answered 2 elements, its dimensions hold 4") {
		t.Errorf("two elements for a 2x2 output = %v, want a refusal naming both counts", err)
	}

	vector := Variable{Name: "vector", Kind: KindReal, Dimensions: []Dimension{fixed(2)}}
	if _, err := outputValue(d, vector, []byte(`[1.0, 2.0]`)); err != nil {
		t.Errorf("a one-dimensional output of its own length was refused: %v", err)
	}
	if _, err := outputValue(d, vector, []byte(`[1.0]`)); err == nil {
		t.Error("a one-dimensional output of the wrong length was accepted")
	}

	empty := Variable{Name: "empty", Kind: KindReal, Dimensions: []Dimension{fixed(2), fixed(0)}}
	if _, err := outputValue(d, empty, []byte(`[]`)); err != nil {
		t.Errorf("no elements for a 2x0 output were refused: %v", err)
	}

	huge := Variable{Name: "huge", Kind: KindReal, Dimensions: []Dimension{fixed(math.MaxUint64), fixed(2)}}
	if _, err := outputValue(d, huge, []byte(`[1.0, 2.0]`)); err == nil {
		t.Error("a count past uint64 wrapped round to match the reply")
	}
}

// A structural dimension leaves the count open, but the reply is still whole
// rows of the fixed dimensions (FMI 3.0 §2.2.7.1): a multiple of their product.
func TestOutputValueHoldsStructuralDimensionsToWholeRows(t *testing.T) {
	fixed := func(n uint64) Dimension { return Dimension{Start: n, HasStart: true} }
	structural := Dimension{ValueReference: 7, HasVR: true}
	d := &Description{}
	for _, dims := range [][]Dimension{{fixed(2), structural}, {structural, fixed(2)}} {
		v := Variable{Name: "sized", Kind: KindReal, Dimensions: dims}
		for _, reply := range []string{`[]`, `[1.0, 2.0]`, `[1.0, 2.0, 3.0, 4.0, 5.0, 6.0]`} {
			if _, err := outputValue(d, v, []byte(reply)); err != nil {
				t.Errorf("%s for two columns of a structural size was refused: %v", reply, err)
			}
		}
		if _, err := outputValue(d, v, []byte(`[1.0, 2.0, 3.0]`)); err == nil || !strings.Contains(err.Error(), "answered 3 elements, not a multiple of the 2 its fixed dimensions hold") {
			t.Errorf("three elements for two columns = %v, want a refusal naming both counts", err)
		}
	}

	free := Variable{Name: "free", Kind: KindReal, Dimensions: []Dimension{structural}}
	if _, err := outputValue(d, free, []byte(`[1.0, 2.0, 3.0]`)); err != nil {
		t.Errorf("an output of one structural dimension was held to a count: %v", err)
	}

	none := Variable{Name: "none", Kind: KindReal, Dimensions: []Dimension{fixed(0), structural}}
	if _, err := outputValue(d, none, []byte(`[]`)); err != nil {
		t.Errorf("no elements for a zero dimension were refused: %v", err)
	}
	if _, err := outputValue(d, none, []byte(`[1.0]`)); err == nil {
		t.Error("an element for a zero dimension was accepted")
	}
}

// A null reply is no array: it is refused whatever the dimensions, never
// bound as an empty collection.
func TestOutputValueRefusesNullForAnArray(t *testing.T) {
	fixed := func(n uint64) Dimension { return Dimension{Start: n, HasStart: true} }
	structural := Dimension{ValueReference: 7, HasVR: true}
	d := &Description{}
	for name, dims := range map[string][]Dimension{
		"fixed then structural": {fixed(2), structural},
		"structural":            {structural},
		"fixed":                 {fixed(2)},
		"empty":                 {fixed(0)},
	} {
		v := Variable{Name: "y", Kind: KindReal, Dimensions: dims}
		for _, reply := range []string{`null`, ` null `} {
			if _, err := outputValue(d, v, []byte(reply)); err == nil || !strings.Contains(err.Error(), "is null, not an array") {
				t.Errorf("%s: %q = %v, want a refusal as no array", name, reply, err)
			}
		}
	}
}
