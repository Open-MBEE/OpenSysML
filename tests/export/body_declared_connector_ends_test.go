package export_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A connection or interface whose ends are declared in its body states them as its connectorEnd, and the
// features they reference as relatedFeature, sourceFeature and targetFeature (KerML deriveConnectorRelatedFeature).
func TestBodyDeclaredEndsAreConnectorEnds(t *testing.T) {
	const src = `package P {
	port def Pd;
	connection def C { end e1; end e2; }
	interface def I { end i1 : Pd; end i2 : Pd; }
	requirement def R;
	part def Sys {
		part d1; part d2;
		port p1 : Pd; port p2 : Pd;
		requirement r1 : R; requirement r2 : R;
		connection k1 : C { end :>> e1 ::> d1; end :>> e2 ::> d2; }
		connection k2 { end f1 ::> d1; end f2 ::> d2; }
		interface j : I { end :>> i1 ::> p1; end :>> i2 ::> p2; }
		#derivation connection k3 { end #original ::> r1; end #derive ::> r2; }
		connection k4 connect d1 to d2;
	}
}
`
	out, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(out, &elements); err != nil {
		t.Fatalf("decode: %v", err)
	}
	byID := map[string]map[string]any{}
	for _, element := range elements {
		byID[element["@id"].(string)] = element
	}
	refs := func(value any) []string {
		var ids []string
		switch v := value.(type) {
		case map[string]any:
			ids = append(ids, v["@id"].(string))
		case []any:
			for _, item := range v {
				ids = append(ids, item.(map[string]any)["@id"].(string))
			}
		}
		return ids
	}
	for _, tc := range []struct{ connector, source, target string }{
		{"P__Sys__k1", "P__Sys__d1", "P__Sys__d2"},
		{"P__Sys__k2", "P__Sys__d1", "P__Sys__d2"},
		{"P__Sys__j", "P__Sys__p1", "P__Sys__p2"},
		{"P__Sys__k3", "P__Sys__r1", "P__Sys__r2"},
		{"P__Sys__k4", "P__Sys__d1", "P__Sys__d2"},
	} {
		element := byID[tc.connector]
		if element == nil {
			t.Errorf("%s: not exported", tc.connector)
			continue
		}
		want := []string{tc.source, tc.target}
		if got := refs(element["relatedFeature"]); !slices.Equal(got, want) {
			t.Errorf("%s: relatedFeature %v, want %v", tc.connector, got, want)
		}
		if got := refs(element["sourceFeature"]); !slices.Equal(got, want[:1]) {
			t.Errorf("%s: sourceFeature %v, want %v", tc.connector, got, want[:1])
		}
		if got := refs(element["targetFeature"]); !slices.Equal(got, want[1:]) {
			t.Errorf("%s: targetFeature %v, want %v", tc.connector, got, want[1:])
		}
		ends := refs(element["connectorEnd"])
		if len(ends) != 2 {
			t.Errorf("%s: connectorEnd %v, want its two ends", tc.connector, ends)
			continue
		}
		for i, id := range ends {
			end := byID[id]
			if end == nil || end["isEnd"] != true {
				t.Errorf("%s: connectorEnd %s is not an exported end feature", tc.connector, id)
				continue
			}
			subsetting := refs(end["ownedReferenceSubsetting"])
			if len(subsetting) != 1 || byID[subsetting[0]] == nil {
				t.Errorf("%s: end %s owns reference subsettings %v, want one", tc.connector, id, subsetting)
				continue
			}
			if got := refs(byID[subsetting[0]]["referencedFeature"]); !slices.Equal(got, want[i:i+1]) {
				t.Errorf("%s: end %s references %v, want %v", tc.connector, id, got, want[i:i+1])
			}
		}
	}
}

// A succession with an end that does not resolve states none of relatedFeature, sourceFeature and
// targetFeature, nor the source and target they redefine, in every form a succession is written in.
func TestUnresolvedSuccessionEndLeavesEndFeaturesUnanswered(t *testing.T) {
	const src = `package P {
	action def A {
		action b;
		action c;
		first missing; then b;
		first b then c;
		first c then gone;
		succession s first absent then c;
		if true then gone2;
	}
	state def S {
		state s1;
		state s2;
		transition first s1 then s2;
		transition first s1 then nope;
		transition first nope then s2;
		state s3;
		then nope2;
	}
}
`
	out, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(out, &elements); err != nil {
		t.Fatalf("decode: %v", err)
	}
	properties := []string{"relatedFeature", "sourceFeature", "targetFeature", "source", "target"}
	var answered []bool
	for _, element := range elements {
		if element["@type"] != "SuccessionAsUsage" {
			continue
		}
		stated := 0
		for _, property := range properties {
			if element[property] != nil {
				stated++
			}
		}
		if stated != 0 && stated != len(properties) {
			t.Errorf("succession %v states %d of %v, want all or none", element["@id"], stated, properties)
		}
		answered = append(answered, stated > 0)
	}
	// In source order: only the two successions with both ends resolved answer.
	want := []bool{false, true, false, false, false, true, false, false, false}
	if !slices.Equal(answered, want) {
		t.Errorf("successions answering their end features = %v, want %v", answered, want)
	}
	back, err := convert.Convert("m.json", out, convert.FormatAPIJSON, convert.FormatSysML)
	if err != nil {
		t.Fatalf("from api-json: %v", err)
	}
	if string(back) != src {
		t.Errorf("round trip =\n%s\nwant\n%s", back, src)
	}
}

// A connection with an end that does not resolve states none of relatedFeature, sourceFeature and
// targetFeature, where one with both ends resolved states all three.
func TestUnresolvedConnectionEndLeavesEndFeaturesUnanswered(t *testing.T) {
	const src = `package Q {
        part def W {
            part a;
            part b;
            connect missing to b;
            connect a to b;
        }
    }
`
	out, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(out, &elements); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var stated [][]bool
	for _, element := range elements {
		if element["@type"] != "ConnectionUsage" {
			continue
		}
		var row []bool
		for _, property := range []string{"relatedFeature", "sourceFeature", "targetFeature"} {
			_, ok := element[property]
			row = append(row, ok)
		}
		stated = append(stated, row)
	}
	want := [][]bool{{false, false, false}, {true, true, true}}
	if len(stated) != len(want) || !slices.Equal(stated[0], want[0]) || !slices.Equal(stated[1], want[1]) {
		t.Errorf("relatedFeature, sourceFeature, targetFeature stated per connection = %v, want %v", stated, want)
	}
}
