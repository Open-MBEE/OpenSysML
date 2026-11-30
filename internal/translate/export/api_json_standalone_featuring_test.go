package export

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// The element form writes the derived Feature::featuringType, which reads every TypeFeaturing
// of the feature (KerML 8.3.3.3.4 deriveFeatureFeaturingType): a standalone `featuring`
// declaration counts as `featured by` does, and the written clauses stay a mapping value.
func TestAPIJSONFeaturingTypeReadsStandaloneFeaturing(t *testing.T) {
	file := source.New("t.kerml", []byte(`package P {
	classifier T;
	classifier U;
	classifier A { feature m; }
	featuring early by T;
	feature early;
	feature plain;
	feature identified;
	feature inline featured by T;
	feature both featured by U;
	feature twice featured by T;
	feature none;
	featuring plain by T;
	featuring tf of identified by T;
	featuring both by T;
	featuring twice by T;
	featuring A::m by T;
	featuring of A::m by U;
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
	ids := func(value any) []string {
		var out []string
		references, _ := value.([]any)
		for _, reference := range references {
			object, _ := reference.(map[string]any)
			id, _ := object["@id"].(string)
			out = append(out, id)
		}
		return out
	}
	for _, tc := range []struct {
		id      string
		want    []string
		written []string
	}{
		{id: "P__plain", want: []string{"P__T"}},
		{id: "P__identified", want: []string{"P__T"}},
		{id: "P__early", want: []string{"P__T"}},
		{id: "P__inline", want: []string{"P__T"}},
		{id: "P__both", want: []string{"P__U", "P__T"}, written: []string{"P__U"}},
		{id: "P__twice", want: []string{"P__T"}},
		{id: "P__A__m", want: []string{"P__T", "P__U", "P__A"}},
		{id: "P__none"},
	} {
		element, ok := elements[tc.id]
		if !ok {
			t.Fatalf("%s is not an element of the form", tc.id)
		}
		if got := ids(element["featuringType"]); !slices.Equal(got, tc.want) {
			t.Errorf("%s: featuringType = %v, want %v", tc.id, got, tc.want)
		}
		mapping, _ := element[apiJSONMappingValuesKey].(map[string]any)
		if got := ids(mapping["featuringType"]); !slices.Equal(got, tc.written) {
			t.Errorf("%s: the mapping value of featuringType is %v, want the written clauses %v", tc.id, got, tc.written)
		}
	}
	back, err := ReadAPIJSON(document)
	if err != nil {
		t.Fatal(err)
	}
	if missing, added := tripleDiff(graph, back); len(missing)+len(added) > 0 {
		t.Errorf("the graph changed through the element form:\nmissing:\n%s\nadded:\n%s",
			strings.Join(missing, "\n"), strings.Join(added, "\n"))
	}
}

// A `featuring` declaration naming a feature of a document that is not written leaves the
// written features their derived featuringType, the owning type of an owned feature included.
func TestAPIJSONFeaturingTypeBesideAFeaturingOfAnUnwrittenFeature(t *testing.T) {
	referenced := source.New("q.kerml", []byte(`package Q { classifier S; feature ext; classifier X { feature n; } }`))
	for _, declaration := range []string{"featuring Q::ext by T;", "featuring Q::X::n by T;", "featuring Missing::f by T;"} {
		written := source.New("p.kerml", []byte(`package P {
	classifier T;
	feature local;
	featuring local by T;
	feature inline featured by T;
	feature typed;
	featuring of typed by Q::S;
	classifier C { feature owned; }
	`+declaration+`
}`))
		for _, tc := range []struct {
			name       string
			referenced bool
			want       map[string][]string
		}{
			{"the featured feature is not written", true, map[string][]string{
				"P__local": {"P__T"}, "P__inline": {"P__T"}, "P__C__owned": {"P__C"},
			}},
			{"both documents are written", false, map[string][]string{
				"P__local": {"P__T"}, "P__inline": {"P__T"}, "P__C__owned": {"P__C"}, "P__typed": {"Q__S"},
			}},
		} {
			graph, err := ModelElementGraphWith([]ModelDocument{
				{File: referenced, Root: parser.New(referenced).ParseFile(), Referenced: tc.referenced},
				{File: written, Root: parser.New(written).ParseFile()},
			}, IDQualifiedName)
			if err != nil {
				t.Fatal(err)
			}
			document, err := WriteAPIJSON(graph)
			if err != nil {
				t.Fatal(err)
			}
			elements := booleansElements(t, document)
			for id, want := range tc.want {
				references, _ := elements[id]["featuringType"].([]any)
				var got []string
				for _, reference := range references {
					object, _ := reference.(map[string]any)
					name, _ := object["@id"].(string)
					got = append(got, name)
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s, %s: %s featuringType = %v, want %v", declaration, tc.name, id, got, want)
				}
			}
		}
	}
}
