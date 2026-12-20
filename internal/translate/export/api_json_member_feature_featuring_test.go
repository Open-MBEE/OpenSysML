package export

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A `member` feature has no FeatureMembership, so the type holding it is not one of its featuring
// types (KerML 8.3.3.3.4); an owned feature answers its declared types first and its owner after.
func TestAPIJSONFeaturingTypeLeavesOutTheHolderOfAMemberFeature(t *testing.T) {
	file := source.New("t.kerml", []byte(`package P {
	classifier B;
	classifier C {
		member feature f;
		member feature g featured by B;
		feature h featured by B;
	}
}`))
	graph, err := ToRDF(file, parser.New(file).ParseFile())
	if err != nil {
		t.Fatal(err)
	}
	document, err := WriteAPIJSON(graph)
	if err != nil {
		t.Fatal(err)
	}
	elements := booleansElements(t, document)
	for id, want := range map[string][]string{"P__C__f": nil, "P__C__g": {"P__B"}, "P__C__h": {"P__B", "P__C"}} {
		element, ok := elements[id]
		if !ok {
			t.Fatalf("%s is not an element of the form", id)
		}
		var got []string
		references, _ := element["featuringType"].([]any)
		for _, reference := range references {
			object, _ := reference.(map[string]any)
			typ, _ := object["@id"].(string)
			got = append(got, typ)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: featuringType = %v, want %v", id, got, want)
		}
	}
}
