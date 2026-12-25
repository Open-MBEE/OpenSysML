package export_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A typing, specialization, subsetting, redefinition or import whose name resolves to nothing keeps
// the name in the interchange form, as an alias does: the relationship refers to the id the name
// mints and owns the textual representation that spells it, and the name reads back.
func TestUnresolvedRelationshipTargetsReadBackFromTheInterchangeForm(t *testing.T) {
	const src = `package R {
    private import Missing::*;
    private import Gone::Thing;
    classifier C specializes Nope;
    feature urls : URL subsets things redefines other;
}
`
	for name, options := range map[string]convert.Options{
		"qualified ids": {Interchange: true},
		"uuids":         {Interchange: true, ID: export.IDUUID},
	} {
		document, err := convert.ConvertWith("m.kerml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, options)
		if err != nil {
			t.Fatalf("%s: to the interchange form: %v", name, err)
		}
		if bytes.Contains(document, []byte(`"sysx:`)) {
			t.Errorf("%s: the interchange form states a key of the mapping's own", name)
		}
		if got := bytes.Count(document, []byte("x-sysmlv2-unresolved-reference")); got != 6 {
			t.Errorf("%s: %d names are carried, want the 6 the model leaves unresolved", name, got)
		}
		back, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
		if err != nil {
			t.Fatalf("%s: read back: %v", name, err)
		}
		for _, want := range []string{
			"private import Missing::*;",
			"private import Gone::Thing;",
			"classifier C specializes Nope;",
			"feature urls : URL subsets things redefines other;",
		} {
			if !strings.Contains(string(back), want) {
				t.Errorf("%s: the notation read back lacks %q\n%s", name, want, back)
			}
		}
		again, err := convert.ConvertWith("m.kerml", back, convert.FormatSysML, convert.FormatAPIJSON, options)
		if err != nil {
			t.Fatalf("%s: the notation read back does not convert: %v\n%s", name, err, back)
		}
		if !bytes.Equal(document, again) {
			t.Errorf("%s: the notation read back states a different model\n%s", name, back)
		}
	}
}
