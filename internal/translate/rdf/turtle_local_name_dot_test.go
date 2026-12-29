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
		".<urn:n#c> ex:q ex:d .",
		".@prefix y: <urn:y#> . ex:c ex:q ex:d .",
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

// A dot no more of the name follows ends the statement there, so what stands
// behind it is no part of the statement: each of these is refused.
func TestTurtleDotAfterALocalNameIsNotDropped(t *testing.T) {
	for _, src := range []string{
		"ex:a ex:p ex:b.; ex:q ex:d .",
		"ex:a ex:p ex:b., ex:d .",
		"ex:a ex:p ex:b..",
		"ex:a. ex:p ex:b .",
		"ex:a ex:p ex:b.<urn:c> .",
	} {
		if g, err := ParseTurtle([]byte("@prefix ex: <urn:n#> .\n" + src)); err == nil {
			t.Errorf("%q was read as %v", src, g.Triples())
		}
	}
}

// A character PN_LOCAL (168s) does not take unescaped ends the name, also as its
// first character, and so does a byte that is no UTF-8: none joins the IRI.
func TestTurtleLocalNameEndsAtACharacterItCannotHold(t *testing.T) {
	for _, local := range []string{"b<urn:c>", "b/c", "b'c", "b@en", "b=c", "b~c", "b(c)", "-b", ".b", "\u00b7b", "b\xffc"} {
		src := "ex:a ex:p ex:" + local + " ."
		if g, err := ParseTurtle([]byte("@prefix ex: <urn:n#> .\n" + src)); err == nil {
			t.Errorf("%q was read as %v", src, g.Triples())
		}
	}
}

// What PN_LOCAL takes is read as written: a leading digit, ':' and '-' inside and
// last, letters outside ASCII, a middle dot inside, and the empty name.
func TestTurtleLocalNameKeepsWhatItMayHold(t *testing.T) {
	for _, local := range []string{"1b.c:d", "b-", "b:", "_b", "caf\u00e9.\u540d\u524d", "a\u00b7b", ""} {
		for _, end := range []string{" .", "."} {
			got := strings.Join(objectsOf(t, "ex:a ex:p ex:"+local+end), " ")
			if got != "urn:n#"+local {
				t.Errorf("ex:%s before %q read as %q", local, end, got)
			}
		}
	}
}
