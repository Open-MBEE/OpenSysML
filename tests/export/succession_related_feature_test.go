package export_test

import (
	"encoding/json"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// Every succession states the two features its ends relate as relatedFeature, named or not, beside the
// sourceFeature and targetFeature it already stated (KerML deriveConnectorRelatedFeature).
func TestSuccessionsStateRelatedFeature(t *testing.T) {
	t.Parallel()
	const src = `package P {
	attribute def Sig;
	action def Named { action a1; action a2; succession s first a1 then a2; }
	action def Unnamed { action a1; action a2; first a1 then a2; }
	action def Shorthand { action a1; action a2; first a1; then a2; }
	action def Declared { action a1; then action a2; }
	action def NodeEnds { action a1; first a1; then accept Sig; then action a3; }
	action def Guarded { action a1; decide d; succession g first d if true then a1; }
	state def Machine { state s1; state s2; transition t first s1 accept Sig then s2; }
	state def M { state s1; then s2; state s2; }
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
	successions := 0
	for _, element := range elements {
		if element["@type"] != "SuccessionAsUsage" {
			continue
		}
		if owner := refs(element["owner"]); len(owner) != 1 || byID[owner[0]] == nil {
			continue
		}
		successions++
		where := element["@id"]
		related := refs(element["relatedFeature"])
		source, target := refs(element["sourceFeature"]), refs(element["targetFeature"])
		if len(source) != 1 || len(target) != 1 {
			t.Errorf("%v: sourceFeature %v, targetFeature %v; want one each", where, source, target)
			continue
		}
		if len(related) != 2 || related[0] != source[0] || related[1] != target[0] {
			t.Errorf("%v: relatedFeature %v, want its source %v then its target %v", where, related, source, target)
		}
		if elements := refs(element["relatedElement"]); len(elements) != 2 {
			t.Errorf("%v: relatedElement %v, want the two related features", where, elements)
		}
	}
	if successions != 9 {
		t.Errorf("%d successions in the model, want 9", successions)
	}
}

// A succession to a chained end relates the chain Feature its end's ReferenceSubsetting references, not the chain's last step.
func TestChainedSuccessionRelatesItsEndsChainFeature(t *testing.T) {
	t.Parallel()
	const src = `package C {
	action def Named { action a1; action obj { action child; } succession s first a1 then obj.child; }
	action def Unnamed { action a1; action obj { action child; } first a1 then obj.child; }
	action def Shorthand { action a1; action obj { action child; } first a1; then obj.child; }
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
	id := func(value any) string {
		ref, _ := value.(map[string]any)
		text, _ := ref["@id"].(string)
		return text
	}
	successions := 0
	for _, element := range elements {
		if element["@type"] != "SuccessionAsUsage" {
			continue
		}
		successions++
		ends, _ := element["connectorEnd"].([]any)
		related, _ := element["relatedFeature"].([]any)
		relatedElements, _ := element["relatedElement"].([]any)
		if len(ends) != 2 || len(related) != 2 || len(relatedElements) != 2 {
			t.Errorf("%v: %d ends, relatedFeature %v, relatedElement %v; want two each", element["@id"], len(ends), related, relatedElements)
			continue
		}
		subsetting := byID[id(byID[id(ends[1])]["ownedReferenceSubsetting"])]
		referenced := id(subsetting["referencedFeature"])
		if referenced == "" || byID[referenced]["@type"] != "Feature" {
			t.Errorf("%v: the target end references %q, want a chain Feature", element["@id"], referenced)
		}
		if got := id(related[1]); got != referenced {
			t.Errorf("%v: relatedFeature ends at %v, want the chain Feature %v its target end references", element["@id"], got, referenced)
		}
		if got := id(relatedElements[1]); got != referenced {
			t.Errorf("%v: relatedElement ends at %v, want %v", element["@id"], got, referenced)
		}
	}
	if successions != 3 {
		t.Errorf("%d successions in the model, want 3", successions)
	}
}
