package export_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

const untypedSpecializationModel = `package N {
    part def D;
    part def E;
    part v;
    part u :> v;
    part w :> u;
    part typed : D;
    part other : E;
    part mixed :> typed, v;
    part both :> typed, other;
    part def Holder { part x; }
    part h : Holder { part :>> x; }
    part refd references v;
    part broken :> v, Missing;
    part loop1 :> loop2;
    part loop2 :> loop1;
    part reach :> loop1;
    part selfSubset :> selfSubset;
    part selfRedef :>> selfRedef;
    part selfRef references selfRef;
    part typedLoop1 : D :> typedLoop2;
    part typedLoop2 :> typedLoop1;
    action def A {
        action s1;
        action s2;
        first s1 then s2;
    }
    state def S {
        state off;
        state on;
        transition first off then on;
    }
}
`

// A feature answers Feature::type as the features it subsets, redefines or references do, none
// included (KerML 8.3.3.3.4 deriveFeatureType); an unresolved name or an untyped cycle leaves it out.
func TestInterchangeStatesTheTypeOfAFeatureThatSpecializesAnUntypedOne(t *testing.T) {
	document, err := convert.ConvertWith("m.sysml", []byte(untypedSpecializationModel),
		convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]map[string]any, len(elements))
	byName := make(map[string]map[string]any, len(elements))
	for _, element := range elements {
		byID[element["@id"].(string)] = element
		if name, ok := element["qualifiedName"].(string); ok {
			byName[name] = element
		}
	}
	names := func(element map[string]any, property string) ([]string, bool) {
		value, stated := element[property].([]any)
		if !stated {
			return nil, false
		}
		out := make([]string, 0, len(value))
		for _, reference := range value {
			name, _ := byID[reference.(map[string]any)["@id"].(string)]["qualifiedName"].(string)
			out = append(out, name)
		}
		return out, true
	}
	expect := func(t *testing.T, label string, element map[string]any, want []string) {
		t.Helper()
		for _, property := range []string{"type", "definition"} {
			got, stated := names(element, property)
			switch {
			case want == nil && stated:
				t.Errorf("%s: %s = %v; want it left out", label, property, got)
			case want != nil && !stated:
				t.Errorf("%s: %s is left out; want %v", label, property, want)
			case want != nil && !slices.Equal(got, want):
				t.Errorf("%s: %s = %v; want %v", label, property, got, want)
			}
		}
	}

	none := []string{}
	for name, want := range map[string][]string{
		"N::v":      none,
		"N::u":      none, // subsets an untyped feature
		"N::w":      none, // a chain of two untyped features
		"N::typed":  {"N::D"},
		"N::mixed":  {"N::D"}, // a typed and an untyped subsetted feature
		"N::both":   {"N::D", "N::E"},
		"N::h::x":   none, // redefines an untyped feature
		"N::refd":   none, // references an untyped feature
		"N::broken": nil,  // one subsetted name resolves to nothing
		"N::loop1":  nil,  // a specialization cycle stating no type decides none
		"N::loop2":  nil,
		"N::reach":  nil,
		// A feature that subsets, redefines or references itself.
		"N::selfSubset": nil,
		"N::selfRedef":  nil,
		"N::selfRef":    nil,
		// A cycle that states a type answers it.
		"N::typedLoop1": {"N::D"},
		"N::typedLoop2": {"N::D"},
		"N::A::s1":      none,
	} {
		element, found := byName[name]
		if !found {
			t.Errorf("%s is not written", name)
			continue
		}
		expect(t, name, element, want)
	}

	ends, transitionFeatures := 0, 0
	for _, element := range elements {
		owner, _ := element["owner"].(map[string]any)
		if owner == nil {
			continue
		}
		switch byID[owner["@id"].(string)]["@type"] {
		case "SuccessionAsUsage":
			if element["isEnd"] == true {
				ends++
				expect(t, "succession end", element, none)
			}
		case "TransitionUsage":
			if element["@type"] == "ReferenceUsage" {
				transitionFeatures++
				expect(t, "transition source or target", element, none)
			}
		}
	}
	if ends != 4 || transitionFeatures != 2 {
		t.Errorf("%d succession ends and %d transition features measured; want 4 and 2", ends, transitionFeatures)
	}

	// KerML 8.3.2.1.2 and 10.3: with no implied relationship written, isImpliedIncluded is false
	// on every element and no relationship states isImplied.
	for _, element := range elements {
		if included, stated := element["isImpliedIncluded"].(bool); !stated || included {
			t.Errorf("%v %v states isImpliedIncluded %v; want false", element["@type"], element["@id"], element["isImpliedIncluded"])
		}
		if element["isImplied"] == true {
			t.Errorf("%v %v is an implied relationship", element["@type"], element["@id"])
		}
	}
}
