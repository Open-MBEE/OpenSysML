package export_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

const endChainModel = `package Assembly {
    port def Signal {
    }
    part def Device {
        in port input : Signal;
        out port output : Signal;
    }
    part def Station {
        part primary : Device;
        part standby : Device;
        connection handoff connect primary.output to standby.input;
    }
}
`

// The owner of a chain inside a connector end is structural. It does not name
// an endpoint to print in the place of the path through the part usage.
func TestConnectorEndChainOwner(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]convert.Options{
		"qualified":        {},
		"uuid":             {ID: export.IDUUID},
		"interchange":      {Interchange: true},
		"interchange UUID": {ID: export.IDUUID, Interchange: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			graph, err := convert.ConvertWith("station.sysml", []byte(endChainModel), convert.FormatSysML, convert.FormatAPIJSON, options)
			if err != nil {
				t.Fatal(err)
			}
			back, err := convert.Convert("station.json", graph, convert.FormatAPIJSON, convert.FormatSysML)
			if err != nil {
				t.Fatal(err)
			}
			if string(back) != endChainModel {
				t.Fatalf("wrong connection read back:\n%s", back)
			}
		})
	}
}

// A chain cannot name the other end as owner, nor can the end's reference
// subsetting point to the other end or its chain through a second spelling.
func TestConnectorEndChainOwnerDisagreement(t *testing.T) {
	t.Parallel()
	graph, err := convert.ConvertWith("station.sysml", []byte(endChainModel), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{ID: export.IDUUID})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"owner", "ownedReferenceSubsetting", "referencingFeature", "referencedFeature", "ownedRelatedElement", "target", "relatedElement"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			var elements []map[string]any
			if err := json.Unmarshal(graph, &elements); err != nil {
				t.Fatal(err)
			}
			chains := chainFeatures(elements)
			if len(chains) != 2 {
				t.Fatalf("got %d end chains, want two", len(chains))
			}
			left, right := chains[0], chains[1]
			if key != "owner" {
				byID := elementsByID(elements)
				link := "owningRelationship"
				if key == "ownedReferenceSubsetting" {
					link = "owner"
				}
				left, right = byID[refID(left[link])], byID[refID(right[link])]
			}
			if left[key] == nil || right[key] == nil {
				t.Fatalf("missing %s", key)
			}
			left[key] = right[key]
			bad, err := json.Marshal(elements)
			if err != nil {
				t.Fatal(err)
			}
			_, err = convert.Convert("station.json", bad, convert.FormatAPIJSON, convert.FormatSysML)
			var unsupported *export.UnsupportedError
			if !errors.As(err, &unsupported) {
				t.Fatalf("wanted an UnsupportedError for conflicting %s, got %v", key, err)
			}
		})
	}
}

// A direct end can still have an index when the other end is a chain.
// Rebuild the connector head from its ends, keeping their own spellings.
func TestConnectorEndChainOwnerDirectIndex(t *testing.T) {
	t.Parallel()
	model := strings.Replace(endChainModel, "part standby : Device;", "in port localInput : Signal[3];", 1)
	model = strings.Replace(model, "standby.input", "localInput#(2)", 1)
	doc, err := convert.ConvertWith("station.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{ID: export.IDUUID})
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(doc, &elements); err != nil {
		t.Fatal(err)
	}
	var connector, end map[string]any
	for _, element := range elements {
		if element["declaredName"] == "handoff" {
			connector = element
		}
		if element["sysx:sourceText"] == "localInput#(2)" && element["sysx:endElement"] != nil {
			end = element
		}
	}
	if connector == nil || end == nil {
		t.Fatal("missing connector or direct indexed end")
	}
	delete(connector, "sysx:sourceText")
	delete(connector, "sysx:sourceTail")
	read := func() ([]byte, error) {
		graph, err := json.Marshal(elements)
		if err != nil {
			t.Fatal(err)
		}
		return convert.Convert("station.json", graph, convert.FormatAPIJSON, convert.FormatSysML)
	}
	if back, err := read(); err != nil || string(back) != model {
		t.Fatalf("indexed direct end changed: %v\n%s", err, back)
	}
	delete(end, "sysx:endElement")
	back, err := read()
	var unsupported *export.UnsupportedError
	if !errors.As(err, &unsupported) || !strings.Contains(err.Error(), "sysx:endElement") {
		t.Fatalf("wanted an UnsupportedError naming sysx:endElement, got %v\n%s", err, back)
	}
	delete(end, "sysx:sourceText")
	whole := strings.Replace(model, "localInput#(2)", "localInput", 1)
	if back, err := read(); err != nil || string(back) != whole {
		t.Fatalf("whole-feature end changed: %v\n%s", err, back)
	}
}

func TestConnectorEndChainOwnerQuotedHash(t *testing.T) {
	t.Parallel()
	model := strings.Replace(endChainModel, "part standby : Device;", "in port 'local#(2)' : Signal;", 1)
	model = strings.Replace(model, "standby.input", "'local#(2)'", 1)
	doc, err := convert.ConvertWith("station.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{ID: export.IDUUID})
	if err != nil {
		t.Fatal(err)
	}
	if back, err := convert.Convert("station.json", doc, convert.FormatAPIJSON, convert.FormatSysML); err != nil || string(back) != model {
		t.Fatalf("quoted end changed: %v\n%s", err, back)
	}
}

func TestConnectorEndChainOwnerIndices(t *testing.T) {
	t.Parallel()
	model := strings.ReplaceAll(endChainModel, " : Signal;", " : Signal[3];")
	model = strings.Replace(model, "primary.output to standby.input", "primary.output#(1) to standby.input#(2)", 1)
	doc, err := convert.ConvertWith("station.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{ID: export.IDUUID})
	if err != nil {
		t.Fatal(err)
	}
	back, err := convert.Convert("station.json", doc, convert.FormatAPIJSON, convert.FormatSysML)
	if err != nil || string(back) != model {
		t.Fatalf("indexed ends changed: %v\n%s", err, back)
	}
	for _, name := range []string{"missing selector", "misplaced selector"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var elements []map[string]any
			if err := json.Unmarshal(doc, &elements); err != nil {
				t.Fatal(err)
			}
			chains := chainFeatures(elements)
			if len(chains) != 2 {
				t.Fatalf("got %d end chains, want two", len(chains))
			}
			chain := chains[0]
			end := elementsByID(elements)[refID(chain["owner"])]
			if end["sysx:endElement"] == nil {
				t.Fatal("missing index in test graph")
			}
			if name == "misplaced selector" {
				chain["sysx:endElement"] = end["sysx:endElement"]
				delete(end, "sysx:sourceText")
			}
			delete(end, "sysx:endElement")
			bad, err := json.Marshal(elements)
			if err != nil {
				t.Fatal(err)
			}
			_, err = convert.Convert("station.json", bad, convert.FormatAPIJSON, convert.FormatSysML)
			var unsupported *export.UnsupportedError
			if !errors.As(err, &unsupported) || !strings.Contains(err.Error(), "sysx:endElement") {
				t.Fatalf("wanted an UnsupportedError naming sysx:endElement, got %v", err)
			}
		})
	}
}
