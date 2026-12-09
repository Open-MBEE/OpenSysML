package export_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// unnamedRootModels are models whose documents each open with unnamed roots, with
// the positional names the roots take and the notation the model reads back as:
// each document's roots together, the documents in order.
var unnamedRootModels = []struct {
	name      string
	documents []string
	// roots are the positional names of the unnamed roots and what they own.
	roots    []string
	notation string
}{
	{
		name: "block comments",
		documents: []string{
			"a.sysml", "/* A */\npackage A {}\n",
			"b.sysml", "/* B */\npackage B {}\n",
		},
		roots:    []string{"@@a.sysml::@0", "@@b.sysml::@0"},
		notation: "comment /* A */\npackage A {\n}\ncomment /* B */\npackage B {\n}\n",
	},
	{
		name: "root imports",
		documents: []string{
			"c.sysml", "private import C::*;\npackage C {}\n",
			"d.sysml", "private import C::*;\npackage D {}\n",
		},
		roots:    []string{"@@c.sysml::@0", "@@d.sysml::@0"},
		notation: "private import C::*;\npackage C {\n}\nprivate import C::*;\npackage D {\n}\n",
	},
	{
		name: "unnamed packages, usages and relationships",
		documents: []string{
			"e.sysml", "package {\n    part def X;\n    part x : X;\n}\npart : E::Y;\npackage E {\n    part def Y;\n    doc /* d */\n}\n",
			"f.sysml", "package {\n    part def X;\n    part x : X {\n        part y;\n    }\n}\ndependency from F to E;\npackage F {\n}\n",
		},
		roots: []string{
			"@@e.sysml::@0", "@@e.sysml::@0::X", "@@e.sysml::@0::x", "@@e.sysml::@1",
			"@@f.sysml::@0", "@@f.sysml::@0::X", "@@f.sysml::@0::x", "@@f.sysml::@0::x::y", "@@f.sysml::@1",
		},
		notation: "package {\n    part def X;\n    part x : X;\n}\npart : E::Y;\npackage E {\n    part def Y;\n    doc /* d */\n}\n" +
			"package {\n    part def X;\n    part x : X {\n        part y;\n    }\n}\ndependency from F to E;\npackage F {\n}\n",
	},
	{
		name: "document names that spell separators",
		documents: []string{
			"dir::a%.sysml", "/* A */\npackage A {}\n",
			"dir::a%3A.sysml", "/* B */\npackage B {}\n",
		},
		roots:    []string{"@@dir%3A%3Aa%25.sysml::@0", "@@dir%3A%3Aa%253A.sysml::@0"},
		notation: "comment /* A */\npackage A {\n}\ncomment /* B */\npackage B {\n}\n",
	},
}

// positionalNames are the sysx:positionalName values a graph states.
func positionalNames(graph *rdf.Graph) map[string]bool {
	names := map[string]bool{}
	for _, t := range graph.Triples() {
		if t.Predicate.Value == rdf.OpenSysML+"positionalName" {
			names[t.Object.Value] = true
		}
	}
	return names
}

// Each document of a model counts the positions of its unnamed roots from zero, so
// a root with no name is named under its document; two documents opening with a
// comment, an import or an unnamed package are then different elements, in either
// id form, and the model reads back as notation through Turtle and API JSON (#2990).
func TestModelOfSeveralDocumentsNamesUnnamedRootsByDocument(t *testing.T) {
	for _, tc := range unnamedRootModels {
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			t.Run(tc.name+"/"+idFormName(id), func(t *testing.T) {
				graph, err := export.ModelToRDFWith(modelDocuments(t, tc.documents...), id)
				if err != nil {
					t.Fatalf("the model does not convert: %v", err)
				}
				names := positionalNames(graph)
				for _, root := range tc.roots {
					if !names[root] {
						t.Errorf("no element is named %s; the positional names are %v", root, names)
					}
				}
				for name := range names {
					if !strings.HasPrefix(name, "@@") && strings.HasPrefix(name, "@") {
						t.Errorf("the root %s is not named under its document", name)
					}
				}
				turtle, err := rdf.ParseTurtle(rdf.WriteTurtle(graph))
				if err != nil {
					t.Fatal(err)
				}
				fromTurtle, err := export.ToSysML(turtle)
				if err != nil {
					t.Fatalf("the Turtle does not read back: %v", err)
				}
				if string(fromTurtle) != tc.notation {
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
				// The notation read back is one document, which converts again.
				again, err := export.ModelToRDFWith(modelDocuments(t, "model.sysml", string(fromTurtle)), id)
				if err != nil {
					t.Fatalf("the notation read back does not convert: %v", err)
				}
				if _, err := export.ToSysML(again); err != nil {
					t.Errorf("the notation read back does not read back again: %v", err)
				}
			})
		}
	}
}

