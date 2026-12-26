package rdf

import (
	"strings"
	"testing"
)

// localNameObject parses one statement whose object is the prefixed name ex:<local>
// followed by rest, and returns the object's IRI.
func localNameObject(t *testing.T, local, rest string) (string, error) {
	t.Helper()
	g, err := ParseTurtle([]byte("@prefix ex: <urn:n#> .\n<urn:s> <urn:p> ex:" + local + rest + "\n"))
	if err != nil {
		return "", err
	}
	triples := g.Triples()
	if len(triples) != 1 {
		t.Fatalf("ex:%s read as %d triples, want 1", local, len(triples))
	}
	return triples[0].Object.Value, nil
}

// Every PN_LOCAL_ESC of Turtle 1.1 (production 172s) stands for the character
// it escapes, also where that character would otherwise end the name.
func TestTurtleLocalNameEscapesAreDecoded(t *testing.T) {
	for _, c := range "_~.-!$&'()*+,;=/?#@%" {
		for _, form := range []struct{ local, want string }{
			{"a\\" + string(c) + "b", "a" + string(c) + "b"},
			{"a\\" + string(c), "a" + string(c)},
			{"\\" + string(c) + "b", string(c) + "b"},
		} {
			got, err := localNameObject(t, form.local, " .")
			if err != nil {
				t.Errorf("ex:%s refused: %v", form.local, err)
				continue
			}
			if got != "urn:n#"+form.want {
				t.Errorf("ex:%s read as %q, want %q", form.local, got, "urn:n#"+form.want)
			}
		}
	}
}

// A PERCENT (170s) is the three characters themselves, never the octet.
func TestTurtleLocalNamePercentIsKept(t *testing.T) {
	for local, want := range map[string]string{
		"a%20b":    "a%20b",
		"%41":      "%41",
		"a%fF":     "a%fF",
		"a\\%41":   "a%41",
		"a.b":      "a.b",
		"a:b":      "a:b",
		"a\\.":     "a.",
		"a%2E\\.b": "a%2E.b",
	} {
		got, err := localNameObject(t, local, " .")
		if err != nil {
			t.Errorf("ex:%s refused: %v", local, err)
			continue
		}
		if got != "urn:n#"+want {
			t.Errorf("ex:%s read as %q, want %q", local, got, "urn:n#"+want)
		}
	}
}

func TestTurtleLocalNameMalformedEscapeIsRefused(t *testing.T) {
	for _, local := range []string{"a\\x", "a\\\\b", "a\\n", "a\\u0041", "a\\ b", "a%4", "a%zz", "a%4g", "a%"} {
		if got, err := localNameObject(t, local, " ."); err == nil {
			t.Errorf("ex:%s accepted as %q", local, got)
		}
	}
	if _, err := ParseTurtle([]byte("@prefix ex: <urn:n#> .\n<urn:s> <urn:p> ex:a\\")); err == nil {
		t.Error("a local name ending in a lone backslash was accepted")
	}
}

// The unescaped terminators still end the name, so an escape changes only the
// name it is in.
func TestTurtleLocalNameTerminatorsStillEndIt(t *testing.T) {
	g, err := ParseTurtle([]byte("@prefix ex: <urn:n#> .\n<urn:s> <urn:p> ex:a\\;b , ex:c ; <urn:q> ex:d\\,e.\n"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tr := range g.Triples() {
		got = append(got, tr.Predicate.Value+" "+tr.Object.Value)
	}
	want := "urn:p urn:n#a;b|urn:p urn:n#c|urn:q urn:n#d,e"
	if strings.Join(got, "|") != want {
		t.Errorf("read %q, want %q", strings.Join(got, "|"), want)
	}
}

// An unescaped '#' is no PN_LOCAL character: it ends the name and opens a
// comment, whose text is not read as escapes of the name.
func TestTurtleCommentRightAfterALocalNameEndsIt(t *testing.T) {
	for _, comment := range []string{"#note", "#50% done", "#a\\b", "#100%"} {
		got, err := localNameObject(t, "a", comment+"\n.")
		if err != nil {
			t.Errorf("ex:a%s: %v", comment, err)
		} else if got != "urn:n#a" {
			t.Errorf("ex:a%s read as %q, want urn:n#a", comment, got)
		}
	}
}

// The comment rule holds wherever a prefixed name stands: subject, predicate,
// object and datatype, and after a name that itself holds an escaped '#'.
func TestTurtleCommentAfterANameInEveryPosition(t *testing.T) {
	const s, p = "<urn:s> <urn:p> ", "urn:s urn:p "
	for _, c := range []struct{ body, want string }{
		{s + "ex:a#50% done\n .", p + "urn:n#a"},
		{s + "ex:a#50%\n .", p + "urn:n#a"},
		{s + "ex:a\\#b#50%\n .", p + "urn:n#a#b"},
		{s + "\"1\"^^ex:t#50%\n .", p + "1^^urn:n#t"},
		{"<urn:s> ex:p#50%\n ex:o .", "urn:s urn:n#p urn:n#o"},
		{"ex:s#50%\n <urn:p> ex:o .", "urn:n#s urn:p urn:n#o"},
		{s + "ex:a#c:\\tmp\n .", p + "urn:n#a"},
		{s + "ex:a#note;ignored\n .", p + "urn:n#a"},
		{s + "ex:a#note\n .", p + "urn:n#a"},
	} {
		g, err := ParseTurtle([]byte("@prefix ex: <urn:n#> .\n" + c.body + "\n"))
		if err != nil {
			t.Errorf("%q: %v", c.body, err)
			continue
		}
		triples := g.Triples()
		if len(triples) != 1 {
			t.Errorf("%q read as %d triples, want 1", c.body, len(triples))
			continue
		}
		tr := triples[0]
		got := tr.Subject.Value + " " + tr.Predicate.Value + " " + tr.Object.Value
		if tr.Object.Datatype() != "" {
			got += "^^" + tr.Object.Datatype()
		}
		if got != c.want {
			t.Errorf("%q read as %q, want %q", c.body, got, c.want)
		}
	}
}

// A comment ends at a carriage return as at a line feed (Turtle 1.1 comment,
// `'#' ( [^#xA#xD] )*`), so what follows on the next line is still read.
func TestTurtleCommentEndsAtACarriageReturn(t *testing.T) {
	for _, src := range []string{
		"@prefix ex: <urn:n#> .\r<urn:s> <urn:p> ex:a#note\r, ex:b .\r",
		"@prefix ex: <urn:n#> .\r<urn:s> <urn:p> ex:a #note\r, ex:b .\r",
		"@prefix ex: <urn:n#> .\r\n<urn:s> <urn:p> ex:a#note\r\n, ex:b .\r\n",
		"@prefix ex: <urn:n#> .\n<urn:s> <urn:p> ex:a#note\r, ex:b\n.\n",
		"@prefix ex: <urn:n#> .\n<urn:s> <urn:p> ex:a #note\r, ex:b\n .\n",
	} {
		g, err := ParseTurtle([]byte(src))
		if err != nil {
			t.Errorf("%q: %v", src, err)
			continue
		}
		var got []string
		for _, tr := range g.Triples() {
			got = append(got, tr.Object.Value)
		}
		if strings.Join(got, "|") != "urn:n#a|urn:n#b" {
			t.Errorf("%q read objects %q, want urn:n#a|urn:n#b", src, got)
		}
	}
}
