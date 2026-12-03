package export

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// The element form writes the derived Feature::featuringType (KerML 8.3.3.3.4): a standalone
// `featuring` declaration counts as `featured by` does, and the written clauses stay a mapping value.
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

// A standalone `featuring` naming a type of an unwritten document is written by the type's id; a
// feature whose only `featuring` is in an unwritten document has no featuringType in the graph.
func TestAPIJSONFeaturingTypeAcrossAnUnwrittenDocument(t *testing.T) {
	lib := source.New("lib.kerml", []byte(`package Lib { classifier T; feature g; }`))
	app := source.New("app.kerml", []byte(`package App {
	classifier U;
	feature n;
	featuring of n by Lib::T;
	feature k featured by Lib::T;
	feature mixed featured by U;
	featuring mixed by Lib::T;
	featuring Lib::g by U;
}`))
	for _, tc := range []struct {
		name    string
		written *source.SourceFile
		want    map[string][]string
		mapping map[string][]string
	}{
		{"the featuring type is not written", app, map[string][]string{
			"App__n": {"Lib__T"}, "App__k": {"Lib__T"}, "App__mixed": {"App__U", "Lib__T"},
		}, map[string][]string{"App__n": nil, "App__mixed": {"App__U"}}},
		{"the featuring declaration is not written", lib, map[string][]string{"Lib__g": nil}, nil},
	} {
		graph, err := ModelElementGraphWith([]ModelDocument{
			{File: lib, Root: parser.New(lib).ParseFile(), Referenced: tc.written != lib},
			{File: app, Root: parser.New(app).ParseFile(), Referenced: tc.written != app},
		}, IDQualifiedName)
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
		for id, want := range tc.want {
			element, ok := elements[id]
			if !ok {
				t.Fatalf("%s: %s is not an element of the form", tc.name, id)
			}
			if got := ids(element["featuringType"]); !slices.Equal(got, want) {
				t.Errorf("%s: %s featuringType = %v, want %v", tc.name, id, got, want)
			}
		}
		for id, want := range tc.mapping {
			mapping, _ := elements[id][apiJSONMappingValuesKey].(map[string]any)
			if got := ids(mapping["featuringType"]); !slices.Equal(got, want) {
				t.Errorf("%s: the mapping value of %s featuringType is %v, want the written clauses %v", tc.name, id, got, want)
			}
		}
		back, err := ReadAPIJSON(document)
		if err != nil {
			t.Fatal(err)
		}
		if missing, added := tripleDiff(graph, back); len(missing)+len(added) > 0 {
			t.Errorf("%s: the graph changed through the element form:\nmissing:\n%s\nadded:\n%s",
				tc.name, strings.Join(missing, "\n"), strings.Join(added, "\n"))
		}
	}
}

// A nested feature featured by a type of an unwritten document, inline or by a standalone
// `featuring`, keeps its owning type among its featuring types (KerML 8.3.3.3.4).
func TestAPIJSONFeaturingTypeOfANestedFeatureAcrossAnUnwrittenDocument(t *testing.T) {
	lib := source.New("lib.kerml", []byte(`package Lib { classifier T; }`))
	app := source.New("app.kerml", []byte(`package App {
	classifier C {
		feature inline featured by Lib::T;
		feature standalone;
		feature both featured by Lib::T;
		feature plain;
	}
	classifier U;
	featuring C::standalone by Lib::T;
	featuring C::both by U;
	feature top featured by Lib::T;
}`))
	graph, err := ModelElementGraphWith([]ModelDocument{
		{File: lib, Root: parser.New(lib).ParseFile(), Referenced: true},
		{File: app, Root: parser.New(app).ParseFile()},
	}, IDQualifiedName)
	if err != nil {
		t.Fatal(err)
	}
	document, err := WriteAPIJSON(graph)
	if err != nil {
		t.Fatal(err)
	}
	elements := booleansElements(t, document)
	for id, want := range map[string][]string{
		"App__C__inline":     {"Lib__T", "App__C"},
		"App__C__standalone": {"Lib__T", "App__C"},
		"App__C__both":       {"Lib__T", "App__U", "App__C"},
		"App__C__plain":      {"App__C"},
		"App__top":           {"Lib__T"},
	} {
		var got []string
		references, _ := elements[id]["featuringType"].([]any)
		for _, reference := range references {
			object, _ := reference.(map[string]any)
			name, _ := object["@id"].(string)
			got = append(got, name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s featuringType = %v, want %v", id, got, want)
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

// A nested feature whose featuring type does not resolve in the converted model keeps its owning
// type: the unresolved type is left out, as its TypeFeaturing leaves it out.
func TestAPIJSONFeaturingTypeOfANestedFeatureWithAnUnresolvedType(t *testing.T) {
	app := source.New("n.kerml", []byte(`package N {
	classifier K { feature g; feature h featured by Lib::T; feature p; }
	featuring K::g by Lib::T;
}`))
	graph, err := ModelElementGraphWith([]ModelDocument{{File: app, Root: parser.New(app).ParseFile()}}, IDQualifiedName)
	if err != nil {
		t.Fatal(err)
	}
	document, err := WriteAPIJSON(graph)
	if err != nil {
		t.Fatal(err)
	}
	elements := booleansElements(t, document)
	for _, id := range []string{"N__K__g", "N__K__h", "N__K__p"} {
		var got []string
		references, _ := elements[id]["featuringType"].([]any)
		for _, reference := range references {
			object, _ := reference.(map[string]any)
			name, _ := object["@id"].(string)
			got = append(got, name)
		}
		if want := []string{"N__K"}; !slices.Equal(got, want) {
			t.Errorf("%s featuringType = %v, want %v", id, got, want)
		}
	}
}
