package export

import (
	"errors"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// TestAPIJSONRefusesAPropertyWhoseMultiplicityIsNotAgreed checks that an element with
// no metaclass is not written with a property its declaring metaclasses disagree on.
func TestAPIJSONRefusesAPropertyWhoseMultiplicityIsNotAgreed(t *testing.T) {
	extension := func(property string) *rdf.Graph {
		graph := rdf.NewGraph()
		subject, typed := rdf.ElementIRIForID("extension"), rdf.ElementIRIForID("typed")
		graph.Add(subject, rdf.IRI(rdf.RDFType), rdf.IRI(rdf.OpenSysML+"Extension"))
		graph.Add(subject, rdf.SysMLTerm(property), typed)
		graph.Add(typed, rdf.IRI(rdf.RDFType), rdf.SysMLTerm("PartDefinition"))
		return graph
	}
	// Feature::type is unbounded and FeatureTyping::type is single.
	_, err := WriteAPIJSON(extension("type"))
	var refusal *UnsupportedError
	if !errors.As(err, &refusal) || !strings.Contains(refusal.What, "sysml:type") {
		t.Fatalf("WriteAPIJSON = %v, want an UnsupportedError naming sysml:type", err)
	}
	if _, err := WriteAPIJSON(extension("ownedRelationship")); err != nil {
		t.Fatalf("an agreed property was refused: %v", err)
	}
}
