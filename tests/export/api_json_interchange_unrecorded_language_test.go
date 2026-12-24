package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A graph recording no language is SysML only when the notation written for it parses as SysML:
// one with no reference to check is read back all the same, and reads as KerML when that is what parses
// or when it holds a member SysML has no notation for, or an Invariant, which SysML's `inv` does not declare.
func TestUnrecordedLanguageIsTheOneTheNotationParsesAs(t *testing.T) {
	for _, c := range []struct{ name, file, src, language, want string }{
		{"kerml with no reference", "m.kerml", "package P {\n    classifier all K;\n}\n", "kerml", "classifier all K;"},
		{"kerml with a member only KerML writes", "m.kerml", "package P {\n    classifier K {\n        member feature f;\n    }\n    feature g : K;\n}\n", "kerml", "member feature f;"},
		{"kerml with an invariant", "m.kerml", "package P {\n    inv positive { true }\n}\n", "kerml", "inv positive {"},
		{"sysml with no reference", "m.sysml", "package P {\n    part def A;\n}\n", "sysml", "part def A;"},
	} {
		document, err := convert.ConvertWith(c.file, []byte(c.src), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true})
		if err != nil {
			t.Fatalf("%s: to the interchange form: %v", c.name, err)
		}
		back, language, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
		if err != nil {
			t.Fatalf("%s: read back: %v", c.name, err)
		}
		if language != c.language {
			t.Errorf("%s: read back as %q, want %q", c.name, language, c.language)
		}
		if !strings.Contains(string(back), c.want) {
			t.Errorf("%s: the notation read back lacks %q\n%s", c.name, c.want, back)
		}
		if _, err := convert.ConvertWith("readback."+language, back, convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true}); err != nil {
			t.Errorf("%s: the notation read back does not convert in the language it is said to be: %v", c.name, err)
		}
	}
}
