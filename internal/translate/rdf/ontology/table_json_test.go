package ontology

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestTableRecordSpellsTheProperties pins the JSON spelling tools outside this
// module read: object ranges by metaclass name, datatype ranges by IRI, upper -1 for many.
func TestTableRecordSpellsTheProperties(t *testing.T) {
	out, err := MarshalTable(declaredInTest())
	if err != nil {
		t.Fatal(err)
	}
	var table Table
	if err := json.Unmarshal(out, &table); err != nil {
		t.Fatal(err)
	}
	byName := map[string]TableProperty{}
	for _, p := range table.Properties {
		byName[p.DefiningClass+"::"+p.Name] = p
	}
	owned := byName["Element::ownedRelationship"]
	if owned.Kind != "object" || owned.Range != "Relationship" || owned.Upper != -1 || !owned.Ordered {
		t.Errorf("Element::ownedRelationship = %+v, want an ordered many object property ranging over Relationship", owned)
	}
	name := byName["Element::declaredName"]
	if name.Kind != "datatype" || name.Range != "http://www.w3.org/2001/XMLSchema#string" || name.Upper != 1 {
		t.Errorf("Element::declaredName = %+v, want a single xsd:string datatype property", name)
	}
	direction := byName["Feature::direction"]
	if direction.Range != "FeatureDirectionKind" {
		t.Errorf("Feature::direction ranges over %q, want the enumeration by name", direction.Range)
	}
	abstract := byName["Type::isAbstract"]
	if abstract.Default == nil || *abstract.Default != "false" {
		t.Errorf("Type::isAbstract default = %v, want \"false\"", abstract.Default)
	}
	if table.Metamodel != Version || table.PilotTag != SourceTag || table.PilotCommit != SourceCommit {
		t.Errorf("header = %+v, want the table's", table)
	}
}

// TestTableRecordKeepsAFiniteUpperBound pins that a finite bound above one is written as is.
func TestTableRecordKeepsAFiniteUpperBound(t *testing.T) {
	finite := tableProperty(Property{Name: "x", DefiningClass: "Element", Many: true, Upper: 3})
	if finite.Upper != 3 {
		t.Errorf("upper = %d, want 3", finite.Upper)
	}
	if single := tableProperty(Property{Name: "y", DefiningClass: "Element"}); single.Upper != 1 {
		t.Errorf("single-valued upper = %d, want 1", single.Upper)
	}
	if unspecified := tableProperty(Property{Name: "z", DefiningClass: "Element", Upper: -2}); unspecified.Upper != -2 {
		t.Errorf("unspecified upper = %d, want -2 as ecore states it", unspecified.Upper)
	}
}

// declaredInTest declares every class and enumeration of the table once, in a package named Lib.
func declaredInTest() map[string][]string {
	declared := map[string][]string{}
	for _, c := range classes {
		declared[c.Name] = []string{"Lib::" + c.Name}
	}
	for _, e := range enumerations {
		declared[e.Name] = []string{"Lib::" + e.Name}
	}
	return declared
}

// TestTableRecordQualifiesClassesAndEnumerations pins that each class and enumeration carries the one
// qualified name given for it, after the fields the record had before, and that its table key stays the bare name.
func TestTableRecordQualifiesClassesAndEnumerations(t *testing.T) {
	table, err := CurrentTable(declaredInTest())
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, c := range table.Classes {
		if c.QualifiedName != "Lib::"+c.Name {
			t.Errorf("class %s is qualified %q", c.Name, c.QualifiedName)
		}
		if keys[c.Name] {
			t.Errorf("class name %s keys two entries", c.Name)
		}
		keys[c.Name] = true
	}
	for _, e := range table.Enumerations {
		if e.QualifiedName != "Lib::"+e.Name {
			t.Errorf("enumeration %s is qualified %q", e.Name, e.QualifiedName)
		}
		if keys[e.Name] {
			t.Errorf("enumeration name %s keys two entries", e.Name)
		}
		keys[e.Name] = true
	}
	class, err := json.Marshal(TableClass{Name: "PartUsage", Parents: []string{"ItemUsage"}, QualifiedName: "SysML::Systems::PartUsage"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"name":"PartUsage","abstract":false,"parents":["ItemUsage"],"qualifiedName":"SysML::Systems::PartUsage"}`; string(class) != want {
		t.Errorf("class entry = %s, want %s", class, want)
	}
	enumeration, err := json.Marshal(TableEnumeration{Name: "TriggerKind", Literals: []string{"when"}, QualifiedName: "SysML::Systems::TriggerKind"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"name":"TriggerKind","literals":["when"],"qualifiedName":"SysML::Systems::TriggerKind"}`; string(enumeration) != want {
		t.Errorf("enumeration entry = %s, want %s", enumeration, want)
	}
}

// TestTableRecordRefusesAnUndeclaredOrAmbiguousName pins that a class or enumeration the reflective
// library declares never or several times fails the whole table, naming each one.
func TestTableRecordRefusesAnUndeclaredOrAmbiguousName(t *testing.T) {
	declared := declaredInTest()
	delete(declared, "PartUsage")
	declared["Comment"] = []string{"KerML::Root::Comment", "Other::Comment"}
	declared["TriggerKind"] = nil
	table, err := CurrentTable(declared)
	if err == nil {
		t.Fatal("the table was written with a class undeclared and another declared twice")
	}
	if len(table.Classes) != 0 {
		t.Errorf("a failed table still carries %d classes", len(table.Classes))
	}
	for _, want := range []string{
		"metaclass PartUsage: the reflective library declares none of the name",
		"metaclass Comment: the reflective library declares 2 of the name: KerML::Root::Comment, Other::Comment",
		"enumeration TriggerKind: the reflective library declares none of the name",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not report %q", err, want)
		}
	}
	if _, err := MarshalTable(declared); err == nil {
		t.Error("MarshalTable wrote a table CurrentTable refuses")
	}
}
