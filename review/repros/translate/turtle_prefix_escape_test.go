//go:build review_repro

package translate_repro_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// WriteTurtle writes prefix namespace IRIs (and labels) without escapeIRI,
// unlike every other IRI it writes. ParseTurtle decodes \u escapes inside an
// IRIREF without rejecting characters an IRIREF cannot hold, so a parsed
// document's prefix can close its own <...> and inject statements when the
// graph is written back out.
func TestTurtlePrefixNamespaceInjection(t *testing.T) {
	namespace := "urn:x> .\n<urn:inj> <urn:p> \"yes\" .\n#"
	raw := strings.ReplaceAll(namespace, ">", `\u003E`)
	raw = strings.ReplaceAll(raw, "\n", `\u000A`)
	src := "@prefix ex: <" + raw + "> .\n"
	g, err := rdf.ParseTurtle([]byte(src))
	if err != nil {
		t.Fatalf("setup parse failed: %v", err)
	}
	g.Add(rdf.IRI("urn:s"), rdf.IRI("urn:q"), rdf.String("v"))
	out := string(rdf.WriteTurtle(g))
	t.Logf("round-tripped Turtle:\n%s", out)
	parsed, err := rdf.ParseTurtle([]byte(out))
	if err != nil {
		t.Fatalf("WriteTurtle produced unparseable Turtle from a parsed graph: %v\n%s", err, out)
	}
	if parsed.Has(rdf.Triple{Subject: rdf.IRI("urn:inj"), Predicate: rdf.IRI("urn:p"), Object: rdf.String("yes")}) {
		t.Fatalf("prefix namespace injected a triple:\n%s", out)
	}
}
