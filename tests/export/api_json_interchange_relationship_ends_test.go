package export_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

const relationshipEndsModel = `package Lib {
    part def D;
    part def E;
    alias Dee for D;
    package Inner { part def F; }
}
package N {
    private import Lib::*;
    private import Lib::E;
    private import Lib::Dee;
    private import Lib::Inner::**;
    private import ScalarValues::*;
    private import ScalarValues::Real;
    private import ISQSpaceTime::breadth;
    private import Lib::*[@D];
    private import Missing::*;
    private import Lib::Absent;
    part a : D { out item o; }
    part b : D { in item i; }
    dependency dep from a to b;
    dependency multi from a, b to b, a;
    connection link connect a to b;
    flow f from a.o to b.i;
    message msg from a to b;
    message bare;
    allocation alloc allocate a to b;
    dependency lostTarget from a to Nowhere;
    dependency lostSource from Nowhere to a;
    connection lostEnd connect a to Nowhere;
    flow lostChain from a.o to Nowhere.i;
    allocation lostFirst allocate Nowhere to a;
    action def A {
        action s1;
        action s2;
        first s1 then s2;
    }
}
`

// A relationship states Relationship::source and ::target from the ends its own properties state (KerML
// 8.3.2.1.3), and an import its importedElement (8.3.2.4.4, 8.3.2.4.6); an unresolved name leaves them out.
func TestInterchangeStatesRelationshipEndsAndImportedElements(t *testing.T) {
	document, err := convert.ConvertWith("m.sysml", []byte(relationshipEndsModel),
		convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]map[string]any, len(elements))
	for _, element := range elements {
		byID[element["@id"].(string)] = element
	}
	id := func(value any) string {
		reference, _ := value.(map[string]any)
		identifier, _ := reference["@id"].(string)
		return identifier
	}
	name := func(value any) string {
		qualified, _ := byID[id(value)]["qualifiedName"].(string)
		return qualified
	}
	names := func(element map[string]any, property string) []string {
		values, stated := element[property].([]any)
		if !stated {
			return nil
		}
		out := make([]string, 0, len(values))
		for _, value := range values {
			out = append(out, name(value))
		}
		return out
	}

	var imports []map[string]any
	ends := make(map[string][2][]string)
	for _, element := range elements {
		switch element["@type"] {
		case "NamespaceImport", "MembershipImport":
			if name(element["importOwningNamespace"]) == "N" {
				imports = append(imports, element)
			}
		case "Dependency", "ConnectionUsage", "FlowUsage", "AllocationUsage":
			declared, _ := element["declaredName"].(string)
			ends[declared] = [2][]string{names(element, "source"), names(element, "target")}
		case "SuccessionAsUsage":
			ends["succession"] = [2][]string{names(element, "source"), names(element, "target")}
		}
	}

	for label, want := range map[string][2][]string{
		"dep":        {{"N::a"}, {"N::b"}},
		"multi":      {{"N::a", "N::b"}, {"N::b", "N::a"}},
		"link":       {{"N::a"}, {"N::b"}},
		"f":          {{"N::a"}, {"N::b"}},
		"msg":        {{"N::a"}, {"N::b"}},
		"bare":       {nil, nil}, // a message that states no ends
		"alloc":      {{"N::a"}, {"N::b"}},
		"succession": {{"N::A::s1"}, {"N::A::s2"}},
		// Beside an end whose name resolves to nothing, the other end is not completed.
		"lostTarget": {nil, {""}},
		"lostSource": {{""}, nil},
		"lostEnd":    {{"N::a"}, nil},
		"lostChain":  {{"N::a"}, nil},
		"lostFirst":  {nil, {"N::a"}},
	} {
		got, found := ends[label]
		if !found {
			t.Errorf("%s is not written", label)
			continue
		}
		if !slices.Equal(got[0], want[0]) || !slices.Equal(got[1], want[1]) {
			t.Errorf("%s: source %v, target %v; want %v, %v", label, got[0], got[1], want[0], want[1])
		}
	}

	if len(imports) != 10 {
		t.Fatalf("N owns %d imports; want 10", len(imports))
	}
	for index, want := range []struct {
		label string
		check func(map[string]any) bool
	}{
		{"namespace import", func(e map[string]any) bool { return name(e["importedElement"]) == "Lib" }},
		{"membership import", func(e map[string]any) bool { return name(e["importedElement"]) == "Lib::E" }},
		{"import of an alias", func(e map[string]any) bool { return name(e["importedElement"]) == "Lib::D" }},
		{"recursive import", func(e map[string]any) bool { return name(e["importedElement"]) == "Lib::Inner" }},
		{"library namespace import", func(e map[string]any) bool {
			return id(e["importedElement"]) != "" && id(e["importedElement"]) == id(e["importedNamespace"])
		}},
		{"library membership import", func(e map[string]any) bool {
			return id(e["importedElement"]) != "" && id(e["importedElement"]) != id(e["importedMembership"])
		}},
		{"import of a library alias", func(e map[string]any) bool {
			return id(e["importedElement"]) != "" && id(e["importedElement"]) != id(e["importedMembership"])
		}},
		{"filtered import", func(e map[string]any) bool {
			// The notation imports the filter package, which imports the namespace.
			return byID[id(e["importedElement"])]["@type"] == "Package" &&
				id(e["importedElement"]) == id(e["importedNamespace"])
		}},
		{"unresolved namespace import", func(e map[string]any) bool { _, stated := e["importedElement"]; return !stated }},
		{"unresolved membership import", func(e map[string]any) bool { _, stated := e["importedElement"]; return !stated }},
	} {
		if !want.check(imports[index]) {
			t.Errorf("%s: importedElement = %v (importedNamespace %v, importedMembership %v)", want.label,
				imports[index]["importedElement"], imports[index]["importedNamespace"], imports[index]["importedMembership"])
		}
	}
}
