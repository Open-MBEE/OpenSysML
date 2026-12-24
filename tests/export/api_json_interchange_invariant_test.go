package export_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A KerML `inv` is the metamodel's Invariant, not the ConstraintUsage of SysML: the interchange
// form types it so, and it reads back as `inv`, negated or not, in notation KerML parses.
func TestInvariantReadsBackFromTheInterchangeForm(t *testing.T) {
	const src = `package P {
    private import ScalarValues::*;
    classifier C {
        feature age : Integer;
        inv { age >= 35 }
        inv named { age < 200 }
        inv false never { age < 0 }
    }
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
		if bytes.Contains(document, []byte(`"ConstraintUsage"`)) || bytes.Contains(document, []byte(`"sysx:`)) {
			t.Errorf("%s: the interchange form states a SysML usage or a key of the mapping's own", name)
		}
		if got := bytes.Count(document, []byte(`"@type": "Invariant"`)) + bytes.Count(document, []byte(`"@type":"Invariant"`)); got != 3 {
			t.Errorf("%s: %d elements are typed Invariant, want 3", name, got)
		}
		back, language, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
		if err != nil {
			t.Fatalf("%s: read back: %v", name, err)
		}
		if language != "kerml" {
			t.Errorf("%s: read back as %q, want kerml", name, language)
		}
		for _, want := range []string{"inv {", "inv named {", "inv false never {"} {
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
