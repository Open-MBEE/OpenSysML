package export_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// TestAPIJSONNormativeSchemaRequiredProperties pins properties the normative schema requires that
// the interchange form left out: every element validates and the named one states its derived value.
func TestAPIJSONNormativeSchemaRequiredProperties(t *testing.T) {
	schemas := requireNormativeSchemas(t)
	cases := []struct {
		name, file, source string
		// element is the qualified name of the pinned element, or its metaclass where it has none.
		element, property string
		// want is the qualified name of the referenced element, a literal, "" for any reference, or
		// "none" for an empty list.
		want any
	}{
		{
			name: "an expression reading a library feature is model-level evaluable as that feature is",
			file: "m.kerml", source: "package P { feature x = Base::things; }\n",
			element: "FeatureReferenceExpression", property: "isModelLevelEvaluable", want: true,
		},
		{
			name: "a requirement definition declaring no subject has the inherited one",
			file: "m.sysml", source: "package P { requirement def R; }\n",
			element: "P::R", property: "subjectParameter", want: "",
		},
		{
			name: "a use case declaring no subject has the inherited one",
			file: "m.sysml", source: "package P { use case def U; }\n",
			element: "P::U", property: "subjectParameter", want: "",
		},
		{
			name: "a verification case inheriting the library objective verifies no requirement",
			file: "m.sysml", source: "package P { verification def V { subject v; } }\n",
			element: "P::V", property: "verifiedRequirement", want: "none",
		},
		{
			name: "a requirement's reqId is its declared short name",
			file: "m.sysml", source: "package P { requirement def <'1'> R; }\n",
			element: "P::R", property: "reqId", want: "1",
		},
		{
			name: "an enumerated value is typed by the enumeration definition owning it",
			file: "m.sysml", source: "package P { enum def K { enum a; b; } }\n",
			element: "P::K::b", property: "enumerationDefinition", want: "P::K",
		},
		{
			name: "a usage typed through a library feature it subsets has no individual definition",
			file: "m.sysml", source: "package P { part p :> Parts::parts; }\n",
			element: "P::p", property: "individualDefinition", want: nil,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			graph, err := convert.ModelGraph([]convert.Input{{Name: c.file, Data: []byte(c.source)}}, convert.Options{ID: export.IDUUID})
			if err != nil {
				t.Fatal(err)
			}
			document, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true})
			if err != nil {
				t.Fatal(err)
			}
			var elements []map[string]any
			if err := json.Unmarshal(document, &elements); err != nil {
				t.Fatal(err)
			}
			qualified := map[string]string{}
			for _, element := range elements {
				id, _ := element["@id"].(string)
				qualified[id], _ = element["qualifiedName"].(string)
			}
			parsed, err := jsonschema.UnmarshalJSON(bytes.NewReader(document))
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for i, instance := range parsed.([]any) {
				element := elements[i]
				metaclass, _ := element["@type"].(string)
				schema, known, err := schemas.of(metaclass)
				if err != nil || !known {
					t.Fatalf("no schema for %s: %v", metaclass, err)
				}
				if err := schema.Validate(instance); err != nil {
					t.Errorf("%s %v is invalid: %v", metaclass, element["qualifiedName"], err)
				}
				if name, _ := element["qualifiedName"].(string); name != c.element && metaclass != c.element {
					continue
				}
				found = true
				got, stated := element[c.property]
				if !stated {
					t.Errorf("%s states no %s", c.element, c.property)
					continue
				}
				if values, ok := got.([]any); ok {
					if c.want != "none" || len(values) != 0 {
						t.Errorf("%s.%s = %v, want %v", c.element, c.property, values, c.want)
					}
					continue
				}
				if reference, ok := got.(map[string]any); ok {
					id, _ := reference["@id"].(string)
					if want, _ := c.want.(string); c.want == nil || (want != "" && qualified[id] != want) {
						t.Errorf("%s.%s = %q (%s), want %v", c.element, c.property, qualified[id], id, c.want)
					}
					continue
				}
				if got != c.want || c.want == "" {
					t.Errorf("%s.%s = %v, want %v", c.element, c.property, got, c.want)
				}
			}
			if !found {
				t.Fatalf("no element %s", c.element)
			}
		})
	}
}
