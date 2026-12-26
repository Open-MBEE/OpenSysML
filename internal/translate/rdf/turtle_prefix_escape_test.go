package rdf

import (
	"strings"
	"testing"
)

// A prefix namespace read from \u escapes holds characters an IRIREF cannot, and
// is written back escaped, so it cannot close the reference and state a triple.
func TestTurtlePrefixNamespaceIsEscaped(t *testing.T) {
	namespace := "urn:x> .\n<urn:inj> <urn:p> \"yes\" .\n#"
	raw := strings.NewReplacer(">", `\u003E`, "\n", `\u000A`, " ", `\u0020`, "<", `\u003C`, `"`, `\u0022`).Replace(namespace)
	g, err := ParseTurtle([]byte("@prefix ex: <" + raw + "> .\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := g.Prefixes["ex"]; got != namespace {
		t.Fatalf("namespace read as %q, want %q", got, namespace)
	}
	g.Add(IRI("urn:s"), IRI("urn:q"), String("v"))
	out := WriteTurtle(g)
	back, err := ParseTurtle(out)
	if err != nil {
		t.Fatalf("written Turtle does not read back: %v\n%s", err, out)
	}
	if back.Has(Triple{Subject: IRI("urn:inj"), Predicate: IRI("urn:p"), Object: String("yes")}) {
		t.Fatalf("the namespace stated a triple:\n%s", out)
	}
	if back.Len() != 1 || back.Prefixes["ex"] != namespace {
		t.Fatalf("read back %d triples and namespace %q:\n%s", back.Len(), back.Prefixes["ex"], out)
	}
}

// A prefix label is a PN_PREFIX or empty; one holding anything else is refused
// where it is read, since WriteTurtle writes a label as it stands.
func TestTurtlePrefixLabelIsChecked(t *testing.T) {
	for _, label := range []string{"", "ex", "a-b", "a.b", "é1", "x_1", "a·b", "e\u0301x", "a\u203fb", "日本", "e\u0301", "a\u2040b", "a\u200cb"} {
		if _, err := ParseTurtle([]byte("@prefix " + label + ": <urn:n#> .\n")); err != nil {
			t.Errorf("label %q refused: %v", label, err)
		}
	}
	for _, label := range []string{"x\n<urn-a> a <urn-b> .\n@prefix y", "a b", "1a", "a.", "x .\n# y", "<u>", "_a", "·a", "-a", "a\u00d7b", "a\xffb", "\xc3"} {
		if _, err := ParseTurtle([]byte("@prefix " + label + ": <urn:n#> .\n")); err == nil {
			t.Errorf("label %q accepted", label)
		}
	}
}
