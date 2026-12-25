package export

import (
	"fmt"
	"strings"
	"testing"
)

// TestReadAPIJSONHoldsNoRoomForNulls reads addressed elements whose properties are mostly null:
// the graph is sized for the triples stated, since its storage outlives the reading.
func TestReadAPIJSONHoldsNoRoomForNulls(t *testing.T) {
	const elements = 200
	properties := []string{"declaredShortName", "owner", "owningMembership", "owningNamespace", "owningRelationship",
		"owningType", "owningFeatureMembership", "owningDefinition", "owningUsage", "lifeClass", "multiplicity", "owningFeature"}
	var nulls strings.Builder
	for _, property := range properties {
		fmt.Fprintf(&nulls, "%q:null,", property)
	}
	var document strings.Builder
	document.WriteString("[")
	for i := range elements {
		if i > 0 {
			document.WriteString(",")
		}
		fmt.Fprintf(&document, `{"@type":"PartDefinition","@id":"P%d",%s"declaredName":"Pump%d","qualifiedName":"Pump%d"}`, i, nulls.String(), i, i)
	}
	document.WriteString("]")
	graph, err := ReadAPIJSON([]byte(document.String()))
	if err != nil {
		t.Fatal(err)
	}
	stated := len(graph.Triples())
	if stated < 2*elements {
		t.Fatalf("the graph states %d triples, want the type and name of %d elements", stated, elements)
	}
	if held := cap(graph.Triples()); held > 2*stated {
		t.Errorf("the graph states %d triples in storage for %d: room is held for the %d nulls", stated, held, len(properties)*elements)
	}
}
