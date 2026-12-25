package export_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// `all` notates isSufficient, which is all a graph of the metamodel alone states of it: the
// keyword reads back from that flag, and a type without it stays without it.
func TestSufficientTypeReadsBackFromTheInterchangeForm(t *testing.T) {
	const src = `package P {
    classifier MaterialThing;
    type all Car specializes MaterialThing {
        feature wheels[4];
    }
    classifier all K;
    classifier Plain;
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
		if bytes.Contains(document, []byte(`"isAll"`)) || bytes.Contains(document, []byte(`"sysx:`)) {
			t.Errorf("%s: the interchange form states a key the schema does not declare", name)
		}
		back, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
		if err != nil {
			t.Fatalf("%s: read back: %v", name, err)
		}
		for _, want := range []string{"type all Car specializes MaterialThing {", "classifier all K;", "classifier Plain;", "classifier MaterialThing;"} {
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

// A connection definition is sufficient with no `all` written, so its flag is not read as one.
func TestConnectionDefinitionReadsBackWithoutAll(t *testing.T) {
	const src = `package P {
    part def A;
    connection def Link {
        end a : A;
        end b : A;
    }
}
`
	document, err := convert.ConvertWith("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true})
	if err != nil {
		t.Fatalf("to the interchange form: %v", err)
	}
	back, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if strings.Contains(string(back), " all ") || !strings.Contains(string(back), "connection def Link") {
		t.Errorf("the connection definition does not read back as written\n%s", back)
	}
}
