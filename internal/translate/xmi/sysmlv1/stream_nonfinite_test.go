package sysmlv1

import (
	"reflect"
	"testing"
)

// nonFinite are the spellings strconv.ParseFloat reads as NaN or an infinity.
var nonFinite = []string{"NaN", "nan", "Inf", "+Inf", "-Inf", "infinity", "-Infinity", "1e999", "0x1p99999"}

// A geometry naming a NaN or an infinity is no geometry, like any other text
// that is not four numbers or pairs of them: no coordinate of it is kept.
func TestGeometryRefusesNonFiniteNumbers(t *testing.T) {
	for _, bad := range nonFinite {
		for _, text := range []string{
			bad + ", 2, 10, 10",
			"1, " + bad + ", 10, 10",
			"1, 2, " + bad + ", 10",
			"1, 2, 10, " + bad,
			"1, 2; " + bad + ", 4; ",
			"1, 2; 3, " + bad + "; ",
		} {
			if bounds, points := parseGeometry(text); bounds != nil || points != nil {
				t.Errorf("geometry %q read as bounds %+v, points %v; want neither", text, bounds, points)
			}
		}
	}
	if bounds, _ := parseGeometry("-1.5, 2e3, 10, 16 "); !reflect.DeepEqual(bounds, &Bounds{-1.5, 2000, 10, 16}) {
		t.Errorf("finite bounds read as %+v", bounds)
	}
	if _, points := parseGeometry("1, 2; 3.5, -4; "); !reflect.DeepEqual(points, []Point{{1, 2}, {3.5, -4}}) {
		t.Errorf("finite points read as %v", points)
	}
}

// A stream's symbol with a non-finite geometry or font size is read without
// them: the symbol stays, its Bounds nil and its font unsized.
func TestReadSymbolsDropNonFiniteGeometryAndFontSize(t *testing.T) {
	for _, bad := range nonFinite {
		stream := `<mdOwnedViews>
  <mdElement elementClass='Class' xmi:id='_s1'>
    <elementID xmi:idref='_a'/>
    <properties>
      <mdElement elementClass='FontProperty'>
        <propertyID>FONT</propertyID>
        <fontName>Arial</fontName>
        <size xmi:value='` + bad + `'/>
      </mdElement>
    </properties>
    <geometry>` + bad + `, +Inf, 10, 10</geometry>
  </mdElement>
  <mdElement elementClass='Class' xmi:id='_s2'>
    <elementID xmi:idref='_b'/>
    <geometry>1, 2, 10, 10</geometry>
  </mdElement>
</mdOwnedViews>`
		syms, err := readSymbols([]byte(stream), "_diag")
		if err != nil {
			t.Fatal(err)
		}
		if len(syms.list) != 2 {
			t.Fatalf("%s: read %d symbols, want 2", bad, len(syms.list))
		}
		first, second := syms.list[0], syms.list[1]
		if first.ElementID != "_a" || first.Bounds != nil || first.Points != nil {
			t.Errorf("%s: symbol read with bounds %+v, points %v; want it kept without geometry", bad, first.Bounds, first.Points)
		}
		if want := (&Font{Name: "Arial"}); !reflect.DeepEqual(first.Style.Font, want) {
			t.Errorf("%s: font read as %+v, want %+v", bad, first.Style.Font, want)
		}
		if !reflect.DeepEqual(second.Bounds, &Bounds{1, 2, 10, 10}) {
			t.Errorf("%s: the next symbol's bounds read as %+v", bad, second.Bounds)
		}
	}
}
