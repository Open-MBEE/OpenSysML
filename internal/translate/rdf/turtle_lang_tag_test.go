package rdf

import (
	"strings"
	"testing"
)

// hostileLangTags are tags a Turtle LANGTAG cannot spell; the first closes the
// statement it is written in and states another.
var hostileLangTags = []string{
	"en .\n<urn:s> <urn:p> \"injected\" .\n#",
	"en ", " en", "en\tUS", "en.", "en;", "en,", "en_US", "en@x", "en^^<urn:t>",
	"-en", "en-", "en--US", "-", "1en", "\u00e9", "en-\u00e9", "\x00",
}

// TestLangStringRefusesMalformedTags checks no literal can carry a tag that is
// not a LANGTAG, so no writer has to escape one.
func TestLangStringRefusesMalformedTags(t *testing.T) {
	for _, tag := range hostileLangTags {
		if ValidLangTag(tag) {
			t.Errorf("ValidLangTag(%q) = true", tag)
		}
		if term, err := LangString("hi", tag); err == nil {
			t.Errorf("LangString accepted the tag %q as %s", tag, term)
		}
	}
	if ValidLangTag("") {
		t.Error("the empty tag is valid")
	}
}

// TestWriteTurtleLanguageTagsRoundTrip checks a well-formed tag is written as it
// is and read back as the one statement it was.
func TestWriteTurtleLanguageTagsRoundTrip(t *testing.T) {
	for _, tag := range []string{"en", "EN", "en-US", "de-CH-1901", "zh-Hant-TW", "x-private", "sr-Latn-RS-u-nu-latn", "es-419"} {
		want, err := LangString("hi \"there\"", tag)
		if err != nil {
			t.Errorf("LangString refused the tag %q: %v", tag, err)
			continue
		}
		g := NewGraph()
		g.Add(IRI("urn:s"), IRI("urn:p"), want)
		text := string(WriteTurtle(g))
		if !strings.Contains(text, "@"+tag+" .") {
			t.Errorf("%q: the tag is not written as it is:\n%s", tag, text)
		}
		back, err := ParseTurtle([]byte(text))
		if err != nil {
			t.Errorf("%q: written Turtle does not parse: %v\n%s", tag, err, text)
			continue
		}
		if triples := back.Triples(); len(triples) != 1 || triples[0].Object != want {
			t.Errorf("%q: read back %+v, want the one object %s", tag, triples, want)
		}
	}
}

// TestParseTurtleRefusesMalformedLanguageTags checks an '@' that no LANGTAG
// follows is an error, not a plain literal or a literal with an illegal tag.
func TestParseTurtleRefusesMalformedLanguageTags(t *testing.T) {
	for _, bad := range []string{
		`<urn:s> <urn:p> "hi"@ .`,
		`<urn:s> <urn:p> "hi"@.`,
		`<urn:s> <urn:p> "hi"@-en .`,
		`<urn:s> <urn:p> "hi"@en- .`,
		`<urn:s> <urn:p> "hi"@en--US .`,
		`<urn:s> <urn:p> "hi"@1en .`,
		"<urn:s> <urn:p> \"hi\"@\u00e9 .",
		`<urn:s> <urn:p> "hi"@en_US .`,
		`<urn:s> <urn:p> "hi"@en@x .`,
	} {
		if g, err := ParseTurtle([]byte(bad)); err == nil {
			t.Errorf("%s parsed as %+v", bad, g.Triples())
		}
	}
	g, err := ParseTurtle([]byte(`<urn:s> <urn:p> "hi"@en-US, "ho"@de; <urn:q> "x"@fr.`))
	if err != nil {
		t.Fatal(err)
	}
	if got := g.Triples(); len(got) != 3 || got[0].Object.Lang() != "en-US" || got[1].Object.Lang() != "de" || got[2].Object.Lang() != "fr" {
		t.Errorf("read %+v", got)
	}
}
