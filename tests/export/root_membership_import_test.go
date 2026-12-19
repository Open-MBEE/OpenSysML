package export_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// rootMembershipImports are models of two documents importing or exposing a root by its
// membership, and the notation read back.
var rootMembershipImports = []struct {
	name      string
	documents []string
	notation  string
}{
	{
		name: "membership import of a root",
		documents: []string{
			"a.sysml", "package P { part a; }\npackage Q { private import P; }\n",
			"b.sysml", "package Other {\n    part p;\n}\n",
		},
		notation: "package P {\n    part a;\n}\npackage Q {\n    private import P;\n}\npackage Other {\n    part p;\n}\n",
	},
	{
		name: "recursive expose of a root",
		documents: []string{
			"a.sysml", "package P {\n    part a;\n}\nview v {\n    expose P::**;\n}\n",
			"b.sysml", "package Other {\n    part p;\n}\n",
		},
		notation: "package P {\n    part a;\n}\nview v {\n    expose P::**;\n}\npackage Other {\n    part p;\n}\n",
	},
	{
		name: "a root of another document whose name ends as a membership id does",
		documents: []string{
			"a.sysml", "package Q {\n    private import P_om;\n    private import P;\n}\n",
			"b.sysml", "package P {\n    part a;\n}\npackage P_om {\n    part b;\n}\n",
		},
		notation: "package Q {\n    private import P_om;\n    private import P;\n}\npackage P {\n    part a;\n}\npackage P_om {\n    part b;\n}\n",
	},
}

// An import of a root's membership reads back in a model of several documents, in either id form:
// the graph leaves the root's membership out, and the import still names the root.
func TestMembershipImportOfRootReadsBackInModelOfSeveralDocuments(t *testing.T) {
	t.Parallel()
	for _, tc := range rootMembershipImports {
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			t.Run(tc.name+"/"+idFormName(id), func(t *testing.T) {
				graph, err := export.ModelToRDFWith(modelDocuments(t, tc.documents...), id)
				if err != nil {
					t.Fatalf("the model does not convert: %v", err)
				}
				turtle, err := rdf.ParseTurtle(rdf.WriteTurtle(graph))
				if err != nil {
					t.Fatal(err)
				}
				fromTurtle, err := export.ToSysML(turtle)
				if err != nil {
					t.Errorf("the Turtle does not read back: %v", err)
				} else if string(fromTurtle) != tc.notation {
					t.Errorf("the Turtle reads back as\n%s\nwant\n%s", fromTurtle, tc.notation)
				}
				apiJSON, err := export.WriteAPIJSON(graph)
				if err != nil {
					t.Fatal(err)
				}
				fromJSON, err := export.APIJSONToSysML(apiJSON, nil)
				if err != nil {
					t.Fatalf("the API JSON does not read back: %v", err)
				}
				if string(fromJSON) != tc.notation {
					t.Errorf("the API JSON reads back as\n%s\nwant\n%s", fromJSON, tc.notation)
				}
			})
		}
	}
}

// API JSON whose root memberships carry ids of the writer's own choosing still imports the root
// each membership owns, also where one's id is the id this project mints for another root.
func TestMembershipImportOfRootFollowsForeignMembershipIDs(t *testing.T) {
	t.Parallel()
	documents := []string{
		"a.sysml", "package P {\n    part a;\n}\npackage R {\n    part b;\n}\npackage Q {\n    private import P;\n}\n",
		"b.sysml", "package Other {\n    part p;\n}\n",
	}
	notation := documents[1] + documents[3]
	graph, err := export.ModelToRDFWith(modelDocuments(t, documents...), export.IDQualifiedName)
	if err != nil {
		t.Fatalf("the model does not convert: %v", err)
	}
	apiJSON, err := export.WriteAPIJSON(graph)
	if err != nil {
		t.Fatal(err)
	}
	for name, ids := range map[string]*strings.Replacer{
		"swapped with another root's": strings.NewReplacer(`"P_om"`, `"R_om"`, `"R_om"`, `"P_om"`),
		"a uuid":                      strings.NewReplacer(`"P_om"`, `"11111111-2222-3333-4444-555555555555"`),
	} {
		t.Run(name, func(t *testing.T) {
			foreign := ids.Replace(string(apiJSON))
			if foreign == string(apiJSON) {
				t.Fatal("the API JSON does not state the membership id P_om")
			}
			got, err := export.APIJSONToSysML([]byte(foreign), nil)
			if err != nil {
				t.Fatalf("the API JSON does not read back: %v", err)
			}
			if string(got) != notation {
				t.Errorf("the API JSON reads back as\n%s\nwant\n%s", got, notation)
			}
		})
	}
}

