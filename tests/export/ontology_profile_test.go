package export_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// TestGoldenGraphsInOntologyProfile writes every golden graph in the ontology
// profile: the profile states nothing the ontology disagrees with, keeps every
// statement, and moves to the extension namespace exactly the statements the
// default profile's gate inventories as outside the metamodel, with those of
// an element whose class is an extension.
func TestGoldenGraphsInOntologyProfile(t *testing.T) {
	t.Parallel()
	qualified, moved := 0, 0
	properties := make(map[string]bool)
	for _, property := range ontology.Properties() {
		properties[property.IRI] = true
	}
	for _, golden := range goldenGraphs(t) {
		name := filepath.Base(golden.path)
		profiled, unmapped := ontology.Profile(golden.graph)
		if profiled.Len() != golden.graph.Len() {
			t.Errorf("%s: the profile holds %d statements, the graph %d", name, profiled.Len(), golden.graph.Len())
		}
		for _, violation := range ontology.CheckProfile(profiled) {
			t.Errorf("%s: the profile disagrees with the ontology: %s", name, violation)
		}
		outside := make(map[[3]string]int)
		for _, violation := range ontology.Check(golden.graph) {
			if violation.Kind != ontology.UnknownClass && violation.Kind != ontology.AbstractClass {
				outside[[3]string{violation.Subject, violation.Class, violation.Property}]++
			}
		}
		for _, statement := range unmapped {
			// An element of an extension class is outside every property's domain.
			if _, declared := ontology.LookupClass(statement.Class); !declared {
				continue
			}
			key := [3]string{statement.Subject, statement.Class, statement.Property}
			if outside[key] == 0 {
				t.Errorf("%s: the profile moved %s of the %s <%s> to the extension namespace, which the ontology gate accepts",
					name, statement.Property, statement.Class, statement.Subject)
				continue
			}
			outside[key]--
		}
		for key, left := range outside {
			if left != 0 {
				t.Errorf("%s: the profile qualified %s of the %s <%s>, which the ontology gate reports", name, key[2], key[1], key[0])
			}
		}
		// A moved statement takes a name of its own: none the default profile writes.
		for _, triple := range golden.graph.Triples() {
			if strings.HasPrefix(triple.Predicate.Value, rdf.OpenSysML+ontology.UnmappedPrefix) {
				t.Errorf("%s: the default profile states <%s>, a name the ontology profile keeps for moved statements", name, triple.Predicate.Value)
			}
		}
		moved += len(unmapped)
		for _, triple := range profiled.Triples() {
			if properties[triple.Predicate.Value] {
				qualified++
			}
		}
	}
	if qualified == 0 || moved == 0 {
		t.Fatalf("%d statements qualified and %d moved: the gate is vacuous", qualified, moved)
	}
	t.Logf("%d statements under ontology property IRIs, %d in the extension namespace", qualified, moved)
}
