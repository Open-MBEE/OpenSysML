package naming

import "testing"

// TestEscapedSpellsAnIdentityAsQualifiedNameDoes: a basic name stays bare, a reserved word
// included; a name no basic name spells is quoted once, however the identity wrote it.
func TestEscapedSpellsAnIdentityAsQualifiedNameDoes(t *testing.T) {
	cases := map[string]string{
		"P::FunctionToPart::function": "P::FunctionToPart::function",
		"P::Holder::two words":        "P::Holder::'two words'",
		`P::Holder::it's`:             `P::Holder::'it\'s'`,
		`P::Holder::'a::b'`:           `P::Holder::'a::b'`,
		`P::Holder::'@3'`:             `P::Holder::'@3'`,
		`P::Holder::'q\'s'`:           `P::Holder::'q\'s'`,
		"P::Holder::@2::x":            "P::Holder::@2::x",
		"$":                           "$",
	}
	for identity, want := range cases {
		if got := Escaped(identity); got != want {
			t.Errorf("Escaped(%q) = %q, want %q", identity, got, want)
		}
	}
}

// TestUnquoteInvertsSegment: every declared name survives Segment then Unquote.
func TestUnquoteInvertsSegment(t *testing.T) {
	for _, name := range []string{"x", "two words", "a::b", "@3", `it's`, `'q'`, `back\slash`, "function"} {
		if got := Unquote(Segment(name)); got != name {
			t.Errorf("Unquote(Segment(%q)) = %q", name, got)
		}
	}
}

// A declared name reading as an `@N` address is quoted, apart from the unnamed member at
// that position, and the quoting comes off to the spelling the index records.
func TestDeclaredQuotesANameThatReadsAsAPositionalAddress(t *testing.T) {
	cases := map[string]string{
		"Col::W::a":      "Col::W::a",
		"Col::W::@2":     "Col::W::'@2'",
		"Col::W::@2::z":  "Col::W::'@2'::z",
		"Col::W::@x":     "Col::W::@x",
		"Col::W::@2tail": "Col::W::@2tail",
	}
	for recorded, declared := range cases {
		if got := Declared(recorded); got != declared {
			t.Errorf("Declared(%q) = %q, want %q", recorded, got, declared)
		}
		if got := Recorded(declared); got != recorded {
			t.Errorf("Recorded(%q) = %q, want %q", declared, got, recorded)
		}
	}
}

// A positional identity whose owners are quoted as the notation writes them reads as the
// recorded one; a declared name that reads as `@N` or holds `::` stays a quoted segment.
func TestRecordedPositionalUnquotesOwnersOnly(t *testing.T) {
	cases := map[string]string{
		"'HL Requirements'::@2": "HL Requirements::@2",
		"HL Requirements::@2":   "HL Requirements::@2",
		"'P'::'Q R'::@0::@1":    "P::Q R::@0::@1",
		"'P'::'@2'":             "P::'@2'",
		"'P'::'@2'::@0":         "P::'@2'::@0",
		"'a::b'::@0":            "'a::b'::@0",
		`'it\'s'::@0`:           "it's::@0",
		`'tab\there'::@0`:       "tab\there::@0",
		"'HL Requirements::@2'": "'HL Requirements::@2'",
		"P::''::@0":             "P::''::@0",
	}
	for id, want := range cases {
		if got := RecordedPositional(id); got != want {
			t.Errorf("RecordedPositional(%q) = %q, want %q", id, got, want)
		}
	}
}

// A document's segment holds no `::`, differs for names differing only in what
// it escapes, and is no segment a declared name or a position spells.
func TestDocumentSegment(t *testing.T) {
	for name, want := range map[string]string{
		"a.sysml":         "@@a.sysml",
		"dir/a.sysml":     "@@dir/a.sysml",
		"dir::a.sysml":    "@@dir%3A%3Aa.sysml",
		"dir%3A%3Aa":      "@@dir%253A%253Aa",
		"'quoted'.sysml":  "@@'quoted'.sysml",
		"@0":              "@@@0",
		"modèle 1.sysml":  "@@modèle 1.sysml",
		"":                "@@",
		"file:///a.sysml": "@@file%3A///a.sysml",
	} {
		got := DocumentSegment(name)
		if got != want {
			t.Errorf("DocumentSegment(%q) = %q, want %q", name, got, want)
		}
		if !IsDocumentSegment(got) || PositionalSegment(got) {
			t.Errorf("DocumentSegment(%q) = %q is not read as a document's segment only", name, got)
		}
		if segments := Segments(Positional(got, 3)); len(segments) != 2 || segments[0] != got || segments[1] != "@3" {
			t.Errorf("the position 3 under %q splits as %q", got, segments)
		}
	}
	for _, declared := range []string{"@@a.sysml", "@@", "@0", "a"} {
		if IsDocumentSegment(Segment(declared)) {
			t.Errorf("the declared name %q is spelled %q, a document's segment", declared, Segment(declared))
		}
	}
}

// The root of an identity under a document's segment is the unnamed root member, not the document.
func TestRoot(t *testing.T) {
	for qname, want := range map[string]string{
		"P":                    "P",
		"P::a::@2":             "P",
		"@0":                   "@0",
		"@0::x":                "@0",
		"'a::b'::c":            "'a::b'",
		"@@a.sysml::@0":        "@@a.sysml::@0",
		"@@a.sysml::@1::x::@0": "@@a.sysml::@1",
	} {
		if got := Root(qname); got != want {
			t.Errorf("Root(%q) = %q, want %q", qname, got, want)
		}
	}
}