// Written alone, with the model's other documents only referenced, a document's
// unnamed roots keep the names and ids they have in the whole model, and the
// document reads back as its own notation.
func TestModelDocumentWrittenAloneKeepsItsUnnamedRootNames(t *testing.T) {
	docs := modelDocuments(t,
		"a.sysml", "/* A */\nprivate import A::*;\npackage A {}\n",
		"b.sysml", "/* B */\nprivate import B::*;\npackage B {}\n",
	)
	for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
		whole, err := export.ModelToRDFWith(docs, id)
		if err != nil {
			t.Fatal(err)
		}
		subjects := map[string]bool{}
		for _, s := range whole.Subjects() {
			subjects[s.Value] = true
		}
		for document, notation := range map[string]string{
			"a.sysml": "comment /* A */\nprivate import A::*;\npackage A {\n}\n",
			"b.sysml": "comment /* B */\nprivate import B::*;\npackage B {\n}\n",
		} {
			graph, err := export.ModelToRDFWith(referencing(docs, document), id)
			if err != nil {
				t.Fatalf("%s alone (%s): %v", document, idFormName(id), err)
			}
			for name := range positionalNames(graph) {
				if strings.HasPrefix(name, "@") && !strings.HasPrefix(name, "@@"+document+"::") {
					t.Errorf("%s alone (%s) names a root %s", document, idFormName(id), name)
				}
			}
			for _, s := range graph.Subjects() {
				if _, positional := graph.Lexical(s, rdf.OpenSysML+"positionalName"); positional && !subjects[s.Value] {
					t.Errorf("%s alone (%s) writes the subject %s, which the whole model does not", document, idFormName(id), s.Value)
				}
			}
			out, err := export.ToSysML(graph)
			if err != nil {
				t.Fatalf("%s alone (%s) does not read back: %v", document, idFormName(id), err)
			}
			if string(out) != notation {
				t.Errorf("%s alone (%s) reads back as\n%s\nwant\n%s", document, idFormName(id), out, notation)
			}
		}
	}
}

// One document is not named under itself: its unnamed roots keep the positions
// `@0`, `@1`, ... whether it is converted alone or as a model of one document.
func TestModelOfOneDocumentKeepsRootPositions(t *testing.T) {
	docs := modelDocuments(t, "a.sysml", "/* A */\nprivate import A::*;\npackage A {}\n")
	for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
		model, err := export.ModelToRDFWith(docs, id)
		if err != nil {
			t.Fatal(err)
		}
		alone, err := export.ToRDFWith(docs[0].File, docs[0].Root, id)
		if err != nil {
			t.Fatal(err)
		}
		for form, graph := range map[string]*rdf.Graph{"a model of one document": model, "one document": alone} {
			names := positionalNames(graph)
			if len(names) != 2 || !names["@0"] || !names["@1"] {
				t.Errorf("%s (%s) names its unnamed roots %v, want @0 and @1", form, idFormName(id), names)
			}
		}
		modelJSON, err := export.WriteAPIJSON(model)
		if err != nil {
			t.Fatal(err)
		}
		var elements []map[string]any
		if err := json.Unmarshal(modelJSON, &elements); err != nil {
			t.Fatal(err)
		}
		for _, e := range elements {
			if elementID, _ := e["@id"].(string); strings.Contains(elementID, "sysml") {
				t.Errorf("a model of one document (%s) writes the @id %s, which names the document", idFormName(id), elementID)
			}
		}
	}
}