// foreignRootMembershipModels state every way a model refers to a root membership: one import,
// several of one root, a recursive expose, and an import of a root of another document.
var foreignRootMembershipModels = []struct {
	name      string
	documents []string
}{
	{"one import", []string{
		"a.sysml", "package P {\n    part a;\n}\npackage R {\n    part b;\n}\npackage Q {\n    private import P;\n}\n",
		"b.sysml", "package Other {\n    part p;\n}\n",
	}},
	{"imports of several roots, one twice", []string{
		"a.sysml", "package P {\n    part a;\n}\npackage R {\n    part b;\n}\npackage Q {\n    private import P;\n    private import R;\n}\npackage S {\n    public import P;\n}\n",
		"b.sysml", "package Other {\n    part p;\n}\n",
	}},
	{"a recursive expose", []string{
		"a.sysml", "package P {\n    part a;\n}\nview v {\n    expose P::**;\n}\n",
		"b.sysml", "package Other {\n    part p;\n}\n",
	}},
	{"a root of another document", []string{
		"a.sysml", "package Q {\n    private import P;\n    private import Other;\n}\n",
		"b.sysml", "package P {\n    part a;\n}\npackage Other {\n    part p;\n}\n",
	}},
	{"one document", []string{
		"a.sysml", "package P {\n    part a;\n}\npackage R {\n    part b;\n}\npackage Q {\n    private import P;\n}\n",
	}},
}

// rootMembershipIDs are the ids of the memberships the document wrappers of an API JSON own, in order.
func rootMembershipIDs(t *testing.T, elements []map[string]any) []string {
	t.Helper()
	var ids []string
	for _, element := range elements {
		if element["@type"] != "Namespace" || element["owner"] != nil {
			continue
		}
		owned, _ := element["ownedRelationship"].([]any)
		for _, membership := range owned {
			ids = append(ids, membership.(map[string]any)["@id"].(string))
		}
	}
	if len(ids) < 2 {
		t.Fatalf("the API JSON states %d root memberships, want two or more", len(ids))
	}
	return ids
}

// API JSON whose root memberships carry foreign ids reads as the API JSON under this project's ids
// does, whichever property refers to one: a single reference, a collection of one and an ordered
// collection of several, in both id forms, written on as notation, API JSON and Turtle.
func TestForeignRootMembershipIDsReadAsMintedOnes(t *testing.T) {
	t.Parallel()
	foreignIDs := map[string]func(ids []string, i int) string{
		"fresh uuids": func(_ []string, i int) string { return fmt.Sprintf("11111111-2222-3333-4444-%012d", i) },
		"rotated":     func(ids []string, i int) string { return ids[(i+1)%len(ids)] },
		"reversed":    func(ids []string, i int) string { return ids[len(ids)-1-i] },
		"one foreign only": func(ids []string, i int) string {
			if i == 0 {
				return "11111111-2222-3333-4444-555555555555"
			}
			return ids[i]
		},
	}
	collections := map[string]func(element map[string]any){
		"as written": func(map[string]any) {},
		"with the collections an import derives": func(element map[string]any) {
			membership, stated := element["importedMembership"]
			if !stated {
				return
			}
			element["relatedElement"] = []any{element["importOwningNamespace"], membership}
			element["target"] = []any{membership}
			element["ownedRelatedElement"] = []any{}
		},
	}
	for _, model := range foreignRootMembershipModels {
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			graph, err := export.ModelToRDFWith(modelDocuments(t, model.documents...), id)
			if err != nil {
				t.Fatalf("%s does not convert: %v", model.name, err)
			}
			minted, err := export.WriteAPIJSON(graph)
			if err != nil {
				t.Fatal(err)
			}
			for collectionName, restate := range collections {
				var elements []map[string]any
				if err := json.Unmarshal(minted, &elements); err != nil {
					t.Fatal(err)
				}
				for _, element := range elements {
					restate(element)
				}
				restated, err := json.Marshal(elements)
				if err != nil {
					t.Fatal(err)
				}
				want := readings(t, restated)
				ids := rootMembershipIDs(t, elements)
				for foreignName, foreignID := range foreignIDs {
					name := strings.Join([]string{model.name, idFormName(id), collectionName, foreignName}, "/")
					t.Run(name, func(t *testing.T) {
						pairs := make([]string, 0, 2*len(ids))
						for i, minted := range ids {
							pairs = append(pairs, `"`+minted+`"`, `"`+foreignID(ids, i)+`"`)
						}
						foreign := strings.NewReplacer(pairs...).Replace(string(restated))
						if foreign == string(restated) {
							t.Fatal("the API JSON states no root membership id")
						}
						got := readings(t, []byte(foreign))
						for _, form := range []string{"notation", "api-json", "turtle", "notation of the turtle"} {
							if got[form] != want[form] {
								t.Errorf("the %s differs from the one under minted ids:\n%s\nwant\n%s", form, got[form], want[form])
							}
						}
					})
				}
			}
		}
	}
}

// readings are what an API JSON reads as: notation, API JSON and Turtle, and the notation of that Turtle.
func readings(t *testing.T, apiJSON []byte) map[string]string {
	t.Helper()
	notation, err := export.APIJSONToSysML(apiJSON, nil)
	if err != nil {
		t.Fatalf("the API JSON does not read back: %v", err)
	}
	graph, err := export.ReadAPIJSON(apiJSON)
	if err != nil {
		t.Fatal(err)
	}
	rewritten, err := export.WriteAPIJSON(graph)
	if err != nil {
		t.Fatalf("the API JSON read does not write again: %v", err)
	}
	turtle := rdf.WriteTurtle(graph)
	parsed, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatal(err)
	}
	fromTurtle, err := export.ToSysML(parsed)
	if err != nil {
		t.Fatalf("the Turtle of the API JSON does not read back: %v", err)
	}
	return map[string]string{
		"notation": string(notation), "api-json": string(rewritten),
		"turtle": string(turtle), "notation of the turtle": string(fromTurtle),
	}
}
