package export_test

import (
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
