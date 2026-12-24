package export_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A keyword-first KerML relationship is told by its metaclass in a graph without the mapping's
// own keys, and reads back at its place after a `multiplicity` member, which takes a place too.
func TestRelationshipMembersReadBackFromTheInterchangeForm(t *testing.T) {
	const src = `package R {
    multiplicity many [1..*];
    classifier Base;
    classifier Derived;
    classifier Other;
    classifier Mirror;
    feature f;
    feature g;
    feature h;
    subtype Derived specializes Base;
    specialization named subtype Other specializes Base;
    typing f typed by Base;
    subset g subsets f;
    redefinition h redefines f;
    disjoint Derived from Other;
    conjugate Mirror conjugates Base;
    inverse g of h;
    featuring f by Derived;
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
			t.Fatalf("%s: the interchange form states a key of the mapping's own", name)
		}
		back, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
		if err != nil {
			t.Fatalf("%s: read back: %v", name, err)
		}
		for _, want := range []string{
			"multiplicity many [1..*];",
			"subtype Derived specializes Base;",
			"specialization named subtype Other specializes Base;",
			"typing f typed by Base;",
			"subset g subsets f;",
			"redefinition h redefines f;",
			"disjoint Derived from Other;",
			"conjugate Mirror conjugates Base;",
			"inverse g of h;",
			"featuring f by Derived;",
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

// A typing whose name resolved to nothing has no type in the graph, and the refusal says so
// rather than asking for a keyword.
func TestRelationshipWithNoTargetIsRefusedByName(t *testing.T) {
	const src = `package R {
    feature urls : URL;
}
`
	document, err := convert.ConvertWith("m.kerml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true})
	if err != nil {
		t.Fatalf("to the interchange form: %v", err)
	}
	_, _, err = convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
	if err == nil {
		t.Fatal("a typing with no type read back")
	}
	if !strings.Contains(err.Error(), "states no sysml:type") {
		t.Errorf("the refusal does not name the missing end: %v", err)
	}
}
