package grpc

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// A nested feature featured by a type of a document that is loaded but not written, inline or by
// a standalone `featuring`, is written with that type and its owning type (KerML 8.3.3.3.4).
func TestConvertDocumentsKeepsANestedFeaturesOwningType(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: []*pb.SourceDocument{
		{Name: "lib.kerml", Language: "kerml", Source: &pb.SourceDocument_Content{Content: "package Lib { classifier T; }\n"}},
		{Name: "n.kerml", Language: "kerml", Source: &pb.SourceDocument_Content{Content: `package N {
	classifier K { feature g; feature h featured by Lib::T; feature p; }
	featuring K::g by Lib::T;
}
`}},
	}})
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	names := func(documents ...string) (map[string][]string, map[string]string) {
		featuring, ids := map[string][]string{}, map[string]string{}
		var elements []map[string]any
		for _, text := range convertElements(t, srv, parsed.ModelHash, documents...) {
			var element map[string]any
			if err := json.Unmarshal([]byte(text), &element); err != nil {
				t.Fatal(err)
			}
			elements = append(elements, element)
			if name, ok := element["qualifiedName"].(string); ok {
				ids[element["@id"].(string)] = name
			}
		}
		for _, element := range elements {
			name, _ := element["qualifiedName"].(string)
			references, _ := element["featuringType"].([]any)
			for _, reference := range references {
				featuring[name] = append(featuring[name], reference.(map[string]any)["@id"].(string))
			}
		}
		return featuring, ids
	}
	whole, ids := names()
	library := ""
	for id, name := range ids {
		if name == "Lib::T" {
			library = id
		}
	}
	alone, ids := names("n.kerml")
	for _, feature := range []string{"N::K::g", "N::K::h", "N::K::p"} {
		var got []string
		for _, id := range alone[feature] {
			if name, ok := ids[id]; ok {
				id = name
			} else if id == library {
				id = "Lib::T"
			}
			got = append(got, id)
		}
		want := []string{"Lib::T", "N::K"}
		if feature == "N::K::p" {
			want = []string{"N::K"}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s featuringType with n.kerml written alone = %v, want %v", feature, got, want)
		}
		if !slices.Equal(alone[feature], whole[feature]) {
			t.Errorf("%s featuringType = %v written alone, %v with the whole model", feature, alone[feature], whole[feature])
		}
	}
}
