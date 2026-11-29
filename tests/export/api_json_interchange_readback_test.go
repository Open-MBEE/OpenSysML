package export_test

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// interchangeReadBack is the notation a toolkit export reads back as once written in the interchange form.
func interchangeReadBack(t *testing.T, name string) ([]byte, error) {
	t.Helper()
	graph, err := export.ReadAPIJSON(toolkitFixture(t, name))
	if err != nil {
		t.Fatal(err)
	}
	document, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	written, err := export.ReadAPIJSON(document)
	if err != nil {
		t.Fatal(err)
	}
	return export.ToSysMLWarn(written, nil)
}

// A derived featuringType is the owning type restated, never a `featured by` the notation states.
func TestAPIJSONInterchangeReadsBackWithoutAStatedFeaturing(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"feature_chains.toolkit.compact.json": "interface ic : II connect launchVehicle.instrumentUnit.pip to supplier.pip;",
		"flow_ends.toolkit.full.json":         "flow of Payload from source.holder.payload to target.holder.payload;",
		"satisfy_by.toolkit.full.json":        "satisfy mission by vehicle.engine;",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, err := interchangeReadBack(t, name)
			if err != nil {
				t.Fatalf("the interchange form does not read back: %v", err)
			}
			if !strings.Contains(string(out), want) {
				t.Errorf("the notation read back does not state %q:\n%s", want, out)
			}
			if strings.Contains(string(out), "featured by") {
				t.Errorf("the notation read back states a featuring no TypeFeaturing declares:\n%s", out)
			}
		})
	}
}

// interchangeReadBackRefusals are the exports whose interchange form does not read back, each with
// its refusal (https://github.com/Open-MBEE/OpenSysML/issues/2784); an entry leaves once it does.
var interchangeReadBackRefusals = map[string]string{
	"library_identity.toolkit.full.json":    "the graph defines no element with id",
	"library_unmatched.toolkit.full.json":   "the graph defines no element with id",
	"p10.toolkit.compact.json":              "a feature reference names the feature it reads",
	"qualified_usages.toolkit.compact.json": "does not read back as a reference",
}

// Every toolkit export reads back from the interchange form as the notation the export itself reads as.
func TestAPIJSONInterchangeReadsBackAsTheExportDoes(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob(filepath.Join("testdata", "interchange", "*.toolkit.*.json*"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no toolkit export found: %v", err)
	}
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".gz")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, err := interchangeReadBack(t, name)
			if refusal, refused := interchangeReadBackRefusals[name]; refused {
				if err == nil || !strings.Contains(err.Error(), refusal) {
					t.Fatalf("the interchange form reads back as %v, want the refusal %q: drop the entry if it now reads back", err, refusal)
				}
				return
			}
			if err != nil {
				t.Fatalf("the interchange form does not read back: %v", err)
			}
			graph, err := export.ReadAPIJSON(toolkitFixture(t, name))
			if err != nil {
				t.Fatal(err)
			}
			want, err := export.ToSysMLWarn(graph, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out, want) {
				t.Errorf("the interchange form reads back as other notation than the export:\n--- export ---\n%s\n--- interchange ---\n%s", want, out)
			}
		})
	}
}

// engineFeaturing is the satisfy_by export with `engine` declared `featured by Engine` when
// declared is set, and its featuringType stated as the given element ids, or left out for none.
func engineFeaturing(t *testing.T, declared bool, featuringTypes ...string) []byte {
	t.Helper()
	const engine, engineDefinition = "ee07e7cd-9d04-587e-a211-c7fb4dabbbde", "2d014161-d2a0-590a-9330-3f63dacbab49"
	const featuring = "aaaaaaaa-0000-4000-8000-000000000001"
	reference := func(id string) map[string]string { return map[string]string{"@id": id} }
	var elements []map[string]any
	if err := json.Unmarshal(toolkitFixture(t, "satisfy_by.toolkit.full.json"), &elements); err != nil {
		t.Fatal(err)
	}
	for _, element := range elements {
		if element["@id"] != engine {
			continue
		}
		delete(element, "featuringType")
		if len(featuringTypes) > 0 {
			stated := make([]map[string]string, len(featuringTypes))
			for i, id := range featuringTypes {
				stated[i] = reference(id)
			}
			element["featuringType"] = stated
		}
		if declared {
			element["ownedRelationship"] = append(element["ownedRelationship"].([]any), reference(featuring))
			element["ownedTypeFeaturing"] = []map[string]string{reference(featuring)}
		}
	}
	if declared {
		elements = append(elements, map[string]any{
			"@id": featuring, "@type": "TypeFeaturing", "elementId": featuring,
			"featureOfType": reference(engine), "featuringType": reference(engineDefinition),
			"owningFeatureOfType": reference(engine), "owningRelatedElement": reference(engine),
			"source": []map[string]string{reference(engine)}, "target": []map[string]string{reference(engineDefinition)},
			"relatedElement": []map[string]string{reference(engine), reference(engineDefinition)},
			"isImplied":      false, "isImpliedIncluded": true, "isLibraryElement": false,
		})
	}
	document, err := json.Marshal(elements)
	if err != nil {
		t.Fatal(err)
	}
	return document
}

// statedFeaturingTypes are the ids an element document states as the featuringType of `engine`.
func statedFeaturingTypes(t *testing.T, document []byte) []string {
	t.Helper()
	var elements []map[string]json.RawMessage
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, element := range elements {
		if string(element["name"]) != `"engine"` {
			continue
		}
		var featuringTypes []map[string]string
		if err := json.Unmarshal(element["featuringType"], &featuringTypes); err != nil {
			t.Fatal(err)
		}
		for _, featuringType := range featuringTypes {
			ids = append(ids, featuringType["@id"])
		}
	}
	return ids
}

// A featuringType list that mixes a declared featuring with the derived owning type reads back
// as the declared one alone: the list restated beside it is dropped with the derived member.
func TestAPIJSONReadsADeclaredFeaturingBesideADerivedOne(t *testing.T) {
	t.Parallel()
	const vehicleDefinition, engineDefinition = "f7e7d98d-2960-5f44-88a5-f76924c19597", "2d014161-d2a0-590a-9330-3f63dacbab49"
	for name, test := range map[string]struct {
		document    []byte
		interchange bool
		want        string
	}{
		"derived by the interchange form": {engineFeaturing(t, true), true, "part engine : Engine featured by Engine;"},
		"stated beside the declared one":  {engineFeaturing(t, true, vehicleDefinition, engineDefinition), false, "part engine : Engine featured by Engine;"},
		"stated with none declared":       {engineFeaturing(t, false, vehicleDefinition, engineDefinition), false, "part engine : Engine;"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			document := test.document
			if test.interchange {
				graph, err := export.ReadAPIJSON(document)
				if err != nil {
					t.Fatal(err)
				}
				if document, err = export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true}); err != nil {
					t.Fatal(err)
				}
				if stated := statedFeaturingTypes(t, document); len(stated) != 2 {
					t.Fatalf("the interchange form states the featuring types %v of engine, want the derived one beside the declared one", stated)
				}
			}
			graph, err := export.ReadAPIJSON(document)
			if err != nil {
				t.Fatal(err)
			}
			out, err := export.ToSysMLWarn(graph, nil)
			if err != nil {
				t.Fatalf("the document does not read back: %v", err)
			}
			if !strings.Contains(string(out), test.want) {
				t.Errorf("the notation read back does not state %q:\n%s", test.want, out)
			}
		})
	}
}
