//go:build review_repro

package translate_repro_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// A language tag arriving from an external RDF source (SPARQL JSON's xml:lang)
// is never validated before WriteTurtle concatenates it after '@'. A tag holding
// a newline and Turtle punctuation injects statements into the document.
func TestTurtleLanguageTagIsNotEscaped(t *testing.T) {
	g := rdf.NewGraph()
	term, err := rdf.LangString("hi", "en .\n<urn:s> <urn:p> \"injected\" .\n#")
	if err != nil {
		return
	}
	g.Add(rdf.IRI("urn:s"), rdf.SysMLTerm("note"), term)
	out := string(rdf.WriteTurtle(g))
	t.Logf("WriteTurtle output:\n%s", out)
	if !strings.Contains(out, `"injected"`) {
		t.Fatalf("setup did not produce expected marker output:\n%s", out)
	}
	// A correct writer must reject or sanitize the tag; the produced Turtle must
	// at least parse back without inventing a triple the graph never held.
	parsed, err := rdf.ParseTurtle([]byte(out))
	if err != nil {
		t.Fatalf("EVERY valid graph should serialize to parseable Turtle, got parse error: %v\n%s", err, out)
	}
	if parsed.Has(rdf.Triple{Subject: rdf.IRI("urn:s"), Predicate: rdf.IRI("urn:p"), Object: rdf.String("injected")}) {
		t.Fatalf("language tag injected a triple into the graph:\n%s", out)
	}
}
