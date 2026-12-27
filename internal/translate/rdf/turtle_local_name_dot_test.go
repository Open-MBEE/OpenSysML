package rdf

import (
	"strings"
	"testing"
)

// objectsOf parses src under the prefix ex: and returns each triple's object IRI.
func objectsOf(t *testing.T, src string) []string {
	t.Helper()
	g, err := ParseTurtle([]byte("@prefix ex: <urn:n#> .\n" + src))
	if err != nil {
		t.Fatalf("%q: %v", src, err)
	}
	var objects []string
	for _, triple := range g.Triples() {
		objects = append(objects, triple.Object.Value)
	}
	return objects
}

// PN_LOCAL (Turtle 1.1 production 168s) never ends on a '.', so the dot right
// after a prefixed name ends the statement whatever follows it on the line.
func TestTurtleDotAfterALocalNameEndsTheStatement(t *testing.T) {
	for _, rest := range []string{
		". ex:c ex:q ex:d .",
		".\tex:c ex:q ex:d .",
		" . ex:c ex:q ex:d.",
		".# a comment\nex:c ex:q ex:d.",
		".\r\nex:c ex:q ex:d.",
		".\nex:c ex:q ex:d.",
	} {
		got := strings.Join(objectsOf(t, "ex:a ex:p ex:b"+rest), " ")
		if got != "urn:n#b urn:n#d" {
			t.Errorf("after %q the objects are %q, want %q", rest, got, "urn:n#b urn:n#d")
		}
	}
}

// A '.' with more of the name behind it stays in the name, a run of dots
// included; the dot after the name's last character still ends the statement.
func TestTurtleDotInsideALocalNameIsKept(t *testing.T) {
	got := strings.Join(objectsOf(t, "ex:a ex:p ex:Demo.Vehicle. ex:a ex:p ex:b..c.d.\nex:a ex:p ex:e.f ."), " ")
	want := "urn:n#Demo.Vehicle urn:n#b..c.d urn:n#e.f"
	if got != want {
		t.Errorf("read %q, want %q", got, want)
	}
}

// A subject or predicate ending where a dot follows is not a statement.
func TestTurtleDotCannotEndALocalNameMidStatement(t *testing.T) {
	for _, src := range []string{"ex:a ex:p ex:b.;", "ex:a ex:p ex:b.. ex:c ex:q ex:d ."} {
		if _, err := ParseTurtle([]byte("@prefix ex: <urn:n#> .\n" + src)); err == nil {
			t.Errorf("%q was read", src)
		}
	}
}
