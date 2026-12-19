package export

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// A kept stub states each derived flag as the writer's rule gives it from what the stub states.
func TestInterchangeLibraryStubDerivesItsFlags(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		metaclass string
		stated    apiJSONObject
		want      map[string]any
	}{
		{"composite unstated", "AttributeUsage", nil, map[string]any{"isReference": true, "isComposite": false}},
		{"referential", "AttributeUsage", apiJSONObject{{key: "isComposite", value: false}},
			map[string]any{"isReference": true}},
		{"composite", "AttributeUsage", apiJSONObject{{key: "isComposite", value: true}},
			map[string]any{"isReference": false}},
		{"not referential", "PartUsage", apiJSONObject{{key: "isReference", value: false}},
			map[string]any{"isComposite": true}},
		{"variable", "PartUsage", apiJSONObject{{key: "isVariable", value: true}},
			map[string]any{"mayTimeVary": true}},
		{"may time vary", "PartUsage", apiJSONObject{{key: "mayTimeVary", value: true}},
			map[string]any{"isVariable": true}},
		{"not variable", "PartUsage", nil, map[string]any{"isVariable": false, "mayTimeVary": false}},
		{"variable feature", "Feature", apiJSONObject{{key: "isVariable", value: true}},
			map[string]any{"isVariable": true}},
		{"conjugated port definition", "ConjugatedPortDefinition", nil, map[string]any{"isConjugated": true}},
		{"port definition", "PortDefinition", nil, map[string]any{"isConjugated": false}},
		{"owned conjugator", "PortDefinition",
			apiJSONObject{{key: "ownedConjugator", value: APIJSONReference{ID: "c"}}},
			map[string]any{"isConjugated": true}},
		{"unchained feature", "Feature", apiJSONObject{{key: "@id", value: "f"}},
			map[string]any{"featureTarget": APIJSONReference{ID: "f"}}},
		{"chained feature", "Feature", apiJSONObject{{key: "@id", value: "f"},
			{key: "chainingFeature", value: []any{APIJSONReference{ID: "a"}, APIJSONReference{ID: "b"}}}},
			map[string]any{"featureTarget": APIJSONReference{ID: "b"}}},
		{"quoted name", "DataType", nil, map[string]any{"name": "it's", "declaredName": "it's"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			element := append(apiJSONObject{{key: pQualifiedName, value: `Lib::'it\'s'`}}, test.stated...)
			stub := interchangeLibraryStub(rdf.SysML+test.metaclass, element)
			for key, want := range test.want {
				if got := apiJSONMemberValue(stub, key); got != want {
					t.Errorf("%s = %v, want %v", key, got, want)
				}
			}
		})
	}
}
