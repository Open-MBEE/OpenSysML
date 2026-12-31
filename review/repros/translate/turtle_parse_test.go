//go:build review_repro

package translate_repro_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// Turtle allows a statement to end with '.' immediately followed by another
// statement, with or without intervening spaces. The parser's atStatementEnd
// only treats a '.' as the terminator when the rest of the line is blank, and
// readPrefixedName consumes/Trims a trailing dot, so legal single-line Turtle
// fails to parse.
func TestTurtleSingleLineStatements(t *testing.T) {
	src := `<urn:a> <urn:p> <urn:b>. <urn:c> <urn:q> "v" .`
	g, err := rdf.ParseTurtle([]byte(src))
	if err != nil {
		t.Fatalf("legal Turtle was rejected: %v", err)
	}
	if g.Len() != 2 {
		t.Fatalf("got %d triples, want 2", g.Len())
	}
}

func TestTurtlePrefixedNameFollowedByDot(t *testing.T) {
	src := `@prefix ex: <urn:ex:> .
ex:a ex:p ex:b. ex:c ex:q "v" .`
	if _, err := rdf.ParseTurtle([]byte(src)); err != nil {
		t.Fatalf("legal Turtle with prefixed single-line statement was rejected: %v", err)
	}
}
