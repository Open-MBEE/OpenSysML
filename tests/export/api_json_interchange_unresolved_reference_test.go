package export_test

import (
	"encoding/json"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A member the export names by name alone (`{"@ref": "kg"}`) is written to the interchange form as
// a reference, with the name as the body of a TextualRepresentation its membership owns.
func TestInterchangeCarriesAMemberNamedByNameAlone(t *testing.T) {
	t.Parallel()
	graph, err := export.ReadAPIJSON(toolkitFixture(t, "p10.toolkit.compact.json"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true})
	if err != nil {
		t.Fatalf("to the interchange form: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(out, &elements); err != nil {
		t.Fatalf("the interchange form is not a list of elements: %v", err)
	}
	byID := map[string]map[string]any{}
	for _, element := range elements {
		byID[element["@id"].(string)] = element
	}
	membership := byID["fddb9241-d941-58e2-a9b1-4e29c37d15b4"]
	member, _ := membership["memberElement"].(map[string]any)
	if id, _ := member["@id"].(string); id == "" {
		t.Fatalf("the membership states memberElement %v, want a reference", membership["memberElement"])
	}
	carried := 0
	for _, element := range elements {
		if element["@type"] != "TextualRepresentation" || element["language"] != "x-sysmlv2-unresolved-reference" {
			continue
		}
		represented, _ := element["representedElement"].(map[string]any)
		if represented["@id"] == membership["@id"] {
			carried++
			if element["body"] != "kg" {
				t.Errorf("the carrier's body is %v, want kg", element["body"])
			}
			if owning, _ := element["owningRelationship"].(map[string]any); byID[owning["@id"].(string)] == nil {
				t.Errorf("the carrier's owning relationship %v is no element of the document", element["owningRelationship"])
			}
		}
	}
	if carried != 1 {
		t.Errorf("%d TextualRepresentations carry the name, want 1", carried)
	}
}
