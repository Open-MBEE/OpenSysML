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

// A document written beside referenced ones keeps the positions it has on its own,
// whichever documents come before it.
func TestWrittenDocumentKeepsItsRootPositionsBesideReferencedOnes(t *testing.T) {
	docs := modelDocuments(t, "a.sysml", commentedA, "b.sysml", commentedB)
	alone := apiElements(t, modelDocuments(t, "b.sysml", commentedB))
	beside := apiElements(t, referencing(docs, "b.sysml"))
	if len(alone) != len(beside) {
		t.Fatalf("b.sysml writes %d elements alone and %d beside a referenced a.sysml", len(alone), len(beside))
	}
	for id := range alone {
		if _, ok := beside[id]; !ok {
			t.Errorf("b.sysml alone writes %s, which it does not write beside a referenced a.sysml", id)
		}
	}
}
