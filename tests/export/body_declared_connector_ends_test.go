package export_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A connection or interface whose ends are declared in its body states them as its connectorEnd, and the
// features they reference as relatedFeature, sourceFeature and targetFeature (KerML deriveConnectorRelatedFeature).
func TestBodyDeclaredEndsAreConnectorEnds(t *testing.T) {
	t.Parallel()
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

// A succession with an end that does not resolve states the end that does at its own position: its
// relatedFeature, and sourceFeature and source or targetFeature and target, in every form a succession is written in.
func TestUnresolvedSuccessionEndStatesItsResolvedEndByPosition(t *testing.T) {
	t.Parallel()
	const src = `package P {
	action def A {
		action b;
		action c;
		first missing; then b;
		first b then c;
		first c then gone;
		succession s first absent then c;
		decide d;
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
	var answered []string
	for _, element := range elements {
		if element["@type"] != "SuccessionAsUsage" {
			continue
		}
		var stated []string
		for _, property := range properties {
			if element[property] != nil {
				stated = append(stated, property)
			}
		}
		answered = append(answered, strings.Join(stated, " "))
	}
	// In source order: a resolved first end is the source alone, a resolved second end the target alone.
	const all, first, second = "relatedFeature sourceFeature targetFeature source target", "relatedFeature sourceFeature source", "relatedFeature targetFeature target"
	want := []string{second, all, first, second, first, all, first, second, first}
	if !slices.Equal(answered, want) {
		t.Errorf("successions answering their end features = %q, want %q", answered, want)
	}
	back, err := convert.Convert("m.json", out, convert.FormatAPIJSON, convert.FormatSysML)
	if err != nil {
		t.Fatalf("from api-json: %v", err)
	}
	if string(back) != src {
		t.Errorf("round trip =\n%s\nwant\n%s", back, src)
	}
}

// A connection with an end that does not resolve states the end that does at its own position: a
// resolved second end is its targetFeature and no sourceFeature, a resolved first end its sourceFeature.
func TestUnresolvedConnectionEndStatesItsResolvedEndByPosition(t *testing.T) {
	t.Parallel()
	const src = `package Q {
        part def W {
            part a;
            part b;
            connect missing to b;
            connect a to b;
            connect a to missing;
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
		for _, property := range []string{"relatedFeature", "sourceFeature", "targetFeature", "source"} {
			_, ok := element[property]
			row = append(row, ok)
		}
		stated = append(stated, row)
	}
	want := [][]bool{{true, false, true, false}, {true, true, true, true}, {true, true, false, true}}
	if !slices.EqualFunc(stated, want, slices.Equal[[]bool]) {
		t.Errorf("relatedFeature, sourceFeature, targetFeature, source stated per connection = %v, want %v", stated, want)
	}
}

// An n-ary connection with an end naming nothing relates its resolved ends at their own positions, as one
// with every end resolved does: the first end's feature is its sourceFeature, the later ends' its targetFeature.
func TestUnresolvedNaryConnectionEndRelatesResolvedEndsByPosition(t *testing.T) {
	t.Parallel()
	const src = `package Q {
        part def W {
            part a;
            part b;
            part c;
            connection n3 connect (a, b, nope);
            connection n3m connect (a, nope, c);
            connection n3f connect (nope, b, c);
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
	names := map[string]string{}
	for _, element := range elements {
		id, _ := element["@id"].(string)
		names[id], _ = element["declaredName"].(string)
	}
	got := map[string]string{}
	for _, element := range elements {
		if element["@type"] != "ConnectionUsage" {
			continue
		}
		var row []string
		for _, property := range []string{"source", "target", "relatedFeature", "sourceFeature", "targetFeature"} {
			values, _ := element[property].([]any)
			if reference, ok := element[property].(map[string]any); ok {
				values = []any{reference}
			}
			for _, value := range values {
				id, _ := value.(map[string]any)["@id"].(string)
				row = append(row, property+"="+names[id])
			}
		}
		got[names[element["@id"].(string)]] = strings.Join(row, " ")
	}
	want := map[string]string{
		"n3":  "source=a target=b relatedFeature=a relatedFeature=b sourceFeature=a targetFeature=b",
		"n3m": "source=a target=c relatedFeature=a relatedFeature=c sourceFeature=a targetFeature=c",
		"n3f": "target=b target=c relatedFeature=b relatedFeature=c targetFeature=b targetFeature=c",
	}
	for name, stated := range want {
		if got[name] != stated {
			t.Errorf("%s states %q, want %q", name, got[name], stated)
		}
	}
	for _, format := range []convert.Format{convert.FormatAPIJSON, convert.FormatTurtle} {
		graph, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, format)
		if err != nil {
			t.Fatalf("to %v: %v", format, err)
		}
		back, err := convert.Convert("m", graph, format, convert.FormatSysML)
		if err != nil {
			t.Fatalf("from %v: %v", format, err)
		}
		if string(back) != src {
			t.Errorf("round trip through %v = %s, want %s", format, back, src)
		}
	}
}

// A transition or succession whose target is a library member (`then done`) relates both of its ends: the
// library element is linked, not left out as a name nothing declares would be.
func TestLibraryTargetIsARelatedFeature(t *testing.T) {
	t.Parallel()
	const src = `package T {
	state def S {
		state a;
		transition t1 first a then done;
	}
	action def A {
		action x;
		first x then done;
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
	successions := 0
	for _, element := range elements {
		if element["@type"] != "SuccessionAsUsage" {
			continue
		}
		successions++
		related, _ := element["relatedFeature"].([]any)
		targets, _ := element["targetFeature"].([]any)
		if len(related) != 2 || len(targets) != 1 || element["sourceFeature"] == nil {
			t.Errorf("succession %v: relatedFeature = %v, sourceFeature = %v, targetFeature = %v, want both ends", element["@id"], related, element["sourceFeature"], targets)
		}
	}
	if successions != 2 {
		t.Fatalf("got %d successions, want 2", successions)
	}
	for _, format := range []convert.Format{convert.FormatAPIJSON, convert.FormatTurtle} {
		graph, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, format)
		if err != nil {
			t.Fatalf("to %v: %v", format, err)
		}
		back, err := convert.Convert("m", graph, format, convert.FormatSysML)
		if err != nil {
			t.Fatalf("from %v: %v", format, err)
		}
		if string(back) != src {
			t.Errorf("%v round trip =\n%s\nwant\n%s", format, back, src)
		}
	}
}
