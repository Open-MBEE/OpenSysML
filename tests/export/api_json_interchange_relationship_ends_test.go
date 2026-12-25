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

// externalInterchange writes model in the interchange form, lets edit reshape the elements as another
// writer might state them, and returns what the interchange form makes of that document.
func externalInterchange(t *testing.T, model string, edit func([]map[string]any)) []map[string]any {
	t.Helper()
	options := convert.Options{Interchange: true}
	document, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, options)
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	edit(elements)
	edited, err := json.Marshal(elements)
	if err != nil {
		t.Fatal(err)
	}
	document, err = convert.ConvertWith("m.json", edited, convert.FormatAPIJSON, convert.FormatAPIJSON, options)
	if err != nil {
		t.Fatal(err)
	}
	elements = nil
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	return elements
}

func referenceIDs(value any) []string {
	var ids []string
	if reference, single := value.(map[string]any); single {
		value = []any{reference}
	}
	references, _ := value.([]any)
	for _, reference := range references {
		id, _ := reference.(map[string]any)["@id"].(string)
		ids = append(ids, id)
	}
	return ids
}

// A document from another writer may state fewer ends than ours does: an import's target is the namespace
// or membership it states (KerML 8.3.2.4.4, 8.3.2.4.6), never the member and never an empty list.
func TestInterchangeReadsAnImportTargetFromTheEndAnotherWriterStates(t *testing.T) {
	const model = `package Lib { part def E; part def F; }
package P {
    private import Lib::*;
    private import Lib::E;
    private import Lib::F;
}`
	// In declaration order: no target; no target but importedElement stated; neither.
	dropped := [][]string{
		{"source", "target", "relatedElement", "importedElement"},
		{"target", "relatedElement"},
		{"source", "target", "relatedElement", "importedElement"},
	}
	isImport := func(element map[string]any) bool {
		return element["@type"] == "NamespaceImport" || element["@type"] == "MembershipImport"
	}
	elements := externalInterchange(t, model, func(elements []map[string]any) {
		index := 0
		for _, element := range elements {
			if !isImport(element) {
				continue
			}
			for _, property := range dropped[index] {
				delete(element, property)
			}
			index++
		}
		if index != len(dropped) {
			t.Fatalf("edited %d imports, want %d", index, len(dropped))
		}
	})
	index := 0
	for _, element := range elements {
		if !isImport(element) {
			continue
		}
		want := referenceIDs(element["importedNamespace"])
		if element["@type"] == "MembershipImport" {
			want = referenceIDs(element["importedMembership"])
		}
		if len(want) != 1 || !slices.Equal(referenceIDs(element["target"]), want) {
			t.Errorf("import %d (%v): target = %v, want %v", index, element["@type"], element["target"], want)
		}
		index++
	}
	if index != len(dropped) {
		t.Fatalf("read back %d imports, want %d", index, len(dropped))
	}
}

// A dependency's source is its clients and its target its suppliers (KerML 8.3.2.2.2), and relatedElement
// is source then target (8.3.2.1.3), also where another writer names an owner that is neither.
func TestInterchangeReadsADependencySourceFromItsClients(t *testing.T) {
	const model = `package P {
    part a; part b; part c;
    dependency d from a, b to c;
}`
	elements := externalInterchange(t, model, func(elements []map[string]any) {
		var owner any
		for _, element := range elements {
			if element["declaredName"] == "P" {
				owner = map[string]any{"@id": element["@id"]}
			}
		}
		for _, element := range elements {
			if element["@type"] == "Dependency" {
				delete(element, "source")
				delete(element, "target")
				delete(element, "relatedElement")
				element["owningRelatedElement"] = owner
			}
		}
	})
	seen := false
	for _, element := range elements {
		if element["@type"] != "Dependency" {
			continue
		}
		seen = true
		clients, suppliers := referenceIDs(element["client"]), referenceIDs(element["supplier"])
		if len(clients) != 2 || len(suppliers) != 1 {
			t.Fatalf("dependency states client %v, supplier %v", clients, suppliers)
		}
		if !slices.Equal(referenceIDs(element["source"]), clients) ||
			!slices.Equal(referenceIDs(element["target"]), suppliers) ||
			!slices.Equal(referenceIDs(element["relatedElement"]), slices.Concat(clients, suppliers)) {
			t.Errorf("dependency: source %v, target %v, relatedElement %v; client %v, supplier %v",
				element["source"], element["target"], element["relatedElement"], clients, suppliers)
		}
	}
	if !seen {
		t.Fatal("the dependency was not read back")
	}
}

// A document whose ownership loops under a connector's end is still converted: the walk for an end named
// by a name alone visits each element once.
func TestInterchangeConvertsOwnershipThatLoopsUnderAnEnd(t *testing.T) {
	const model = `part def X {
    part p; part q;
    connection c connect p to q;
}`
	looped := false
	elements := externalInterchange(t, model, func(elements []map[string]any) {
		byID := make(map[string]map[string]any, len(elements))
		for _, element := range elements {
			byID[element["@id"].(string)] = element
		}
		for _, element := range elements {
			if element["@type"] == "ConnectionUsage" {
				delete(element, "source")
				delete(element, "target")
			}
			if element["@type"] != "EndFeatureMembership" || looped {
				continue
			}
			for _, id := range referenceIDs(element["ownedRelatedElement"]) {
				end := byID[id]
				owned, _ := end["ownedRelationship"].([]any)
				end["ownedRelationship"] = append(owned, map[string]any{"@id": element["@id"]})
				looped = true
			}
		}
	})
	if !looped || len(elements) == 0 {
		t.Fatalf("looped %v, %d elements converted", looped, len(elements))
	}
}
