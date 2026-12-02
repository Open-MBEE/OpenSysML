package export_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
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

// The definitions and the usage of the satisfy_by export the featuring tests state featurings over.
const (
	satisfyEngine             = "ee07e7cd-9d04-587e-a211-c7fb4dabbbde"
	satisfyVehicleDefinition  = "f7e7d98d-2960-5f44-88a5-f76924c19597"
	satisfyEngineDefinition   = "2d014161-d2a0-590a-9330-3f63dacbab49"
	satisfyMissionRequirement = "9591768d-756a-55a2-a746-66a99cebffad"
)

// engineFeaturing is the satisfy_by export with `engine` declared `featured by` each of the
// declared types, and its featuringType stated as the given element ids, or left out for none.
func engineFeaturing(t *testing.T, declared []string, featuringTypes ...string) []byte {
	t.Helper()
	reference := func(id string) map[string]string { return map[string]string{"@id": id} }
	references := func(ids []string) []map[string]string {
		out := make([]map[string]string, len(ids))
		for i, id := range ids {
			out[i] = reference(id)
		}
		return out
	}
	featurings := make([]string, len(declared))
	for i := range declared {
		featurings[i] = fmt.Sprintf("aaaaaaaa-0000-4000-8000-%012d", i+1)
	}
	var elements []map[string]any
	if err := json.Unmarshal(toolkitFixture(t, "satisfy_by.toolkit.full.json"), &elements); err != nil {
		t.Fatal(err)
	}
	for _, element := range elements {
		if element["@id"] != satisfyEngine {
			continue
		}
		delete(element, "featuringType")
		if len(featuringTypes) > 0 {
			element["featuringType"] = references(featuringTypes)
		}
		owned := element["ownedRelationship"].([]any)
		for _, featuring := range featurings {
			owned = append(owned, reference(featuring))
		}
		element["ownedRelationship"] = owned
		element["ownedTypeFeaturing"] = references(featurings)
	}
	for i, featuring := range featurings {
		ends := []string{satisfyEngine, declared[i]}
		elements = append(elements, map[string]any{
			"@id": featuring, "@type": "TypeFeaturing", "elementId": featuring,
			"featureOfType": reference(satisfyEngine), "featuringType": reference(declared[i]),
			"owningFeatureOfType": reference(satisfyEngine), "owningRelatedElement": reference(satisfyEngine),
			"source": references(ends[:1]), "target": references(ends[1:]), "relatedElement": references(ends),
			"isImplied": false, "isImpliedIncluded": true, "isLibraryElement": false,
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

// A stated featuringType list reads back member by member: the owning type the graph derives is
// dropped, a declared featuring stays, and a type nothing derives stays as a `featured by` too.
func TestAPIJSONReadsADeclaredFeaturingBesideADerivedOne(t *testing.T) {
	t.Parallel()
	declared := []string{satisfyEngineDefinition}
	for name, test := range map[string]struct {
		document    []byte
		interchange bool
		want        string
	}{
		"derived by the interchange form": {engineFeaturing(t, declared), true, "part engine : Engine featured by Engine;"},
		"stated beside the declared one":  {engineFeaturing(t, declared, satisfyVehicleDefinition, satisfyEngineDefinition), false, "part engine : Engine featured by Engine;"},
		"stated with none declared":       {engineFeaturing(t, nil, satisfyVehicleDefinition, satisfyEngineDefinition), false, "part engine : Engine featured by Engine;"},
		"owning type alone":               {engineFeaturing(t, nil, satisfyVehicleDefinition), false, "part engine : Engine;"},
		"owning type and an underived":    {engineFeaturing(t, nil, satisfyVehicleDefinition, satisfyMissionRequirement), false, "part engine : Engine featured by MissionRequirement;"},
		"an underived type alone":         {engineFeaturing(t, nil, satisfyMissionRequirement), false, "part engine : Engine featured by MissionRequirement;"},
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

// The featuringType list keeps the order of the declared featurings it states once its derived
// member is dropped, whatever order the graph holds the typed triples in.
func TestAPIJSONReadsDeclaredFeaturingsInTheOrderTheirListStates(t *testing.T) {
	t.Parallel()
	declared := []string{satisfyEngineDefinition, satisfyMissionRequirement}
	graph, err := export.ReadAPIJSON(engineFeaturing(t, declared, satisfyVehicleDefinition, satisfyEngineDefinition, satisfyMissionRequirement))
	if err != nil {
		t.Fatal(err)
	}
	var engine rdf.Term
	for _, subject := range graph.Subjects() {
		if id, _ := graph.Lexical(subject, rdf.SysML+"elementId"); id == satisfyEngine {
			engine = subject
		}
	}
	// Only the list is left to state the order: the owned relationships go, the triples reverse.
	graph.RewriteTriples(func(triple *rdf.Triple) bool {
		return triple.Subject != engine || rdf.LocalName(triple.Predicate.Value) != "ownedRelationship"
	})
	typed := graph.Objects(engine, rdf.SysML+"featuringType")
	if len(typed) != 3 {
		t.Fatalf("engine has %d typed featuring types, want the derived one and the two declared", len(typed))
	}
	slices.Reverse(typed)
	graph.ReorderObjects(engine, rdf.SysML+"featuringType", typed)
	out, err := export.ToSysMLWarn(graph, nil)
	if err != nil {
		t.Fatalf("the graph does not read back: %v", err)
	}
	if want := "part engine : Engine featured by Engine, MissionRequirement;"; !strings.Contains(string(out), want) {
		t.Errorf("the notation read back does not state %q:\n%s", want, out)
	}
}

// A stated featuring type the feature's declared TypeFeaturings do not carry is refused by name,
// never dropped: the featurings the document materializes deny it.
func TestAPIJSONRefusesAFeaturingTypeItsTypeFeaturingsDeny(t *testing.T) {
	t.Parallel()
	document := engineFeaturing(t, []string{satisfyVehicleDefinition}, satisfyVehicleDefinition, satisfyMissionRequirement)
	graph, err := export.ReadAPIJSON(document)
	if err != nil {
		t.Fatal(err)
	}
	out, err := export.ToSysMLWarn(graph, nil)
	if err == nil {
		t.Fatalf("the document reads back, want a refusal naming the undeclared featuring type:\n%s", out)
	}
	if want := "they state SatisfyCases::MissionRequirement, which no materialized relationship element carries"; !strings.Contains(err.Error(), want) {
		t.Errorf("the refusal does not name the undeclared featuring type by its qualified name (%q): %v", want, err)
	}
	if strings.Contains(err.Error(), satisfyMissionRequirement) {
		t.Errorf("the refusal names the undeclared featuring type by its id, which is the fallback for a nameless element: %v", err)
	}
}

// A graph with qualified ids, whose connector ends are the mapping's own nodes, reads back from the
// interchange form: the derived ownedElement naming an end is an ownership edge, not an expression.
func TestAPIJSONInterchangeReadsBackAGraphWithQualifiedIDs(t *testing.T) {
	t.Parallel()
	const src = `package P {
    action def Example {
        in x;
        out result;
        action compute {
            in value;
            out output;
        }
        binding compute.value = x;
        binding result = compute.output;
    }
}
`
	graph := turtleOf(t, "m.sysml", src)
	want, err := export.ToSysMLWarn(graph, nil)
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
	got, err := export.ToSysMLWarn(written, nil)
	if err != nil {
		t.Fatalf("the interchange form does not read back: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the interchange form reads back as other notation than the graph:\n--- graph ---\n%s\n--- interchange ---\n%s", want, got)
	}
}
