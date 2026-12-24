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

// The Invariant is KerML's: a SysML document that writes `inv`, a synonym its parser takes for a
// constraint, still declares the ConstraintUsage of its kind.
func TestInvKeywordInSysMLStaysAConstraintUsage(t *testing.T) {
	const src = `package P {
    constraint def Safe;
    part def Vehicle {
        inv alsoSafe : Safe;
    }
}
`
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(turtle, []byte("elmt:P__Vehicle__alsoSafe\n    a sysml:ConstraintUsage")) {
		t.Errorf("the SysML `inv` is not a sysml:ConstraintUsage\n%s", turtle)
	}
}

// An invariant's body may state expressions ahead of its result; they are members of the body,
// read back with it once the source text is gone.
func TestInvariantBodyStatementsReadBackWithoutSourceText(t *testing.T) {
	const src = `package P {
    private import ScalarValues::*;
    class Tank {
        feature ready : Boolean;
        feature level : Real;
        inv bounded {
            level > 0
            ready
        }
    }
}
`
	turtle, err := convert.Convert("m.kerml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	for _, want := range []string{"inv bounded {", "level > 0", "ready"} {
		if !strings.Contains(string(back), want) {
			t.Errorf("the notation read back lacks %q\n%s", want, back)
		}
	}
}
