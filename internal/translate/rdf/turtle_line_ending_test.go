package rdf

import (
	"errors"
	"strings"
	"testing"
)

// An error names the line it is on whichever line ending the file uses: a
// line feed, a carriage return and line feed, or a bare carriage return.
func TestTurtleErrorLineUnderEveryLineEnding(t *testing.T) {
	lines := []string{
		"@prefix ex: <urn:n#> .",
		"<urn:s> <urn:p> ex:a . # note",
		"",
		"<urn:s> <urn:p> ex:b#note",
		".",
		"<urn:s> <urn:p> ??? .",
	}
	for _, ending := range []string{"\n", "\r\n", "\r"} {
		_, err := ParseTurtle([]byte(strings.Join(lines, ending) + ending))
		var pe *ParseError
		if !errors.As(err, &pe) {
			t.Fatalf("line ending %q: got %v, want a ParseError", ending, err)
		}
		if pe.Line != len(lines) {
			t.Errorf("line ending %q: error on line %d, want %d (%v)", ending, pe.Line, len(lines), err)
		}
	}
}

// A carriage return inside a long string is a line too.
func TestTurtleErrorLineAfterACarriageReturnInALongString(t *testing.T) {
	_, err := ParseTurtle([]byte("<urn:s> <urn:p> \"\"\"a\rb\rc\"\"\" .\r<urn:s> <urn:p> ??? .\r"))
	var pe *ParseError
	if !errors.As(err, &pe) {
		t.Fatalf("got %v, want a ParseError", err)
	}
	if pe.Line != 4 {
		t.Errorf("error on line %d, want 4 (%v)", pe.Line, err)
	}
}
