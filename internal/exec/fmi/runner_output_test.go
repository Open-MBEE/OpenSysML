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

	between := Variable{Name: "between", Kind: KindReal, Dimensions: []Dimension{fixed(2), structural, fixed(3)}}
	if _, err := outputValue(d, between, []byte(`[1.0, 2.0, 3.0, 4.0]`)); err == nil || !strings.Contains(err.Error(), "answered 4 elements, not a multiple of the 6 its fixed dimensions hold") {
		t.Errorf("four elements for 2 x structural x 3 = %v, want a refusal naming both counts", err)
	}
	if _, err := outputValue(d, between, []byte(`[1.0, 2.0, 3.0, 4.0, 5.0, 6.0]`)); err != nil {
		t.Errorf("six elements for 2 x structural x 3 were refused: %v", err)
	}

	free := Variable{Name: "free", Kind: KindReal, Dimensions: []Dimension{structural}}
	if _, err := outputValue(d, free, []byte(`[1.0, 2.0, 3.0]`)); err != nil {
		t.Errorf("an output of one structural dimension was held to a count: %v", err)
	}

}

// A zero dimension leaves no element whatever stands beside it, in either order.
func TestOutputValueHoldsAZeroDimensionToNoElements(t *testing.T) {
	fixed := func(n uint64) Dimension { return Dimension{Start: n, HasStart: true} }
	structural := Dimension{ValueReference: 7, HasVR: true}
	d := &Description{}
	for name, dims := range map[string][]Dimension{
		"zero then structural": {fixed(0), structural},
		"structural then zero": {structural, fixed(0)},
		"zero then fixed":      {fixed(0), fixed(2)},
		"fixed then zero":      {fixed(2), fixed(0)},
	} {
		v := Variable{Name: "none", Kind: KindReal, Dimensions: dims}
		if _, err := outputValue(d, v, []byte(`[]`)); err != nil {
			t.Errorf("%s: no elements were refused: %v", name, err)
		}
		for _, reply := range []string{`[1.0]`, `[1.0, 2.0]`} {
			if _, err := outputValue(d, v, []byte(reply)); err == nil || !strings.Contains(err.Error(), "hold 0") {
				t.Errorf("%s: %s = %v, want a refusal naming the count of 0", name, reply, err)
			}
		}
	}
}

// A product past uint64 gives one answer whatever the order of the dimensions:
// a 0 among them still means no element, and without one no reply can match.
func TestOutputValueCountsPastUint64InAnyOrder(t *testing.T) {
	fixed := func(n uint64) Dimension { return Dimension{Start: n, HasStart: true} }
	structural := Dimension{ValueReference: 7, HasVR: true}
	huge := fixed(math.MaxUint64)
	d := &Description{}
	for _, tc := range []struct {
		name    string
		dims    []Dimension
		reply   string
		refused bool
	}{
		{"huge, 2, 0 answers none", []Dimension{huge, fixed(2), fixed(0)}, `[]`, false},
		{"0, huge, 2 answers none", []Dimension{fixed(0), huge, fixed(2)}, `[]`, false},
		{"huge, 0, 2 answers none", []Dimension{huge, fixed(0), fixed(2)}, `[]`, false},
		{"huge, 2, 0 answers one", []Dimension{huge, fixed(2), fixed(0)}, `[1.0]`, true},
		{"0, huge, 2 answers one", []Dimension{fixed(0), huge, fixed(2)}, `[1.0]`, true},
		{"huge, 2 answers none", []Dimension{huge, fixed(2)}, `[]`, true},
		{"2, huge answers none", []Dimension{fixed(2), huge}, `[]`, true},
		{"huge, 2 answers two", []Dimension{huge, fixed(2)}, `[1.0, 2.0]`, true},
		{"2, huge answers two", []Dimension{fixed(2), huge}, `[1.0, 2.0]`, true},
		{"huge, 2, structural answers one", []Dimension{huge, fixed(2), structural}, `[1.0]`, true},
		{"structural, huge, 2 answers one", []Dimension{structural, huge, fixed(2)}, `[1.0]`, true},
		{"huge, structural, 2 answers two", []Dimension{huge, structural, fixed(2)}, `[1.0, 2.0]`, true},
		{"huge, 2, structural answers none", []Dimension{huge, fixed(2), structural}, `[]`, false},
		{"structural, huge, 2 answers none", []Dimension{structural, huge, fixed(2)}, `[]`, false},
		{"huge, huge, 0 answers none", []Dimension{huge, huge, fixed(0)}, `[]`, false},
	} {
		v := Variable{Name: "huge", Kind: KindReal, Dimensions: tc.dims}
		if _, err := outputValue(d, v, []byte(tc.reply)); (err != nil) != tc.refused {
			t.Errorf("%s: refused = %v (%v), want %v", tc.name, err != nil, err, tc.refused)
		}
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
		"structural then fixed": {structural, fixed(2)},
		"structural":            {structural},
		"fixed":                 {fixed(2)},
		"empty":                 {fixed(0)},
		"fixed then empty":      {fixed(2), fixed(0)},
		"empty then fixed":      {fixed(0), fixed(2)},
	} {
		v := Variable{Name: "y", Kind: KindReal, Dimensions: dims}
		for _, reply := range []string{`null`, ` null `} {
			if _, err := outputValue(d, v, []byte(reply)); err == nil || !strings.Contains(err.Error(), "is null, not an array") {
				t.Errorf("%s: %q = %v, want a refusal as no array", name, reply, err)
			}
		}
	}
}
