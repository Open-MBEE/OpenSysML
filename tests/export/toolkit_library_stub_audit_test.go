package export_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

const toolkitStubID = "11111111-2222-4333-8444-555555555555"

// toolkitKeptStub is the interchange form's element for library_identity's foreign-id stub
// when the fixture types it as class and states the further members given.
func toolkitKeptStub(t *testing.T, class, members string) map[string]any {
	t.Helper()
	document := bytes.Replace(toolkitFixture(t, "library_identity.toolkit.full.json"),
		[]byte(`"@type": "DataType"`), []byte(`"@type": "`+class+`"`+members), 1)
	graph, err := export.ReadAPIJSON(document)
	if err != nil {
		t.Fatalf("ReadAPIJSON: %v", err)
	}
	rewritten, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true})
	if err != nil {
		t.Fatalf("WriteAPIJSONWithOptions: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(rewritten, &elements); err != nil {
		t.Fatal(err)
	}
	for _, element := range elements {
		if element["@id"] == toolkitStubID {
			return element
		}
	}
	t.Fatalf("the element document holds no stub typed %s", class)
	return nil
}

// toolkitStubStated is what a kept stub knows of itself; every other property follows a rule.
var toolkitStubStated = map[string]any{
	"elementId": toolkitStubID, "qualifiedName": "ScalarValues::Real", "isLibraryElement": true,
	"name": "Real", "declaredName": "Real", "featureTarget": map[string]any{"@id": toolkitStubID},
}

// A kept library stub of any metaclass states each property as the writer derives it for an
// element with no members: stated facts, derived pairs in agreement, defaults, and empties.
func TestToolkitKeptLibraryStubFollowsTheWritersRules(t *testing.T) {
	t.Parallel()
	for _, class := range ontology.Classes() {
		t.Run(class.Name, func(t *testing.T) {
			t.Parallel()
			stub := toolkitKeptStub(t, class.Name, "")
			seen := map[string]bool{}
			for _, declared := range ontology.Properties() {
				property, ok := ontology.PropertyOf(class.Name, declared.Name)
				if !ok || seen[declared.Name] || declared.Name == "operand" {
					continue
				}
				seen[declared.Name] = true
				got, stated := stub[property.Name]
				var want any
				switch known, isKnown := toolkitStubStated[property.Name]; {
				case isKnown:
					want = known
				case property.Name == "isReference":
					want = stub["isComposite"] == false
				case property.Name == "mayTimeVary":
					want = stub["isVariable"]
				case property.Name == "isConjugated":
					want = stub["ownedConjugator"] != nil || class.Name == "ConjugatedPortDefinition"
				case property.Name == "isModelLevelEvaluable" && property.DefiningClass == "Expression":
					want = ontology.IsAncestorOrSelf(class.Name, "LiteralExpression") ||
						class.Name == "NullExpression" || class.Name == "MetadataAccessExpression"
				case property.Range == rdf.XSD+"boolean":
					want = property.HasDefault && property.Default == "true"
				case property.Many:
					want = []any{}
				}
				if !stated || !reflect.DeepEqual(got, want) {
					t.Errorf("%s = %v (stated %t), want %v", property.Name, got, stated, want)
				}
			}
		})
	}
}

// toolkitStubSchemaValid names metaclasses with no mandatory reference, whose stub is schema-valid.
var toolkitStubSchemaValid = []string{
	"Package", "LibraryPackage", "Namespace", "Type", "Classifier", "Class", "DataType", "Structure",
	"Feature", "PartDefinition", "AttributeDefinition", "ItemDefinition", "PartUsage", "AttributeUsage",
	"ItemUsage", "ReferenceUsage",
}

// Against the normative schema a kept stub of any metaclass states every required key and no other,
// and is invalid only where the schema demands a value the stub has none of.
func TestToolkitKeptLibraryStubAgainstTheNormativeSchema(t *testing.T) {
	t.Parallel()
	schemas := requireNormativeSchemas(t)
	valid := map[string]bool{}
	for _, class := range ontology.Classes() {
		stub := toolkitKeptStub(t, class.Name, "")
		gap := newNormativeSchemaGap()
		if err := gap.record(schemas, stub); err != nil {
			t.Fatal(err)
		}
		valid[class.Name] = gap.InvalidElements == 0
		if len(gap.MissingRequired) > 0 || len(gap.NonSchemaKeys) > 0 || len(gap.UnknownMetaclasses) > 0 {
			t.Errorf("%s: missing %v, non-schema %v, unknown %v", class.Name,
				gap.MissingRequired, gap.NonSchemaKeys, gap.UnknownMetaclasses)
		}
		for cell := range gap.InvalidValues {
			name, _, _ := strings.Cut(cell, " ")
			if value := stub[name]; value != nil && !reflect.DeepEqual(value, []any{}) {
				t.Errorf("%s: %s is invalid with the stated value %v", class.Name, cell, value)
			}
		}
	}
	for _, class := range toolkitStubSchemaValid {
		if !valid[class] {
			t.Errorf("a kept %s stub is not schema-valid", class)
		}
	}
}

// A kept stub whose name needs quoting keeps its escaped qualified name and its name in every
// form, and is refused read back with the name the direct read gives.
func TestToolkitKeptLibraryStubKeepsAQuotedName(t *testing.T) {
	t.Parallel()
	document := bytes.ReplaceAll(toolkitFixture(t, "library_unmatched.toolkit.full.json"),
		[]byte(`Missing::MissingType`), []byte(`Missing::'it\\'s'`))
	_, _, want := toolkitNotation(t, document)
	if want == nil || !strings.Contains(want.Error(), "Missing::it's") {
		t.Fatalf("direct read: %v, want the unmatched-library refusal", want)
	}
	graph, err := export.ReadAPIJSON(document)
	if err != nil {
		t.Fatal(err)
	}
	for _, form := range toolkitRewrittenForms {
		t.Run(form.name, func(t *testing.T) {
			t.Parallel()
			rewritten, err := export.WriteAPIJSONWithOptions(graph, form.options)
			if err != nil {
				t.Fatal(err)
			}
			var elements []map[string]any
			if err := json.Unmarshal(rewritten, &elements); err != nil {
				t.Fatal(err)
			}
			for _, element := range elements {
				if element["@id"] != toolkitStubID {
					continue
				}
				if got := element["qualifiedName"]; got != `Missing::'it\'s'` {
					t.Errorf("qualifiedName = %v", got)
				}
				if got, stated := element["name"]; form.options.Interchange && (!stated || got != "it's") {
					t.Errorf("name = %v", got)
				}
			}
			if _, _, err := toolkitNotation(t, rewritten); err == nil || err.Error() != want.Error() {
				t.Errorf("read back: %v\nwant: %v", err, want)
			}
		})
	}
}

// A kept feature stub that states its chaining features targets the last of them, not itself.
func TestToolkitKeptLibraryStubTargetsItsLastChainingFeature(t *testing.T) {
	t.Parallel()
	const link = "22222222-2222-4333-8444-555555555555"
	stub := toolkitKeptStub(t, "Feature", `, "chainingFeature": [{"@id": "`+link+`"}]`)
	if got, want := stub["featureTarget"], (map[string]any{"@id": link}); !reflect.DeepEqual(got, want) {
		t.Errorf("featureTarget = %v, want %v", got, want)
	}
}
