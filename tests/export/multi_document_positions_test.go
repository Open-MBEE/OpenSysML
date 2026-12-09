package export_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

const (
	commentedA = "/* A */\npackage A {}\n"
	commentedB = "/* B */\npart { attribute y; }\npackage B {}\n"
	commentedC = "/* C */\npart { attribute y; }\npackage C {}\n"
)

// Unnamed root members of two documents are apart: each is addressed by its position among the
// model's root members, so two leading comments are two elements under two root namespaces (#2990).
func TestModelKeepsUnnamedRootMembersOfSeveralDocumentsApart(t *testing.T) {
	docs := modelDocuments(t, "a.sysml", commentedA, "b.sysml", commentedB)
	elements := apiElements(t, docs)
	for id, want := range map[string]string{
		"_400":    `"body":"A "`,
		"_402":    `"body":"B "`,
		"_403__y": `"sysx:positionalName":"@3::y"`,
	} {
		if !strings.Contains(elements[id], want) {
			t.Errorf("element %s = %s, want it to state %s", id, elements[id], want)
		}
	}
	for _, id := range []string{"_400_ns", "_402_ns"} {
		if !strings.Contains(elements[id], `"@type":"Namespace"`) {
			t.Errorf("no root namespace %s: %s", id, elements[id])
		}
	}
	graph, err := export.ModelToRDFWith(docs, export.IDUUID)
	if err != nil {
		t.Fatalf("uuid form: %v", err)
	}
	out, err := export.WriteAPIJSON(graph)
	if err != nil {
		t.Fatal(err)
	}
	var written []map[string]any
	if err := json.Unmarshal(out, &written); err != nil {
		t.Fatal(err)
	}
	comments := map[string]bool{}
	for _, e := range written {
		if e["@type"] == "Comment" {
			comments[e["@id"].(string)] = true
		}
	}
	if len(comments) != 2 {
		t.Errorf("uuid form writes the comments as %v, want two ids", comments)
	}
}

// A document written beside referenced ones writes the ids it has in the whole model, so a
// selection of documents names the elements the model does, and no referenced one's.
func TestWrittenDocumentKeepsItsModelPositionsBesideReferencedOnes(t *testing.T) {
	docs := modelDocuments(t, "a.sysml", commentedC, "b.sysml", commentedB, "c.sysml", commentedA)
	whole := apiElements(t, docs)
	for _, name := range []string{"a.sysml", "b.sysml", "c.sysml"} {
		selected := apiElements(t, referencing(docs, name))
		if len(selected) == 0 {
			t.Errorf("%s writes no element beside the referenced documents", name)
		}
		for id, element := range selected {
			if whole[id] != element {
				t.Errorf("%s writes %s as %s, which the whole model writes as %s", name, id, element, whole[id])
			}
		}
	}
	ids, err := export.NewElementIDs(referencing(docs, "b.sysml"))
	if err != nil {
		t.Fatalf("element ids beside referenced documents: %v", err)
	}
	if ids == nil {
		t.Fatal("no element ids")
	}
}
