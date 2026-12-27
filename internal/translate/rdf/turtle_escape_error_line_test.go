package rdf

import (
	"errors"
	"testing"
)

// A malformed escape cut by a line ending is reported on the line the escape
// is on, not on the line after it.
func TestTurtleMalformedEscapeIsReportedOnItsOwnLine(t *testing.T) {
	for _, ending := range []string{"\n", "\r\n", "\r"} {
		for _, c := range []struct{ name, line string }{
			{"backslash before the line ending", `<urn:s> <urn:p> "a\`},
			{"short \\u in a string", `<urn:s> <urn:p> "a\u00`},
			{"short \\U in a string", `<urn:s> <urn:p> "a\U000000`},
			{"short \\u in an IRI", `<urn:s> <urn:p> <urn:a\u00`},
		} {
			src := "@prefix ex: <urn:n#> ." + ending + c.line + ending + "1234567890\" ." + ending
			_, err := ParseTurtle([]byte(src))
			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Errorf("%s, line ending %q: got %v, want a ParseError", c.name, ending, err)
				continue
			}
			if pe.Line != 2 {
				t.Errorf("%s, line ending %q: error on line %d, want 2 (%v)", c.name, ending, pe.Line, err)
			}
		}
	}
}
