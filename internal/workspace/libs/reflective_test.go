package libs

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// TestReflectiveDeclarationsNameTheMetamodelTable pins that the bundled reflective library declares every
// class and enumeration of the metamodel table exactly once, in the package declaring it and not one re-exporting it.
func TestReflectiveDeclarationsNameTheMetamodelTable(t *testing.T) {
	declared := ReflectiveDeclarations()
	table, err := ontology.CurrentTable(declared)
	if err != nil {
		t.Fatal(err)
	}
	perPackage := map[string]int{}
	for _, class := range table.Classes {
		pkg, name, ok := cutLast(class.QualifiedName)
		if !ok || name != class.Name {
			t.Errorf("class %s is qualified %q, want a package and its own name", class.Name, class.QualifiedName)
		}
		perPackage[pkg]++
	}
	for _, enumeration := range table.Enumerations {
		if _, name, ok := cutLast(enumeration.QualifiedName); !ok || name != enumeration.Name {
			t.Errorf("enumeration %s is qualified %q, want a package and its own name", enumeration.Name, enumeration.QualifiedName)
		}
	}
	for pkg := range perPackage {
		if !slices.Contains([]string{"KerML::Root", "KerML::Core", "KerML::Kernel", "SysML::Systems"}, pkg) {
			t.Errorf("%d classes are declared in %s, which is no package of the abstract syntax", perPackage[pkg], pkg)
		}
	}
	for name, want := range map[string]string{
		"PartUsage":            "SysML::Systems::PartUsage",
		"Comment":              "KerML::Root::Comment",
		"Feature":              "KerML::Core::Feature",
		"Connector":            "KerML::Kernel::Connector",
		"FeatureDirectionKind": "KerML::Core::FeatureDirectionKind",
		"TriggerKind":          "SysML::Systems::TriggerKind",
	} {
		if got := declared[name]; !slices.Equal(got, []string{want}) {
			t.Errorf("%s is declared as %v, want %s alone", name, got, want)
		}
	}
}

func cutLast(qualified string) (pkg, name string, ok bool) {
	at := strings.LastIndex(qualified, "::")
	if at < 0 {
		return "", qualified, false
	}
	return qualified[:at], qualified[at+2:], true
}
