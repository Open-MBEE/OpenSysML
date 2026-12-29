package ontology

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

func profileFixture() *rdf.Graph {
	g := rdf.NewGraph()
	part := rdf.ElementIRIForID("P-a")
	typing := rdf.ElementIRIForID("P-a-typing")
	note := rdf.ElementIRIForID("P-note")
	g.Add(part, rdf.IRI(rdf.RDFType), rdf.SysMLTerm("PartUsage"))
	g.Add(part, rdf.SysMLTerm("declaredName"), rdf.String("a"))
	g.Add(part, rdf.SysMLTerm("type"), rdf.ElementIRIForID("P-A"))
	g.Add(part, rdf.SysMLTerm("lowerBound"), rdf.Int(1))
	g.Add(part, rdf.SysMLTerm("specializes"), rdf.ElementIRIForID("P-b"))
	g.Add(part, rdf.SysMLTerm("owner"), rdf.String("unresolved"))
	g.Add(part, rdf.OpenSysMLTerm("memberIndex"), rdf.Int(0))
	g.Add(typing, rdf.IRI(rdf.RDFType), rdf.SysMLTerm("FeatureTyping"))
	g.Add(typing, rdf.SysMLTerm("type"), rdf.ElementIRIForID("P-A"))
	g.Add(note, rdf.IRI(rdf.RDFType), rdf.OpenSysMLTerm("Note"))
	g.Add(note, rdf.SysMLTerm("body"), rdf.String("text"))
	return g
}

// TestProfileQualifiesPropertiesByDefiningMetaclass pins the profile's term
// mapping: each metamodel property under the IRI of the metaclass declaring it.
func TestProfileQualifiesPropertiesByDefiningMetaclass(t *testing.T) {
	t.Parallel()
	source := profileFixture()
	before := source.Len()
	profiled, moved := Profile(source)
	if source.Len() != before || !source.HasProperty(rdf.ElementIRIForID("P-a"), rdf.SysML+"declaredName") {
		t.Fatal("Profile changed the graph it was given")
	}
	part := rdf.ElementIRIForID("P-a")
	typing := rdf.ElementIRIForID("P-a-typing")
	note := rdf.ElementIRIForID("P-note")
	want := []rdf.Triple{
		{Subject: part, Predicate: rdf.IRI(rdf.RDFType), Object: rdf.SysMLTerm("PartUsage")},
		{Subject: part, Predicate: rdf.SysMLTerm("Element_declaredName"), Object: rdf.String("a")},
		// One name, two declarations: the subject's metaclass picks.
		{Subject: part, Predicate: rdf.SysMLTerm("Feature_type"), Object: rdf.ElementIRIForID("P-A")},
		{Subject: typing, Predicate: rdf.SysMLTerm("FeatureTyping_type"), Object: rdf.ElementIRIForID("P-A")},
		// Declared on another metaclass, declared nowhere, a literal where the range is an element.
		{Subject: part, Predicate: rdf.OpenSysMLTerm("flexo_lowerBound"), Object: rdf.Int(1)},
		{Subject: part, Predicate: rdf.OpenSysMLTerm("flexo_specializes"), Object: rdf.ElementIRIForID("P-b")},
		{Subject: part, Predicate: rdf.OpenSysMLTerm("flexo_owner"), Object: rdf.String("unresolved")},
		{Subject: part, Predicate: rdf.OpenSysMLTerm("memberIndex"), Object: rdf.Int(0)},
		{Subject: note, Predicate: rdf.IRI(rdf.RDFType), Object: rdf.OpenSysMLTerm("Note")},
		{Subject: note, Predicate: rdf.OpenSysMLTerm("flexo_body"), Object: rdf.String("text")},
	}
	for _, triple := range want {
		if !profiled.Has(triple) {
			t.Errorf("profile graph lacks %v", triple)
		}
	}
	if profiled.Len() != len(want)+1 { // the FeatureTyping's rdf:type
		t.Errorf("profile graph has %d triples, want %d", profiled.Len(), len(want)+1)
	}
	if violations := CheckProfile(profiled); len(violations) != 0 {
		t.Errorf("profile graph violations = %v, want none", violations)
	}
	if violations := CheckProfile(source); len(violations) != 7 {
		t.Errorf("the unqualified graph has %d profile violations, want its 7 SysML-namespace statements: %v", len(violations), violations)
	}
	if IsProfiled(source) || !IsProfiled(profiled) {
		t.Errorf("IsProfiled = %v for the unqualified graph and %v for its profile, want false and true", IsProfiled(source), IsProfiled(profiled))
	}
	if len(moved) != 4 {
		t.Errorf("moved = %v, want the four statements with no ontology term", moved)
	}
}

// TestProfileOfAGraphWithNoOntologyTerm pins that a profile graph whose every
// SysML statement moved to the extension namespace is still told from a
// default-profile graph.
func TestProfileOfAGraphWithNoOntologyTerm(t *testing.T) {
	t.Parallel()
	g := rdf.NewGraph()
	part := rdf.ElementIRIForID("P-a")
	g.Add(part, rdf.IRI(rdf.RDFType), rdf.SysMLTerm("PartUsage"))
	g.Add(part, rdf.SysMLTerm("specializes"), rdf.ElementIRIForID("P-b"))
	profiled, moved := Profile(g)
	if len(moved) != 1 || !profiled.HasProperty(part, rdf.OpenSysML+"flexo_specializes") {
		t.Fatalf("moved = %v, want the one statement under sysx:flexo_specializes", moved)
	}
	if IsProfiled(g) || !IsProfiled(profiled) {
		t.Errorf("IsProfiled = %v for the graph and %v for its profile, want false and true", IsProfiled(g), IsProfiled(profiled))
	}
}

// TestProfileReadsTheMetaclassAmongUnrelatedTypes pins that a type outside the
// metamodel stated first does not hide the subject's metaclass.
func TestProfileReadsTheMetaclassAmongUnrelatedTypes(t *testing.T) {
	t.Parallel()
	g := rdf.NewGraph()
	part := rdf.ElementIRIForID("P-a")
	g.Add(part, rdf.IRI(rdf.RDFType), rdf.IRI("http://www.w3.org/2002/07/owl#NamedIndividual"))
	g.Add(part, rdf.IRI(rdf.RDFType), rdf.SysMLTerm("Feature"))
	g.Add(part, rdf.IRI(rdf.RDFType), rdf.SysMLTerm("PartUsage"))
	g.Add(part, rdf.SysMLTerm("declaredName"), rdf.String("a"))
	profiled, moved := Profile(g)
	if len(moved) != 0 || !profiled.HasProperty(part, rdf.SysML+"Element_declaredName") {
		t.Errorf("moved = %v, want the name under sysml:Element_declaredName", moved)
	}
	if violations := Check(g); len(violations) != 0 {
		t.Errorf("Check = %v, want none", violations)
	}
}
